package api

// officialapps_test.go — 官方集成管理面的钉测(naslo-27se,GAP-01 安装面;
// naslo-z7qd 生命周期面):会话门、admin 角色门、请求形状门(次序即语义)、
// 成功投影(201/200 信封)、If-Match 门(428)、typed 拒绝逐字透传、构造期
// fail-closed、媒体挂载/External 声明的腿归属门。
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

const officialTestSession = "official-session-token"

// officialStubSessions 只认 officialTestSession(管理员主体)。
type officialStubSessions struct{}

func (officialStubSessions) ResolveSession(rawToken string, _ time.Time) (SessionPrincipal, error) {
	if rawToken == officialTestSession {
		return SessionPrincipal{UID: "u-admin", Name: "admin"}, nil
	}
	return SessionPrincipal{}, errs.E(errs.CodeUnauthorized, "official-test: invalid session")
}

// officialStubSurface 是 OfficialAppsSurface 的可编程 stub:记录调用
// (actor + 请求投影)、按需回 typed 拒绝。
type officialStubSurface struct {
	jellyfinReqs   []OfficialInstallRequest
	jellyfinActors []string
	immichReqs     []OfficialInstallRequest
	immichActors   []string
	jellyfinRes    OfficialInstallResponse
	immichRes      OfficialInstallResponse
	failWith       error

	lifecycleCalls []string
	lifecycleUID   []string
	lifecycleVer   []int64
	lifecycleBody  []OfficialUpgradeRequest
	lifecycleOK    []bool
	lifecycleActor []string
	runtimeRes     AppRuntimeView
	upgradeRes     OfficialUpgradeView
	appRes         AppView

	observeCalls []string
	observeRes   AppRuntimeView

	rollbacks   []officialRollbackCall
	rollbackRes OfficialRecoveryView
}

type officialRollbackCall struct {
	actor   string
	uid     string
	confirm bool
}

func (s *officialStubSurface) RecoveryRollback(_ context.Context, actorID, uid string, confirmRollback bool) (OfficialRecoveryView, error) {
	// 调用先记账再按需拒绝:false 确认逐字到达面的钉需要它。
	s.rollbacks = append(s.rollbacks, officialRollbackCall{actor: actorID, uid: uid, confirm: confirmRollback})
	if s.failWith != nil {
		return OfficialRecoveryView{}, s.failWith
	}
	return s.rollbackRes, nil
}

func (s *officialStubSurface) InstallJellyfin(_ context.Context, actorID string, req OfficialInstallRequest) (OfficialInstallResponse, error) {
	if s.failWith != nil {
		return OfficialInstallResponse{}, s.failWith
	}
	s.jellyfinReqs = append(s.jellyfinReqs, req)
	s.jellyfinActors = append(s.jellyfinActors, actorID)
	return s.jellyfinRes, nil
}

func (s *officialStubSurface) InstallImmich(_ context.Context, actorID string, req OfficialInstallRequest) (OfficialInstallResponse, error) {
	if s.failWith != nil {
		return OfficialInstallResponse{}, s.failWith
	}
	s.immichReqs = append(s.immichReqs, req)
	s.immichActors = append(s.immichActors, actorID)
	return s.immichRes, nil
}

func (s *officialStubSurface) Start(_ context.Context, actorID, uid string) (AppRuntimeView, error) {
	if s.failWith != nil {
		return AppRuntimeView{}, s.failWith
	}
	s.lifecycleCalls = append(s.lifecycleCalls, "start")
	s.lifecycleUID = append(s.lifecycleUID, uid)
	s.lifecycleActor = append(s.lifecycleActor, actorID)
	return s.runtimeRes, nil
}

func (s *officialStubSurface) Stop(_ context.Context, actorID, uid string) (AppRuntimeView, error) {
	if s.failWith != nil {
		return AppRuntimeView{}, s.failWith
	}
	s.lifecycleCalls = append(s.lifecycleCalls, "stop")
	s.lifecycleUID = append(s.lifecycleUID, uid)
	s.lifecycleActor = append(s.lifecycleActor, actorID)
	return s.runtimeRes, nil
}

func (s *officialStubSurface) Upgrade(_ context.Context, actorID, uid string, expectedVersion int64,
	req OfficialUpgradeRequest) (OfficialUpgradeView, error) {
	if s.failWith != nil {
		return OfficialUpgradeView{}, s.failWith
	}
	s.lifecycleCalls = append(s.lifecycleCalls, "upgrade")
	s.lifecycleUID = append(s.lifecycleUID, uid)
	s.lifecycleVer = append(s.lifecycleVer, expectedVersion)
	s.lifecycleBody = append(s.lifecycleBody, req)
	s.lifecycleActor = append(s.lifecycleActor, actorID)
	return s.upgradeRes, nil
}

