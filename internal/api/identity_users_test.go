package api

// identity_users_test.go — 本地用户发现/导入面钉测(naslo-hm4.4):会话门
// +管理员门、观察过滤(includeSystem)、三动词的形状与透传、导入请求体
// 传输纪律、构造期 fail-closed。fake 全部本文件独立命名。

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"naslo/internal/errs"
)

type identityFakeSessions struct{}

func (identityFakeSessions) ResolveSession(raw string, _ time.Time) (SessionPrincipal, error) {
	if raw == "identity-admin-session" {
		return SessionPrincipal{UID: "usr-admin", Name: "admin"}, nil
	}
	return SessionPrincipal{}, errs.E(errs.CodeUnauthorized, "identity-test: invalid session")
}

type identityFakeSurface struct {
	users       []HostUserView
	suggestions []ImportSuggestionView
	imported    ImportedPrincipalView
	importCalls []struct{ name, role string }
	observeErr  error
}

func (f *identityFakeSurface) ObserveHostUsers(context.Context) ([]HostUserView, error) {
	return f.users, f.observeErr
}

func (f *identityFakeSurface) ExternalUserImportSuggestions(_ context.Context) ([]ImportSuggestionView, error) {
	return f.suggestions, f.observeErr
}

func (f *identityFakeSurface) ImportExternalUser(_ context.Context, name, role string) (ImportedPrincipalView, error) {
	f.importCalls = append(f.importCalls, struct{ name, role string }{name, role})
	return f.imported, f.observeErr
}

func identityUsersEnv(t *testing.T, surface ExternalIdentitySurface, authorize func(context.Context, string) error) *IdentityUsersService {
	t.Helper()
	if authorize == nil {
		authorize = func(context.Context, string) error { return nil }
	}
	svc, err := NewIdentityUsersService(IdentityUsersDeps{
		Surface: surface, Sessions: identityFakeSessions{}, Authorize: authorize, Reauth: reauthTestProtector{},
		Now: func() time.Time { return time.Unix(1_777_000_000, 0).UTC() },
	})
	if err != nil {
		t.Fatalf("NewIdentityUsersService: %v", err)
	}
	return svc
}

// identityFakeCoordination 是 api.IdentityCoordinationImport 的测试替身:
// 记录转发的 actor/字段/票,按注入答案应答(naslo-xhaq)。
type identityFakeCoordination struct {
	calls  []struct{ actor, name, role, ticket string }
	answer ImportedPrincipalView
	err    error
}

func (f *identityFakeCoordination) ImportExternalUserCoordinated(_ context.Context, actor SessionPrincipal, name, role, ticket string) (ImportedPrincipalView, error) {
	f.calls = append(f.calls, struct{ actor, name, role, ticket string }{actor.UID, name, role, ticket})
	return f.answer, f.err
}

// identityUsersCoordinatedEnv 构造 split 形态(Coordination 在场)的
// host-users 面:import 动词转发票证据,验票与落地在对端。
func identityUsersCoordinatedEnv(t *testing.T, coordination IdentityCoordinationImport) *IdentityUsersService {
	t.Helper()
	svc, err := NewIdentityUsersService(IdentityUsersDeps{
		Surface: &identityFakeSurface{}, Sessions: identityFakeSessions{},
		Authorize: func(context.Context, string) error { return nil },
		Reauth:    reauthTestProtector{}, Coordination: coordination,
		Now: func() time.Time { return time.Unix(1_777_000_000, 0).UTC() },
	})
	if err != nil {
		t.Fatalf("NewIdentityUsersService: %v", err)
	}
	return svc
}

func identityUsersDo(t *testing.T, svc *IdentityUsersService, method, path, body, cookie string) *http.Response {
	t.Helper()
	srv := httptest.NewServer(svc.Handler())
	t.Cleanup(srv.Close)
	var reader io.Reader
	if body != "" {
		reader = strings.NewReader(body)
	}
	req, err := http.NewRequest(method, srv.URL+path, reader)
	if err != nil {
		t.Fatal(err)
	}
	if cookie != "" {
		req.Header.Set("Cookie", SessionCookieName+"="+cookie)
	}
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = resp.Body.Close() })
	return resp
}

