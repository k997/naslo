package api

// identity_admin_test.go — 用户/组管理面钉测(naslo-hm4.6):会话门+管理员
// 门、§B14 列表过滤(includeApp)、凭据状态逐行补齐与 fail-closed、创建/
// 角色/停用启用/凭据建立的形状纪律与透传、组动词、审计缝逐动作落点、
// 构造期 fail-closed。fake 全部本文件独立命名(会话 fake 复用
// identity_users_test.go 的 identityFakeSessions,读体 helper 复用
// readAllIdentity)。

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

type fakeAdminSurface struct {
	users       []UserAccountView
	groups      []GroupView
	members     []GroupMemberView
	created     PrincipalView
	group       GroupView
	cred        fakeCredSurface
	listErr     error
	mutateErr   error
	includeApps bool
	calls       []string
	actors      []string // 每次变更动词收到的 actorUID(与 calls 同序;x1ir①)
	holdings    UserDeletionHoldingsView
	deleted     []string
	invalidated []string
	invalidatep PrincipalView
	roleBefore  string // SetUserRole 回带的旧角色(域同事务读回的事实)
}

func (f *fakeAdminSurface) ListUserAccounts(_ context.Context, includeApps bool) ([]UserAccountView, error) {
	f.includeApps = includeApps
	return f.users, f.listErr
}

func (f *fakeAdminSurface) CreateUserAccount(_ context.Context, actorUID, name, role string) (PrincipalView, error) {
	f.calls = append(f.calls, "create:"+name+":"+role)
	f.actors = append(f.actors, actorUID)
	if f.mutateErr != nil {
		return PrincipalView{}, f.mutateErr
	}
	return f.created, nil
}

func (f *fakeAdminSurface) SetUserRole(_ context.Context, actorUID, uid, role string) (string, error) {
	f.calls = append(f.calls, "role:"+uid+":"+role)
	f.actors = append(f.actors, actorUID)
	return f.roleBefore, f.mutateErr
}

func (f *fakeAdminSurface) SetUserState(_ context.Context, actorUID, uid, state string) error {
	f.calls = append(f.calls, "state:"+uid+":"+state)
	f.actors = append(f.actors, actorUID)
	return f.mutateErr
}

func (f *fakeAdminSurface) UserDeletionHoldings(_ context.Context, uid string) (UserDeletionHoldingsView, error) {
	f.calls = append(f.calls, "holdings:"+uid)
	if f.mutateErr != nil {
		return UserDeletionHoldingsView{}, f.mutateErr
	}
	return f.holdings, nil
}

func (f *fakeAdminSurface) DeleteUserAccount(_ context.Context, actorUID, uid, mode, targetUID string) error {
	f.calls = append(f.calls, "delete:"+uid+":"+mode+":"+targetUID)
	f.actors = append(f.actors, actorUID)
	f.deleted = append(f.deleted, uid+":"+mode+":"+targetUID)
	return f.mutateErr
}

func (f *fakeAdminSurface) InvalidateUserIdentity(_ context.Context, actorUID, uid string) (PrincipalView, error) {
	f.calls = append(f.calls, "invalidate:"+uid)
	f.actors = append(f.actors, actorUID)
	f.invalidated = append(f.invalidated, uid)
	if f.mutateErr != nil {
		return PrincipalView{}, f.mutateErr
	}
	return f.invalidatep, nil
}

func (f *fakeAdminSurface) ListGroups(context.Context) ([]GroupView, error) {
	return f.groups, f.listErr
}

func (f *fakeAdminSurface) CreateGroup(_ context.Context, actorUID, name string) (GroupView, error) {
	f.calls = append(f.calls, "group:"+name)
	f.actors = append(f.actors, actorUID)
	if f.mutateErr != nil {
		return GroupView{}, f.mutateErr
	}
	return f.group, nil
}

func (f *fakeAdminSurface) GroupMembers(_ context.Context, groupUID string) ([]GroupMemberView, error) {
	f.calls = append(f.calls, "members:"+groupUID)
	return f.members, f.listErr
}

func (f *fakeAdminSurface) AddGroupMember(_ context.Context, actorUID, groupUID, memberUID string) error {
	f.calls = append(f.calls, "add:"+groupUID+":"+memberUID)
	f.actors = append(f.actors, actorUID)
	return f.mutateErr
}

func (f *fakeAdminSurface) RemoveGroupMember(_ context.Context, actorUID, groupUID, memberUID string) error {
	f.calls = append(f.calls, "remove:"+groupUID+":"+memberUID)
	f.actors = append(f.actors, actorUID)
	return f.mutateErr
}

type fakeCredSurface struct {
	epoch       int64
	established bool
	estErr      error
	estCalls    []string // "actorUID|uid"(actor 透传钉,naslo-x1ir①)
	readErr     error
}

type fakeProtocolAccountAdmin struct {
	accountType string
	stateView   SMBAccountEffectView
	supplyView  SMBAccountEffectView
	holdings    UserDeletionHoldingsView
	deleteErr   error
	calls       []string
}

func (f *fakeProtocolAccountAdmin) ListIdentityAccounts(context.Context, bool) ([]UserAccountView, error) {
	return nil, nil
}
func (f *fakeProtocolAccountAdmin) CreateProtocolAccount(context.Context, string) (PrincipalView, error) {
	return PrincipalView{}, nil
}
func (f *fakeProtocolAccountAdmin) AccountType(context.Context, string) (string, error) {
	return f.accountType, nil
}
func (f *fakeProtocolAccountAdmin) SetProtocolAccountState(_ context.Context, uid, state string) (SMBAccountEffectView, error) {
	f.calls = append(f.calls, "state:"+uid+":"+state)
	return f.stateView, nil
}
func (f *fakeProtocolAccountAdmin) ProtocolDeletionHoldings(_ context.Context, uid string) (UserDeletionHoldingsView, error) {
	f.calls = append(f.calls, "holdings:"+uid)
	return f.holdings, nil
}
func (f *fakeProtocolAccountAdmin) DeleteProtocolAccount(_ context.Context, uid, mode, targetUID string) error {
	f.calls = append(f.calls, "delete:"+uid+":"+mode+":"+targetUID)
	return f.deleteErr
}
func (f *fakeProtocolAccountAdmin) SupplySMBAccount(context.Context, string, string) (SMBAccountEffectView, error) {
	return f.supplyView, nil
}
func (f *fakeProtocolAccountAdmin) WithdrawSMBAccount(context.Context, string) (SMBAccountEffectView, error) {
	return SMBAccountEffectView{}, nil
}

