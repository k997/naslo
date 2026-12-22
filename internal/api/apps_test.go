package api

// apps_test.go — 应用生命周期面钉测(naslo-ufl):会话门、If-Match 版本
// 门(缺席/非整数 428)、删除数据的单独确认门(严格解码 + confirmDataLoss
// 由域裁决)、typed 拒绝逐字透传(域的 NOT_FOUND/DEPENDENCY_BLOCKED/
// NOT_IMPLEMENTED 信封)、观察应答形状(引擎原词 + settle 事实)。
//
// stub 全部本文件独立命名(catalog_test.go 同款纪律:不与并行改动中的
// 既有测试文件共享符号)。

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"naslo/internal/errs"
	"naslo/internal/jsonx"
)

const appsTestSession = "apps-session-token"

// appsStubSessions 只认 appsTestSession。
type appsStubSessions struct{}

func (appsStubSessions) ResolveSession(rawToken string, _ time.Time) (SessionPrincipal, error) {
	if rawToken == appsTestSession {
		return SessionPrincipal{UID: "u-admin", Name: "admin"}, nil
	}
	return SessionPrincipal{}, errs.E(errs.CodeUnauthorized, "apps-test: invalid session")
}

// appsStubLifecycle 是 AppsLifecycleSurface 的可编程 stub:记录调用、
// 按需回 typed 拒绝。
type appsStubLifecycle struct {
	getCalls     []string
	startCalls   []string
	startActors  []string
	stopCalls    []string
	stopActors   []string
	observeCalls []string
	composeCalls []string
	logCalls     []struct {
		uid     string
		service string
		tail    int
	}
	upgradeCalls []struct {
		actor   string
		uid     string
		version int64
		confirm bool
	}
	uninstallCalls []struct {
		actor   string
		uid     string
		version int64
	}
	deleteCalls []struct {
		actor   string
		uid     string
		version int64
		confirm bool
	}
	takeOverCalls []struct {
		actor      string
		uid        string
		version    int64
		confirm    bool
		acceptDevi bool
	}
	observeDriftCalls []string
	ackCalls          []struct {
		actor      string
		uid        string
		version    int64
		acceptDevi bool
	}
	listVolumesCalls []string
	addVolumeCalls   []struct {
		actor string
		uid   string
		req   AppVolumeMappingRequest
	}
	removeVolumeCalls []struct {
		actor     string
		uid       string
		volumeUID string
	}
	observeMountsCalls []string

	app            AppView
	runtime        AppRuntimeView
	logs           AppLogsView
	composeView    AppComposeView
	drift          AppDriftView
	ackApp         AppView
	mappings       []AppDataMappingView
	mountsView     AppVolumeMountsView
	failWith       error
	logsF          error
	upgradeF       error
	uninstallF     error
	deleteF        error
	composeF       error
	takeOverF      error
	observeDriftF  error
	ackF           error
	listVolumesF   error
	addVolumeF     error
	removeVolumeF  error
	observeMountsF error
}

func (s *appsStubLifecycle) GetApp(_ context.Context, uid string) (AppView, error) {
	s.getCalls = append(s.getCalls, uid)
	if s.failWith != nil {
		return AppView{}, s.failWith
	}
	return s.app, nil
}

func (s *appsStubLifecycle) Start(_ context.Context, actorID, uid string) (AppRuntimeView, error) {
	s.startCalls = append(s.startCalls, uid)
	s.startActors = append(s.startActors, actorID)
	if s.failWith != nil {
		return AppRuntimeView{}, s.failWith
	}
	return s.runtime, nil
}

func (s *appsStubLifecycle) Stop(_ context.Context, actorID, uid string) (AppRuntimeView, error) {
	s.stopCalls = append(s.stopCalls, uid)
	s.stopActors = append(s.stopActors, actorID)
	if s.failWith != nil {
		return AppRuntimeView{}, s.failWith
	}
	return s.runtime, nil
}

func (s *appsStubLifecycle) ObserveRuntime(_ context.Context, uid string) (AppRuntimeView, error) {
	s.observeCalls = append(s.observeCalls, uid)
	if s.failWith != nil {
		return AppRuntimeView{}, s.failWith
	}
	return s.runtime, nil
}

func (s *appsStubLifecycle) AppLogs(_ context.Context, uid, service string, tail int) (AppLogsView, error) {
	s.logCalls = append(s.logCalls, struct {
		uid     string
		service string
		tail    int
	}{uid, service, tail})
	if s.logsF != nil {
		return AppLogsView{}, s.logsF
	}
	if s.failWith != nil {
		return AppLogsView{}, s.failWith
	}
	return s.logs, nil
}