func TestIdentityUsersServiceConstructionFailClosed(t *testing.T) {
	surface := &identityFakeSurface{}
	sessions := identityFakeSessions{}
	authorize := func(context.Context, string) error { return nil }
	for name, deps := range map[string]IdentityUsersDeps{
		"no surface":   {Sessions: sessions, Authorize: authorize},
		"no sessions":  {Surface: surface, Authorize: authorize},
		"no authorize": {Surface: surface, Sessions: sessions},
	} {
		if _, err := NewIdentityUsersService(deps); !errs.Is(err, errs.CodeInternal) {
			t.Fatalf("%s: err = %v, want typed INTERNAL", name, err)
		}
	}
}

func TestIdentityUsersGates(t *testing.T) {
	surface := &identityFakeSurface{users: []HostUserView{{Name: "alice", UID: 1000, Class: HostUserClassNormal}}}
	noAdmin := func(context.Context, string) error {
		return errs.E(errs.CodePermissionDenied, "test: admin only")
	}
	t.Run("no session 401", func(t *testing.T) {
		svc := identityUsersEnv(t, surface, nil)
		for _, path := range []string{"/api/v1/identity/host-users", "/api/v1/identity/host-users/import-suggestions"} {
			resp := identityUsersDo(t, svc, http.MethodGet, path, "", "")
			if resp.StatusCode != http.StatusUnauthorized {
				t.Fatalf("%s: status %d, want 401", path, resp.StatusCode)
			}
		}
		resp := identityUsersDo(t, svc, http.MethodPost, "/api/v1/identity/host-users/import", `{"name":"alice"}`, "")
		if resp.StatusCode != http.StatusUnauthorized {
			t.Fatalf("import: status %d, want 401", resp.StatusCode)
		}
	})
	t.Run("non-admin 403", func(t *testing.T) {
		svc := identityUsersEnv(t, surface, noAdmin)
		resp := identityUsersDo(t, svc, http.MethodGet, "/api/v1/identity/host-users", "", "identity-admin-session")
		if resp.StatusCode != http.StatusForbidden {
			t.Fatalf("observe: status %d, want 403", resp.StatusCode)
		}
		resp = identityUsersDo(t, svc, http.MethodPost, "/api/v1/identity/host-users/import", `{"name":"alice"}`, "identity-admin-session")
		if resp.StatusCode != http.StatusForbidden {
			t.Fatalf("import: status %d, want 403", resp.StatusCode)
		}
	})
	t.Run("method 405", func(t *testing.T) {
		svc := identityUsersEnv(t, surface, nil)
		resp := identityUsersDo(t, svc, http.MethodDelete, "/api/v1/identity/host-users", "", "identity-admin-session")
		if resp.StatusCode != http.StatusMethodNotAllowed {
			t.Fatalf("delete: status %d, want 405", resp.StatusCode)
		}
	})
}

