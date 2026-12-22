package api

// apps_drift_test.go — compose 漂移观察+确认面的路由钉测(naslo-qwbcp):
//
//	GET  /api/v1/apps/{uid}/compose/drift       读门按 §7 分类:登录会话可读
//	                                            (『应用详情、Compose 声明』),
//	                                            不套 admin 写门;
//	POST /api/v1/apps/{uid}/compose/acknowledge  admin 门,体
//	                                            {expectedVersion,
//	                                            acceptSecurityDeviations}
//	                                            (If-Match 语义:expectedVersion
//	                                            与行版本 CAS,零行冲突由域
//	                                            判 RESOURCE_VERSION_CONFLICT)。
//
// 投影(state Clean|Changed|Missing + baseline/current 指纹)逐字段钉;
// 域 typed 拒绝(姿态门/网络门/NOT_FOUND/RESOURCE_VERSION_CONFLICT)逐字
// 透传。stub 复用 apps_test.go 的 appsStubLifecycle(apps_admin_gate_test.go
// 同款包内复用)。

import (
	"encoding/json"
	"io"
	"net/http"
	"testing"

	"naslo/internal/errs"
)

func appsDriftBody(t *testing.T, resp *http.Response) string {
	t.Helper()
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read body: %v", err)
	}
	return string(b)
}

// TestAppsComposeDriftObservationRoute 钉观察路由:登录会话 200 + Drift
// 投影逐字段;匿名 401(会话门在先)。
func TestAppsComposeDriftObservationRoute(t *testing.T) {
	stub := &appsStubLifecycle{
		drift: AppDriftView{UID: "app-1", State: "Changed", Baseline: "fingerprint-baseline", Current: "fingerprint-current"},
	}
	srv := newAppsServer(t, stub)

	// 登录会话(无 admin 角色事实,appsStubSessions 只有会话):200 投影。
	resp := appsDo(t, srv, http.MethodGet, "/api/v1/apps/app-1/compose/drift", appsTestSession, "", "")
	body := appsDriftBody(t, resp)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("session GET drift = %d body %s, want 200", resp.StatusCode, body)
	}
	var view AppDriftView
	if err := json.Unmarshal([]byte(body), &view); err != nil {
		t.Fatalf("decode drift view %q: %v", body, err)
	}
	if view.UID != "app-1" || view.State != "Changed" ||
		view.Baseline != "fingerprint-baseline" || view.Current != "fingerprint-current" {
		t.Fatalf("drift view = %+v, want the projected observation verbatim", view)
	}
	if len(stub.observeDriftCalls) != 1 || stub.observeDriftCalls[0] != "app-1" {
		t.Fatalf("observe calls = %v, want exactly one for app-1", stub.observeDriftCalls)
	}

	// 匿名 → 401(读门也是会话门)。
	respAnon := appsDo(t, srv, http.MethodGet, "/api/v1/apps/app-1/compose/drift", "", "", "")
	if respAnon.StatusCode != http.StatusUnauthorized {
		t.Fatalf("anonymous GET drift = %d body %s, want 401", respAnon.StatusCode, appsDriftBody(t, respAnon))
	}
}

// TestAppsComposeDriftTypedRefusalPassesThrough 域 typed 拒绝逐字透传
// (无 compose 面的记录 = 域 NOT_FOUND)。
func TestAppsComposeDriftTypedRefusalPassesThrough(t *testing.T) {
	stub := &appsStubLifecycle{
		observeDriftF: errs.E(errs.CodeNotFound, "no compose file is recorded for this app"),
	}
	srv := newAppsServer(t, stub)
	resp := appsDo(t, srv, http.MethodGet, "/api/v1/apps/app-1/compose/drift", appsTestSession, "", "")
	var env appsEnvelope
	if err := json.NewDecoder(resp.Body).Decode(&env); err != nil {
		t.Fatalf("decode envelope: %v", err)
	}
	if resp.StatusCode != http.StatusNotFound || env.Error.Code != "NOT_FOUND" {
		t.Fatalf("refused observe = %d code %q, want 404 NOT_FOUND", resp.StatusCode, env.Error.Code)
	}
}

