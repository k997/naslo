package api

// Setup wizard HTTP tests (naslo-2j9): the issue's acceptance surfaces at
// the transport edge — bootstrap success/replay/policy refusals with the
// token never echoed, session gating on every wizard step, JSON strictness
// (unknown fields, duplicate keys, body limits), the all-skip defaults
// path, and storage discovery validation. Fakes implement the consumer
// interfaces; the real domain adapters live in the assembly (cmd/nasd).

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"naslo/internal/errs"
)

const (
	validToken = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef" // 64 hex
	goodPass   = "correct horse battery staple"
	sessionTok = "sess-0123456789abcdef0123456789abcdef0123456789abcdef0123456789ab" // 64 hex
)

// --- fakes ----------------------------------------------------------------

type fakeIssuer struct {
	mu    sync.Mutex
	calls int
}

func (f *fakeIssuer) Complete(ctx context.Context, token, password string) (BootstrapOutcome, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if token != validToken {
		return BootstrapOutcome{}, errs.E(errs.CodeUnauthorized,
			"bootstrap: the presented token is not a live unclaimed bootstrap credential")
	}
	f.calls++
	if f.calls > 1 {
		return BootstrapOutcome{}, errs.E(errs.CodeUnauthorized, "bootstrap: token already consumed")
	}
	if len([]rune(password)) < 12 {
		return BootstrapOutcome{}, errs.E(errs.CodeSchemaInvalid,
			"bootstrap: password must contain at least 12 characters")
	}
	return BootstrapOutcome{Path: BootstrapPathFirstInstall, UID: "usr-admin-1", Name: "admin", SessionToken: sessionTok}, nil
}

type fakeResolver struct{ valid string }

func (f fakeResolver) ResolveSession(rawToken string, now time.Time) (SessionPrincipal, error) {
	if rawToken != f.valid {
		return SessionPrincipal{}, errs.E(errs.CodeUnauthorized, "auth: invalid session")
	}
	return SessionPrincipal{UID: "usr-admin-1", Name: "admin"}, nil
}

// fakeMultiResolver maps raw tokens to principals (the non-admin visibility
// pins need a second, non-admin session beside the bootstrap one).
type fakeMultiResolver struct{ byToken map[string]SessionPrincipal }

func (f fakeMultiResolver) ResolveSession(rawToken string, now time.Time) (SessionPrincipal, error) {
	p, ok := f.byToken[rawToken]
	if !ok {
		return SessionPrincipal{}, errs.E(errs.CodeUnauthorized, "auth: invalid session")
	}
	return p, nil
}

// adminRoleFor is the admin-role gate over a fixed uid set (the shape the
// assembly wires over identity.PrincipalRole: role read per call, no cache).
func adminRoleFor(adminUIDs ...string) func(context.Context, string) (bool, error) {
	set := map[string]bool{}
	for _, uid := range adminUIDs {
		set[uid] = true
	}
	return func(_ context.Context, uid string) (bool, error) {
		return set[uid], nil
	}
}

type fakeProber struct{ devices []StorageDevice }

func (f fakeProber) DiscoverStorage(ctx context.Context) ([]StorageDevice, error) {
	return f.devices, nil
}

func newTestService(t *testing.T) (*SetupService, *fakeIssuer) {
	t.Helper()
	issuer := &fakeIssuer{}
	svc, err := NewSetupService(SetupDeps{
		Bootstrap: issuer,
		Sessions:  fakeResolver{valid: sessionTok},
		AdminRole: adminRoleFor("usr-admin-1"),
		Storage: fakeProber{devices: []StorageDevice{
			{ID: "sda-500", Name: "sda", Type: "disk", SizeBytes: 500107862016, Model: "MODEL500"},
			{ID: "sdb-2t", Name: "sdb", Type: "disk", SizeBytes: 2000398934016, Filesystem: "ext4", Mounted: true},
		}},
		Dir: t.TempDir(),
		Now: func() time.Time { return time.Date(2026, 10, 4, 12, 0, 0, 0, time.UTC) },
	})
	if err != nil {
		t.Fatalf("NewSetupService: %v", err)
	}
	return svc, issuer
}

func do(t *testing.T, h http.Handler, method, path, body string, cookies []*http.Cookie) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	for _, c := range cookies {
		req.AddCookie(c)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func sessionCookie() *http.Cookie {
	return &http.Cookie{Name: SessionCookieName, Value: sessionTok}
}

func establish(t *testing.T, h http.Handler) *httptest.ResponseRecorder {
	t.Helper()
	rec := do(t, h, http.MethodPost, "/api/v1/setup/bootstrap",
		fmt.Sprintf(`{"token":%q,"password":%q}`, validToken, goodPass), nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("bootstrap: status = %d, body = %s", rec.Code, rec.Body.String())
	}
	return rec
}

func decodeEnvelope(t *testing.T, rec *httptest.ResponseRecorder) errs.Body {
	t.Helper()
	var env errs.Envelope
	if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
		t.Fatalf("decode error envelope %q: %v", rec.Body.String(), err)
	}
	return env.Error
}

// --- bootstrap endpoint ----------------------------------------------------

func TestBootstrapEstablishSuccess(t *testing.T) {
	svc, _ := newTestService(t)
	h := svc.Handler()
	rec := establish(t, h)

	var resp bootstrapResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if resp.Path != BootstrapPathFirstInstall || resp.UID != "usr-admin-1" || resp.Name != "admin" {
		t.Fatalf("response = %+v", resp)
	}
	if resp.SessionExpiresAt == "" {
		t.Fatal("missing sessionExpiresAt")
	}
	// Cookie flags: Secure unconditional, HttpOnly, SameSite=Strict
	// (identity-security.md §4). naslo-f10: bootstrap also issues the
	// readable naslo_csrf companion — exactly two cookies (asserted in
	// depth in csrf_test.go).
	cookies := rec.Result().Cookies()
	if len(cookies) != 2 {
		t.Fatalf("cookies = %d, want 2 (session + CSRF companion)", len(cookies))
	}
	var c *http.Cookie
	for _, sc := range cookies {
		if sc.Name == SessionCookieName {
			c = sc
		}
	}
	if c == nil {
		t.Fatalf("no %s cookie in %+v", SessionCookieName, cookies)
	}
	if c.Value != sessionTok || !c.HttpOnly || !c.Secure || c.SameSite != http.SameSiteStrictMode {
		t.Fatalf("cookie = %+v", c)
	}
	// Token hygiene: the bootstrap token and the raw session token must
	// never appear in the response body (the session token reaches the
	// client ONLY via Set-Cookie).
	body := rec.Body.String()
	if strings.Contains(body, validToken) {
		t.Fatal("bootstrap token leaked into the response body")
	}
	if strings.Contains(body, sessionTok) {
		t.Fatal("session token leaked into the response body")
	}
}

func TestBootstrapReplayRejected(t *testing.T) {
	svc, _ := newTestService(t)
	h := svc.Handler()
	establish(t, h)

	// After establishment the token path is closed: a replay of the same
	// token is refused at the wizard edge (bootstrap runs exactly once
	// per install). The one-time-claim replay semantics at the domain
	// layer (401 UNAUTHORIZED) are pinned in
	// internal/domain/identity/bootstrap (TestReplayRejected); here the
	// wizard's own gate answers first.
	rec := do(t, h, http.MethodPost, "/api/v1/setup/bootstrap",
		fmt.Sprintf(`{"token":%q,"password":%q}`, validToken, goodPass), nil)
	if rec.Code != http.StatusPreconditionRequired {
		t.Fatalf("replay status = %d, want 428", rec.Code)
	}
	// A never-valid token on an un-established wizard is refused by the
	// domain issuer: 401, the single public answer (the API never
	// echoes why).
	svc2, _ := newTestService(t)
	rec = do(t, svc2.Handler(), http.MethodPost, "/api/v1/setup/bootstrap",
		`{"token":"`+strings.Repeat("f", 64)+`","password":"`+goodPass+`"}`, nil)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("bogus token status = %d, want 401", rec.Code)
	}
	if code := decodeEnvelope(t, rec).Code; code != errs.CodeUnauthorized {
		t.Fatalf("bogus token code = %s, want UNAUTHORIZED", code)
	}
}