func TestIdentityUsersObserveFiltersSystemByDefault(t *testing.T) {
	surface := &identityFakeSurface{users: []HostUserView{
		{Name: "root", UID: 0, GID: 0, Class: HostUserClassSystem},
		{Name: "alice", UID: 1000, GID: 1000, Home: "/home/alice", Shell: "/bin/bash", Class: HostUserClassNormal},
	}}
	svc := identityUsersEnv(t, surface, nil)
	t.Run("default hides system accounts", func(t *testing.T) {
		resp := identityUsersDo(t, svc, http.MethodGet, "/api/v1/identity/host-users", "", "identity-admin-session")
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("status %d", resp.StatusCode)
		}
		body := readAllIdentity(t, resp)
		if strings.Contains(body, `"root"`) {
			t.Fatalf("system account leaked into the default list: %s", body)
		}
		if !strings.Contains(body, `"alice"`) {
			t.Fatalf("normal user missing: %s", body)
		}
	})
	t.Run("includeSystem=true is the advanced view", func(t *testing.T) {
		resp := identityUsersDo(t, svc, http.MethodGet, "/api/v1/identity/host-users?includeSystem=true", "", "identity-admin-session")
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("status %d", resp.StatusCode)
		}
		body := readAllIdentity(t, resp)
		if !strings.Contains(body, `"root"`) || !strings.Contains(body, `"SYSTEM"`) {
			t.Fatalf("advanced view missing system accounts: %s", body)
		}
	})
	t.Run("includeSystem shape", func(t *testing.T) {
		resp := identityUsersDo(t, svc, http.MethodGet, "/api/v1/identity/host-users?includeSystem=yes", "", "identity-admin-session")
		if resp.StatusCode != http.StatusUnprocessableEntity {
			t.Fatalf("status %d, want 422", resp.StatusCode)
		}
	})
	t.Run("observation failure passthrough", func(t *testing.T) {
		failing := &identityFakeSurface{observeErr: errs.E(errs.CodeInternal, "identity-test: passwd unreadable")}
		svc := identityUsersEnv(t, failing, nil)
		resp := identityUsersDo(t, svc, http.MethodGet, "/api/v1/identity/host-users", "", "identity-admin-session")
		if resp.StatusCode != errs.CodeInternal.HTTPStatus() {
			t.Fatalf("status %d, want %d (typed passthrough)", resp.StatusCode, errs.CodeInternal.HTTPStatus())
		}
	})
}

func TestIdentityUsersSuggestions(t *testing.T) {
	surface := &identityFakeSurface{suggestions: []ImportSuggestionView{
		{Name: "alice", UID: 1000, GID: 1000, Class: HostUserClassNormal, Imported: false},
		{Name: "bob", UID: 1001, GID: 1001, Class: HostUserClassNormal, Imported: true, PrincipalUID: "usr-1"},
	}}
	svc := identityUsersEnv(t, surface, nil)
	resp := identityUsersDo(t, svc, http.MethodGet, "/api/v1/identity/host-users/import-suggestions", "", "identity-admin-session")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status %d", resp.StatusCode)
	}
	body := readAllIdentity(t, resp)
	for _, want := range []string{`"alice"`, `"bob"`, `"imported":true`, `"principalUid":"usr-1"`} {
		if !strings.Contains(body, want) {
			t.Fatalf("body missing %s: %s", want, body)
		}
	}
}

