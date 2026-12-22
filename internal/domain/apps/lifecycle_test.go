package apps

// lifecycle_test.go — 生命周期动词钉测(naslo-6xx.2):
//   - 启停/观察:三值回执如实上抛(Known=true 失败、Known=false 不可证、
//     行为端词不落库);nil Runtime fail-closed;Official 拒绝;
//   - 卸载:先证拆除(Down 的回执是门槛),不可证/失败都不改行;
//   - DeleteData:单独确认(PRECONDITION_REQUIRED)、只服务已卸载、只销
//     毁自有数据目录、范围守卫、二次销毁确定性冲突(原则 8);
//   - DeleteData 残余登记腿(naslo-mcod):结算读回证明的引擎命名卷残余
//     进应答与审计(residual_volumes/residual_volume_count,data_absent
//     不虚报);读回不可证 typed 拒绝结算(UNCERTAIN 登记 unknown,记录
//     不落),引擎可读后重试结算;nil Runtime 门 + 端口文法防御。

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"naslo/internal/errs"
)

func TestLifecycleVerbsRefuseWithoutActiveAppOrRuntime(t *testing.T) {
	ctx := context.Background()

	t.Run("missing app", func(t *testing.T) {
		h := newHarness(t)
		rt := &fakeRuntime{
			up:   func(string) RuntimeReceipt { return okReceipt("up", "app-none") },
			down: func(string) RuntimeReceipt { return okReceipt("down", "app-none") },
			ps:   func(string) RuntimeReceipt { return okReceipt("ps", "app-none") },
		}
		h.installRuntime(rt)
		if _, err := h.svc.Start(ctx, "app-none"); !errs.Is(err, errs.CodeNotFound) {
			t.Fatalf("start on missing app: %v, want NOT_FOUND", err)
		}
		if _, err := h.svc.Stop(ctx, "app-none"); !errs.Is(err, errs.CodeNotFound) {
			t.Fatalf("stop on missing app: %v, want NOT_FOUND", err)
		}
		if _, err := h.svc.ObserveRuntime(ctx, "app-none"); !errs.Is(err, errs.CodeNotFound) {
			t.Fatalf("observe on missing app: %v, want NOT_FOUND", err)
		}
		if len(rt.calls) != 0 {
			t.Fatalf("runtime was reached for a missing app: %v", rt.calls)
		}
	})

	t.Run("uninstalled app", func(t *testing.T) {
		h := newHarness(t)
		app := h.mustInstall("jellyfin", composeV1)
		h.installOkDownRuntime()
		if _, err := h.svc.Uninstall(ctx, app.UID, app.EntityVersion); err != nil {
			t.Fatalf("uninstall: %v", err)
		}
		_, err := h.svc.Start(ctx, app.UID)
		wantCode(t, err, "DEPENDENCY_BLOCKED")
	})

	t.Run("official app", func(t *testing.T) {
		h := newHarness(t)
		seedAppRow(t, h.db, "app-official-1", "official-thing", KindOfficial, StatusActive)
		_, err := h.svc.Start(ctx, "app-official-1")
		wantCode(t, err, "NOT_IMPLEMENTED")
		_, err = h.svc.Uninstall(ctx, "app-official-1", 1)
		wantCode(t, err, "NOT_IMPLEMENTED")
	})

	t.Run("no runtime wired", func(t *testing.T) {
		h := newHarness(t)
		app := h.mustInstall("jellyfin", composeV1)
		_, err := h.svc.Start(ctx, app.UID)
		wantCode(t, err, "DEPENDENCY_BLOCKED")
	})
}

