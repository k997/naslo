package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"naslo/internal/errs"
)

const uhasSession = "uhas-ordinary-session"

type uhasSessions struct{}

func (uhasSessions) ResolveSession(rawToken string, _ time.Time) (SessionPrincipal, error) {
	if rawToken == uhasSession {
		return SessionPrincipal{UID: "u-ordinary", Name: "operator"}, nil
	}
	return SessionPrincipal{}, errs.E(errs.CodeUnauthorized, "uhas-test: invalid session")
}

func uhasDeny(principal SessionPrincipal, calls *int) error {
	*calls++
	if principal.UID != "u-ordinary" {
		return errs.E(errs.CodeInternal, "uhas-test: unexpected principal", "principal", principal.UID)
	}
	return errs.E(errs.CodePermissionDenied,
		"apps: administrative role required", "principal", principal.UID)
}

func uhasDo(t *testing.T, h http.Handler, method, path, body, ifMatch string, withSession bool) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	if ifMatch != "" {
		req.Header.Set("If-Match", ifMatch)
	}
	if withSession {
		req.AddCookie(&http.Cookie{Name: SessionCookieName, Value: uhasSession})
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func uhasAssertDenied(t *testing.T, rec *httptest.ResponseRecorder) {
	t.Helper()
	if rec.Code != http.StatusForbidden {
		t.Fatalf("status = %d body=%s, want 403", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	if !strings.Contains(body, `"code":"PERMISSION_DENIED"`) {
		t.Fatalf("body lacks PERMISSION_DENIED: %s", body)
	}
	if !strings.Contains(body, `"principal":"u-ordinary"`) {
		t.Fatalf("body lacks denied principal: %s", body)
	}
}

func uhasApps(t *testing.T, calls *int) (*AppsService, *appsStubLifecycle, *appsStubDiscovery) {
	t.Helper()
	lifecycle := &appsStubLifecycle{}
	discovery := &appsStubDiscovery{}
	svc, err := NewAppsService(AppsDeps{
		Lifecycle: lifecycle,
		Discovery: discovery,
		Sessions:  uhasSessions{},
		Authorize: AppsAuthorizer(func(p SessionPrincipal) error { return uhasDeny(p, calls) }),
	})
	if err != nil {
		t.Fatalf("NewAppsService: %v", err)
	}
	return svc, lifecycle, discovery
}

func uhasCatalog(t *testing.T, calls *int) (*CatalogService, *catalogStubSurface, *catalogStubApps) {
	t.Helper()
	catalog := &catalogStubSurface{}
	apps := &catalogStubApps{}
	svc, err := NewCatalogService(CatalogDeps{
		Catalog:  catalog,
		Apps:     apps,
		Sessions: uhasSessions{},
		Authorize: CatalogAuthorizer(func(p SessionPrincipal) error {
			return uhasDeny(p, calls)
		}),
	})
	if err != nil {
		t.Fatalf("NewCatalogService: %v", err)
	}
	return svc, catalog, apps
}

func TestAppsAdminGateDeniesOrdinaryUserBeforeRequestShape(t *testing.T) {
	authorizeCalls := 0
	svc, lifecycle, discovery := uhasApps(t, &authorizeCalls)
	h := svc.Handler()

	// Authentication remains first; an anonymous request never reaches role authorization.
	if rec := uhasDo(t, h, http.MethodPost, "/api/v1/apps/app-1/start", "{", "", false); rec.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous start = %d, want 401", rec.Code)
	}
	if authorizeCalls != 0 {
		t.Fatalf("authorizer calls after anonymous request = %d, want 0", authorizeCalls)
	}

	for _, tc := range []struct {
		method  string
		path    string
		body    string
		ifMatch string
	}{
		{http.MethodPost, "/api/v1/apps/app-1/start", "{", ""},
		{http.MethodPost, "/api/v1/apps/app-1/stop", "{", ""},
		// Missing If-Match and malformed JSON must not preempt the role denial.
		{http.MethodPost, "/api/v1/apps/app-1/upgrade", `{"unexpected":true}`, ""},
		{http.MethodDelete, "/api/v1/apps/app-1", "", ""},
		{http.MethodPost, "/api/v1/apps/app-1/data/delete", `{"unexpected":true}`, ""},
		// naslo-q8s4p: takeover rides the same admin gate (malformed body
		// must not preempt the role denial).
		{http.MethodPost, "/api/v1/apps/app-1/takeover", `{"unexpected":true}`, ""},
		{http.MethodPost, "/api/v1/apps/external/import", `{`, ""},
		// Host container enumeration is an administrative fact (naslo-59xg:
		// same family as host-users and external backup discovery) — the
		// discovery read is admin-gated like the import write.
		{http.MethodGet, "/api/v1/apps/external", "", ""},
	} {
		rec := uhasDo(t, h, tc.method, tc.path, tc.body, tc.ifMatch, true)
		uhasAssertDenied(t, rec)
	}
	if authorizeCalls != 8 {
		t.Fatalf("authorizer calls = %d, want 8 denied authenticated verbs", authorizeCalls)
	}
	if len(lifecycle.startCalls)+len(lifecycle.stopCalls)+len(lifecycle.upgradeCalls)+
		len(lifecycle.uninstallCalls)+len(lifecycle.deleteCalls)+len(lifecycle.takeOverCalls) != 0 {
		t.Fatalf("denied app writes reached lifecycle surface: start=%v stop=%v upgrade=%v uninstall=%v delete=%v takeover=%v",
			lifecycle.startCalls, lifecycle.stopCalls, lifecycle.upgradeCalls, lifecycle.uninstallCalls, lifecycle.deleteCalls, lifecycle.takeOverCalls)
	}
	if len(discovery.importCalls) != 0 {
		t.Fatalf("denied external import reached discovery surface: %+v", discovery.importCalls)
	}
	if discovery.discoverCalls != 0 {
		t.Fatalf("denied external discovery reached discovery surface: %d calls", discovery.discoverCalls)
	}
}

func TestCatalogAdminGateDeniesOrdinaryUserBeforeRequestShape(t *testing.T) {
	authorizeCalls := 0
	svc, catalog, _ := uhasCatalog(t, &authorizeCalls)
	h := svc.Handler()

	if rec := uhasDo(t, h, http.MethodPost, "/api/v1/apps/catalog/sources", `{`, "", false); rec.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous add source = %d, want 401", rec.Code)
	}
	if authorizeCalls != 0 {
		t.Fatalf("authorizer calls after anonymous request = %d, want 0", authorizeCalls)
	}

	for _, tc := range []struct {
		method string
		path   string
		body   string
	}{
		// Install is missing both its idempotency key and a valid body.
		{http.MethodPost, "/api/v1/apps/catalog/install", `{`},
		{http.MethodPost, "/api/v1/apps/catalog/sources", `{`},
		{http.MethodDelete, "/api/v1/apps/catalog/sources/appsrc-1", ""},
	} {
		uhasAssertDenied(t, uhasDo(t, h, tc.method, tc.path, tc.body, "", true))
	}
	if authorizeCalls != 3 {
		t.Fatalf("authorizer calls = %d, want 3 denied authenticated writes", authorizeCalls)
	}
	if len(catalog.installReqs) != 0 || len(catalog.addCalls) != 0 || len(catalog.removed) != 0 {
		t.Fatalf("denied catalog writes reached surface: installs=%v adds=%v removals=%v",
			catalog.installReqs, catalog.addCalls, catalog.removed)
	}
}

func TestAppsAdminGateKeepsSessionOnlyReads(t *testing.T) {
	authorizeCalls := 0
	svc, lifecycle, discovery := uhasApps(t, &authorizeCalls)
	h := svc.Handler()
	// /api/v1/apps/external 不在此列(naslo-59xg):宿主容器枚举是管理
	// 事实,发现读面与导入写面同挂 admin 门(上面 denied 矩阵钉)。
	for _, path := range []string{
		"/api/v1/apps/app-1",
		"/api/v1/apps/app-1/logs?tail=10",
		"/api/v1/apps/app-1/compose",
		"/api/v1/apps/app-1/runtime",
	} {
		rec := uhasDo(t, h, http.MethodGet, path, "", "", true)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s under denied admin gate = %d body=%s, want 200", path, rec.Code, rec.Body.String())
		}
	}
	if authorizeCalls != 0 {
		t.Fatalf("read-only app requests reached authorizer %d times, want 0", authorizeCalls)
	}
	if len(lifecycle.getCalls) != 1 || len(lifecycle.logCalls) != 1 ||
		len(lifecycle.composeCalls) != 1 || len(lifecycle.observeCalls) != 1 || discovery.discoverCalls != 0 {
		t.Fatalf("session-only app reads did not reach surfaces: get=%v logs=%v compose=%v runtime=%v discovery=%d",
			lifecycle.getCalls, lifecycle.logCalls, lifecycle.composeCalls, lifecycle.observeCalls, discovery.discoverCalls)
	}
}