func (f *fakeCredSurface) EstablishCredential(_ context.Context, actorUID, uid, _ string) (int64, bool, error) {
	f.estCalls = append(f.estCalls, actorUID+"|"+uid)
	if f.estErr != nil {
		return 0, false, f.estErr
	}
	return f.epoch, f.established, nil
}

func (f *fakeCredSurface) CredentialEstablished(_ context.Context, uid string) (bool, error) {
	if f.readErr != nil {
		return false, f.readErr
	}
	return f.epoch > 0, nil
}

type fakeAdminAuditor struct {
	events []struct {
		actor, action, target string
		result                string
		details               map[string]string
	}
}

func (a *fakeAdminAuditor) RecordIdentityAction(ctx context.Context, actorUID, action, target string, result IdentityActionResult, details map[string]string) {
	a.events = append(a.events, struct {
		actor, action, target string
		result                string
		details               map[string]string
	}{actorUID, action, target, string(result), details})
}

func identityAdminEnv(t *testing.T, surface *fakeAdminSurface, creds *fakeCredSurface, audit *fakeAdminAuditor, authorize func(context.Context, string) error) *IdentityAdminService {
	t.Helper()
	if creds == nil {
		creds = &fakeCredSurface{}
	}
	if audit == nil {
		audit = &fakeAdminAuditor{}
	}
	if authorize == nil {
		authorize = func(context.Context, string) error { return nil }
	}
	svc, err := NewIdentityAdminService(IdentityAdminDeps{
		Surface: surface, Credentials: creds, Sessions: identityFakeSessions{},
		Authorize: authorize, Reauth: reauthTestProtector{}, Audit: audit,
		// 清账面(naslo-uig20):本环境的其他测试不触发它,spy 计数可证。
		LoginLimitClear: &clearSpyLimiter{},
		Now:             func() time.Time { return time.Unix(1_777_000_000, 0).UTC() },
	})
	if err != nil {
		t.Fatalf("NewIdentityAdminService: %v", err)
	}
	return svc
}

func identityAdminDo(t *testing.T, svc *IdentityAdminService, method, path, body, cookie string) *http.Response {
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

func TestIdentityAdminConstructionFailClosed(t *testing.T) {
	surface := &fakeAdminSurface{}
	creds := &fakeCredSurface{}
	sessions := identityFakeSessions{}
	authorize := func(context.Context, string) error { return nil }
	audit := &fakeAdminAuditor{}
	for name, deps := range map[string]IdentityAdminDeps{
		"no surface":     {Credentials: creds, Sessions: sessions, Authorize: authorize, Audit: audit},
		"no credentials": {Surface: surface, Sessions: sessions, Authorize: authorize, Audit: audit},
		"no sessions":    {Surface: surface, Credentials: creds, Authorize: authorize, Audit: audit},
		"no authorize":   {Surface: surface, Credentials: creds, Sessions: sessions, Audit: audit},
		"no audit":       {Surface: surface, Credentials: creds, Sessions: sessions, Authorize: authorize},
	} {
		if _, err := NewIdentityAdminService(deps); !errs.Is(err, errs.CodeInternal) {
			t.Fatalf("%s: err = %v, want typed INTERNAL", name, err)
		}
	}
}

func TestIdentityAdminGates(t *testing.T) {
	surface := &fakeAdminSurface{users: []UserAccountView{{UID: "usr-1", Name: "alice", Type: "USER", State: "ACTIVE"}}}
	noAdmin := func(context.Context, string) error {
		return errs.E(errs.CodePermissionDenied, "test: admin only")
	}
	t.Run("no session 401", func(t *testing.T) {
		svc := identityAdminEnv(t, surface, nil, nil, nil)
		for _, path := range []string{"/api/v1/identity/accounts", "/api/v1/identity/groups", "/api/v1/identity/groups/g1/members"} {
			resp := identityAdminDo(t, svc, http.MethodGet, path, "", "")
			if resp.StatusCode != http.StatusUnauthorized {
				t.Fatalf("%s: status %d, want 401", path, resp.StatusCode)
			}
		}
		for _, tc := range []struct{ method, path, body string }{
			{http.MethodPost, "/api/v1/identity/accounts", `{"name":"alice"}`},
			{http.MethodPost, "/api/v1/identity/accounts/usr-1/role", `{"role":"USER"}`},
			{http.MethodPost, "/api/v1/identity/accounts/usr-1/state", `{"state":"DISABLED"}`},
			{http.MethodPost, "/api/v1/identity/accounts/usr-1/credential", `{"password":"longenough-pw"}`},
			{http.MethodPost, "/api/v1/identity/groups", `{"name":"media"}`},
			{http.MethodPost, "/api/v1/identity/groups/g1/members", `{"uid":"usr-1"}`},
			{http.MethodDelete, "/api/v1/identity/groups/g1/members/usr-1", ""},
		} {
			resp := identityAdminDo(t, svc, tc.method, tc.path, tc.body, "")
			if resp.StatusCode != http.StatusUnauthorized {
				t.Fatalf("%s %s: status %d, want 401", tc.method, tc.path, resp.StatusCode)
			}
		}
	})
	t.Run("non-admin 403", func(t *testing.T) {
		svc := identityAdminEnv(t, surface, nil, nil, noAdmin)
		resp := identityAdminDo(t, svc, http.MethodGet, "/api/v1/identity/accounts", "", "identity-admin-session")
		if resp.StatusCode != http.StatusForbidden {
			t.Fatalf("list: status %d, want 403", resp.StatusCode)
		}
		resp = identityAdminDo(t, svc, http.MethodPost, "/api/v1/identity/accounts", `{"name":"alice"}`, "identity-admin-session")
		if resp.StatusCode != http.StatusForbidden {
			t.Fatalf("create: status %d, want 403", resp.StatusCode)
		}
	})
	t.Run("method 405 on both subtrees", func(t *testing.T) {
		svc := identityAdminEnv(t, surface, nil, nil, nil)
		// 405 需要「路径有注册、方法不匹配」:两棵子树的集合端点各试一个
		// 未注册方法(路径下无 pattern 时 Go mux 答 404,不是 405)。
		resp := identityAdminDo(t, svc, http.MethodDelete, "/api/v1/identity/accounts", "", "identity-admin-session")
		if resp.StatusCode != http.StatusMethodNotAllowed {
			t.Fatalf("users subtree: status %d, want 405", resp.StatusCode)
		}
		resp = identityAdminDo(t, svc, http.MethodPut, "/api/v1/identity/groups", `{"name":"x"}`, "identity-admin-session")
		if resp.StatusCode != http.StatusMethodNotAllowed {
			t.Fatalf("groups subtree: status %d, want 405", resp.StatusCode)
		}
	})
}

func TestIdentityAdminListUsers(t *testing.T) {
	t.Run("includeApp flag reaches the surface; credentials annotated per row", func(t *testing.T) {
		surface := &fakeAdminSurface{users: []UserAccountView{
			{UID: "usr-1", Source: "LOCAL", Type: "USER", Name: "alice", State: "ACTIVE", Role: "ADMIN", CreatedAt: "2026-10-07T00:00:00.000000000Z"},
			{UID: "usr-2", Source: "LINUX_LOCAL", Type: "USER", Name: "bob", State: "ACTIVE", CreatedAt: "2026-10-07T00:00:00.000000000Z"},
		}}
		creds := &fakeCredSurface{}
		svc := identityAdminEnv(t, surface, creds, nil, nil)
		resp := identityAdminDo(t, svc, http.MethodGet, "/api/v1/identity/accounts?includeApp=true", "", "identity-admin-session")
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("status %d", resp.StatusCode)
		}
		if !surface.includeApps {
			t.Fatal("includeApp=true did not reach the surface")
		}
		body := readAllIdentity(t, resp)
		// bob 是无凭据的导入身份:credentialEstablished=false 如实呈现(§6.1)。
		if !strings.Contains(body, `"credentialEstablished":false`) {
			t.Fatalf("credentialEstablished missing/false for credential-less user: %s", body)
		}
		if !strings.Contains(body, `"role":"ADMIN"`) {
			t.Fatalf("role missing: %s", body)
		}
	})
	t.Run("credential read failure refuses the whole list", func(t *testing.T) {
		surface := &fakeAdminSurface{users: []UserAccountView{{UID: "usr-1", Type: "USER", Name: "alice", State: "ACTIVE"}}}
		creds := &fakeCredSurface{readErr: errs.E(errs.CodeInternal, "cred read failed")}
		svc := identityAdminEnv(t, surface, creds, nil, nil)
		resp := identityAdminDo(t, svc, http.MethodGet, "/api/v1/identity/accounts", "", "identity-admin-session")
		if resp.StatusCode != errs.CodeInternal.HTTPStatus() {
			t.Fatalf("status %d, want %d(fail-closed:不带半猜的行)", resp.StatusCode, errs.CodeInternal.HTTPStatus())
		}
	})
	t.Run("includeApp shape", func(t *testing.T) {
		svc := identityAdminEnv(t, &fakeAdminSurface{}, nil, nil, nil)
		resp := identityAdminDo(t, svc, http.MethodGet, "/api/v1/identity/accounts?includeApp=yes", "", "identity-admin-session")
		if resp.StatusCode != http.StatusUnprocessableEntity {
			t.Fatalf("status %d, want 422", resp.StatusCode)
		}
	})
}

