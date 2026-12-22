package apps

// volumes_wiring_test.go — volume 映射的完整接线钉测(naslo-0g55d):安装时
// 映射参数(Generic)落同一单写事务、引用缺席/墓碑让安装零残留回滚、compose
// 文件逐字节不被映射改写、卸载后行保留/重装重挂、运行时挂载观察与映射表的
// 对照收据。

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"naslo/internal/errs"
)

func TestInstallWithVolumeMappings(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	seedSpace(t, h.db, "spc-a", "disk-a")
	seedFolder(t, h.db, "shf-live", "media", "spc-a", "Active")

	app, err := h.svc.Install(ctx, InstallSpec{
		Name: "mapped", Kind: KindGeneric, ComposeContent: composeV1,
		Volumes: []VolumeSpec{
			{Target: "/data", RefKind: RefSpace, RefUID: "spc-a", RefPath: "app/data"},
			{Target: "/media", RefKind: RefFolder, RefUID: "shf-live"},
		},
	})
	if err != nil {
		t.Fatalf("install with mappings: %v", err)
	}
	list, err := h.svc.ListVolumes(ctx, app.UID)
	if err != nil {
		t.Fatalf("list volumes: %v", err)
	}
	if len(list) != 2 {
		t.Fatalf("volume rows = %d, want 2 (install-time mappings land in the same install)", len(list))
	}
	byTarget := map[string]Volume{}
	for _, v := range list {
		byTarget[v.Target] = v
	}
	data, ok := byTarget["/data"]
	if !ok || data.RefKind != RefSpace || data.RefUID != "spc-a" || data.RefPath != "app/data" {
		t.Fatalf("space mapping row = %+v", data)
	}
	media, ok := byTarget["/media"]
	if !ok || media.RefKind != RefFolder || media.RefUID != "shf-live" || media.RefPath != "" {
		t.Fatalf("folder mapping row = %+v", media)
	}
	// 重复 target 的映射参数是 schema 违规(确定性形状,不等 UNIQUE 撞)。
	_, err = h.svc.Install(ctx, InstallSpec{
		Name: "dup", Kind: KindGeneric, ComposeContent: composeV1,
		Volumes: []VolumeSpec{
			{Target: "/data", RefKind: RefSpace, RefUID: "spc-a"},
			{Target: "/data", RefKind: RefSpace, RefUID: "spc-a", RefPath: "other"},
		},
	})
	wantCode(t, err, errs.CodeSchemaInvalid)
	// 超预算的映射批是 schema 违规。
	specs := make([]VolumeSpec, 0, MaxVolumesPerApp+1)
	for i := 0; i <= MaxVolumesPerApp; i++ {
		specs = append(specs, VolumeSpec{Target: "/t" + string(rune('a'+i)), RefKind: RefSpace, RefUID: "spc-a"})
	}
	_, err = h.svc.Install(ctx, InstallSpec{
		Name: "toomany", Kind: KindGeneric, ComposeContent: composeV1, Volumes: specs,
	})
	wantCode(t, err, errs.CodeSchemaInvalid)
}

// 外部 Compose 导入不携带安装时映射(F6 是 Generic 语义;导入不转换,映射
// 只经装后 CRUD 面追加)。
func TestInstallVolumesExternalComposeRefused(t *testing.T) {
	h := newHarness(t)
	dir := t.TempDir()
	compose := filepath.Join(dir, "compose.yaml")
	writeFile(t, compose, composeV1)
	_, err := h.svc.Install(context.Background(), InstallSpec{
		Name: "ext", Kind: KindExternalCompose, ComposePath: compose,
		Volumes: []VolumeSpec{{Target: "/data", RefKind: RefSpace, RefUID: "spc-a"}},
	})
	wantCode(t, err, errs.CodeSchemaInvalid)
}

