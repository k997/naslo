package sqlite

// migrate 引擎的验收测试:中断 bootstrap 拒绝(部分表无 nas_meta /
// nas_meta 无版本行)、fresh bootstrap 由最后一个迁移插入 singleton、
// 升级路径逐版本 stamp、FK-off 五步正反例(坏迁移经测试专用注入链,
// 不触碰生产注册表)。

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"naslo/internal/errs"
	"naslo/internal/jsonx"
	"naslo/internal/sqlite/migrations"
)

// withChain swaps the engine's chain source for a test-injected chain and
// restores the production registry on cleanup. The returned restore switches
// back early for tests that bootstrap under an injected chain and then
// reopen under the production one. The production registry
// (internal/sqlite/migrations) is never mutated by tests.
func withChain(t *testing.T, chain []migrations.Migration) (restore func()) {
	t.Helper()
	prev := migrationChain
	migrationChain = func() []migrations.Migration { return chain }
	restore = func() { migrationChain = prev }
	t.Cleanup(restore)
	return restore
}

// rawExec opens the database file directly (bypassing the engine) and runs
// one multi-statement string, simulating on-disk states such as a
// half-finished bootstrap or a hand-built foreign schema.
func rawExec(t *testing.T, path string, stmts string) {
	t.Helper()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(stmts); err != nil {
		t.Fatalf("raw exec: %v", err)
	}
}

// baseV1 returns the production v1 baseline migration (the nas_meta DDL).
func baseV1() migrations.Migration {
	return migrations.Chain()[0]
}

// TestInterruptedBootstrapPartialSchemaRefused pins the precise acceptance
// case: a database carrying partial naslo tables but no nas_meta (a
// bootstrap that died before the baseline, or a foreign schema) is refused
// even when bootstrap is declared — an installed system never silently
// re-bootstraps over unknown objects.
func TestInterruptedBootstrapPartialSchemaRefused(t *testing.T) {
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

// TestInterruptedBootstrapEmptyMetaRefused: a bootstrap interrupted after
// the first migration leaves the nas_meta TABLE without a singleton ROW
// (the row is inserted by the last migration). The next open must refuse as
// a recovery condition, not surface an untyped no-rows error or resume the
// bootstrap silently.
func TestInterruptedBootstrapEmptyMetaRefused(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "interrupted.db")
	rawExec(t, path, baseV1().SQL) // nas_meta table, no singleton row

	_, err := Open(Config{Path: path, Bootstrap: true})
	if !errs.Is(err, CodeRecoveryRequired) {
		t.Fatalf("interrupted bootstrap (meta table without row): err = %v, want RECOVERY_REQUIRED", err)
	}
	if !strings.Contains(err.Error(), "interrupted") {
		t.Fatalf("refusal must name the interrupted bootstrap: %v", err)
	}

	// The refusal is stable: a second open refuses identically instead of
	// resuming.
	_, err = Open(Config{Path: path, Bootstrap: true})
	if !errs.Is(err, CodeRecoveryRequired) {
		t.Fatalf("second open after interrupted bootstrap: err = %v, want RECOVERY_REQUIRED", err)
	}
}

