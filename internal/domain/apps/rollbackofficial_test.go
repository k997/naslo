package apps

// rollbackofficial_test.go — 操作员回退入口(naslo-1m6iy)的域竖切钉测:
// parked(prepared,pre-start-rollback)journal 的真实回退链(观察裁决 →
// 已证备份声明还原 → 读回盘面旧代际 → journal 结算 failed + rollback
// observed)、确认布尔门、资格词校验矩阵的拒绝臂(词逐字进 details)、
// 终态后再入拒绝。真实控制库 + 真实临时布局根(harness 同款),不碰真
// docker——引擎腿由 fakeRuntime 逐腿编排。

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"naslo/integrations/jellyfin"
	"naslo/internal/errs"
	"naslo/internal/sqlite"
	"naslo/internal/sqlite/opdb"
)

// latestJournal 按 app 读最新 journal 行(终态行不再出现在活跃查询里;
// 断言持久化形状用)。
func latestJournal(t *testing.T, h *harness, uid string) (UpgradeJournal, error) {
	t.Helper()
	var row opdb.AppUpgradeJournal
	err := h.db.Read(context.Background(), func(q sqlite.Querier) error {
		var rerr error
		row, rerr = opdb.New(sqlite.ReadOnly{Querier: q}).GetLatestUpgradeJournalByApp(context.Background(), uid)
		return rerr
	})
	if err != nil {
		return UpgradeJournal{}, err
	}
	return journalFromRow(row)
}