// 引用缺席让安装 typed 拒绝且零残留:compose 目录、数据目录、apps 行一概
// 不产生(拒绝即无副作用;事务回滚 + 盘面补偿)。
func TestInstallVolumeRefNotFoundZeroResidue(t *testing.T) {
	h := newHarness(t)
	app, err := h.svc.Install(context.Background(), InstallSpec{
		Name: "dangling", Kind: KindGeneric, ComposeContent: composeV1,
		Volumes: []VolumeSpec{{Target: "/data", RefKind: RefSpace, RefUID: "spc-none"}},
	})
	if !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("err=%v, want NOT_FOUND", err)
	}
	if app.UID != "" {
		t.Fatalf("refused install returned an app row %s", app.UID)
	}
	// 布局根整空:被拒安装不产生任何目录(compose 目录按 <uid> 落布局根,
	// uid 只在域内铸造——整根为空是零残留的可判定形状)。
	if entries, rerr := os.ReadDir(h.composeRoot); rerr == nil && len(entries) > 0 {
		t.Fatalf("compose root retains %d entries after the refused install (zero residue violated)", len(entries))
	}
	if entries, rerr := os.ReadDir(h.dataRoot); rerr == nil && len(entries) > 0 {
		t.Fatalf("data root retains %d entries after the refused install (zero residue violated)", len(entries))
	}
	// 墓碑共享同款:目录引用是悬空引用,NOT_FOUND。
	seedFolder(t, h.db, "shf-gone", "old", "spc-a", "Deleted")
	seedSpace(t, h.db, "spc-a", "disk-a")
	_, err = h.svc.Install(context.Background(), InstallSpec{
		Name: "tombstoned", Kind: KindGeneric, ComposeContent: composeV1,
		Volumes: []VolumeSpec{{Target: "/old", RefKind: RefFolder, RefUID: "shf-gone"}},
	})
	wantCode(t, err, errs.CodeNotFound)
}

// 映射不改写 compose:安装带映射与装后 AddVolume 都不触碰盘面声明文件
// (票面红线;Generic 逐字节放置纪律保持,ExternalCompose 原文件零触碰)。
func TestVolumeMappingNeverRewritesCompose(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	seedSpace(t, h.db, "spc-a", "disk-a")

	app, err := h.svc.Install(ctx, InstallSpec{
		Name: "verbatim", Kind: KindGeneric, ComposeContent: composeV1,
		Volumes: []VolumeSpec{{Target: "/data", RefKind: RefSpace, RefUID: "spc-a"}},
	})
	if err != nil {
		t.Fatalf("install: %v", err)
	}
	raw, rerr := os.ReadFile(app.ComposePath)
	if rerr != nil {
		t.Fatalf("read compose: %v", rerr)
	}
	if string(raw) != composeV1 {
		t.Fatalf("compose content drifted: %q", string(raw))
	}
	// 装后 CRUD 同款:AddVolume/RemoveVolume 不动 compose 文件与指纹基线。
	before, _ := h.svc.ObserveCompose(ctx, app.UID)
	v, aerr := h.svc.AddVolume(ctx, app.UID, VolumeSpec{Target: "/more", RefKind: RefSpace, RefUID: "spc-a"})
	if aerr != nil {
		t.Fatalf("add volume: %v", aerr)
	}
	raw, rerr = os.ReadFile(app.ComposePath)
	if rerr != nil || string(raw) != composeV1 {
		t.Fatalf("post-install add rewrote the compose file (err=%v, content %q)", rerr, string(raw))
	}
	after, _ := h.svc.ObserveCompose(ctx, app.UID)
	if after.State != before.State || after.Baseline != before.Baseline {
		t.Fatalf("compose drift state moved without any file write: %+v -> %+v", before, after)
	}
	if rerr := h.svc.RemoveVolume(ctx, app.UID, v.UID); rerr != nil {
		t.Fatalf("remove volume: %v", rerr)
	}
}

