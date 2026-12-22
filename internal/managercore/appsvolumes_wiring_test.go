package managercore

// appsvolumes_wiring_test.go — 数据映射面的装配级钉测(naslo-0g55d;naslo-
// afde3 起改为生产姿态):真实 Build(真实自持库 + 真实 apps 域服务 + 经
// CoreClient 的引用存在性缝)上走完整产品链——安装时映射参数落行 → HTTP
// 三动词(admin 写门/会话读门)→ compose 投影携带 dataMappings 双源 →
// 运行时确认路由在装配上可达(docker 缺席的测试装配答域 typed 降级,
// 不是 404 伪装)。
//
// 引用存在性走协调通道替身(fakeCorePlane 的 spaces/folders 事实腿),
// Manager 自持库零种子行——生产库契约(wiring.go)钉死 storage_spaces/
// shared_folders 归 Core 库、本库恒零行;旧姿势(直插本库)与生产钉测
// 矛盾,naslo-afde3 修复正是该缺口:修前本文件按种子姿态绿、生产拓扑
// 安装带映射必 typed NOT_FOUND。TestManagerAppsVolumesRefChannelFailClosed
// 钉住修前红形态(无 Core 事实/通道失联 = typed 拒绝零写入)。

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"naslo/internal/api"
	"naslo/internal/domain/apps"
	"naslo/internal/errs"
)

// assembleVolumesCore 构造带 space/folder 事实的 Core 替身与指向它的完整
// Manager 装配。spc-mgr/shf-mgr-live 在册;shf-mgr-gone 从替身事实缺席
// (墓碑行在真实 Core 的事实通道即 typed NOT_FOUND,servicefolders.go
// 同词——替身以缺席表达同一答词)。
func assembleVolumesCore(t *testing.T) (*Assembly, *fakeCorePlane) {
	t.Helper()
	core := &fakeCorePlane{
		token: testServiceToken,
		folders: map[string][]CoreFolder{
			"spc-mgr": {
				{UID: "shf-mgr-live", RootUID: "spc-mgr", Name: "media", Path: "media"},
			},
		},
		spaces: map[string]api.StorageSpaceDetailView{
			"spc-mgr": {StorageSpaceView: api.StorageSpaceView{UID: "spc-mgr", Name: "disk-mgr"}},
		},
	}
	srv := httptest.NewServer(core.handler())
	t.Cleanup(srv.Close)
	asm, _ := assembleManagerAtCore(t, srv.URL)
	return asm, core
}

