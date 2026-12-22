package api

// account_sessions_test.go — 会话查看/单撤面的路由契约钉测
// (naslo-0t4.5.5):自助范围钉死、前缀 id 出面、撤销结果审计。

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"naslo/internal/errs"
)

type sessionManagerFake struct {
	rows     []SessionView
	revokeFn func(uid, prefix string) (bool, error)
	lastUID  string
	lastID   string
}

func (f *sessionManagerFake) ListSessions(principalUID string) ([]SessionView, error) {
	f.lastUID = principalUID
	return f.rows, nil
}

func (f *sessionManagerFake) RevokeSessionByID(principalUID, idPrefix string) (bool, error) {
	f.lastUID, f.lastID = principalUID, idPrefix
	return f.revokeFn(principalUID, idPrefix)
}

type revocationAuditFake struct {
	calls []revocationAuditCall
}

type revocationAuditCall struct {
	actor, id string
	ok        bool
}

func (f *revocationAuditFake) RecordSessionRevocation(_ context.Context, actorUID, sessionID string, ok bool, _ time.Time) {
	f.calls = append(f.calls, revocationAuditCall{actor: actorUID, id: sessionID, ok: ok})
}

func hashOf(t *testing.T, raw string) string {
	t.Helper()
	return sha256Hex(raw)
}

func newAccountSessionsServer(t *testing.T, mgr *sessionManagerFake, aud *revocationAuditFake) *httptest.Server {
	t.Helper()
	svc, err := NewAccountSessionsService(AccountSessionsDeps{
		Sessions:  sessionResolverFake{uid: "principal-1"},
		Manager:   mgr,
		Audit:     aud,
		TokenHash: sha256Hex,
	})
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(svc.Handler())
	t.Cleanup(srv.Close)
	return srv
}

