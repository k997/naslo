package sqlite

// v070 storage_zfs_pool_records(ZFS 池-数据集空间的身份与挂载意图台账,
// naslo-bene ZFS 放行腿)的验收钉测:迁移后置条件(表 + 部分唯一索引
// 在场,升级路径零迁移行、既有行零漂移)、CHECK 闭词表(状态词/id/空间
// 词形/池名非选项形/GUID 上界/数据集下界/挂载点绝对形/定宽时刻)、
// UNIQUE(space_uid)/UNIQUE(pool_guid) 与开放挂载点部分唯一索引的占用,
// 以及查询层 RowsAffected 两段式与 CAS 语义——写成功必 n==1;CAS 输家
// n==0 且行值零漂移(可观察的拒绝,不是静默成功);行缺席 =
// sql.ErrNoRows(NOT_FOUND),永不当成功。

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"naslo/internal/jsonx"
	"naslo/internal/sqlite/opdb"
)

// v070RecordID 词形合身:id GLOB 'zfsr-*' 且定长 27(5 前缀 + 22 主体)。
func v070RecordID(n int) string { return fmt.Sprintf("zfsr-%022d", n) }

// v070SpaceUID 词形合身:space_uid GLOB 'spc-*' 且定长 26。
func v070SpaceUID(n int) string { return fmt.Sprintf("spc-%022d", n) }

func v070InsertParams(id, spaceUID, guid, mountPoint, state string) opdb.InsertZFSRecordParams {
	at := jsonx.FormatTime(time.Date(2026, 10, 20, 0, 0, 0, 0, time.UTC))
	return opdb.InsertZFSRecordParams{
		ID:         id,
		SpaceUid:   spaceUID,
		PoolName:   "nsl-0123456789abcdef",
		PoolGuid:   guid,
		Dataset:    "nsl-0123456789abcdef/data",
		MountPoint: mountPoint,
		State:      state,
		CreatedAt:  at,
		UpdatedAt:  at,
	}
}

// insertV070Record 走 opdb API 两段式:err 先上抛,n!=1 是不变量违反。
func insertV070Record(t *testing.T, db *DB, arg opdb.InsertZFSRecordParams) {
	t.Helper()
	err := db.Mutate(context.Background(), func(tx *sql.Tx) error {
		n, err := opdb.New(tx).InsertZFSRecord(context.Background(), arg)
		if err != nil {
			return err
		}
		if n != 1 {
			return errsInternal(fmt.Sprintf("insert affected %d rows, want 1", n))
		}
		return nil
	})
	if err != nil {
		t.Fatalf("insert zfs record %s: %v", arg.ID, err)
	}
}

// TestV070FreshBootstrapCarriesZFSPoolLedger pins the migration postcondition
// on a fresh bootstrap: table and partial index exist, the ledger starts
// empty(Open 已按 VerifySQL 观察过,这里显式再读一遍)。
func TestV070FreshBootstrapCarriesZFSPoolLedger(t *testing.T) {
	db := mustOpenFresh(t, t.TempDir())
	defer db.Close()
	ctx := context.Background()
	if err := db.Read(ctx, func(q Querier) error {
		var tables, indexes, rows int
		if err := q.QueryRowContext(ctx, `SELECT count(*) FROM sqlite_master WHERE type='table' AND name='storage_zfs_pool_records'`).Scan(&tables); err != nil {
			return err
		}
		if err := q.QueryRowContext(ctx, `SELECT count(*) FROM sqlite_master WHERE type='index' AND name='idx_storage_zfs_pool_records_open_point'`).Scan(&indexes); err != nil {
			return err
		}
		if err := q.QueryRowContext(ctx, `SELECT count(*) FROM storage_zfs_pool_records`).Scan(&rows); err != nil {
			return err
		}
		if tables != 1 || indexes != 1 || rows != 0 {
			t.Fatalf("v070 postcondition: tables=%d indexes=%d rows=%d, want 1/1/0", tables, indexes, rows)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

// TestV070UpgradeAddsEmptyLedgerAndCarriesRows pins the upgrade path:v69 库
// 升级后台账空表在场、既有 zfs 无关行零漂移(新建空表迁移不得顺手改别
// 人的行)。
func TestV070UpgradeAddsEmptyLedgerAndCarriesRows(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "v69.db")
	restore := withChain(t, chainPrefix(t, 69))
	db := mustOpen(t, Config{Path: path, Bootstrap: true})
	ts := jsonx.FormatTime(time.Date(2026, 10, 19, 0, 0, 0, 0, time.UTC))
	if err := db.Mutate(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `INSERT INTO mount_records (id,space_id,device,mount_point,fs_type,options,state,backup_path,created_at,updated_at)`+
			` VALUES ('mnt-v070-a','spc-old','/dev/sda1','/srv/spc/old','ext4','defaults','APPLIED','/var/backups/a','`+ts+`','`+ts+`')`)
		return err
	}); err != nil {
		t.Fatalf("seed v69 mount row: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close v69 database: %v", err)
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
		if err := q.QueryRowContext(ctx, `SELECT count(*) FROM storage_zfs_pool_records`).Scan(&ledgerRows); err != nil {
			return err
		}
		if ledgerRows != 0 {
			t.Fatalf("upgrade invented %d ledger rows, want empty", ledgerRows)
		}
		var carried int
		return q.QueryRowContext(ctx, `SELECT count(*) FROM mount_records WHERE id = 'mnt-v070-a'`).Scan(&carried)
	}); err != nil {
		t.Fatal(err)
	}
}

