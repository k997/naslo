package sync

// naslo-f6up 场景钉测——协作取消的检查点结算。
//
// 现象 → apply/verify 的 ctx 检查点(item 界、批界、批间让路窗)检测到
// pass ctx 死亡后直接 return 不迁 run 行;verify 循环无 ctx.Err() 检查;
// 终态事务用已取消 ctx 必然失败。run 行滞留 APPLYING/VERIFYING,单 run
// 卫兵以 OPERATION_IN_PROGRESS 拒一切重入,Rebaseline 前核清同被挡——
// 直到 30 分钟崩溃租约超时(recovery.go)。
// 根因 → 引擎已到安全停止点(§9:到达安全停止点才结算)却把终态写留给
// 已取消的 ctx;协作取消被当作进程崩溃处理,但引擎明明还活着、能自己
// 收口(blockRun 早有 context.Background() 落 BLOCKED 的正确姿势)。
// 修复 → ctx 检查点检测到 ctx.Err() 时用 detached ctx 把 run 行 CAS 落
// BLOCKED 并携带 RecoveryCause=PASS_CANCELED 后再返回;终态事务用
// context.WithoutCancel 收口。
// 原则 → 取消是协作事实不是崩溃:返回前必须把持久行收到与其真实状态
// 一致的停点,否则「有 owner 才能推进」的行靠租约超时自愈=把活人当死尸。
//
// 注意:cancelPass/writeCountTransport 钩子把取消落在 item 中途(写面/
// 基线提交之间),那是 NX-0501 租约恢复钉住的既有崩溃面
// (TestNX0569Leg2RestartJobAndBaselineHonestRecovery/
// TestBatchedApplyInterruptRecoversPerItemLedger),本票不动它。这里的
// 注入面把取消钉在「两个检查点之间」:stateCancelDB 在 run 行到达指定
// 状态的 Mutate 成功后取消(下一个 item 检查点/verify 检查点命中);
// verifyCancelTransport 在最后一个目的端观察成功返回后取消(终态事务
// 命中)。

import (
	"context"
	"database/sql"
	"testing"

	"naslo/internal/sqlite"
)

// stateCancelDB 在 run 行到达 want 态的下一次成功 Mutate 后取消 pass ctx
// ——确定性钉住「检查点之间」的协作取消(不是 item 中途的崩溃窗口)。
type stateCancelDB struct {
	DB
	jobUID string
	want   string
	cancel context.CancelFunc
	fired  bool
}

func (d *stateCancelDB) Mutate(ctx context.Context, fn func(tx *sql.Tx) error) error {
	if err := d.DB.Mutate(ctx, fn); err != nil {
		return err
	}
	if d.fired {
		return nil
	}
	var hits int
	if err := d.DB.Read(context.Background(), func(q sqlite.Querier) error {
		return q.QueryRowContext(context.Background(),
			`SELECT COUNT(1) FROM sync_runs WHERE job_uid = ? AND state = ?`,
			d.jobUID, d.want).Scan(&hits)
	}); err != nil {
		return err
	}
	if hits > 0 {
		d.fired = true
		d.cancel()
	}
	return nil
}

// runRowOf 装载指定 run 行(检查点结算的直接物证)。
func (f *engineFixture) runRowOf(jobUID, runUID string) RunRow {
	f.t.Helper()
	for _, r := range f.runsOfJob(jobUID) {
		if r.UID == runUID {
			return r
		}
	}
	f.t.Fatalf("run row %s not found", runUID)
	return RunRow{}
}

