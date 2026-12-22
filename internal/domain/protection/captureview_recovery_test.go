package protection

// captureview_recovery_test.go — 临时快照视图的进程死亡回收钉测
// (naslo-vk0m,P2:进程被杀时临时快照视图泄漏且不可回收)。
//
// 缺陷形状:CreateSnapshot 成功后视图名只在进程内存里,捕获期间 SIGKILL
// 时运行行回到 queued 续跑会另铸新视图,旧视图名无人知晓、永久残留——
// §8.1「任何退出路径都过释放腿」在崩溃路径不成立。
//
// 死亡模拟机制(确定性,不靠时序):
//
//	世界 A:捕获动词阻塞闸停住运行(视图已铸、运行在途);
//	db.Backup 把此刻的持久状态整页拷贝(死亡瞬间的控制库);
//	世界 B:从拷贝重启(Reconcile 重排 running 行→handler 续跑),引擎侧
//	携带同一残留视图(后端状态跨"进程"存活)。
//
// 断言:重启清点发现并释放残留视图(重列零残留),且留痕。

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"naslo/internal/operation"
	"naslo/internal/sqlite"
	"naslo/internal/testutil"
)

// newViewFixtureAt is newViewFixture over an ALREADY-OPEN control database
// (the restart half of the death simulation: world B reopens the durable
// state, it does not clone a fresh baseline).
func newViewFixtureAt(t *testing.T, db *sqlite.DB, engine Engine, snapEngine SnapshotEngine, resolver CaptureViewResolver) *fixture {
	t.Helper()
	svc, err := NewService(db, engine, Config{PollInterval: time.Hour})
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	if err := svc.EnableSnapshots(snapEngine); err != nil {
		t.Fatalf("EnableSnapshots: %v", err)
	}
	if err := svc.EnableCaptureViews(resolver); err != nil {
		t.Fatalf("EnableCaptureViews: %v", err)
	}
	runner := operation.NewRunner(db, nil)
	if err := svc.RegisterKinds(runner); err != nil {
		t.Fatalf("RegisterKinds: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	if err := runner.Start(ctx); err != nil {
		cancel()
		t.Fatalf("runner.Start: %v", err)
	}
	f := &fixture{t: t, db: db, runner: runner, engine: engine.(*fakeEngine), svc: svc, cancel: cancel}
	t.Cleanup(func() {
		runner.Stop(context.Background())
		cancel()
	})
	return f
}

// mustViewLease loads one lease row by uid, failing the test on mechanism
// errors (found=false is the caller's assertion material).
func mustViewLease(t *testing.T, f *fixture, uid string) (ViewLease, bool) {
	t.Helper()
	lease, found, err := GetViewLease(t.Context(), f.db, uid)
	if err != nil {
		t.Fatalf("GetViewLease: %v", err)
	}
	return lease, found
}

// waitEngineSnapshot polls the fake snapshot engine until one space carries
// exactly one snapshot (the parked run's acquired view).
func waitEngineSnapshot(t *testing.T, snap *fakeSnapshotEngine, space string) string {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		entries, err := snap.ListSnapshots(t.Context(), space)
		if err != nil {
			t.Fatalf("ListSnapshots: %v", err)
		}
		if len(entries) == 1 {
			return entries[0].Name
		}
		if len(entries) > 1 {
			t.Fatalf("space %s carries %d snapshots, want exactly the one view", space, len(entries))
		}
		time.Sleep(2 * time.Millisecond)
	}
	t.Fatalf("no view snapshot ever appeared on space %s", space)
	return ""
}