func TestCatalogAdminGateKeepsSessionOnlyReads(t *testing.T) {
	authorizeCalls := 0
	svc, _, _ := uhasCatalog(t, &authorizeCalls)
	h := svc.Handler()
	for _, path := range []string{
		"/api/v1/apps/catalog/sources",
		"/api/v1/apps/catalog/sources/appsrc-1/entries",
		"/api/v1/apps",
	} {
		rec := uhasDo(t, h, http.MethodGet, path, "", "", true)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s under denied admin gate = %d body=%s, want 200", path, rec.Code, rec.Body.String())
		}
	}
	if authorizeCalls != 0 {
		t.Fatalf("read-only catalog requests reached authorizer %d times, want 0", authorizeCalls)
	}
}

func TestAppsAndCatalogRequireAuthorizer(t *testing.T) {
	if _, err := NewAppsService(AppsDeps{
		Lifecycle: &appsStubLifecycle{}, Discovery: &appsStubDiscovery{}, Sessions: uhasSessions{},
	}); !errs.Is(err, errs.CodeInternal) {
		t.Fatalf("NewAppsService without authorizer = %v, want INTERNAL", err)
	}
	if _, err := NewCatalogService(CatalogDeps{
		Catalog: &catalogStubSurface{}, Apps: &catalogStubApps{}, Sessions: uhasSessions{},
	}); !errs.Is(err, errs.CodeInternal) {
		t.Fatalf("NewCatalogService without authorizer = %v, want INTERNAL", err)
	}
}

// Compile-time checks keep these test fixtures aligned with the public API
// surfaces while their behavior remains exercised through HTTP handlers.
var _ SessionResolver = uhasSessions{}
var _ AppsLifecycleSurface = (*appsStubLifecycle)(nil)
var _ ExternalDiscoverySurface = (*appsStubDiscovery)(nil)
var _ CatalogSurface = (*catalogStubSurface)(nil)
var _ CatalogAppsLister = (*catalogStubApps)(nil)