func TestStartAndObserveSurfaceReceiptHonestly(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	app := h.mustInstall("jellyfin", composeV1)

	// Known=true + 服务列表:原样上抛,调用以 appID 记账。
	rt := &fakeRuntime{up: func(string) RuntimeReceipt {
		return okReceipt("up", app.UID, ServiceState{Service: "web", Container: "c1", State: "running", Health: "none"})
	}, down: func(string) RuntimeReceipt { return okReceipt("down", app.UID) }, ps: func(string) RuntimeReceipt {
		return okReceipt("ps", app.UID, ServiceState{Service: "web", Container: "c1", State: "running"})
	}}
	h.installRuntime(rt)

	r, err := h.svc.Start(ctx, app.UID)
	if err != nil || !r.Known || len(r.Services) != 1 || r.Services[0].State != "running" {
		t.Fatalf("start receipt = %+v err=%v, want the observed read-back", r, err)
	}
	if len(rt.calls) != 1 || rt.calls[0] != "up:"+app.UID {
		t.Fatalf("runtime calls = %v, want one up leg for the app", rt.calls)
	}
	if r, err = h.svc.ObserveRuntime(ctx, app.UID); err != nil || !r.Known {
		t.Fatalf("observe: %+v err=%v", r, err)
	}
	// 运行是观察事实,不是产品状态词:行不被启停改写。
	row, gerr := h.svc.GetApp(ctx, app.UID)
	if gerr != nil || row.Status != StatusActive || row.EntityVersion != 1 {
		t.Fatalf("start mutated the product row: %+v (%v)", row, gerr)
	}

	// Known=true + Err:已观察的确定失败,如实上抛。
	rt.up = func(string) RuntimeReceipt { return definiteFailure("up", app.UID) }
	if r, err = h.svc.Start(ctx, app.UID); err == nil || !r.Known {
		t.Fatalf("definite failure surfaced as %+v err=%v", r, err)
	}

	// Known=false:不可证降级,如实上抛(域不折算、不重试、不伪造)。
	rt.up = func(string) RuntimeReceipt { return unknownReceipt("up", app.UID) }
	if r, err = h.svc.Start(ctx, app.UID); err == nil || r.Known || !r.Parked {
		t.Fatalf("unprovable leg surfaced as %+v err=%v", r, err)
	}

	// 行为不端的适配器(Known=false 却无错):包内不变量,typed INTERNAL。
	rt.up = func(string) RuntimeReceipt { return RuntimeReceipt{Command: "up", AppID: app.UID} }
	if _, err = h.svc.Start(ctx, app.UID); !errs.Is(err, errs.CodeInternal) {
		t.Fatalf("misbehaving adapter err=%v, want INTERNAL", err)
	}
}

func TestUninstallRequiresProvableTeardown(t *testing.T) {
	ctx := context.Background()

	t.Run("unprovable down keeps the app Active", func(t *testing.T) {
		h := newHarness(t)
		app := h.mustInstall("jellyfin", composeV1)
		rt := &fakeRuntime{down: func(string) RuntimeReceipt { return unknownReceipt("down", app.UID) }}
		h.installRuntime(rt)

		if _, err := h.svc.Uninstall(ctx, app.UID, app.EntityVersion); err == nil {
			t.Fatalf("uninstall settled on an unprovable teardown")
		}
		row, gerr := h.svc.GetApp(ctx, app.UID)
		if gerr != nil || row.Status != StatusActive {
			t.Fatalf("uninstall mutated the row on an unprovable teardown: %+v (%v)", row, gerr)
		}
		// 盘面零触碰。
		if _, err := os.Stat(app.ComposePath); err != nil {
			t.Fatalf("compose file missing after refused uninstall: %v", err)
		}
	})

	t.Run("definite failure keeps the app Active", func(t *testing.T) {
		h := newHarness(t)
		app := h.mustInstall("jellyfin", composeV1)
		rt := &fakeRuntime{down: func(string) RuntimeReceipt { return definiteFailure("down", app.UID) }}
		h.installRuntime(rt)

		_, err := h.svc.Uninstall(ctx, app.UID, app.EntityVersion)
		if err == nil || !errs.Is(err, errs.CodeInternal) {
			t.Fatalf("definite teardown failure surfaced as %v, want the typed failure", err)
		}
		row, gerr := h.svc.GetApp(ctx, app.UID)
		if gerr != nil || row.Status != StatusActive {
			t.Fatalf("row mutated on failed teardown: %+v (%v)", row, gerr)
		}
	})

	t.Run("proven down uninstalls", func(t *testing.T) {
		h := newHarness(t)
		app := h.mustInstall("jellyfin", composeV1)
		rt := &fakeRuntime{down: func(string) RuntimeReceipt { return okReceipt("down", app.UID) }}
		h.installRuntime(rt)

		if _, err := h.svc.Uninstall(ctx, app.UID, app.EntityVersion); err != nil {
			t.Fatalf("uninstall: %v", err)
		}
		if len(rt.calls) != 1 || rt.calls[0] != "down:"+app.UID {
			t.Fatalf("runtime calls = %v, want exactly one down leg before the record flip", rt.calls)
		}
	})
}