func TestIdentityAdminCreateUser(t *testing.T) {
	// naslo-x1ir①:USER 分支的 principal.create 审计行由域在创建自己的
	// 事务内发射(本面的职责是把会话主体透传给面),api 不再事后补写。
	t.Run("happy path carries name, role and the session actor", func(t *testing.T) {
		surface := &fakeAdminSurface{created: PrincipalView{
			UID: "usr-x", Source: "LOCAL", Type: "USER", Name: "alice", State: "ACTIVE",
			CreatedAt: "2026-10-07T00:00:00.000000000Z",
		}}
		svc := identityAdminEnv(t, surface, nil, nil, nil)
		resp := identityAdminDo(t, svc, http.MethodPost, "/api/v1/identity/accounts", `{"type":"USER","name":"alice","role":"USER"}`, "identity-admin-session")
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("status %d", resp.StatusCode)
		}
		if len(surface.calls) != 1 || surface.calls[0] != "create:alice:USER" {
			t.Fatalf("surface calls = %+v", surface.calls)
		}
		if len(surface.actors) != 1 || surface.actors[0] != "usr-admin" {
			t.Fatalf("actor passthrough = %+v, want usr-admin", surface.actors)
		}
	})
	t.Run("body discipline refuses before the surface", func(t *testing.T) {
		surface := &fakeAdminSurface{}
		svc := identityAdminEnv(t, surface, nil, nil, nil)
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
			resp := identityAdminDo(t, svc, http.MethodPost, "/api/v1/identity/accounts", tc.body, "identity-admin-session")
			if resp.StatusCode != tc.want {
				t.Fatalf("%s: status %d, want %d", tc.name, resp.StatusCode, tc.want)
			}
		}
		if len(surface.calls) != 0 {
			t.Fatalf("shape refusals reached the surface: %+v", surface.calls)
		}
	})
	t.Run("typed refusal passthrough", func(t *testing.T) {
		surface := &fakeAdminSurface{mutateErr: errs.E(errs.CodeAlreadyExists, "identity-test: duplicate")}
		svc := identityAdminEnv(t, surface, nil, nil, nil)
		resp := identityAdminDo(t, svc, http.MethodPost, "/api/v1/identity/accounts", `{"type":"USER","name":"alice"}`, "identity-admin-session")
		if resp.StatusCode != errs.CodeAlreadyExists.HTTPStatus() {
			t.Fatalf("status %d, want %d", resp.StatusCode, errs.CodeAlreadyExists.HTTPStatus())
		}
	})
}

