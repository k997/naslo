package sqlite

import (
	"context"
	"database/sql"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"naslo/internal/errs"
	"naslo/internal/jsonx"
	"naslo/internal/sqlite/migrations"
)

var scopeGrantTestEpoch = time.Date(2026, 10, 7, 9, 0, 0, 0, time.UTC)

// insertScopeGrant 是测试的直插通道(绕过域面,直刺表约束)。
func insertScopeGrant(t *testing.T, db *DB, uid, scope string) error {
	t.Helper()
	return db.Mutate(context.Background(), func(tx *sql.Tx) error {
		_, err := tx.Exec(
			`INSERT INTO instance_scope_grants (instance_uid, scope, created_at, updated_at)
			 VALUES (?, ?, ?, ?)`,
			uid, scope, jsonx.FormatTime(scopeGrantTestEpoch), jsonx.FormatTime(scopeGrantTestEpoch))
		return err
	})
}

// TestFreshBootstrapCarriesInstanceScopeGrants:fresh 库带 v039 表,UID
// 词形/范围词汇/定宽时间戳 CHECK 都活着,复合主键 upsert 不成双行;
// nas_meta 钉在链尾(本步已是链尾)。
func TestFreshBootstrapCarriesInstanceScopeGrants(t *testing.T) {
	restore := withChain(t, chainPrefix(t, 39))
	defer restore()
	db := mustOpenFresh(t, t.TempDir())
	ctx := context.Background()

	var version int64
	if err := db.Read(ctx, func(q Querier) error {
		return q.QueryRowContext(ctx, "SELECT schema_version FROM nas_meta WHERE singleton = 1").Scan(&version)
	}); err != nil {
		t.Fatal(err)
	}
	if version != 39 {
		t.Fatalf("schema_version = %d, want 39", version)
	}

	// 迁移后从零授权开始:表在,行不在(默认无授权是初始态)。
	var n int
	if err := db.Read(ctx, func(q Querier) error {
		return q.QueryRowContext(ctx, `SELECT count(*) FROM instance_scope_grants`).Scan(&n)
	}); err != nil || n != 0 {
		t.Fatalf("fresh grant rows = %d err=%v, want an empty table (默认无授权)", n, err)
	}

	if err := insertScopeGrant(t, db, "pin-scope000000000000000aa", "SharedConfig"); err != nil {
		t.Fatalf("insert grant row: %v", err)
	}
	// instance_uid 词形 CHECK:非登记面形状的 UID 进不了库(走样 = 授权
	// 静默分裂)。
	if err := insertScopeGrant(t, db, "smb-conf-abs", "SharedConfig"); err == nil {
		t.Fatal("non-registry uid accepted by the table CHECK")
	}
	if err := insertScopeGrant(t, db, "pin-short", "SharedConfig"); err == nil {
		t.Fatal("wrong-length uid accepted by the table CHECK")
	}
	// scope 词汇 CHECK:词表外的范围进不了库。
	if err := insertScopeGrant(t, db, "pin-scope000000000000000aa", "Everything"); err == nil {
		t.Fatal("out-of-vocabulary scope accepted by the table CHECK")
	}
	// 定宽时间戳 CHECK:30 字符 jsonx 之外的形状进不了库。
	if err := db.Mutate(ctx, func(tx *sql.Tx) error {
		_, err := tx.Exec(
			`INSERT INTO instance_scope_grants (instance_uid, scope, created_at, updated_at)
			 VALUES ('pin-scope000000000000000bb', 'Process', '2026-10-07T00:00:00Z', '2026-10-07T00:00:00Z')`)
		return err
	}); err == nil {
		t.Fatal("non-fixed-width timestamp accepted by the table CHECK")
	}
	// 复合主键:同 (instance_uid, scope) 至多一行。
	if err := insertScopeGrant(t, db, "pin-scope000000000000000aa", "SharedConfig"); err == nil {
		t.Fatal("duplicate (instance_uid, scope) accepted — the PK must pin one row per scope")
	}
	if err := db.Read(ctx, func(q Querier) error {
		return q.QueryRowContext(ctx, `SELECT count(*) FROM instance_scope_grants`).Scan(&n)
	}); err != nil || n != 1 {
		t.Fatalf("grant rows = %d err=%v, want exactly the admitted row", n, err)
	}
}

// TestUpgradeToInstanceScopeGrants:v038 时代的库经生产链升级到 v039,
// 既有行不动,新表可用且为空——升级是 append-only 的一步,零数据写入
// (裁决④:旧内存授权不迁移,从零授权开始)。
func TestUpgradeToInstanceScopeGrants(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "upgrade.db")

	restore := withChain(t, chainPrefix(t, 38))
	db := mustOpen(t, Config{Path: path, Bootstrap: true})
	var version int64
	ctx := context.Background()
	if err := db.Read(ctx, func(q Querier) error {
		return q.QueryRowContext(ctx,
			"SELECT schema_version FROM nas_meta WHERE singleton = 1").Scan(&version)
	}); err != nil {
		t.Fatal(err)
	}
	if version != 38 {
		t.Fatalf("prefix bootstrap stamped %d, want 38", version)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	restore()

	db2 := mustOpen(t, Config{Path: path})
	defer func() { _ = db2.Close() }()
	if err := db2.Read(ctx, func(q Querier) error {
		return q.QueryRowContext(ctx,
			"SELECT schema_version FROM nas_meta WHERE singleton = 1").Scan(&version)
	}); err != nil {
		t.Fatal(err)
	}
	if version != CurrentSchemaVersion() {
		t.Fatalf("upgraded schema_version = %d, want %d", version, CurrentSchemaVersion())
	}
	var n int
	if err := db2.Read(ctx, func(q Querier) error {
		return q.QueryRowContext(ctx, `SELECT count(*) FROM sqlite_master WHERE type = 'table' AND name = 'instance_scope_grants'`).Scan(&n)
	}); err != nil || n != 0 {
		t.Fatalf("upgraded grant tables = %d err=%v, want the retired table absent", n, err)
	}
}

// TestInterruptedBootstrapStillRefusedWithV39:部分 schema(无 nas_meta)
// 在链尾 v039 在册时照常 typed 拒绝——加步不改变「中断即人决」的引擎
// 裁决。
func TestInterruptedBootstrapStillRefusedWithV39(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "partial.db")
	rawExec(t, path, migrations.Chain()[1].SQL) // v2 skeleton tables, no nas_meta

	_, err := Open(Config{Path: path, Bootstrap: true})
	if !errs.Is(err, CodeRecoveryRequired) {
		t.Fatalf("partial schema without nas_meta: err = %v, want RECOVERY_REQUIRED", err)
	}
	if !strings.Contains(err.Error(), "nas_meta") {
		t.Fatalf("refusal must name the missing meta: %v", err)
	}
}