func TestBootstrapMalformedTokenRejectedAtEdge(t *testing.T) {
	svc, issuer := newTestService(t)
	h := svc.Handler()
	rec := do(t, h, http.MethodPost, "/api/v1/setup/bootstrap",
		`{"token":"abc","password":"`+goodPass+`"}`, nil)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("status = %d, want 422", rec.Code)
	}
	if issuer.calls != 0 {
		t.Fatalf("issuer saw %d calls, want 0 (edge-refused before the domain)", issuer.calls)
	}
}

func TestBootstrapShortPasswordRejected(t *testing.T) {
	svc, _ := newTestService(t)
	h := svc.Handler()
	rec := do(t, h, http.MethodPost, "/api/v1/setup/bootstrap",
		fmt.Sprintf(`{"token":%q,"password":"short"}`, validToken), nil)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("status = %d, want 422", rec.Code)
	}
}

func TestBootstrapRequiresJSONBody(t *testing.T) {
	svc, _ := newTestService(t)
	h := svc.Handler()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/setup/bootstrap", strings.NewReader("{}"))
	req.Header.Set("Content-Type", "text/plain")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnsupportedMediaType {
		t.Fatalf("status = %d, want 415", rec.Code)
	}
}

func TestSetupStateUsesStrictJSON(t *testing.T) {
	svc, _ := newTestService(t)
	h := svc.Handler()
	establish(t, h)

	t.Run("unknown field", func(t *testing.T) {
		rec := do(t, h, http.MethodPost, "/api/v1/setup/nas",
			`{"name":"x","bogus":true}`, []*http.Cookie{sessionCookie()})
		if rec.Code != http.StatusUnprocessableEntity {
			t.Fatalf("status = %d, want 422", rec.Code)
		}
		if code := decodeEnvelope(t, rec).Code; code != errs.CodeSchemaInvalid {
			t.Fatalf("code = %s, want SCHEMA_INVALID", code)
		}
	})
	t.Run("duplicate key", func(t *testing.T) {
		rec := do(t, h, http.MethodPost, "/api/v1/setup/nas",
			`{"name":"a","name":"b"}`, []*http.Cookie{sessionCookie()})
		if rec.Code != http.StatusUnprocessableEntity {
			t.Fatalf("status = %d, want 422", rec.Code)
		}
	})
}

func TestSetupBodyTooLarge(t *testing.T) {
	svc, _ := newTestService(t)
	h := svc.Handler()
	establish(t, h)
	oversize := `{"name":"` + strings.Repeat("x", MaxSetupBodyBytes) + `"}`
	rec := do(t, h, http.MethodPost, "/api/v1/setup/nas", oversize, []*http.Cookie{sessionCookie()})
	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("status = %d, want 413", rec.Code)
	}
}

// --- session gating ----------------------------------------------------------

func TestWizardStepsRequireSession(t *testing.T) {
	svc, _ := newTestService(t)
	h := svc.Handler()
	for _, spec := range []struct{ method, path, body string }{
		{http.MethodGet, "/api/v1/setup", ""},
		{http.MethodPost, "/api/v1/setup/nas", `{"name":"x"}`},
		{http.MethodPost, "/api/v1/setup/timezone", `{"timezone":"UTC"}`},
		{http.MethodPost, "/api/v1/setup/network", `{"mode":"dhcp"}`},
		{http.MethodGet, "/api/v1/setup/storage", ""},
		{http.MethodPost, "/api/v1/setup/storage", `{"device":"sda-500"}`},
		{http.MethodPost, "/api/v1/setup/complete", `{}`},
	} {
		rec := do(t, h, spec.method, spec.path, spec.body, nil)
		if rec.Code != http.StatusUnauthorized {
			t.Errorf("%s %s without session: status = %d, want 401", spec.method, spec.path, rec.Code)
		}
	}
	// An invalid session token is refused the same way.
	rec := do(t, h, http.MethodGet, "/api/v1/setup", "",
		[]*http.Cookie{{Name: SessionCookieName, Value: "not-a-session"}})
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", rec.Code)
	}
}

// TestWizard401WordForensic (naslo-p65m):向导 401 词形的取证钉。词形不是
// 承诺契约(wire 层只钉码/信封/门序,见 wire_shape_pin_test.go 文件头);
// 这里逐字钉 "setup: wizard session required" 是取证——withAuthMessage 的
// 向导特例是刻意的产品行为(向导窗口内的 401 与登录 401 可区分),静默
// 退化成通用词形会丢掉排障线索,取证钉留在 handler 测试而非 wire 层。
func TestWizard401WordForensic(t *testing.T) {
	svc, _ := newTestService(t)
	h := svc.Handler()
	rec := do(t, h, http.MethodGet, "/api/v1/setup", "", nil)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", rec.Code)
	}
	if body := decodeEnvelope(t, rec); body.Code != errs.CodeUnauthorized || body.Message != "setup: wizard session required" {
		t.Fatalf("wizard 401 = %s/%q, want UNAUTHORIZED with the wizard-specific word (forensic pin)", body.Code, body.Message)
	}
}

// normalSessionTok is the non-admin session token of the visibility pins.
const normalSessionTok = "sess-normal-0123456789abcdef0123456789abcdef0123"