// ObserveRuntime 是只读观察的 stub(naslo-sqfed):记录 uid、回投影;观察
// 不是管理写动作,不携带 actor。
func (s *officialStubSurface) ObserveRuntime(_ context.Context, uid string) (AppRuntimeView, error) {
	if s.failWith != nil {
		return AppRuntimeView{}, s.failWith
	}
	s.observeCalls = append(s.observeCalls, uid)
	return s.observeRes, nil
}

func (s *officialStubSurface) Uninstall(_ context.Context, actorID, uid string, expectedVersion int64) (AppView, error) {
	if s.failWith != nil {
		return AppView{}, s.failWith
	}
	s.lifecycleCalls = append(s.lifecycleCalls, "uninstall")
	s.lifecycleUID = append(s.lifecycleUID, uid)
	s.lifecycleVer = append(s.lifecycleVer, expectedVersion)
	s.lifecycleActor = append(s.lifecycleActor, actorID)
	return s.appRes, nil
}

func (s *officialStubSurface) DeleteData(_ context.Context, actorID, uid string, expectedVersion int64,
	confirmDataLoss bool) (AppView, error) {
	if s.failWith != nil {
		return AppView{}, s.failWith
	}
	s.lifecycleCalls = append(s.lifecycleCalls, "deleteData")
	s.lifecycleUID = append(s.lifecycleUID, uid)
	s.lifecycleVer = append(s.lifecycleVer, expectedVersion)
	s.lifecycleOK = append(s.lifecycleOK, confirmDataLoss)
	s.lifecycleActor = append(s.lifecycleActor, actorID)
	return s.appRes, nil
}

func newOfficialServer(t *testing.T, surface OfficialAppsSurface, authorize OfficialAppsAuthorizer) *httptest.Server {
	t.Helper()
	svc, err := NewOfficialAppsService(OfficialAppsDeps{
		Surface:   surface,
		Sessions:  officialStubSessions{},
		Authorize: authorize,
	})
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(svc.Handler())
	t.Cleanup(srv.Close)
	return srv
}

func officialDo(t *testing.T, srv *httptest.Server, method, path, session, body string) *http.Response {
	t.Helper()
	return officialDoMatch(t, srv, method, path, session, "", body)
}

// officialDoMatch 同 officialDo,另带 If-Match 头(乐观并发基线;空 = 不带头)。
func officialDoMatch(t *testing.T, srv *httptest.Server, method, path, session, ifMatch, body string) *http.Response {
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

type officialEnvelope struct {
	App struct {
		UID            string `json:"uid"`
		Name           string `json:"name"`
		Kind           string `json:"kind"`
		Status         string `json:"status"`
		ComposeProject string `json:"composeProject"`
		Management     string `json:"management"`
		EntityVersion  int64  `json:"entityVersion"`
		DataDestroyed  bool   `json:"dataDestroyed"`
		CreatedAt      string `json:"createdAt"`
		UpdatedAt      string `json:"updatedAt"`
	} `json:"app"`
	Instance struct {
		AppInstanceUID    string `json:"appInstanceUid"`
		BaseURL           string `json:"baseUrl"`
		BackendVersion    string `json:"backendVersion"`
		SupportedContract string `json:"supportedContract"`
	} `json:"instance"`
	Error struct {
		Code    string            `json:"code"`
		Message string            `json:"message"`
		Details map[string]string `json:"details"`
	} `json:"error"`
}

func decodeOfficialEnvelope(t *testing.T, resp *http.Response) officialEnvelope {
	t.Helper()
	var e officialEnvelope
	if err := jsonx.DecodeStrict(readAllOfficial(t, resp), &e); err != nil {
		t.Fatalf("envelope decode: %v", err)
	}
	return e
}

func readAllOfficial(t *testing.T, resp *http.Response) []byte {
	t.Helper()
	// fail loud(naslo-5omdh):读体错误不得与 EOF 同待遇——静默截断体会
	// 以解析失败或宽松断言仍绿,掩盖短体/连接掐断。
	buf, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return buf
}

func officialStubResponse() OfficialInstallResponse {
	return OfficialInstallResponse{
		App: AppView{UID: "app-1", Name: "Media", Kind: "Official", Status: "Active", EntityVersion: 1},
		Instance: OfficialInstanceView{
			AppInstanceUID: "app-1", BaseURL: "http://127.0.0.1:8096",
			BackendVersion: "12.1.0", SupportedContract: "jellyfin-12.1",
		},
	}
}

// 门钉:无会话 401(缺席词逐字),非 admin 403,坏令牌 401。
func TestOfficialAppsGates(t *testing.T) {
	surface := &officialStubSurface{jellyfinRes: officialStubResponse()}
	srv := newOfficialServer(t, surface, testAllowAdmin)
	resp := officialDo(t, srv, http.MethodPost, "/api/v1/apps/official/jellyfin/install", "",
		`{"name":"Media","hostPort":8096}`)
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("no session = %d, want 401", resp.StatusCode)
	}
	if e := decodeOfficialEnvelope(t, resp); e.Error.Code != "UNAUTHORIZED" ||
		e.Error.Message != "apps: session required" {
		t.Fatalf("401 envelope = %+v, want the apps face word verbatim", e.Error)
	}
	resp = officialDo(t, srv, http.MethodPost, "/api/v1/apps/official/jellyfin/install", "wrong-token",
		`{"name":"Media","hostPort":8096}`)
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("bad token = %d, want 401", resp.StatusCode)
	}
	if len(surface.jellyfinReqs) != 0 {
		t.Fatalf("ungated requests must not reach the surface: %+v", surface.jellyfinReqs)
	}

	deny := func(SessionPrincipal) error {
		return errs.E(errs.CodePermissionDenied, "apps: managing apps requires the admin role", "principal", "u-admin")
	}
	srv2 := newOfficialServer(t, surface, deny)
	resp = officialDo(t, srv2, http.MethodPost, "/api/v1/apps/official/jellyfin/install", officialTestSession,
		`{"name":"Media","hostPort":8096}`)
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("non-admin = %d, want 403", resp.StatusCode)
	}
	if e := decodeOfficialEnvelope(t, resp); e.Error.Code != "PERMISSION_DENIED" {
		t.Fatalf("403 envelope = %+v", e.Error)
	}
	if len(surface.jellyfinReqs) != 0 {
		t.Fatalf("role-refused requests must not reach the surface: %+v", surface.jellyfinReqs)
	}
}

