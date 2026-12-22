package apps

// takeover_test.go — 显式接管竖切钉测(naslo-q8s4p):门序(confirm →
// Active/Kind → If-Match → 未接管/锚前置 → 现场重验 → 现解析网络/姿态门
// → CAS)、接管事实落行与审计、生命周期解禁面(未接管拒/接管放行)、
// Uninstall 的可证拆除与 DeleteData 的原项目名卷读回。

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"naslo/internal/errs"
)

// takeOverFixture 导入一个运行实例并返回(应用、观察替身)。观察替身
// 保持可编程,供漂移臂逐测改写。
func takeOverFixture(t *testing.T, h *harness) (App, *fakeObserver) {
	t.Helper()
	external := filepath.Join(t.TempDir(), "tunnel.yaml")
	content := "services:\n  tunnel:\n    image: busybox\n"
	h.installExternalFile(t, external, content)
	obs := okObserver(
		EngineContainer{ID: "aaaaaaaaaaaa", Name: "tunnel-1", Image: "busybox",
			State: "running", Project: "tunnelproj", ComposePath: external},
	)
	h.svc.observer = obs
	app, err := h.svc.ImportRunning(context.Background(),
		importSpec("tunnel", external, "tunnelproj", "aaaaaaaaaaaa"))
	if err != nil {
		t.Fatalf("import: %v", err)
	}
	return app, obs
}

func TestTakeOverGateLadder(t *testing.T) {
	ctx := context.Background()
	cases := []struct {
		name     string
		prepare  func(t *testing.T, h *harness, app *App, obs *fakeObserver)
		call     func(t *testing.T, h *harness, app App) error
		wantCode errs.Code
	}{
		{
			name: "confirm boolean gate",
			call: func(t *testing.T, h *harness, app App) error {
				_, err := h.svc.TakeOver(ctx, app.UID, app.EntityVersion, false, false)
				return err
			},
			wantCode: errs.CodePreconditionRequired,
		},
		{
			name: "if-match anchor moved",
			call: func(t *testing.T, h *harness, app App) error {
				_, err := h.svc.TakeOver(ctx, app.UID, app.EntityVersion+5, true, false)
				return err
			},
			wantCode: errs.CodeVersionConflict,
		},
		{
			name: "nil observer is an honest absence",
			call: func(t *testing.T, h *harness, app App) error {
				h.svc.observer = nil
				_, err := h.svc.TakeOver(ctx, app.UID, app.EntityVersion, true, false)
				return err
			},
			wantCode: errs.CodeDependencyBlocked,
		},
		{
			name: "unprovable listing without error is a misbehaving adapter",
			call: func(t *testing.T, h *harness, app App) error {
				h.svc.observer = &fakeObserver{known: false}
				_, err := h.svc.TakeOver(ctx, app.UID, app.EntityVersion, true, false)
				return err
			},
			wantCode: errs.CodeInternal,
		},
		{
			name: "observer typed error passes through verbatim",
			call: func(t *testing.T, h *harness, app App) error {
				podman := errs.E(errs.CodeUnsupported, "the podman docker-emulation layer is unsupported")
				h.svc.observer = &fakeObserver{known: false, err: podman}
				_, err := h.svc.TakeOver(ctx, app.UID, app.EntityVersion, true, false)
				return err
			},
			wantCode: errs.CodeUnsupported,
		},
		{
			name: "project no longer running is drift",
			call: func(t *testing.T, h *harness, app App) error {
				h.svc.observer = okObserver() // 空清单:项目不在跑
				_, err := h.svc.TakeOver(ctx, app.UID, app.EntityVersion, true, false)
				return err
			},
			wantCode: errs.CodeDependencyBlocked,
		},
		{
			name: "declaration evidence drift",
			prepare: func(t *testing.T, h *harness, app *App, obs *fakeObserver) {
				obs.listing[0].ComposePath = "/elsewhere/tunnel.yaml"
			},
			call: func(t *testing.T, h *harness, app App) error {
				_, err := h.svc.TakeOver(ctx, app.UID, app.EntityVersion, true, false)
				return err
			},
			wantCode: errs.CodeDependencyBlocked,
		},
		{
			name: "multi-file declaration evidence",
			prepare: func(t *testing.T, h *harness, app *App, obs *fakeObserver) {
				obs.listing[0].MultiFileCompose = true
			},
			call: func(t *testing.T, h *harness, app App) error {
				_, err := h.svc.TakeOver(ctx, app.UID, app.EntityVersion, true, false)
				return err
			},
			wantCode: errs.CodeDependencyBlocked,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t)
			app, obs := takeOverFixture(t, h)
			if tc.prepare != nil {
				tc.prepare(t, h, &app, obs)
			}
			err := tc.call(t, h, app)
			if !errs.Is(err, tc.wantCode) {
				t.Fatalf("err = %v, want %s", err, tc.wantCode)
			}
			// 拒绝零效应:行保持未接管、版本不动。
			cur, err := h.svc.GetApp(ctx, app.UID)
			if err != nil {
				t.Fatal(err)
			}
			if cur.Management != "" || cur.EntityVersion != app.EntityVersion {
				t.Fatalf("refused takeover moved the row: management=%q v%d", cur.Management, cur.EntityVersion)
			}
			// 拒绝落 preflight DENIED 审计(拒绝有痕)。
			events := readAppsAuditEvents(t, h)
			last := events[len(events)-1]
			if last.Action != auditActionAppComposeTakeover || last.Result != auditResultDenied ||
				last.Details["phase"] != "preflight" {
				t.Fatalf("gate refusal audit = %+v, want a preflight DENIED app.compose.takeover", last)
			}
		})
	}
}

