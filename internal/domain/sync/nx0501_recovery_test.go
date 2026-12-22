package sync

// NX-0501 场景钉测——run 非终态卡死恢复(场景自旧仓取证:
// docs/audit/nexora/reports/sync.md §5 故障 1 与 recovery.go 裁决行;
// 旧仓钉测 nx0501_stale_run_recovery_test.go 四测)。
//
// 现象 → apply/verify 阶段 DB busy 或 ctx 取消(或进程崩溃)后,run 行
// 滞留 APPLYING,单 run 卫兵永远答 OPERATION_IN_PROGRESS,任务被锁死。
// 根因 → 卫兵无法区分活 pass 与死行;没有 sweeper/adopt/timeout。
// 修复 → updated_at 超 30min 租约即判孤儿,CAS 归档 BLOCKED +
// RecoveryCause=STALE_RUN 记账词,归档与接纳新 run 同事务。
// 原则 → 每个「必须有 owner 才能推进」的持久行都需要租约+接管路径;
// 否则一次崩溃就是永久死锁。

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"
	"time"

	"naslo/internal/errs"
	"naslo/internal/jsonx"
	"naslo/internal/sqlite"
	"naslo/internal/testutil"
)

// craftStuckRun 直插一行滞留的非终态 run(绕过引擎,模拟任意崩溃残留)。
func (f *engineFixture) craftStuckRun(jobUID, state string, age time.Duration) string {
	f.t.Helper()
	uid := "run-stuck-" + jsonx.FormatTime(time.Now().UTC())
	stamp := time.Now().UTC().Add(-age)
	err := f.db.Mutate(context.Background(), func(tx *sql.Tx) error {
		return insertRunTx(tx, RunRow{
			UID: uid, JobUID: jobUID, State: state,
			Coverage:  RunCoverage{DeletionBudgetLeft: DeletionBudget},
			CreatedAt: stamp,
		})
	})
	if err != nil {
		f.t.Fatal(err)
	}
	if age > 0 {
		f.backdateActiveRun(jobUID, age)
	}
	return uid
}

// TestStuckRunRecoveryLetsJobContinueSyncing:滞留 APPLYING 行在租约内
// 诚实锁死(OPERATION_IN_PROGRESS,绝不静默收编);超租约后它是可证明的
// 无主行——恢复归档 BLOCKED+STALE_RUN 与新 run 的接纳同事务,任务继续
// 同步。
func TestStuckRunRecoveryLetsJobContinueSyncing(t *testing.T) {
	f := newEngineFixture(t)
	f.ft.src.put("a.txt", "alpha")
	job := f.createJob("recovery", "data", "mirror")

	stuckUID := f.craftStuckRun(job, RunApplying, 0)

	// 租约内:卫兵拒绝(busy 应答),不产生新 run 行。
	if _, err := f.eng.RunSync(context.Background(), job); !errs.Is(err, errs.CodeOperationInProgress) {
		t.Fatalf("pre-lease run = %v, want OPERATION_IN_PROGRESS", err)
	}
	if n := len(f.runsOfJob(job)); n != 1 {
		t.Fatalf("runs inside the lease = %d, want exactly the stuck row", n)
	}

	// 超租约:恢复归档 + 新 run 同一事务;任务继续同步,数据面语义原样。
	f.backdateActiveRun(job, time.Hour)
	res := f.run(job)
	if res.State != RunCompleted || res.Coverage.Created != 1 {
		t.Fatalf("post-recovery run = %s %+v, want COMPLETED created=1", res.State, res.Coverage)
	}
	var archived RunRow
	found := false
	for _, r := range f.runsOfJob(job) {
		if r.UID == stuckUID {
			archived = r
			found = true
		}
	}
	if !found {
		t.Fatal("the stuck run row vanished (history must be kept, not deleted)")
	}
	if archived.State != RunBlocked || archived.Coverage.RecoveryCause != RecoveryCauseStaleRun {
		t.Fatalf("archived stuck row = %s/%s, want BLOCKED/%s",
			archived.State, archived.Coverage.RecoveryCause, RecoveryCauseStaleRun)
	}
	if archived.Coverage.ReadmissionCause != "" {
		t.Fatalf("archived row carries re-admission cause %q — an infrastructure fault is not a history judgment",
			archived.Coverage.ReadmissionCause)
	}
	// item 账本与头是这轮成功 run 自己的。
	items, _, open := f.itemCounts(job)
	if items["data/a.txt"].State != ItemSynced || items["data/a.txt"].LastSuccessRun != res.RunUID {
		t.Fatalf("item after recovery = %+v, want SYNCED by the new run", items["data/a.txt"])
	}
	if open != 0 {
		t.Fatalf("recovery run must leave no conflict, got %d OPEN", open)
	}
}

