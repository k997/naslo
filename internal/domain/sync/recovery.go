package sync

// 非终态 run 的崩溃恢复(NX-0501)。apply/verify 阶段 item 中途的基础设施
// 故障(DB busy、写事务上的 ctx 取消)或进程崩溃让 run 行滞留非终态;每
// Job 单 run 卫兵若不加处理会永远答 OPERATION_IN_PROGRESS——没有
// sweeper、没有 adopt、没有超时,任务被一次崩溃锁死。恢复路径按
// updated_at 超过崩溃租约判定孤儿行,CAS 归档 BLOCKED,下一轮得以继续。
// (协作取消在检查点上的结算自走收口,naslo-f6up 的 canceledExit——本
// 文件的租约面只兜真正的无主行。)
//
// 为什么陈旧判定不会误伤活 pass:所有权证据有两腿(naslo-89cn 起)。
// 其一,进程内:归档只可达自「已持有进程级 worker slot 的代码路径」,
// 而每个 pass(run/Rebaseline)全程持有该 slot;其二,跨进程:控制库
// 打开面的单实例护栏(internal/sqlite,同一库文件同一时刻至多一个持有
// 句柄)使第二个进程/第二个句柄拿不到库——它的 RunSync 无从归档别人
// 的活 run。所以超租约的行可证明无主(它的 pass 已在基础设施故障上
// 返回,或它的进程已死)。残余边界:同一句柄上构造两个 Engine 仍是
// 装配纪律(nasd 构造单例引擎),不在本域防线上。(state, updated_at)
// 上的 CAS 使归档在该不变量被侵蚀时仍然精确:脚下移动过的行输掉竞争,
// 继续答 busy。
//
// 归档词用既有词汇:run 状态机里 BLOCKED 可从每个非终态到达;不发明
// 新终态词(INTERRUPTED 不是本域既定词汇)。被中断 pass 的逐 item 事实
// 保持原样:已提交项保 SYNCED(下轮判 KEEP,不双写),未核清的
// ITEM_PREPARED 意图保持 fail-closed(计划为 CONFLICT,绝不自动重写)。

import (
	"context"
	"database/sql"
	"encoding/json"
	"time"

	"naslo/internal/errs"
	"naslo/internal/jsonx"
	"naslo/internal/sqlite/opdb"
)

// staleRunArchiveAfter 界定非终态 run 行无进展多久后可被恢复路径归档。
// 它与 operation 框架的 boot 清点互补:operation 行由 boot 重排,run 行
// 由下一次准入核清——两者界定的是同一个崩溃窗口。
const staleRunArchiveAfter = 30 * time.Minute

// RecoveryCauseStaleRun 是恢复路径归档孤儿 run 时保留的记账词
// (在冻结的 BLOCKED 状态词旁,自身不是状态词)。
const RecoveryCauseStaleRun = "STALE_RUN"

// RecoveryCauseCanceled 是协作取消检查点结算 run 行时保留的记账词
// (naslo-f6up;同样不是状态词):pass ctx 在 apply/verify 的安全停止点
// 死亡,引擎返回前用 detached ctx 把 run 行 CAS 落 BLOCKED。与
// STALE_RUN 的区别:取消是本进程观察到的协作事实,不是租约超时推断的
// 无主孤儿——设置它的 run 同样没有到达自己的终态词。
const RecoveryCauseCanceled = "PASS_CANCELED"

// CodePassCanceled 是 RecoveryCauseCanceled 在 errs 码表上的落地词形
// (naslo-ou06n:resolve 面预算/取消到点的 Operation failed 终态码;
// RunSync 侧 run 行用 RecoveryCauseCanceled 字符串,两侧同词)。
const CodePassCanceled = errs.Code(RecoveryCauseCanceled)

// runRecoveryDue 报告非终态 run 行的最后进展(原始 updated_at)是否
// 超过崩溃租约。不可解析时间戳读作 now = 保守地不陈旧(fail closed
// toward refusal,绝不 toward 归档)。
func runRecoveryDue(updatedAtRaw string, now time.Time) bool {
	return now.Sub(parseTimeOrNow(updatedAtRaw)) > staleRunArchiveAfter
}

