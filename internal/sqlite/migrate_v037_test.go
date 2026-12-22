package sqlite

// v037(share_folder_grants)三路径钉测(naslo-o8h):fresh bootstrap 带
// 表与约束、v36 库升级到链尾、中断 bootstrap 照常拒绝。表约束(access
// 词汇 CHECK、(folder_id, subject) 主键、subject 非空)在 fresh 路径上
// 直刺——约束是迁移的产物,坏了就是迁移坏了。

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

// grantTestEpoch 是种子行的定宽 UTC 时刻(时间戳格式纪律:30 字符定宽)。
var grantTestEpoch = time.Date(2026, 10, 6, 8, 0, 0, 0, time.UTC)

// chainPrefix 返回生产链中版本 ≤ max 的前缀(升级路径:模拟 v36 时代的
// 既有库)。
func chainPrefix(t *testing.T, max int64) []migrations.Migration {
	t.Helper()
	var out []migrations.Migration
	for _, m := range migrations.Chain() {
		if m.Version > max {
			break
		}
		out = append(out, m)
	}
	if len(out) == 0 || out[len(out)-1].Version != max {
		t.Fatalf("chain prefix at %d unavailable (tail %d)", max, out[len(out)-1].Version)
	}
	return out
}

// TestFreshBootstrapCarriesShareFolderGrants:fresh 库带 v037 表,词汇
// CHECK/主键/subject 非空都活着;nas_meta 钉在链尾。
func TestFreshBootstrapCarriesShareFolderGrants(t *testing.T) {
	db := mustOpenFresh(t, t.TempDir())
	ctx := context.Background()

	var version int64
	if err := db.Read(ctx, func(q Querier) error {
		return q.QueryRowContext(ctx, "SELECT schema_version FROM nas_meta WHERE singleton = 1").Scan(&version)
	}); err != nil {
		t.Fatal(err)
	}
	if version != CurrentSchemaVersion() {
		t.Fatalf("schema_version = %d, want %d", version, CurrentSchemaVersion())
	}

	insert := func(t *testing.T, folder, subject, access string) error {
		t.Helper()
		return db.Mutate(ctx, func(tx *sql.Tx) error {
			_, err := tx.Exec(
				`INSERT INTO share_folder_grants (folder_id, subject, access, created_at, updated_at)
				 VALUES (?, ?, ?, ?, ?)`,
				folder, subject, access, jsonx.FormatTime(grantTestEpoch), jsonx.FormatTime(grantTestEpoch))
			return err
		})
	}
	if err := insert(t, "shf-1", "usr-a", "RW"); err != nil {
		t.Fatalf("insert grant row: %v", err)
	}
	// 词汇 CHECK:词表外的 access 进不了库(求值器对坏值会 panic——库
	// 是第一道也是唯一一道静态门)。
	if err := insert(t, "shf-1", "usr-b", "ADMIN"); err == nil {
		t.Fatal("out-of-vocabulary access accepted by the table CHECK")
	}
	// (folder_id, subject) 主键:重复授权行被拒。
	if err := insert(t, "shf-1", "usr-a", "RO"); err == nil {
		t.Fatal("duplicate (folder, subject) row accepted by the primary key")
	}
	// subject 非空 CHECK。
	if err := insert(t, "shf-1", "", "RO"); err == nil {
		t.Fatal("empty subject accepted by the table CHECK")
	}
	var n int
	if err := db.Read(ctx, func(q Querier) error {
		return q.QueryRowContext(ctx, `SELECT count(*) FROM share_folder_grants`).Scan(&n)
	}); err != nil || n != 1 {
		t.Fatalf("grant rows = %d err=%v, want exactly the admitted row", n, err)
	}
}

// TestUpgradeToShareFolderGrants:v36 时代的库经生产链升级到 v037,既有
// 行不动,新表可用——升级是 append-only 的一步,不改写历史。
func TestUpgradeToShareFolderGrants(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "upgrade.db")

	restore := withChain(t, chainPrefix(t, 36))
	db := mustOpen(t, Config{Path: path, Bootstrap: true})
	var version int64
	if err := db.Read(context.Background(), func(q Querier) error {
		return q.QueryRowContext(context.Background(),
			"SELECT schema_version FROM nas_meta WHERE singleton = 1").Scan(&version)
	}); err != nil {
		t.Fatal(err)
	}
	if version != 36 {
		t.Fatalf("prefix bootstrap stamped %d, want 36", version)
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
			`INSERT INTO share_folder_grants (folder_id, subject, access, created_at, updated_at)
			 VALUES ('shf-1', 'usr-a', 'RW', ?, ?)`,
			jsonx.FormatTime(grantTestEpoch), jsonx.FormatTime(grantTestEpoch))
		return err
	}); err != nil {
		t.Fatalf("upgraded database must carry the v037 table: %v", err)
	}
}

// TestInterruptedBootstrapStillRefusedWithV37:部分 schema(无 nas_meta)
// 在链尾 v037 在册时照常 typed 拒绝——加步不改变「中断即人决」的引擎
// 裁决。
func TestInterruptedBootstrapStillRefusedWithV37(t *testing.T) {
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
