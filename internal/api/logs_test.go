package api

// logs_test.go — NAS 运行日志读面钉测（naslo-uty.11）：会话门+管理员门、
// 查询参数形状（仅 shape，scope/level/unit 会员/时间格式词汇单点在域）、
// 页投影（entries 空页归一数组、游标/partial 透传）、typed 透传、构造期
// fail-closed。fake 全部本文件独立命名。

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"naslo/internal/errs"
)

type logsFakeSessions struct{}

func (logsFakeSessions) ResolveSession(raw string, _ time.Time) (SessionPrincipal, error) {
	if raw == "logs-admin-session" {
		return SessionPrincipal{UID: "usr-admin", Name: "admin"}, nil
	}
	if raw == "logs-user-session" {
		return SessionPrincipal{UID: "usr-basic", Name: "user"}, nil
	}
	return SessionPrincipal{}, errs.E(errs.CodeUnauthorized, "logs-test: invalid session")
}

type logsFakeStore struct {
	calls []SystemLogsQuery
	page  SystemLogPage
	err   error
}

func (f *logsFakeStore) ListSystemLogs(_ context.Context, q SystemLogsQuery) (SystemLogPage, error) {
	f.calls = append(f.calls, q)
	return f.page, f.err
}

func logsEnv(t *testing.T, store SystemLogsStore, authorize func(context.Context, string) error) *SystemLogsService {
	t.Helper()
	if authorize == nil {
		authorize = func(context.Context, string) error { return nil }
	}
	svc, err := NewSystemLogsService(SystemLogsDeps{
		Store: store, Sessions: logsFakeSessions{}, Authorize: authorize,
		Now: func() time.Time { return time.Unix(1_777_000_000, 0).UTC() },
	})
	if err != nil {
		t.Fatalf("NewSystemLogsService: %v", err)
	}
	return svc
}

func logsGet(t *testing.T, svc *SystemLogsService, query, cookie string) *http.Response {
	t.Helper()
	srv := httptest.NewServer(svc.Handler())
	t.Cleanup(srv.Close)
	req, err := http.NewRequest(http.MethodGet, srv.URL+"/api/v1/system-logs"+query, nil)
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

func TestSystemLogsConstructionFailClosed(t *testing.T) {
	store := &logsFakeStore{}
	sessions := logsFakeSessions{}
	authorize := func(context.Context, string) error { return nil }
	for name, deps := range map[string]SystemLogsDeps{
		"no store":     {Sessions: sessions, Authorize: authorize},
		"no sessions":  {Store: store, Authorize: authorize},
		"no authorize": {Store: store, Sessions: sessions},
	} {
		if _, err := NewSystemLogsService(deps); !errs.Is(err, errs.CodeInternal) {
			t.Fatalf("%s: err = %v, want typed INTERNAL", name, err)
		}
	}
}

func TestSystemLogsAuthGates(t *testing.T) {
	store := &logsFakeStore{}
	svc := logsEnv(t, store, nil)

	// 无会话：401，零 store 调用。
	if resp := logsGet(t, svc, "", ""); resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("no session: status = %d, want 401", resp.StatusCode)
	}
	// 会话有效但非管理员：403，零 store 调用（授权先于读）。
	denier := func(_ context.Context, uid string) error {
		if uid != "usr-admin" {
			return errs.E(errs.CodePermissionDenied,
				"system logs: viewing NAS logs requires the admin role", "principal", uid)
		}
		return nil
	}
	svc2 := logsEnv(t, store, denier)
	if resp := logsGet(t, svc2, "", "logs-user-session"); resp.StatusCode != http.StatusForbidden {
		t.Fatalf("non-admin: status = %d, want 403", resp.StatusCode)
	}
	if len(store.calls) != 0 {
		t.Fatalf("store called %d times behind the gates, want 0", len(store.calls))
	}
}

