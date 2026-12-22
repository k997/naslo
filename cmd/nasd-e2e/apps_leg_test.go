package main

// apps_leg_test.go — harness 托管实例腿(naslo-ufl 验收):NASLO_E2E_APPS=1
// 装配 apps 面后,经产品 HTTP 面驱动一个真·托管实例的全生命周期
// (装→启→观察→停→卸载→删除数据)。容器级竖切:引擎是真实 docker,
// compose 项目 nas-<hash> 由托管布局持有。生产隔离门读回项目
// bridge 网络事实；rootful Docker 的跨网不可达由 integration RealDocker
// 契约验证。Podman shim 的 typed 拒绝由 provider engine-gate 测试覆盖。

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"naslo/internal/domain/apps"
	"naslo/internal/providers/container"
	"naslo/internal/testutil"
)

// appsLegImage 是腿的 compose 镜像(本地缓存门控:离线主机 skip 登记,
// 与 providers/container 竖切同纪律)。appsLegLogMarker 是日志腿的回看
// 标记(启动首行 echo,stdout 可证)。
const appsLegImage = "alpine:latest"
const appsLegLogMarker = "naslo-e2e-apps-marker"

func TestHarnessAppsManagedInstanceLeg(t *testing.T) {
	dockerBin, err := exec.LookPath("docker")
	if err != nil {
		t.Skip("docker binary not available (无引擎主机不跑托管实例腿)")
	}
	if out, ierr := exec.Command(dockerBin, "images", "-q", appsLegImage).Output(); ierr != nil || len(strings.TrimSpace(string(out))) == 0 {
		t.Skipf("image %s not cached locally (network-free host skips)", appsLegImage)
	}
	identity, identityErr := container.ProbeEngineIdentity(t.Context(), dockerBin, nil)
	if identityErr != nil {
		t.Skipf("reachable real Docker engine required (Podman shim refusal is covered by provider engine-gate tests): %v", identityErr)
	}
	if identity != container.EngineDocker {
		t.Skipf("apps lifecycle vertical requires real Docker, got engine %q", identity)
	}
	// 启动时孤儿清点(naslo-d64h):被杀会话遗留的 nas-* compose 栈在起
	// 本轮栈之前回收(会话标记属主已死才回收;活栈/无标记只报告)。
	testutil.ReapOrphanStacks(t, dockerBin)

	t.Setenv(e2eAppsEnv, "1")
	h, srv, dir := newTestHarness(t, false)
	creds := establishSession(t, srv, h.BootstrapToken())
	if h.apps == nil {
		t.Fatal("apps assembly is nil with the gate on (装配漂移)")
	}

	// 域直装一个 Generic 应用(真实托管实例:compose 落托管布局,数据
	// 目录落默认布局;安装向导的产品面钉测在 catalog 域,不重复)。
	// 首行 echo 是日志腿的回看标记(容器启动即产出一行,stdout 可证)。
	app, err := h.apps.svc.Install(t.Context(), apps.InstallSpec{
		Name: "E2E Managed Instance",
		Kind: apps.KindGeneric,
		ComposeContent: "services:\n  sleeper:\n    image: " + appsLegImage +
			"\n    command: [\"sh\", \"-c\", \"echo " + appsLegLogMarker + "; sleep 600\"]\n",
	})
	if err != nil {
		t.Fatalf("install managed instance: %v", err)
	}
	uid := app.UID

	// (1) 记录观察:Active、版本 1、数据未销毁。
	rec := harnessJSON(t, srv, "GET", "/api/v1/manager/apps/"+uid, "", creds, 200)
	if rec["status"] != "Active" || rec["kind"] != "Generic" || rec["entityVersion"].(float64) != 1 {
		t.Fatalf("app record = %+v, want Active/Generic v1", rec)
	}
	if rec["dataDestroyed"] != false {
		t.Fatalf("dataDestroyed = %v, want false", rec["dataDestroyed"])
	}

	// (2) 启动:真实 Docker 应用网络的归属、bridge driver 与 IPAM
	// 读回通过生产隔离门后,Start 必须给出已观察的服务结局。
	startRaw := harnessJSON(t, srv, "POST", "/api/v1/manager/apps/"+uid+"/start", "", creds, 200)
	startSvcs, _ := startRaw["services"].([]any)
	if len(startSvcs) != 1 {
		t.Fatalf("start = %+v, want one proven service", startRaw)
	}

	// (3) 观察(不受隔离门控):引擎读回如实呈现。容器运行事实由
	// compose ps 读回，不能由 Up 的成功回执替代。
	obs := harnessJSON(t, srv, "GET", "/api/v1/manager/apps/"+uid+"/runtime", "", creds, 200)
	if obs["command"] != "ps" || obs["uid"] != uid {
		t.Fatalf("runtime = %+v, want ps for %s", obs, uid)
	}
	svcs, _ := obs["services"].([]any)
	if len(svcs) == 0 {
		t.Fatalf("runtime services = %+v, want the compose services (container facts)", obs)
	}
	svc0, _ := svcs[0].(map[string]any)
	if svc0["state"] != "running" {
		t.Fatalf("service state = %+v, want running (compose ps read-back)", svc0)
	}
	// 引擎原词不折算:compose ps 方言里无 HEALTHCHECK 声明的服务
	// Health 是空串(实机采证 2026-10-07,docker 29.2.1+compose 5.0.2,
	// `"Health":""` 字节级;权威的 "none" 词属 inspect 健康面,不在本
	// 端口)——如实空,不折算 healthy。
	if got, _ := svc0["health"].(string); got != "" {
		t.Fatalf("health = %q, want the engine's verbatim empty (ps has no healthcheck word)", got)
	}

	// (3.5) 有界日志回看(naslo-4kl):tail 必给(缺席 422);回看携带
	// 启动首行的 echo 标记——容器世界与日志面同一线程的证据。
	if _, raw := harnessRequestH(t, srv, "GET", "/api/v1/manager/apps/"+uid+"/logs", "", creds, nil); !strings.Contains(raw, "SCHEMA_INVALID") {
		t.Fatalf("logs without tail = %s, want the typed shape refusal", raw)
	}
	logs := harnessJSON(t, srv, "GET", "/api/v1/manager/apps/"+uid+"/logs?tail=100", "", creds, 200)
	if logs["command"] != "logs" || logs["uid"] != uid {
		t.Fatalf("logs = %+v, want the logs leg for %s", logs, uid)
	}
	if tail, _ := logs["tail"].(float64); tail != 100 {
		t.Fatalf("logs tail echo = %+v, want 100 (请求预算逐字回显)", logs["tail"])
	}
	if text, _ := logs["text"].(string); !strings.Contains(text, appsLegLogMarker) {
		t.Fatalf("logs text = %q, want the startup echo marker (有界回看可证)", text)
	}

	// (3.6) 用户触发升级(naslo-4kl,§7):确认门(无 If-Match 428、
	// false 428)→ pull+收敛,双臂按隔离确认的引擎事实逐字判(升级里的
	// 启动腿过同一缝)。
	if r, raw := harnessRequestH(t, srv, "POST", "/api/v1/manager/apps/"+uid+"/upgrade", `{"confirmUpgrade":true}`, creds, nil); r.StatusCode != 428 {
		t.Fatalf("upgrade without If-Match = %d %s, want 428", r.StatusCode, raw)
	}
	if r, raw := harnessRequestH(t, srv, "POST", "/api/v1/manager/apps/"+uid+"/upgrade", `{"confirmUpgrade":false}`, creds, map[string]string{"If-Match": "1"}); r.StatusCode != 428 {
		t.Fatalf("upgrade without confirmation = %d %s, want 428 (零效应)", r.StatusCode, raw)
	}
	upg := harnessJSONH(t, srv, "POST", "/api/v1/manager/apps/"+uid+"/upgrade", `{"confirmUpgrade":true}`, creds,
		map[string]string{"If-Match": "1"}, 200)
	if upg["command"] != "upgrade" || upg["uid"] != uid {
		t.Fatalf("upgrade = %+v, want the converge receipt for %s", upg, uid)
	}
	if upgSvcs, _ := upg["services"].([]any); len(upgSvcs) != 1 {
		t.Fatalf("upgrade services = %+v, want the proven read-back", upg["services"])
	}
	// 确认锚漂移:过期版本重放 409(绝不自动重试)。
	if r, raw := harnessRequestH(t, srv, "POST", "/api/v1/manager/apps/"+uid+"/upgrade", `{"confirmUpgrade":true}`, creds,
		map[string]string{"If-Match": "99"}); r.StatusCode != 409 || !strings.Contains(raw, "RESOURCE_VERSION_CONFLICT") {
		t.Fatalf("stale-anchor upgrade = %d %s, want 409 RESOURCE_VERSION_CONFLICT", r.StatusCode, raw)
	}

	// (4) 停止:拆除以引擎读回证明(空列表 = 项目缺席的诚实事实)。
	stopRaw := harnessJSON(t, srv, "POST", "/api/v1/manager/apps/"+uid+"/stop", "", creds, 200)
	stopSvcs, _ := stopRaw["services"].([]any)
	if len(stopSvcs) != 0 {
		t.Fatalf("stop services = %+v, want [] (project absence)", stopSvcs)
	}

	// (5) 卸载(默认保留数据):If-Match 基线 + 可证拆除。
	if r, raw := harnessRequestH(t, srv, "DELETE", "/api/v1/manager/apps/"+uid, "", creds, nil); r.StatusCode != 428 {
		t.Fatalf("uninstall without If-Match = %d %s, want 428", r.StatusCode, raw)
	}
	un2, un2raw := harnessRequestH(t, srv, "DELETE", "/api/v1/manager/apps/"+uid, "", creds,
		map[string]string{"If-Match": "1"})
	if un2.StatusCode != 200 || !strings.Contains(un2raw, `"status":"Uninstalled"`) || !strings.Contains(un2raw, `"entityVersion":2`) {
		t.Fatalf("uninstall = %d %s, want 200 Uninstalled v2", un2.StatusCode, un2raw)
	}
	// 盘面零触碰:compose 文件与数据目录原样保留(写后必观察)。
	composeOnDisk := filepath.Join(dir, "apps-compose", uid, "compose.yaml")
	if _, serr := os.Stat(composeOnDisk); serr != nil {
		t.Fatalf("compose file vanished after uninstall: %v", serr)
	}
	dataOnDisk := filepath.Join(dir, "apps-data", uid)
	if _, serr := os.Stat(dataOnDisk); serr != nil {
		t.Fatalf("data dir vanished after uninstall: %v", serr)
	}

	// (6) 删除数据(单独确认):无确认 428;确认后 data_destroyed 落记录、
	// 盘面目录消失;重复销毁是确定性冲突 409。
	ddBody := `{"confirmDataLoss":true}`
	if r, raw := harnessRequestH(t, srv, "POST", "/api/v1/manager/apps/"+uid+"/data/delete",
		`{"confirmDataLoss":false}`, creds, map[string]string{"If-Match": "2"}); r.StatusCode != 428 {
		t.Fatalf("delete without confirmation = %d %s, want 428", r.StatusCode, raw)
	}
	dd, ddRaw := harnessRequestH(t, srv, "POST", "/api/v1/manager/apps/"+uid+"/data/delete", ddBody, creds,
		map[string]string{"If-Match": "2"})
	if dd.StatusCode != 200 || !strings.Contains(ddRaw, `"dataDestroyed":true`) {
		t.Fatalf("delete = %d %s, want 200 dataDestroyed true", dd.StatusCode, ddRaw)
	}
	if _, serr := os.Stat(dataOnDisk); !os.IsNotExist(serr) {
		t.Fatalf("data dir still present after confirmed delete: %v", serr)
	}
	if r, raw := harnessRequestH(t, srv, "POST", "/api/v1/manager/apps/"+uid+"/data/delete", ddBody, creds,
		map[string]string{"If-Match": "3"}); r.StatusCode != 409 {
		t.Fatalf("repeat delete = %d %s, want 409 (重复销毁不是可重复授予)", r.StatusCode, raw)
	}
}