// parkPrepared 升级一个 jellyfin 应用并让拉取腿不可观察,得到 parked
// (prepared, uncertain, pre-start-rollback)journal 与新代际盘面(已证
// 备份目录在场)。回退链测试的公共前缀。
func parkPrepared(t *testing.T, h *harness, port int) (App, *fakeRuntime) {
	t.Helper()
	ctx := context.Background()
	media := filepath.Join(t.TempDir(), "media")
	if err := os.MkdirAll(media, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	rt := h.installOkDownRuntime()
	app := h.mustInstallJellyfin("Jellyfin", port, "1000:1000",
		jellyfin.MediaMount{SharedFolderID: "sf_movies", HostPath: media})
	plantGeneration(t, h, app.UID, "12.0")
	rt.pull = func(string) RuntimeReceipt { return unknownReceipt("pull", app.UID) }
	_, _, err := h.svc.UpgradeJellyfin(ctx, app.UID, app.EntityVersion,
		JellyfinUpgradeSpec{HostPort: port + 1, User: "1000:1000",
			MediaMounts:               []jellyfin.MediaMount{{SharedFolderID: "sf_movies", HostPath: media}},
			AcceptNoRollbackGuarantee: true})
	if err == nil || !errs.Is(err, errs.CodeOperationUncertain) {
		t.Fatalf("pull-unobservable upgrade = %v, want OPERATION_UNCERTAIN (parked)", err)
	}
	// 盘面是新代际(place 效果已落盘);备份目录在场(恢复的对账材料)。
	onDisk, gerr := declarationGeneration(filepath.Join(h.composeRoot, app.UID, composeFileName))
	if gerr != nil || onDisk != jellyfin.TargetVersion() {
		t.Fatalf("on-disk generation = %q err=%v, want the placed %q", onDisk, gerr, jellyfin.TargetVersion())
	}
	entries, err := filepath.Glob(filepath.Join(h.composeRoot, app.UID, "upgrade-backup-*"))
	if err != nil || len(entries) != 1 {
		t.Fatalf("backup entries = %v err=%v, want exactly 1", entries, err)
	}
	return app, rt
}

// TestRollbackOfficialParkedPreStartRollback 钉真实回退链:parked 的
// pre-start-rollback journal 经回退动词把旧代际声明还原回盘面(读回),
// journal 结算 failed + rollback observed + 资格词归 none;终态后再入
// typed NOT_FOUND。
func TestRollbackOfficialParkedPreStartRollback(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	app, _ := parkPrepared(t, h, 18271)

	// 确认门:false 是 typed 428,零效果(journal 仍 parked)。
	if _, err := h.svc.RollbackOfficial(ctx, app.UID, false); err == nil ||
		!errs.Is(err, errs.CodePreconditionRequired) {
		t.Fatalf("rollback without confirmation = %v, want PRECONDITION_REQUIRED", err)
	}

	j, err := h.svc.RollbackOfficial(ctx, app.UID, true)
	if err != nil {
		t.Fatalf("rollback: %v", err)
	}
	// 结算形状:升级整体 failed(被回退),资格词归 none,证据链携带
	// rollback observed 与备份目录指针。
	if !j.Settled() || j.SettledOutcome != OutcomeFailed || j.RecoveryEligibility != RecoveryNone {
		t.Fatalf("settled journal = (%s,%s,%s), want (failed,none) terminal",
			j.Phase, j.SettledOutcome, j.RecoveryEligibility)
	}
	if !strings.Contains(j.Evidence, "rollback observed") ||
		!strings.Contains(j.Evidence, "declarations restored from the proven backup") {
		t.Fatalf("rollback evidence missing: %q", j.Evidence)
	}
	if j.Phase != PhasePrepared {
		t.Fatalf("phase = %s, want prepared (last completed phase is the world fact)", j.Phase)
	}
	// 写后必观察:盘面声明回到旧代际。
	onDisk, gerr := declarationGeneration(filepath.Join(h.composeRoot, app.UID, composeFileName))
	if gerr != nil || onDisk != "12.0" {
		t.Fatalf("on-disk generation = %q err=%v, want 12.0 restored", onDisk, gerr)
	}
	// 行确实落库为终态(结算持久化的读回;终态行不再出现在活跃查询里,
	// 按最新行读)。
	stored, rerr := latestJournal(t, h, app.UID)
	if rerr != nil {
		t.Fatalf("read journal: %v", rerr)
	}
	if stored.ID != j.ID || !stored.Settled() || stored.SettledOutcome != OutcomeFailed {
		t.Fatalf("stored journal = %+v, want the settled failed row", stored)
	}
	if !strings.Contains(stored.Evidence, "rollback observed") {
		t.Fatalf("stored evidence = %q, want the rollback line persisted", stored.Evidence)
	}
	// 终态后再入:NOT_FOUND(没有可回退之物)。
	if _, err := h.svc.RollbackOfficial(ctx, app.UID, true); err == nil ||
		!errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("rollback on a settled journal = %v, want NOT_FOUND", err)
	}
}