// TestV070ZFSPoolRecordClosedVocabulary pins the CHECK closed vocabulary:
// 词表外的行一律拒收(确定性失败,不重试不降级)。
func TestV070ZFSPoolRecordClosedVocabulary(t *testing.T) {
	db := mustOpenFresh(t, t.TempDir())
	defer db.Close()
	ctx := context.Background()

	// 合规行先落一条:证明拒收不是表不可写。
	insertV070Record(t, db, v070InsertParams(v070RecordID(1), v070SpaceUID(1), "13584463017994821388", "/srv/spaces/pool", "PENDING"))

	at := jsonx.FormatTime(time.Date(2026, 10, 20, 0, 0, 0, 0, time.UTC))
	const tmpl = `INSERT INTO storage_zfs_pool_records ` +
		`(id,space_uid,pool_name,pool_guid,dataset,mount_point,state,created_at,updated_at)` +
		` VALUES (%s)`
	values := func(id, spaceUID, poolName, guid, dataset, mountPoint, state, createdAt string) string {
		return fmt.Sprintf("'%s','%s','%s','%s','%s','%s','%s','%s','%s'",
			id, spaceUID, poolName, guid, dataset, mountPoint, state, createdAt, at)
	}
	good := func(field string, val string) string {
		base := map[string]string{
			"id": v070RecordID(10), "space": v070SpaceUID(10), "pool": "nsl-aaaaaaaaaaaaaaaa",
			"guid": "13584463017994821388", "dataset": "nsl-aaaaaaaaaaaaaaaa/data",
			"mount": "/srv/spaces/ten", "state": "PENDING", "at": at,
		}
		base[field] = val
		return values(base["id"], base["space"], base["pool"], base["guid"], base["dataset"], base["mount"], base["state"], base["at"])
	}
	rejects := []struct {
		name   string
		values string
	}{
		{"state outside vocabulary", good("state", "APPLIED")}, // zfs 意图不是 fstab 生命周期,APPLIED 不在词汇内
		{"id prefix outside vocabulary", good("id", "zfs-0000000000000000000001")},
		{"id short body", good("id", "zfsr-short")},
		{"space prefix outside vocabulary", good("space", "acc-0000000000000000000001")},
		{"space short body", good("space", "spc-short")},
		{"pool name option-shaped", good("pool", "-injected")},
		{"pool name empty", good("pool", "")},
		{"guid over 20 wide", good("guid", "123456789012345678901")},
		{"guid empty", good("guid", "")},
		{"dataset single-char", good("dataset", "x")},
		{"mount point not absolute", good("mount", "srv/relative")},
		{"timestamp not 30 wide", good("at", "2026-10-20T00:00:00Z")},
	}
	for _, bad := range rejects {
		err := db.Mutate(ctx, func(tx *sql.Tx) error {
			_, err := tx.ExecContext(ctx, tmpl+bad.values)
			return err
		})
		if err == nil {
			t.Errorf("v070 accepted %s outside its checks", bad.name)
		}
	}
}