// TestWizardWriteStepsRequireAdminRole (naslo-o7qc):向导写步骤是宿主写面,
// 与全仓管理写面同一纪律(admin_gate_test.go 样板)——会话门之后叠 admin
// 角色门,次序 = 会话 → 角色 → 向导状态/形状。向导窗口内可能存在非 admin
// 会话(identity 管理面不受向导状态约束),该会话不得回答步骤、快速创建
// 或收口向导。读面不收窄:非 admin GET /api/v1/setup 仍是剥除后的 200
// (naslo-w1n3);bootstrap/public-state 不在本钉范围。
func TestWizardWriteStepsRequireAdminRole(t *testing.T) {
	build := func() (*SetupService, http.Handler) {
		t.Helper()
		svc, err := NewSetupService(SetupDeps{
			Bootstrap: &fakeIssuer{},
			Sessions: fakeMultiResolver{byToken: map[string]SessionPrincipal{
				sessionTok:       {UID: "usr-admin-1", Name: "admin"},
				normalSessionTok: {UID: "usr-normal-1", Name: "norma"},
			}},
			AdminRole: adminRoleFor("usr-admin-1"),
			Storage: fakeProber{devices: []StorageDevice{
				{ID: "sda-500", Name: "sda", Type: "disk", SizeBytes: 500107862016},
			}},
			Dir: t.TempDir(),
			Now: func() time.Time { return time.Date(2026, 10, 4, 12, 0, 0, 0, time.UTC) },
		})
		if err != nil {
			t.Fatalf("NewSetupService: %v", err)
		}
		return svc, svc.Handler()
	}
	const msg = "setup: wizard write steps require the admin role"
	svc, h := build()
	establish(t, h) // bootstrap 已完成:向导窗口打开

	// 会话门先于一切:无会话(角色门在拒)→ 401,不是 403。
	if rec := t80Do(t, h, http.MethodPost, "/api/v1/setup/storage", `{"skip":true}`, ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("no session = %d, want 401 (会话门 → 角色门)", rec.Code)
	}

	// 无角色非 admin 会话 POST storage:403(本钉的主腿)。
	t80AssertVerbatim403(t, t80Do(t, h, http.MethodPost, "/api/v1/setup/storage", `{"skip":true}`, normalSessionTok), msg)

	// 门次序:会话在、角色拒、形状坏(unknown field 本应 422)→ 403。
	t80AssertVerbatim403(t, t80Do(t, h, http.MethodPost, "/api/v1/setup/storage", `{"bogus":1}`, normalSessionTok), msg)

	// 无角色逐字 403 扫写步骤全端点;状态文档零写入。
	for _, tc := range []struct{ method, path, body string }{
		{http.MethodPost, "/api/v1/setup/nas", `{"name":"hijacked"}`},
		{http.MethodPost, "/api/v1/setup/timezone", `{"timezone":"UTC"}`},
		{http.MethodPost, "/api/v1/setup/network", `{"mode":"dhcp"}`},
		{http.MethodPost, "/api/v1/setup/storage", `{"skip":true}`},
		{http.MethodPost, "/api/v1/setup/storage-space", `{"spaceUid":"sp-media"}`},
		{http.MethodPost, "/api/v1/setup/complete", `{}`},
	} {
		t80AssertVerbatim403(t, t80Do(t, h, tc.method, tc.path, tc.body, normalSessionTok), msg)
	}
	st, err := svc.state.Load()
	if err != nil {
		t.Fatalf("load state: %v", err)
	}
	if st.NASName.Source != "" || st.Storage.Source != "" ||
		st.StorageSpace.Source != "" || st.Completed {
		t.Fatalf("denied writes mutated the wizard state: %+v", st)
	}

	// 角色门在向导状态门之前:未 bootstrap 的向导上非 admin 写 → 403,不是 428。
	_, fresh := build()
	t80AssertVerbatim403(t, t80Do(t, fresh, http.MethodPost, "/api/v1/setup/storage", `{"skip":true}`, normalSessionTok), msg)

	// 读面在拒绝门下照常:非 admin GET 仍是剥除后的 200(adminUid/adminName 不出现)。
	rec := t80Do(t, h, http.MethodGet, "/api/v1/setup", "", normalSessionTok)
	if rec.Code != http.StatusOK {
		t.Fatalf("non-admin GET under denied gate = %d, want 200 (读面不收窄)", rec.Code)
	}
	for _, leak := range []string{"adminUid", "adminName", "usr-admin-1"} {
		if strings.Contains(rec.Body.String(), leak) {
			t.Fatalf("non-admin GET leaks %q: %s", leak, rec.Body.String())
		}
	}

	// admin 过:门放行后步骤照常记录。
	if rec := t80Do(t, h, http.MethodPost, "/api/v1/setup/storage", `{"skip":true}`, sessionTok); rec.Code != http.StatusOK {
		t.Fatalf("allowed storage step = %d, want 200 (surface reached): %s", rec.Code, rec.Body.String())
	}
	st, err = svc.state.Load()
	if err != nil {
		t.Fatalf("load state: %v", err)
	}
	if st.Storage != (StorageStep{Source: StepSourceSkipped}) {
		t.Fatalf("allowed step did not record: %+v", st.Storage)
	}

	// 权威读失败 typed 上抛(fail-closed):读失败绝不折成 403「非管理员」
	// 或放行,与 stateForCaller 同裁决。
	failSvc, err := NewSetupService(SetupDeps{
		Bootstrap: &fakeIssuer{},
		Sessions: fakeMultiResolver{byToken: map[string]SessionPrincipal{
			sessionTok: {UID: "usr-admin-1", Name: "admin"},
		}},
		AdminRole: func(context.Context, string) (bool, error) {
			return false, errs.E(errs.CodeInternal, "authority read failed")
		},
		Dir: t.TempDir(),
	})
	if err != nil {
		t.Fatalf("NewSetupService: %v", err)
	}
	failH := failSvc.Handler()
	establish(t, failH)
	if rec := t80Do(t, failH, http.MethodPost, "/api/v1/setup/storage", `{"skip":true}`, sessionTok); rec.Code != errs.CodeInternal.HTTPStatus() {
		t.Fatalf("authority read failure = %d, want %d (fail-closed, not folded)", rec.Code, errs.CodeInternal.HTTPStatus())
	}
}

// TestSetupStateHidesAdminIdentityFromNonAdmin (naslo-w1n3): the wizard
// state document records the administrator's identity — the login name the
// login face's anti-enumeration design protects (auth.go header note (4)).
// Any session therefore gets the state with adminUid/adminName redacted;
// only the admin's view stays full. The anonymous public-state probe keeps
// answering a single boolean (the pre-login wizard-first scenario is
// untouched — it never carried the identity).
func TestSetupStateHidesAdminIdentityFromNonAdmin(t *testing.T) {
	issuer := &fakeIssuer{}
	svc, err := NewSetupService(SetupDeps{
		Bootstrap: issuer,
		Sessions: fakeMultiResolver{byToken: map[string]SessionPrincipal{
			sessionTok:       {UID: "usr-admin-1", Name: "admin"},
			normalSessionTok: {UID: "usr-normal-1", Name: "norma"},
		}},
		AdminRole: adminRoleFor("usr-admin-1"),
		Dir:       t.TempDir(),
		Now:       func() time.Time { return time.Date(2026, 10, 4, 12, 0, 0, 0, time.UTC) },
	})
	if err != nil {
		t.Fatalf("NewSetupService: %v", err)
	}
	h := svc.Handler()
	establish(t, h) // records AdminUID=usr-admin-1, AdminName=admin
	adminCookie := []*http.Cookie{sessionCookie()}
	normalCookie := []*http.Cookie{{Name: SessionCookieName, Value: normalSessionTok}}

	t.Run("admin sees the recorded identity", func(t *testing.T) {
		rec := do(t, h, http.MethodGet, "/api/v1/setup", "", adminCookie)
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200", rec.Code)
		}
		body := rec.Body.String()
		if !strings.Contains(body, `"adminUid":"usr-admin-1"`) || !strings.Contains(body, `"adminName":"admin"`) {
			t.Fatalf("admin view lost the recorded identity: %s", body)
		}
		// naslo-8rqx:调用方自己的产品角色随状态读面投影(admin → ADMIN)。
		if !strings.Contains(body, `"role":"ADMIN"`) {
			t.Fatalf("admin view lost the caller role: %s", body)
		}
	})

	t.Run("non-admin GET answers the state without the admin identity", func(t *testing.T) {
		rec := do(t, h, http.MethodGet, "/api/v1/setup", "", normalCookie)
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200 (redaction, not refusal): %s", rec.Code, rec.Body.String())
		}
		body := rec.Body.String()
		for _, leak := range []string{"adminUid", "adminName", "usr-admin-1"} {
			if strings.Contains(body, leak) {
				t.Fatalf("non-admin view leaks %q: %s", leak, body)
			}
		}
		// naslo-8rqx:非 admin 会话读自己的角色(普通用户 → USER,两值
		// 词汇,没有第三个词);这是 boot 读面的主体角色事实源。
		if !strings.Contains(body, `"role":"USER"`) {
			t.Fatalf("non-admin view lost its own role: %s", body)
		}
	})

	t.Run("non-admin step writes are refused by the admin gate", func(t *testing.T) {
		// naslo-o7qc:写步骤收 admin 角色门后,非 admin 会话不再有「步骤
		// 回答」这一形体——403,剥除逻辑对写面回答成为不可达的纵深
		// (stateForCaller 仍守 GET/complete 回答)。
		rec := do(t, h, http.MethodPost, "/api/v1/setup/nas", `{"name":"studio-nas"}`, normalCookie)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("status = %d, want 403 (admin gate on wizard write steps)", rec.Code)
		}
	})

	t.Run("admin step answers keep the full state", func(t *testing.T) {
		rec := do(t, h, http.MethodPost, "/api/v1/setup/storage", `{"skip":true}`, adminCookie)
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200", rec.Code)
		}
		if body := rec.Body.String(); !strings.Contains(body, `"adminName":"admin"`) {
			t.Fatalf("admin step answer lost the recorded identity: %s", body)
		}
	})

	t.Run("authority read failure refuses typed, never guesses", func(t *testing.T) {
		svc, err := NewSetupService(SetupDeps{
			Bootstrap: &fakeIssuer{},
			Sessions: fakeMultiResolver{byToken: map[string]SessionPrincipal{
				sessionTok: {UID: "usr-admin-1", Name: "admin"},
			}},
			AdminRole: func(context.Context, string) (bool, error) {
				return false, errs.E(errs.CodeInternal, "authority read failed")
			},
			Dir: t.TempDir(),
		})
		if err != nil {
			t.Fatalf("NewSetupService: %v", err)
		}
		h := svc.Handler()
		establish(t, h)
		rec := do(t, h, http.MethodGet, "/api/v1/setup", "", adminCookie)
		if rec.Code != errs.CodeInternal.HTTPStatus() {
			t.Fatalf("status = %d, want %d (fail-closed)", rec.Code, errs.CodeInternal.HTTPStatus())
		}
	})

	t.Run("construction refuses an unwired admin gate", func(t *testing.T) {
		if _, err := NewSetupService(SetupDeps{
			Bootstrap: &fakeIssuer{},
			Sessions:  fakeResolver{valid: sessionTok},
			Dir:       t.TempDir(),
		}); !errs.Is(err, errs.CodeInternal) {
			t.Fatalf("err = %v, want typed INTERNAL", err)
		}
	})
}