// 形状门:端口区间/未知字段/超预算——拒绝不触达编排面。
func TestOfficialAppsShapeGate(t *testing.T) {
	surface := &officialStubSurface{jellyfinRes: officialStubResponse()}
	srv := newOfficialServer(t, surface, testAllowAdmin)
	for _, body := range []string{
		`{"name":"Media","hostPort":0}`,
		`{"name":"Media","hostPort":65536}`,
		`{"name":"Media","hostPort":-1}`,
		`{"name":"Media","hostPort":8096,"kind":"Official"}`,
	} {
		resp := officialDo(t, srv, http.MethodPost, "/api/v1/apps/official/jellyfin/install", officialTestSession, body)
		if resp.StatusCode != errs.CodeSchemaInvalid.HTTPStatus() {
			t.Fatalf("body %s = %d, want 422", body, resp.StatusCode)
		}
		if e := decodeOfficialEnvelope(t, resp); e.Error.Code != "SCHEMA_INVALID" {
			t.Fatalf("body %s envelope = %+v", body, e.Error)
		}
	}
	big := `{"name":"` + strings.Repeat("x", MaxOfficialInstallBodyBytes) + `","hostPort":8096}`
	resp := officialDo(t, srv, http.MethodPost, "/api/v1/apps/official/jellyfin/install", officialTestSession, big)
	if resp.StatusCode != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversize body = %d, want 413", resp.StatusCode)
	}
	if len(surface.jellyfinReqs) != 0 {
		t.Fatalf("refused bodies must not reach the surface: %+v", surface.jellyfinReqs)
	}
}

// 成功投影:201 + app/instance 两个信封字段;actor 是已认证主体;两个
// kind 各自路由。
func TestOfficialAppsInstallProjection(t *testing.T) {
	surface := &officialStubSurface{
		jellyfinRes: officialStubResponse(),
		immichRes: OfficialInstallResponse{
			App: AppView{UID: "app-2", Name: "Photos", Kind: "Official", Status: "Active", EntityVersion: 1},
			Instance: OfficialInstanceView{
				AppInstanceUID: "app-2", BaseURL: "http://127.0.0.1:2283",
				BackendVersion: "3.2.4", SupportedContract: "immich-3.2",
			},
		},
	}
	srv := newOfficialServer(t, surface, testAllowAdmin)
	resp := officialDo(t, srv, http.MethodPost, "/api/v1/apps/official/jellyfin/install", officialTestSession,
		`{"name":"Media","hostPort":8096}`)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("jellyfin install = %d, want 201", resp.StatusCode)
	}
	e := decodeOfficialEnvelope(t, resp)
	if e.App.UID != "app-1" || e.App.Kind != "Official" || e.Instance.AppInstanceUID != "app-1" ||
		e.Instance.BaseURL != "http://127.0.0.1:8096" || e.Instance.BackendVersion != "12.1.0" ||
		e.Instance.SupportedContract != "jellyfin-12.1" {
		t.Fatalf("jellyfin projection = %+v", e)
	}
	if len(surface.jellyfinReqs) != 1 || surface.jellyfinReqs[0].Name != "Media" ||
		surface.jellyfinReqs[0].HostPort != 8096 || surface.jellyfinActors[0] != "u-admin" {
		t.Fatalf("jellyfin surface call = %+v actors=%v", surface.jellyfinReqs, surface.jellyfinActors)
	}

	resp = officialDo(t, srv, http.MethodPost, "/api/v1/apps/official/immich/install", officialTestSession,
		`{"name":"Photos","hostPort":2283}`)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("immich install = %d, want 201", resp.StatusCode)
	}
	e = decodeOfficialEnvelope(t, resp)
	if e.App.UID != "app-2" || e.Instance.BackendVersion != "3.2.4" || e.Instance.SupportedContract != "immich-3.2" {
		t.Fatalf("immich projection = %+v", e)
	}
	if len(surface.immichReqs) != 1 || surface.immichReqs[0].HostPort != 2283 {
		t.Fatalf("immich surface call = %+v", surface.immichReqs)
	}

	// 方法分派:GET 落 405。
	resp = officialDo(t, srv, http.MethodGet, "/api/v1/apps/official/jellyfin/install", officialTestSession, "")
	if resp.StatusCode != http.StatusMethodNotAllowed {
		t.Fatalf("GET install = %d, want 405", resp.StatusCode)
	}
}