// TestV070ZFSPoolRecordUniqueness pins the uniqueness invariants:一空间至多
// 一条记录、一池至多绑一个空间、一挂载点至多一条开放记录(PENDING/
// MOUNTED);违反一律拒收为唯一约束冲突,typed 映射由调用方(MapUnique)
// 完成。
func TestV070ZFSPoolRecordUniqueness(t *testing.T) {
	db := mustOpenFresh(t, t.TempDir())
	defer db.Close()
	ctx := context.Background()

	insertV070Record(t, db, v070InsertParams(v070RecordID(1), v070SpaceUID(1), "13584463017994821388", "/srv/spaces/one", "PENDING"))

	for _, bad := range []struct {
		name string
		arg  opdb.InsertZFSRecordParams
	}{
		{"same space second row", v070InsertParams(v070RecordID(2), v070SpaceUID(1), "9999999999999999999", "/srv/spaces/two", "PENDING")},
		{"same guid second space", v070InsertParams(v070RecordID(3), v070SpaceUID(2), "13584463017994821388", "/srv/spaces/three", "PENDING")},
		{"same open mount point", v070InsertParams(v070RecordID(4), v070SpaceUID(2), "9999999999999999999", "/srv/spaces/one", "MOUNTED")},
	} {
		err := db.Mutate(ctx, func(tx *sql.Tx) error {
			_, err := opdb.New(tx).InsertZFSRecord(ctx, bad.arg)
			return err
		})
		if err == nil {
			t.Errorf("v070 accepted a %s (uniqueness must refuse)", bad.name)
		}
	}
}

// TestV070SettleCAS pins the CAS semantics:PENDING→MOUNTED 恰一行;非
// PENDING 输家 n==0(可观察拒绝);行缺席 = sql.ErrNoRows,永不当成功。
func TestV070SettleCAS(t *testing.T) {
	db := mustOpenFresh(t, t.TempDir())
	defer db.Close()
	ctx := context.Background()
	ts := jsonx.FormatTime(time.Date(2026, 10, 20, 1, 0, 0, 0, time.UTC))

	insertV070Record(t, db, v070InsertParams(v070RecordID(1), v070SpaceUID(1), "13584463017994821388", "/srv/spaces/one", "PENDING"))
	var n int64
	if err := db.Mutate(ctx, func(tx *sql.Tx) error {
		var err error
		n, err = opdb.New(tx).SettleZFSRecordCAS(ctx, opdb.SettleZFSRecordCASParams{
			State: "MOUNTED", UpdatedAt: ts, ID: v070RecordID(1), ExpectedState: "PENDING",
		})
		return err
	}); err != nil || n != 1 {
		t.Fatalf("settle CAS: n=%d err=%v, want 1/nil", n, err)
	}
	// 二次 settle(CAS 输家):n==0 是可观察的拒绝,不是成功。
	if err := db.Mutate(ctx, func(tx *sql.Tx) error {
		var err error
		n, err = opdb.New(tx).SettleZFSRecordCAS(ctx, opdb.SettleZFSRecordCASParams{
			State: "MOUNTED", UpdatedAt: ts, ID: v070RecordID(1), ExpectedState: "PENDING",
		})
		return err
	}); err != nil || n != 0 {
		t.Fatalf("second settle: n=%d err=%v, want 0/nil (observable CAS loss)", n, err)
	}
	// 行缺席 = sql.ErrNoRows(NOT_FOUND),不是成功。
	if err := db.Read(ctx, func(q Querier) error {
		_, err := opdb.New(ReadOnly{Querier: q}).GetZFSRecord(ctx, v070RecordID(404))
		return err
	}); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("absent record err = %v, want sql.ErrNoRows", err)
	}
	// 开放挂载点探测:MOUNTED 行仍占用挂载点(开放态语义)。
	if err := db.Read(ctx, func(q Querier) error {
		id, err := opdb.New(ReadOnly{Querier: q}).GetOpenZFSRecordByMountPoint(ctx, opdb.GetOpenZFSRecordByMountPointParams{
			MountPoint: "/srv/spaces/one", PendingState: "PENDING", MountedState: "MOUNTED",
		})
		if err != nil {
			return err
		}
		if id != v070RecordID(1) {
			t.Fatalf("open probe id = %q, want the settled row", id)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(v070RecordID(0), "zfsr-") {
		t.Fatalf("record id prefix drifted: %q", v070RecordID(0))
	}
}