// TestCaptureViewProcessDeathResidualRecovered: 模拟「创建后、捕获中」进程
// 死亡——重启(重排续跑)后,遗留视图必须被发现并回收(重列零残留),
// 不允许旧视图名随进程消亡而永久泄漏。
func TestCaptureViewProcessDeathResidualRecovered(t *testing.T) {
	// 世界 A:已知路径的控制库 + 阻塞的捕获动词。
	dirA := t.TempDir()
	dbA := testutil.OpenControlCloneAt(t, filepath.Join(dirA, "control.db"))
	engA := newFakeEngine()
	block := make(chan struct{})
	engA.captureBlock = block
	snapA := newFakeSnapshotEngine()
	snapA.createSeq = 100 // 视图名 snap-101:与世界 B 续跑新铸的 snap-00x 不撞名
	fA := newViewFixtureAt(t, dbA, engA, snapA, fakeViewResolver{prefix: "/srv/data", space: "sp-view-1", root: "/mnt/viewroot"})
	task := fA.createTaskAt("/srv/data")

	op, _ := fA.admitManual(task)
	residual := waitEngineSnapshot(t, snapA, "sp-view-1")

	// 死亡瞬间:持久状态整页拷贝(在线 Backup API,活 WAL 库上唯一安全
	// 的拷贝形状)。世界 A 此后被丢弃(测试清理时 runner.Stop 取消运行
	// ctx,阻塞的 handler 走取消退出,其写入只落在被丢弃的库上)。
	pathB := filepath.Join(t.TempDir(), "control.db")
	if err := dbA.Backup(t.Context(), pathB); err != nil {
		t.Fatalf("backup the durable state at death: %v", err)
	}

	// 世界 B:同一持久状态重启;引擎是新进程对象,后端仍带着残留视图。
	dbB := testutil.ReopenControlDB(t, pathB)
	engB := newFakeEngine()
	snapB := newFakeSnapshotEngine()
	snapB.seedSnapshot("sp-view-1", residual, nil)
	fB := newViewFixtureAt(t, dbB, engB, snapB, fakeViewResolver{prefix: "/srv/data", space: "sp-view-1", root: "/mnt/viewroot"})

	// 重启清点:runner.Start 的 Reconcile 把 running 行重排,handler 续跑。
	done := fB.waitTerminal(op.ID)
	if done.State != operation.StateSucceeded {
		t.Fatalf("restarted run landed %s (%s), want succeeded", done.State, done.ErrorMessage)
	}
	// THE pin: the residual view was discovered and recovered — the space
	// lists ZERO snapshots after the restarted run settled (the run's own new
	// view is released by the in-run release leg; the residual by recovery).
	entries, err := snapB.ListSnapshots(t.Context(), "sp-view-1")
	if err != nil || len(entries) != 0 {
		t.Fatalf("process death leaked the temp view snapshot %q: list = %+v, err = %v", residual, entries, err)
	}
	// 留痕:残留视图的租约行落 RELEASED(带结算时刻);续跑新视图的租约
	// 同样闭合。释放顺序 = 先回收残留,再走本运行的释放腿。
	residualLease, found := mustViewLease(t, fB, viewLeaseUIDFor(op.ID, residual))
	if !found {
		t.Fatalf("no lease row for the residual view %s", residual)
	}
	if residualLease.State != ViewLeaseReleased || residualLease.SettledAt == "" || residualLease.OutcomeNote != "" {
		t.Fatalf("residual lease = %+v, want RELEASED with a settle trace", residualLease)
	}
	newName := fB.engine.captureSourceLog()[0]
	if name := filepath.Base(newName); name == residual {
		t.Fatalf("the restarted run re-used the residual view name %s", residual)
	}
	newLease, found := mustViewLease(t, fB, viewLeaseUIDFor(op.ID, filepath.Base(newName)))
	if !found || newLease.State != ViewLeaseReleased {
		t.Fatalf("new view lease = %+v (found=%v), want RELEASED", newLease, found)
	}
	if log := snapB.releaseLogSnapshot(); len(log) != 2 || log[0] != residual || log[1] != filepath.Base(newName) {
		t.Fatalf("release order = %v, want [residual %s, new view]", log, residual)
	}
	// 幂等:再扫一轮 OPEN 租约——零行零调用,已结算行不再动。
	n, err := fB.svc.RecoverResidualViewLeases(t.Context())
	if err != nil || n != 0 {
		t.Fatalf("second boot sweep = (%d, %v), want (0, nil)", n, err)
	}
}

// TestCaptureViewLeasePrecedesCapture: 恢复证据先于捕获——捕获动词停在
// 半途时,OPEN 租约行已经可观察(创建成功到落证据之间没有捕获窗口)。
func TestCaptureViewLeasePrecedesCapture(t *testing.T) {
	eng := newFakeEngine()
	block := make(chan struct{})
	eng.captureBlock = block
	entered := make(chan struct{})
	eng.captureEntered = entered
	snap := newFakeSnapshotEngine()
	f := newViewFixture(t, eng, snap, fakeViewResolver{prefix: "/srv/data", space: "sp-view-1", root: "/mnt/viewroot"})
	task := f.createTaskAt("/srv/data")

	op, runKey := f.admitManual(task)
	name := waitEngineSnapshot(t, snap, "sp-view-1")
	// The ordering anchor is the ENTERED capture: the handler writes the
	// lease before calling Capture, so a capture parked at the gate proves
	// the evidence write already returned. (captureSourceLog appends only
	// AFTER the gate — it can never anchor a parked capture; the entry
	// signal closes exactly when the handler reaches the gate.)
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		t.Fatalf("the capture never reached the gate (view %s)", name)
	}

	// The capture is parked MID-FLIGHT and the lease row is already durable:
	// the crash window between creation and evidence is closed.
	lease, found := mustViewLease(t, f, viewLeaseUIDFor(op.ID, name))
	if !found {
		t.Fatalf("no OPEN lease row while the capture is in flight (evidence lags the creation)")
	}
	if lease.State != ViewLeaseOpen || lease.SettledAt != "" || lease.RunKey != runKey ||
		lease.SpaceUID != "sp-view-1" || lease.SnapshotName != name || lease.OpID != op.ID {
		t.Fatalf("in-flight lease = %+v, want OPEN with the run identity", lease)
	}

	close(block)
	done := f.waitTerminal(op.ID)
	if done.State != operation.StateSucceeded {
		t.Fatalf("run landed %s (%s)", done.State, done.ErrorMessage)
	}
	settled, found := mustViewLease(t, f, lease.UID)
	if !found || settled.State != ViewLeaseReleased || settled.SettledAt == "" {
		t.Fatalf("settled lease = %+v (found=%v), want RELEASED with a trace", settled, found)
	}
	if entries, _ := snap.ListSnapshots(t.Context(), "sp-view-1"); len(entries) != 0 {
		t.Fatalf("view leaked after a clean run: %+v", entries)
	}
}

