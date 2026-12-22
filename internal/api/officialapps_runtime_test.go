package api

// officialapps_runtime_test.go — 官方集成运行时观察读面的路由钉测
// (naslo-sqfed):GET /api/v1/apps/official/{uid}/runtime 是 §7『应用详情、
// 基本状态』的登录会话读面(不套 admin 写门——apps.go GET runtime/drift
// 同门先例);投影逐字段钉;域 typed 拒绝逐字透传。stub 复用
// officialapps_test.go 的 officialStubSurface(包内复用,drift 同款)。

import (
	"net/http"
	"testing"

	"naslo/internal/errs"
	"naslo/internal/jsonx"
)

func officialRuntimeView() AppRuntimeView {
	return AppRuntimeView{
		Command: "ps", UID: "app-1",
		Services: []AppRuntimeServiceState{{
			Service: "jellyfin", Container: "nas-app-1-jellyfin-1",
			Image: "jellyfin/jellyfin:12.1", State: "running", Health: "", ExitCode: 0,
		}},
		Redriven: 1, Adjudicated: true, Parked: false,
	}
}

// TestOfficialAppsRuntimeObservationRoute 钉观察路由:登录会话 200 + 投影
// 逐字段;匿名 401(读门也是会话门);未注册方法 405。
func TestOfficialAppsRuntimeObservationRoute(t *testing.T) {
	surface := &officialStubSurface{observeRes: officialRuntimeView()}
	srv := newOfficialServer(t, surface, testAllowAdmin)

	// 登录会话(§7 应用详情/runtime 会话可读):200 投影。
	resp := officialDo(t, srv, http.MethodGet, "/api/v1/apps/official/app-1/runtime", officialTestSession, "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("session GET runtime = %d body %s, want 200", resp.StatusCode, readAllOfficial(t, resp))
	}
	var view struct {
		Command  string `json:"command"`
		UID      string `json:"uid"`
		Services []struct {
			Service   string `json:"service"`
			Container string `json:"container"`
			Image     string `json:"image"`
			State     string `json:"state"`
			Health    string `json:"health"`
			ExitCode  int    `json:"exitCode"`
		} `json:"services"`
		Redriven    int  `json:"redriven"`
		Adjudicated bool `json:"adjudicated"`
		Parked      bool `json:"parked"`
	}
	if err := jsonx.DecodeStrict(readAllOfficial(t, resp), &view); err != nil {
		t.Fatalf("observation decode: %v", err)
	}
	if view.Command != "ps" || view.UID != "app-1" || view.Redriven != 1 || !view.Adjudicated || view.Parked {
		t.Fatalf("observation = %+v, want the ps receipt projected verbatim", view)
	}
	if len(view.Services) != 1 || view.Services[0].Service != "jellyfin" ||
		view.Services[0].Container != "nas-app-1-jellyfin-1" ||
		view.Services[0].Image != "jellyfin/jellyfin:12.1" ||
		view.Services[0].State != "running" || view.Services[0].Health != "" || view.Services[0].ExitCode != 0 {
		t.Fatalf("service rows = %+v, want engine words verbatim (ps health '' stays '')", view.Services)
	}
	// 观察不带 actor(不是管理写动作,principal 不进编排面):uid 到面,
	// 无主体词需要核——投影与调用次数是本钉的主体。
	if len(surface.observeCalls) != 1 || surface.observeCalls[0] != "app-1" {
		t.Fatalf("observe calls = %v, want exactly one for app-1", surface.observeCalls)
	}

	// 匿名 → 401(读门也是会话门)。
	respAnon := officialDo(t, srv, http.MethodGet, "/api/v1/apps/official/app-1/runtime", "", "")
	if respAnon.StatusCode != http.StatusUnauthorized {
		t.Fatalf("anonymous GET runtime = %d body %s, want 401", respAnon.StatusCode, readAllOfficial(t, respAnon))
	}
	if e := decodeOfficialEnvelope(t, respAnon); e.Error.Code != "UNAUTHORIZED" ||
		e.Error.Message != "apps: session required" {
		t.Fatalf("401 envelope = %+v, want the apps face word verbatim", e.Error)
	}
	if len(surface.observeCalls) != 1 {
		t.Fatalf("ungated requests must not reach the surface: %+v", surface.observeCalls)
	}

	// 观察是 GET:POST 落 405(方法语义归面内 mux)。
	respPost := officialDo(t, srv, http.MethodPost, "/api/v1/apps/official/app-1/runtime", officialTestSession, "")
	if respPost.StatusCode != http.StatusMethodNotAllowed {
		t.Fatalf("POST runtime = %d, want 405", respPost.StatusCode)
	}
	if len(surface.observeCalls) != 1 {
		t.Fatalf("wrong-method requests must not reach the surface: %+v", surface.observeCalls)
	}
}

// 域 typed 拒绝逐字透传:未安装/鉴别缺席 NOT_FOUND、已卸载
// DEPENDENCY_BLOCKED、引擎不可证 OPERATION_UNCERTAIN——三值合同在面的
// 形状:确定失败与不可证降级都是 typed 信封,零投影、零折算。
func TestOfficialAppsRuntimeTypedPassthrough(t *testing.T) {
	cases := []struct {
		name     string
		failWith error
		wantMsg  string
		wantCode string
		wantStat int
	}{
		{"not-installed", errs.E(errs.CodeNotFound,
			"apps: no app row app-1", "uid", "app-1"), "apps: no app row app-1",
			"NOT_FOUND", errs.CodeNotFound.HTTPStatus()},
		{"uninstalled", errs.E(errs.CodeDependencyBlocked,
			"app app-1 is Uninstalled; jellyfin verbs require an Active app"),
			"app app-1 is Uninstalled; jellyfin verbs require an Active app",
			"DEPENDENCY_BLOCKED", errs.CodeDependencyBlocked.HTTPStatus()},
		{"unprovable", errs.E(errs.CodeOperationUncertain,
			"apps: the runtime leg settled unprovable (compose ps)"),
			"apps: the runtime leg settled unprovable (compose ps)",
			"OPERATION_UNCERTAIN", errs.CodeOperationUncertain.HTTPStatus()},
	}
	for _, tc := range cases {
		surface := &officialStubSurface{failWith: tc.failWith}
		srv := newOfficialServer(t, surface, testAllowAdmin)
		resp := officialDo(t, srv, http.MethodGet, "/api/v1/apps/official/app-1/runtime", officialTestSession, "")
		if resp.StatusCode != tc.wantStat {
			t.Fatalf("%s: observe = %d, want %d", tc.name, resp.StatusCode, tc.wantStat)
		}
		if e := decodeOfficialEnvelope(t, resp); e.Error.Code != tc.wantCode ||
			e.Error.Message != tc.wantMsg {
			t.Fatalf("%s: refusal envelope = %+v, want the typed words verbatim (%s)", tc.name, e.Error, tc.wantMsg)
		}
		if len(surface.observeCalls) != 0 {
			t.Fatalf("%s: failed observes must stay out of the success ledger: %+v", tc.name, surface.observeCalls)
		}
	}
}