// TestRollbackOfficialRefusesIneligibleJournals 钉资格词校验矩阵的拒绝臂:
// manual-recovery-required 与 restore-required 都 typed DEPENDENCY_BLOCKED
// 且 details 逐字携带当前资格词,journal 行保持 parked(不结算、不硬造)。
func TestRollbackOfficialRefusesIneligibleJournals(t *testing.T) {
	ctx := context.Background()

	// manual-recovery-required:start 腿不可观察、且观察看到新代际已在服务
	// → parked manual——新容器已起,数据迁移可能已发生,永不开放自动回退。
	h := newHarness(t)
	media := filepath.Join(t.TempDir(), "media")
	if err := os.MkdirAll(media, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	rt := h.installOkDownRuntime()
	app := h.mustInstallJellyfin("Jellyfin", 18273, "1000:1000",
		jellyfin.MediaMount{SharedFolderID: "sf_movies", HostPath: media})
	plantGeneration(t, h, app.UID, "12.0")
	rt.up = func(string) RuntimeReceipt { return unknownReceipt("up", app.UID) }
	if _, _, err := h.svc.UpgradeJellyfin(ctx, app.UID, app.EntityVersion,
		JellyfinUpgradeSpec{HostPort: 18274, User: "1000:1000",
			MediaMounts:               []jellyfin.MediaMount{{SharedFolderID: "sf_movies", HostPath: media}},
			AcceptNoRollbackGuarantee: true}); err == nil || !errs.Is(err, errs.CodeOperationUncertain) {
		t.Fatalf("start-unobservable upgrade = %v, want parked", err)
	}
	rt.ps = func(string) RuntimeReceipt {
		return okReceipt("ps", app.UID, ServiceState{
			Service: "jellyfin", Container: "nas-" + app.UID + "-jellyfin-1",
			Image: jellyfin.Image, State: "running",
		})
	}
	_, err := h.svc.RollbackOfficial(ctx, app.UID, true)
	if err == nil || !errs.Is(err, errs.CodeDependencyBlocked) {
		t.Fatalf("manual-eligible rollback = %v, want DEPENDENCY_BLOCKED", err)
	}
	if !strings.Contains(err.Error(), "manual-recovery-required") ||
		!strings.Contains(err.Error(), "no-data-downgrade") {
		t.Fatalf("manual refusal = %v, want the eligibility word and the ruling verbatim", err)
	}
	// journal 保持 parked(拒绝不结算;资格词已随观察刷新)。
	stored, rerr := latestJournal(t, h, app.UID)
	if rerr != nil {
		t.Fatalf("read journal: %v", rerr)
	}
	if !stored.Parked() || stored.RecoveryEligibility != RecoveryManualRecoveryRequired {
		t.Fatalf("journal after refusal = (%s,%s), want parked manual", stored.SettledOutcome, stored.RecoveryEligibility)
	}

	// restore-required:停旧确证成功(相位停在 stopped)、起新不可观察、
	// 观察看到无任何服务 → 资格刷新为 restore-required——恢复需要旧镜像
	// 重启腿,本入口不服务该腿,拒绝词如实说明。
	h2 := newHarness(t)
	media2 := filepath.Join(t.TempDir(), "media")
	if err := os.MkdirAll(media2, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	rt2 := h2.installOkDownRuntime()
	app2 := h2.mustInstallJellyfin("Jellyfin", 18275, "1000:1000",
		jellyfin.MediaMount{SharedFolderID: "sf_movies", HostPath: media2})
	plantGeneration(t, h2, app2.UID, "12.0")
	rt2.up = func(string) RuntimeReceipt { return unknownReceipt("up", app2.UID) }
	if _, _, err := h2.svc.UpgradeJellyfin(ctx, app2.UID, app2.EntityVersion,
		JellyfinUpgradeSpec{HostPort: 18276, User: "1000:1000",
			MediaMounts:               []jellyfin.MediaMount{{SharedFolderID: "sf_movies", HostPath: media2}},
			AcceptNoRollbackGuarantee: true}); err == nil || !errs.Is(err, errs.CodeOperationUncertain) {
		t.Fatalf("start-unobservable upgrade = %v, want parked", err)
	}
	_, err = h2.svc.RollbackOfficial(ctx, app2.UID, true)
	if err == nil || !errs.Is(err, errs.CodeDependencyBlocked) {
		t.Fatalf("restore-required rollback = %v, want DEPENDENCY_BLOCKED", err)
	}
	if !strings.Contains(err.Error(), "restore-required") ||
		!strings.Contains(err.Error(), "dispose per the journal evidence") {
		t.Fatalf("restore-required refusal = %v, want the eligibility word and the offline pointer verbatim", err)
	}
	stored2, rerr := NewUpgradeTransaction(h2.db, app2.UID, UpgradeEffectLegs{}).openJournal(ctx)
	if rerr != nil {
		t.Fatalf("open journal: %v", rerr)
	}
	if !stored2.Parked() || stored2.RecoveryEligibility != RecoveryRestoreRequired {
		t.Fatalf("journal after refusal = (%s,%s), want parked restore-required",
			stored2.SettledOutcome, stored2.RecoveryEligibility)
	}
}

// TestRollbackOfficialRefusesWorldDrift 钉观察裁决的漂移臂:parked 的
// prepared journal 在回退时观察发现新代际已在服务(世界漂移)——刷新后
// 资格词是 manual,typed 拒绝,不把漂移后的世界当成可回退。
func TestRollbackOfficialRefusesWorldDrift(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	app, rt := parkPrepared(t, h, 18277)
	rt.ps = func(string) RuntimeReceipt {
		return okReceipt("ps", app.UID, ServiceState{
			Service: "jellyfin", Container: "nas-" + app.UID + "-jellyfin-1",
			Image: jellyfin.Image, State: "running",
		})
	}
	_, err := h.svc.RollbackOfficial(ctx, app.UID, true)
	if err == nil || !errs.Is(err, errs.CodeDependencyBlocked) {
		t.Fatalf("drifted-world rollback = %v, want DEPENDENCY_BLOCKED", err)
	}
	if !strings.Contains(err.Error(), "manual-recovery-required") {
		t.Fatalf("drift refusal = %v, want the refreshed eligibility word verbatim", err)
	}
	// 盘面未被本次拒绝改动(仍是新代际;还原从未发生)。
	onDisk, gerr := declarationGeneration(filepath.Join(h.composeRoot, app.UID, composeFileName))
	if gerr != nil || onDisk != jellyfin.TargetVersion() {
		t.Fatalf("on-disk generation = %q err=%v, want the placed %q untouched", onDisk, gerr, jellyfin.TargetVersion())
	}
}

// TestRollbackOfficialRefusesNonOfficial 钉应用门:Generic 应用是调用方拿
// 错动词类(SCHEMA_INVALID),不存在的应用 NOT_FOUND。
func TestRollbackOfficialRefusesNonOfficial(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	generic := h.mustInstall("Files", "services:\n  files:\n    image: files:1\n")
	if _, err := h.svc.RollbackOfficial(ctx, generic.UID, true); err == nil ||
		!errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("generic rollback = %v, want SCHEMA_INVALID", err)
	}
	if _, err := h.svc.RollbackOfficial(ctx, "app-missing", true); err == nil ||
		!errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("missing rollback = %v, want NOT_FOUND", err)
	}
}

