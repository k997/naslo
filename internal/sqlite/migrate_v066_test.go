package sqlite

// v066 storage_destroy_attempts(空间销毁在途尝试台账,naslo-8dct.13)
// 的验收钉测:迁移后置条件(表 + 部分唯一索引在场,升级路径零迁移行)、
// CHECK 闭词表(状态词/id/空间词形/锚宽/JSON 数组/定宽时刻)、一空间至多
// 一条 RUNNING 的部分唯一索引占用,以及查询层 RowsAffected 两段式与三态
// 语义——写成功必 n==1;CAS 输家 n==0 且行值零漂移(可观察的拒绝,不是
// 静默成功);行缺席 = sql.ErrNoRows(NOT_FOUND),永不当成功。

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"naslo/internal/errs"
	"naslo/internal/jsonx"
	"naslo/internal/sqlite/opdb"
)

// v066AttemptID 词形合身:id GLOB 'datt-*' 且定长 27(5 前缀 + 22 主体)。
func v066AttemptID(n int) string { return fmt.Sprintf("datt-%022d", n) }

// v066SpaceUID 词形合身:space_uid GLOB 'spc-*' 且定长 26(4 前缀 + 22 主体)。
func v066SpaceUID(n int) string { return fmt.Sprintf("spc-%022d", n) }

// v066Anchor 定宽 64:决策锚是 sha256 hex。
func v066Anchor() string { return strings.Repeat("a", 64) }

func v066MembersJSON() string {
	return `[{"majorMinor":"8:16","serial":"SER-816","sizeBytes":1024}]`
}

func v066InsertParams(id, spaceUID, state string) opdb.InsertStorageDestroyAttemptParams {
	at := jsonx.FormatTime(time.Date(2026, 10, 18, 0, 0, 0, 0, time.UTC))
	return opdb.InsertStorageDestroyAttemptParams{
		ID:          id,
		SpaceUid:    spaceUID,
		Anchor:      v066Anchor(),
		FsUuid:      "11111111-2222-3333-4444-555555555555",
		Provider:    "btrfs",
		MembersJson: v066MembersJSON(),
		WipedJson:   `[]`,
		State:       state,
		CreatedAt:   at,
		UpdatedAt:   at,
	}
}

// insertV066Attempt 走 opdb API 两段式:err 先上抛,n!=1 是不变量违反。
func insertV066Attempt(t *testing.T, db *DB, arg opdb.InsertStorageDestroyAttemptParams) {
	t.Helper()
	err := db.Mutate(context.Background(), func(tx *sql.Tx) error {
		n, err := opdb.New(tx).InsertStorageDestroyAttempt(context.Background(), arg)
		if err != nil {
			return err
		}
		if n != 1 {
			return errsInternal(fmt.Sprintf("insert affected %d rows, want 1", n))
		}
		return nil
	})
	if err != nil {
		t.Fatalf("insert destroy attempt %s: %v", arg.ID, err)
	}
}