// TestFreshBootstrapStampsFinalVersion: a fresh bootstrap leaves exactly one
// nas_meta singleton stamped with the chain's final version, an incarnation,
// and a fixed-width created_at; every skeleton table exists.
func TestFreshBootstrapStampsFinalVersion(t *testing.T) {
	db := mustOpenFresh(t, t.TempDir())
	ctx := context.Background()

	var version int64
	var incarnation, createdAt string
	if err := db.Read(ctx, func(q Querier) error {
		return q.QueryRowContext(ctx,
			"SELECT schema_version, db_incarnation, created_at FROM nas_meta WHERE singleton = 1").
			Scan(&version, &incarnation, &createdAt)
	}); err != nil {
		t.Fatalf("read nas_meta singleton: %v", err)
	}
	if version != CurrentSchemaVersion() {
		t.Fatalf("stamped schema_version = %d, want final version %d", version, CurrentSchemaVersion())
	}
	if len(incarnation) != 32 {
		t.Fatalf("incarnation = %q, want 32 hex characters", incarnation)
	}
	if len(createdAt) != 30 {
		t.Fatalf("created_at = %q, want the 30-character fixed-width layout", createdAt)
	}
	if _, err := jsonx.ParseTime(createdAt); err != nil {
		t.Fatalf("created_at %q not in jsonx.TimeLayout: %v", createdAt, err)
	}

	var n int
	if err := db.Read(ctx, func(q Querier) error {
		return q.QueryRowContext(ctx, "SELECT count(*) FROM nas_meta").Scan(&n)
	}); err != nil || n != 1 {
		t.Fatalf("nas_meta rows = %d err=%v, want exactly the singleton", n, err)
	}
	if err := db.Read(ctx, func(q Querier) error {
		rows, err := q.QueryContext(ctx,
			"SELECT count(*) FROM sqlite_master WHERE type = 'table' AND name IN "+
				"('settings','principals','sessions','audit_events')")
		if err != nil {
			return err
		}
		defer rows.Close()
		if !rows.Next() {
			return errors.New("no count row")
		}
		return rows.Scan(&n)
	}); err != nil || n != 4 {
		t.Fatalf("skeleton tables present = %d err=%v, want 4", n, err)
	}
}

// TestUpgradeAppliesPendingMigrations: a database left at v1 (bootstrapped
// under a v1-only chain) is upgraded by the production chain in one
// per-step transaction, and the singleton moves to the final version.
func TestUpgradeAppliesPendingMigrations(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "upgrade.db")

	restore := withChain(t, []migrations.Migration{baseV1()})
	db := mustOpen(t, Config{Path: path, Bootstrap: true})
	var version int64
	if err := db.Read(context.Background(), func(q Querier) error {
		return q.QueryRowContext(context.Background(),
			"SELECT schema_version FROM nas_meta WHERE singleton = 1").Scan(&version)
	}); err != nil {
		t.Fatal(err)
	}
	if version != 1 {
		t.Fatalf("v1-only bootstrap stamped version %d, want 1", version)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	// Reopen under the PRODUCTION chain: the injected v1-only chain must
	// no longer be in effect.
	restore()

	// Reopen under the production chain: v2 applies as an upgrade step.
	db2 := mustOpen(t, Config{Path: path})
	if err := db2.Read(context.Background(), func(q Querier) error {
		return q.QueryRowContext(context.Background(),
			"SELECT schema_version FROM nas_meta WHERE singleton = 1").Scan(&version)
	}); err != nil {
		t.Fatal(err)
	}
	if version != CurrentSchemaVersion() {
		t.Fatalf("upgraded schema_version = %d, want %d", version, CurrentSchemaVersion())
	}
	if err := db2.Read(context.Background(), func(q Querier) error {
		_, err := q.QueryContext(context.Background(), "SELECT count(*) FROM settings")
		return err
	}); err != nil {
		t.Fatalf("upgraded database must carry the v2 skeleton: %v", err)
	}
}

// fkFixtureV2 builds a referenced/referencing pair with live data — the
// smallest stand-in for "a table other tables reference by foreign key".
var fkFixtureV2 = migrations.Migration{
	Version: 2,
	SQL: `CREATE TABLE parent (id TEXT PRIMARY KEY);
CREATE TABLE child (
	id TEXT PRIMARY KEY,
	parent_id TEXT NOT NULL REFERENCES parent(id)
);
INSERT INTO parent (id) VALUES ('p1');
INSERT INTO child (id, parent_id) VALUES ('c1', 'p1');`,
}