func (s *appsStubLifecycle) Upgrade(_ context.Context, actorID, uid string, expectedVersion int64, confirmUpgrade bool) (AppRuntimeView, error) {
	s.upgradeCalls = append(s.upgradeCalls, struct {
		actor   string
		uid     string
		version int64
		confirm bool
	}{actorID, uid, expectedVersion, confirmUpgrade})
	// 域门照实模拟:升级的显式确认由域裁决(false 是 typed
	// PRECONDITION_REQUIRED,lifecycle.go Upgrade 逐字)。
	if !confirmUpgrade {
		return AppRuntimeView{}, errs.E(errs.CodePreconditionRequired,
			"upgrading an application replaces its containers and requires the explicit confirmation")
	}
	if s.upgradeF != nil {
		return AppRuntimeView{}, s.upgradeF
	}
	if s.failWith != nil {
		return AppRuntimeView{}, s.failWith
	}
	return s.runtime, nil
}

func (s *appsStubLifecycle) Uninstall(_ context.Context, actorID, uid string, expectedVersion int64) (AppView, error) {
	s.uninstallCalls = append(s.uninstallCalls, struct {
		actor   string
		uid     string
		version int64
	}{actorID, uid, expectedVersion})
	if s.uninstallF != nil {
		return AppView{}, s.uninstallF
	}
	return s.app, nil
}

func (s *appsStubLifecycle) DeleteData(_ context.Context, actorID, uid string, expectedVersion int64, confirmDataLoss bool) (AppView, error) {
	s.deleteCalls = append(s.deleteCalls, struct {
		actor   string
		uid     string
		version int64
		confirm bool
	}{actorID, uid, expectedVersion, confirmDataLoss})
	// 域门照实模拟:删除数据的单独确认由域裁决(false 是 typed
	// PRECONDITION_REQUIRED,lifecycle.go DeleteData 逐字)。
	if !confirmDataLoss {
		return AppView{}, errs.E(errs.CodePreconditionRequired,
			"deleting application data requires the explicit separate confirmation")
	}
	if s.deleteF != nil {
		return AppView{}, s.deleteF
	}
	return s.app, nil
}

func (s *appsStubLifecycle) TakeOver(_ context.Context, actorID, uid string, expectedVersion int64, confirmTakeover, acceptSecurityDeviations bool) (AppView, error) {
	s.takeOverCalls = append(s.takeOverCalls, struct {
		actor      string
		uid        string
		version    int64
		confirm    bool
		acceptDevi bool
	}{actorID, uid, expectedVersion, confirmTakeover, acceptSecurityDeviations})
	// 域门照实模拟:接管的显式确认由域裁决(false 是 typed
	// PRECONDITION_REQUIRED,takeover.go TakeOver 逐字)。
	if !confirmTakeover {
		return AppView{}, errs.E(errs.CodePreconditionRequired,
			"taking over an imported compose app grants NAS authority to start, stop, upgrade and tear down the user's running stack; it requires the explicit confirmation")
	}
	if s.takeOverF != nil {
		return AppView{}, s.takeOverF
	}
	return s.app, nil
}

// AppCompose 是 compose 只读投影的可编程 stub(naslo-bvc):记录调用、
// 返回预设视图或 typed 拒绝。
func (s *appsStubLifecycle) AppCompose(_ context.Context, uid string) (AppComposeView, error) {
	s.composeCalls = append(s.composeCalls, uid)
	if s.composeF != nil {
		return AppComposeView{}, s.composeF
	}
	return s.composeView, nil
}

// ObserveComposeDrift 是 compose 漂移观察的可编程 stub(naslo-qwbcp)。
func (s *appsStubLifecycle) ObserveComposeDrift(_ context.Context, uid string) (AppDriftView, error) {
	s.observeDriftCalls = append(s.observeDriftCalls, uid)
	if s.observeDriftF != nil {
		return AppDriftView{}, s.observeDriftF
	}
	return s.drift, nil
}

// AcknowledgeCompose 是基线确认的可编程 stub(naslo-qwbcp):记录调用
// (actor/uid/锚版本/豁免开关逐字段),返回预设应答或 typed 拒绝。
func (s *appsStubLifecycle) AcknowledgeCompose(_ context.Context, actorID, uid string, expectedVersion int64, acceptSecurityDeviations bool) (AppView, error) {
	s.ackCalls = append(s.ackCalls, struct {
		actor      string
		uid        string
		version    int64
		acceptDevi bool
	}{actorID, uid, expectedVersion, acceptSecurityDeviations})
	if s.ackF != nil {
		return AppView{}, s.ackF
	}
	return s.ackApp, nil
}

// --- 数据映射面 stub(naslo-0g55d):记录调用、按需回 typed 拒绝。---

func (s *appsStubLifecycle) ListVolumes(_ context.Context, uid string) ([]AppDataMappingView, error) {
	s.listVolumesCalls = append(s.listVolumesCalls, uid)
	if s.listVolumesF != nil {
		return nil, s.listVolumesF
	}
	return s.mappings, nil
}