// typed 拒绝逐字透传(编排面的失败原样上浮:安装冲突/启动失败/登记
// 冲突都是编排面的 typed 事实)。
func TestOfficialAppsTypedPassthrough(t *testing.T) {
	surface := &officialStubSurface{failWith: errs.E(errs.CodeAlreadyExists,
		"apps: an Active Official app named \"Media\" already exists; the install verb resumes it instead",
		"name", "Media")}
	srv := newOfficialServer(t, surface, testAllowAdmin)
	resp := officialDo(t, srv, http.MethodPost, "/api/v1/apps/official/immich/install", officialTestSession,
		`{"name":"Media","hostPort":2283}`)
	if resp.StatusCode != errs.CodeAlreadyExists.HTTPStatus() {
		t.Fatalf("typed refusal = %d, want %d", resp.StatusCode, errs.CodeAlreadyExists.HTTPStatus())
	}
	e := decodeOfficialEnvelope(t, resp)
	if e.Error.Code != "ALREADY_EXISTS" || !strings.Contains(e.Error.Message, "resumes it instead") {
		t.Fatalf("refusal envelope = %+v, want the surface's typed words verbatim", e.Error)
	}
}

// 构造期 fail-closed:三个注入面缺一不可。
func TestOfficialAppsConstructionFailClosed(t *testing.T) {
	surface := &officialStubSurface{}
	if _, err := NewOfficialAppsService(OfficialAppsDeps{Sessions: officialStubSessions{}, Authorize: testAllowAdmin}); err == nil {
		t.Fatal("missing install surface accepted")
	}
	if _, err := NewOfficialAppsService(OfficialAppsDeps{Surface: surface, Authorize: testAllowAdmin}); err == nil {
		t.Fatal("missing session resolver accepted")
	}
	if _, err := NewOfficialAppsService(OfficialAppsDeps{Surface: surface, Sessions: officialStubSessions{}}); err == nil {
		t.Fatal("missing admin authorizer accepted")
	}
}

// 生命周期门的钉测(naslo-z7qd):五条新动词同样 会话门 → admin 角色门 →
// 请求形状门(次序即语义),ungated 请求不触达编排面。
func TestOfficialAppsLifecycleGates(t *testing.T) {
	surface := &officialStubSurface{}
	srv := newOfficialServer(t, surface, testAllowAdmin)
	verbs := []struct {
		method string
		path   string
		body   string
	}{
		{http.MethodPost, "/api/v1/apps/official/app-1/start", ""},
		{http.MethodPost, "/api/v1/apps/official/app-1/stop", ""},
		{http.MethodPost, "/api/v1/apps/official/app-1/upgrade", `{"hostPort":8096}`},
		{http.MethodDelete, "/api/v1/apps/official/app-1", ""},
		{http.MethodPost, "/api/v1/apps/official/app-1/data/delete", `{"confirmDataLoss":true}`},
	}
	for _, v := range verbs {
		resp := officialDoMatch(t, srv, v.method, v.path, "", "7", v.body)
		if resp.StatusCode != http.StatusUnauthorized {
			t.Fatalf("%s %s no session = %d, want 401", v.method, v.path, resp.StatusCode)
		}
		if e := decodeOfficialEnvelope(t, resp); e.Error.Code != "UNAUTHORIZED" ||
			e.Error.Message != "apps: session required" {
			t.Fatalf("%s %s 401 envelope = %+v, want the apps face word verbatim", v.method, v.path, e.Error)
		}
		resp = officialDoMatch(t, srv, v.method, v.path, "wrong-token", "7", v.body)
		if resp.StatusCode != http.StatusUnauthorized {
			t.Fatalf("%s %s bad token = %d, want 401", v.method, v.path, resp.StatusCode)
		}
	}
	if len(surface.lifecycleCalls) != 0 {
		t.Fatalf("ungated requests must not reach the surface: %+v", surface.lifecycleCalls)
	}

	deny := func(SessionPrincipal) error {
		return errs.E(errs.CodePermissionDenied, "apps: managing apps requires the admin role", "principal", "u-admin")
	}
	srv2 := newOfficialServer(t, surface, deny)
	for _, v := range verbs {
		resp := officialDoMatch(t, srv2, v.method, v.path, officialTestSession, "7", v.body)
		if resp.StatusCode != http.StatusForbidden {
			t.Fatalf("%s %s non-admin = %d, want 403", v.method, v.path, resp.StatusCode)
		}
		if e := decodeOfficialEnvelope(t, resp); e.Error.Code != "PERMISSION_DENIED" {
			t.Fatalf("%s %s 403 envelope = %+v", v.method, v.path, e.Error)
		}
	}
	if len(surface.lifecycleCalls) != 0 {
		t.Fatalf("role-refused requests must not reach the surface: %+v", surface.lifecycleCalls)
	}
}