func TestDeleteDataRequiresExplicitConfirmation(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	app := h.mustInstall("jellyfin", composeV1)
	writeFile(t, filepath.Join(app.DataDir, "db.sqlite"), "rows")
	h.installOkDownRuntime()
	if _, err := h.svc.Uninstall(ctx, app.UID, app.EntityVersion); err != nil {
		t.Fatalf("uninstall: %v", err)
	}

	// 没有单独确认:typed 拒绝,盘面原样(§7 删除数据单独确认)。
	_, err := h.svc.DeleteData(ctx, app.UID, app.EntityVersion+1, false)
	wantCode(t, err, "PRECONDITION_REQUIRED")
	if b, rerr := os.ReadFile(filepath.Join(app.DataDir, "db.sqlite")); rerr != nil || string(b) != "rows" {
		t.Fatalf("unconfirmed delete touched the disk: %v (%q)", rerr, string(b))
	}
}

func TestDeleteDataRefusesActiveApp(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	app := h.mustInstall("jellyfin", composeV1)
	writeFile(t, filepath.Join(app.DataDir, "db.sqlite"), "rows")

	_, err := h.svc.DeleteData(ctx, app.UID, app.EntityVersion, true)
	wantCode(t, err, "DEPENDENCY_BLOCKED")
	if _, serr := os.Stat(app.DataDir); serr != nil {
		t.Fatalf("refused delete touched the data dir: %v", serr)
	}
}

func TestDeleteDataDestroysOnlyAppOwnedDir(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	doomed := h.mustInstall("jellyfin", composeV1)
	keeper := h.mustInstall("syncthing", "services:\n  sync:\n    image: syncthing\n")
	writeFile(t, filepath.Join(doomed.DataDir, "db.sqlite"), "rows")
	writeFile(t, filepath.Join(keeper.DataDir, "db.sqlite"), "keep")

	h.installOkDownRuntime()
	if _, err := h.svc.Uninstall(ctx, doomed.UID, doomed.EntityVersion); err != nil {
		t.Fatalf("uninstall: %v", err)
	}
	updated, err := h.svc.DeleteData(ctx, doomed.UID, doomed.EntityVersion+1, true)
	if err != nil {
		t.Fatalf("delete data: %v", err)
	}
	if updated.App.Status != StatusUninstalled || updated.App.DataDestroyedAt.IsZero() {
		t.Fatalf("post-delete row = %+v, want Uninstalled with a destruction timestamp", updated)
	}

	// 盘面:被销毁的数据目录缺席;compose 文件保留(删除数据≠删除应用
	// 记录/配置);兄弟应用的数据原样。
	if _, serr := os.Stat(doomed.DataDir); !os.IsNotExist(serr) {
		t.Fatalf("data dir %s still present after confirmed delete: %v", doomed.DataDir, serr)
	}
	if _, serr := os.Stat(doomed.ComposePath); serr != nil {
		t.Fatalf("compose file destroyed along with the data: %v", serr)
	}
	if b, serr := os.ReadFile(filepath.Join(keeper.DataDir, "db.sqlite")); serr != nil || string(b) != "keep" {
		t.Fatalf("sibling app data touched: %v (%q)", serr, string(b))
	}

	// 二次销毁:确定性冲突(重复删除不是可重复授予)。
	_, err = h.svc.DeleteData(ctx, doomed.UID, updated.App.EntityVersion, true)
	wantCode(t, err, "DEPENDENCY_BLOCKED")
}

func TestDeleteDataWithoutRecordedDataDir(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	external := filepath.Join(t.TempDir(), "stack.yml")
	writeFile(t, external, composeV1)
	app, err := h.svc.Install(ctx, InstallSpec{
		Name: "home-stack", Kind: KindExternalCompose, ComposePath: external,
	})
	if err != nil {
		t.Fatalf("install: %v", err)
	}
	h.installOkDownRuntime()
	if _, err := h.svc.Uninstall(ctx, app.UID, app.EntityVersion); err != nil {
		t.Fatalf("uninstall: %v", err)
	}
	_, err = h.svc.DeleteData(ctx, app.UID, app.EntityVersion+1, true)
	wantCode(t, err, "NOT_FOUND")
}