// TestApplyCancelAtCheckpointSettlesRunBlockedImmediately:pass ctx 死在
// PLANNED→APPLYING 之后、首个 item 之前——引擎已在安全停止点,run 行必须
// 即时落 BLOCKED(带恢复原因),新 RunSync 立即获准入,不租 30 分钟的
// 崩溃租约。
func TestApplyCancelAtCheckpointSettlesRunBlockedImmediately(t *testing.T) {
	f := newEngineFixture(t)
	f.ft.src.put("a.txt", "alpha")
	f.ft.src.put("b.txt", "bravo")
	job := f.createJob("cancel-apply", "data", "mirror")

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	gate := &stateCancelDB{DB: f.db, jobUID: job, want: RunApplying, cancel: cancel}
	eng := NewEngine(EngineDeps{DB: gate, Transport: f.ft})

	_, err := eng.RunSync(ctx, job)
	if err == nil {
		t.Fatal("the cancelled pass must surface its ctx fault, got success")
	}
	runs := f.runsOfJob(job)
	if len(runs) != 1 {
		t.Fatalf("runs = %d, want exactly the cancelled pass's row", len(runs))
	}
	row := runs[0]
	if row.State != RunBlocked {
		t.Fatalf("post-cancel run row = %s, want immediate BLOCKED (the engine was at a safe stop point)", row.State)
	}
	if row.Coverage.RecoveryCause != RecoveryCauseCanceled {
		t.Fatalf("post-cancel recovery cause = %q, want %s", row.Coverage.RecoveryCause, RecoveryCauseCanceled)
	}
	if row.Coverage.ReadmissionCause != "" {
		t.Fatalf("cancel settle carried readmission cause %q — an infrastructure fault is not a history judgment", row.Coverage.ReadmissionCause)
	}
	if _, active := f.activeRunRow(job); active {
		t.Fatal("a cooperatively cancelled run must not stay an active row behind the guard")
	}

	// 新 RunSync 立即获准入(无需等租约),数据面语义原样。
	p2 := f.run(job)
	if p2.State != RunCompleted || p2.Coverage.Created != 2 {
		t.Fatalf("post-cancel retry = %s %+v, want COMPLETED created=2", p2.State, p2.Coverage)
	}
}

// TestVerifyCancelAtCheckpointSettlesRunBlockedImmediately:pass ctx 死在
// APPLYING→VERIFYING 之后——verify 腿同样有检查点,取消即时落 BLOCKED,
// 新 RunSync 立即获准入。
func TestVerifyCancelAtCheckpointSettlesRunBlockedImmediately(t *testing.T) {
	f := newEngineFixture(t)
	f.ft.src.put("a.txt", "alpha")
	f.ft.src.put("b.txt", "bravo")
	job := f.createJob("cancel-verify", "data", "mirror")

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	gate := &stateCancelDB{DB: f.db, jobUID: job, want: RunVerifying, cancel: cancel}
	eng := NewEngine(EngineDeps{DB: gate, Transport: f.ft})

	_, err := eng.RunSync(ctx, job)
	if err == nil {
		t.Fatal("the cancelled pass must surface its ctx fault, got success")
	}
	runs := f.runsOfJob(job)
	if len(runs) != 1 {
		t.Fatalf("runs = %d, want exactly the cancelled pass's row", len(runs))
	}
	row := runs[0]
	if row.State != RunBlocked {
		t.Fatalf("post-cancel run row = %s, want immediate BLOCKED at the verify checkpoint", row.State)
	}
	if row.Coverage.RecoveryCause != RecoveryCauseCanceled {
		t.Fatalf("post-cancel recovery cause = %q, want %s", row.Coverage.RecoveryCause, RecoveryCauseCanceled)
	}

	// 新 RunSync 立即获准入(无需等租约):被取消的 pass 已在 apply 提交
	// 两个 item(账本 SYNCED),重试轮按基线判 KEEP——零重写。
	writes := f.writesTotal()
	p2 := f.run(job)
	if p2.State != RunCompleted || p2.Coverage.Kept != 2 {
		t.Fatalf("post-cancel retry = %s %+v, want COMPLETED kept=2", p2.State, p2.Coverage)
	}
	if f.writesTotal() != writes {
		t.Fatal("the retry pass must not re-write items the cancelled pass already committed")
	}
}

// verifyCancelTransport 在指定 rel 的目的端 Verify 成功返回后取消 pass
// ctx:全部逐 item 工作已完成、终态事务尚未发射——终态(与基线头的同一
// 事务)不得被已取消的 ctx 打死。
type verifyCancelTransport struct {
	*fakeTransport
	rel    string
	cancel context.CancelFunc
}