// 卸载后映射行保留(审计与重装重挂的引用基座);重装(新行)重新声明映射
// 引用成立。AddVolume 对已卸载应用保持 DEPENDENCY_BLOCKED(安装期配置)。
func TestUninstallKeepsVolumeRowsAndReinstallRemaps(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	seedSpace(t, h.db, "spc-a", "disk-a")
	app, err := h.svc.Install(ctx, InstallSpec{
		Name: "kept", Kind: KindGeneric, ComposeContent: composeV1,
		Volumes: []VolumeSpec{{Target: "/data", RefKind: RefSpace, RefUID: "spc-a"}},
	})
	if err != nil {
		t.Fatalf("install: %v", err)
	}
	h.installOkDownRuntime()
	uninstalled, uerr := h.svc.Uninstall(ctx, app.UID, app.EntityVersion)
	if uerr != nil {
		t.Fatalf("uninstall: %v", uerr)
	}
	list, lerr := h.svc.ListVolumes(ctx, uninstalled.UID)
	if lerr != nil || len(list) != 1 {
		t.Fatalf("volume rows after uninstall = %+v err=%v, want retained", list, lerr)
	}
	// 已卸载应用不再是映射配置目标(AddVolume 的 Active 门不变)。
	_, aerr := h.svc.AddVolume(ctx, uninstalled.UID, VolumeSpec{Target: "/x", RefKind: RefSpace, RefUID: "spc-a"})
	wantCode(t, aerr, errs.CodeDependencyBlocked)
	// 重装重挂:同名新装(New UID)重新声明同一引用成立。
	reinstalled, ierr := h.svc.Install(ctx, InstallSpec{
		Name: "kept", Kind: KindGeneric, ComposeContent: composeV1,
		Volumes: []VolumeSpec{{Target: "/data", RefKind: RefSpace, RefUID: "spc-a"}},
	})
	if ierr != nil {
		t.Fatalf("reinstall: %v", ierr)
	}
	if reinstalled.UID == uninstalled.UID {
		t.Fatalf("reinstall reused the uninstalled uid %s", reinstalled.UID)
	}
	relist, rerr := h.svc.ListVolumes(ctx, reinstalled.UID)
	if rerr != nil || len(relist) != 1 || relist[0].RefUID != "spc-a" {
		t.Fatalf("reinstalled mappings = %+v err=%v", relist, rerr)
	}
}

// --- 运行时挂载观察:观察收据携带真实挂载,与映射表对照(naslo-0g55d)---

func mountObs(container string, mounts ...ContainerMountState) MountObservation {
	return MountObservation{Container: container, Mounts: mounts}
}

func TestObserveVolumeMountsCrossCheck(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	seedSpace(t, h.db, "spc-a", "disk-a")
	app := h.mustInstall("observed", composeV1)
	if _, err := h.svc.AddVolume(ctx, app.UID, VolumeSpec{Target: "/data", RefKind: RefSpace, RefUID: "spc-a"}); err != nil {
		t.Fatalf("add volume: %v", err)
	}
	rt := h.installOkDownRuntime()
	rt.mounts = func(appID string) RuntimeReceipt {
		return RuntimeReceipt{Command: "mounts", AppID: appID, Known: true, Mounts: []MountObservation{
			// 声明的 target 在场(源路径携带引擎读回的宿主事实);映射表
			// 之外的挂载(应用自带的 compose 声明)同容器如实呈报。
			mountObs("observed-web-1",
				ContainerMountState{
					Type: "bind", Source: "/srv/spaces/disk-a/app/data", Destination: "/data", RW: true, Mode: "z",
				},
				ContainerMountState{
					Type: "volume", Name: "nas-abc_data", Source: "/var/lib/docker/volumes/nas-abc_data/_data",
					Destination: "/var/lib/app", RW: true,
				},
			),
		}}
	}
	report, err := h.svc.ObserveVolumeMounts(ctx, app.UID)
	if err != nil {
		t.Fatalf("observe volume mounts: %v", err)
	}
	if len(report.Mappings) != 1 || len(report.Mounts) != 1 {
		t.Fatalf("report shapes = %+v", report)
	}
	check := report.Check[0]
	if check.VolumeUID != report.Mappings[0].UID || check.Target != "/data" || !check.Mounted {
		t.Fatalf("confirmed mapping check = %+v", check)
	}
	if check.ObservedSource != "/srv/spaces/disk-a/app/data" {
		t.Fatalf("confirmed check carries no observed source: %+v", check)
	}
	if len(report.UnmappedTargets) != 1 || report.UnmappedTargets[0] != "/var/lib/app" {
		t.Fatalf("unmapped targets = %+v", report.UnmappedTargets)
	}

	// target 缺席 = 该映射此刻未挂载(诚实事实,不是错误)。
	rt.mounts = func(appID string) RuntimeReceipt {
		return RuntimeReceipt{Command: "mounts", AppID: appID, Known: true, Mounts: []MountObservation{
			mountObs("observed-web-1", ContainerMountState{Type: "bind", Source: "/elsewhere", Destination: "/other", RW: true}),
		}}
	}
	report, err = h.svc.ObserveVolumeMounts(ctx, app.UID)
	if err != nil {
		t.Fatalf("observe after remount: %v", err)
	}
	if report.Check[0].Mounted {
		t.Fatalf("absent target reported mounted: %+v", report.Check[0])
	}
	if len(report.UnmappedTargets) != 1 || report.UnmappedTargets[0] != "/other" {
		t.Fatalf("unmapped targets = %+v", report.UnmappedTargets)
	}
}