// TestSystemLogsQueryShapePinned:transport 只解形状——limit 边界在此提前
// 拒绝；scope/unit/level/时间参数原样透传（词汇裁决在域）。
func TestSystemLogsQueryShapePinned(t *testing.T) {
	store := &logsFakeStore{page: SystemLogPage{Scope: "nas"}}
	svc := logsEnv(t, store, nil)

	if resp := logsGet(t, svc, "?limit=0", "logs-admin-session"); resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("limit=0: status = %d, want 422", resp.StatusCode)
	}
	if resp := logsGet(t, svc, "?limit=201", "logs-admin-session"); resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("limit=201: status = %d, want 422", resp.StatusCode)
	}
	if resp := logsGet(t, svc, "?limit=abc", "logs-admin-session"); resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("limit=abc: status = %d, want 422", resp.StatusCode)
	}
	if len(store.calls) != 0 {
		t.Fatalf("a refused shape must not reach the store (%d calls)", len(store.calls))
	}

	if resp := logsGet(t, svc,
		"?scope=nas&unit=nasd.service&level=err&from=2026-10-07T00%3A00%3A00.000000000Z&until=2026-10-07T16%3A00%3A00.000000000Z&limit=25",
		"logs-admin-session"); resp.StatusCode != http.StatusOK {
		t.Fatalf("happy query: status = %d, want 200", resp.StatusCode)
	}
	if len(store.calls) != 1 {
		t.Fatalf("store calls = %d, want 1", len(store.calls))
	}
	q := store.calls[0]
	if q.Scope != "nas" || q.Unit != "nasd.service" || q.Level != "err" || q.Limit != 25 ||
		q.From != "2026-10-07T00:00:00.000000000Z" || q.Until != "2026-10-07T16:00:00.000000000Z" {
		t.Fatalf("query = %+v", q)
	}
}

// TestSystemLogsPageProjectionCanonicalJSON:响应投影逐字段 + 空页归一
// 数组（null 绝不出现——uty.7 同纪律）。
func TestSystemLogsPageProjectionCanonicalJSON(t *testing.T) {
	store := &logsFakeStore{page: SystemLogPage{
		Scope:     "nas",
		Entries:   []SystemLogEntry{{At: "2026-10-07T16:22:35.383042000Z", Message: "nasd: ready"}},
		HasMore:   true,
		NextUntil: "2026-10-07T16:22:35.383042000Z",
		Partial:   true,
	}}
	svc := logsEnv(t, store, nil)
	resp := logsGet(t, svc, "?scope=nas", "logs-admin-session")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	var body struct {
		Scope     string           `json:"scope"`
		Unit      string           `json:"unit"`
		Entries   []SystemLogEntry `json:"entries"`
		HasMore   bool             `json:"hasMore"`
		NextUntil string           `json:"nextUntil"`
		Partial   bool             `json:"partial"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if body.Scope != "nas" || !body.HasMore || !body.Partial ||
		body.NextUntil != "2026-10-07T16:22:35.383042000Z" || len(body.Entries) != 1 ||
		body.Entries[0].Message != "nasd: ready" {
		t.Fatalf("body = %+v", body)
	}

	// 空页：entries 归一 []，hasMore=false 无游标。
	store.page = SystemLogPage{Scope: "managed", Unit: "smbd.service"}
	resp = logsGet(t, svc, "?scope=managed&unit=smbd.service", "logs-admin-session")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("empty page status = %d, want 200", resp.StatusCode)
	}
	raw := map[string]any{}
	if err := json.NewDecoder(resp.Body).Decode(&raw); err != nil {
		t.Fatalf("decode empty: %v", err)
	}
	if entries, ok := raw["entries"].([]any); !ok || len(entries) != 0 {
		t.Fatalf("empty entries = %v, want a JSON array", raw["entries"])
	}
}

// TestSystemLogsTypedPassThrough:域的 typed 拒绝逐字透传（status 映射由
// errs 码表）。
func TestSystemLogsTypedPassThrough(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want int
	}{
		{"unknown scope", errs.E(errs.CodeSchemaInvalid, "logs: scope is not in the vocabulary"), http.StatusUnprocessableEntity},
		{"unlisted unit", errs.E(errs.CodeNotFound, "logs: unit is not one of the NAS's own units"), http.StatusNotFound},
		{"managed absent", errs.E(errs.CodeDependencyBlocked, "logs: managed service logs are not available"), http.StatusConflict},
	}
	for _, c := range cases {
		store := &logsFakeStore{err: c.err}
		svc := logsEnv(t, store, nil)
		if resp := logsGet(t, svc, "?scope=nas", "logs-admin-session"); resp.StatusCode != c.want {
			t.Fatalf("%s: status = %d, want %d", c.name, resp.StatusCode, c.want)
		}
	}
}