// TestCaptureViewBootSweepStrandedLease: boot 清点腿覆盖无人续跑的残留——
// interrupted 封存的运行(Reconcile 保留占用、handler 不再执行)的 OPEN
// 租约,由 Service.Start 的全库清点释放并留痕。
func TestCaptureViewBootSweepStrandedLease(t *testing.T) {
	eng := newFakeEngine()
	snap := newFakeSnapshotEngine()
	f := newViewFixture(t, eng, snap, fakeViewResolver{prefix: "/srv/data", space: "sp-view-1", root: "/mnt/viewroot"})
	task := f.createTaskAt("/srv/data")

	// 种一个「死在视图创建后、封存 interrupted」的世界:先停 runner 再封存。
	// Submit 会唤醒 claim loop——派发(queued→running CAS)与 InterruptFrom
	// (queued→interrupted CAS)在 queued 态上竞速,claim 先落则封存落空
	// (won=false,-count=5 合跑真红「seed interrupted op: won=false」,
	// naslo-uusz 收口时实取证)。产品里 boot 清点发生在调度循环启动之前
	// (viewlease.go:Start 先清点后起 loop),封存世界里本就没有活着的
	// claim loop——停 runner 既消除竞速窗口也更贴产品形状;Reconcile 对
	// interrupted 保留占用,不重排。
	f.runner.Stop(t.Context())
	runKey := NewManualRunKey(task.UID)
	params, err := json.Marshal(runParams{TaskUID: task.UID, RunKey: runKey, Tag: TagFor(PointUIDFor(runKey))})
	if err != nil {
		t.Fatal(err)
	}
	op, err := f.runner.Submit(t.Context(), operation.New{
		Kind: KindBackupRun, Target: task.UID, Domains: []string{BackupDomain(task.UID)},
		Params: params, IdempotencyKey: "protection:backup:" + runKey, Subject: operation.SubjectSystem,
	})
	if err != nil {
		t.Fatalf("Submit: %v", err)
	}
	if _, won, err := operation.NewStore(f.db).InterruptFrom(t.Context(), op.ID, operation.StateQueued, "seed: died with the view outstanding"); err != nil || !won {
		t.Fatalf("seed interrupted op: won=%v err=%v", won, err)
	}
	snap.seedSnapshot("sp-view-1", "snap-stranded-1", nil)
	lease, err := OpenViewLease(t.Context(), f.db, op.ID, runKey, "sp-view-1", "snap-stranded-1")
	if err != nil {
		t.Fatalf("OpenViewLease: %v", err)
	}

	// Boot: the global sweep settles the strand the re-queue path cannot reach.
	n, err := f.svc.RecoverResidualViewLeases(t.Context())
	if err != nil || n != 1 {
		t.Fatalf("boot sweep = (%d, %v), want (1, nil)", n, err)
	}
	entries, err := snap.ListSnapshots(t.Context(), "sp-view-1")
	if err != nil || len(entries) != 0 {
		t.Fatalf("stranded view was not recovered: %+v, %v", entries, err)
	}
	settled, found := mustViewLease(t, f, lease.UID)
	if !found || settled.State != ViewLeaseReleased || settled.SettledAt == "" {
		t.Fatalf("stranded lease = %+v (found=%v), want RELEASED with a trace", settled, found)
	}
}