func (s *appsStubLifecycle) AddVolume(_ context.Context, actorID, uid string, req AppVolumeMappingRequest) (AppDataMappingView, error) {
	s.addVolumeCalls = append(s.addVolumeCalls, struct {
		actor string
		uid   string
		req   AppVolumeMappingRequest
	}{actorID, uid, req})
	if s.addVolumeF != nil {
		return AppDataMappingView{}, s.addVolumeF
	}
	return AppDataMappingView{UID: "appvol-stub", Target: req.Target,
		RefKind: req.RefKind, RefUID: req.RefUID, RefPath: req.RefPath,
		CreatedAt: "2026-11-20T00:00:00Z"}, nil
}

func (s *appsStubLifecycle) RemoveVolume(_ context.Context, actorID, uid, volumeUID string) error {
	s.removeVolumeCalls = append(s.removeVolumeCalls, struct {
		actor     string
		uid       string
		volumeUID string
	}{actorID, uid, volumeUID})
	return s.removeVolumeF
}

func (s *appsStubLifecycle) ObserveVolumeMounts(_ context.Context, uid string) (AppVolumeMountsView, error) {
	s.observeMountsCalls = append(s.observeMountsCalls, uid)
	if s.observeMountsF != nil {
		return AppVolumeMountsView{}, s.observeMountsF
	}
	return s.mountsView, nil
}