// TestRollbackOfficialSettledByObservation 钉观察裁决把 journal 结算为
// succeeded 的世界(verified park + 新代际在服务):回退以 VERSION_CONFLICT
// 拒绝——没有可回退之物,先于资格词判定。
func TestRollbackOfficialSettledByObservation(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	app, rt := parkPrepared(t, h, 18278)
	// 把 parked 行移植到「verified 之后、settle 之前」的崩溃形态,再让
	// 观察看到新代际在服务:Recover 结算 succeeded。
	probe := NewUpgradeTransaction(h.db, app.UID, UpgradeEffectLegs{})
	row, rerr := probe.openJournal(ctx)
	if rerr != nil {
		t.Fatalf("open journal: %v", rerr)
	}
	plantRow(t, probe, row.ID, PhaseVerified, "verify-new",
		"contract verified; process died before settle", "", RecoveryNone)
	rt.ps = func(string) RuntimeReceipt {
		return okReceipt("ps", app.UID, ServiceState{
			Service: "jellyfin", Container: "nas-" + app.UID + "-jellyfin-1",
			Image: jellyfin.Image, State: "running",
		})
	}
	_, err := h.svc.RollbackOfficial(ctx, app.UID, true)
	if err == nil || !errs.Is(err, errs.CodeVersionConflict) {
		t.Fatalf("observed-settled rollback = %v, want VERSION_CONFLICT", err)
	}
	if !strings.Contains(err.Error(), "settled by observation") {
		t.Fatalf("refusal = %v, want the observed-settlement word", err)
	}
}
