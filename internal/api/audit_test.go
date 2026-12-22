package api

// audit_test.go — 审计在线查看面钉测(naslo-uty.7):会话门+管理员门、
// 查询参数形状(仅 shape,词汇单点在域)、分页游标回显、类型化透传、
// 构造期 fail-closed。fake 全部本文件独立命名。

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"naslo/internal/errs"
)

type auditFakeSessions struct{}

func (auditFakeSessions) ResolveSession(raw string, _ time.Time) (SessionPrincipal, error) {
	if raw == "audit-admin-session" {
		return SessionPrincipal{UID: "usr-admin", Name: "admin"}, nil
	}
	if raw == "audit-user-session" {
		return SessionPrincipal{UID: "usr-basic", Name: "user"}, nil
	}
	return SessionPrincipal{}, errs.E(errs.CodeUnauthorized, "audit-test: invalid session")
}

type auditFakeStore struct {
	calls   []AuditListQuery
	events  []AuditEvent
	hasMore bool
	err     error
}

func (f *auditFakeStore) ListAuditEvents(_ context.Context, q AuditListQuery) ([]AuditEvent, bool, error) {
	f.calls = append(f.calls, q)
	return f.events, f.hasMore, f.err
}

func auditEnv(t *testing.T, store AuditStore, authorize func(context.Context, string) error) *AuditService {
	t.Helper()
	if authorize == nil {
		authorize = func(context.Context, string) error { return nil }
	}
	svc, err := NewAuditService(AuditDeps{
		Store: store, Sessions: auditFakeSessions{}, Authorize: authorize,
		Now: func() time.Time { return time.Unix(1_777_000_000, 0).UTC() },
	})
	if err != nil {
		t.Fatalf("NewAuditService: %v", err)
	}
	return svc
}

func auditGet(t *testing.T, svc *AuditService, query, cookie string) *http.Response {
	t.Helper()
	srv := httptest.NewServer(svc.Handler())
	t.Cleanup(srv.Close)
	req, err := http.NewRequest(http.MethodGet, srv.URL+"/api/v1/audit-events"+query, nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Cookie", SessionCookieName+"="+cookie)
	resp, err := srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = resp.Body.Close() })
	return resp
}

func TestAuditServiceConstructionFailClosed(t *testing.T) {
	store := &auditFakeStore{}
	sessions := auditFakeSessions{}
	authorize := func(context.Context, string) error { return nil }
	for name, deps := range map[string]AuditDeps{
		"no store":     {Sessions: sessions, Authorize: authorize},
		"no sessions":  {Store: store, Authorize: authorize},
		"no authorize": {Store: store, Sessions: sessions},
	} {
		if _, err := NewAuditService(deps); !errs.Is(err, errs.CodeInternal) {
			t.Fatalf("%s: err = %v, want typed INTERNAL", name, err)
		}
	}
}

func TestAuditListAuthGates(t *testing.T) {
	store := &auditFakeStore{}
	svc := auditEnv(t, store, nil)

	// 无会话:401,零 store 调用。
	resp := auditGet(t, svc, "", "")
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("no session: status = %d, want 401", resp.StatusCode)
	}
	// 会话有效但非管理员:403,零 store 调用(授权先于读)。
	denier := func(_ context.Context, uid string) error {
		if uid != "usr-admin" {
			return errs.E(errs.CodePermissionDenied, "audit: admin role required", "principal", uid)
		}
		return nil
	}
	svc2 := auditEnv(t, store, denier)
	resp = auditGet(t, svc2, "", "audit-user-session")
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("non-admin: status = %d, want 403", resp.StatusCode)
	}
	if len(store.calls) != 0 {
		t.Fatalf("store called %d times behind the gates, want 0", len(store.calls))
	}
}