func newAppsServer(t *testing.T, surface AppsLifecycleSurface) *httptest.Server {
	t.Helper()
	svc, err := NewAppsService(AppsDeps{
		Lifecycle: surface,
		Discovery: &appsStubDiscovery{},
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

func testAllowAdmin(SessionPrincipal) error { return nil }

func appsDo(t *testing.T, srv *httptest.Server, method, path, session, ifMatch, body string) *http.Response {
	t.Helper()
	req, err := http.NewRequest(method, srv.URL+path, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	if ifMatch != "" {
		req.Header.Set("If-Match", ifMatch)
	}
	if session != "" {
		req.AddCookie(&http.Cookie{Name: SessionCookieName, Value: session})
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = resp.Body.Close() })
	return resp
}

type appsEnvelope struct {
	Error struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

func TestAppsLifecycleRoutesGateAndProject(t *testing.T) {
	stub := &appsStubLifecycle{
		app: AppView{UID: "app-1", Name: "Alpha", Kind: "Generic", Status: "Active",
			EntityVersion: 3, CreatedAt: jsonx.FormatTime(time.Date(2026, 10, 6, 8, 0, 0, 0, time.UTC)),
			UpdatedAt: jsonx.FormatTime(time.Date(2026, 10, 6, 9, 0, 0, 0, time.UTC))},
		runtime: AppRuntimeView{Command: "up", UID: "app-1", Services: []AppRuntimeServiceState{{
			Service: "web", Container: "nas-abc-web-1", Image: "alpine:latest",
			State: "running", Health: "none", ExitCode: 0,
		}}, Redriven: 1, Adjudicated: true},
	}
	srv := newAppsServer(t, stub)

	// 无会话:全路由 401。
	for _, tc := range []struct{ method, path string }{
		{"GET", "/api/v1/apps/app-1"},
		{"GET", "/api/v1/apps/app-1/compose"},
		{"POST", "/api/v1/apps/app-1/start"},
		{"POST", "/api/v1/apps/app-1/stop"},
		{"GET", "/api/v1/apps/app-1/runtime"},
		{"GET", "/api/v1/apps/app-1/logs?tail=100"},
		{"POST", "/api/v1/apps/app-1/upgrade"},
		{"DELETE", "/api/v1/apps/app-1"},
		{"POST", "/api/v1/apps/app-1/data/delete"},
	} {
		resp := appsDo(t, srv, tc.method, tc.path, "", "", "")
		if resp.StatusCode != http.StatusUnauthorized {
			t.Fatalf("%s %s unauthenticated = %d, want 401", tc.method, tc.path, resp.StatusCode)
		}
	}

	// 观察应答:引擎原词 + settle 事实逐字投影。
	resp := appsDo(t, srv, "GET", "/api/v1/apps/app-1/runtime", appsTestSession, "", "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("runtime = %d, want 200", resp.StatusCode)
	}
	if len(stub.observeCalls) != 1 || stub.observeCalls[0] != "app-1" {
		t.Fatalf("observe calls = %v, want [app-1]", stub.observeCalls)
	}

	// start/stop 逐字转发。
	if r := appsDo(t, srv, "POST", "/api/v1/apps/app-1/start", appsTestSession, "", ""); r.StatusCode != http.StatusOK {
		t.Fatalf("start = %d, want 200", r.StatusCode)
	}
	if r := appsDo(t, srv, "POST", "/api/v1/apps/app-1/stop", appsTestSession, "", ""); r.StatusCode != http.StatusOK {
		t.Fatalf("stop = %d, want 200", r.StatusCode)
	}
	if len(stub.startCalls) != 1 || len(stub.stopCalls) != 1 {
		t.Fatalf("start/stop calls = %v/%v, want one each", stub.startCalls, stub.stopCalls)
	}
	if len(stub.startActors) != 1 || stub.startActors[0] != "u-admin" || len(stub.stopActors) != 1 || stub.stopActors[0] != "u-admin" {
		t.Fatalf("start/stop actors = %v/%v, want authenticated principal u-admin", stub.startActors, stub.stopActors)
	}

	// 未注册方法:405(方法语义归面内 mux)。
	if r := appsDo(t, srv, "DELETE", "/api/v1/apps/app-1/start", appsTestSession, "", ""); r.StatusCode != http.StatusMethodNotAllowed {
		t.Fatalf("DELETE start = %d, want 405", r.StatusCode)
	}
}

func TestAppsLifecycleUninstallAndDeleteDataGates(t *testing.T) {
	stub := &appsStubLifecycle{
		app: AppView{UID: "app-1", Name: "Alpha", Kind: "Generic", Status: "Uninstalled",
			EntityVersion: 5, DataDestroyed: false},
	}
	srv := newAppsServer(t, stub)

	// If-Match 缺席:428(不可证版本不动记录)。
	for _, tc := range []struct{ method, path, body string }{
		{"DELETE", "/api/v1/apps/app-1", ""},
		{"POST", "/api/v1/apps/app-1/data/delete", `{"confirmDataLoss":true}`},
	} {
		resp := appsDo(t, srv, tc.method, tc.path, appsTestSession, "", tc.body)
		if resp.StatusCode != http.StatusPreconditionRequired {
			t.Fatalf("%s %s without If-Match = %d, want 428", tc.method, tc.path, resp.StatusCode)
		}
	}

	// If-Match 非整数:428。
	if r := appsDo(t, srv, "DELETE", "/api/v1/apps/app-1", appsTestSession, `"3"`, ""); r.StatusCode != http.StatusPreconditionRequired {
		t.Fatalf("non-integer If-Match = %d, want 428", r.StatusCode)
	}

	// 卸载:版本逐字转发,应答携带新基线。
	resp := appsDo(t, srv, "DELETE", "/api/v1/apps/app-1", appsTestSession, "4", "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("uninstall = %d, want 200", resp.StatusCode)
	}
	if len(stub.uninstallCalls) != 1 || stub.uninstallCalls[0].uid != "app-1" || stub.uninstallCalls[0].version != 4 {
		t.Fatalf("uninstall calls = %+v, want {app-1 4}", stub.uninstallCalls)
	}
	if stub.uninstallCalls[0].actor != "u-admin" {
		t.Fatalf("uninstall actor = %q, want authenticated principal u-admin", stub.uninstallCalls[0].actor)
	}

	// 删除数据:确认布尔缺席是 428 由域裁决;严格解码(unknown field 422)。
	if r := appsDo(t, srv, "POST", "/api/v1/apps/app-1/data/delete", appsTestSession, "5",
		`{"confirmDataLoss":false}`); r.StatusCode != http.StatusPreconditionRequired {
		t.Fatalf("delete without confirmation = %d, want 428 (域 typed 拒绝透传)", r.StatusCode)
	}
	if r := appsDo(t, srv, "POST", "/api/v1/apps/app-1/data/delete", appsTestSession, "5",
		`{"confirmDataLoss":true,"extra":1}`); r.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("delete with unknown field = %d, want 422", r.StatusCode)
	}
	if r := appsDo(t, srv, "POST", "/api/v1/apps/app-1/data/delete", appsTestSession, "5",
		`{"confirmDataLoss":true}`); r.StatusCode != http.StatusOK {
		t.Fatalf("delete = %d, want 200", r.StatusCode)
	}
	if last := stub.deleteCalls[len(stub.deleteCalls)-1]; last.uid != "app-1" || last.version != 5 || !last.confirm {
		t.Fatalf("delete call = %+v, want {app-1 5 true}", last)
	}
	if last := stub.deleteCalls[len(stub.deleteCalls)-1]; last.actor != "u-admin" {
		t.Fatalf("delete actor = %q, want authenticated principal u-admin", last.actor)
	}
}

func TestAppsLifecycleTypedRefusalsPassThrough(t *testing.T) {
	stub := &appsStubLifecycle{
		failWith:   errs.E(errs.CodeNotFound, "no such app"),
		uninstallF: errs.E(errs.CodeDependencyBlocked, "teardown unprovable"),
		deleteF:    errs.E(errs.CodeNotImplemented, "official lifecycle is owned by its integration"),
	}
	srv := newAppsServer(t, stub)

	cases := []struct {
		method, path, ifMatch, body string
		wantErr                     error
		wantCode                    string
		wantStatus                  int
	}{
		{"GET", "/api/v1/apps/app-1", "", "", stub.failWith, "NOT_FOUND", 404},
		{"POST", "/api/v1/apps/app-1/start", "", "", stub.failWith, "NOT_FOUND", 404},
		{"POST", "/api/v1/apps/app-1/stop", "", "", stub.failWith, "NOT_FOUND", 404},
		{"GET", "/api/v1/apps/app-1/runtime", "", "", stub.failWith, "NOT_FOUND", 404},
		{"DELETE", "/api/v1/apps/app-1", "3", "", stub.uninstallF, "DEPENDENCY_BLOCKED", 409},
		// Official 的生命周期归专用集成代码:域 NOT_IMPLEMENTED 逐字透传,
		// 不在通用路径伪装能力(§7)。
		{"POST", "/api/v1/apps/app-1/data/delete", "3", `{"confirmDataLoss":true}`, stub.deleteF, "NOT_IMPLEMENTED", 501},
	}
	for _, tc := range cases {
		resp := appsDo(t, srv, tc.method, tc.path, appsTestSession, tc.ifMatch, tc.body)
		if resp.StatusCode != tc.wantStatus {
			t.Fatalf("%s %s = %d, want %d", tc.method, tc.path, resp.StatusCode, tc.wantStatus)
		}
		var env appsEnvelope
		if err := jsonx.DecodeStrict(readAllApps(t, resp), &env); err != nil {
			t.Fatalf("envelope decode: %v", err)
		}
		if env.Error.Code != tc.wantCode {
			t.Fatalf("%s %s envelope code = %q, want %q", tc.method, tc.path, env.Error.Code, tc.wantCode)
		}
	}
}

// TestAppsComposeRoute 新路由钉测(naslo-bvc):会话门 + 投影逐字透传 +
// typed 拒绝逐字透传(无 compose 面 UNSUPPORTED / 解析失败 SCHEMA_INVALID
// 由域裁决,本面只转发)。
func TestAppsComposeRoute(t *testing.T) {
	stub := &appsStubLifecycle{
		composeView: AppComposeView{UID: "app-1", Services: []AppComposeServiceView{{
			Name: "web", Image: "nginx:1.27",
			Ports:       []AppComposePortView{{Published: "8080", Target: 80, Protocol: "tcp"}},
			Volumes:     []AppComposeVolumeView{{Kind: "volume", Source: "data", Target: "/data"}},
			DependsOn:   []AppComposeDependencyView{{Service: "db", Condition: "service_healthy", Required: true}},
			Healthcheck: &AppComposeHealthcheckView{Test: []string{"CMD", "true"}, Interval: "30s", Retries: 3},
		}}},
	}
	srv := newAppsServer(t, stub)

	resp := appsDo(t, srv, "GET", "/api/v1/apps/app-1/compose", appsTestSession, "", "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("compose = %d, want 200", resp.StatusCode)
	}
	if len(stub.composeCalls) != 1 || stub.composeCalls[0] != "app-1" {
		t.Fatalf("compose calls = %v, want [app-1]", stub.composeCalls)
	}
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read body: %v", err)
	}
	for _, want := range []string{`"uid":"app-1"`, `"name":"web"`, `"published":"8080"`, `"condition":"service_healthy"`, `"interval":"30s"`} {
		if !strings.Contains(string(body), want) {
			t.Errorf("compose body missing %s: %s", want, body)
		}
	}

	// typed 拒绝逐字透传(UNSUPPORTED 422:无 compose 面的记录)。
	stub.composeF = errs.E(errs.CodeUnsupported, "app has no compose declaration")
	resp = appsDo(t, srv, "GET", "/api/v1/apps/app-1/compose", appsTestSession, "", "")
	if resp.StatusCode != errs.CodeUnsupported.HTTPStatus() {
		t.Fatalf("unsupported compose = %d, want %d", resp.StatusCode, errs.CodeUnsupported.HTTPStatus())
	}
}

func TestAppsServiceConstructionRejections(t *testing.T) {
	if _, err := NewAppsService(AppsDeps{Lifecycle: nil, Sessions: appsStubSessions{}}); !errs.Is(err, errs.CodeInternal) {
		t.Fatalf("nil lifecycle = %v, want typed INTERNAL", err)
	}
	if _, err := NewAppsService(AppsDeps{Lifecycle: &appsStubLifecycle{}, Sessions: nil}); !errs.Is(err, errs.CodeInternal) {
		t.Fatalf("nil sessions = %v, want typed INTERNAL", err)
	}
	if _, err := NewAppsService(AppsDeps{Lifecycle: &appsStubLifecycle{}, Sessions: appsStubSessions{}}); !errs.Is(err, errs.CodeInternal) {
		t.Fatalf("nil discovery = %v, want typed INTERNAL (naslo-6xx.15:发现/导入面必填,不存在无面的路由)", err)
	}
	if _, err := NewAppsService(AppsDeps{
		Lifecycle: &appsStubLifecycle{}, Discovery: &appsStubDiscovery{}, Sessions: appsStubSessions{},
	}); !errs.Is(err, errs.CodeInternal) {
		t.Fatalf("nil authorizer = %v, want typed INTERNAL", err)
	}
}

// appsStubDiscovery 是 ExternalDiscoverySurface 的可编程 stub:记录调用、
// 按需回 typed 拒绝(发现/导入面钉测用)。
type appsStubDiscovery struct {
	discoverCalls int
	importCalls   []ExternalImportRequest
	importActors  []string
	candidates    ExternalCandidatesView
	imported      AppView
	discoverErr   error
	importErr     error
}

func (s *appsStubDiscovery) DiscoverExternal(_ context.Context) (ExternalCandidatesView, error) {
	s.discoverCalls++
	if s.discoverErr != nil {
		return ExternalCandidatesView{}, s.discoverErr
	}
	return s.candidates, nil
}

func (s *appsStubDiscovery) ImportRunning(_ context.Context, actorID string, req ExternalImportRequest) (AppView, error) {
	s.importCalls = append(s.importCalls, req)
	s.importActors = append(s.importActors, actorID)
	if s.importErr != nil {
		return AppView{}, s.importErr
	}
	return s.imported, nil
}

// TestAppsLifecycleLogsRoute 钉有界日志回看路由(naslo-4kl):tail 必给
// 且是整数形状(缺席/非整数 SCHEMA_INVALID,本面形状门);service 查询
// 参数与 tail 逐字转发;应答投影(command/uid/service/tail/text + settle
// 事实);typed 拒绝逐字透传。
func TestAppsLifecycleLogsRoute(t *testing.T) {
	stub := &appsStubLifecycle{
		logs: AppLogsView{Command: "logs", UID: "app-1", Service: "web", Tail: 500,
			Text: "naslo-vertical-marker\n", Redriven: 0},
	}
	srv := newAppsServer(t, stub)

	if r := appsDo(t, srv, "GET", "/api/v1/apps/app-1/logs", appsTestSession, "", ""); r.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("logs without tail = %d, want 422 (tail 必给)", r.StatusCode)
	}
	if r := appsDo(t, srv, "GET", "/api/v1/apps/app-1/logs?tail=abc", appsTestSession, "", ""); r.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("logs non-integer tail = %d, want 422", r.StatusCode)
	}

	resp := appsDo(t, srv, "GET", "/api/v1/apps/app-1/logs?tail=500&service=web", appsTestSession, "", "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("logs = %d, want 200", resp.StatusCode)
	}
	if len(stub.logCalls) != 1 {
		t.Fatalf("log calls = %+v, want exactly one", stub.logCalls)
	}
	call := stub.logCalls[0]
	if call.uid != "app-1" || call.service != "web" || call.tail != 500 {
		t.Fatalf("log call = %+v, want {app-1 web 500} (逐字转发)", call)
	}
	var view AppLogsView
	if err := jsonx.DecodeStrict(readAllApps(t, resp), &view); err != nil {
		t.Fatalf("view decode: %v", err)
	}
	if view.Command != "logs" || view.UID != "app-1" || view.Service != "web" || view.Tail != 500 ||
		view.Text != "naslo-vertical-marker\n" {
		t.Fatalf("logs view = %+v, want the read-back projected verbatim", view)
	}

	// typed 拒绝(SCHEMA_INVALID:区间外 tail 由 provider 的 pinned 语法
	// 拒绝,域逐字上抛;这里以 stub 模拟域出口的形状)逐字透传。
	stub2 := &appsStubLifecycle{logsF: errs.E(errs.CodeSchemaInvalid,
		"the log tail must be between 1 and 10000 lines")}
	srv2 := newAppsServer(t, stub2)
	resp2 := appsDo(t, srv2, "GET", "/api/v1/apps/app-1/logs?tail=20000", appsTestSession, "", "")
	if resp2.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("out-of-range tail = %d, want 422", resp2.StatusCode)
	}
	var env appsEnvelope
	if err := jsonx.DecodeStrict(readAllApps(t, resp2), &env); err != nil {
		t.Fatalf("envelope decode: %v", err)
	}
	if env.Error.Code != "SCHEMA_INVALID" || env.Error.Message != "the log tail must be between 1 and 10000 lines" {
		t.Fatalf("envelope = %s/%q, want the provider's verbatim refusal", env.Error.Code, env.Error.Message)
	}
}

