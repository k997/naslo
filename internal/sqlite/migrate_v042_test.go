package sqlite

// v042(principals.source 扩展 LINUX_LOCAL)三路径钉测(naslo-hm4.4):
// fresh bootstrap 带新词汇约束、v41 库升级到链尾(全链第一个 RequiresFKOff
// 步骤——principals 被 principal_roles/group_members 以外键引用,重建走
// 五步程序,数据逐行不动)、坏 source 仍被 CHECK 拒绝。约束是迁移的产物,
// 坏了就是迁移坏了。

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"
	"time"

	"naslo/internal/jsonx"
)

// v042TestEpoch 是种子行的定宽 UTC 时刻(时间戳格式纪律:30 字符定宽)。
var v042TestEpoch = time.Date(2026, 10, 7, 9, 0, 0, 0, time.UTC)

func v042SeedPrincipal(t *testing.T, db *DB, id, source, name string) {
	t.Helper()
	err := db.Mutate(context.Background(), func(tx *sql.Tx) error {
		_, err := tx.Exec(
			`INSERT INTO principals (id, source, type, name, state, created_at, updated_at)
			 VALUES (?, ?, 'USER', ?, 'ACTIVE', ?, ?)`,
			id, source, name, jsonx.FormatTime(v042TestEpoch), jsonx.FormatTime(v042TestEpoch))
		return err
	})
	if err != nil {
		t.Fatalf("seed principal %s/%s: %v", source, name, err)
	}
}

// TestFreshBootstrapCarriesLinuxLocalSource:fresh 库的 principals 接受
// LINUX_LOCAL,(source,name) 唯一键下同名两源两行,词表外 source 仍被
// CHECK 拒绝;产品角色与组成员外键在重建后照常活着。
func TestFreshBootstrapCarriesLinuxLocalSource(t *testing.T) {
	db := mustOpenFresh(t, t.TempDir())
	ctx := context.Background()

	v042SeedPrincipal(t, db, "usr-local", "LOCAL", "alice")
	v042SeedPrincipal(t, db, "usr-os", "LINUX_LOCAL", "alice")

	var n int
	if err := db.Read(ctx, func(q Querier) error {
		return q.QueryRowContext(ctx, `SELECT count(*) FROM principals WHERE name = 'alice'`).Scan(&n)
	}); err != nil {
		t.Fatal(err)
	}
	if n != 2 {
		t.Fatalf("same-name two-source rows = %d, want 2 (同名不合并)", n)
	}
	if err := db.Mutate(ctx, func(tx *sql.Tx) error {
		_, err := tx.Exec(
			`INSERT INTO principals (id, source, type, name, state, created_at, updated_at)
			 VALUES ('usr-bad', 'OS_LOCAL', 'USER', 'bob', 'ACTIVE', ?, ?)`,
			jsonx.FormatTime(v042TestEpoch), jsonx.FormatTime(v042TestEpoch))
		return err
	}); err == nil {
		t.Fatal("out-of-vocabulary source accepted by the table CHECK")
	}
	// 外键活着:角色行引用必须指向真实主体。
	if err := db.Mutate(ctx, func(tx *sql.Tx) error {
		_, err := tx.Exec(
			`INSERT INTO principal_roles (principal_id, role, created_at) VALUES ('usr-os', 'USER', ?)`,
			jsonx.FormatTime(v042TestEpoch))
		return err
	}); err != nil {
		t.Fatalf("principal_roles insert after rebuild: %v", err)
	}
	if err := db.Mutate(ctx, func(tx *sql.Tx) error {
		_, err := tx.Exec(
			`INSERT INTO principal_roles (principal_id, role, created_at) VALUES ('usr-ghost', 'USER', ?)`,
			jsonx.FormatTime(v042TestEpoch))
		return err
	}); err == nil {
		t.Fatal("role row for a missing principal accepted (FK dead after rebuild)")
	}
}

// TestUpgradeToLinuxLocalSource:v41 时代的库(LOCAL 主体 + 角色行 +
// 组成员行)经生产链升级到 v42,既有行逐列不动,FK-off 重建不丢引用。
func TestUpgradeToLinuxLocalSource(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "upgrade.db")

	restore := withChain(t, chainPrefix(t, 41))
	db := mustOpen(t, Config{Path: path, Bootstrap: true})
	ctx := context.Background()
	v042SeedPrincipal(t, db, "usr-admin", "LOCAL", "alice")
	v042SeedPrincipal(t, db, "usr-member", "LOCAL", "bob")
	if err := db.Mutate(ctx, func(tx *sql.Tx) error {
		if _, err := tx.Exec(
			`INSERT INTO principal_roles (principal_id, role, created_at) VALUES ('usr-admin', 'ADMIN', ?)`,
			jsonx.FormatTime(v042TestEpoch)); err != nil {
			return err
		}
		_, err := tx.Exec(
			`INSERT INTO group_members (group_id, member_id, created_at) VALUES ('usr-admin', 'usr-member', ?)`,
			jsonx.FormatTime(v042TestEpoch))
		return err
	}); err != nil {
		t.Fatalf("seed references: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	restore()

	db2 := mustOpen(t, Config{Path: path})
	defer func() { _ = db2.Close() }()
	var version int64
	if err := db2.Read(ctx, func(q Querier) error {
		return q.QueryRowContext(ctx, "SELECT schema_version FROM nas_meta WHERE singleton = 1").Scan(&version)
	}); err != nil {
		t.Fatal(err)
	}
	if version != CurrentSchemaVersion() {
		t.Fatalf("upgraded schema_version = %d, want %d", version, CurrentSchemaVersion())
	}
	// 既有行逐列不动。
	var source, state string
	if err := db2.Read(ctx, func(q Querier) error {
		return q.QueryRowContext(ctx,
			`SELECT source, state FROM principals WHERE id = 'usr-admin'`).Scan(&source, &state)
	}); err != nil {
		t.Fatalf("upgraded database lost the seeded principal: %v", err)
	}
	if source != "LOCAL" || state != "ACTIVE" {
		t.Fatalf("seeded row = %s/%s, want LOCAL/ACTIVE (升级不改写历史)", source, state)
	}
	// 引用面完整:角色行与组成员行都还在,且外键约束活着(幽灵引用被拒)。
	var refs int
	if err := db2.Read(ctx, func(q Querier) error {
		return q.QueryRowContext(ctx,
			`SELECT (SELECT count(*) FROM principal_roles) + (SELECT count(*) FROM group_members)`).Scan(&refs)
	}); err != nil {
		t.Fatal(err)
	}
	if refs != 2 {
		t.Fatalf("reference rows after upgrade = %d, want 2", refs)
	}
	if err := db2.Mutate(ctx, func(tx *sql.Tx) error {
		_, err := tx.Exec(
			`INSERT INTO principal_roles (principal_id, role, created_at) VALUES ('usr-ghost', 'USER', ?)`,
			jsonx.FormatTime(v042TestEpoch))
		return err
	}); err == nil {
		t.Fatal("ghost role row accepted after FK-off rebuild (enforcement not restored)")
	}
	// 新词汇在升级后的库上可用。
	v042SeedPrincipal(t, db2, "usr-os", "LINUX_LOCAL", "carol")
}