func TestDeleteDataRefusesProtectedRoots(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()

	// 用户自定义目录 = 布局根的父目录:确认也不得扩大波及面。
	app, err := h.svc.Install(ctx, InstallSpec{
		Name: "greedy", Kind: KindGeneric, ComposeContent: composeV1,
		CustomDataDir: filepath.Clean(h.dataRoot + "/.."),
	})
	if err != nil {
		t.Fatalf("install: %v", err)
	}
	h.installOkDownRuntime()
	if _, err := h.svc.Uninstall(ctx, app.UID, app.EntityVersion); err != nil {
		t.Fatalf("uninstall: %v", err)
	}
	_, err = h.svc.DeleteData(ctx, app.UID, app.EntityVersion+1, true)
	wantCode(t, err, "DEPENDENCY_BLOCKED")
	// 布局根仍在(守卫生效)。
	if _, serr := os.Stat(h.composeRoot); serr != nil {
		t.Fatalf("compose root destroyed through a custom data dir: %v", serr)
	}
}

// --- naslo-mcod:残余引擎命名卷的如实登记腿 ----------------------------------
//
// 票面:compose named volumes 的应用数据残留引擎,DeleteData 只删 data_dir
// 而审计虚报 data_absent=true。修复不改删除行为(自动删卷需产品决策),
// 只把结算读回证明的残余如实登记进应答与审计;读不不可证就 typed 拒绝结
// 算,绝不把「读不了」当「没有」。

// dataDeleteCompletedEvent returns the last app.data.delete audit event whose
// phase is completed (settlement shape; authorized/preflight precede it).
func dataDeleteCompletedEvent(t *testing.T, h *harness) appsAuditTestEvent {
	t.Helper()
	var found *appsAuditTestEvent
	events := readAppsAuditEvents(t, h)
	for i := range events {
		if events[i].Action == auditActionAppDataDelete && events[i].Details["phase"] == "completed" {
			found = &events[i]
		}
	}
	if found == nil {
		t.Fatalf("no completed app.data.delete audit event among %+v", events)
	}
	return *found
}

// TestDeleteDataRegistersResidualEngineVolumes pins the honest-registration
// arm: a settlement read-back that PROVES engine named volumes present must
// surface them in the answer and the audit, and must not claim data_absent.
func TestDeleteDataRegistersResidualEngineVolumes(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	app := h.mustInstall("vault-app", composeV1)
	writeFile(t, filepath.Join(app.DataDir, "db.sqlite"), "rows")
	rt := h.installOkDownRuntime()
	if _, err := h.svc.Uninstall(ctx, app.UID, app.EntityVersion); err != nil {
		t.Fatalf("uninstall: %v", err)
	}
	residuals := []string{"nas-0123456789abcdef_db", "nas-0123456789abcdef_media"}
	rt.volumes = func(appID string) RuntimeReceipt {
		return RuntimeReceipt{Command: "volumes", AppID: appID, Known: true, Volumes: residuals}
	}

	res, err := h.svc.DeleteData(ctx, app.UID, app.EntityVersion+1, true)
	if err != nil {
		t.Fatalf("delete data: %v", err)
	}
	// 删除行为本身不变:行照常结算,盘面照常销毁。
	if res.App.Status != StatusUninstalled || res.App.DataDestroyedAt.IsZero() {
		t.Fatalf("post-delete row = %+v, want Uninstalled with a destruction timestamp", res.App)
	}
	if _, serr := os.Stat(app.DataDir); !os.IsNotExist(serr) {
		t.Fatalf("data dir %s still present after confirmed delete: %v", app.DataDir, serr)
	}
	// 应答显式登记残余(卷名清单,与读回同序)。
	if len(res.ResidualVolumes) != len(residuals) || res.ResidualVolumes[0] != residuals[0] ||
		res.ResidualVolumes[1] != residuals[1] {
		t.Fatalf("answer residuals = %v, want %v", res.ResidualVolumes, residuals)
	}
	// 结算确实问了引擎(一次读回腿)。
	asked := 0
	for _, call := range rt.calls {
		if call == "volumes:"+app.UID {
			asked++
		}
	}
	if asked != 1 {
		t.Fatalf("volume read-back calls = %d, want exactly 1 (calls: %v)", asked, rt.calls)
	}
	// 审计:残余在场时不得虚报 data_absent;清单与精确总数登记在案。
	completed := dataDeleteCompletedEvent(t, h)
	if completed.Result != auditResultOK {
		t.Fatalf("completed event result = %q, want OK (residue is registration, not failure)", completed.Result)
	}
	if completed.Details["data_absent"] == "true" {
		t.Fatalf("audit claims data_absent=true while engine volumes remain: %+v", completed)
	}
	if completed.Details["data_absent"] != "false" {
		t.Fatalf("audit data_absent = %q, want the honest composite false: %+v", completed.Details["data_absent"], completed)
	}
	if completed.Details["residual_volumes"] != strings.Join(residuals, ",") {
		t.Fatalf("audit residual_volumes = %q, want %q", completed.Details["residual_volumes"], strings.Join(residuals, ","))
	}
	if completed.Details["residual_volume_count"] != "2" {
		t.Fatalf("audit residual_volume_count = %q, want 2", completed.Details["residual_volume_count"])
	}
}