func TestTakeOverRefusesGenericAndLegacyRows(t *testing.T) {
	ctx := context.Background()
	h := newHarness(t)
	// Generic 行:接管是导入实例动词,Generic 的引擎身份本就是派生命名。
	g := h.mustInstall("media", "services:\n  web:\n    image: busybox\n")
	if _, err := h.svc.TakeOver(ctx, g.UID, g.EntityVersion, true, false); !errs.Is(err, errs.CodeNotImplemented) {
		t.Fatalf("generic takeover = %v, want NOT_IMPLEMENTED", err)
	}
	// 存量导入行(compose_project 锚升格前登记,直插为空):没有锚就没有
	// 寻址词,typed 拒绝要求重新发现+重新导入。
	seedAppRow(t, h.db, "app-legacy", "legacy-import", KindExternalCompose, StatusActive)
	if _, err := h.svc.TakeOver(ctx, "app-legacy", 1, true, false); !errs.Is(err, errs.CodeDependencyBlocked) {
		t.Fatalf("legacy row takeover = %v, want DEPENDENCY_BLOCKED", err)
	}
	// Official 已在 loadActiveApp 拒绝(通用路径),词面防御同源。
	seedAppRow(t, h.db, "app-official", "official-one", KindOfficial, StatusActive)
	if _, err := h.svc.TakeOver(ctx, "app-official", 1, true, false); !errs.Is(err, errs.CodeNotImplemented) {
		t.Fatalf("official takeover = %v, want NOT_IMPLEMENTED", err)
	}
}