// TestAppsComposeAcknowledgeRoute 钉确认路由:admin 会话 + 确认体逐字段
// 进面;应答是确认后的记录投影;域 typed 拒绝逐字透传。
func TestAppsComposeAcknowledgeRoute(t *testing.T) {
	stub := &appsStubLifecycle{
		ackApp: AppView{UID: "app-1", Name: "drift-stack", Kind: "Generic", Status: "Active", EntityVersion: 4},
	}
	srv := newAppsServer(t, stub)

	resp := appsDo(t, srv, http.MethodPost, "/api/v1/apps/app-1/compose/acknowledge", appsTestSession, "",
		`{"expectedVersion":3,"acceptSecurityDeviations":true}`)
	body := appsDriftBody(t, resp)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("admin acknowledge = %d body %s, want 200", resp.StatusCode, body)
	}
	var view AppView
	if err := json.Unmarshal([]byte(body), &view); err != nil {
		t.Fatalf("decode app view %q: %v", body, err)
	}
	if view.EntityVersion != 4 || view.UID != "app-1" {
		t.Fatalf("acknowledged view = %+v, want the updated record", view)
	}
	if len(stub.ackCalls) != 1 {
		t.Fatalf("acknowledge calls = %d, want 1", len(stub.ackCalls))
	}
	call := stub.ackCalls[0]
	if call.uid != "app-1" || call.actor != "u-admin" || call.version != 3 || !call.acceptDevi {
		t.Fatalf("acknowledge call = %+v, want {app-1 u-admin 3 true}", call)
	}

	// 版本错配(域 RESOURCE_VERSION_CONFLICT)逐字透传。
	stub2 := &appsStubLifecycle{
		ackF: errs.E(errs.CodeVersionConflict, "apps: the app row moved; re-read and re-decide"),
	}
	srv2 := newAppsServer(t, stub2)
	resp2 := appsDo(t, srv2, http.MethodPost, "/api/v1/apps/app-1/compose/acknowledge", appsTestSession, "",
		`{"expectedVersion":1}`)
	var env appsEnvelope
	if err := json.NewDecoder(resp2.Body).Decode(&env); err != nil {
		t.Fatalf("decode envelope: %v", err)
	}
	if resp2.StatusCode != http.StatusConflict || env.Error.Code != "RESOURCE_VERSION_CONFLICT" {
		t.Fatalf("stale acknowledge = %d code %q, want 409 RESOURCE_VERSION_CONFLICT", resp2.StatusCode, env.Error.Code)
	}

	// 未知字段 = 严格解码 422(本面纪律)。
	resp3 := appsDo(t, srv2, http.MethodPost, "/api/v1/apps/app-1/compose/acknowledge", appsTestSession, "",
		`{"expectedVersion":1,"unexpected":true}`)
	if resp3.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("unknown field acknowledge = %d body %s, want 422",
			resp3.StatusCode, appsDriftBody(t, resp3))
	}
}

// TestAppsComposeAcknowledgeAdminGate 钉写门:登录会话对确认动词 403
// (角色门在请求形状之前),确认调用零次;观察读门不受角色门影响
// (同会话 GET drift 仍 200,§7 读面分类)。
func TestAppsComposeAcknowledgeAdminGate(t *testing.T) {
	authorizeCalls := 0
	svc, lifecycle, _ := uhasApps(t, &authorizeCalls)
	h := svc.Handler()

	rec := uhasDo(t, h, http.MethodPost, "/api/v1/apps/app-1/compose/acknowledge",
		`{"expectedVersion":1}`, "", true)
	uhasAssertDenied(t, rec)
	if authorizeCalls != 1 {
		t.Fatalf("authorizer calls = %d, want 1 (acknowledge is an admin write)", authorizeCalls)
	}
	if len(lifecycle.ackCalls) != 0 {
		t.Fatalf("denied acknowledge reached the surface: %v", lifecycle.ackCalls)
	}

	// 同会话的观察读不受角色门影响(登录会话可读)。
	recRead := uhasDo(t, h, http.MethodGet, "/api/v1/apps/app-1/compose/drift", "", "", true)
	if recRead.Code != http.StatusOK {
		t.Fatalf("session GET drift under denied admin gate = %d body %s, want 200 (session read)",
			recRead.Code, recRead.Body.String())
	}
	if authorizeCalls != 1 {
		t.Fatalf("read reached the authorizer %d times, want still 1", authorizeCalls)
	}
}

// 编译期钉:appsStubLifecycle 保持结构性满足面。
var _ AppsLifecycleSurface = (*appsStubLifecycle)(nil)
