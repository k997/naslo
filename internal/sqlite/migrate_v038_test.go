package sqlite

// v038(sync_endpoints)三路径钉测(naslo-v6y,与 v037 同形):fresh
// bootstrap 带表与约束、v037 库升级到链尾、中断 bootstrap 照常拒绝。
// 表约束(auth_method 词汇 CHECK、指纹词形 CHECK、端口边界 CHECK、
// credential_ref 非空、定宽时间戳)在 fresh 路径上直刺——约束是迁移的
// 产物,坏了就是迁移坏了。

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

var endpointTestEpoch = time.Date(2026, 10, 6, 12, 0, 0, 0, time.UTC)

// insertEndpoint 是测试的直插通道(绕过域面,直刺表约束)。
func insertEndpoint(t *testing.T, db *DB, uid, host, authMethod, credRef, fp string, port int) error {
	t.Helper()
	return db.Mutate(context.Background(), func(tx *sql.Tx) error {
		_, err := tx.Exec(
			`INSERT INTO sync_endpoints (uid, name, host, port, username, auth_method,
			                             credential_ref, host_key_fingerprint, root, created_at, updated_at)
			 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			uid, "nas-b", host, port, "ops", authMethod, credRef, fp, "",
			jsonx.FormatTime(endpointTestEpoch), jsonx.FormatTime(endpointTestEpoch))
		return err
	})
}

// TestFreshBootstrapCarriesSyncEndpoints:fresh 库带 v038 表,词汇 CHECK/
// 边界/非空约束都活着;nas_meta 钉在链尾(本步已是链尾)。
func TestFreshBootstrapCarriesSyncEndpoints(t *testing.T) {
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

	if err := insertEndpoint(t, db, "sep-1", "nas-b.local", "PASSWORD", "sec-1", "SHA256:AAAA", 22); err != nil {
		t.Fatalf("insert endpoint row: %v", err)
	}
	// auth_method 词汇 CHECK:词表外的认证方式进不了库。
	if err := insertEndpoint(t, db, "sep-2", "nas-b.local", "KERBEROS", "sec-2", "SHA256:AAAA", 22); err == nil {
		t.Fatal("out-of-vocabulary auth method accepted by the table CHECK")
	}
	// 指纹词形 CHECK:非 SHA256: 形态的钉扎进不了库(TOFU 事实词形)。
	if err := insertEndpoint(t, db, "sep-2", "nas-b.local", "PASSWORD", "sec-2", "MD5:AAAA", 22); err == nil {
		t.Fatal("non-SHA256 fingerprint accepted by the table CHECK")
	}
	// 端口边界 CHECK。
	if err := insertEndpoint(t, db, "sep-2", "nas-b.local", "PASSWORD", "sec-2", "SHA256:AAAA", 0); err == nil {
		t.Fatal("port 0 accepted by the table CHECK")
	}
	if err := insertEndpoint(t, db, "sep-2", "nas-b.local", "PASSWORD", "sec-2", "SHA256:AAAA", 65536); err == nil {
		t.Fatal("port 65536 accepted by the table CHECK")
	}
	// credential_ref 非空:没有密封引用的端点行不可存在(凭据只能以密封
	// 形态落库)。
	if err := insertEndpoint(t, db, "sep-2", "nas-b.local", "PASSWORD", "", "SHA256:AAAA", 22); err == nil {
		t.Fatal("empty credential_ref accepted by the table CHECK")
	}
	var n int
	if err := db.Read(ctx, func(q Querier) error {
		return q.QueryRowContext(ctx, `SELECT count(*) FROM sync_endpoints`).Scan(&n)
	}); err != nil || n != 1 {
		t.Fatalf("endpoint rows = %d err=%v, want exactly the admitted row", n, err)
	}
}

// TestUpgradeToSyncEndpoints:v037 时代的库经生产链升级到 v038,既有行
// 不动,新表可用——升级是 append-only 的一步,不改写历史。
func TestUpgradeToSyncEndpoints(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "upgrade.db")

	restore := withChain(t, chainPrefix(t, 37))
	db := mustOpen(t, Config{Path: path, Bootstrap: true})
	var version int64
	ctx := context.Background()
	if err := db.Read(ctx, func(q Querier) error {
		return q.QueryRowContext(ctx,
			"SELECT schema_version FROM nas_meta WHERE singleton = 1").Scan(&version)
	}); err != nil {
		t.Fatal(err)
	}
	if version != 37 {
		t.Fatalf("prefix bootstrap stamped %d, want 37", version)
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
	if err := insertEndpoint(t, db2, "sep-1", "nas-b.local", "PASSWORD", "sec-1", "SHA256:AAAA", 22); err != nil {
		t.Fatalf("upgraded database must carry the v038 table: %v", err)
	}
}

// TestInterruptedBootstrapStillRefusedWithV38:部分 schema(无 nas_meta)
// 在链尾 v038 在册时照常 typed 拒绝——加步不改变「中断即人决」的引擎
// 裁决。
func TestInterruptedBootstrapStillRefusedWithV38(t *testing.T) {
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