func TestTakeOverReAdmissionGatesOnTheFreshFile(t *testing.T) {
	ctx := context.Background()
	h := newHarness(t)
	external := filepath.Join(t.TempDir(), "tunnel.yaml")
	h.installExternalFile(t, external, "services:\n  tunnel:\n    image: busybox\n")
	h.svc.observer = okObserver(
		EngineContainer{ID: "aaaaaaaaaaaa", State: "running", Project: "tunnelproj", ComposePath: external},
	)
	app, err := h.svc.ImportRunning(ctx, importSpec("tunnel", external, "tunnelproj", "aaaaaaaaaaaa"))
	if err != nil {
		t.Fatal(err)
	}

	// 姿态门:文件被外部改成 privileged 后,权威动作前的现解析 typed 拒绝。
	h.installExternalFile(t, external,
		"services:\n  tunnel:\n    image: busybox\n    privileged: true\n")
	if _, err := h.svc.TakeOver(ctx, app.UID, app.EntityVersion, true, false); !errs.Is(err, errs.CodePreconditionRequired) {
		t.Fatalf("privileged declaration = %v, want PRECONDITION_REQUIRED", err)
	}
	// 显式豁免开关放行,接受清单落审计(41uf1 同形状)。
	updated, err := h.svc.TakeOver(ctx, app.UID, app.EntityVersion, true, true)
	if err != nil {
		t.Fatalf("takeover with accepted deviations: %v", err)
	}
	if updated.Management != ManagementTakenOver || updated.EntityVersion != app.EntityVersion+1 {
		t.Fatalf("taken-over row = %+v, want management TakenOver v%d", updated, app.EntityVersion+1)
	}
	events := readAppsAuditEvents(t, h)
	var completed map[string]string
	for _, e := range events {
		if e.Action == auditActionAppComposeTakeover && e.Result == auditResultOK && e.Details["phase"] == "completed" {
			completed = e.Details
		}
	}
	if completed == nil {
		t.Fatalf("no completed takeover audit in %+v", events)
	}
	if completed["project"] != "tunnelproj" || completed["compose_path"] != external {
		t.Fatalf("takeover audit anchors = %+v, want the recorded project/compose_path", completed)
	}
	if completed["declaration_digest"] == "" {
		t.Fatalf("takeover audit = %+v, want the declaration digest", completed)
	}
	if !strings.Contains(completed["security_deviations"], "tunnel:privileged") {
		t.Fatalf("takeover audit = %+v, want the accepted deviations list", completed)
	}

	// 跨边界网络门:干净声明先导入,文件随后被外部改成 external 网络引用
	// (跨边界声明在导入准入即拒,接管门防的是「导入后被外部改动」——
	// 漂移检测是异步呈现面,权威动作前的现解析是同步门)。
	edge := filepath.Join(t.TempDir(), "edge.yaml")
	h.installExternalFile(t, edge, "services:\n  tunnel:\n    image: busybox\n")
	h.svc.observer = okObserver(
		EngineContainer{ID: "bbbbbbbbbbbb", State: "running", Project: "edgeproj", ComposePath: edge},
	)
	app2, err := h.svc.ImportRunning(ctx, importSpec("tunnel2", edge, "edgeproj", "bbbbbbbbbbbb"))
	if err != nil {
		t.Fatalf("import clean declaration: %v", err)
	}
	h.installExternalFile(t, edge,
		"services:\n  tunnel:\n    image: busybox\n    networks:\n      - edge\nnetworks:\n  edge:\n    external: true")
	if _, err := h.svc.TakeOver(ctx, app2.UID, app2.EntityVersion, true, true); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("cross-boundary declaration = %v, want SCHEMA_INVALID", err)
	}
	cur, err := h.svc.GetApp(ctx, app2.UID)
	if err != nil {
		t.Fatal(err)
	}
	if cur.Management != "" {
		t.Fatalf("refused takeover moved management: %+v", cur)
	}
}

func TestTakeOverAlreadyTakenOverIsDeterministic(t *testing.T) {
	ctx := context.Background()
	h := newHarness(t)
	app, _ := takeOverFixture(t, h)
	if _, err := h.svc.TakeOver(ctx, app.UID, app.EntityVersion, true, false); err != nil {
		t.Fatalf("first takeover: %v", err)
	}
	if _, err := h.svc.TakeOver(ctx, app.UID, app.EntityVersion+1, true, false); !errs.Is(err, errs.CodeDependencyBlocked) {
		t.Fatalf("second takeover = %v, want DEPENDENCY_BLOCKED (not a repeatable grant)", err)
	}
}

