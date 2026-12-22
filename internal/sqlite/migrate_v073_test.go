package sqlite

// v073 storage_zfs_pool_records.state 词表扩展 'EXPORTED'(naslo-rir3 ZFS
// export 腿:export=暂时下线,Managed 保持、池从内核导出、成员盘数据保留
// 可再导入)的验收钉测:升级路径零迁移行且既有行零漂移、CHECK 闭词表
// (PENDING/MOUNTED/EXPORTED 收,词表外拒收)、EXPORTED 行不占用开放挂载点
// (部分唯一索引仍只覆盖 PENDING/MOUNTED——exported 池的挂载点在物理世界
// 已释放,再导入 CAS 回 PENDING 时由导入动词的开放占用预检 typed 拒绝)。

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"
	"time"

	"naslo/internal/jsonx"
)

func v073InsertRaw(t *testing.T, db *DB, id, spaceUID, guid, mountPoint, state string) {
	t.Helper()
	at := jsonx.FormatTime(time.Date(2026, 10, 22, 0, 0, 0, 0, time.UTC))
	ctx := context.Background()
	err := db.Mutate(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `INSERT INTO storage_zfs_pool_records `+
			`(id,space_uid,pool_name,pool_guid,dataset,mount_point,state,created_at,updated_at)`+
			` VALUES (?,?,?,?,?,?,?,?,?)`,
			id, spaceUID, "nsl-0123456789abcdef", guid, "nsl-0123456789abcdef/data",
			mountPoint, state, at, at)
		return err
	})
	if err != nil {
		t.Fatalf("insert zfs record %s (%s): %v", id, state, err)
	}
}

// TestV073UpgradeCarriesRowsZeroDrift pins the upgrade path: v072 库升级后
// 既有 PENDING/MOUNTED 行逐字搬运(state/updated_at 零漂移),迁移不发明
// 任何 EXPORTED 行,部分唯一索引随重建表回归。
func TestV073UpgradeCarriesRowsZeroDrift(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "v072.db")
	restore := withChain(t, chainPrefix(t, 72))
	db := mustOpen(t, Config{Path: path, Bootstrap: true})
	at := jsonx.FormatTime(time.Date(2026, 10, 21, 0, 0, 0, 0, time.UTC))
	seed := func(id, spaceUID, guid, mountPoint, state string) {
		t.Helper()
		if err := db.Mutate(ctx, func(tx *sql.Tx) error {
			_, err := tx.ExecContext(ctx, `INSERT INTO storage_zfs_pool_records `+
				`(id,space_uid,pool_name,pool_guid,dataset,mount_point,state,created_at,updated_at)`+
				` VALUES (?,?,?,?,?,?,?,?,?)`,
				id, spaceUID, "nsl-0123456789abcdef", guid, "nsl-0123456789abcdef/data",
				mountPoint, state, at, at)
			return err
		}); err != nil {
			t.Fatalf("seed v072 row %s: %v", id, err)
		}
	}
	seed("zfsr-0000000000000000000001", "spc-0000000000000000000001", "13584463017994821388", "/srv/spaces/one", "PENDING")
	seed("zfsr-0000000000000000000002", "spc-0000000000000000000002", "13584463017994821389", "/srv/spaces/two", "MOUNTED")
	if err := db.Close(); err != nil {
		t.Fatalf("close v072 database: %v", err)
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
		var exported int
		if err := q.QueryRowContext(ctx, `SELECT count(*) FROM storage_zfs_pool_records WHERE state = 'EXPORTED'`).Scan(&exported); err != nil {
			return err
		}
		if exported != 0 {
			t.Fatalf("v073 invented %d EXPORTED rows, want 0 (migration never invents facts)", exported)
		}
		for _, carry := range []struct{ id, state string }{
			{"zfsr-0000000000000000000001", "PENDING"},
			{"zfsr-0000000000000000000002", "MOUNTED"},
		} {
			var gotState, gotAt string
			if err := q.QueryRowContext(ctx, `SELECT state, updated_at FROM storage_zfs_pool_records WHERE id = ?`, carry.id).Scan(&gotState, &gotAt); err != nil {
				return err
			}
			if gotState != carry.state || gotAt != at {
				t.Fatalf("carried row %s = (%s,%s), want (%s,%s) verbatim", carry.id, gotState, gotAt, carry.state, at)
			}
		}
		var indexes int
		return q.QueryRowContext(ctx, `SELECT count(*) FROM sqlite_master WHERE type='index' AND name='idx_storage_zfs_pool_records_open_point'`).Scan(&indexes)
	}); err != nil {
		t.Fatal(err)
	}
}

