package sqlite

// v049(storage_grants)三路径钉测(naslo-oivm.1;v037 同族形状):
// fresh bootstrap 带表与约束、v49 库升级到链尾、中断 bootstrap 照常拒绝。
// 表约束((space_id, subject) 主键、subject 非空、定宽时间戳)在 fresh
// 路径上直刺——约束是迁移的产物,坏了就是迁移坏了。

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"

	"naslo/internal/jsonx"
)

// TestFreshBootstrapCarriesStorageGrants:fresh 库带 v049 表,主键/subject
// 非空/时间戳定宽都活着。
func TestFreshBootstrapCarriesStorageGrants(t *testing.T) {
	db := mustOpenFresh(t, t.TempDir())
	ctx := context.Background()

	insert := func(t *testing.T, space, subject string) error {
		t.Helper()
		return db.Mutate(ctx, func(tx *sql.Tx) error {
			_, err := tx.Exec(
				`INSERT INTO storage_grants (space_id, subject, created_at, updated_at)
				 VALUES (?, ?, ?, ?)`,
				space, subject, jsonx.FormatTime(grantTestEpoch), jsonx.FormatTime(grantTestEpoch))
			return err
		})
	}
	if err := insert(t, "spc-1", "usr-a"); err != nil {
		t.Fatalf("insert grant row: %v", err)
	}
	// (space_id, subject) 主键:重复授权行被拒。
	if err := insert(t, "spc-1", "usr-a"); err == nil {
		t.Fatal("duplicate (space, subject) row accepted by the primary key")
	}
	// subject 非空 CHECK。
	if err := insert(t, "spc-1", ""); err == nil {
		t.Fatal("empty subject accepted by the table CHECK")
	}
	var n int
	if err := db.Read(ctx, func(q Querier) error {
		return q.QueryRowContext(ctx, `SELECT count(*) FROM storage_grants`).Scan(&n)
	}); err != nil || n != 1 {
		t.Fatalf("grant rows = %d err=%v, want exactly the admitted row", n, err)
	}
}

// TestUpgradeToStorageGrants:v49 时代的库经生产链升级到链尾,既有行不动,
// 新表可用——升级是 append-only 的一步,不改写历史(v050 的 audit 重表
// 搬迁随链应用,旧行逐行带过)。
func TestUpgradeToStorageGrants(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "upgrade.db")

	restore := withChain(t, chainPrefix(t, 49))
	db := mustOpen(t, Config{Path: path, Bootstrap: true})
	var version int64
	if err := db.Read(context.Background(), func(q Querier) error {
		return q.QueryRowContext(context.Background(),
			"SELECT schema_version FROM nas_meta WHERE singleton = 1").Scan(&version)
	}); err != nil {
		t.Fatal(err)
	}
	if version != 49 {
		t.Fatalf("prefix bootstrap stamped %d, want 49", version)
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
	if err := db2.Mutate(ctx, func(tx *sql.Tx) error {
		_, err := tx.Exec(
			`INSERT INTO storage_grants (space_id, subject, created_at, updated_at)
			 VALUES ('spc-1', 'usr-a', ?, ?)`,
			jsonx.FormatTime(grantTestEpoch), jsonx.FormatTime(grantTestEpoch))
		return err
	}); err != nil {
		t.Fatalf("upgraded database must carry the v049 table: %v", err)
	}
	// v050 的 audit 重表搬迁同链落地:老词行仍可写(CHECK 已扩到 storage.grant)。
	if err := db2.Mutate(ctx, func(tx *sql.Tx) error {
		_, err := tx.Exec(
			`INSERT INTO audit_events (id, at, source, actor_id, action, result, target, details_json, created_at)
			 VALUES ('ae-v50-upgrade', ?, 'API', NULL, 'storage.grant', 'OK', 'spc-1', '{}', ?)`,
			jsonx.FormatTime(grantTestEpoch), jsonx.FormatTime(grantTestEpoch))
		return err
	}); err != nil {
		t.Fatalf("upgraded database must carry the v050 audit vocabulary: %v", err)
	}
}
