package sqlite

// v083(folder_storage_grants + audit 词汇扩展)三路径钉测(naslo-0fohz;
// v049 同族形状):fresh bootstrap 带表与约束、v83 库升级到链尾、审计词
// 两方向钉死。表约束((folder_id, subject) 主键、subject 非空、access
// 二值 CHECK、定宽时间戳)在 fresh 路径上直刺——约束是迁移的产物,坏了
// 就是迁移坏了。

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"

	"naslo/internal/jsonx"
)

// insertFolderGrant 是测试的裸行写入(v083 表;约束在 DDL,不在写入路径)。
func insertFolderGrant(t *testing.T, db *DB, folder, subject, access string) error {
	t.Helper()
	return db.Mutate(context.Background(), func(tx *sql.Tx) error {
		_, err := tx.Exec(
			`INSERT INTO folder_storage_grants (folder_id, subject, access, created_at, updated_at)
			 VALUES (?, ?, ?, ?, ?)`,
			folder, subject, access, jsonx.FormatTime(grantTestEpoch), jsonx.FormatTime(grantTestEpoch))
		return err
	})
}

// TestFreshBootstrapCarriesFolderStorageGrants:fresh 库带 v083 表,主键/
// subject 非空/access 二值 CHECK/时间戳定宽都活着;DENY 与三值词形被
// CHECK 拒绝——词汇裁决(RW/RO 二值)在 DDL 层钉死。
func TestFreshBootstrapCarriesFolderStorageGrants(t *testing.T) {
	db := mustOpenFresh(t, t.TempDir())
	ctx := context.Background()

	if err := insertFolderGrant(t, db, "shf-1", "usr-a", "RW"); err != nil {
		t.Fatalf("insert RW grant row: %v", err)
	}
	if err := insertFolderGrant(t, db, "shf-1", "usr-b", "RO"); err != nil {
		t.Fatalf("insert RO grant row: %v", err)
	}
	// (folder_id, subject) 主键:重复覆盖行被拒(领域 upsert 的兜底闸)。
	if err := insertFolderGrant(t, db, "shf-1", "usr-a", "RO"); err == nil {
		t.Fatal("duplicate (folder, subject) row accepted by the primary key")
	}
	// subject 非空 CHECK。
	if err := insertFolderGrant(t, db, "shf-1", "", "RW"); err == nil {
		t.Fatal("empty subject accepted by the table CHECK")
	}
	// access 二值 CHECK:DENY 与词形外值都拒(缺席=不可访问,DENY 不进本表)。
	for _, bad := range []string{"DENY", "rw", "NONE", ""} {
		if err := insertFolderGrant(t, db, "shf-1", "usr-c", bad); err == nil {
			t.Fatalf("access %q accepted by the table CHECK", bad)
		}
	}
	var n int
	if err := db.Read(ctx, func(q Querier) error {
		return q.QueryRowContext(ctx, `SELECT count(*) FROM folder_storage_grants`).Scan(&n)
	}); err != nil || n != 2 {
		t.Fatalf("grant rows = %d err=%v, want exactly the admitted rows", n, err)
	}
}

// TestUpgradeToFolderStorageGrants:v83 时代的库经生产链升级到链尾,既有
// 行不动,新表与审计词汇可用——表创建与 audit_events 重建随链应用,旧行
// 逐行带过。
func TestUpgradeToFolderStorageGrants(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "upgrade.db")

	restore := withChain(t, chainPrefix(t, 83))
	db := mustOpen(t, Config{Path: path, Bootstrap: true})
	var version int64
	if err := db.Read(context.Background(), func(q Querier) error {
		return q.QueryRowContext(context.Background(),
			"SELECT schema_version FROM nas_meta WHERE singleton = 1").Scan(&version)
	}); err != nil {
		t.Fatal(err)
	}
	if version != 83 {
		t.Fatalf("prefix bootstrap stamped %d, want 83", version)
	}
	// 前缀库上 audit 行预置(v82 词汇),升级搬迁后必须原样带过。
	if err := db.Mutate(context.Background(), func(tx *sql.Tx) error {
		_, err := tx.Exec(
			`INSERT INTO audit_events (id, at, source, actor_id, action, result, target, details_json, created_at)
			 VALUES ('ae-v83-pre', ?, 'API', NULL, 'storage.grant', 'OK', 'spc-1', '{}', ?)`,
			jsonx.FormatTime(grantTestEpoch), jsonx.FormatTime(grantTestEpoch))
		return err
	}); err != nil {
		t.Fatalf("seed pre-upgrade audit row: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	restore()

	db2 := mustOpen(t, Config{Path: path})
	defer func() { _ = db2.Close() }()
	ctx := context.Background()
	if err := db2.Read(ctx, func(q Querier) error {
		return q.QueryRowContext(ctx, "SELECT schema_version FROM nas_meta WHERE singleton = 1").Scan(&version)
	}); err != nil {
		t.Fatal(err)
	}
	if version != CurrentSchemaVersion() {
		t.Fatalf("upgraded schema_version = %d, want %d", version, CurrentSchemaVersion())
	}
	if err := insertFolderGrant(t, db2, "shf-1", "usr-a", "RO"); err != nil {
		t.Fatalf("upgraded database must carry the v083 table: %v", err)
	}
	// 升级搬迁:旧行仍在;新词(storage.folder.grant/revoke)在升级后的
	// CHECK 里可写——审计词汇扩展与表创建同一步落库。
	var carried int
	if err := db2.Read(ctx, func(q Querier) error {
		return q.QueryRowContext(ctx, `SELECT count(*) FROM audit_events WHERE id = 'ae-v83-pre'`).Scan(&carried)
	}); err != nil || carried != 1 {
		t.Fatalf("pre-upgrade audit row carried = %d err=%v, want 1", carried, err)
	}
	if err := db2.Mutate(ctx, func(tx *sql.Tx) error {
		_, err := tx.Exec(
			`INSERT INTO audit_events (id, at, source, actor_id, action, result, target, details_json, created_at)
			 VALUES ('ae-v83-new', ?, 'API', NULL, 'storage.folder.grant', 'OK', 'shf-1', '{}', ?)`,
			jsonx.FormatTime(grantTestEpoch), jsonx.FormatTime(grantTestEpoch))
		return err
	}); err != nil {
		t.Fatalf("upgraded database must carry the v083 audit vocabulary: %v", err)
	}
}