// 生命周期动词的 happy 投影(naslo-z7qd):启停投观察回执,升级/卸载/销毁
// 数据带 If-Match 基线与显式确认,actor 是已认证主体。
func TestOfficialAppsLifecycleVerbs(t *testing.T) {
	surface := &officialStubSurface{
		runtimeRes: AppRuntimeView{Command: "up", UID: "app-1",
			Services: []AppRuntimeServiceState{{Service: "jellyfin", Container: "nas-app-1-jellyfin-1",
				State: "running", Health: "", ExitCode: 0}},
			Redriven: 0, Adjudicated: false, Parked: false},
		upgradeRes: OfficialUpgradeView{
			App:     AppView{UID: "app-1", Name: "Media", Kind: "Official", Status: "Active", EntityVersion: 8},
			Runtime: AppRuntimeView{Command: "upgrade", UID: "app-1"},
		},
		appRes: AppView{UID: "app-1", Name: "Media", Kind: "Official", Status: "Uninstalled", EntityVersion: 9},
	}
	srv := newOfficialServer(t, surface, testAllowAdmin)

	resp := officialDo(t, srv, http.MethodPost, "/api/v1/apps/official/app-1/start", officialTestSession, "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("start = %d, want 200", resp.StatusCode)
	}
	if len(surface.lifecycleCalls) != 1 || surface.lifecycleCalls[0] != "start" ||
		surface.lifecycleUID[0] != "app-1" || surface.lifecycleActor[0] != "u-admin" {
		t.Fatalf("start surface call = %+v", surface.lifecycleCalls)
	}
	resp = officialDo(t, srv, http.MethodPost, "/api/v1/apps/official/app-1/stop", officialTestSession, "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("stop = %d, want 200", resp.StatusCode)
	}
	if surface.lifecycleCalls[1] != "stop" {
		t.Fatalf("stop surface call = %+v", surface.lifecycleCalls)
	}

	// 升级:If-Match 基线 + 重声明体(端口/挂载集/跨版本确认)。
	resp = officialDoMatch(t, srv, http.MethodPost, "/api/v1/apps/official/app-1/upgrade", officialTestSession, "7",
		`{"hostPort":8097,"mediaMounts":[{"sharedFolderId":"shf-movies","hostPath":"/nas/media/movies"}],"acceptNoRollbackGuarantee":true}`)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("upgrade = %d, want 200", resp.StatusCode)
	}
	if surface.lifecycleVer[0] != 7 {
		t.Fatalf("upgrade If-Match baseline = %d, want 7", surface.lifecycleVer)
	}
	req := surface.lifecycleBody[0]
	if req.HostPort != 8097 || !req.AcceptNoRollbackGuarantee || len(req.MediaMounts) != 1 ||
		req.MediaMounts[0].SharedFolderID != "shf-movies" || req.MediaMounts[0].HostPath != "/nas/media/movies" {
		t.Fatalf("upgrade projection = %+v", req)
	}

	// 卸载:If-Match 基线,无请求体。
	resp = officialDoMatch(t, srv, http.MethodDelete, "/api/v1/apps/official/app-1", officialTestSession, "8", "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("uninstall = %d, want 200", resp.StatusCode)
	}
	if surface.lifecycleCalls[len(surface.lifecycleCalls)-1] != "uninstall" ||
		surface.lifecycleVer[len(surface.lifecycleVer)-1] != 8 {
		t.Fatalf("uninstall surface call = %+v", surface.lifecycleCalls)
	}

	// 销毁数据:If-Match + 显式确认布尔(两段都必给,缺一即 428/域层拒绝)。
	resp = officialDoMatch(t, srv, http.MethodPost, "/api/v1/apps/official/app-1/data/delete", officialTestSession, "9",
		`{"confirmDataLoss":true}`)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("delete data = %d, want 200", resp.StatusCode)
	}
	last := len(surface.lifecycleOK) - 1
	if surface.lifecycleCalls[len(surface.lifecycleCalls)-1] != "deleteData" || !surface.lifecycleOK[last] ||
		surface.lifecycleVer[len(surface.lifecycleVer)-1] != 9 {
		t.Fatalf("delete-data surface call = %+v ok=%v", surface.lifecycleCalls, surface.lifecycleOK)
	}

	// 方法分派:生命周期路径上未注册方法一律 405。
	for _, v := range []struct{ method, path string }{
		{http.MethodGet, "/api/v1/apps/official/app-1/start"},
		{http.MethodGet, "/api/v1/apps/official/app-1"},
		{http.MethodPut, "/api/v1/apps/official/app-1/upgrade"},
	} {
		resp = officialDoMatch(t, srv, v.method, v.path, officialTestSession, "7", "")
		if resp.StatusCode != http.StatusMethodNotAllowed {
			t.Fatalf("%s %s = %d, want 405", v.method, v.path, resp.StatusCode)
		}
	}
}