func TestObserveVolumeMountsGates(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	seedSpace(t, h.db, "spc-a", "disk-a")
	app := h.mustInstall("gated", composeV1)

	// Runtime 未接线:typed DEPENDENCY_BLOCKED(诚实降级,不是空收据)。
	_, err := h.svc.ObserveVolumeMounts(ctx, app.UID)
	wantCode(t, err, errs.CodeDependencyBlocked)

	// 观察腿不可证:typed 降级逐字透传(不折算成「无挂载」)。
	rt := h.installOkDownRuntime()
	rt.mounts = func(appID string) RuntimeReceipt { return unknownReceipt("mounts", appID) }
	_, err = h.svc.ObserveVolumeMounts(ctx, app.UID)
	wantCode(t, err, errs.CodeOperationUncertain)

	// 缺席应用是 NOT_FOUND。
	rt.mounts = func(appID string) RuntimeReceipt { return okReceipt("mounts", appID) }
	if _, err := h.svc.ObserveVolumeMounts(ctx, "app-none"); !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("missing app err=%v, want NOT_FOUND", err)
	}

	// 已卸载应用:生命周期观察动词不再服务。
	h.installOkDownRuntime()
	if _, uerr := h.svc.Uninstall(ctx, app.UID, app.EntityVersion); uerr != nil {
		t.Fatalf("uninstall: %v", uerr)
	}
	_, err = h.svc.ObserveVolumeMounts(ctx, app.UID)
	wantCode(t, err, errs.CodeDependencyBlocked)
}

// catalog 安装腿:向导请求的映射批经 CatalogInstallSpec 透传进 InstallSpec,
// 与 apps 行/账本行同一单写事务落定;幂等重放接回原行、映射行不重复。
func TestCatalogInstallWithVolumes(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	seedSpace(t, h.db, "spc-a", "disk-a")
	c, srv := newTLSCatalog(t, h, e2eIndex)
	src := mustAddSource(t, c, "feed", srv.URL, OriginUser)

	spec := CatalogInstallSpec{
		SourceUID:      src.UID,
		EntryID:        "alpha-app",
		Name:           "Mapped Wizard",
		Params:         map[string]string{"ALPHA_PORT": "8409"},
		IdempotencyKey: "k-mapped",
		Volumes: []VolumeSpec{
			{Target: "/data", RefKind: RefSpace, RefUID: "spc-a", RefPath: "wizard/data"},
			{Target: "/media", RefKind: RefSpace, RefUID: "spc-a"},
		},
	}
	res, err := c.InstallFromCatalog(ctx, spec)
	if err != nil {
		t.Fatalf("catalog install with mappings: %v", err)
	}
	list, lerr := h.svc.ListVolumes(ctx, res.App.UID)
	if lerr != nil || len(list) != 2 {
		t.Fatalf("catalog-installed mappings = %+v err=%v, want 2", list, lerr)
	}
	// 引用缺席让向导安装 typed NOT_FOUND(零残留的既有补偿机制归零)。
	_, err = c.InstallFromCatalog(ctx, CatalogInstallSpec{
		SourceUID: src.UID, EntryID: "alpha-app", Name: "Dangling Wizard",
		Params:  map[string]string{"ALPHA_PORT": "8410"},
		Volumes: []VolumeSpec{{Target: "/data", RefKind: RefSpace, RefUID: "spc-none"}},
	})
	if !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("dangling ref catalog install err=%v, want NOT_FOUND", err)
	}
	// 幂等重放:同键同形状接回原行,映射行不翻倍(账本重放不重装)。
	replay, err := c.InstallFromCatalog(ctx, spec)
	if err != nil {
		t.Fatalf("idempotent replay: %v", err)
	}
	if replay.App.UID != res.App.UID {
		t.Fatalf("replay uid = %s, want original %s", replay.App.UID, res.App.UID)
	}
	relist, rerr := h.svc.ListVolumes(ctx, replay.App.UID)
	if rerr != nil || len(relist) != 2 {
		t.Fatalf("mappings after replay = %+v err=%v, want the same 2 rows", relist, rerr)
	}
}