func TestIdentityAdminRoleAndState(t *testing.T) {
	// naslo-x1ir①:role.grant/role.revoke 的方向判定与审计行发射在域内
	// 同事务完成(域钉测在 identity 包),本面钉会话主体透传与透传形状。
	t.Run("role change carries the session actor", func(t *testing.T) {
		surface := &fakeAdminSurface{}
		svc := identityAdminEnv(t, surface, nil, nil, nil)
		resp := identityAdminDo(t, svc, http.MethodPost, "/api/v1/identity/accounts/usr-9/role", `{"role":"ADMIN"}`, "identity-admin-session")
		if resp.StatusCode != http.StatusNoContent {
			t.Fatalf("status %d, want 204", resp.StatusCode)
		}
		if len(surface.calls) != 1 || surface.calls[0] != "role:usr-9:ADMIN" {
			t.Fatalf("surface calls = %+v", surface.calls)
		}
		if len(surface.actors) != 1 || surface.actors[0] != "usr-admin" {
			t.Fatalf("actor passthrough = %+v, want usr-admin", surface.actors)
		}
	})
	t.Run("disable/enable pass the session actor through; vocabulary subset enforced", func(t *testing.T) {
		surface := &fakeAdminSurface{}
		svc := identityAdminEnv(t, surface, nil, nil, nil)
		resp := identityAdminDo(t, svc, http.MethodPost, "/api/v1/identity/accounts/usr-9/state", `{"state":"DISABLED"}`, "identity-admin-session")
		if resp.StatusCode != http.StatusNoContent {
			t.Fatalf("disable status %d, want 204", resp.StatusCode)
		}
		resp = identityAdminDo(t, svc, http.MethodPost, "/api/v1/identity/accounts/usr-9/state", `{"state":"ACTIVE"}`, "identity-admin-session")
		if resp.StatusCode != http.StatusNoContent {
			t.Fatalf("enable status %d, want 204", resp.StatusCode)
		}
		if len(surface.calls) != 2 || surface.calls[0] != "state:usr-9:DISABLED" || surface.calls[1] != "state:usr-9:ACTIVE" {
			t.Fatalf("surface calls = %+v", surface.calls)
		}
		if len(surface.actors) != 2 || surface.actors[0] != "usr-admin" || surface.actors[1] != "usr-admin" {
			t.Fatalf("actor passthrough = %+v, want usr-admin twice", surface.actors)
		}
		// 内部生命周期词汇不进产品面。
		resp = identityAdminDo(t, svc, http.MethodPost, "/api/v1/identity/accounts/usr-9/state", `{"state":"TOMBSTONED"}`, "identity-admin-session")
		if resp.StatusCode != http.StatusUnprocessableEntity {
			t.Fatalf("tombstoned status %d, want 422", resp.StatusCode)
		}
	})
	t.Run("domain refusal passthrough", func(t *testing.T) {
		surface := &fakeAdminSurface{mutateErr: errs.E(errs.CodeUnsupported, "identity-test: not a user")}
		svc := identityAdminEnv(t, surface, nil, nil, nil)
		resp := identityAdminDo(t, svc, http.MethodPost, "/api/v1/identity/accounts/app-1/role", `{"role":"ADMIN"}`, "identity-admin-session")
		if resp.StatusCode != errs.CodeUnsupported.HTTPStatus() {
			t.Fatalf("status %d, want %d", resp.StatusCode, errs.CodeUnsupported.HTTPStatus())
		}
	})
}

func TestIdentityAdminCredential(t *testing.T) {
	// naslo-x1ir①:credential.set/reset 审计行由 auth store 在密封+凭据行
	// 自己的写事务内发射(域钉测在 identity/auth 包),本面钉会话主体透传
	// 与回答形状。
	t.Run("first establishment answers the epoch with the session actor", func(t *testing.T) {
		surface := &fakeAdminSurface{}
		creds := &fakeCredSurface{epoch: 1, established: true}
		svc := identityAdminEnv(t, surface, creds, nil, nil)
		resp := identityAdminDo(t, svc, http.MethodPost, "/api/v1/identity/accounts/usr-9/credential", `{"password":"a-long-password"}`, "identity-admin-session")
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("status %d", resp.StatusCode)
		}
		body := readAllIdentity(t, resp)
		for _, want := range []string{`"uid":"usr-9"`, `"credentialEpoch":1`, `"established":true`} {
			if !strings.Contains(body, want) {
				t.Fatalf("body missing %s: %s", want, body)
			}
		}
		if len(creds.estCalls) != 1 || creds.estCalls[0] != "usr-admin|usr-9" {
			t.Fatalf("credential surface calls = %+v, want actor+uid passthrough", creds.estCalls)
		}
	})
	t.Run("reset answers established=false with the session actor", func(t *testing.T) {
		surface := &fakeAdminSurface{}
		creds := &fakeCredSurface{epoch: 2, established: false}
		svc := identityAdminEnv(t, surface, creds, nil, nil)
		resp := identityAdminDo(t, svc, http.MethodPost, "/api/v1/identity/accounts/usr-9/credential", `{"password":"a-long-password"}`, "identity-admin-session")
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("status %d", resp.StatusCode)
		}
		if body := readAllIdentity(t, resp); !strings.Contains(body, `"established":false`) {
			t.Fatalf("reset answer = %s, want established=false", body)
		}
		if len(creds.estCalls) != 1 || creds.estCalls[0] != "usr-admin|usr-9" {
			t.Fatalf("credential surface calls = %+v, want actor+uid passthrough", creds.estCalls)
		}
	})
	t.Run("password shape refuses before the credential surface", func(t *testing.T) {
		surface := &fakeAdminSurface{}
		creds := &fakeCredSurface{}
		svc := identityAdminEnv(t, surface, creds, nil, nil)
		cases := []struct {
			name string
			body string
		}{
			{"empty password", `{"password":""}`},
			{"control char", "{\"password\":\"short\\nx\"}"},
			{"too long", `{"password":"` + strings.Repeat("a", 1025) + `"}`},
			{"unknown field", `{"password":"a-long-password","extra":1}`},
		}
		for _, tc := range cases {
			resp := identityAdminDo(t, svc, http.MethodPost, "/api/v1/identity/accounts/usr-9/credential", tc.body, "identity-admin-session")
			if resp.StatusCode != http.StatusUnprocessableEntity {
				t.Fatalf("%s: status %d, want 422", tc.name, resp.StatusCode)
			}
		}
		if len(creds.estCalls) != 0 {
			t.Fatalf("shape refusals reached the credential surface: %+v", creds.estCalls)
		}
	})
	t.Run("typed refusal passthrough", func(t *testing.T) {
		surface := &fakeAdminSurface{}
		creds := &fakeCredSurface{estErr: errs.E(errs.CodeNotFound, "identity-test: no such principal")}
		svc := identityAdminEnv(t, surface, creds, nil, nil)
		resp := identityAdminDo(t, svc, http.MethodPost, "/api/v1/identity/accounts/usr-gone/credential", `{"password":"a-long-password"}`, "identity-admin-session")
		if resp.StatusCode != errs.CodeNotFound.HTTPStatus() {
			t.Fatalf("status %d, want %d", resp.StatusCode, errs.CodeNotFound.HTTPStatus())
		}
	})
}