// TestDeleteDataUnprovableVolumeReadbackRefusesToSettle pins fail-closed:
// a settlement read-back that cannot prove the engine state never writes
// data_destroyed_at and never claims data_absent; the disk fact (already
// destroyed) and the record fact (unsettled) stay separately honest, and the
// same confirmation retries cleanly once the engine answers.
func TestDeleteDataUnprovableVolumeReadbackRefusesToSettle(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	app := h.mustInstall("vault-app", composeV1)
	writeFile(t, filepath.Join(app.DataDir, "db.sqlite"), "rows")
	rt := h.installOkDownRuntime()
	if _, err := h.svc.Uninstall(ctx, app.UID, app.EntityVersion); err != nil {
		t.Fatalf("uninstall: %v", err)
	}
	uninstalled, err := h.svc.GetApp(ctx, app.UID)
	if err != nil {
		t.Fatalf("reload: %v", err)
	}
	rt.volumes = func(appID string) RuntimeReceipt { return unknownReceipt("volumes", appID) }

	_, err = h.svc.DeleteData(ctx, app.UID, uninstalled.EntityVersion, true)
	if err == nil {
		t.Fatal("delete data settled on an unprovable volume read-back")
	}
	wantCode(t, err, "OPERATION_UNCERTAIN")
	// 盘面与记录各自如实:目录已销毁,行未结算(重试入口仍在)。
	if _, serr := os.Stat(app.DataDir); !os.IsNotExist(serr) {
		t.Fatalf("data dir untouched by the refused settlement: %v", serr)
	}
	row, gerr := h.svc.GetApp(ctx, app.UID)
	if gerr != nil || !row.DataDestroyedAt.IsZero() || row.EntityVersion != uninstalled.EntityVersion {
		t.Fatalf("record settled on an unprovable read-back: %+v (%v)", row, gerr)
	}
	completed := dataDeleteCompletedEvent(t, h)
	if completed.Result != auditResultUncertain {
		t.Fatalf("completed event result = %q, want UNCERTAIN: %+v", completed.Result, completed)
	}
	if completed.Details["residual_volumes"] != "unknown" {
		t.Fatalf("audit residual_volumes = %q, want the honest unknown", completed.Details["residual_volumes"])
	}
	if _, claimed := completed.Details["data_absent"]; claimed {
		t.Fatalf("audit claims data_absent=%q on an unprovable settlement", completed.Details["data_absent"])
	}
	if completed.Details["reason"] == "" {
		t.Fatalf("UNCERTAIN event lacks its typed reason: %+v", completed)
	}

	// 引擎可读后,同一确认重试完成结算(destroyDataDir 幂等,无冲突)。
	rt.volumes = nil // 默认臂:读回证明无卷。
	settled, err := h.svc.DeleteData(ctx, app.UID, uninstalled.EntityVersion, true)
	if err != nil {
		t.Fatalf("retry after the engine answers: %v", err)
	}
	if settled.App.DataDestroyedAt.IsZero() || len(settled.ResidualVolumes) != 0 {
		t.Fatalf("retry settlement = %+v, want a clean no-residue settle", settled)
	}
	final := dataDeleteCompletedEvent(t, h)
	if final.Result != auditResultOK || final.Details["data_absent"] != "true" {
		t.Fatalf("retry completion = %+v, want OK with data_absent=true (no residue proven)", final)
	}
	if _, present := final.Details["residual_volumes"]; present {
		t.Fatalf("no-residue settlement carries residual fields: %+v", final)
	}
}