// TestSetupStateRoleIsProjectionOnlyNeverPersisted(naslo-8rqx):Role 是
// 逐请求的调用方投影,不是向导状态文档的事实——步骤写入落盘后,盘上
// 文档不得含 role 字段(写后必观察:读回实际文件,不信内存);fresh
// Load 读到空串。
func TestSetupStateRoleIsProjectionOnlyNeverPersisted(t *testing.T) {
	dir := t.TempDir()
	svc, err := NewSetupService(SetupDeps{
		Bootstrap: &fakeIssuer{},
		Sessions:  fakeResolver{valid: sessionTok},
		AdminRole: adminRoleFor("usr-admin-1"),
		Dir:       dir,
		Now:       func() time.Time { return time.Date(2026, 10, 4, 12, 0, 0, 0, time.UTC) },
	})
	if err != nil {
		t.Fatalf("NewSetupService: %v", err)
	}
	h := svc.Handler()
	establish(t, h) // records the admin identity
	rec := do(t, h, http.MethodPost, "/api/v1/setup/nas", `{"name":"studio-nas"}`, []*http.Cookie{sessionCookie()})
	if rec.Code != http.StatusOK {
		t.Fatalf("nas step = %d (body %s)", rec.Code, rec.Body.String())
	}
	// 步骤回答带投影(会话是 admin → ADMIN)……
	if body := rec.Body.String(); !strings.Contains(body, `"role":"ADMIN"`) {
		t.Fatalf("step answer lost the caller role: %s", body)
	}
	// ……但盘上文档只有向导事实:role 不得被持久化。
	data, err := os.ReadFile(filepath.Join(dir, SetupStateFileName))
	if err != nil {
		t.Fatalf("read %s: %v", SetupStateFileName, err)
	}
	if strings.Contains(string(data), "role") {
		t.Fatalf("role leaked into the persisted state document: %s", data)
	}
	st, err := svc.state.Load()
	if err != nil {
		t.Fatalf("reload: %v", err)
	}
	if st.Role != "" {
		t.Fatalf("fresh Load = %q, want empty (projection never persists)", st.Role)
	}
}

// --- deployment-appropriate steps (naslo-7unim) ------------------------------

// newNoManagerService builds the wizard a Core-only deployment gets: no
// Manager plane and no storage prober (contentcore wiring.go's
// cfg.Manager == nil shape). Every other dependency matches newTestService.
func newNoManagerService(t *testing.T) *SetupService {
	t.Helper()
	svc, err := NewSetupService(SetupDeps{
		Bootstrap:      &fakeIssuer{},
		Sessions:       fakeResolver{valid: sessionTok},
		AdminRole:      adminRoleFor("usr-admin-1"),
		NoManagerPlane: true,
		Dir:            t.TempDir(),
		Now:            func() time.Time { return time.Date(2026, 10, 4, 12, 0, 0, 0, time.UTC) },
	})
	if err != nil {
		t.Fatalf("NewSetupService: %v", err)
	}
	return svc
}

// TestStateProjectsUnavailableSteps is the read face of the §13 trimming:
// a Core-only deployment's state document names the steps it does not
// provide, so the client renders exactly what the server can honour.
func TestStateProjectsUnavailableSteps(t *testing.T) {
	svc := newNoManagerService(t)
	h := svc.Handler()
	establish(t, h)
	rec := do(t, h, http.MethodGet, "/api/v1/setup", "", []*http.Cookie{sessionCookie()})
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body %s", rec.Code, rec.Body.String())
	}
	var st SetupState
	if err := json.Unmarshal(rec.Body.Bytes(), &st); err != nil {
		t.Fatalf("decode: %v", err)
	}
	// naslo-w7pju 部署矩阵:timezone/network 是 manager 条件步——core-only
	// 裁剪进投影;manager 部署(newTestService)不出现(下一段钉)。
	// naslo-q0k1t 存储单一入口:storageSpace 两种形态都在场(不再裁);
	// storage 的发现腿看 prober(newNoManagerService 未注入 → 裁)。
	want := []string{WizardStepStorage, WizardStepTimezone, WizardStepNetwork, WizardStepUsers}
	if strings.Join(st.UnavailableSteps, ",") != strings.Join(want, ",") {
		t.Fatalf("unavailableSteps = %v, want %v", st.UnavailableSteps, want)
	}
}

// TestManagerDeploymentKeepsTimezoneNetworkAvailable (naslo-w7pju): the
// manager deployment's projection never names timezone/network — they are
// answerable steps there.
func TestManagerDeploymentKeepsTimezoneNetworkAvailable(t *testing.T) {
	svc, _ := newTestService(t)
	h := svc.Handler()
	establish(t, h)
	rec := do(t, h, http.MethodGet, "/api/v1/setup", "", []*http.Cookie{sessionCookie()})
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body %s", rec.Code, rec.Body.String())
	}
	var st SetupState
	if err := json.Unmarshal(rec.Body.Bytes(), &st); err != nil {
		t.Fatalf("decode: %v", err)
	}
	for _, k := range st.UnavailableSteps {
		if k == WizardStepTimezone || k == WizardStepNetwork {
			t.Fatalf("manager deployment must keep %s available: %v", k, st.UnavailableSteps)
		}
	}
}

// TestUnavailableStepsNeverPersist mirrors TestSetupStateRoleIsProjectionOnly…:
// the trimming is a per-request assembly fact, never a wizard document fact.
func TestUnavailableStepsNeverPersist(t *testing.T) {
	dir := t.TempDir()
	svc, err := NewSetupService(SetupDeps{
		Bootstrap:      &fakeIssuer{},
		Sessions:       fakeResolver{valid: sessionTok},
		AdminRole:      adminRoleFor("usr-admin-1"),
		NoManagerPlane: true,
		Dir:            dir,
		Now:            func() time.Time { return time.Date(2026, 10, 4, 12, 0, 0, 0, time.UTC) },
	})
	if err != nil {
		t.Fatalf("NewSetupService: %v", err)
	}
	h := svc.Handler()
	establish(t, h)
	if rec := do(t, h, http.MethodPost, "/api/v1/setup/nas", `{"name":"core-nas"}`, []*http.Cookie{sessionCookie()}); rec.Code != http.StatusOK {
		t.Fatalf("nas step = %d (body %s)", rec.Code, rec.Body.String())
	}
	data, err := os.ReadFile(filepath.Join(dir, SetupStateFileName))
	if err != nil {
		t.Fatalf("read %s: %v", SetupStateFileName, err)
	}
	if strings.Contains(string(data), "unavailableSteps") {
		t.Fatalf("unavailableSteps leaked into the persisted state document: %s", data)
	}
	st, err := svc.state.Load()
	if err != nil {
		t.Fatalf("reload: %v", err)
	}
	if len(st.UnavailableSteps) != 0 {
		t.Fatalf("fresh Load carries %v, want empty (projection never persists)", st.UnavailableSteps)
	}
}

