package sqlite

// v068 operations.claim_epoch(claim 周期身份,naslo-ggxo)的验收钉测:
// fresh 列在场、新行缺省 0、CHECK 拒负值;升级路径 v67 库既有行回填 0 零
// 漂移;查询层钉死 claim_epoch 的唯一写入方——operations.sql 六个 revision
// 推进点逐一分类:ClaimQueuedOperation(认领迁移)推进 +1,
// WriteOperationTerminalCas / RequeueOperationCas / InterruptOperationCas /
// ConfirmOperation / SetOperationProgress 一律不碰(上一稿裸 revision 钉把
// 同周期 progress/confirm 推进误判异周期,restore 五测确定性红的根因)。

import (
	"context"
	"database/sql"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"naslo/internal/jsonx"
	"naslo/internal/sqlite/opdb"
)

// v068OpInsert 走 opdb API 插入一条操作行(claim_epoch 不在插入列清单,
// 吃列缺省 0),两段式:err 先上抛,n!=1 是不变量违反。
func v068OpInsert(t *testing.T, db *DB, arg opdb.InsertOperationParams) {
	t.Helper()
	err := db.Mutate(context.Background(), func(tx *sql.Tx) error {
		n, err := opdb.New(tx).InsertOperation(context.Background(), arg)
		if err != nil {
			return err
		}
		if n != 1 {
			return errsInternal(fmt.Sprintf("insert affected %d rows, want 1", n))
		}
		return nil
	})
	if err != nil {
		t.Fatalf("insert operation %s: %v", arg.ID, err)
	}
}

func v068OpParams(id, target, state, danger, confirm string) opdb.InsertOperationParams {
	at := jsonx.FormatTime(time.Date(2026, 10, 19, 0, 0, 0, 0, time.UTC))
	return opdb.InsertOperationParams{
		ID:                  id,
		Kind:                "sync",
		Target:              target,
		ConflictDomainsJson: `[]`,
		ParamsJson:          `{}`,
		State:               state,
		Danger:              danger,
		ConfirmState:        confirm,
		IdempotencyKey:      sql.NullString{},
		RequestHash:         "aa",
		CreatedAt:           at,
		UpdatedAt:           at,
		StartedAt:           sql.NullString{},
		Subject:             "usr-v068",
	}
}

// v068Epoch 读回一行行 claim_epoch。
func v068Epoch(t *testing.T, db *DB, id string) int64 {
	t.Helper()
	var epoch int64
	if err := db.Read(context.Background(), func(q Querier) error {
		return q.QueryRowContext(context.Background(),
			`SELECT claim_epoch FROM operations WHERE id = ?`, id).Scan(&epoch)
	}); err != nil {
		t.Fatalf("read claim_epoch of %s: %v", id, err)
	}
	return epoch
}

// TestV068FreshBootstrapCarriesClaimEpoch pins the fresh path: the column
// exists (Open 已按 VerifySQL 观察过,这里显式再读),新行吃缺省 0,CHECK
// 拒绝负值(唯一写入方是认领迁移的 +1,DDL 兜底)。
func TestV068FreshBootstrapCarriesClaimEpoch(t *testing.T) {
	db := mustOpenFresh(t, t.TempDir())
	defer db.Close()
	ctx := context.Background()

	var columns int
	if err := db.Read(ctx, func(q Querier) error {
		return q.QueryRowContext(ctx,
			`SELECT count(*) FROM pragma_table_info('operations') WHERE name = 'claim_epoch'`).Scan(&columns)
	}); err != nil {
		t.Fatal(err)
	}
	if columns != 1 {
		t.Fatalf("claim_epoch column count = %d, want 1", columns)
	}

	v068OpInsert(t, db, v068OpParams("op-v068-def", "pool-v068", "queued", "NORMAL", "NOT_REQUIRED"))
	if got := v068Epoch(t, db, "op-v068-def"); got != 0 {
		t.Fatalf("fresh row claim_epoch = %d, want 0 (缺省)", got)
	}

	err := db.Mutate(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx,
			`INSERT INTO operations (id,kind,target,conflict_domains_json,params_json,state,danger,confirm_state,
			 progress_done,progress_total,result_json,request_hash,revision,created_at,updated_at,claim_epoch)
			 VALUES ('op-v068-neg','sync','pool-v068','[]','{}','queued','NORMAL','NOT_REQUIRED',0,0,'null','aa',1,
			 '2026-10-19T00:00:00.000000000Z','2026-10-19T00:00:00.000000000Z',-1)`)
		return err
	})
	if err == nil {
		t.Fatal("negative claim_epoch accepted, CHECK missing")
	}
}