// TestManagerAppsVolumesWiring 是数据映射面的装配级闭环(naslo-0g55d 验收;
// naslo-afde3 生产姿态):安装带映射(引用经 Core 通道)→ HTTP 三动词门
// → compose 双源投影 → 运行时确认路由形态。
func TestManagerAppsVolumesWiring(t *testing.T) {
	asm, _ := assembleVolumesCore(t)
	ctx := context.Background()

	const composeV1 = "services:\n  web:\n    image: nginx:1.27\n"
	app, err := asm.apps.Install(ctx, apps.InstallSpec{
		Name: "mapped-stack", Kind: apps.KindGeneric, ComposeContent: composeV1,
		Volumes: []apps.VolumeSpec{
			{Target: "/data", RefKind: apps.RefSpace, RefUID: "spc-mgr", RefPath: "app/data"},
			{Target: "/media", RefKind: apps.RefFolder, RefUID: "shf-mgr-live"},
		},
	})
	if err != nil {
		t.Fatalf("install generic app with mappings: %v", err)
	}

	// 会话读面(USER 主体):清单 200,安装时映射批逐行在册。
	rec := doManager(t, asm.Handler, http.MethodGet,
		fmt.Sprintf("/api/v1/apps/%s/volumes", app.UID), "", userHeaders(), "")
	if rec.Code != http.StatusOK {
		t.Fatalf("GET volumes as user = %d body %s, want 200", rec.Code, rec.Body.String())
	}
	var list struct {
		UID      string `json:"uid"`
		Mappings []struct {
			UID     string `json:"uid"`
			Target  string `json:"target"`
			RefKind string `json:"refKind"`
			RefUID  string `json:"refUid"`
			RefPath string `json:"refPath"`
		} `json:"mappings"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &list); err != nil {
		t.Fatalf("decode volumes list: %v", err)
	}
	if list.UID != app.UID || len(list.Mappings) != 2 {
		t.Fatalf("volumes list = %+v, want the two install-time mappings", list)
	}
	byTarget := map[string]string{}
	for _, m := range list.Mappings {
		byTarget[m.Target] = m.RefUID
	}
	if byTarget["/data"] != "spc-mgr" || byTarget["/media"] != "shf-mgr-live" {
		t.Fatalf("install-time mappings drifted: %+v", list.Mappings)
	}

	// USER 写门:403(add 是管理写动作)。
	rec = doManager(t, asm.Handler, http.MethodPost,
		fmt.Sprintf("/api/v1/apps/%s/volumes", app.UID),
		`{"target":"/x","refKind":"Space","refUid":"spc-mgr"}`, userHeaders(), "")
	if rec.Code != http.StatusForbidden {
		t.Fatalf("POST volumes as user = %d body %s, want 403", rec.Code, rec.Body.String())
	}

	// ADMIN 写门:添加映射 200;同 target 撞 409(域 UNIQUE 逐字透传);
	// 缺席 folder 引用 404(替身事实通道同词);DELETE 204;二次删除 404。
	const addBody = `{"target":"/extra","refKind":"Space","refUid":"spc-mgr"}`
	rec = doManager(t, asm.Handler, http.MethodPost,
		fmt.Sprintf("/api/v1/apps/%s/volumes", app.UID), addBody, adminHeaders(), "")
	if rec.Code != http.StatusOK {
		t.Fatalf("POST volumes as admin = %d body %s, want 200", rec.Code, rec.Body.String())
	}
	rec = doManager(t, asm.Handler, http.MethodPost,
		fmt.Sprintf("/api/v1/apps/%s/volumes", app.UID), addBody, adminHeaders(), "")
	if rec.Code != http.StatusConflict {
		t.Fatalf("duplicate target = %d body %s, want 409", rec.Code, rec.Body.String())
	}
	rec = doManager(t, asm.Handler, http.MethodPost,
		fmt.Sprintf("/api/v1/apps/%s/volumes", app.UID),
		`{"target":"/old","refKind":"Folder","refUid":"shf-mgr-gone"}`, adminHeaders(), "")
	if rec.Code != http.StatusNotFound {
		t.Fatalf("absent folder reference = %d body %s, want 404", rec.Code, rec.Body.String())
	}
	rec = doManager(t, asm.Handler, http.MethodDelete,
		fmt.Sprintf("/api/v1/apps/%s/volumes/", app.UID)+list.Mappings[0].UID, "", adminHeaders(), "")
	if rec.Code != http.StatusNoContent {
		t.Fatalf("DELETE volume = %d body %s, want 204", rec.Code, rec.Body.String())
	}
	rec = doManager(t, asm.Handler, http.MethodDelete,
		fmt.Sprintf("/api/v1/apps/%s/volumes/", app.UID)+list.Mappings[0].UID, "", adminHeaders(), "")
	if rec.Code != http.StatusNotFound {
		t.Fatalf("second DELETE volume = %d body %s, want 404 (deletion is not a repeatable grant)", rec.Code, rec.Body.String())
	}

	// compose 投影双源:services[].volumes 是 compose 文件的引擎词;
	// dataMappings 是映射表的产品行。两个词表同批如实。
	rec = doManager(t, asm.Handler, http.MethodGet,
		fmt.Sprintf("/api/v1/apps/%s/compose", app.UID), "", userHeaders(), "")
	if rec.Code != http.StatusOK {
		t.Fatalf("GET compose = %d body %s, want 200", rec.Code, rec.Body.String())
	}
	var composeView struct {
		Services []struct {
			Volumes []struct {
				Kind   string `json:"kind"`
				Target string `json:"target"`
			} `json:"volumes"`
		} `json:"services"`
		DataMappings []struct {
			Target  string `json:"target"`
			RefKind string `json:"refKind"`
			RefUID  string `json:"refUid"`
		} `json:"dataMappings"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &composeView); err != nil {
		t.Fatalf("decode compose view: %v", err)
	}
	if len(composeView.DataMappings) != 2 {
		t.Fatalf("compose dataMappings = %+v, want the two mapping rows (dual-source)", composeView.DataMappings)
	}
	// 移除一条后 dataMappings 同步(投影现读映射表,不缓存)。
	rec = doManager(t, asm.Handler, http.MethodGet,
		fmt.Sprintf("/api/v1/apps/%s/volumes", app.UID), "", userHeaders(), "")
	var after struct {
		Mappings []json.RawMessage `json:"mappings"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &after); err != nil {
		t.Fatalf("decode volumes list after remove: %v", err)
	}
	if len(after.Mappings) != 2 {
		t.Fatalf("mappings after remove = %d, want 2 (one removed of three)", len(after.Mappings))
	}

	// 运行时确认路由在装配上可达:缺席的唯一签名是 ServeMux 兜底 404
	// (routeprobe 同判据)。有 docker 的测试装配答真实观察(项目未运行 =
	// 可证空集,check 逐行 mounted=false);无 docker 的装配答域 typed
	// DEPENDENCY_BLOCKED 降级(errs 固定映射 409,naslo-6tbiy)——两条臂
	// 都是诚实形态,唯独 404 兜底是装配漂移。
	rec = doManager(t, asm.Handler, http.MethodGet,
		fmt.Sprintf("/api/v1/apps/%s/mounts", app.UID), "", userHeaders(), "")
	if rec.Code == http.StatusNotFound && strings.Contains(rec.Body.String(), "page not found") {
		t.Fatalf("GET mounts fell through to the ServeMux fallback 404 (装配漂移;路由没挂;body %s)", rec.Body.String())
	}
	var mountsView struct {
		UID    string `json:"uid"`
		Mounts []struct {
			Container string `json:"container"`
		} `json:"mounts"`
		Check []struct {
			VolumeUID string `json:"volumeUid"`
			Target    string `json:"target"`
			Mounted   bool   `json:"mounted"`
		} `json:"check"`
	}
	if rec.Code == http.StatusOK {
		if err := json.Unmarshal(rec.Body.Bytes(), &mountsView); err != nil {
			t.Fatalf("decode mounts view: %v", err)
		}
		if mountsView.UID != app.UID || len(mountsView.Check) != 2 {
			t.Fatalf("mounts view = %+v, want the per-mapping check rows", mountsView)
		}
		for _, c := range mountsView.Check {
			if c.Mounted {
				t.Fatalf("mounts check = %+v, want mounted=false (the compose project is not running in the test assembly)", mountsView.Check)
			}
		}
	} else {
		// 无 docker 的装配臂(naslo-6tbiy):域 typed DEPENDENCY_BLOCKED
		// 降级。该码在 errs 的固定映射是 409(Blocked 重试类)——产品在这
		// 条路径上答不出 503(那是 SERVER_BUSY/UNCERTAIN 的状态),原断言钉
		// 的 503 是测试侧的前提错位;404 伪装与无词形的裸 409 仍然是漂移。
		if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), `"code":"`+string(errs.CodeDependencyBlocked)+`"`) {
			t.Fatalf("GET mounts = %d body %s, want 200 proven-empty or the typed %s degradation (409, the honest no-runtime arm)", rec.Code, rec.Body.String(), errs.CodeDependencyBlocked)
		}
	}
}

// TestManagerAppsVolumesRefChannelFailClosed 钉生产拓扑的引用通道纪律
// (naslo-afde3 修前红形态):①Core 没有该引用事实 → 安装带映射 typed
// NOT_FOUND、零 app 行零映射行零盘面残留(修前同库表恒空行,任何真实
// 引用都长这样);②协调通道失联 → typed SERVER_BUSY(fail-closed:证据
// 通道失效不是「引用不存在」,也不是「存在」),零写入。
func TestManagerAppsVolumesRefChannelFailClosed(t *testing.T) {
	t.Run("absent core fact refuses install typed not found", func(t *testing.T) {
		// 替身在册一个无关 space:引用的 spc-ghost 不在事实通道。
		core := &fakeCorePlane{
			token: testServiceToken,
			folders: map[string][]CoreFolder{
				"spc-other": {{UID: "shf-other", RootUID: "spc-other", Name: "media", Path: "media"}},
			},
			spaces: map[string]api.StorageSpaceDetailView{
				"spc-other": {StorageSpaceView: api.StorageSpaceView{UID: "spc-other", Name: "disk-other"}},
			},
		}
		srv := httptest.NewServer(core.handler())
		t.Cleanup(srv.Close)
		asm, dir := assembleManagerAtCore(t, srv.URL)
		ctx := context.Background()

		_, err := asm.apps.Install(ctx, apps.InstallSpec{
			Name: "ghost-refs", Kind: apps.KindGeneric,
			ComposeContent: "services:\n  web:\n    image: nginx:1.27\n",
			Volumes:        []apps.VolumeSpec{{Target: "/data", RefKind: apps.RefSpace, RefUID: "spc-ghost"}},
		})
		if err == nil || !strings.Contains(err.Error(), "NOT_FOUND") {
			t.Fatalf("install referencing an absent core fact = %v, want typed NOT_FOUND", err)
		}
		assertNoAppRowsAndCleanTree(t, asm, dir, "ghost-refs")
	})

	t.Run("dead core channel refuses fail closed", func(t *testing.T) {
		// deadCoreURL:装配指向不存在的 Core,通道只在请求时拨号。
		asm, dir := assembleManager(t)
		ctx := context.Background()

		_, err := asm.apps.Install(ctx, apps.InstallSpec{
			Name: "cut-channel", Kind: apps.KindGeneric,
			ComposeContent: "services:\n  web:\n    image: nginx:1.27\n",
			Volumes:        []apps.VolumeSpec{{Target: "/data", RefKind: apps.RefSpace, RefUID: "spc-anywhere"}},
		})
		if err == nil || !strings.Contains(err.Error(), "SERVER_BUSY") {
			t.Fatalf("install over a dead core channel = %v, want typed SERVER_BUSY (fail-closed)", err)
		}
		assertNoAppRowsAndCleanTree(t, asm, dir, "cut-channel")
	})
}

// assertNoAppRowsAndCleanTree 断言安装拒绝后的零残留:apps 行零新增、
// compose 布局根零目录(盘面补偿归零;uid 只在域内铸造,整根为空是零
// 残留的可判定形状——域测 TestInstallVolumeRefNotFoundZeroResidue 同款)。
func assertNoAppRowsAndCleanTree(t *testing.T, asm *Assembly, dir, name string) {
	t.Helper()
	if rows, err := asm.apps.ListApps(context.Background()); err != nil {
		t.Fatalf("list apps after refusal: %v", err)
	} else {
		for _, a := range rows {
			if a.Name == name {
				t.Fatalf("app %q left a row after a typed install refusal (zero-residue)", name)
			}
		}
	}
	if entries, rerr := os.ReadDir(filepath.Join(dir, appsComposeDirName)); rerr == nil && len(entries) > 0 {
		t.Fatalf("compose root keeps %d entries after a typed install refusal (zero residue violated)", len(entries))
	}
	if entries, rerr := os.ReadDir(filepath.Join(dir, appsDataDirName)); rerr == nil && len(entries) > 0 {
		t.Fatalf("data root keeps %d entries after a typed install refusal (zero residue violated)", len(entries))
	}
}