// TestDeleteDataRefusesWithoutRuntime pins the engine-seam gate: no runtime
// wired means the settlement read cannot run at all — typed refusal BEFORE
// any disk destruction (Uninstall 的 nil-Runtime 门同款纪律).
func TestDeleteDataRefusesWithoutRuntime(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	app := h.mustInstall("vault-app", composeV1)
	writeFile(t, filepath.Join(app.DataDir, "db.sqlite"), "rows")
	h.installOkDownRuntime()
	if _, err := h.svc.Uninstall(ctx, app.UID, app.EntityVersion); err != nil {
		t.Fatalf("uninstall: %v", err)
	}
	h.installRuntime(nil) // 引擎面缺席(白盒;装配缺 docker 的诚实缺席形状)

	_, err := h.svc.DeleteData(ctx, app.UID, app.EntityVersion+1, true)
	wantCode(t, err, "DEPENDENCY_BLOCKED")
	if b, rerr := os.ReadFile(filepath.Join(app.DataDir, "db.sqlite")); rerr != nil || string(b) != "rows" {
		t.Fatalf("refused delete touched the disk: %v", rerr)
	}
	events := readAppsAuditEvents(t, h)
	last := events[len(events)-1]
	if last.Action != auditActionAppDataDelete || last.Result != auditResultDenied || last.Details["phase"] != "preflight" {
		t.Fatalf("gate refusal audit = %+v, want a preflight DENIED app.data.delete", last)
	}
}

// TestImportedExternalComposeLifecycleVerbsRefuse pins naslo-yqg5: the
// engine-effect lifecycle verbs (Start/Stop/ObserveRuntime/AppLogs/Upgrade)
// never drive an imported app (a KindExternalCompose row). The runtime seam
// addresses the derived project name nas-<hash>, which never intersects the
// imported instance's real engine identity: up would build a parallel stack
// on the user's compose file, down/ps/logs would be zero-effect on the real
// stack yet settle Known=true. The refusal is typed with a wording that
// names the imported instance (distinct from the Official refusal) and lands
// BEFORE the runtime seam (zero engine legs). The ledger verbs are untouched:
// Uninstall (停止管理) settles with zero engine effect and registers
// teardown_state=skipped honestly instead of pretending a proven teardown.
func TestImportedExternalComposeLifecycleVerbsRefuse(t *testing.T) {
	ctx := context.Background()
	h := newHarness(t)
	external := filepath.Join(t.TempDir(), "tunnel.yaml")
	content := "services:\n  tunnel:\n    image: busybox\n"
	writeFile(t, external, content)
	h.svc.observer = okObserver(
		EngineContainer{ID: "aaaaaaaaaaaa", Name: "tunnel-1", Image: "busybox",
			State: "running", Project: "tunnelproj", ComposePath: external},
	)
	app, err := h.svc.ImportRunning(ctx, importSpec("tunnel", external, "tunnelproj", "aaaaaaaaaaaa"))
	if err != nil {
		t.Fatalf("import: %v", err)
	}
	// A wired runtime makes the pre-fix generic path succeed; the refusal has
	// to happen before the seam, so the ok-runtime arm is the honest red.
	rt := h.installOkDownRuntime()

	verbs := []struct {
		name string
		call func() error
	}{
		{"start", func() error { _, err := h.svc.Start(ctx, app.UID); return err }},
		{"stop", func() error { _, err := h.svc.Stop(ctx, app.UID); return err }},
		{"observe", func() error { _, err := h.svc.ObserveRuntime(ctx, app.UID); return err }},
		{"logs", func() error { _, err := h.svc.AppLogs(ctx, app.UID, "", 100); return err }},
		{"upgrade", func() error { _, err := h.svc.Upgrade(ctx, app.UID, app.EntityVersion, true); return err }},
	}
	for _, v := range verbs {
		if err := v.call(); !errs.Is(err, errs.CodeNotImplemented) {
			t.Fatalf("%s on imported app: %v, want NOT_IMPLEMENTED", v.name, err)
		}
	}
	// 词面可区分(验收):稳定短语点名导入实例与接管前置,不与 Official 的
	// 拒绝词混同(naslo-q8s4p 后拒绝词面是「接管前」语义)。
	_, err = h.svc.Start(ctx, app.UID)
	if err == nil || !strings.Contains(err.Error(), "imported external compose apps do not support lifecycle verbs before an explicit takeover") {
		t.Fatalf("start refusal wording = %v, want the stable imported-instance phrase", err)
	}
	// 引擎缝零调用:拒绝先于任何引擎腿。
	if len(rt.calls) != 0 {
		t.Fatalf("runtime reached for imported app lifecycle verbs: %v", rt.calls)
	}

	// 台账动词照常:Uninstall=停止管理,零引擎效应(被导入实例不是 NAS
	// 的拆除对象,原样保留),行照常翻 Uninstalled,用户原文件字节不动。
	updated, err := h.svc.Uninstall(ctx, app.UID, app.EntityVersion)
	if err != nil {
		t.Fatalf("uninstall imported app: %v", err)
	}
	if updated.Status != StatusUninstalled || updated.EntityVersion != app.EntityVersion+1 {
		t.Fatalf("uninstalled imported row = %s v%d, want Uninstalled v%d",
			updated.Status, updated.EntityVersion, app.EntityVersion+1)
	}
	if len(rt.calls) != 0 {
		t.Fatalf("uninstall drove engine legs for an imported app: %v", rt.calls)
	}
	if b, rerr := os.ReadFile(external); rerr != nil || string(b) != content {
		t.Fatalf("uninstall touched the user's compose file: %q (%v)", string(b), rerr)
	}
	// 审计如实登记:拆除腿 skipped(不假装证明缺席)。
	var completed *appsAuditTestEvent
	for _, e := range readAppsAuditEvents(t, h) {
		if e.Action == auditActionAppUninstall && e.Details["phase"] == "completed" {
			ev := e
			completed = &ev
		}
	}
	if completed == nil {
		t.Fatal("no completed app.uninstall audit event")
	}
	if completed.Details["teardown_state"] != "skipped" {
		t.Fatalf("teardown_state = %q, want the honest skipped", completed.Details["teardown_state"])
	}
	if completed.Details["data_preserved"] != "true" {
		t.Fatalf("data_preserved = %q, want true", completed.Details["data_preserved"])
	}
}