func (v *verifyCancelTransport) Verify(ctx context.Context, ep EndpointSelector, rel string) (ObservedFile, error) {
	obs, err := v.fakeTransport.Verify(ctx, ep, rel)
	if err == nil && rel == v.rel {
		v.cancel()
	}
	return obs, err
}

// TestTerminalSettleSurvivesPassCancel:取消落在最后一次观察之后——run 已
// 到达自己的终态点,终态事务用 detached ctx 收口,COMPLETED 与基线头
// 照常落账,任务立即可以再跑。
func TestTerminalSettleSurvivesPassCancel(t *testing.T) {
	f := newEngineFixture(t)
	f.ft.src.put("a.txt", "alpha")
	job := f.createJob("cancel-terminal", "data", "mirror")

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	vt := &verifyCancelTransport{fakeTransport: f.ft, rel: "a.txt", cancel: cancel}
	eng := NewEngine(EngineDeps{DB: f.db, Transport: vt})

	res, err := eng.RunSync(ctx, job)
	if err != nil {
		t.Fatalf("a pass cancelled after its last observation must still settle its terminal: %v", err)
	}
	if res.State != RunCompleted || res.Coverage.Created != 1 {
		t.Fatalf("terminal settle = %s %+v, want COMPLETED created=1", res.State, res.Coverage)
	}
	if row := f.runRowOf(job, res.RunUID); row.State != RunCompleted {
		t.Fatalf("run row = %s, want COMPLETED", row.State)
	}
	if head, ok := f.latestHead(job); !ok || head.Validity != HeadValid {
		t.Fatalf("head after the cancelled-but-settled run = %+v ok=%v, want a VALID head", head, ok)
	}

	// 下一轮照常:KEEP、零写。
	writes := f.writesTotal()
	p2 := f.run(job)
	if p2.State != RunCompleted || p2.Coverage.Kept != 1 {
		t.Fatalf("follow-up = %s %+v, want COMPLETED kept=1", p2.State, p2.Coverage)
	}
	if f.writesTotal() != writes {
		t.Fatal("the follow-up pass must not re-write the settled item")
	}
}

// TestCancelBetweenPlanAndApplyTransitionStillSettlesBlocked:取消死在
// plan 落库与 PLANNED→APPLYING 迁移之间(naslo-zovy4 的窗口:既有钉测把
// 取消放在迁移「之后」的首个 item 检查点,迁移本身被跳过的毫秒窗没有
// 覆盖)——迁移是结算形写,必须以 detached ctx 落地再由下一检查点收口;
// 修复前该窗口把 run 滞留 PLANNED(非终态),Job 被租约锁死 30 分钟。
func TestCancelBetweenPlanAndApplyTransitionStillSettlesBlocked(t *testing.T) {
	f := newEngineFixture(t)
	f.ft.src.put("a.txt", "alpha")
	f.ft.src.put("b.txt", "bravo")
	job := f.createJob("cancel-transition-window", "data", "mirror")

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	gate := &stateCancelDB{DB: f.db, jobUID: job, want: RunPlanned, cancel: cancel}
	eng := NewEngine(EngineDeps{DB: gate, Transport: f.ft})

	_, err := eng.RunSync(ctx, job)
	if err == nil {
		t.Fatal("the cancelled pass must surface its ctx fault, got success")
	}
	row := f.runRowOf(job, f.runsOfJob(job)[0].UID)
	if row.State != RunBlocked {
		t.Fatalf("post-cancel run row = %s, want BLOCKED (the state transition must not die with the request ctx)", row.State)
	}
	if row.Coverage.RecoveryCause != RecoveryCauseCanceled {
		t.Fatalf("post-cancel recovery cause = %q, want %s", row.Coverage.RecoveryCause, RecoveryCauseCanceled)
	}
	if _, active := f.activeRunRow(job); active {
		t.Fatal("the cancelled run must not stay an active row behind the single-run guard")
	}
	// 数据面语义原样:取消后重跑立即获准入并完成。
	p2 := f.run(job)
	if p2.State != RunCompleted || p2.Coverage.Created != 2 {
		t.Fatalf("post-cancel retry = %s %+v, want COMPLETED created=2", p2.State, p2.Coverage)
	}
}