// TestTakeOverUnlocksLifecycleVerbs 钉解禁面:未接管实例五动词维持导入
// 拒绝(naslo-yqg5 语义),接管后同一组动词经引擎缝按原项目名驱动。
func TestTakeOverUnlocksLifecycleVerbs(t *testing.T) {
	ctx := context.Background()
	h := newHarness(t)
	app, _ := takeOverFixture(t, h)
	rt := h.installOkDownRuntime()

	// 未接管:typed NOT_IMPLEMENTED,零引擎腿。
	if _, err := h.svc.Start(ctx, app.UID); !errs.Is(err, errs.CodeNotImplemented) {
		t.Fatalf("pre-takeover start = %v, want NOT_IMPLEMENTED", err)
	}
	if len(rt.calls) != 0 {
		t.Fatalf("pre-takeover start reached the engine: %v", rt.calls)
	}

	// 接管:行事实升格,五动词放行且驱动引擎缝。
	if _, err := h.svc.TakeOver(ctx, app.UID, app.EntityVersion, true, false); err != nil {
		t.Fatalf("takeover: %v", err)
	}
	if _, err := h.svc.Start(ctx, app.UID); err != nil {
		t.Fatalf("post-takeover start: %v", err)
	}
	if _, err := h.svc.Stop(ctx, app.UID); err != nil {
		t.Fatalf("post-takeover stop: %v", err)
	}
	if _, err := h.svc.ObserveRuntime(ctx, app.UID); err != nil {
		t.Fatalf("post-takeover observe: %v", err)
	}
	if _, err := h.svc.AppLogs(ctx, app.UID, "", 100); err != nil {
		t.Fatalf("post-takeover logs: %v", err)
	}
	for _, want := range []string{"up:" + app.UID, "down:" + app.UID, "ps:" + app.UID, "logs:" + app.UID + "::100"} {
		found := false
		for _, c := range rt.calls {
			if c == want {
				found = true
			}
		}
		if !found {
			t.Fatalf("engine seam missing %q in %v", want, rt.calls)
		}
	}
	// 接管后停机照常可逆,记录零状态词(运行是观察事实,§7)。
	cur, err := h.svc.GetApp(ctx, app.UID)
	if err != nil {
		t.Fatal(err)
	}
	if cur.Status != StatusActive || cur.Management != ManagementTakenOver {
		t.Fatalf("row after verbs = %+v, want Active + TakenOver (no desired-state word exists)", cur)
	}
}

// TestTakenOverUninstallProvesTeardown 钉 Uninstall 解禁面:已接管实例的
// 拆除腿在真实引擎缝上跑,teardown_state 落真实读回(不是 skipped)。
func TestTakenOverUninstallProvesTeardown(t *testing.T) {
	ctx := context.Background()
	h := newHarness(t)
	app, _ := takeOverFixture(t, h)
	rt := h.installOkDownRuntime()
	if _, err := h.svc.TakeOver(ctx, app.UID, app.EntityVersion, true, false); err != nil {
		t.Fatalf("takeover: %v", err)
	}
	rt.calls = nil
	updated, err := h.svc.Uninstall(ctx, app.UID, app.EntityVersion+1)
	if err != nil {
		t.Fatalf("uninstall: %v", err)
	}
	if updated.Status != StatusUninstalled {
		t.Fatalf("uninstalled row = %s, want Uninstalled", updated.Status)
	}
	found := false
	for _, c := range rt.calls {
		if c == "down:"+app.UID {
			found = true
		}
	}
	if !found {
		t.Fatalf("taken-over uninstall skipped the engine teardown: %v", rt.calls)
	}
	events := readAppsAuditEvents(t, h)
	var completed map[string]string
	for _, e := range events {
		if e.Action == auditActionAppUninstall && e.Result == auditResultOK && e.Details["phase"] == "completed" {
			completed = e.Details
		}
	}
	if completed == nil {
		t.Fatalf("no completed uninstall audit in %+v", events)
	}
	if completed["teardown_state"] == "skipped" {
		t.Fatalf("taken-over uninstall audit = %+v, teardown_state must be the proven read-back", completed)
	}
}