// 列表:本主体 ACTIVE 会话 oldest-first;id 是 12 hex 前缀(完整哈希
// 不出面);current 精确标在本次请求的会话上。
func TestAccountSessionsList(t *testing.T) {
	current := hashOf(t, "good-session")
	other := hashOf(t, "other-session")
	issued := time.Date(2026, 10, 6, 1, 0, 0, 0, time.UTC)
	// fake 履行域面契约(oldest-first;真实现 auth.ListSessions 排序)。
	mgr := &sessionManagerFake{rows: []SessionView{
		{TokenHash: current, IssuedAt: issued, IdleExpiresAt: issued.Add(30 * time.Minute), AbsoluteExpiresAt: issued.Add(12 * time.Hour)},
		{TokenHash: other, IssuedAt: issued.Add(time.Hour), IdleExpiresAt: issued.Add(2 * time.Hour), AbsoluteExpiresAt: issued.Add(12 * time.Hour)},
	}}
	srv := newAccountSessionsServer(t, mgr, &revocationAuditFake{})

	req, _ := http.NewRequest(http.MethodGet, srv.URL+"/api/v1/account/sessions", nil)
	req.AddCookie(&http.Cookie{Name: SessionCookieName, Value: "good-session"})
	resp, err := srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("list = %d, want 200", resp.StatusCode)
	}
	if mgr.lastUID != "principal-1" {
		t.Fatalf("list scope = %q, want the cookie's principal only", mgr.lastUID)
	}
	var body struct {
		Sessions []AccountSession `json:"sessions"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatal(err)
	}
	if len(body.Sessions) != 2 {
		t.Fatalf("sessions = %d, want 2", len(body.Sessions))
	}
	// oldest-first:current(issued 更早)排前。
	if !body.Sessions[0].Current || body.Sessions[1].Current {
		t.Fatalf("current flag misplaced: %+v", body.Sessions)
	}
	for _, row := range body.Sessions {
		if len(row.ID) != accountSessionIDLen {
			t.Fatalf("session id %q is not a %d-char prefix (full hash must not leak)", row.ID, accountSessionIDLen)
		}
		if row.IssuedAt == "" || row.IdleExpiresAt == "" || row.AbsoluteExpires == "" {
			t.Fatalf("session row missing timestamps: %+v", row)
		}
	}
	if body.Sessions[0].ID != current[:accountSessionIDLen] {
		t.Fatalf("id = %q, want hash prefix", body.Sessions[0].ID)
	}
}

// 单撤:撤销命令钉死在本主体与前缀 id;成功 204 且审计记 ok=true。
func TestAccountSessionsRevoke(t *testing.T) {
	mgr := &sessionManagerFake{revokeFn: func(uid, prefix string) (bool, error) {
		if uid != "principal-1" {
			t.Errorf("revoke scope = %q, want the cookie's principal", uid)
		}
		return true, nil
	}}
	aud := &revocationAuditFake{}
	srv := newAccountSessionsServer(t, mgr, aud)

	req, _ := http.NewRequest(http.MethodDelete, srv.URL+"/api/v1/account/sessions/abc123def456", nil)
	req.AddCookie(&http.Cookie{Name: SessionCookieName, Value: "good-session"})
	resp, err := srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("revoke = %d, want 204", resp.StatusCode)
	}
	if mgr.lastID != "abc123def456" {
		t.Fatalf("revoke id = %q", mgr.lastID)
	}
	if len(aud.calls) != 1 || aud.calls[0].actor != "principal-1" || !aud.calls[0].ok {
		t.Fatalf("audit = %+v, want one OK record for principal-1", aud.calls)
	}
}

// 撤了当前会话之外不存在的 id:NOT_FOUND(不区分不存在/已失效),
// 审计如实记 ok=false。
func TestAccountSessionsRevokeUnknownIsNotFound(t *testing.T) {
	mgr := &sessionManagerFake{revokeFn: func(string, string) (bool, error) { return false, nil }}
	aud := &revocationAuditFake{}
	srv := newAccountSessionsServer(t, mgr, aud)

	req, _ := http.NewRequest(http.MethodDelete, srv.URL+"/api/v1/account/sessions/deadbeefdead", nil)
	req.AddCookie(&http.Cookie{Name: SessionCookieName, Value: "good-session"})
	resp, err := srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body := readAll(t, resp)
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusNotFound || !strings.Contains(body, "NOT_FOUND") {
		t.Fatalf("revoke unknown = %d %s, want 404 NOT_FOUND", resp.StatusCode, body)
	}
	if len(aud.calls) != 1 || aud.calls[0].ok {
		t.Fatalf("audit = %+v, want one ok=false record", aud.calls)
	}
}

// 撤销失败/歧义:typed 拒绝透传,不答 204。
func TestAccountSessionsRevokeErrorPassesThrough(t *testing.T) {
	mgr := &sessionManagerFake{revokeFn: func(string, string) (bool, error) {
		return false, errs.E(errs.CodeSchemaInvalid, "auth: session id prefix matches multiple sessions; refuse to guess")
	}}
	srv := newAccountSessionsServer(t, mgr, &revocationAuditFake{})

	req, _ := http.NewRequest(http.MethodDelete, srv.URL+"/api/v1/account/sessions/abc123def456", nil)
	req.AddCookie(&http.Cookie{Name: SessionCookieName, Value: "good-session"})
	resp, err := srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body := readAll(t, resp)
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("ambiguous revoke = %d %s, want 422", resp.StatusCode, body)
	}
}

// 会话门:无 cookie 的两条路由都 401。
func TestAccountSessionsRequireSession(t *testing.T) {
	srv := newAccountSessionsServer(t, &sessionManagerFake{}, &revocationAuditFake{})
	resp, err := srv.Client().Get(srv.URL + "/api/v1/account/sessions")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("list without cookie = %d, want 401", resp.StatusCode)
	}
	req, _ := http.NewRequest(http.MethodDelete, srv.URL+"/api/v1/account/sessions/abc123def456", nil)
	resp2, err := srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp2.Body.Close()
	if resp2.StatusCode != http.StatusUnauthorized {
		t.Fatalf("revoke without cookie = %d, want 401", resp2.StatusCode)
	}
}

// 构造期 fail-closed:四依赖缺一即拒。
func TestAccountSessionsFailClosed(t *testing.T) {
	base := AccountSessionsDeps{
		Sessions:  sessionResolverFake{},
		Manager:   &sessionManagerFake{},
		Audit:     &revocationAuditFake{},
		TokenHash: sha256Hex,
	}
	if _, err := NewAccountSessionsService(base); err != nil {
		t.Fatal(err)
	}
	for name, drop := range map[string]func(*AccountSessionsDeps){
		"sessions":  func(d *AccountSessionsDeps) { d.Sessions = nil },
		"manager":   func(d *AccountSessionsDeps) { d.Manager = nil },
		"audit":     func(d *AccountSessionsDeps) { d.Audit = nil },
		"tokenhash": func(d *AccountSessionsDeps) { d.TokenHash = nil },
	} {
		d := base
		drop(&d)
		if _, err := NewAccountSessionsService(d); !errs.Is(err, errs.CodeInternal) {
			t.Fatalf("deps without %s = %v, want typed INTERNAL", name, err)
		}
	}
}