func TestIdentityAdminGroups(t *testing.T) {
	t.Run("list answers an empty array when there are no groups", func(t *testing.T) {
		svc := identityAdminEnv(t, &fakeAdminSurface{}, nil, nil, nil)
		resp := identityAdminDo(t, svc, http.MethodGet, "/api/v1/identity/groups", "", "identity-admin-session")
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("status %d", resp.StatusCode)
		}
		if body := readAllIdentity(t, resp); !strings.Contains(body, `"groups":[]`) {
			t.Fatalf("empty groups not an array: %s", body)
		}
	})
	t.Run("create passes the session actor with the group fact", func(t *testing.T) {
		surface := &fakeAdminSurface{group: GroupView{UID: "grp-1", Name: "media", State: "ACTIVE", CreatedAt: "2026-10-07T00:00:00.000000000Z"}}
		svc := identityAdminEnv(t, surface, nil, nil, nil)
		resp := identityAdminDo(t, svc, http.MethodPost, "/api/v1/identity/groups", `{"name":"media"}`, "identity-admin-session")
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("status %d", resp.StatusCode)
		}
		if !strings.Contains(readAllIdentity(t, resp), `"uid":"grp-1"`) {
			t.Fatal("created group view missing")
		}
		if len(surface.calls) != 1 || surface.calls[0] != "group:media" || surface.actors[0] != "usr-admin" {
			t.Fatalf("group create = calls %+v actors %+v", surface.calls, surface.actors)
		}
	})
	t.Run("member add/remove pass the session actor; refusals pass through", func(t *testing.T) {
		surface := &fakeAdminSurface{}
		svc := identityAdminEnv(t, surface, nil, nil, nil)
		resp := identityAdminDo(t, svc, http.MethodPost, "/api/v1/identity/groups/grp-1/members", `{"uid":"usr-1"}`, "identity-admin-session")
		if resp.StatusCode != http.StatusNoContent {
			t.Fatalf("add status %d, want 204", resp.StatusCode)
		}
		resp = identityAdminDo(t, svc, http.MethodDelete, "/api/v1/identity/groups/grp-1/members/usr-1", "", "identity-admin-session")
		if resp.StatusCode != http.StatusNoContent {
			t.Fatalf("remove status %d, want 204", resp.StatusCode)
		}
		if len(surface.actors) != 2 || surface.actors[0] != "usr-admin" || surface.actors[1] != "usr-admin" {
			t.Fatalf("actor passthrough = %+v, want usr-admin twice", surface.actors)
		}
		// 域拒绝逐字透传(不存在的成员对 NOT_FOUND)。
		surface.mutateErr = errs.E(errs.CodeNotFound, "identity-test: not a member")
		resp = identityAdminDo(t, svc, http.MethodDelete, "/api/v1/identity/groups/grp-1/members/usr-x", "", "identity-admin-session")
		if resp.StatusCode != errs.CodeNotFound.HTTPStatus() {
			t.Fatalf("absent pair status %d, want %d", resp.StatusCode, errs.CodeNotFound.HTTPStatus())
		}
	})
	t.Run("member body discipline", func(t *testing.T) {
		surface := &fakeAdminSurface{}
		svc := identityAdminEnv(t, surface, nil, nil, nil)
		resp := identityAdminDo(t, svc, http.MethodPost, "/api/v1/identity/groups/grp-1/members", `{"uid":""}`, "identity-admin-session")
		if resp.StatusCode != http.StatusUnprocessableEntity {
			t.Fatalf("status %d, want 422", resp.StatusCode)
		}
		if len(surface.calls) != 0 {
			t.Fatalf("shape refusals reached the surface: %+v", surface.calls)
		}
	})
	t.Run("members list", func(t *testing.T) {
		surface := &fakeAdminSurface{members: []GroupMemberView{{UID: "usr-1", Name: "alice", State: "ACTIVE"}}}
		svc := identityAdminEnv(t, surface, nil, nil, nil)
		resp := identityAdminDo(t, svc, http.MethodGet, "/api/v1/identity/groups/grp-1/members", "", "identity-admin-session")
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("status %d", resp.StatusCode)
		}
		if body := readAllIdentity(t, resp); !strings.Contains(body, `"members":[{"uid":"usr-1"`) {
			t.Fatalf("members body: %s", body)
		}
	})
}

// ---- 删除面(naslo-zgx.1)钉测 -------------------------------------------

func TestIdentityUserDeletionPrecheck(t *testing.T) {
	surface := &fakeAdminSurface{holdings: UserDeletionHoldingsView{
		UID: "usr-1",
		Blockers: []string{
			"upload_quota_accounts.principal: quota ledger account (capacity 1024, used 0) still attributes to this principal",
			"file_trash_items.principal: trash entry trs-1 (state ACTIVE) still holds a retained file recorded against this principal",
		},
		RequiresResolution: true,
	}}
	svc := identityAdminEnv(t, surface, nil, nil, nil)

	resp := identityAdminDo(t, svc, http.MethodGet, "/api/v1/identity/accounts/usr-1/deletion", "", "identity-admin-session")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	raw := readAllIdentity(t, resp)
	if !strings.Contains(raw, `"requiresResolution":true`) || !strings.Contains(raw, "upload_quota_accounts.principal") {
		t.Fatalf("holdings not projected verbatim: %s", raw)
	}
	if !strings.Contains(raw, `"uid":"usr-1"`) {
		t.Fatalf("uid not echoed: %s", raw)
	}

	// 无引用的预检:blockers 是空数组(wire 形状稳定,不是 null)。
	surface2 := &fakeAdminSurface{holdings: UserDeletionHoldingsView{UID: "usr-2"}}
	svc2 := identityAdminEnv(t, surface2, nil, nil, nil)
	resp2 := identityAdminDo(t, svc2, http.MethodGet, "/api/v1/identity/accounts/usr-2/deletion", "", "identity-admin-session")
	raw2 := readAllIdentity(t, resp2)
	if !strings.Contains(raw2, `"blockers":[]`) {
		t.Fatalf("empty blockers must be [] not null: %s", raw2)
	}
}