// TestCompleteIgnoresUnavailableSteps: the completion gate must not demand
// answers to steps this deployment never asked. The trimmed steps' state
// fields stay zero-valued — no SKIPPED face is invented for them.
func TestCompleteIgnoresUnavailableSteps(t *testing.T) {
	svc := newNoManagerService(t)
	h := svc.Handler()
	establish(t, h)
	cookie := []*http.Cookie{sessionCookie()}

	// Only the available steps are answered.
	for _, spec := range []struct{ path, body string }{
		{"/api/v1/setup/nas", `{"name":"core-nas"}`},
	} {
		if rec := do(t, h, http.MethodPost, spec.path, spec.body, cookie); rec.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", spec.path, rec.Code, rec.Body.String())
		}
	}
	rec := do(t, h, http.MethodPost, "/api/v1/setup/complete", `{}`, cookie)
	if rec.Code != http.StatusOK {
		t.Fatalf("complete = %d, want 200 (the trimmed steps are not questions): %s", rec.Code, rec.Body.String())
	}
	var done struct {
		State          SetupState `json:"state"`
		DefaultApplied []string   `json:"defaultApplied"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &done); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if !done.State.Completed {
		t.Fatal("wizard not completed")
	}
	if done.State.NASName != (Step{Source: StepSourceSet, Value: "core-nas"}) {
		t.Fatalf("nasName = %+v", done.State.NASName)
	}
	// timezone/network hold no face (naslo-39jx1): the wizard no longer
	// asks them in any deployment form — zero value, never defaulted, and
	// a pre-existing record is never erased (纪律 8).
	if done.State.Timezone != (Step{}) {
		t.Fatalf("timezone = %+v, want the zero value (the step no longer exists)", done.State.Timezone)
	}
	if done.State.Network != (NetworkStep{}) {
		t.Fatalf("network = %+v, want the zero value (the step no longer exists)", done.State.Network)
	}
	if done.State.Storage != (StorageStep{}) {
		t.Fatalf("storage = %+v, want the zero value (the step was never asked)", done.State.Storage)
	}
	// storageSpace 在一切形态在场(naslo-q0k1t 存储单一入口):未作答的
	// 可选步在完成时记 SKIPPED(§20 的「没有创建空间」事实脸)。
	if done.State.StorageSpace != (StorageSpaceStep{Source: StepSourceSkipped}) {
		t.Fatalf("storageSpace = %+v, want SKIPPED (the optional step's no-answer face)", done.State.StorageSpace)
	}
	if len(done.DefaultApplied) != 0 {
		t.Fatalf("defaultApplied = %v, want empty (nothing defaulted)", done.DefaultApplied)
	}
}

// TestCompleteKeepsRecordedTrimmedStep: a step recorded BEFORE the
// deployment shape changed (e.g. an install migrated from a Manager
// deployment) is a fact; completion must neither demand a new answer nor
// erase the old one.
func TestCompleteKeepsRecordedTrimmedStep(t *testing.T) {
	svc := newNoManagerService(t)
	h := svc.Handler()
	establish(t, h)
	cookie := []*http.Cookie{sessionCookie()}

	// The write face is GONE (naslo-39jx1: the steps left the wire with the
	// wizard) — a legacy record can only arrive as an old setup.json. Plant
	// one through the store: completion must neither demand a new answer
	// nor erase the old fact (纪律 8).
	if err := svc.state.Update(func(st *SetupState) error {
		st.Network = NetworkStep{Source: StepSourceSet, Mode: "dhcp"}
		st.Timezone = Step{Source: StepSourceSet, Value: "Asia/Shanghai"}
		return nil
	}); err != nil {
		t.Fatalf("plant legacy records: %v", err)
	}
	rec := do(t, h, http.MethodPost, "/api/v1/setup/complete", `{"applyDefaults":true}`, cookie)
	if rec.Code != http.StatusOK {
		t.Fatalf("complete = %d %s", rec.Code, rec.Body.String())
	}
	var done struct {
		State          SetupState `json:"state"`
		DefaultApplied []string   `json:"defaultApplied"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &done); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if done.State.Network != (NetworkStep{Source: StepSourceSet, Mode: "dhcp"}) {
		t.Fatalf("network = %+v, want the recorded SET step preserved", done.State.Network)
	}
	if done.State.Timezone != (Step{Source: StepSourceSet, Value: "Asia/Shanghai"}) {
		t.Fatalf("timezone = %+v, want the recorded SET step preserved", done.State.Timezone)
	}
	if got := strings.Join(done.DefaultApplied, ","); got != "nasName" {
		t.Fatalf("defaultApplied = %q, want only the AVAILABLE unanswered steps", got)
	}
}

// TestCompleteApplyDefaults is the one-click path: an operator who wants the
// wizard over now says so once, and every AVAILABLE unanswered step lands
// DEFAULT in the same honesty ledger the per-step skip path feeds.
func TestCompleteApplyDefaults(t *testing.T) {
	svc := newNoManagerService(t)
	h := svc.Handler()
	establish(t, h)
	rec := do(t, h, http.MethodPost, "/api/v1/setup/complete", `{"applyDefaults":true}`, []*http.Cookie{sessionCookie()})
	if rec.Code != http.StatusOK {
		t.Fatalf("complete = %d, want 200: %s", rec.Code, rec.Body.String())
	}
	var done struct {
		State          SetupState `json:"state"`
		DefaultApplied []string   `json:"defaultApplied"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &done); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if !done.State.Completed {
		t.Fatal("wizard not completed")
	}
	if done.State.NASName != (Step{Source: StepSourceDefault, Value: DefaultNASName}) {
		t.Fatalf("nasName = %+v", done.State.NASName)
	}
	if got := strings.Join(done.DefaultApplied, ","); got != "nasName" {
		t.Fatalf("defaultApplied = %q, want nasName (the only value default left)", got)
	}
	// Trimmed steps (tz/net, naslo-w7pju) stay face-less even on the
	// shortcut path; the space step wears its §20 SKIPPED no-answer face in
	// every form (naslo-q0k1t 存储单一入口).
	if done.State.Timezone != (Step{}) || done.State.Network != (NetworkStep{}) ||
		done.State.Storage != (StorageStep{}) {
		t.Fatalf("trimmed steps acquired a face: tz=%+v network=%+v storage=%+v",
			done.State.Timezone, done.State.Network, done.State.Storage)
	}
	if done.State.StorageSpace != (StorageSpaceStep{Source: StepSourceSkipped}) {
		t.Fatalf("storageSpace = %+v, want SKIPPED (the optional step's no-answer face)", done.State.StorageSpace)
	}
}

// TestCompleteApplyDefaultsOnFullDeployment pins the same shortcut on a
// Manager deployment: all four value-bearing steps default, storage records
// its explicit no-device SKIPPED (no default device exists).
func TestCompleteApplyDefaultsOnFullDeployment(t *testing.T) {
	svc, _ := newTestService(t) // Storage prober wired, Manager plane present
	h := svc.Handler()
	establish(t, h)
	rec := do(t, h, http.MethodPost, "/api/v1/setup/complete", `{"applyDefaults":true}`, []*http.Cookie{sessionCookie()})
	if rec.Code != http.StatusOK {
		t.Fatalf("complete = %d, want 200: %s", rec.Code, rec.Body.String())
	}
	var done struct {
		State          SetupState `json:"state"`
		DefaultApplied []string   `json:"defaultApplied"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &done); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if got := strings.Join(done.DefaultApplied, ","); got != "nasName,timezone,network" {
		t.Fatalf("defaultApplied = %q, want nasName,timezone,network (manager deployment, naslo-w7pju)", got)
	}
	if done.State.Storage != (StorageStep{Source: StepSourceSkipped}) {
		t.Fatalf("storage = %+v, want SKIPPED (no default device exists)", done.State.Storage)
	}
}