// TestAppsLifecycleUpgradeRoute 钉升级路由(§7 用户触发;破坏性面):
// If-Match 门(缺席/非整数 428)、确认布尔门(缺席/false 428,域 typed
// 拒绝透传)、严格解码、If-Match+确认逐字转发、观察应答投影、typed
// 拒绝逐字透传。
func TestAppsLifecycleUpgradeRoute(t *testing.T) {
	stub := &appsStubLifecycle{
		runtime: AppRuntimeView{Command: "upgrade", UID: "app-1", Services: []AppRuntimeServiceState{{
			Service: "web", Container: "nas-abc-web-1", State: "running", Health: "", ExitCode: 0,
		}}},
	}
	srv := newAppsServer(t, stub)

	// If-Match 缺席:428(不可证版本不执行破坏性动作)。
	if r := appsDo(t, srv, "POST", "/api/v1/apps/app-1/upgrade", appsTestSession, "",
		`{"confirmUpgrade":true}`); r.StatusCode != http.StatusPreconditionRequired {
		t.Fatalf("upgrade without If-Match = %d, want 428", r.StatusCode)
	}
	// 确认布尔缺席体:严格解码拒绝(空体不是合法 JSON 文档,422)。
	if r := appsDo(t, srv, "POST", "/api/v1/apps/app-1/upgrade", appsTestSession, "3",
		""); r.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("upgrade without body = %d, want 422 SCHEMA_INVALID", r.StatusCode)
	}
	// confirmUpgrade=false:域 typed 428 透传(零效应)。
	if r := appsDo(t, srv, "POST", "/api/v1/apps/app-1/upgrade", appsTestSession, "3",
		`{"confirmUpgrade":false}`); r.StatusCode != http.StatusPreconditionRequired {
		t.Fatalf("upgrade without confirmation = %d, want 428", r.StatusCode)
	}
	// unknown field:422。
	if r := appsDo(t, srv, "POST", "/api/v1/apps/app-1/upgrade", appsTestSession, "3",
		`{"confirmUpgrade":true,"extra":1}`); r.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("upgrade with unknown field = %d, want 422", r.StatusCode)
	}

	// 确认升级:If-Match 与确认布尔逐字转发;应答是收敛腿的观察
	// (command=upgrade;不是新版本号——升级不写记录)。
	resp := appsDo(t, srv, "POST", "/api/v1/apps/app-1/upgrade", appsTestSession, "3",
		`{"confirmUpgrade":true}`)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("upgrade = %d, want 200", resp.StatusCode)
	}
	if len(stub.upgradeCalls) != 2 {
		t.Fatalf("upgrade calls = %+v, want two (形状门在面内先行拦截;域只见到 false-gate 与最终确认)", stub.upgradeCalls)
	}
	if call := stub.upgradeCalls[len(stub.upgradeCalls)-1]; call.uid != "app-1" || call.version != 3 || !call.confirm {
		t.Fatalf("final upgrade call = %+v, want {app-1 3 true}", call)
	}
	if call := stub.upgradeCalls[len(stub.upgradeCalls)-1]; call.actor != "u-admin" {
		t.Fatalf("upgrade actor = %q, want authenticated principal u-admin", call.actor)
	}
	var view AppRuntimeView
	if err := jsonx.DecodeStrict(readAllApps(t, resp), &view); err != nil {
		t.Fatalf("view decode: %v", err)
	}
	if view.Command != "upgrade" || view.UID != "app-1" || len(view.Services) != 1 {
		t.Fatalf("upgrade view = %+v, want the converge read-back", view)
	}

	// typed 拒绝逐字透传:确认锚漂移(RESOURCE_VERSION_CONFLICT)。
	stub2 := &appsStubLifecycle{upgradeF: errs.E(errs.CodeVersionConflict,
		"app app-1 changed under the caller: expected entity_version 3, current 4")}
	srv2 := newAppsServer(t, stub2)
	resp2 := appsDo(t, srv2, "POST", "/api/v1/apps/app-1/upgrade", appsTestSession, "3",
		`{"confirmUpgrade":true}`)
	if resp2.StatusCode != http.StatusConflict {
		t.Fatalf("stale anchor upgrade = %d, want 409", resp2.StatusCode)
	}
	var env appsEnvelope
	if err := jsonx.DecodeStrict(readAllApps(t, resp2), &env); err != nil {
		t.Fatalf("envelope decode: %v", err)
	}
	if env.Error.Code != "RESOURCE_VERSION_CONFLICT" {
		t.Fatalf("envelope code = %q, want RESOURCE_VERSION_CONFLICT", env.Error.Code)
	}
}