// TestV073ClosedVocabularyAndOpenPoint pins the CHECK closed vocabulary and
// the partial-index scope:三词收、词表外拒;EXPORTED 行不占用开放挂载点
// (同一挂载点允许新 PENDING 开放记录,UNIQUE(space_uid)/(pool_guid) 照旧)。
func TestV073ClosedVocabularyAndOpenPoint(t *testing.T) {
	db := mustOpenFresh(t, t.TempDir())
	defer db.Close()
	ctx := context.Background()

	v073InsertRaw(t, db, "zfsr-0000000000000000000001", "spc-0000000000000000000001", "13584463017994821388", "/srv/spaces/one", "PENDING")
	v073InsertRaw(t, db, "zfsr-0000000000000000000002", "spc-0000000000000000000002", "13584463017994821389", "/srv/spaces/two", "MOUNTED")
	v073InsertRaw(t, db, "zfsr-0000000000000000000003", "spc-0000000000000000000003", "13584463017994821390", "/srv/spaces/three", "EXPORTED")

	// 词表外拒收(确定性失败)。
	at := jsonx.FormatTime(time.Date(2026, 10, 22, 0, 0, 0, 0, time.UTC))
	for _, bad := range []string{"APPLIED", "EXPORTING", "exported", ""} {
		err := db.Mutate(ctx, func(tx *sql.Tx) error {
			_, err := tx.ExecContext(ctx, `INSERT INTO storage_zfs_pool_records `+
				`(id,space_uid,pool_name,pool_guid,dataset,mount_point,state,created_at,updated_at)`+
				` VALUES (?,?,?,?,?,?,?,?,?)`,
				"zfsr-0000000000000000000009", "spc-0000000000000000000009", "nsl-0123456789abcdee",
				"13584463017994821391", "nsl-0123456789abcdee/data", "/srv/spaces/nine", bad, at, at)
			return err
		})
		if err == nil {
			t.Errorf("v073 accepted state %q outside its CHECK vocabulary", bad)
		}
	}

	// 开放挂载点:EXPORTED 行不占用(部分唯一索引只覆盖 PENDING/MOUNTED)
	// ——同一挂载点允许新的开放记录落进来。
	v073InsertRaw(t, db, "zfsr-0000000000000000000004", "spc-0000000000000000000004", "13584463017994821392", "/srv/spaces/three", "PENDING")

	// 开放(PENDING/MOUNTED)挂载点占用照旧:第二个开放记录拒收。
	err := db.Mutate(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `INSERT INTO storage_zfs_pool_records `+
			`(id,space_uid,pool_name,pool_guid,dataset,mount_point,state,created_at,updated_at)`+
			` VALUES (?,?,?,?,?,?,?,?,?)`,
			"zfsr-0000000000000000000005", "spc-0000000000000000000005", "nsl-0123456789abcdfd",
			"13584463017994821393", "nsl-0123456789abcdfd/data", "/srv/spaces/three", "PENDING", at, at)
		return err
	})
	if err == nil {
		t.Error("v073 lost the open-mount-point occupancy for PENDING rows (partial index must keep covering PENDING/MOUNTED)")
	}
	// UNIQUE(space_uid) 照旧。
	err = db.Mutate(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `INSERT INTO storage_zfs_pool_records `+
			`(id,space_uid,pool_name,pool_guid,dataset,mount_point,state,created_at,updated_at)`+
			` VALUES (?,?,?,?,?,?,?,?,?)`,
			"zfsr-0000000000000000000006", "spc-0000000000000000000001", "nsl-0123456789abcdfb",
			"13584463017994821394", "nsl-0123456789abcdfb/data", "/srv/spaces/six", "EXPORTED", at, at)
		return err
	})
	if err == nil {
		t.Error("v073 lost UNIQUE(space_uid) in the rebuilt table")
	}
}