func TestSetupPublicStateAnonymous(t *testing.T) {
	svc, _ := newTestService(t)
	h := svc.Handler()

	// Fresh install (no setup.json → PENDING): the anonymous probe answers
	// 200 and the body is exactly one boolean — no state document, no admin
	// name, nothing leaks to unauthenticated callers (naslo-fwob).
	rec := do(t, h, http.MethodGet, "/api/v1/setup/public-state", "", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200, body %s", rec.Code, rec.Body.String())
	}
	dec := json.NewDecoder(rec.Body)
	dec.DisallowUnknownFields()
	var body struct {
		Initialized bool `json:"initialized"`
	}
	if err := dec.Decode(&body); err != nil {
		t.Fatalf("body %s: %v", rec.Body.String(), err)
	}
	if dec.More() {
		t.Fatalf("body %s: trailing data after the single boolean", rec.Body.String())
	}
	if body.Initialized {
		t.Fatalf("fresh install reported initialized = true")
	}

	// The probe reflects persisted Completed without ever holding a session.
	if err := svc.state.Update(func(st *SetupState) error {
		st.Completed = true
		return nil
	}); err != nil {
		t.Fatalf("state update: %v", err)
	}
	rec = do(t, h, http.MethodGet, "/api/v1/setup/public-state", "", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	dec = json.NewDecoder(rec.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&body); err != nil {
		t.Fatalf("body %s: %v", rec.Body.String(), err)
	}
	if !body.Initialized {
		t.Fatalf("completed wizard reported initialized = false")
	}
}

func TestWizardStepsBeforeBootstrapRefused(t *testing.T) {
	// A session exists (the resolver only checks the token) but the
	// wizard's bootstrap act has not run: steps refuse 428.
	svc, _ := newTestService(t)
	h := svc.Handler()
	rec := do(t, h, http.MethodPost, "/api/v1/setup/nas",
		`{"name":"early"}`, []*http.Cookie{sessionCookie()})
	if rec.Code != http.StatusPreconditionRequired {
		t.Fatalf("status = %d, want 428", rec.Code)
	}
}

// --- wizard steps -------------------------------------------------------------

func TestWizardHappyPathRecordsEveryStep(t *testing.T) {
	svc, _ := newTestService(t)
	h := svc.Handler()
	establish(t, h)
	cookie := []*http.Cookie{sessionCookie()}

	rec := do(t, h, http.MethodPost, "/api/v1/setup/nas", `{"name":"studio-nas"}`, cookie)
	if rec.Code != http.StatusOK {
		t.Fatalf("nas: %d %s", rec.Code, rec.Body.String())
	}
	rec = do(t, h, http.MethodPost, "/api/v1/setup/timezone", `{"timezone":"Asia/Shanghai"}`, cookie)
	if rec.Code != http.StatusOK {
		t.Fatalf("timezone: %d %s", rec.Code, rec.Body.String())
	}
	rec = do(t, h, http.MethodPost, "/api/v1/setup/network",
		`{"mode":"dhcp","address":"192.168.1.10"}`, cookie)
	if rec.Code != http.StatusOK {
		t.Fatalf("network: %d %s", rec.Code, rec.Body.String())
	}
	rec = do(t, h, http.MethodGet, "/api/v1/setup/storage", "", cookie)
	if rec.Code != http.StatusOK {
		t.Fatalf("storage list: %d", rec.Code)
	}
	var listing struct {
		Devices []StorageDevice `json:"devices"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &listing); err != nil {
		t.Fatalf("decode listing: %v", err)
	}
	if len(listing.Devices) != 2 {
		t.Fatalf("devices = %d, want 2", len(listing.Devices))
	}
	rec = do(t, h, http.MethodPost, "/api/v1/setup/storage", `{"device":"sda-500"}`, cookie)
	if rec.Code != http.StatusOK {
		t.Fatalf("storage choose: %d %s", rec.Code, rec.Body.String())
	}

	rec = do(t, h, http.MethodPost, "/api/v1/setup/complete", `{}`, cookie)
	if rec.Code != http.StatusOK {
		t.Fatalf("complete: %d %s", rec.Code, rec.Body.String())
	}
	// 空账本是 [] 不是 null(线形钉:全部步骤显式作答时 applied 为空,
	// nil slice 的 JSON 形状会破消费方的数组合约)。
	if !strings.Contains(rec.Body.String(), `"defaultApplied":[]`) {
		t.Fatalf("defaultApplied body = %s, want the [] shape", rec.Body.String())
	}
	var done struct {
		State          SetupState `json:"state"`
		DefaultApplied []string   `json:"defaultApplied"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &done); err != nil {
		t.Fatalf("decode complete: %v", err)
	}
	if !done.State.Completed || done.State.CompletedAt == "" {
		t.Fatalf("state after complete = %+v", done.State)
	}
	if done.State.NASName != (Step{Source: StepSourceSet, Value: "studio-nas"}) {
		t.Fatalf("nasName = %+v", done.State.NASName)
	}
	if done.State.Timezone != (Step{Source: StepSourceSet, Value: "Asia/Shanghai"}) {
		t.Fatalf("timezone = %+v", done.State.Timezone)
	}
	if done.State.Network != (NetworkStep{Source: StepSourceSet, Mode: "dhcp", Address: "192.168.1.10"}) {
		t.Fatalf("network = %+v", done.State.Network)
	}
	if len(done.DefaultApplied) != 0 {
		t.Fatalf("defaults applied on an all-set wizard: %v", done.DefaultApplied)
	}
}

// TestWizardAllSkipped is acceptance item 4: with every wizard step
// explicitly skipped, the wizard completes on the default-value path.
func TestWizardAllSkipped(t *testing.T) {
	svc, _ := newTestService(t)
	h := svc.Handler()
	establish(t, h)
	cookie := []*http.Cookie{sessionCookie()}

	for _, spec := range []struct{ path, body string }{
		{"/api/v1/setup/nas", `{"skip":true}`},
		{"/api/v1/setup/timezone", `{"skip":true}`},
		{"/api/v1/setup/network", `{"skip":true}`},
		{"/api/v1/setup/storage", `{"skip":true}`},
	} {
		rec := do(t, h, http.MethodPost, spec.path, spec.body, cookie)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s skip: status = %d %s", spec.path, rec.Code, rec.Body.String())
		}
	}
	rec := do(t, h, http.MethodPost, "/api/v1/setup/complete", `{}`, cookie)
	if rec.Code != http.StatusOK {
		t.Fatalf("complete: status = %d %s", rec.Code, rec.Body.String())
	}
	var done struct {
		State          SetupState `json:"state"`
		DefaultApplied []string   `json:"defaultApplied"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &done); err != nil {
		t.Fatalf("decode complete: %v", err)
	}
	if !done.State.Completed {
		t.Fatal("wizard not completed")
	}
	if done.State.NASName != (Step{Source: StepSourceDefault, Value: DefaultNASName}) {
		t.Fatalf("nasName = %+v, want default %q", done.State.NASName, DefaultNASName)
	}
	if done.State.Timezone != (Step{Source: StepSourceDefault, Value: DefaultTimezone}) {
		t.Fatalf("timezone = %+v", done.State.Timezone)
	}
	if done.State.Network != (NetworkStep{Source: StepSourceDefault, Mode: DefaultNetMode}) {
		t.Fatalf("network = %+v", done.State.Network)
	}
	if done.State.Storage != (StorageStep{Source: StepSourceSkipped}) {
		t.Fatalf("storage = %+v, want SKIPPED", done.State.Storage)
	}
	if len(done.DefaultApplied) != 3 {
		t.Fatalf("defaultApplied = %v, want 3 entries (manager deployment value defaults)", done.DefaultApplied)
	}
}

func TestTimezoneValidationIsIANA(t *testing.T) {
	svc, _ := newTestService(t)
	h := svc.Handler()
	establish(t, h)
	rec := do(t, h, http.MethodPost, "/api/v1/setup/timezone",
		`{"timezone":"Mars/Olympus"}`, []*http.Cookie{sessionCookie()})
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("status = %d, want 422", rec.Code)
	}
	if code := decodeEnvelope(t, rec).Code; code != errs.CodeSchemaInvalid {
		t.Fatalf("code = %s, want SCHEMA_INVALID", code)
	}
}

func TestStorageDeviceMustBeObserved(t *testing.T) {
	svc, _ := newTestService(t)
	h := svc.Handler()
	establish(t, h)
	rec := do(t, h, http.MethodPost, "/api/v1/setup/storage",
		`{"device":"sdz-invented"}`, []*http.Cookie{sessionCookie()})
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", rec.Code)
	}
}

func TestStorageDiscoveryUnwiredAnswers501(t *testing.T) {
	svc, _ := newTestService(t)
	svc.storage = nil // assembly chose not to wire discovery
	h := svc.Handler()
	establish(t, h)
	rec := do(t, h, http.MethodGet, "/api/v1/setup/storage", "", []*http.Cookie{sessionCookie()})
	if rec.Code != http.StatusNotImplemented {
		t.Fatalf("status = %d, want 501", rec.Code)
	}
	// Choosing a device without a prober is refused the same honest way.
	rec = do(t, h, http.MethodPost, "/api/v1/setup/storage",
		`{"device":"sda"}`, []*http.Cookie{sessionCookie()})
	if rec.Code != http.StatusNotImplemented {
		t.Fatalf("choose status = %d, want 501", rec.Code)
	}
	// The step stays skippable: the wizard completes with storage SKIPPED.
	rec = do(t, h, http.MethodPost, "/api/v1/setup/storage",
		`{"skip":true}`, []*http.Cookie{sessionCookie()})
	if rec.Code != http.StatusOK {
		t.Fatalf("skip status = %d, want 200", rec.Code)
	}
}

// --- completeness and method rules ---------------------------------------------

func TestCompleteBeforeAllStepsRecorded(t *testing.T) {
	svc, _ := newTestService(t)
	h := svc.Handler()
	establish(t, h)
	cookie := []*http.Cookie{sessionCookie()}

	rec := do(t, h, http.MethodPost, "/api/v1/setup/complete", `{}`, cookie)
	if rec.Code != http.StatusPreconditionRequired {
		t.Fatalf("status = %d, want 428", rec.Code)
	}
	// The refusal must name every missing step (manager form: tz/net are
	// answerable there — naslo-w7pju).
	msg := decodeEnvelope(t, rec).Message
	for _, want := range []string{"nasName", "timezone", "network", "storage"} {
		if !strings.Contains(msg, want) {
			t.Fatalf("missing-step refusal %q lacks %q", msg, want)
		}
	}
}

func TestCompleteTwiceRejected(t *testing.T) {
	svc, _ := newTestService(t)
	h := svc.Handler()
	establish(t, h)
	cookie := []*http.Cookie{sessionCookie()}
	for _, spec := range []struct{ path, body string }{
		{"/api/v1/setup/nas", `{"skip":true}`},
		{"/api/v1/setup/timezone", `{"skip":true}`},
		{"/api/v1/setup/network", `{"skip":true}`},
		{"/api/v1/setup/storage", `{"skip":true}`},
	} {
		if rec := do(t, h, http.MethodPost, spec.path, spec.body, cookie); rec.Code != http.StatusOK {
			t.Fatalf("%s: %d", spec.path, rec.Code)
		}
	}
	if rec := do(t, h, http.MethodPost, "/api/v1/setup/complete", `{}`, cookie); rec.Code != http.StatusOK {
		t.Fatalf("first complete: %d", rec.Code)
	}
	rec := do(t, h, http.MethodPost, "/api/v1/setup/complete", `{}`, cookie)
	if rec.Code != http.StatusConflict {
		t.Fatalf("second complete: status = %d, want 409", rec.Code)
	}
	// Bootstrap cannot re-run after the wizard completed.
	rec = do(t, h, http.MethodPost, "/api/v1/setup/bootstrap",
		fmt.Sprintf(`{"token":%q,"password":%q}`, validToken, goodPass), nil)
	if rec.Code != http.StatusPreconditionRequired {
		t.Fatalf("re-bootstrap after complete: status = %d, want 428", rec.Code)
	}
}

// d1a#16: the complete endpoint's confirmation body is the JSON document
// `{}`, not an empty body — DecodeStrict rejects an empty document, and
// this pins that behavior so the comment and the wire contract stay welded.
func TestCompleteRejectsEmptyBody(t *testing.T) {
	svc, _ := newTestService(t)
	h := svc.Handler()
	establish(t, h)
	cookie := []*http.Cookie{sessionCookie()}

	rec := do(t, h, http.MethodPost, "/api/v1/setup/complete", "", cookie)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("empty body: status = %d, want 422", rec.Code)
	}
	if code := decodeEnvelope(t, rec).Code; code != errs.CodeSchemaInvalid {
		t.Fatalf("empty body: code = %s, want SCHEMA_INVALID", code)
	}
	// The documented body `{}` passes decoding (precondition refusal 428
	// proves the decode leg was cleared).
	rec = do(t, h, http.MethodPost, "/api/v1/setup/complete", "{}", cookie)
	if rec.Code != http.StatusPreconditionRequired {
		t.Fatalf("`{}` body: status = %d, want 428", rec.Code)
	}
}

func TestMethodNotAllowed(t *testing.T) {
	svc, _ := newTestService(t)
	h := svc.Handler()
	rec := do(t, h, http.MethodGet, "/api/v1/setup/nas", "", nil)
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("GET on a POST-only path: status = %d, want 405", rec.Code)
	}
}

// TestConcurrentStepPosts exercises the state store's serialization: many
// concurrent step posts must leave a well-formed document (atomic rename
// per update, mutex-serialized read-modify-write) with exactly one last
// writer's value.
func TestConcurrentStepPosts(t *testing.T) {
	svc, _ := newTestService(t)
	h := svc.Handler()
	establish(t, h)
	cookie := []*http.Cookie{sessionCookie()}

	const n = 16
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			body := fmt.Sprintf(`{"name":"nas-%02d"}`, i)
			rec := do(t, h, http.MethodPost, "/api/v1/setup/nas", body, cookie)
			if rec.Code != http.StatusOK {
				t.Errorf("concurrent post %d: status = %d", i, rec.Code)
			}
		}(i)
	}
	wg.Wait()

	rec := do(t, h, http.MethodGet, "/api/v1/setup", "", cookie)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET state: %d", rec.Code)
	}
	var st SetupState
	if err := json.Unmarshal(rec.Body.Bytes(), &st); err != nil {
		t.Fatalf("state document corrupted: %v", err)
	}
	if st.NASName.Source != StepSourceSet || !strings.HasPrefix(st.NASName.Value, "nas-") {
		t.Fatalf("NASName = %+v", st.NASName)
	}
}

// --- state store basics -------------------------------------------------------

func TestStateStoreRoundTripAndStrictLoad(t *testing.T) {
	dir := t.TempDir()
	store, err := NewSetupStateStore(dir)
	if err != nil {
		t.Fatalf("NewSetupStateStore: %v", err)
	}
	st, err := store.Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if st.Bootstrap != BootstrapStatePending {
		t.Fatalf("initial Bootstrap = %q, want PENDING", st.Bootstrap)
	}
	if err := store.Update(func(st *SetupState) error {
		st.Bootstrap = BootstrapStateEstablished
		return nil
	}); err != nil {
		t.Fatalf("Update: %v", err)
	}
	st, err = store.Load()
	if err != nil || st.Bootstrap != BootstrapStateEstablished || st.UpdatedAt == "" {
		t.Fatalf("after Update: %+v, %v", st, err)
	}
	// Mutate errors abort before any write.
	err = store.Update(func(st *SetupState) error {
		return fmt.Errorf("nope")
	})
	if err == nil {
		t.Fatal("Update accepted a failing mutator")
	}
	st, _ = store.Load()
	if st.Bootstrap != BootstrapStateEstablished {
		t.Fatal("failed Update mutated the state")
	}

	// A document with an unknown field refuses to load (fail-closed).
	if err := store.Update(func(st *SetupState) error { return nil }); err != nil {
		t.Fatalf("noop Update: %v", err)
	}
	raw, err := os.ReadFile(filepath.Join(dir, SetupStateFileName))
	if err != nil {
		t.Fatalf("read state file: %v", err)
	}
	corrupted := strings.Replace(string(raw), `"bootstrap"`, `"bogus": 1, "bootstrap"`, 1)
	if err := os.WriteFile(filepath.Join(dir, SetupStateFileName), []byte(corrupted), 0o600); err != nil {
		t.Fatalf("write state file: %v", err)
	}
	if _, err := store.Load(); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("Load of unknown-field document = %v, want SCHEMA_INVALID", err)
	}
}

// TestWizardStepWritesClosedAfterCompletion 钉 naslo-kt5f:向导完成后
// 步骤写面对任意登录会话关闭(428 PRECONDITION_REQUIRED),既成状态文档
// 不是可重放的自由写面;complete 自身的 ALREADY_EXISTS 答案不受影响。
func TestWizardStepWritesClosedAfterCompletion(t *testing.T) {
	svc, _ := newTestService(t)
	h := svc.Handler()
	establish(t, h)
	cookie := []*http.Cookie{sessionCookie()}
	for _, spec := range []struct{ path, body string }{
		{"/api/v1/setup/nas", `{"skip":true}`},
		{"/api/v1/setup/timezone", `{"skip":true}`},
		{"/api/v1/setup/network", `{"skip":true}`},
		{"/api/v1/setup/storage", `{"skip":true}`},
	} {
		if rec := do(t, h, http.MethodPost, spec.path, spec.body, cookie); rec.Code != http.StatusOK {
			t.Fatalf("%s: %d", spec.path, rec.Code)
		}
	}
	if rec := do(t, h, http.MethodPost, "/api/v1/setup/complete", `{}`, cookie); rec.Code != http.StatusOK {
		t.Fatalf("complete: %d", rec.Code)
	}
	for _, spec := range []struct{ path, body string }{
		{"/api/v1/setup/nas", `{"name":"hijacked"}`},
		{"/api/v1/setup/timezone", `{"timezone":"UTC"}`},
		{"/api/v1/setup/network", `{"mode":"dhcp"}`},
		{"/api/v1/setup/storage", `{"device":"sda-500"}`},
	} {
		rec := do(t, h, http.MethodPost, spec.path, spec.body, cookie)
		if rec.Code != http.StatusPreconditionRequired {
			t.Fatalf("post-complete %s: status = %d, want 428 (body %s)", spec.path, rec.Code, rec.Body.String())
		}
	}
	// 状态文档本身保持可读(GET 不受写面关闭影响)。
	if rec := do(t, h, http.MethodGet, "/api/v1/setup", "", cookie); rec.Code != http.StatusOK {
		t.Fatalf("get state after complete: %d", rec.Code)
	}
}

// TestStorageListClosedAfterCompletion 钉腿⑦的读面收口:向导完成后,
// 宿主块设备清单(GET /api/v1/setup/storage,投影 DiscoverStorage 全量
// id/type/size/model/filesystem/mounted)对任意登录会话关闭——428
// PRECONDITION_REQUIRED,与写面 naslo-kt5f 同款。依赖调查(naslo-semx1):
// web 前端只在向导存储步调用(wizard.ts),web/e2e global-setup 在
// setup/complete 之前取表,tests/vm 场景与 cmd/nasd-e2e 只用 POST 写面
// ——完成后无任何生产/e2e 消费者依赖此读面。
func TestStorageListClosedAfterCompletion(t *testing.T) {
	svc, _ := newTestService(t)
	h := svc.Handler()
	establish(t, h)
	cookie := []*http.Cookie{sessionCookie()}
	for _, spec := range []struct{ path, body string }{
		{"/api/v1/setup/nas", `{"skip":true}`},
		{"/api/v1/setup/timezone", `{"skip":true}`},
		{"/api/v1/setup/network", `{"skip":true}`},
		{"/api/v1/setup/storage", `{"skip":true}`},
	} {
		if rec := do(t, h, http.MethodPost, spec.path, spec.body, cookie); rec.Code != http.StatusOK {
			t.Fatalf("%s: %d", spec.path, rec.Code)
		}
	}
	if rec := do(t, h, http.MethodPost, "/api/v1/setup/complete", `{}`, cookie); rec.Code != http.StatusOK {
		t.Fatalf("complete: %d", rec.Code)
	}
	rec := do(t, h, http.MethodGet, "/api/v1/setup/storage", "", cookie)
	if rec.Code != http.StatusPreconditionRequired {
		t.Fatalf("post-complete storage list: status = %d, want 428 (body %s)", rec.Code, rec.Body.String())
	}
	if body := decodeEnvelope(t, rec); body.Code != errs.CodePreconditionRequired {
		t.Fatalf("code = %s, want PRECONDITION_REQUIRED", body.Code)
	}
}

// TestStateLoadErrorKeepsHostPathsOffTheWire 钉腿⑦的信封词形:setup.json
// 解析失败的 SCHEMA_INVALID 消息是固定词,不内嵌数据目录的绝对宿主路径
// (信封进浏览器控制台/代理日志;诊断细节只留服务端日志)。
func TestStateLoadErrorKeepsHostPathsOffTheWire(t *testing.T) {
	svc, _ := newTestService(t)
	dir := filepath.Dir(svc.state.path)
	h := svc.Handler()
	establish(t, h)
	cookie := []*http.Cookie{sessionCookie()}
	// 落一份带未知字段的坏文档(fail-closed 解析拒绝路径)。
	raw, err := os.ReadFile(svc.state.path)
	if err != nil {
		t.Fatalf("read state file: %v", err)
	}
	corrupted := strings.Replace(string(raw), `"bootstrap"`, `"bogus": 1, "bootstrap"`, 1)
	if err := os.WriteFile(svc.state.path, []byte(corrupted), 0o600); err != nil {
		t.Fatalf("write corrupt state file: %v", err)
	}

	// 信封面:向导状态读(会话门后第一步就是 state.Load)typed 422,
	// body 不含绝对路径。
	rec := do(t, h, http.MethodGet, "/api/v1/setup", "", cookie)
	if rec.Code != errs.CodeSchemaInvalid.HTTPStatus() {
		t.Fatalf("corrupt state via handler: status = %d, want 422 (body %s)", rec.Code, rec.Body.String())
	}
	if body := decodeEnvelope(t, rec); body.Code != errs.CodeSchemaInvalid ||
		!strings.Contains(body.Message, "setup state document") {
		t.Fatalf("envelope = %s/%q, want SCHEMA_INVALID with the fixed wording", body.Code, body.Message)
	}
	if strings.Contains(rec.Body.String(), dir) || strings.Contains(rec.Body.String(), "setup.json") {
		t.Fatalf("error envelope leaked host paths: %s", rec.Body.String())
	}

	// store 面:Load 的错误消息同样零路径(诊断细节走服务端日志)。
	_, err = svc.state.Load()
	if !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("store Load = %v, want SCHEMA_INVALID", err)
	}
	if strings.Contains(err.Error(), dir) {
		t.Fatalf("store Load error leaked the host path: %v", err)
	}
}