// If-Match 门(naslo-z7qd):缺席/非整数都是 428,破坏性动词在基线不可证时
// 不触达编排面。
func TestOfficialAppsIfMatchRequired(t *testing.T) {
	surface := &officialStubSurface{}
	srv := newOfficialServer(t, surface, testAllowAdmin)
	cases := []struct {
		method, path, ifMatch, body string
	}{
		{http.MethodPost, "/api/v1/apps/official/app-1/upgrade", "", `{"hostPort":8096}`},
		{http.MethodDelete, "/api/v1/apps/official/app-1", "", ""},
		{http.MethodPost, "/api/v1/apps/official/app-1/data/delete", "", `{"confirmDataLoss":true}`},
		{http.MethodPost, "/api/v1/apps/official/app-1/upgrade", "not-a-version", `{"hostPort":8096}`},
		{http.MethodDelete, "/api/v1/apps/official/app-1", "1.5", ""},
	}
	for _, tc := range cases {
		resp := officialDoMatch(t, srv, tc.method, tc.path, officialTestSession, tc.ifMatch, tc.body)
		if resp.StatusCode != errs.CodePreconditionRequired.HTTPStatus() {
			t.Fatalf("%s %s If-Match=%q = %d, want 428", tc.method, tc.path, tc.ifMatch, resp.StatusCode)
		}
		if e := decodeOfficialEnvelope(t, resp); e.Error.Code != "PRECONDITION_REQUIRED" {
			t.Fatalf("%s %s envelope = %+v", tc.method, tc.path, e.Error)
		}
	}
	if len(surface.lifecycleCalls) != 0 {
		t.Fatalf("requests without a provable baseline must not reach the surface: %+v", surface.lifecycleCalls)
	}
}

// 挂载声明的腿归属(naslo-l52m ①):jellyfin 腿收 mediaMounts、immich 腿收
// external,异族字段按未知字段 422——声明不会静默跨腿丢失。
func TestOfficialAppsMountDeclarationLegs(t *testing.T) {
	surface := &officialStubSurface{jellyfinRes: officialStubResponse()}
	srv := newOfficialServer(t, surface, testAllowAdmin)

	resp := officialDo(t, srv, http.MethodPost, "/api/v1/apps/official/jellyfin/install", officialTestSession,
		`{"name":"Media","hostPort":8096,"mediaMounts":[{"sharedFolderId":"shf-movies","hostPath":"/nas/media/movies"}]}`)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("jellyfin install with mounts = %d, want 201", resp.StatusCode)
	}
	if len(surface.jellyfinReqs) != 1 || len(surface.jellyfinReqs[0].MediaMounts) != 1 ||
		surface.jellyfinReqs[0].MediaMounts[0].SharedFolderID != "shf-movies" ||
		surface.jellyfinReqs[0].MediaMounts[0].HostPath != "/nas/media/movies" {
		t.Fatalf("jellyfin mount projection = %+v", surface.jellyfinReqs)
	}
	if len(surface.jellyfinReqs[0].External) != 0 {
		t.Fatalf("jellyfin leg must not carry external declarations: %+v", surface.jellyfinReqs[0])
	}

	for _, body := range []string{
		`{"name":"Media","hostPort":8096,"external":[{"folderId":"shf-pics","hostDir":"/nas/photos"}]}`,
		`{"name":"Photos","hostPort":2283,"mediaMounts":[{"sharedFolderId":"shf-movies","hostPath":"/nas/media/movies"}]}`,
	} {
		path := "/api/v1/apps/official/jellyfin/install"
		if strings.Contains(body, `"name":"Photos"`) {
			path = "/api/v1/apps/official/immich/install"
		}
		resp = officialDo(t, srv, http.MethodPost, path, officialTestSession, body)
		if resp.StatusCode != errs.CodeSchemaInvalid.HTTPStatus() {
			t.Fatalf("cross-leg body %s = %d, want 422", body, resp.StatusCode)
		}
		if e := decodeOfficialEnvelope(t, resp); e.Error.Code != "SCHEMA_INVALID" {
			t.Fatalf("cross-leg body %s envelope = %+v", body, e.Error)
		}
	}
}