// TestCaptureViewSweepUnprovenStaysOpen: 释放结局不可证明 = 行保持 OPEN
// (三态纪律:不确定要可观察),不落词、不当作成功;重观察窗口自愈后,
// 下一轮清点收敛到 RELEASED——不是盲重试,是对已生效事实的重观察。
//
// 世界先钉死再清点:admitRunFor 派发真异步运行,先等它落终态(同步原语
// 定序,不靠调度运气)。运行自己的视图(创建成功→捕获→释放结局不明)
// 恰是第二个未证实结局——第二条 OPEN 租约 + 引擎里的第二个快照,而清点
// 按行 sweep 全库 OPEN 租约,所以断言对象就是这个两租约世界;原写法在
// admitRunFor 返回后立即清点,运行抢先创建视图时清点数与快照数都是 2,
// 断言按调度运气红(naslo-uusz 红形 A/B)。
func TestCaptureViewSweepUnprovenStaysOpen(t *testing.T) {
	eng := newFakeEngine()
	snap := newFakeSnapshotEngine()
	snap.releaseErr = fmt.Errorf("fake release killed: %w", ErrUncertain)
	f := newViewFixture(t, eng, snap, fakeViewResolver{prefix: "/srv/data", space: "sp-view-1", root: "/mnt/viewroot"})
	task := f.createTaskAt("/srv/data")
	runKey := NewManualRunKey(task.UID)
	op := f.admitRunFor(task, runKey, "")
	if done := f.waitTerminal(op.ID); done.State != operation.StateSucceeded {
		t.Fatalf("the run landed %s (%s), want succeeded (release unproven must not flip the capture fact)", done.State, done.ErrorMessage)
	}

	snap.seedSnapshot("sp-view-1", "snap-unproven-release", nil)
	lease, err := OpenViewLease(t.Context(), f.db, op.ID, runKey, "sp-view-1", "snap-unproven-release")
	if err != nil {
		t.Fatalf("OpenViewLease: %v", err)
	}

	if n, err := f.svc.RecoverResidualViewLeases(t.Context()); err != nil || n != 2 {
		t.Fatalf("first sweep = (%d, %v), want (2, nil)", n, err)
	}
	still, found := mustViewLease(t, f, lease.UID)
	if !found || still.State != ViewLeaseOpen || still.SettledAt != "" {
		t.Fatalf("unproven release settled the lease: %+v (found=%v), want OPEN", still, found)
	}
	entries, _ := snap.ListSnapshots(t.Context(), "sp-view-1")
	if len(entries) != 2 {
		t.Fatalf("unproven release must not be folded into success: %+v", entries)
	}

	// The killed releases may have actually landed (engine-side): the next
	// boot re-observes and converges BOTH unproven leases (the run's own
	// view and the stranded seeded one share one settle core).
	snap.releaseErr = nil
	if n, err := f.svc.RecoverResidualViewLeases(t.Context()); err != nil || n != 2 {
		t.Fatalf("second sweep = (%d, %v), want (2, nil)", n, err)
	}
	settled, found := mustViewLease(t, f, lease.UID)
	if !found || settled.State != ViewLeaseReleased {
		t.Fatalf("re-observed lease = %+v (found=%v), want RELEASED", settled, found)
	}
	if entries, _ := snap.ListSnapshots(t.Context(), "sp-view-1"); len(entries) != 0 {
		t.Fatalf("re-observation did not converge: %+v", entries)
	}
}

// TestCaptureViewUnprovenCreateLeasePersists: 结局不明的创建 + 不可证明的
// 对账释放——运行封存 interrupted 后,残留名字不只活在消息里:OPEN 租约
// 是机器可读的重观察入口,boot 清点按行回收。
func TestCaptureViewUnprovenCreateLeasePersists(t *testing.T) {
	eng := newFakeEngine()
	snap := newFakeSnapshotEngine()
	snap.uncertain = "snap-unproven-77"
	snap.releaseErr = fmt.Errorf("fake release killed: %w", ErrUncertain)
	f := newViewFixture(t, eng, snap, fakeViewResolver{prefix: "/srv/data", space: "sp-view-1", root: "/mnt/viewroot"})
	task := f.createTaskAt("/srv/data")

	op, runKey := f.admitManual(task)
	f.waitInterrupted(op.ID)

	lease, found := mustViewLease(t, f, viewLeaseUIDFor(op.ID, "snap-unproven-77"))
	if !found {
		t.Fatalf("interrupted run left no machine-readable re-observation entry for the residual view")
	}
	if lease.State != ViewLeaseOpen || lease.RunKey != runKey {
		t.Fatalf("residual lease = %+v, want OPEN with the run identity", lease)
	}

	// Re-observation window: the release heals; the boot sweep converges.
	snap.releaseErr = nil
	if n, err := f.svc.RecoverResidualViewLeases(t.Context()); err != nil || n != 1 {
		t.Fatalf("boot sweep = (%d, %v), want (1, nil)", n, err)
	}
	settled, found := mustViewLease(t, f, lease.UID)
	if !found || settled.State != ViewLeaseReleased {
		t.Fatalf("re-observed lease = %+v (found=%v), want RELEASED", settled, found)
	}
	if log := snap.releaseLogSnapshot(); len(log) != 2 || log[0] != "snap-unproven-77" || log[1] != "snap-unproven-77" {
		t.Fatalf("release log = %v, want the reconcile attempt then the sweep's re-observation", log)
	}
}
