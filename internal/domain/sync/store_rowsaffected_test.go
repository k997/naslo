package sync

// RowsAffected 两段式的域钉(naslo-w389):setItemStateTx 是该域第一处
// 用 :exec 吞掉影响行数的写面——0 行 UPDATE 被静默当成功(行消失/存储异常
// 不暴露)。同域 commitItemTx 与 RefreshKeptEqualSyncItemCAS 均两段式
// (rowsAffectedOne),本钉把 setItemStateTx 钉进同一纪律:意图行消失后的
// 非 SYNCED 态写入必须 typed 拒绝,绝不静默成功。
//
// naslo-dtfh 补两腿:setRunCoverageTx(批界 checkpoint)与
// markHeadUnknownTx 同样不得吞掉 0 行——长 apply 的进度事实与「头已标
// 不可用」绝不被静默当成功。

import (
	"context"
	"database/sql"
	"testing"

	"naslo/internal/errs"
)

// TestSetItemStateTxRefusesVanishedRow:意图行先行(三段式第一段)后行
// 消失,setItemStateTx 的 0 行 UPDATE 必须 typed RESOURCE_VERSION_CONFLICT
// 上抛——0 行绝不是成功(rowsAffectedOne 两段式语义)。
func TestSetItemStateTxRefusesVanishedRow(t *testing.T) {
	f := newEngineFixture(t)
	ctx := context.Background()
	job := f.createJob("state-vanish", "data", "mirror")

	err := f.db.Mutate(ctx, func(tx *sql.Tx) error {
		if err := upsertItemPreparedTx(tx, job, "data/a.txt", "act-vanish",
			"src-ident", "v-s", "dst-ident", fakeDigest([]byte("alpha")), nowUTC()); err != nil {
			return err
		}
		// 意图行消失(存储异常/外部删除面):随后的状态写入不得静默成功。
		if _, err := tx.Exec(`DELETE FROM sync_items WHERE job_uid = ? AND path_key = ?`,
			job, "data/a.txt"); err != nil {
			return err
		}
		return setItemStateTx(tx, job, "data/a.txt", ItemFailed, nowUTC())
	})
	if err == nil {
		t.Fatal("setItemStateTx on a vanished row returned nil — a 0-row update was swallowed as success")
	}
	if !errs.Is(err, errs.CodeVersionConflict) {
		t.Fatalf("setItemStateTx on a vanished row = %v, want typed %s", err, errs.CodeVersionConflict)
	}
}

// TestSetRunCoverageTxRefusesVanishedRow(naslo-dtfh):run 行消失后,
// 批界 checkpoint 的 0 行 UPDATE 必须 typed RESOURCE_VERSION_CONFLICT 上抛
// ——长 apply 的进度事实绝不无声丢失。
func TestSetRunCoverageTxRefusesVanishedRow(t *testing.T) {
	f := newEngineFixture(t)
	ctx := context.Background()
	job := f.createJob("cov-vanish", "data", "mirror")

	err := f.db.Mutate(ctx, func(tx *sql.Tx) error {
		if err := insertRunTx(tx, RunRow{UID: "run-cov-vanish", JobUID: job, State: RunApplying,
			Coverage:  RunCoverage{DeletionBudgetLeft: DeletionBudget},
			CreatedAt: nowUTC()}); err != nil {
			return err
		}
		// run 行消失(存储异常/外部删除面):随后的批界 checkpoint 不得静默成功。
		if _, err := tx.Exec(`DELETE FROM sync_runs WHERE uid = ?`, "run-cov-vanish"); err != nil {
			return err
		}
		return setRunCoverageTx(tx, "run-cov-vanish", RunCoverage{Created: 1})
	})
	if err == nil {
		t.Fatal("setRunCoverageTx on a vanished run returned nil — the 0-row checkpoint was swallowed as success")
	}
	if !errs.Is(err, errs.CodeVersionConflict) {
		t.Fatalf("setRunCoverageTx on a vanished run = %v, want typed %s", err, errs.CodeVersionConflict)
	}
}

// TestMarkHeadUnknownTxRefusesAbsentHead(naslo-dtfh):WHERE(job_uid,head)
// 不命中时,markHeadUnknownTx 的 0 行 UPDATE 必须 typed 上抛——「头已标
// 不可用」的事实绝不被静默当成功(0 行不是成功)。
func TestMarkHeadUnknownTxRefusesAbsentHead(t *testing.T) {
	f := newEngineFixture(t)
	ctx := context.Background()
	job := f.createJob("head-vanish", "data", "mirror")

	err := f.db.Mutate(ctx, func(tx *sql.Tx) error {
		if err := insertHeadTx(tx, HeadRecord{JobUID: job, Head: "head-real",
			FilterRevision: 1, Validity: HeadValid, RecordedAt: nowUTC()}); err != nil {
			return err
		}
		// 从未记录过的头:WHERE 不匹配的 0 行 UPDATE 必须 typed 拒绝。
		return markHeadUnknownTx(tx, job, "head-never-recorded", nowUTC())
	})
	if err == nil {
		t.Fatal("markHeadUnknownTx on an absent head returned nil — the 0-row update was swallowed as success")
	}
	if !errs.Is(err, errs.CodeVersionConflict) {
		t.Fatalf("markHeadUnknownTx on an absent head = %v, want typed %s", err, errs.CodeVersionConflict)
	}
}