// 升级的形状门(naslo-z7qd):端口区间/未知字段/缺声明体——拒绝不触达编排面。
func TestOfficialAppsUpgradeShapeGate(t *testing.T) {
	surface := &officialStubSurface{}
	srv := newOfficialServer(t, surface, testAllowAdmin)
	for _, body := range []string{
		`{"hostPort":0}`,
		`{"hostPort":65536}`,
		`{"hostPort":8096,"kind":"Official"}`,
		`{"hostPort":8096,"dbPassword":"secret"}`,
		`{"hostPort":8096,"user":"1000:1000"}`,
	} {
		resp := officialDoMatch(t, srv, http.MethodPost, "/api/v1/apps/official/app-1/upgrade", officialTestSession, "7", body)
		if resp.StatusCode != errs.CodeSchemaInvalid.HTTPStatus() {
			t.Fatalf("upgrade body %s = %d, want 422", body, resp.StatusCode)
		}
		if e := decodeOfficialEnvelope(t, resp); e.Error.Code != "SCHEMA_INVALID" {
			t.Fatalf("upgrade body %s envelope = %+v", body, e.Error)
		}
	}
	if len(surface.lifecycleCalls) != 0 {
		t.Fatalf("refused upgrade bodies must not reach the surface: %+v", surface.lifecycleCalls)
	}
}

// 生命周期 typed 拒绝逐字透传(启停失败/版本冲突都是编排面的 typed 事实,
// 本面不翻译)。
func TestOfficialAppsLifecycleTypedPassthrough(t *testing.T) {
	surface := &officialStubSurface{failWith: errs.E(errs.CodeVersionConflict,
		"apps: app app-1 changed after uninstall confirmation: expected entity_version 7, current 8")}
	srv := newOfficialServer(t, surface, testAllowAdmin)
	resp := officialDoMatch(t, srv, http.MethodDelete, "/api/v1/apps/official/app-1", officialTestSession, "7", "")
	if resp.StatusCode != errs.CodeVersionConflict.HTTPStatus() {
		t.Fatalf("typed refusal = %d, want %d", resp.StatusCode, errs.CodeVersionConflict.HTTPStatus())
	}
	e := decodeOfficialEnvelope(t, resp)
	if e.Error.Code != "RESOURCE_VERSION_CONFLICT" || !strings.Contains(e.Error.Message, "expected entity_version 7") {
		t.Fatalf("refusal envelope = %+v, want the surface's typed words verbatim", e.Error)
	}
}

// officialRecoveryEnvelope 是回退入口应答体的解码形状(naslo-1m6iy)。
type officialRecoveryEnvelope struct {
	JournalID           string `json:"journalId"`
	Phase               string `json:"phase"`
	SettledOutcome      string `json:"settledOutcome"`
	RecoveryEligibility string `json:"recoveryEligibility"`
	FromGeneration      string `json:"fromGeneration"`
	ToGeneration        string `json:"toGeneration"`
	Evidence            string `json:"evidence"`
	UpdatedAt           string `json:"updatedAt"`
	Error               struct {
		Code    string            `json:"code"`
		Message string            `json:"message"`
		Details map[string]string `json:"details"`
	} `json:"error"`
}