// tryArchiveStaleRunTx 是恢复在单 run 卫兵事务内的执行面:超租约的活动
// run 在「接纳新 run 的同一事务」里被 CAS 归档 BLOCKED——归档与重接纳
// 之间没有窗口。租约内的行保持 busy 应答(宁可保守)。
func tryArchiveStaleRunTx(tx *sql.Tx, runUID, state, updatedAtRaw string, now time.Time) error {
	if !runRecoveryDue(updatedAtRaw, now) {
		return errActiveRunBusy(runUID, state)
	}
	return archiveStaleRunTx(tx, runUID, state, updatedAtRaw, now)
}

// clearStaleActiveRun 是独立执行面(Rebaseline 前核清):超租约的活动
// run 归档;新鲜行(或无行)原样保留。
func clearStaleActiveRun(ctx context.Context, db DB, jobUID string) error {
	now := nowUTC()
	return db.Mutate(ctx, func(tx *sql.Tx) error {
		uid, state, updated, err := activeRunTx(ctx, tx, jobUID)
		if err != nil || uid == "" {
			return err
		}
		if !runRecoveryDue(updated, now) {
			return nil
		}
		return archiveStaleRunTx(tx, uid, state, updated, now)
	})
}

// archiveStaleRunTx 以 (uid, state, updated_at) CAS 把一个孤儿非终态
// run 行移到 BLOCKED,并在 coverage 旁记下恢复原因。输掉竞争(行在脚下
// 移动)是 typed 冲突——调用方应答 busy 词,绝不归档一个活行。
func archiveStaleRunTx(tx *sql.Tx, runUID, fromState, updatedAtRaw string, now time.Time) error {
	// 状态机必须 sanction 这次移动:今天 BLOCKED 可从每个非终态到达;
	// 一个到不了 BLOCKED 的状态绝不能被本路径归档。
	legal := false
	for _, to := range runTransitions[fromState] {
		if to == RunBlocked {
			legal = true
			break
		}
	}
	if !legal {
		return errs.E(errs.CodeVersionConflict,
			"sync run state cannot reach BLOCKED; refusing the recovery archive",
			"run", runUID, "state", fromState)
	}
	var cov string
	var err error
	cov, err = opdb.New(tx).GetSyncRunCoverage(context.Background(), runUID)
	if err != nil {
		return err
	}
	var coverage RunCoverage
	_ = json.Unmarshal([]byte(covOrDefault(cov)), &coverage)
	coverage.RecoveryCause = RecoveryCauseStaleRun
	b, err := json.Marshal(coverage)
	if err != nil {
		return err
	}
	updatedAt := jsonx.FormatTime(now)
	n, err := opdb.New(tx).ArchiveStaleSyncRunCAS(context.Background(), opdb.ArchiveStaleSyncRunCASParams{
		State: RunBlocked, CoverageJson: string(b), UpdatedAt: updatedAt,
		Uid: runUID, ExpectedState: fromState, ExpectedUpdatedAt: updatedAtRaw,
	})
	if err != nil {
		return err
	}
	// 注意:这里 RowsAffected != 1 就是「行在脚下移动过」,是恢复路径的
	// 竞态败北——语义上应答 busy 而不是上抛故障。
	if n != 1 {
		return errActiveRunBusy(runUID, fromState)
	}
	stored, err := opdb.New(tx).GetSyncRunForTransition(context.Background(), runUID)
	if err != nil {
		return err
	}
	if stored.State != RunBlocked || stored.UpdatedAt != updatedAt || stored.CoverageJson != string(b) {
		return errs.E(errs.CodeInternal, "sync: stale-run archive differs from its transactional readback", "run", runUID)
	}
	return nil
}

// errActiveRunBusy 是每 Job 单 run 卫兵的 busy 应答。
func errActiveRunBusy(runUID, state string) error {
	return errs.E(errs.CodeOperationInProgress,
		"job already has an active run", "run", runUID, "state", state)
}