func TestIdentityUsersImport(t *testing.T) {
	t.Run("happy path carries name and role", func(t *testing.T) {
		surface := &identityFakeSurface{imported: ImportedPrincipalView{
			UID: "usr-x", Source: "LINUX_LOCAL", Type: "USER", Name: "alice", State: "ACTIVE",
			CreatedAt: "2026-10-07T00:00:00.000Z",
		}}
		svc := identityUsersEnv(t, surface, nil)
		resp := identityUsersDo(t, svc, http.MethodPost, "/api/v1/identity/host-users/import", `{"name":"alice","role":"USER"}`, "identity-admin-session")
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("status %d", resp.StatusCode)
		}
		if len(surface.importCalls) != 1 || surface.importCalls[0].name != "alice" || surface.importCalls[0].role != "USER" {
			t.Fatalf("import calls = %+v", surface.importCalls)
		}
	})
	t.Run("body discipline", func(t *testing.T) {
		surface := &identityFakeSurface{}
		svc := identityUsersEnv(t, surface, nil)
		cases := []struct {
			name string
			body string
			want int
		}{
			{"empty name", `{"name":""}`, 422},
			{"control char", "{\"name\":\"ali\nce\"}", 422},
			{"too long", `{"name":"` + strings.Repeat("a", 257) + `"}`, 422},
			{"unknown field", `{"name":"alice","extra":1}`, 422},
			{"missing body", "", 422},
		}
		for _, tc := range cases {
			resp := identityUsersDo(t, svc, http.MethodPost, "/api/v1/identity/host-users/import", tc.body, "identity-admin-session")
			if resp.StatusCode != tc.want {
				t.Fatalf("%s: status %d, want %d", tc.name, resp.StatusCode, tc.want)
			}
		}
		if len(surface.importCalls) != 0 {
			t.Fatalf("shape refusals reached the domain: %+v", surface.importCalls)
		}
	})
	t.Run("typed refusal passthrough", func(t *testing.T) {
		// Surface 的 fake 以 observeErr 承载 typed 拒绝(域 UNSUPPORTED/
		// ALREADY_EXISTS 等逐字透传的本面语义)。
		failing := &identityFakeSurface{observeErr: errs.E(errs.CodeUnsupported, "identity-test: system account")}
		svc := identityUsersEnv(t, failing, nil)
		resp := identityUsersDo(t, svc, http.MethodPost, "/api/v1/identity/host-users/import", `{"name":"root"}`, "identity-admin-session")
		if resp.StatusCode != errs.CodeUnsupported.HTTPStatus() {
			t.Fatalf("status %d, want %d", resp.StatusCode, errs.CodeUnsupported.HTTPStatus())
		}
	})
}

// TestIdentityUsersImportCoordinatedForm 钉 split 形态的 import 动词
// (naslo-xhaq):步升证据体位(票 token)经协调腿转发,actor 取门核验后的
// 主体;证据缺席答 nasd 同词 428;对端 typed 应答逐字透传。
func TestIdentityUsersImportCoordinatedForm(t *testing.T) {
	t.Run("relays the evidence slot with the verified actor", func(t *testing.T) {
		coordination := &identityFakeCoordination{answer: ImportedPrincipalView{
			UID: "usr-x", Source: "LINUX_LOCAL", Type: "USER", Name: "alice", State: "ACTIVE",
			CreatedAt: "2026-10-07T00:00:00.000Z",
		}}
		svc := identityUsersCoordinatedEnv(t, coordination)
		resp := identityUsersDo(t, svc, http.MethodPost, "/api/v1/identity/host-users/import",
			`{"name":"alice","role":"USER","reauth":{"ticket":"`+strings.Repeat("a", 64)+`"}}`, "identity-admin-session")
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("status %d body %s", resp.StatusCode, readAllIdentity(t, resp))
		}
		if len(coordination.calls) != 1 {
			t.Fatalf("coordination calls = %+v, want exactly 1", coordination.calls)
		}
		call := coordination.calls[0]
		if call.actor != "usr-admin" || call.name != "alice" || call.role != "USER" || len(call.ticket) != 64 {
			t.Fatalf("relayed call = %+v, want the verified actor, verb fields and the ticket", call)
		}
		if !strings.Contains(readAllIdentity(t, resp), `"uid":"usr-x"`) {
			t.Fatalf("relayed answer lost the principal view")
		}
	})
	t.Run("absent evidence answers the header form's word", func(t *testing.T) {
		coordination := &identityFakeCoordination{}
		svc := identityUsersCoordinatedEnv(t, coordination)
		resp := identityUsersDo(t, svc, http.MethodPost, "/api/v1/identity/host-users/import",
			`{"name":"alice"}`, "identity-admin-session")
		if resp.StatusCode != errs.CodePreconditionRequired.HTTPStatus() {
			t.Fatalf("status %d, want %d (PRECONDITION_REQUIRED, the nasd missing-ticket word)",
				resp.StatusCode, errs.CodePreconditionRequired.HTTPStatus())
		}
		if !strings.Contains(readAllIdentity(t, resp), "a fresh operation-bound authorization is required") {
			t.Fatalf("body %s, want the nasd word verbatim", readAllIdentity(t, resp))
		}
		if len(coordination.calls) != 0 {
			t.Fatalf("evidence-absent refusal reached the coordination leg: %+v", coordination.calls)
		}
	})
	t.Run("name shape edge precedes the relay", func(t *testing.T) {
		coordination := &identityFakeCoordination{}
		svc := identityUsersCoordinatedEnv(t, coordination)
		resp := identityUsersDo(t, svc, http.MethodPost, "/api/v1/identity/host-users/import",
			`{"name":"","reauth":{"ticket":"`+strings.Repeat("a", 64)+`"}}`, "identity-admin-session")
		if resp.StatusCode != http.StatusUnprocessableEntity || len(coordination.calls) != 0 {
			t.Fatalf("status %d calls %+v, want 422 with no relay", resp.StatusCode, coordination.calls)
		}
	})
	t.Run("coordination typed answer relays verbatim", func(t *testing.T) {
		coordination := &identityFakeCoordination{err: errs.E(errs.CodeUnauthorized,
			"auth: invalid or expired reauth authorization")}
		svc := identityUsersCoordinatedEnv(t, coordination)
		resp := identityUsersDo(t, svc, http.MethodPost, "/api/v1/identity/host-users/import",
			`{"name":"alice","reauth":{"ticket":"`+strings.Repeat("a", 64)+`"}}`, "identity-admin-session")
		if resp.StatusCode != errs.CodeUnauthorized.HTTPStatus() {
			t.Fatalf("status %d, want %d", resp.StatusCode, errs.CodeUnauthorized.HTTPStatus())
		}
		if !strings.Contains(readAllIdentity(t, resp), "invalid or expired reauth authorization") {
			t.Fatalf("relayed body lost the typed word: %s", readAllIdentity(t, resp))
		}
	})
}