// TestOfficialAppsRecoveryRollback 钉操作员回退入口的 wire 面(naslo-1m6iy,
// 修前红:路由缺席一律 404)。回退是 official apps 面上的同步 admin 动词
// (POST /api/v1/apps/official/{uid}/recovery/rollback):显式确认布尔必给
// (缺席/False 由域层逐字裁决,本面只做会话门 → admin 门 → 逐字透传——
// DeleteData 同纪律;为何不是 Operation 承载,裁决见域动词文件头)。
func TestOfficialAppsRecoveryRollback(t *testing.T) {
	surface := &officialStubSurface{
		rollbackRes: OfficialRecoveryView{
			JournalID: "upgj-1", Phase: "prepared", SettledOutcome: "failed",
			RecoveryEligibility: "none", FromGeneration: "12.0", ToGeneration: "12.1.0",
			Evidence: "declaration backup facts | rollback observed: declarations restored from the proven backup; the new generation is not serving",
		},
	}
	srv := newOfficialServer(t, surface, testAllowAdmin)

	// 成功形状:确认布尔 + admin 会话 → 200 + journal 行视图(升级整体
	// failed + 资格词归 none 的诚实读回);actor 与确认布尔逐字到达面。
	resp := officialDo(t, srv, http.MethodPost, "/api/v1/apps/official/app-1/recovery/rollback",
		officialTestSession, `{"confirmRollback":true}`)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("recovery rollback = %d, want 200", resp.StatusCode)
	}
	var view officialRecoveryEnvelope
	if err := jsonx.DecodeStrict(readAllOfficial(t, resp), &view); err != nil {
		t.Fatalf("recovery view decode: %v", err)
	}
	if view.JournalID != "upgj-1" || view.SettledOutcome != "failed" ||
		view.RecoveryEligibility != "none" || view.Phase != "prepared" ||
		view.FromGeneration != "12.0" || view.ToGeneration != "12.1.0" ||
		!strings.Contains(view.Evidence, "rollback observed") {
		t.Fatalf("recovery view = %+v, want the settled journal projection", view)
	}
	if len(surface.rollbacks) != 1 || surface.rollbacks[0] != (officialRollbackCall{actor: "u-admin", uid: "app-1", confirm: true}) {
		t.Fatalf("rollback surface calls = %+v", surface.rollbacks)
	}

	// typed 透传:资格不符等域拒绝逐字(词与 details 原样)。
	typed := errs.E(errs.CodeDependencyBlocked,
		"apps: the parked journal is manual-recovery-required; automatic rollback is refused",
		"uid", "app-1", "recoveryEligibility", "manual-recovery-required")
	surface.failWith = typed
	resp = officialDo(t, srv, http.MethodPost, "/api/v1/apps/official/app-1/recovery/rollback",
		officialTestSession, `{"confirmRollback":true}`)
	surface.failWith = nil
	if resp.StatusCode != errs.CodeDependencyBlocked.HTTPStatus() {
		t.Fatalf("typed refusal = %d, want %d", resp.StatusCode, errs.CodeDependencyBlocked.HTTPStatus())
	}
	e := decodeOfficialEnvelope(t, resp)
	if e.Error.Code != "DEPENDENCY_BLOCKED" ||
		e.Error.Details["recoveryEligibility"] != "manual-recovery-required" {
		t.Fatalf("refusal envelope = %+v, want the eligibility word verbatim in details", e.Error)
	}

	// 确认布尔逐字转发:false/缺席由域层 typed 428 逐字裁决,本面只透传。
	confirmRefusal := errs.E(errs.CodePreconditionRequired,
		"rolling back an upgrade requires the explicit separate confirmation",
		"uid", "app-1", "confirmRollback", "false")
	surface.failWith = confirmRefusal
	resp = officialDo(t, srv, http.MethodPost, "/api/v1/apps/official/app-1/recovery/rollback",
		officialTestSession, `{}`)
	surface.failWith = nil
	if resp.StatusCode != errs.CodePreconditionRequired.HTTPStatus() {
		t.Fatalf("confirm refusal = %d, want 428", resp.StatusCode)
	}
	if e := decodeOfficialEnvelope(t, resp); e.Error.Code != "PRECONDITION_REQUIRED" ||
		e.Error.Details["confirmRollback"] != "false" {
		t.Fatalf("confirm refusal envelope = %+v", e.Error)
	}
	if last := surface.rollbacks[len(surface.rollbacks)-1]; last.confirm {
		t.Fatalf("the false confirm must reach the domain verbatim: %+v", last)
	}

	// 门序:无会话 401、非 admin 403(门在路由注册期钉死,与其他生命周期
	// 动词同宽);确认布尔缺席也是域词 428,不触达成功路径。
	resp = officialDo(t, srv, http.MethodPost, "/api/v1/apps/official/app-1/recovery/rollback",
		"", `{"confirmRollback":true}`)
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("no session = %d, want 401", resp.StatusCode)
	}
	if e := decodeOfficialEnvelope(t, resp); e.Error.Code != "UNAUTHORIZED" {
		t.Fatalf("401 envelope = %+v", e.Error)
	}
	deny := func(SessionPrincipal) error {
		return errs.E(errs.CodePermissionDenied, "apps: managing apps requires the admin role", "principal", "u-admin")
	}
	srv2 := newOfficialServer(t, surface, deny)
	resp = officialDo(t, srv2, http.MethodPost, "/api/v1/apps/official/app-1/recovery/rollback",
		officialTestSession, `{"confirmRollback":true}`)
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("non-admin = %d, want 403", resp.StatusCode)
	}
	if e := decodeOfficialEnvelope(t, resp); e.Error.Code != "PERMISSION_DENIED" {
		t.Fatalf("403 envelope = %+v", e.Error)
	}

	// 方法分派:未注册方法一律 405。
	resp = officialDo(t, srv, http.MethodGet, "/api/v1/apps/official/app-1/recovery/rollback",
		officialTestSession, "")
	if resp.StatusCode != http.StatusMethodNotAllowed {
		t.Fatalf("GET recovery/rollback = %d, want 405", resp.StatusCode)
	}
}