func TestIdentityUserDeleteVerbAndActorPassthrough(t *testing.T) {
	// naslo-x1ir①:principal.delete 的 mode/target_uid details 与审计行在
	// 域内同事务落(域钉测在 identity 包),本面钉透传与会话主体。
	surface := &fakeAdminSurface{}
	svc := identityAdminEnv(t, surface, nil, nil, nil)

	resp := identityAdminDo(t, svc, http.MethodPost, "/api/v1/identity/accounts/usr-1/deletion",
		`{"mode":"TRANSFER","targetUid":"usr-2"}`, "identity-admin-session")
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("status = %d, want 204", resp.StatusCode)
	}
	if len(surface.deleted) != 1 || surface.deleted[0] != "usr-1:TRANSFER:usr-2" {
		t.Fatalf("delete call = %v, want uid+mode+target passthrough", surface.deleted)
	}
	if len(surface.actors) != 1 || surface.actors[0] != "usr-admin" {
		t.Fatalf("actor passthrough = %+v, want usr-admin", surface.actors)
	}

	// 裸删除(无 mode):透传给域(§C13 门在域)。
	resp2 := identityAdminDo(t, svc, http.MethodPost, "/api/v1/identity/accounts/usr-1/deletion", `{}`, "identity-admin-session")
	if resp2.StatusCode != http.StatusNoContent {
		t.Fatalf("bare delete status = %d, want 204", resp2.StatusCode)
	}
	if surface.deleted[1] != "usr-1::" {
		t.Fatalf("bare delete passthrough = %q", surface.deleted[1])
	}

	// typed 拒绝逐字透传(域的 DEPENDENCY_BLOCKED)。
	surface3 := &fakeAdminSurface{mutateErr: errs.E(errs.CodeDependencyBlocked,
		"principal usr-1 still owns 2 data holding(s)", "blockers", "a; b")}
	svc3 := identityAdminEnv(t, surface3, nil, nil, nil)
	resp3 := identityAdminDo(t, svc3, http.MethodPost, "/api/v1/identity/accounts/usr-1/deletion",
		`{"mode":"RETAIN"}`, "identity-admin-session")
	if resp3.StatusCode != errs.CodeDependencyBlocked.HTTPStatus() {
		t.Fatalf("refusal status = %d, want 409", resp3.StatusCode)
	}
	if raw := readAllIdentity(t, resp3); !strings.Contains(raw, "DEPENDENCY_BLOCKED") {
		t.Fatalf("refusal envelope = %s", raw)
	}
}

func TestProtocolAccountLifecycleAndDeletionRoutesUseProtocolSurface(t *testing.T) {
	surface := &fakeAdminSurface{}
	protocol := &fakeProtocolAccountAdmin{
		accountType: "PROTOCOL",
		stateView: SMBAccountEffectView{
			State: "DISABLED", Outcome: "UNCERTAIN", SupplyOutcome: "SUCCEEDED",
			ConfigurationOutcome: "SUCCEEDED", ConnectionOutcome: "UNCERTAIN",
			Completed: []string{"principal-state", "smb-configuration"},
		},
		holdings: UserDeletionHoldingsView{UID: "pro-1", Blockers: []string{}, Lifecycle: &AccountDeletionLifecycleView{
			ActiveNasloSessions: 2, PrincipalDisableRequired: true, SMBWithdrawalRequired: true,
			SMBSupplied: true, SMBGateState: "ESTABLISHED", ConnectionTerminationScope: "SHARE",
			OtherClientTreesMayBeDisconnected: true, UnixIdentityBindingRetained: true,
			HostUnixAccountDeleted: false, FilesDeleted: false,
		}},
	}
	auditor := &fakeAdminAuditor{}
	svc, err := NewIdentityAdminService(IdentityAdminDeps{
		Surface: surface, Protocol: protocol, Credentials: &fakeCredSurface{}, Sessions: identityFakeSessions{},
		Authorize: func(context.Context, string) error { return nil }, Reauth: reauthTestProtector{}, Audit: auditor,
		LoginLimitClear: &clearSpyLimiter{},
	})
	if err != nil {
		t.Fatal(err)
	}

	state := identityAdminDo(t, svc, http.MethodPost, "/api/v1/identity/accounts/pro-1/state", `{"state":"DISABLED"}`, "identity-admin-session")
	stateBody := readAllIdentity(t, state)
	if state.StatusCode != http.StatusOK || !strings.Contains(stateBody, `"outcome":"UNCERTAIN"`) {
		t.Fatalf("protocol state response = %d %s, want 200 with tri-state effect", state.StatusCode, stateBody)
	}
	if len(protocol.calls) != 1 || protocol.calls[0] != "state:pro-1:DISABLED" {
		t.Fatalf("protocol state calls = %v", protocol.calls)
	}
	// naslo-x1ir②:宿主效果先行的 PROTOCOL 面按真实观察结算——UNCERTAIN
	// 如实落 UNCERTAIN 并携带 typed reason,不折 FAILED。
	if len(auditor.events) != 1 || auditor.events[0].result != "UNCERTAIN" {
		t.Fatalf("uncertain state audit = %+v, want UNCERTAIN verbatim", auditor.events)
	}
	if auditor.events[0].details["reason"] != "outcome_uncertain" {
		t.Fatalf("uncertain state audit details = %+v, want typed reason", auditor.events[0].details)
	}

	precheck := identityAdminDo(t, svc, http.MethodGet, "/api/v1/identity/accounts/pro-1/deletion", "", "identity-admin-session")
	precheckBody := readAllIdentity(t, precheck)
	if precheck.StatusCode != http.StatusOK ||
		!strings.Contains(precheckBody, `"activeNasloSessions":2`) ||
		!strings.Contains(precheckBody, `"principalDisableRequired":true`) ||
		!strings.Contains(precheckBody, `"smbWithdrawalRequired":true`) ||
		!strings.Contains(precheckBody, `"smbSupplied":true`) ||
		!strings.Contains(precheckBody, `"smbGateState":"ESTABLISHED"`) ||
		!strings.Contains(precheckBody, `"connectionTerminationScope":"SHARE"`) ||
		!strings.Contains(precheckBody, `"otherClientTreesMayBeDisconnected":true`) ||
		!strings.Contains(precheckBody, `"unixIdentityBindingRetained":true`) ||
		!strings.Contains(precheckBody, `"hostUnixAccountDeleted":false`) ||
		!strings.Contains(precheckBody, `"filesDeleted":false`) {
		t.Fatalf("protocol deletion precheck = %d %s", precheck.StatusCode, precheckBody)
	}
	if len(protocol.calls) != 2 || protocol.calls[1] != "holdings:pro-1" || len(surface.calls) != 0 {
		t.Fatalf("precheck dispatched to wrong surface: protocol=%v user=%v", protocol.calls, surface.calls)
	}

	deleted := identityAdminDo(t, svc, http.MethodPost, "/api/v1/identity/accounts/pro-1/deletion", `{"mode":"RETAIN"}`, "identity-admin-session")
	if deleted.StatusCode != http.StatusNoContent {
		t.Fatalf("protocol delete status = %d, want 204", deleted.StatusCode)
	}
	if got := protocol.calls[len(protocol.calls)-1]; got != "delete:pro-1:RETAIN:" {
		t.Fatalf("protocol delete dispatch = %q", got)
	}
}