// TestFreshActiveRunStillRefuses:租约内的非终态行(即使 created_at 老)
// 仍被拒绝——陈旧判定只看 updated_at,宁可保守;卫兵的 busy 应答是钉死
// 的语义,永不静默收编一个可能有主的行。
func TestFreshActiveRunStillRefuses(t *testing.T) {
	f := newEngineFixture(t)
	f.ft.src.put("a.txt", "alpha")
	job := f.createJob("fresh-guard", "data", "mirror")

	// created_at 老、updated_at 新:一条正在推进的活行形状。
	uid := f.craftStuckRun(job, RunApplying, 0)
	err := f.db.Mutate(context.Background(), func(tx *sql.Tx) error {
		_, e := tx.Exec(`UPDATE sync_runs SET created_at = ? WHERE uid = ?`,
			jsonx.FormatTime(time.Now().UTC().Add(-2*time.Hour)), uid)
		return e
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.eng.RunSync(context.Background(), job); !errs.Is(err, errs.CodeOperationInProgress) {
		t.Fatalf("fresh-but-old-created run = %v, want OPERATION_IN_PROGRESS", err)
	}

	// updated_at 的存储格式由 DDL CHECK(length = 30 的定宽 UTC)钉死——
	// 不可解析时间戳在 schema 层面不可表示(比旧的容忍读更强的保证)。
	// 陈旧判定的保守面(不可解析读作 now = 不陈旧)作为纯函数直接钉:
	if runRecoveryDue("not-a-timestamp", time.Now().UTC()) {
		t.Fatal("an unparsable stamp must read as NOT stale (conservative: busy answer survives, never archive)")
	}
	if !runRecoveryDue(jsonx.FormatTime(time.Now().UTC().Add(-2*time.Hour)), time.Now().UTC()) {
		t.Fatal("a stamp older than the lease must read as stale")
	}
	if runRecoveryDue(jsonx.FormatTime(time.Now().UTC()), time.Now().UTC()) {
		t.Fatal("a fresh stamp must read as NOT stale")
	}
}

// TestCrossInstanceSecondOpenRefusedArchivesNothing:跨实例腿(naslo-89cn)。
// 现象 → 孤儿判定的所有权证据原本只有进程内 worker slot:第二个 nasd
// 打开同一控制库后,它的 RunSync 可归档第一个进程仍在推进的活 run
// (批 checkpoint 间隔可超 30 分钟租约,活 pass 的 run 行就「超租约」)。
// 根因 → 控制库打开面没有跨进程所有权证据。
// 修复 → sqlite.Open 的单实例护栏:同库文件的第二个打开序列(跨进程或
// 同进程第二个句柄)typed INSTANCE_HELD 拒绝——第二个 Engine 无从构造,
// 「归档别人的活 run」在结构上不可达;拒绝本身零库变更。
// 原则 → 「必须有 owner 才能推进」的判定需要跨进程可证明的所有权证据。
func TestCrossInstanceSecondOpenRefusedArchivesNothing(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "control.db")
	db := testutil.OpenControlCloneAt(t, path)
	f := &engineFixture{t: t, ft: newFakeTransport(), db: db}
	f.eng = NewEngine(EngineDeps{DB: db, Transport: f.ft})
	f.ft.src.put("a.txt", "alpha")
	job := f.createJob("cross-instance", "data", "mirror")

	// 第一个实例的「活 pass」形状:APPLYING 行已超 30 分钟租约(批
	// checkpoint 间隔超租约是票面事实)——对无护栏的第二个实例,这行
	// 是可归档猎物;对持库的第一个实例,它是自己的行。
	stuckUID := f.craftStuckRun(job, RunApplying, time.Hour)

	// 第二个实例的打开序列:必须 typed 拒绝(修前成功打开,即红)。
	_, err := sqlite.Open(sqlite.Config{Path: path})
	if err == nil {
		t.Fatal("second instance opened the same control database; its RunSync could archive the first instance's live run (naslo-89cn red)")
	}
	if !errs.Is(err, sqlite.CodeInstanceHeld) {
		t.Fatalf("second open = %v, want typed INSTANCE_HELD", err)
	}

	// 拒绝零变更:超租约的 APPLYING 行原样在场,无 STALE_RUN 记账——
	// 只有持库实例自己的恢复路径才允许动它。
	rows := f.runsOfJob(job)
	if len(rows) != 1 || rows[0].UID != stuckUID ||
		rows[0].State != RunApplying || rows[0].Coverage.RecoveryCause != "" {
		t.Fatalf("refused second instance must leave the run row untouched, got %+v", rows)
	}
}

// TestRecoveryCauseVocabularyNeverReadsLikeAStateWord:STALE_RUN 是记账词,
// 不是状态词——它不出现在状态机词汇里;归档的合法性前提(BLOCKED 可从
// 每个非终态到达)由转移表结构性保证,一个到不了 BLOCKED 的状态绝不能被
// 恢复路径归档。
func TestRecoveryCauseVocabularyNeverReadsLikeAStateWord(t *testing.T) {
	if terminalRunStates[RecoveryCauseStaleRun] {
		t.Fatal("STALE_RUN must not be a terminal state word")
	}
	for state := range runTransitions {
		if state == RecoveryCauseStaleRun {
			t.Fatal("STALE_RUN must not be a state in the machine")
		}
		legal := false
		for _, to := range runTransitions[state] {
			if to == RunBlocked {
				legal = true
				break
			}
		}
		if !legal {
			t.Fatalf("state %s cannot reach BLOCKED; the recovery archive premise is broken", state)
		}
	}
	// 直接钉 archiveStaleRunTx 的守卫:到不了 BLOCKED 的状态词在触碰任何
	// 数据行之前被 typed 拒绝(守卫先于查询)。
	f := newEngineFixture(t)
	err := f.db.Mutate(context.Background(), func(tx *sql.Tx) error {
		return archiveStaleRunTx(tx, "run-none", "NOT_A_STATE",
			jsonx.FormatTime(time.Now().UTC().Add(-time.Hour)), time.Now().UTC())
	})
	if err == nil || !errs.Is(err, errs.CodeVersionConflict) {
		t.Fatalf("archive of an unreachable-archival state = %v, want typed refusal", err)
	}
}
