package api

// apps_discovery_test.go — 已运行容器发现/导入面钉测(naslo-6xx.15):
// 路由形状(字面量 /external 压过 {uid} 通配——发现路由绝不落进单应用
// 记录查询)、会话门、严格解码、显式导入动词的逐字转发与 typed 拒绝
// 透传。身份重验/零触碰/诚实缺席的域语义钉在域测试(discovery_test.go
// /import_test.go);本文件只钉传输面。

import (
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"naslo/internal/errs"
	"naslo/internal/jsonx"
)

func discoveryStubServer(t *testing.T, stub *appsStubDiscovery) *httptest.Server {
	t.Helper()
	svc, err := NewAppsService(AppsDeps{
		Lifecycle: &appsStubLifecycle{},
		Discovery: stub,
		Sessions:  appsStubSessions{},
		Authorize: testAllowAdmin,
	})
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(svc.Handler())
	t.Cleanup(srv.Close)
	return srv
}

func TestAppsExternalDiscoveryRoute(t *testing.T) {
	stub := &appsStubDiscovery{candidates: ExternalCandidatesView{Candidates: []ExternalCandidateView{{
		Project:     "cloudflared",
		ComposePath: "/home/user/.compose/cloudflared/compose.yaml",
		Importable:  true,
		Containers: []ExternalCandidateContainerView{
			{ID: "3fd7affb7ce0", Name: "cloudflared-cloudflared-1", State: "running"},
		},
		ContainerIDs: []string{"3fd7affb7ce0"},
	}, {
		Importable:          false,
		NotImportableReason: "no readable compose-project evidence",
		Containers: []ExternalCandidateContainerView{
			{ID: "aaa9bb8cc7dd", Name: "lonely", State: "running"},
		},
		ContainerIDs: []string{"aaa9bb8cc7dd"},
	}}}}
	srv := discoveryStubServer(t, stub)

	resp := appsDo(t, srv, "GET", "/api/v1/apps/external", appsTestSession, "", "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET external = %d, want 200", resp.StatusCode)
	}
	if stub.discoverCalls != 1 {
		t.Fatalf("discover calls = %d, want 1", stub.discoverCalls)
	}
	var got ExternalCandidatesView
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read body: %v", err)
	}
	if err := jsonx.DecodeStrict(raw, &got); err != nil {
		t.Fatalf("decode body: %v", err)
	}
	if len(got.Candidates) != 2 {
		t.Fatalf("candidates = %+v", got)
	}
	if got.Candidates[0].Project != "cloudflared" || !got.Candidates[0].Importable {
		t.Fatalf("compose candidate = %+v", got.Candidates[0])
	}
	if got.Candidates[1].Importable || got.Candidates[1].NotImportableReason == "" {
		t.Fatalf("standalone candidate = %+v (不可导入候选必须携带诚实原因)", got.Candidates[1])
	}

	// 会话门:无会话 401,发现面不豁免。
	resp = appsDo(t, srv, "GET", "/api/v1/apps/external", "", "", "")
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("unauthenticated discover = %d, want 401", resp.StatusCode)
	}

	// typed 拒绝逐字透传(podman 判别的引擎不支持词)。
	stub.discoverErr = errs.E(errs.CodeUnsupported, "CONTAINER_ENGINE_UNSUPPORTED")
	resp = appsDo(t, srv, "GET", "/api/v1/apps/external", appsTestSession, "", "")
	if resp.StatusCode != errs.CodeUnsupported.HTTPStatus() {
		t.Fatalf("typed refusal = %d, want %d", resp.StatusCode, errs.CodeUnsupported.HTTPStatus())
	}
}

func TestAppsExternalImportRoute(t *testing.T) {
	stub := &appsStubDiscovery{imported: AppView{UID: "app-new", Name: "tunnel", Kind: "ExternalCompose", Status: "Active"}}
	srv := discoveryStubServer(t, stub)

	body := `{"name":"tunnel","composePath":"/home/user/.compose/cloudflared/compose.yaml",` +
		`"project":"cloudflared","containerIds":["3fd7affb7ce0"]}`
	resp := appsDo(t, srv, "POST", "/api/v1/apps/external/import", appsTestSession, "", body)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("POST import = %d, want 200", resp.StatusCode)
	}
	if len(stub.importCalls) != 1 || stub.importCalls[0].Name != "tunnel" ||
		stub.importCalls[0].Project != "cloudflared" ||
		len(stub.importCalls[0].ContainerIDs) != 1 {
		t.Fatalf("forwarded request = %+v", stub.importCalls)
	}
	if len(stub.importActors) != 1 || stub.importActors[0] != "u-admin" {
		t.Fatalf("import actor = %v, want authenticated principal u-admin", stub.importActors)
	}

	// 会话门。
	resp = appsDo(t, srv, "POST", "/api/v1/apps/external/import", "", "", body)
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("unauthenticated import = %d, want 401", resp.StatusCode)
	}

	// 严格解码:未知字段 422(jsonx.DecodeStrict 的形状门,本面同款)。
	resp = appsDo(t, srv, "POST", "/api/v1/apps/external/import", appsTestSession, "",
		`{"name":"tunnel","surprise":1}`)
	if resp.StatusCode != errs.CodeSchemaInvalid.HTTPStatus() {
		t.Fatalf("unknown field = %d, want %d", resp.StatusCode, errs.CodeSchemaInvalid.HTTPStatus())
	}

	// 确认锚缺席由域拒绝,本面只透传词形。
	stub.importErr = errs.E(errs.CodeSchemaInvalid, "containerIds required")
	resp = appsDo(t, srv, "POST", "/api/v1/apps/external/import", appsTestSession, "",
		`{"name":"tunnel","composePath":"/x/compose.yaml","project":"p"}`)
	if resp.StatusCode != errs.CodeSchemaInvalid.HTTPStatus() {
		t.Fatalf("missing anchor = %d, want %d", resp.StatusCode, errs.CodeSchemaInvalid.HTTPStatus())
	}

	// 身份重验失败的 typed 透传(DEPENDENCY_BLOCKED:候选在确认后移动)。
	stub.importErr = errs.E(errs.CodeDependencyBlocked, "identity re-verification failed")
	resp = appsDo(t, srv, "POST", "/api/v1/apps/external/import", appsTestSession, "", body)
	if resp.StatusCode != errs.CodeDependencyBlocked.HTTPStatus() {
		t.Fatalf("identity mismatch = %d, want %d", resp.StatusCode, errs.CodeDependencyBlocked.HTTPStatus())
	}
}