func TestIdentityAdminSMBSupplyAuditsReceiptOperationWithoutPassword(t *testing.T) {
	for _, tc := range []struct {
		name, operation, outcome, wantAction string
		wantAudit                            bool
		wantResult                           string // wantAudit 时的事件结果(x1ir② 三态)
		wantReason                           string // 非 OK 事件的 typed reason
		wantUnidentified                     bool   // 缺词腿:naslo-jebw 有副作用必有账
	}{
		{name: "fresh supply", operation: "SUPPLY", outcome: "SUCCEEDED", wantAction: auditCredentialSet, wantAudit: true, wantResult: "OK"},
		{name: "uncertain fresh supply", operation: "SUPPLY", outcome: "UNCERTAIN", wantAction: auditCredentialSet, wantAudit: true, wantResult: "UNCERTAIN", wantReason: "outcome_uncertain"},
		{name: "reset", operation: "RESET", outcome: "SUCCEEDED", wantAction: auditCredentialReset, wantAudit: true, wantResult: "OK"},
		{name: "unknown operation stays uncertain", outcome: "SUCCEEDED", wantAction: auditCredentialSet, wantAudit: true, wantResult: "UNCERTAIN", wantReason: "outcome_uncertain", wantUnidentified: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			protocol := &fakeProtocolAccountAdmin{supplyView: SMBAccountEffectView{
				Operation: tc.operation, Generation: 7, Outcome: tc.outcome,
				SupplyOutcome: "SUCCEEDED", ConfigurationOutcome: "SUCCEEDED", ConnectionOutcome: "SUCCEEDED",
			}}
			auditor := &fakeAdminAuditor{}
			svc, err := NewIdentityAdminService(IdentityAdminDeps{
				Surface: &fakeAdminSurface{}, Protocol: protocol, Credentials: &fakeCredSurface{},
				Sessions: identityFakeSessions{}, Authorize: func(context.Context, string) error { return nil }, Reauth: reauthTestProtector{}, Audit: auditor,
				LoginLimitClear: &clearSpyLimiter{},
			})
			if err != nil {
				t.Fatal(err)
			}
			resp := identityAdminDo(t, svc, http.MethodPost, "/api/v1/identity/accounts/pro-1/smb/credential",
				`{"password":"smb-secret-not-for-audit"}`, "identity-admin-session")
			body := readAllIdentity(t, resp)
			if resp.StatusCode != http.StatusOK {
				t.Fatalf("supply response = %d %s", resp.StatusCode, body)
			}
			if tc.operation != "" && !strings.Contains(body, `"operation":"`+tc.operation+`"`) {
				t.Fatalf("supply response omitted operation %q: %s", tc.operation, body)
			}
			if tc.operation == "" && !strings.Contains(body, `"outcome":"UNCERTAIN"`) {
				t.Fatalf("unknown receipt operation was not made uncertain: %s", body)
			}
			if tc.wantAudit {
				if len(auditor.events) != 1 || auditor.events[0].action != tc.wantAction {
					t.Fatalf("audit = %+v, want %s", auditor.events, tc.wantAction)
				}
				if auditor.events[0].details["operation"] != tc.operation || auditor.events[0].details["password"] != "" {
					t.Fatalf("audit details = %+v, want operation without password", auditor.events[0].details)
				}
				// naslo-x1ir②:三态如实——UNCERTAIN 不折 FAILED,且携带 typed reason。
				if auditor.events[0].result != tc.wantResult {
					t.Fatalf("audit result = %q, want %q (三态如实结算)", auditor.events[0].result, tc.wantResult)
				}
				if auditor.events[0].details["reason"] != tc.wantReason {
					t.Fatalf("audit reason = %q, want %q", auditor.events[0].details["reason"], tc.wantReason)
				}
				// naslo-jebw:缺词腿宿主效果(smbpasswd)已发生,必须仍落中性
				// credential.set 行且 details 附 operation_unidentified=true;
				// 有词腿不携带该键(行形状不变)。
				got, identified := auditor.events[0].details["operation_unidentified"]
				if tc.wantUnidentified {
					if !identified || got != "true" {
						t.Fatalf("audit operation_unidentified = %q/%t, want \"true\" (缺词腿有副作用必有账)", got, identified)
					}
				} else if identified {
					t.Fatalf("identified operation audit carried operation_unidentified=%q, want the key absent", got)
				}
			} else if len(auditor.events) != 0 {
				t.Fatalf("unknown operation was assigned an audit action: %+v", auditor.events)
			}
		})
	}
}

func TestIdentityUserInvalidationVerbAndActorPassthrough(t *testing.T) {
	// naslo-x1ir①:principal.invalidate 的审计行由域在 TOMBSTONED 写自己的
	// 事务内发射(域钉测在 identity 包),本面钉透传与会话主体。
	surface := &fakeAdminSurface{invalidatep: PrincipalView{
		UID: "usr-9", Source: "LINUX_LOCAL", Type: "USER", Name: "bob",
		State: "TOMBSTONED", CreatedAt: "2026-10-07T00:00:00.000000Z",
	}}
	svc := identityAdminEnv(t, surface, nil, nil, nil)

	resp := identityAdminDo(t, svc, http.MethodPost, "/api/v1/identity/accounts/usr-9/invalidation", "", "identity-admin-session")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	raw := readAllIdentity(t, resp)
	if !strings.Contains(raw, `"state":"TOMBSTONED"`) {
		t.Fatalf("invalidation answer = %s, want the TOMBSTONED projection", raw)
	}
	if len(surface.actors) != 1 || surface.actors[0] != "usr-admin" {
		t.Fatalf("actor passthrough = %+v, want usr-admin", surface.actors)
	}

	// 域拒绝(宿主仍在场的 428)逐字透传。
	surface2 := &fakeAdminSurface{mutateErr: errs.E(errs.CodePreconditionRequired,
		"host account \"bob\" is still present in the fresh observation")}
	svc2 := identityAdminEnv(t, surface2, nil, nil, nil)
	resp2 := identityAdminDo(t, svc2, http.MethodPost, "/api/v1/identity/accounts/usr-9/invalidation", "", "identity-admin-session")
	if resp2.StatusCode != errs.CodePreconditionRequired.HTTPStatus() {
		t.Fatalf("status = %d, want 428", resp2.StatusCode)
	}
}

