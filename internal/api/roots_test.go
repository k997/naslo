package api

// roots_test.go — root registry 面的钉测(naslo-ujzr):构造期 fail-closed、
// 门序(401 未登录/403 非 admin)、typed 拒绝透传、surface 直通投影。

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"naslo/internal/errs"
)

type rootsStubSessions struct{}

func (rootsStubSessions) ResolveSession(rawToken string, _ time.Time) (SessionPrincipal, error) {
	switch rawToken {
	case "roots-admin":
		return SessionPrincipal{UID: "u-admin", Name: "admin"}, nil
	case "roots-user":
		return SessionPrincipal{UID: "u-alice", Name: "alice"}, nil
	}
	return SessionPrincipal{}, errs.E(errs.CodeUnauthorized, "roots: invalid session")
}

// rootsStubSurface 逐动词记账的替身(typed 拒绝逐字透传)。
type rootsStubSurface struct {
	registered   []string
	deregistered []string
	grants       []string
	revocations  []string
}

func (s *rootsStubSurface) ListRoots(context.Context) ([]RootView, error) {
	return []RootView{{UID: "spc-1", Name: "docs", Path: "/srv/docs", Provider: "fslocal", Status: "Managed"}}, nil
}

func (s *rootsStubSurface) RegisterRoot(_ context.Context, actor, name, path string) (RootView, error) {
	s.registered = append(s.registered, actor+"/"+name+"/"+path)
	if strings.Contains(path, "forbidden") {
		return RootView{}, errs.E(errs.CodePermissionDenied, "roots: stub refuses the path")
	}
	return RootView{UID: "spc-2", Name: name, Path: path}, nil
}

func (s *rootsStubSurface) DeregisterRoot(_ context.Context, actor, uid string) error {
	s.deregistered = append(s.deregistered, actor+"/"+uid)
	if uid == "spc-blocked" {
		return errs.E(errs.CodeDependencyBlocked, "roots: stub blockers remain", "blockers", "grants remain")
	}
	return nil
}

func (s *rootsStubSurface) ListGrants(context.Context, string) (RootGrantsView, error) {
	return RootGrantsView{
		Grants:    []RootGrantView{{UID: "spc-1", Subject: "u-alice"}},
		Inherited: []StorageGrantInheritanceView{{Subject: "u-bob", SourceSpaceUID: "spc-parent", SourceSpaceName: "parent", SourceSpacePath: "/data"}},
	}, nil
}

func (s *rootsStubSurface) GrantRoot(_ context.Context, actor, uid, subject string) (RootGrantView, error) {
	s.grants = append(s.grants, actor+"/"+uid+"/"+subject)
	return RootGrantView{UID: uid, Subject: subject}, nil
}

func (s *rootsStubSurface) RevokeRoot(_ context.Context, actor, uid, subject string) error {
	s.revocations = append(s.revocations, actor+"/"+uid+"/"+subject)
	return nil
}

func newRootsService(t *testing.T, surface RootsSurface) *RootsService {
	t.Helper()
	svc, err := NewRootsService(RootsDeps{
		Surface:  surface,
		Sessions: rootsStubSessions{},
		Authorize: func(p SessionPrincipal) error {
			if p.UID != "u-admin" {
				return errs.E(errs.CodePermissionDenied, "roots: admin role required", "principal", p.UID)
			}
			return nil
		},
	})
	if err != nil {
		t.Fatalf("NewRootsService: %v", err)
	}
	return svc
}

