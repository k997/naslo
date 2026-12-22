package managercore

// officialruntime_wiring_test.go — 官方集成运行时观察读面的装配级钉测
// (naslo-sqfed):GET /api/v1/apps/official/{uid}/runtime 挂载在官方专用
// 子树(/api/v1/apps/official/ 前缀分派进 OfficialAppsService 的 mux),
// 路由缺席(装配漂移)的签名是 ServeMux 的裸文本兜底 404(「page not
// found」)——已挂载路由的未命中 uid 答 typed NOT_FOUND 信封,不是这个词面
// (appsdrift_wiring_test.go 的路由在场钉同判据)。编排面的观察行为钉测
// (运行中/停止两态收据、typed 词形、读门)在 face_officialapps_test.go
// 的 fake 域上钉(不碰真 docker,face_officialapps_test.go 同姿势)。

import (
	"net/http"
	"strings"
	"testing"
)

// TestManagerOfficialRuntimeRoutePresent 钉观察路由的在场。
func TestManagerOfficialRuntimeRoutePresent(t *testing.T) {
	asm, _ := assembleManager(t)
	h := asm.Handler
	rec := doManager(t, h, http.MethodGet, "/api/v1/apps/official/app-1/runtime", "", adminHeaders(), "")
	if rec.Code == http.StatusNotFound && strings.Contains(rec.Body.String(), "page not found") {
		t.Fatalf("GET official runtime → the ServeMux fallback 404 (装配漂移;路由没挂;body %s)", rec.Body.String())
	}
}