// TestIdentityUsersImportBodyReauthSlotOnNasdForm 钉 nasd 形态的证据位
// 纪律:票凭 X-Naslo-Reauth 头呈现,请求体的证据位是显式 typed 拒绝——静
// 默忽略会让客户端误以为守卫已被满足。
func TestIdentityUsersImportBodyReauthSlotOnNasdForm(t *testing.T) {
	surface := &identityFakeSurface{}
	svc := identityUsersEnv(t, surface, nil)
	resp := identityUsersDo(t, svc, http.MethodPost, "/api/v1/identity/host-users/import",
		`{"name":"alice","reauth":{"ticket":"`+strings.Repeat("a", 64)+`"}}`, "identity-admin-session")
	if resp.StatusCode != errs.CodeSchemaInvalid.HTTPStatus() {
		t.Fatalf("status %d, want %d (the body slot is refused on the nasd form)",
			resp.StatusCode, errs.CodeSchemaInvalid.HTTPStatus())
	}
	if len(surface.importCalls) != 0 {
		t.Fatalf("refusal reached the domain: %+v", surface.importCalls)
	}
}

// TestExternalUserImportIntentProjectsTheMutation 钉取票意图的投影规则:
// 规范 JSON = 动词自身字段,role 空串省略;协调端点与取票侧同源。
func TestExternalUserImportIntentProjectsTheMutation(t *testing.T) {
	for _, tc := range []struct {
		name, role string
		want       string
	}{
		{"alice", "", `{"name":"alice"}`},
		{"alice", "USER", `{"name":"alice","role":"USER"}`},
		{"alice", "ADMIN", `{"name":"alice","role":"ADMIN"}`},
	} {
		intent, err := ExternalUserImportIntent(tc.name, tc.role)
		if err != nil {
			t.Fatalf("projection (%q,%q): %v", tc.name, tc.role, err)
		}
		if string(intent) != tc.want {
			t.Fatalf("projection (%q,%q) = %s, want %s", tc.name, tc.role, intent, tc.want)
		}
	}
}

// readAllIdentity drains a response body for substring pins.
func readAllIdentity(t *testing.T, resp *http.Response) string {
	t.Helper()
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}