// x1ir 红测②:SMB/protocol 面的 Outcome=UNCERTAIN 必须如实落 UNCERTAIN 并
// 携带 typed reason(§12:只有副作用已进入执行而效果无法证明时才记
// UNCERTAIN——折算 FAILED 是把「效果无法证明」记成「确定失败」)。按现状
// RecordIdentityAction 只收 ok bool,UNCERTAIN 结构性折成 FAILED,本测按
// 三态形状书写:编译失败即红证,接口落三态后转绿。
func TestIdentityAdminSMBFaceAuditsUncertainVerbatim(t *testing.T) {
	protocol := &fakeProtocolAccountAdmin{
		accountType: "PROTOCOL",
		stateView: SMBAccountEffectView{
			State: "DISABLED", Outcome: "UNCERTAIN", SupplyOutcome: "SUCCEEDED",
			ConfigurationOutcome: "SUCCEEDED", ConnectionOutcome: "UNCERTAIN",
			Completed: []string{"principal-state"},
		},
	}
	auditor := &fakeAdminAuditor{}
	svc, err := NewIdentityAdminService(IdentityAdminDeps{
		Surface: &fakeAdminSurface{}, Protocol: protocol, Credentials: &fakeCredSurface{},
		Sessions: identityFakeSessions{}, Authorize: func(context.Context, string) error { return nil }, Reauth: reauthTestProtector{},
		Audit:           auditor,
		LoginLimitClear: &clearSpyLimiter{},
	})
	if err != nil {
		t.Fatal(err)
	}
	resp := identityAdminDo(t, svc, http.MethodPost, "/api/v1/identity/accounts/pro-1/state", `{"state":"DISABLED"}`, "identity-admin-session")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	if len(auditor.events) != 1 {
		t.Fatalf("audit events = %+v, want exactly one", auditor.events)
	}
	ev := auditor.events[0]
	if ev.result != "UNCERTAIN" {
		t.Fatalf("uncertain outcome audited as %q, want UNCERTAIN verbatim (不得折算 FAILED)", ev.result)
	}
	if ev.details["reason"] == "" {
		t.Fatalf("uncertain audit carries no typed reason: %+v", ev.details)
	}
}

// groupCreateProtector 记录建组动词的取票事实并可注入拒绝(naslo-utgzi①)。
type groupCreateProtector struct {
	ops    []string
	target []string
	refuse error
}

func (p *groupCreateProtector) ReserveReauth(_ *http.Request, _ SessionPrincipal, op, target string, _ []byte) (ReauthReservation, error) {
	if p.refuse != nil {
		return ReauthReservation{}, p.refuse
	}
	p.ops = append(p.ops, op)
	p.target = append(p.target, target)
	return ReauthReservation{TicketHash: strings.Repeat("g", 64)}, nil
}

func (p *groupCreateProtector) CompleteReauth(context.Context, ReauthReservation) error { return nil }

func (p *groupCreateProtector) MarkReauthUncertain(context.Context, ReauthReservation) error {
	return nil
}

// TestCreateGroupRequiresReauthStepUp 钳 naslo-utgzi①:建组是本面的主体
// 变更动词,必须以 identity.group.create 过一次性重新认证(与建账户/成员
// 变更同族,§4.1)——拒绝时零域效果,放行时结算票后答建组结果。
func TestCreateGroupRequiresReauthStepUp(t *testing.T) {
	newSvc := func(p *groupCreateProtector) (*IdentityAdminService, *fakeAdminSurface) {
		surface := &fakeAdminSurface{group: GroupView{UID: "grp-9", Name: "media", State: "ACTIVE", CreatedAt: "2026-11-03T00:00:00.000000000Z"}}
		svc, err := NewIdentityAdminService(IdentityAdminDeps{
			Surface: surface, Credentials: &fakeCredSurface{}, Sessions: identityFakeSessions{},
			Authorize: func(context.Context, string) error { return nil }, Reauth: p, Audit: &fakeAdminAuditor{},
			LoginLimitClear: &clearSpyLimiter{},
			Now:             func() time.Time { return time.Unix(1_777_000_000, 0).UTC() },
		})
		if err != nil {
			t.Fatalf("NewIdentityAdminService: %v", err)
		}
		return svc, surface
	}
	t.Run("refusal answers typed and never reaches the surface", func(t *testing.T) {
		p := &groupCreateProtector{refuse: errs.E(errs.CodeUnauthorized, "test: no step-up ticket")}
		svc, surface := newSvc(p)
		resp := identityAdminDo(t, svc, http.MethodPost, "/api/v1/identity/groups", `{"name":"media"}`, "identity-admin-session")
		if resp.StatusCode != errs.CodeUnauthorized.HTTPStatus() {
			t.Fatalf("status %d, want 401", resp.StatusCode)
		}
		if len(surface.calls) != 0 {
			t.Fatalf("refused step-up reached the surface: %+v", surface.calls)
		}
	})
	t.Run("admission reserves and settles identity.group.create on the name", func(t *testing.T) {
		p := &groupCreateProtector{}
		svc, _ := newSvc(p)
		resp := identityAdminDo(t, svc, http.MethodPost, "/api/v1/identity/groups", `{"name":"media"}`, "identity-admin-session")
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("status %d, want 200", resp.StatusCode)
		}
		if len(p.ops) != 1 || p.ops[0] != ReauthOpIdentityGroupCreate {
			t.Fatalf("reserved ops = %v, want [%s]", p.ops, ReauthOpIdentityGroupCreate)
		}
		if len(p.target) != 1 || p.target[0] != "media" {
			t.Fatalf("reserved targets = %v, want the group name", p.target)
		}
	})
}

// TestReauthOperationsVocabularyIncludesGroupCreate 钉词表注册:handler 用
// 的操作词必须真实在册——真保护器对词表外操作按未知动词拒绝,词表漂移
// 会让建组在生产面恒拒。
func TestReauthOperationsVocabularyIncludesGroupCreate(t *testing.T) {
	if _, ok := reauthOperations[ReauthOpIdentityGroupCreate]; !ok {
		t.Fatalf("%s missing from reauthOperations", ReauthOpIdentityGroupCreate)
	}
}