// fkRebuildGoodV3 rebuilds the referenced table with the documented
// procedure shape (create new → copy → drop → rename) so the child's
// foreign key follows to the rebuilt table and the data survives.
var fkRebuildGoodV3 = migrations.Migration{
	Version:       3,
	RequiresFKOff: true,
	SQL: `CREATE TABLE parent_v3 (
	id TEXT PRIMARY KEY,
	note TEXT NOT NULL DEFAULT ''
);
INSERT INTO parent_v3 (id, note) SELECT id, 'carried' FROM parent;
DROP TABLE parent;
ALTER TABLE parent_v3 RENAME TO parent;`,
}

// fkRebuildBadV3 deliberately drops the referenced rows: the child row is
// orphaned, so the post-commit foreign_key_check must be non-empty and the
// runner must refuse.
var fkRebuildBadV3 = migrations.Migration{
	Version:       3,
	RequiresFKOff: true,
	SQL: `DROP TABLE parent;
CREATE TABLE parent (id TEXT PRIMARY KEY);`,
}

// TestFKOffRebuildCarriesData: the five-step FK-off procedure rebuilds a
// referenced table through Open — data migrates, the child reference
// survives, foreign_key_check is empty and enforcement is back on.
func TestFKOffRebuildCarriesData(t *testing.T) {
	withChain(t, []migrations.Migration{baseV1(), fkFixtureV2, fkRebuildGoodV3})
	db := mustOpen(t, Config{Path: filepath.Join(t.TempDir(), "fk-good.db"), Bootstrap: true})
	ctx := context.Background()

	var note string
	if err := db.Read(ctx, func(q Querier) error {
		return q.QueryRowContext(ctx, "SELECT note FROM parent WHERE id = 'p1'").Scan(&note)
	}); err != nil || note != "carried" {
		t.Fatalf("rebuild must carry parent data: note=%q err=%v", note, err)
	}
	var parentID string
	if err := db.Read(ctx, func(q Querier) error {
		return q.QueryRowContext(ctx, "SELECT parent_id FROM child WHERE id = 'c1'").Scan(&parentID)
	}); err != nil || parentID != "p1" {
		t.Fatalf("rebuild must keep the child reference: parent_id=%q err=%v", parentID, err)
	}
	var violations int
	if err := db.Read(ctx, func(q Querier) error {
		rows, err := q.QueryContext(ctx, "PRAGMA foreign_key_check")
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			violations++
		}
		return rows.Err()
	}); err != nil || violations != 0 {
		t.Fatalf("foreign_key_check rows = %d err=%v, want 0", violations, err)
	}

	// Enforcement is re-enabled on the writer: an orphan insert must fail
	// (the OFF pragma from the rebuild must not leak into later writes).
	err := db.Mutate(ctx, func(tx *sql.Tx) error {
		_, err := tx.Exec("INSERT INTO child (id, parent_id) VALUES ('orphan', 'missing')")
		return err
	})
	if err == nil {
		t.Fatal("orphan insert succeeded; foreign key enforcement did not return after the FK-off migration")
	}
}

// TestFKOffLeavingViolationsFailsOpen: a rebuild that orphans child rows
// fails Open with a typed refusal naming the violation — boot enters
// recovery instead of enabling writes on an inconsistent schema.
func TestFKOffLeavingViolationsFailsOpen(t *testing.T) {
	withChain(t, []migrations.Migration{baseV1(), fkFixtureV2, fkRebuildBadV3})
	_, err := Open(Config{Path: filepath.Join(t.TempDir(), "fk-bad.db"), Bootstrap: true})
	if err == nil {
		t.Fatal("Open succeeded although the FK-off migration left foreign key violations")
	}
	if !errs.Is(err, CodeRecoveryRequired) {
		t.Fatalf("FK-violation refusal: err = %v, want RECOVERY_REQUIRED", err)
	}
	for _, want := range []string{"v3", "foreign key violation", "child", "parent"} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("refusal must name %q: %v", want, err)
		}
	}
}
