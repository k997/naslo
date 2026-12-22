package managercore

// appsdrift_wiring_test.go — compose 漂移观察+确认的装配级钉测(naslo-qwbcp):
// 真实 Build(真实自持库 + 真实 apps 域服务 + 真实盘面布局)上走完整产品
// 闭环(见 TestManagerComposeDriftAcknowledgeFullLoop);路由缺席(装配
// 漂移)在本文件先钉——真缺席的唯一签名是兜底 mux 的「no route is
// mounted」(routeprobe_test.go 同判据)。

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strings"
	"testing"

	"naslo/internal/domain/apps"
)

func driftSHA(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

// TestManagerComposeDriftRoutesPresent 钉两条路由的在场:这两条路由挂载
// 在 apps 生命周期子树(经 /api/v1/apps/ 前缀分派进本面的 mux),缺席的
// 签名是 ServeMux 的裸文本兜底 404(「page not found」)——已挂载路由的
// 未命中 uid 答 typed NOT_FOUND 信封,不是这个词面。
func TestManagerComposeDriftRoutesPresent(t *testing.T) {
	asm, _ := assembleManager(t)
	h := asm.Handler
	for _, r := range [][2]string{
		{http.MethodGet, "/api/v1/apps/app-1/compose/drift"},
		{http.MethodPost, "/api/v1/apps/app-1/compose/acknowledge"},
	} {
		rec := doManager(t, h, r[0], r[1], "", adminHeaders(), "")
		if rec.Code == http.StatusNotFound && strings.Contains(rec.Body.String(), "page not found") {
			t.Fatalf("%s %s → the ServeMux fallback 404 (装配漂移;路由没挂;body %s)",
				r[0], r[1], rec.Body.String())
		}
	}
}

// TestManagerComposeDriftAcknowledgeFullLoop 是装配级产品闭环(naslo-qwbcp
// 验收②):真实 Build 上装 Generic 应用 → 外部改 compose → GET 观察得
// Changed → POST 确认 → 基线推进 → 再观察 Clean;host 网络漂移的确认被
// 0v295 网络门 typed SCHEMA_INVALID 拒绝(41uf1 豁免开关不豁免网络轴);
// 版本错配被域判 RESOURCE_VERSION_CONFLICT;拒绝后基线不动(零写发生)。
// 安装经装配持有的域服务(真实域 Install——HTTP 面无直装路由,安装向导
// 需要回源;域动词是同一条生产链的入口)。
func TestManagerComposeDriftAcknowledgeFullLoop(t *testing.T) {
	asm, _ := assembleManager(t)
	h := asm.Handler
	ctx := context.Background()

	const composeV1 = "services:\n  web:\n    image: nginx:1.27\n"
	const composeV2 = "services:\n  web:\n    image: nginx:1.29\n"
	app, err := asm.apps.Install(ctx, apps.InstallSpec{
		Name: "drift-stack", Kind: apps.KindGeneric, ComposeContent: composeV1,
	})
	if err != nil {
		t.Fatalf("install generic app: %v", err)
	}

	// 外部修改(文件系统即外部 CLI 的写面,domain drift_test.go 同姿势)。
	if werr := os.WriteFile(app.ComposePath, []byte(composeV2), 0o644); werr != nil {
		t.Fatalf("external edit: %v", werr)
	}

	// GET 观察(admin 会话):Changed,基线/现算指纹如实。
	rec := doManager(t, h, http.MethodGet,
		fmt.Sprintf("/api/v1/apps/%s/compose/drift", app.UID), "", adminHeaders(), "")
	if rec.Code != http.StatusOK {
		t.Fatalf("observe drift = %d body %s, want 200", rec.Code, rec.Body.String())
	}
	var drift struct {
		UID      string `json:"uid"`
		State    string `json:"state"`
		Baseline string `json:"baseline"`
		Current  string `json:"current"`
	}
	if derr := json.Unmarshal(rec.Body.Bytes(), &drift); derr != nil {
		t.Fatalf("decode drift %q: %v", rec.Body.String(), derr)
	}
	if drift.UID != app.UID || drift.State != "Changed" ||
		drift.Baseline != driftSHA(composeV1) || drift.Current != driftSHA(composeV2) {
		t.Fatalf("drift = %+v, want Changed over the recorded baseline", drift)
	}

	// POST 确认(admin):基线推进,版本前进。
	ackBody := fmt.Sprintf(`{"expectedVersion":%d}`, app.EntityVersion)
	recAck := doManager(t, h, http.MethodPost,
		fmt.Sprintf("/api/v1/apps/%s/compose/acknowledge", app.UID), ackBody, adminHeaders(), "")
	if recAck.Code != http.StatusOK {
		t.Fatalf("acknowledge = %d body %s, want 200", recAck.Code, recAck.Body.String())
	}
	var acked struct {
		UID           string `json:"uid"`
		EntityVersion int64  `json:"entityVersion"`
	}
	if derr := json.Unmarshal(recAck.Body.Bytes(), &acked); derr != nil {
		t.Fatalf("decode acknowledged app %q: %v", recAck.Body.String(), derr)
	}
	if acked.EntityVersion != app.EntityVersion+1 {
		t.Fatalf("acknowledged entityVersion = %d, want %d", acked.EntityVersion, app.EntityVersion+1)
	}

	// 再观察:Clean(基线已推进到外部修改)。
	recClean := doManager(t, h, http.MethodGet,
		fmt.Sprintf("/api/v1/apps/%s/compose/drift", app.UID), "", adminHeaders(), "")
	if recClean.Code != http.StatusOK {
		t.Fatalf("re-observe = %d body %s, want 200", recClean.Code, recClean.Body.String())
	}
	var clean struct {
		State    string `json:"state"`
		Baseline string `json:"baseline"`
		Current  string `json:"current"`
	}
	if derr := json.Unmarshal(recClean.Body.Bytes(), &clean); derr != nil {
		t.Fatalf("decode re-observation %q: %v", recClean.Body.String(), derr)
	}
	if clean.State != "Clean" || clean.Baseline != driftSHA(composeV2) || clean.Current != clean.Baseline {
		t.Fatalf("re-observation = %+v, want Clean on the accepted baseline", clean)
	}

	// 版本错配:RESOURCE_VERSION_CONFLICT(域 CAS 零行归因逐字透传;
	// 文件此刻是已接受的 v2——域的门先于 CAS,清洁声明上版本错配才轮到
	// 版本冲突归因)。
	recStale := doManager(t, h, http.MethodPost,
		fmt.Sprintf("/api/v1/apps/%s/compose/acknowledge", app.UID),
		`{"expectedVersion":1}`, adminHeaders(), "")
	requireManagerCode(t, recStale, http.StatusConflict, "RESOURCE_VERSION_CONFLICT")

	// host 网络漂移:确认被 0v295 网络边界门 typed SCHEMA_INVALID 拒绝
	// (41uf1 的豁免开关不豁免网络轴——两个开关值同样拒绝)。
	const hostCompose = "services:\n  web:\n    image: nginx:1.30\n    network_mode: host\n"
	if werr := os.WriteFile(app.ComposePath, []byte(hostCompose), 0o644); werr != nil {
		t.Fatalf("external host-network edit: %v", werr)
	}
	for _, accept := range []bool{false, true} {
		body := fmt.Sprintf(`{"expectedVersion":%d,"acceptSecurityDeviations":%t}`, acked.EntityVersion, accept)
		recHost := doManager(t, h, http.MethodPost,
			fmt.Sprintf("/api/v1/apps/%s/compose/acknowledge", app.UID), body, adminHeaders(), "")
		requireManagerCode(t, recHost, http.StatusUnprocessableEntity, "SCHEMA_INVALID")
	}

	// 拒绝后基线不动(host 网络的漂移仍在,没有任何写发生)。
	row, gerr := asm.apps.GetApp(ctx, app.UID)
	if gerr != nil || row.ComposeFingerprint != driftSHA(composeV2) {
		t.Fatalf("refused acknowledges moved the baseline: %+v (%v)", row, gerr)
	}

	// 读门钉:GET 观察是登录会话读面(USER 200,不套 admin 写门——§7
	// 『应用详情、Compose 声明』分类)。
	recUser := doManager(t, h, http.MethodGet,
		fmt.Sprintf("/api/v1/apps/%s/compose/drift", app.UID), "", userHeaders(), "")
	if recUser.Code != http.StatusOK {
		t.Fatalf("USER GET drift = %d body %s, want 200 (session read)", recUser.Code, recUser.Body.String())
	}
	// 写门钉:USER 对确认动词 403(admin 写面)。
	recUserAck := doManager(t, h, http.MethodPost,
		fmt.Sprintf("/api/v1/apps/%s/compose/acknowledge", app.UID),
		fmt.Sprintf(`{"expectedVersion":%d}`, acked.EntityVersion), userHeaders(), "")
	requireManagerCode(t, recUserAck, http.StatusForbidden, "PERMISSION_DENIED")
}