// TestV066FreshBootstrapCarriesDestroyAttemptLedger pins the migration
// postcondition on a fresh bootstrap: table and partial index exist, the
// ledger starts empty (Open 已按 VerifySQL 观察过,这里显式再读一遍)。
func TestV066FreshBootstrapCarriesDestroyAttemptLedger(t *testing.T) {
	db := mustOpenFresh(t, t.TempDir())
	defer db.Close()
	ctx := context.Background()
	if err := db.Read(ctx, func(q Querier) error {
		var tables, indexes, rows int
		if err := q.QueryRowContext(ctx, `SELECT count(*) FROM sqlite_master WHERE type='table' AND name='storage_destroy_attempts'`).Scan(&tables); err != nil {
			return err
		}
		if err := q.QueryRowContext(ctx, `SELECT count(*) FROM sqlite_master WHERE type='index' AND name='idx_storage_destroy_attempts_open'`).Scan(&indexes); err != nil {
			return err
		}
		if err := q.QueryRowContext(ctx, `SELECT count(*) FROM storage_destroy_attempts`).Scan(&rows); err != nil {
			return err
		}
		if tables != 1 || indexes != 1 || rows != 0 {
			t.Fatalf("v066 postcondition: tables=%d indexes=%d rows=%d, want 1/1/0", tables, indexes, rows)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

// TestV066UpgradeAddsEmptyLedgerAndCarriesMountRows pins the upgrade path:
// v65 库升级后台账空表在场、既有挂载行零漂移(新建空表迁移不得顺手改
// 别人的行)。
func TestV066UpgradeAddsEmptyLedgerAndCarriesMountRows(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "v65.db")
	restore := withChain(t, chainPrefix(t, 65))
	db := mustOpen(t, Config{Path: path, Bootstrap: true})
	ts := jsonx.FormatTime(time.Date(2026, 10, 17, 0, 0, 0, 0, time.UTC))
	seed := []string{
		`INSERT INTO mount_records (id,space_id,device,mount_point,fs_type,options,state,backup_path,created_at,updated_at)` +
			` VALUES ('mnt-v066-a','spc-old','/dev/sda1','/srv/spc/old','btrfs','defaults','APPLIED','/var/backups/a','` + ts + `','` + ts + `')`,
		`INSERT INTO mount_records (id,space_id,device,mount_point,fs_type,options,state,backup_path,created_at,updated_at)` +
			` VALUES ('mnt-v066-b','spc-old','/dev/sdb1','/srv/spc/old2','ext4','defaults','REMOVED','','` + ts + `','` + ts + `')`,
	}
	if err := db.Mutate(ctx, func(tx *sql.Tx) error {
		for _, stmt := range seed {
			if _, err := tx.ExecContext(ctx, stmt); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatalf("seed v65 mount rows: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close v65 database: %v", err)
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
		var ledgerRows int
		if err := q.QueryRowContext(ctx, `SELECT count(*) FROM storage_destroy_attempts`).Scan(&ledgerRows); err != nil {
			return err
		}
		if ledgerRows != 0 {
			t.Fatalf("upgrade invented %d ledger rows, want empty", ledgerRows)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	var carried int
	if err := upgraded.Read(ctx, func(q Querier) error {
		return q.QueryRowContext(ctx, `SELECT count(*) FROM mount_records WHERE id IN ('mnt-v066-a','mnt-v066-b')`).Scan(&carried)
	}); err != nil {
		t.Fatal(err)
	}
	if carried != 2 {
		t.Fatalf("carried mount rows = %d, want 2 (升级不动既有行)", carried)
	}
}

// TestV066DestroyAttemptClosedVocabulary pins the CHECK closed vocabulary:
// 词表外的行一律拒收(确定性失败,不重试不降级)。
func TestV066DestroyAttemptClosedVocabulary(t *testing.T) {
	db := mustOpenFresh(t, t.TempDir())
	defer db.Close()
	ctx := context.Background()

	// 合规行先落一条:证明拒收不是表不可写。
	insertV066Attempt(t, db, v066InsertParams(v066AttemptID(1), v066SpaceUID(1), "RUNNING"))

	at := jsonx.FormatTime(time.Date(2026, 10, 18, 0, 0, 0, 0, time.UTC))
	const tmpl = `INSERT INTO storage_destroy_attempts ` +
		`(id,space_uid,anchor,fs_uuid,provider,members_json,wiped_json,state,created_at,updated_at)` +
		` VALUES (%s)`
	values := func(id, spaceUID, anchor, members, wiped, state, createdAt string) string {
		return fmt.Sprintf("'%s','%s','%s','fs-uuid','btrfs','%s','%s','%s','%s','%s'",
			id, spaceUID, anchor, members, wiped, state, createdAt, at)
	}
	rejects := []struct {
		name   string
		values string
	}{
		{"state outside vocabulary", values(v066AttemptID(10), v066SpaceUID(10), v066Anchor(), `[1]`, `[]`, "BOGUS", at)},
		{"id prefix outside vocabulary", values("xatt-0000000000000000000001", v066SpaceUID(10), v066Anchor(), `[1]`, `[]`, "RUNNING", at)},
		{"id short body", values("datt-short", v066SpaceUID(10), v066Anchor(), `[1]`, `[]`, "RUNNING", at)},
		{"space prefix outside vocabulary", values(v066AttemptID(10), "acc-0000000000000000000001", v066Anchor(), `[1]`, `[]`, "RUNNING", at)},
		{"space short body", values(v066AttemptID(10), "spc-short", v066Anchor(), `[1]`, `[]`, "RUNNING", at)},
		{"anchor not 64 wide", values(v066AttemptID(10), v066SpaceUID(10), strings.Repeat("a", 63), `[1]`, `[]`, "RUNNING", at)},
		{"members not a json array", values(v066AttemptID(10), v066SpaceUID(10), v066Anchor(), `"8:16"`, `[]`, "RUNNING", at)},
		{"members not json", values(v066AttemptID(10), v066SpaceUID(10), v066Anchor(), `8:16`, `[]`, "RUNNING", at)},
		{"wiped not a json array", values(v066AttemptID(10), v066SpaceUID(10), v066Anchor(), `[1]`, `{"a":1}`, "RUNNING", at)},
		{"timestamp not 30 wide", values(v066AttemptID(10), v066SpaceUID(10), v066Anchor(), `[1]`, `[]`, "RUNNING", "2026-10-18T00:00:00Z")},
	}
	for _, bad := range rejects {
		err := db.Mutate(ctx, func(tx *sql.Tx) error {
			_, err := tx.ExecContext(ctx, tmpl+bad.values)
			return err
		})
		if err == nil {
			t.Errorf("v066 accepted %s outside its checks", bad.name)
		}
	}
}

// TestV066DestroyAttemptOpenOccupancyPerSpace pins the partial unique index:
// 一空间至多一条 RUNNING(开放尝试占用);SETTLED 留痕不受唯一约束,新链
// 起跑替换旧 RUNNING 行成立;占用按空间隔离,不全局封死。
func TestV066DestroyAttemptOpenOccupancyPerSpace(t *testing.T) {
	db := mustOpenFresh(t, t.TempDir())
	defer db.Close()
	ctx := context.Background()

	insertV066Attempt(t, db, v066InsertParams(v066AttemptID(1), v066SpaceUID(1), "RUNNING"))

	// 同空间第二条 RUNNING:唯一部分索引拒收,typed 映射为 AlreadyExists。
	err := db.Mutate(ctx, func(tx *sql.Tx) error {
		_, err := opdb.New(tx).InsertStorageDestroyAttempt(ctx, v066InsertParams(v066AttemptID(2), v066SpaceUID(1), "RUNNING"))
		if err != nil {
			return err
		}
		return nil
	})
	if err == nil {
		t.Fatal("second RUNNING attempt for one space was accepted")
	}
	if mapped := MapUnique(err, "space 1 already has an open destroy attempt"); !errs.Is(mapped, errs.CodeAlreadyExists) {
		t.Fatalf("open-occupancy violation mapped to %v, want CodeAlreadyExists", mapped)
	}

	// 换空间并行尝试不受影响。
	insertV066Attempt(t, db, v066InsertParams(v066AttemptID(3), v066SpaceUID(2), "RUNNING"))

	// 旧行 SETTLE 后同空间可起新链(替换腿);SETTLED 留痕可多条。
	settleV066(t, db, v066AttemptID(1))
	insertV066Attempt(t, db, v066InsertParams(v066AttemptID(4), v066SpaceUID(1), "RUNNING"))
	insertV066Attempt(t, db, v066InsertParams(v066AttemptID(5), v066SpaceUID(1), "SETTLED"))
}

// settleV066 两段式结算:err 先上抛,n!=1 是不变量违反。
func settleV066(t *testing.T, db *DB, id string) {
	t.Helper()
	err := db.Mutate(context.Background(), func(tx *sql.Tx) error {
		n, err := opdb.New(tx).SettleStorageDestroyAttemptCAS(context.Background(),
			opdb.SettleStorageDestroyAttemptCASParams{
				ID:        id,
				UpdatedAt: jsonx.FormatTime(time.Date(2026, 10, 19, 0, 0, 0, 0, time.UTC)),
			})
		if err != nil {
			return err
		}
		if n != 1 {
			return errsInternal(fmt.Sprintf("settle affected %d rows, want 1", n))
		}
		return nil
	})
	if err != nil {
		t.Fatalf("settle %s: %v", id, err)
	}
}

// TestV066DestroyAttemptLifecycleSemantics pins the query-layer three-state
// semantics end to end: RUNNING 可续作(进度 CAS 认账)、SETTLED 终态不可逆
// (CAS 输家 n==0 且行值零漂移)、行缺席 = sql.ErrNoRows 而非成功、历史行
// 无删路(RUNNING 删除腿碰不到 SETTLED)。
func TestV066DestroyAttemptLifecycleSemantics(t *testing.T) {
	db := mustOpenFresh(t, t.TempDir())
	defer db.Close()
	ctx := context.Background()
	const space = 1

	// 行缺席三态:未起跑 = NOT_FOUND,不是空成功。
	if err := db.Read(ctx, func(q Querier) error {
		_, err := opdb.New(ReadOnly{Querier: q}).GetOpenStorageDestroyAttempt(ctx, v066SpaceUID(space))
		return err
	}); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("open attempt on untouched space = %v, want sql.ErrNoRows", err)
	}

	insertV066Attempt(t, db, v066InsertParams(v066AttemptID(1), v066SpaceUID(space), "RUNNING"))

	// 起跑行可按空间读回,词段逐一对上。
	var opened opdb.GetOpenStorageDestroyAttemptRow
	if err := db.Read(ctx, func(q Querier) error {
		var err error
		opened, err = opdb.New(ReadOnly{Querier: q}).GetOpenStorageDestroyAttempt(ctx, v066SpaceUID(space))
		return err
	}); err != nil {
		t.Fatalf("read open attempt: %v", err)
	}
	arg := v066InsertParams(v066AttemptID(1), v066SpaceUID(space), "RUNNING")
	if opened.Uid != arg.ID || opened.SpaceUid != arg.SpaceUid || opened.Anchor != arg.Anchor ||
		opened.FsUuid != arg.FsUuid || opened.Provider != arg.Provider ||
		opened.MembersJson != arg.MembersJson || opened.WipedJson != arg.WipedJson ||
		opened.State != "RUNNING" || opened.CreatedAt != arg.CreatedAt {
		t.Fatalf("open attempt drifted: %+v", opened)
	}

	// 进度认账:RUNNING 行 CAS 记账 n==1,updated_at 前移,created_at 钉死。
	wipedAt := jsonx.FormatTime(time.Date(2026, 10, 18, 1, 0, 0, 0, time.UTC))
	err := db.Mutate(ctx, func(tx *sql.Tx) error {
		n, err := opdb.New(tx).RecordStorageDestroyAttemptWiped(ctx, opdb.RecordStorageDestroyAttemptWipedParams{
			WipedJson: `["8:16"]`, UpdatedAt: wipedAt, ID: v066AttemptID(1),
		})
		if err != nil {
			return err
		}
		if n != 1 {
			return errsInternal(fmt.Sprintf("record wiped affected %d rows, want 1", n))
		}
		return nil
	})
	if err != nil {
		t.Fatalf("record wiped: %v", err)
	}

	// 结算:RUNNING→SETTLED 一次性 CAS n==1。
	settledAt := jsonx.FormatTime(time.Date(2026, 10, 18, 2, 0, 0, 0, time.UTC))
	err = db.Mutate(ctx, func(tx *sql.Tx) error {
		n, err := opdb.New(tx).SettleStorageDestroyAttemptCAS(ctx, opdb.SettleStorageDestroyAttemptCASParams{
			UpdatedAt: settledAt, ID: v066AttemptID(1),
		})
		if err != nil {
			return err
		}
		if n != 1 {
			return errsInternal(fmt.Sprintf("settle affected %d rows, want 1", n))
		}
		return nil
	})
	if err != nil {
		t.Fatalf("settle: %v", err)
	}

	// 终态后的一切写都 n==0:进度认账与重复结算都是 CAS 输家,且行值
	// 零漂移(拒绝可观察,不是静默成功)。
	err = db.Mutate(ctx, func(tx *sql.Tx) error {
		q := opdb.New(tx)
		if n, err := q.RecordStorageDestroyAttemptWiped(ctx, opdb.RecordStorageDestroyAttemptWipedParams{
			WipedJson: `["8:16","8:32"]`, UpdatedAt: wipedAt, ID: v066AttemptID(1),
		}); err != nil {
			return err
		} else if n != 0 {
			return errsInternal(fmt.Sprintf("post-settle wiped recorded %d rows, want 0", n))
		}
		if n, err := q.SettleStorageDestroyAttemptCAS(ctx, opdb.SettleStorageDestroyAttemptCASParams{
			UpdatedAt: settledAt, ID: v066AttemptID(1),
		}); err != nil {
			return err
		} else if n != 0 {
			return errsInternal(fmt.Sprintf("double settle affected %d rows, want 0", n))
		}
		// RUNNING 删除腿碰不到 SETTLED 历史行:n==0 且行还在。
		if n, err := q.DeleteRunningStorageDestroyAttempt(ctx, v066SpaceUID(space)); err != nil {
			return err
		} else if n != 0 {
			return errsInternal(fmt.Sprintf("delete-running on settled space affected %d rows, want 0", n))
		}
		return nil
	})
	if err != nil {
		t.Fatalf("post-settle refusals: %v", err)
	}
	var settled opdb.GetStorageDestroyAttemptRow
	if err := db.Read(ctx, func(q Querier) error {
		var err error
		settled, err = opdb.New(ReadOnly{Querier: q}).GetStorageDestroyAttempt(ctx, v066AttemptID(1))
		return err
	}); err != nil {
		t.Fatalf("read settled row: %v", err)
	}
	if settled.State != "SETTLED" || settled.WipedJson != `["8:16"]` || settled.UpdatedAt != settledAt {
		t.Fatalf("settled row drifted: %+v", settled)
	}

	// GetOpen 只认 RUNNING:SETTLED 行不占开放占用,读回是 NOT_FOUND。
	if err := db.Read(ctx, func(q Querier) error {
		_, err := opdb.New(ReadOnly{Querier: q}).GetOpenStorageDestroyAttempt(ctx, v066SpaceUID(space))
		return err
	}); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("open read on settled space = %v, want sql.ErrNoRows", err)
	}

	// 新链起跑 → RUNNING 删除腿清场 n==1,清场后按空间与按 id 都是缺席。
	insertV066Attempt(t, db, v066InsertParams(v066AttemptID(2), v066SpaceUID(space), "RUNNING"))
	err = db.Mutate(ctx, func(tx *sql.Tx) error {
		n, err := opdb.New(tx).DeleteRunningStorageDestroyAttempt(ctx, v066SpaceUID(space))
		if err != nil {
			return err
		}
		if n != 1 {
			return errsInternal(fmt.Sprintf("delete running affected %d rows, want 1", n))
		}
		return nil
	})
	if err != nil {
		t.Fatalf("delete running: %v", err)
	}
	if err := db.Read(ctx, func(q Querier) error {
		if _, err := opdb.New(ReadOnly{Querier: q}).GetOpenStorageDestroyAttempt(ctx, v066SpaceUID(space)); !errors.Is(err, sql.ErrNoRows) {
			t.Errorf("open read after delete = %v, want sql.ErrNoRows", err)
		}
		if _, err := opdb.New(ReadOnly{Querier: q}).GetStorageDestroyAttempt(ctx, v066AttemptID(2)); !errors.Is(err, sql.ErrNoRows) {
			t.Errorf("id read after delete = %v, want sql.ErrNoRows", err)
		}
		// 历史行仍在:删除腿不波及。
		if _, err := opdb.New(ReadOnly{Querier: q}).GetStorageDestroyAttempt(ctx, v066AttemptID(1)); err != nil {
			t.Errorf("settled history row vanished: %v", err)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}