func readAllApps(t *testing.T, resp *http.Response) []byte {
	t.Helper()
	// fail loud(naslo-5omdh):读体错误不得与 EOF 同待遇——静默截断体会
	// 以解析失败或宽松断言仍绿,掩盖短体/连接掐断。
	buf, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return buf
}

// TestAppsTakeOverRoute 钉显式接管路由(naslo-q8s4p;admin 角色门已由
// apps_admin_gate_test.go 的通用路由用例覆盖):本钉测钉门序与词形——
// 会话门先于一切;If-Match 缺席/非整数 428(不可证版本不动记录、不执行
// 权威动作);confirmTakeover 缺席/false 是域 typed PRECONDITION_REQUIRED
// 逐字透传(428,零效应);严格解码(unknown field 422);
// acceptSecurityDeviations 豁免开关布尔逐字转发(naslo-41uf1 同形状);
// 版本锚逐字转发;域的确定性拒绝(已接管/漂移)与版本冲突逐字透传。
func TestAppsTakeOverRoute(t *testing.T) {
	stub := &appsStubLifecycle{
		app: AppView{UID: "app-1", Name: "tunnel", Kind: "ExternalCompose", Status: "Active",
			ComposeProject: "tunnelproj", Management: "TakenOver", EntityVersion: 7},
	}
	srv := newAppsServer(t, stub)

	// 未认证:401,先于一切门。
	if r := appsDo(t, srv, "POST", "/api/v1/apps/app-1/takeover", "", "7", `{"confirmTakeover":true}`); r.StatusCode != http.StatusUnauthorized {
		t.Fatalf("unauthenticated takeover = %d, want 401", r.StatusCode)
	}
	// If-Match 缺席:428。
	if r := appsDo(t, srv, "POST", "/api/v1/apps/app-1/takeover", appsTestSession, "", `{"confirmTakeover":true}`); r.StatusCode != http.StatusPreconditionRequired {
		t.Fatalf("takeover without If-Match = %d, want 428", r.StatusCode)
	}
	// If-Match 非整数:428。
	if r := appsDo(t, srv, "POST", "/api/v1/apps/app-1/takeover", appsTestSession, `"7"`, `{"confirmTakeover":true}`); r.StatusCode != http.StatusPreconditionRequired {
		t.Fatalf("non-integer If-Match = %d, want 428", r.StatusCode)
	}
	// 确认布尔缺席:域 typed PRECONDITION_REQUIRED 逐字透传(428)。
	if r := appsDo(t, srv, "POST", "/api/v1/apps/app-1/takeover", appsTestSession, "7", `{}`); r.StatusCode != http.StatusPreconditionRequired {
		t.Fatalf("takeover without confirmation = %d, want 428", r.StatusCode)
	}
	// 严格解码:unknown field 422。
	if r := appsDo(t, srv, "POST", "/api/v1/apps/app-1/takeover", appsTestSession, "7", `{"confirmTakeover":true,"extra":1}`); r.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("takeover with unknown field = %d, want 422", r.StatusCode)
	}
	// 成功路径:确认 + 豁免开关布尔逐字转发,版本锚逐字转发,应答是接管
	// 后的记录(management/composeProject 字段在场)。
	stub.takeOverCalls = nil
	resp := appsDo(t, srv, "POST", "/api/v1/apps/app-1/takeover", appsTestSession, "6",
		`{"confirmTakeover":true,"acceptSecurityDeviations":true}`)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("takeover = %d, want 200", resp.StatusCode)
	}
	var got AppView
	if err := jsonx.DecodeStrict(readAllApps(t, resp), &got); err != nil {
		t.Fatalf("takeover answer decode: %v", err)
	}
	if got.UID != "app-1" || got.Kind != "ExternalCompose" || got.ComposeProject != "tunnelproj" || got.Management != "TakenOver" {
		t.Fatalf("takeover answer = %+v, want the taken-over record projection", got)
	}
	if len(stub.takeOverCalls) != 1 {
		t.Fatalf("takeover calls = %d, want 1", len(stub.takeOverCalls))
	}
	last := stub.takeOverCalls[0]
	if last.uid != "app-1" || last.version != 6 || !last.confirm || !last.acceptDevi {
		t.Fatalf("takeover call = %+v, want {app-1 6 confirm+acceptDevi}", last)
	}
	if last.actor != "u-admin" {
		t.Fatalf("takeover actor = %q, want authenticated principal u-admin", last.actor)
	}

	// 域的确定性拒绝逐字透传:已接管(DEPENDENCY_BLOCKED)与版本锚漂移
	// (RESOURCE_VERSION_CONFLICT)——本面只转发,不翻译。
	stub.takeOverF = errs.E(errs.CodeDependencyBlocked, "app app-1 is already taken over")
	r := appsDo(t, srv, "POST", "/api/v1/apps/app-1/takeover", appsTestSession, "7", `{"confirmTakeover":true}`)
	if r.StatusCode != http.StatusConflict {
		t.Fatalf("already-taken-over = %d, want 409", r.StatusCode)
	}
	var env appsEnvelope
	if err := jsonx.DecodeStrict(readAllApps(t, r), &env); err != nil {
		t.Fatalf("envelope decode: %v", err)
	}
	if env.Error.Code != "DEPENDENCY_BLOCKED" {
		t.Fatalf("envelope code = %q, want DEPENDENCY_BLOCKED verbatim", env.Error.Code)
	}
	stub.takeOverCalls = nil
	stub.takeOverF = errs.E(errs.CodeVersionConflict, "app app-1 changed under the caller: expected entity_version 7, current 9")
	r = appsDo(t, srv, "POST", "/api/v1/apps/app-1/takeover", appsTestSession, "7", `{"confirmTakeover":true}`)
	if r.StatusCode != http.StatusConflict {
		t.Fatalf("stale anchor = %d, want 409", r.StatusCode)
	}
	if err := jsonx.DecodeStrict(readAllApps(t, r), &env); err != nil {
		t.Fatalf("envelope decode: %v", err)
	}
	if env.Error.Code != "RESOURCE_VERSION_CONFLICT" {
		t.Fatalf("envelope code = %q, want RESOURCE_VERSION_CONFLICT verbatim", env.Error.Code)
	}
}