func TestAuditListHappyPathCanonicalJSON(t *testing.T) {
	store := &auditFakeStore{
		events: []AuditEvent{{
			ID: "ae-01", At: "2026-10-01T00:00:00.000000000Z", Source: "WEB",
			ActorID: "usr-admin", Action: "storage.destroy", Target: "st-1",
			Result: "OK", Details: map[string]string{"reason": "user request"},
			CreatedAt: "2026-10-01T00:00:01.000000000Z",
		}, {
			ID: "ae-02", At: "2026-10-02T00:00:00.000000000Z", Source: "API",
			Action: "auth.login_failure", Target: "root", Result: "DENIED",
			Details:   map[string]string{"reason": "invalid_password"},
			CreatedAt: "2026-10-02T00:00:01.000000000Z",
		}},
		hasMore: true,
	}
	svc := auditEnv(t, store, nil)
	resp := auditGet(t, svc, "?from=2026-10-01T00:00:00.000000000Z&limit=2", "audit-admin-session")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	body, _ := io.ReadAll(resp.Body)
	want := `{"events":[{"id":"ae-01","at":"2026-10-01T00:00:00.000000000Z","source":"WEB","actorId":"usr-admin","action":"storage.destroy","target":"st-1","result":"OK","details":{"reason":"user request"},"createdAt":"2026-10-01T00:00:01.000000000Z"},{"id":"ae-02","at":"2026-10-02T00:00:00.000000000Z","source":"API","action":"auth.login_failure","target":"root","result":"DENIED","details":{"reason":"invalid_password"},"createdAt":"2026-10-02T00:00:01.000000000Z"}],"hasMore":true,"nextAfterAt":"2026-10-02T00:00:00.000000000Z","nextAfterId":"ae-02"}`
	if strings.TrimSpace(string(body)) != want {
		t.Fatalf("canonical body mismatch:\n got %s\nwant %s", body, want)
	}
	// 参数转发:from/limit 逐字段到 store 查询;其余零值。
	got := store.calls[0]
	wantQ := AuditListQuery{From: "2026-10-01T00:00:00.000000000Z", Limit: 2}
	if got != wantQ {
		t.Fatalf("forwarded query = %+v, want %+v", got, wantQ)
	}
	// 全参数形状转发。
	svc2 := auditEnv(t, store, nil)
	resp = auditGet(t, svc2,
		"?to=2026-10-05T00:00:00.000000000Z&action=auth.login_failure&source=API&result=DENIED&afterAt=2026-10-02T00:00:00.000000000Z&afterId=ae-02",
		"audit-admin-session")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("all-params status = %d", resp.StatusCode)
	}
	got = store.calls[1]
	wantQ = AuditListQuery{
		To: "2026-10-05T00:00:00.000000000Z", Action: "auth.login_failure",
		Source: "API", Result: "DENIED",
		AfterAt: "2026-10-02T00:00:00.000000000Z", AfterID: "ae-02",
	}
	if got != wantQ {
		t.Fatalf("forwarded query = %+v, want %+v", got, wantQ)
	}
}

func TestAuditListEmptyPageAndShapeRejections(t *testing.T) {
	store := &auditFakeStore{}
	svc := auditEnv(t, store, nil)
	// 空存储:events 渲染 [] 不是 null;hasMore=false 无游标。
	resp := auditGet(t, svc, "", "audit-admin-session")
	body, _ := io.ReadAll(resp.Body)
	want := `{"events":[],"hasMore":false}`
	if strings.TrimSpace(string(body)) != want {
		t.Fatalf("empty page:\n got %s\nwant %s", body, want)
	}

	// limit 形状在传输层拒绝:非数字/0/越界 → 422,零 store 调用。
	for _, v := range []string{"abc", "0", "-3", "201"} {
		resp := auditGet(t, svc, "?limit="+v, "audit-admin-session")
		if resp.StatusCode != http.StatusUnprocessableEntity {
			t.Fatalf("limit=%q: status = %d, want 422", v, resp.StatusCode)
		}
	}
	if len(store.calls) != 1 {
		t.Fatalf("store calls = %d, want the single successful read", len(store.calls))
	}

	// 词汇裁决单点在域:action 词汇外由 store 返回 typed SCHEMA_INVALID,
	// 传输层逐字透传(422 信封,零翻译)。
	store.calls = nil
	store.err = errs.E(errs.CodeSchemaInvalid, "audit: not an auditable action", "action", "file.write")
	resp = auditGet(t, svc, "?action=file.write", "audit-admin-session")
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("domain vocabulary: status = %d, want 422", resp.StatusCode)
	}
	var env struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	b, _ := io.ReadAll(resp.Body)
	if err := json.Unmarshal(b, &env); err != nil {
		t.Fatalf("envelope: %v", err)
	}
	if env.Error.Code != "SCHEMA_INVALID" {
		t.Fatalf("envelope code = %s, want SCHEMA_INVALID", env.Error.Code)
	}

	// 坏行 INTERNAL 透传:500 信封,不化妆成空页。
	store.err = errs.E(errs.CodeInternal, "audit: corrupt details_json", "id", "ae-1")
	resp = auditGet(t, svc, "", "audit-admin-session")
	if resp.StatusCode != http.StatusInternalServerError {
		t.Fatalf("corrupt row: status = %d, want 500", resp.StatusCode)
	}

	// 方法面:POST 到列表路径 405。
	srv := httptest.NewServer(svc.Handler())
	t.Cleanup(srv.Close)
	resp, err := http.Post(srv.URL+"/api/v1/audit-events", "application/json", strings.NewReader("{}"))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusMethodNotAllowed {
		t.Fatalf("POST: status = %d, want 405", resp.StatusCode)
	}
}