// TestDeleteDataTakenOverReadsVolumesByRecordedProject 钉 DeleteData 残余
// 卷腿:已接管实例(导入登记从不携带 data_dir)的销毁范围为空、结算读回
// 走接管时的原项目名(卷清单如实进应答与审计);未接管实例维持现状
// NOT_FOUND。
func TestDeleteDataTakenOverReadsVolumesByRecordedProject(t *testing.T) {
	ctx := context.Background()
	h := newHarness(t)
	app, _ := takeOverFixture(t, h)
	rt := h.installOkDownRuntime()
	if _, err := h.svc.Uninstall(ctx, app.UID, app.EntityVersion); err != nil {
		t.Fatalf("un-taken-over uninstall (zero engine legs): %v", err)
	}
	// 未接管 + 无 data_dir:维持现状 NOT_FOUND。
	if _, err := h.svc.DeleteData(ctx, app.UID, app.EntityVersion+1, true); !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("un-taken-over delete data = %v, want NOT_FOUND", err)
	}

	// 接管(在 Uninstalled 行上接管被 Active 门拒绝——先走一遍接管→卸载
	// 的产品次序:重新导入一个接管后再卸载的实例)。
	external := filepath.Join(t.TempDir(), "stack.yaml")
	h.installExternalFile(t, external, "services:\n  stack:\n    image: busybox\n")
	h.svc.observer = okObserver(
		EngineContainer{ID: "cccccccccccc", State: "running", Project: "userstack", ComposePath: external},
	)
	taken, err := h.svc.ImportRunning(ctx, importSpec("stack", external, "userstack", "cccccccccccc"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.svc.TakeOver(ctx, taken.UID, taken.EntityVersion, true, false); err != nil {
		t.Fatalf("takeover: %v", err)
	}
	if _, err := h.svc.Uninstall(ctx, taken.UID, taken.EntityVersion+1); err != nil {
		t.Fatalf("taken-over uninstall: %v", err)
	}
	rt.calls = nil
	rt.volumes = func(appID string) RuntimeReceipt {
		// 引擎读回的行序已由 provider 解析面排序(采证:行序不保证)——
		// 替身按同一契约给有序清单。
		r := okReceipt("volumes", appID)
		r.Volumes = []string{"userstack_db", "userstack_media"}
		return r
	}
	res, err := h.svc.DeleteData(ctx, taken.UID, taken.EntityVersion+2, true)
	if err != nil {
		t.Fatalf("taken-over delete data: %v", err)
	}
	if len(res.ResidualVolumes) != 2 || res.ResidualVolumes[0] != "userstack_db" || res.ResidualVolumes[1] != "userstack_media" {
		t.Fatalf("residual volumes = %v, want the engine listing verbatim", res.ResidualVolumes)
	}
	found := false
	for _, c := range rt.calls {
		if c == "volumes:"+taken.UID {
			found = true
		}
	}
	if !found {
		t.Fatalf("settlement read-back never ran: %v", rt.calls)
	}
	cur, err := h.svc.GetApp(ctx, taken.UID)
	if err != nil {
		t.Fatal(err)
	}
	if cur.DataDestroyedAt.IsZero() {
		t.Fatalf("data_destroyed_at not settled: %+v", cur)
	}
	events := readAppsAuditEvents(t, h)
	var completed map[string]string
	for _, e := range events {
		if e.Action == auditActionAppDataDelete && e.Result == auditResultOK && e.Details["phase"] == "completed" {
			completed = e.Details
		}
	}
	if completed == nil {
		t.Fatalf("no completed data-delete audit in %+v", events)
	}
	if completed["data_absent"] != "false" || completed["residual_volume_count"] != "2" {
		t.Fatalf("settlement audit = %+v, want honest residue registration", completed)
	}
}