// TestUninstallImportedAppNeedsNoRuntime pins the zero-engine-effect shape:
// with no runtime wired at all (docker absent), unregistering an imported app
// still settles — there is no engine leg to run and none whose proof is
// owed. Generic apps keep the fail-closed nil-runtime refusal.
func TestUninstallImportedAppNeedsNoRuntime(t *testing.T) {
	ctx := context.Background()
	h := newHarness(t) // runtime stays nil
	external := filepath.Join(t.TempDir(), "stack.yml")
	writeFile(t, external, composeV1)
	h.svc.observer = okObserver(
		EngineContainer{ID: "aaaaaaaaaaaa", State: "running", Project: "stack", ComposePath: external},
	)
	app, err := h.svc.ImportRunning(ctx, importSpec("home-stack", external, "stack", "aaaaaaaaaaaa"))
	if err != nil {
		t.Fatalf("import: %v", err)
	}
	updated, err := h.svc.Uninstall(ctx, app.UID, app.EntityVersion)
	if err != nil {
		t.Fatalf("uninstall imported app without a runtime: %v", err)
	}
	if updated.Status != StatusUninstalled {
		t.Fatalf("row = %s, want Uninstalled", updated.Status)
	}
}

// TestDeleteDataRefusesUnregisterableVolumeNames pins the port defense: a
// read-back carrying names outside the engine grammar cannot be registered
// into bounded audit values — typed INTERNAL, record unsettled.
func TestDeleteDataRefusesUnregisterableVolumeNames(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	app := h.mustInstall("vault-app", composeV1)
	writeFile(t, filepath.Join(app.DataDir, "db.sqlite"), "rows")
	rt := h.installOkDownRuntime()
	if _, err := h.svc.Uninstall(ctx, app.UID, app.EntityVersion); err != nil {
		t.Fatalf("uninstall: %v", err)
	}
	rt.volumes = func(appID string) RuntimeReceipt {
		return RuntimeReceipt{Command: "volumes", AppID: appID, Known: true,
			Volumes: []string{"nas-ok-but-hostile\nname"}}
	}

	_, err := h.svc.DeleteData(ctx, app.UID, app.EntityVersion+1, true)
	wantCode(t, err, "INTERNAL")
	row, gerr := h.svc.GetApp(ctx, app.UID)
	if gerr != nil || !row.DataDestroyedAt.IsZero() {
		t.Fatalf("record settled on an unregisterable listing: %+v (%v)", row, gerr)
	}
	completed := dataDeleteCompletedEvent(t, h)
	if completed.Result != auditResultUncertain || completed.Details["residual_volumes"] != "unknown" {
		t.Fatalf("port-defense audit = %+v, want UNCERTAIN with the honest unknown", completed)
	}
}