func rootsDo(t *testing.T, svc *RootsService, method, path, body, token string) *httptest.ResponseRecorder {
	t.Helper()
	var r *http.Request
	if body != "" {
		r = httptest.NewRequest(method, path, strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
	} else {
		r = httptest.NewRequest(method, path, nil)
	}
	if token != "" {
		r.AddCookie(&http.Cookie{Name: SessionCookieName, Value: token})
		r.AddCookie(&http.Cookie{Name: CSRFCookieName, Value: "csrf-1"})
		r.Header.Set(CSRFHeaderName, "csrf-1")
	}
	rec := httptest.NewRecorder()
	svc.Handler().ServeHTTP(rec, r)
	return rec
}

func TestRootsConstructorFailClosed(t *testing.T) {
	stub := &rootsStubSurface{}
	if _, err := NewRootsService(RootsDeps{Sessions: rootsStubSessions{}, Authorize: func(SessionPrincipal) error { return nil }}); err == nil {
		t.Fatal("missing surface must refuse construction")
	}
	if _, err := NewRootsService(RootsDeps{Surface: stub, Authorize: func(SessionPrincipal) error { return nil }}); err == nil {
		t.Fatal("missing session resolver must refuse construction")
	}
	if _, err := NewRootsService(RootsDeps{Surface: stub, Sessions: rootsStubSessions{}}); err == nil {
		t.Fatal("missing authorization gate must refuse construction")
	}
}

func TestRootsGateOrderAndVerbs(t *testing.T) {
	stub := &rootsStubSurface{}
	svc := newRootsService(t, stub)

	// 未登录:401(先于 admin 门)。
	if rec := rootsDo(t, svc, http.MethodGet, "/api/v1/roots", "", ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated list = %d, want 401", rec.Code)
	}
	// 非 admin:403。
	if rec := rootsDo(t, svc, http.MethodGet, "/api/v1/roots", "", "roots-user"); rec.Code != http.StatusForbidden {
		t.Fatalf("non-admin list = %d, want 403", rec.Code)
	}
	// admin:list。
	rec := rootsDo(t, svc, http.MethodGet, "/api/v1/roots", "", "roots-admin")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "spc-1") {
		t.Fatalf("admin list = %d body %s", rec.Code, rec.Body.String())
	}
	// 登记:成功腿 201 + surface 收到 actor;typed 拒绝透传。
	rec = rootsDo(t, svc, http.MethodPost, "/api/v1/roots", `{"name":"docs","path":"/srv/docs"}`, "roots-admin")
	if rec.Code != http.StatusCreated || !strings.Contains(rec.Body.String(), "spc-2") {
		t.Fatalf("register = %d body %s", rec.Code, rec.Body.String())
	}
	if len(stub.registered) != 1 || !strings.Contains(stub.registered[0], "u-admin/docs//srv/docs") {
		t.Fatalf("register call = %v", stub.registered)
	}
	rec = rootsDo(t, svc, http.MethodPost, "/api/v1/roots", `{"name":"x","path":"/forbidden"}`, "roots-admin")
	if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "stub refuses the path") {
		t.Fatalf("typed refusal passthrough = %d body %s", rec.Code, rec.Body.String())
	}
	// 形状门:缺字段。
	rec = rootsDo(t, svc, http.MethodPost, "/api/v1/roots", `{"name":"x"}`, "roots-admin")
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("missing path = %d, want 422", rec.Code)
	}
	// 解除登记:阻塞清单透传;成功腿 204。
	rec = rootsDo(t, svc, http.MethodDelete, "/api/v1/roots/spc-blocked", "", "roots-admin")
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "DEPENDENCY_BLOCKED") {
		t.Fatalf("blocked deregistration = %d body %s", rec.Code, rec.Body.String())
	}
	rec = rootsDo(t, svc, http.MethodDelete, "/api/v1/roots/spc-1", "", "roots-admin")
	if rec.Code != http.StatusNoContent {
		t.Fatalf("deregistration = %d body %s", rec.Code, rec.Body.String())
	}
	// 授权/撤权。
	rec = rootsDo(t, svc, http.MethodPost, "/api/v1/roots/spc-1/grants", `{"subject":"u-alice"}`, "roots-admin")
	if rec.Code != http.StatusCreated || !strings.Contains(rec.Body.String(), "u-alice") {
		t.Fatalf("grant = %d body %s", rec.Code, rec.Body.String())
	}
	if rec := rootsDo(t, svc, http.MethodGet, "/api/v1/roots/spc-1/grants", "", "roots-admin"); rec.Code != http.StatusOK {
		t.Fatalf("grants list = %d", rec.Code)
	}
	if rec := rootsDo(t, svc, http.MethodDelete, "/api/v1/roots/spc-1/grants/u-alice", "", "roots-admin"); rec.Code != http.StatusNoContent {
		t.Fatalf("revoke = %d", rec.Code)
	}
	if len(stub.revocations) != 1 || stub.revocations[0] != "u-admin/spc-1/u-alice" {
		t.Fatalf("revoke call = %v", stub.revocations)
	}
}

var _ = errors.New // 保留 errors 引用形状(替身语义钉测在上)。