// TestV068UpgradeCarriesRowsAtEpochZero pins the upgrade path: v67 库既有
// 行零漂移回填 epoch 0(加列迁移不得顺手改别人的行),升级后认领迁移照常
// 铸造周期 1。
func TestV068UpgradeCarriesRowsAtEpochZero(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "v67.db")
	restore := withChain(t, chainPrefix(t, 67))
	db := mustOpen(t, Config{Path: path, Bootstrap: true})
	at := jsonx.FormatTime(time.Date(2026, 10, 18, 0, 0, 0, 0, time.UTC))
	seed := []string{
		`INSERT INTO operations (id,kind,target,conflict_domains_json,params_json,state,danger,confirm_state,
		 progress_done,progress_total,result_json,error_message,request_hash,revision,created_at,updated_at,subject)
		 VALUES ('op-v068-old1','sync','pool-old','[]','{}','running','NORMAL','NOT_REQUIRED',
		 2,5,'null','','aa',3,'` + at + `','` + at + `','usr-old')`,
		`INSERT INTO operations (id,kind,target,conflict_domains_json,params_json,state,danger,confirm_state,
		 progress_done,progress_total,result_json,error_message,request_hash,revision,created_at,updated_at,subject)
		 VALUES ('op-v068-old2','sync','pool-old2','[]','{}','succeeded','NORMAL','NOT_REQUIRED',
		 5,5,'{"ok":true}','','aa',4,'` + at + `','` + at + `','SYSTEM')`,
	}
	if err := db.Mutate(ctx, func(tx *sql.Tx) error {
		for _, stmt := range seed {
			if _, err := tx.ExecContext(ctx, stmt); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatalf("seed v67 operation rows: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close v67 database: %v", err)
	}
	restore()

	upgraded := mustOpen(t, Config{Path: path})
	defer upgraded.Close()
	if err := upgraded.Read(ctx, func(q Querier) error {
		var version int64
		if err := q.QueryRowContext(ctx, "SELECT schema_version FROM nas_meta WHERE singleton = 1").Scan(&version); err != nil {
			return err
		}
		if version != CurrentSchemaVersion() {
			t.Fatalf("schema_version = %d, want %d (链头随版本推进)", version, CurrentSchemaVersion())
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if got := v068Epoch(t, upgraded, "op-v068-old1"); got != 0 {
		t.Fatalf("carried running row claim_epoch = %d, want 0 (升级回填,不动既有行)", got)
	}
	if got := v068Epoch(t, upgraded, "op-v068-old2"); got != 0 {
		t.Fatalf("carried terminal row claim_epoch = %d, want 0", got)
	}

	// 升级后的库认领迁移照常铸造周期。
	if err := upgraded.Mutate(ctx, func(tx *sql.Tx) error {
		n, err := opdb.New(tx).ClaimQueuedOperation(ctx, opdb.ClaimQueuedOperationParams{
			StartedAt: sql.NullString{String: at, Valid: true},
			UpdatedAt: at,
			ID:        "op-v068-new",
		})
		if err != nil {
			return err
		}
		if n != 0 {
			return errsInternal(fmt.Sprintf("claim on absent row affected %d rows, want 0", n))
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	v068OpInsert(t, upgraded, v068OpParams("op-v068-new", "pool-new", "queued", "NORMAL", "NOT_REQUIRED"))
	if err := upgraded.Mutate(ctx, func(tx *sql.Tx) error {
		n, err := opdb.New(tx).ClaimQueuedOperation(ctx, opdb.ClaimQueuedOperationParams{
			StartedAt: sql.NullString{String: at, Valid: true},
			UpdatedAt: at,
			ID:        "op-v068-new",
		})
		if err != nil {
			return err
		}
		if n != 1 {
			return errsInternal(fmt.Sprintf("claim affected %d rows, want 1", n))
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if got := v068Epoch(t, upgraded, "op-v068-new"); got != 1 {
		t.Fatalf("post-upgrade first claim epoch = %d, want 1", got)
	}
}

// TestV068OnlyClaimAdvancesEpoch pins the classification of every revision
// writer in operations.sql at the query layer: 认领推进 claim_epoch,其余
// 五个 revision 推进点(seal / requeue / confirm / progress / terminal 写)
// 一律不碰。这是 naslo-ggxo 钉语义的完备性钉:多推进一个,同周期合法写
// 会被误拒(上一稿回归);少推进一个,死周期迟到写就能命中回收行。
func TestV068OnlyClaimAdvancesEpoch(t *testing.T) {
	db := mustOpenFresh(t, t.TempDir())
	defer db.Close()
	ctx := context.Background()
	at := jsonx.FormatTime(time.Date(2026, 10, 19, 0, 0, 0, 0, time.UTC))

	// DANGEROUS PENDING 行供 ConfirmOperation 腿;NORMAL 行走全周期。
	v068OpInsert(t, db, v068OpParams("op-v068-pend", "pool-pend", "queued", "DANGEROUS", "PENDING"))
	v068OpInsert(t, db, v068OpParams("op-v068-cycle", "pool-cycle", "queued", "NORMAL", "NOT_REQUIRED"))

	expectEpoch := func(id string, want int64, phase string) {
		t.Helper()
		if got := v068Epoch(t, db, id); got != want {
			t.Fatalf("%s: claim_epoch = %d, want %d", phase, got, want)
		}
	}
	mutateN := func(phase string, want int64, fn func(q *opdb.Queries) (int64, error)) {
		t.Helper()
		err := db.Mutate(ctx, func(tx *sql.Tx) error {
			n, err := fn(opdb.New(tx))
			if err != nil {
				return err
			}
			if n != want {
				return errsInternal(fmt.Sprintf("%s affected %d rows, want %d", phase, n, want))
			}
			return nil
		})
		if err != nil {
			t.Fatalf("%s: %v", phase, err)
		}
	}

	// ConfirmOperation(revision 推进点 :111):不碰 epoch。
	mutateN("confirm", 1, func(q *opdb.Queries) (int64, error) {
		return q.ConfirmOperation(ctx, opdb.ConfirmOperationParams{UpdatedAt: at, ID: "op-v068-pend"})
	})
	expectEpoch("op-v068-pend", 0, "confirm")

	// ClaimQueuedOperation(:81,认领迁移):唯一推进方,0→1。
	mutateN("claim 1", 1, func(q *opdb.Queries) (int64, error) {
		return q.ClaimQueuedOperation(ctx, opdb.ClaimQueuedOperationParams{
			StartedAt: sql.NullString{String: at, Valid: true}, UpdatedAt: at, ID: "op-v068-cycle"})
	})
	expectEpoch("op-v068-cycle", 1, "claim 1")

	// SetOperationProgress(:117):不碰 epoch。行已认领在周期 1(naslo-t9rc
	// 起本查询按写入方周期钉扎,claim_epoch=1 命中,写后 epoch 仍为 1)。
	mutateN("progress", 1, func(q *opdb.Queries) (int64, error) {
		return q.SetOperationProgress(ctx, opdb.SetOperationProgressParams{
			ProgressDone: 1, ProgressTotal: 2, UpdatedAt: at, ID: "op-v068-cycle", ClaimEpoch: 1})
	})
	expectEpoch("op-v068-cycle", 1, "progress")

	// InterruptOperationCas(:101,seal):不碰 epoch。
	mutateN("seal", 1, func(q *opdb.Queries) (int64, error) {
		return q.InterruptOperationCas(ctx, opdb.InterruptOperationCasParams{
			ErrorMessage: sql.NullString{String: "result unknown", Valid: true},
			UpdatedAt:    at, ID: "op-v068-cycle", State: "running"})
	})
	expectEpoch("op-v068-cycle", 1, "seal")

	// RequeueOperationCas(:96,settle-requeue):不碰 epoch。
	mutateN("requeue", 1, func(q *opdb.Queries) (int64, error) {
		return q.RequeueOperationCas(ctx, opdb.RequeueOperationCasParams{
			UpdatedAt: at, ID: "op-v068-cycle", State: "interrupted"})
	})
	expectEpoch("op-v068-cycle", 1, "requeue")

	// 再认领:新周期,1→2。
	mutateN("claim 2", 1, func(q *opdb.Queries) (int64, error) {
		return q.ClaimQueuedOperation(ctx, opdb.ClaimQueuedOperationParams{
			StartedAt: sql.NullString{String: at, Valid: true}, UpdatedAt: at, ID: "op-v068-cycle"})
	})
	expectEpoch("op-v068-cycle", 2, "claim 2")

	// WriteOperationTerminalCas(:90,终态写):不碰 epoch。
	mutateN("terminal", 1, func(q *opdb.Queries) (int64, error) {
		return q.WriteOperationTerminalCas(ctx, opdb.WriteOperationTerminalCasParams{
			ToState:      "succeeded",
			ResultJson:   sql.NullString{String: `{"ok":true}`, Valid: true},
			ErrorMessage: sql.NullString{},
			FinishedAt:   sql.NullString{String: at, Valid: true},
			UpdatedAt:    at, ID: "op-v068-cycle", FromState: "running"})
	})
	expectEpoch("op-v068-cycle", 2, "terminal")

	// 认领竞态输家(0 行):epoch 不动。
	mutateN("claim lost race", 0, func(q *opdb.Queries) (int64, error) {
		return q.ClaimQueuedOperation(ctx, opdb.ClaimQueuedOperationParams{
			StartedAt: sql.NullString{String: at, Valid: true}, UpdatedAt: at, ID: "op-v068-cycle"})
	})
	expectEpoch("op-v068-cycle", 2, "claim lost race")
}
