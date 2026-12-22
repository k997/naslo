package testutil

// 克隆 helper 的自测:克隆携带完整迁移链(schema_version 在链尾)、可读
// 可写、克隆间隔离、t.Parallel 与基线首建竞速安全;外加「fresh bootstrap
// vs 克隆打开」的耗时对照(如实打印,无时间断言)。

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"naslo/internal/sqlite"
)

// fixedTime satisfies the 30-char CHECK the v2 skeleton pins on time
// columns (jsonx.FormatTime width).
const fixedTime = "2026-10-04T00:00:00.000000000Z"

// readSchemaVersion reads nas_meta.schema_version through the clone's read
// pool.
func readSchemaVersion(t *testing.T, db *sqlite.DB) int64 {
	t.Helper()
	var version int64
	err := db.Read(context.Background(), func(q sqlite.Querier) error {
		return q.QueryRowContext(context.Background(),
			"SELECT schema_version FROM nas_meta WHERE singleton = 1").Scan(&version)
	})
	if err != nil {
		t.Fatalf("read schema_version: %v", err)
	}
	return version
}

// insertPrincipal commits one marker row through the clone's writer.
// Columns follow the v3 principals shape (naslo-7e8 evolved the v2
// skeleton): source/type/state are NOT NULL there.
func insertPrincipal(t *testing.T, db *sqlite.DB, name string) {
	t.Helper()
	err := db.Mutate(context.Background(), func(tx *sql.Tx) error {
		_, err := tx.Exec(
			`INSERT INTO principals (id, source, type, name, state, created_at, updated_at)
			 VALUES (?, 'LOCAL', 'USER', ?, 'ACTIVE', ?, ?)`,
			"usr-"+name, name, fixedTime, fixedTime)
		return err
	})
	if err != nil {
		t.Fatalf("insert principal %s: %v", name, err)
	}
}

// countPrincipals counts principals rows through the clone's read pool.
func countPrincipals(t *testing.T, db *sqlite.DB) int {
	t.Helper()
	var n int
	err := db.Read(context.Background(), func(q sqlite.Querier) error {
		return q.QueryRowContext(context.Background(),
			"SELECT count(*) FROM principals").Scan(&n)
	})
	if err != nil {
		t.Fatalf("count principals: %v", err)
	}
	return n
}

// TestCloneCarriesSchemaTail: the clone opens Bootstrap:false with the
// schema at the chain tail and accepts reads and writes.
func TestCloneCarriesSchemaTail(t *testing.T) {
	db := OpenControlClone(t)
	if v := readSchemaVersion(t, db); v != sqlite.CurrentSchemaVersion() {
		t.Fatalf("clone schema_version = %d, want current %d", v, sqlite.CurrentSchemaVersion())
	}
	insertPrincipal(t, db, "alice")
	if n := countPrincipals(t, db); n != 1 {
		t.Fatalf("principals after insert = %d, want 1", n)
	}
}

// TestClonesAreIsolated: two clones live in separate files; writes in one
// are invisible to the other.
func TestClonesAreIsolated(t *testing.T) {
	a := OpenControlClone(t)
	b := OpenControlClone(t)
	insertPrincipal(t, a, "alice")
	if n := countPrincipals(t, a); n != 1 {
		t.Fatalf("clone a principals = %d, want 1", n)
	}
	if n := countPrincipals(t, b); n != 0 {
		t.Fatalf("clone b sees %d principals, want 0 (clones must be isolated)", n)
	}
}

// TestParallelClones: t.Parallel callers racing the one-time baseline build
// must all observe the completed sync.Once result and get independent
// clones.
func TestParallelClones(t *testing.T) {
	for i := 0; i < 4; i++ {
		t.Run(fmt.Sprintf("clone-%d", i), func(t *testing.T) {
			t.Parallel()
			db := OpenControlClone(t)
			if v := readSchemaVersion(t, db); v != sqlite.CurrentSchemaVersion() {
				t.Fatalf("clone schema_version = %d, want current %d", v, sqlite.CurrentSchemaVersion())
			}
		})
	}
}

// TestCloneAtSpecificPath: the clone lands at exactly the caller's path,
// not a numbered temp subdirectory.
func TestCloneAtSpecificPath(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, controlDBName)
	db := OpenControlCloneAt(t, path)
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("clone must exist at %s: %v", path, err)
	}
	if v := readSchemaVersion(t, db); v != sqlite.CurrentSchemaVersion() {
		t.Fatalf("clone schema_version = %d, want current %d", v, sqlite.CurrentSchemaVersion())
	}
}

// TestReopenSurvivesClose: clone at a known path, write state, close
// cleanly, reopen the SAME file — durable facts survive the close/reopen
// boundary (the minimal restartHarness shape). Exercises CloneBaselineFile
// (copy without open) and ReopenControlDB.
func TestReopenSurvivesClose(t *testing.T) {
	dir := t.TempDir()
	path := CloneBaselineFile(t, dir, controlDBName)

	db, err := sqlite.Open(sqlite.Config{Path: path})
	if err != nil {
		t.Fatalf("open cloned file: %v", err)
	}
	insertPrincipal(t, db, "alice")
	if err := db.Close(); err != nil {
		t.Fatalf("close before reopen: %v", err)
	}

	reopened := ReopenControlDB(t, path)
	if n := countPrincipals(t, reopened); n != 1 {
		t.Fatalf("principals after reopen = %d, want 1 (durable fact must survive reopen)", n)
	}
}

// TestFreshBootstrapVersusCloneTiming prints the honest「fresh bootstrap vs
// 克隆打开」对照(docs/lessons/testing.md §2.1 的机制钉子)。无时间断言:
// 绝对值随机器与迁移链长度漂移;naslo 当前链只有 v1+v2,两边都在毫秒级,
// 如实报告、不夸大——链变长后克隆收益自动兑现。数字进测试输出
// (go test -v ./internal/testutil/ -run Timing);分配面见
// BenchmarkOpenControlClone(b.ReportAllocs)。
func TestFreshBootstrapVersusCloneTiming(t *testing.T) {
	if testing.Short() {
		t.Skip("timing comparison skipped in -short mode")
	}
	const runs = 5

	// First clone through the public helper: includes the one-time process
	// baseline bootstrap and proves the helper path works end to end.
	start := time.Now()
	first := OpenControlClone(t)
	firstClone := time.Since(start)
	if v := readSchemaVersion(t, first); v != sqlite.CurrentSchemaVersion() {
		t.Fatalf("clone schema_version = %d, want current %d", v, sqlite.CurrentSchemaVersion())
	}

	// fresh side: Open(Bootstrap:true) + Close per run.
	var freshTotal time.Duration
	for i := 0; i < runs; i++ {
		dir, err := os.MkdirTemp("", "naslo-timing-fresh-")
		if err != nil {
			t.Fatalf("create timing dir: %v", err)
		}
		start = time.Now()
		db, err := sqlite.Open(sqlite.Config{
			Path:      filepath.Join(dir, controlDBName),
			Bootstrap: true,
		})
		if err != nil {
			t.Fatalf("fresh bootstrap open: %v", err)
		}
		if err := db.Close(); err != nil {
			t.Fatalf("fresh bootstrap close: %v", err)
		}
		freshTotal += time.Since(start)
		_ = os.RemoveAll(dir)
	}

	// clone side: whole-file copy + steady-state open (Bootstrap:false) +
	// Close per run — exactly what OpenControlClone's fixture pays.
	var cloneTotal time.Duration
	for i := 0; i < runs; i++ {
		dst := filepath.Join(t.TempDir(), controlDBName)
		start = time.Now()
		copyFile(t, filepath.Join(baselineDir, controlDBName), dst)
		db, err := sqlite.Open(sqlite.Config{Path: dst})
		if err != nil {
			t.Fatalf("clone open: %v", err)
		}
		if err := db.Close(); err != nil {
			t.Fatalf("clone close: %v", err)
		}
		cloneTotal += time.Since(start)
	}

	freshPer := freshTotal / runs
	clonePer := cloneTotal / runs
	t.Logf("fresh bootstrap: %d run(s), mean %v per bootstrap+close", runs, freshPer)
	t.Logf("clone open:      %d run(s), mean %v per copy+open+close", runs, clonePer)
	t.Logf("first clone (incl. one-time baseline build): %v", firstClone)
	if freshPer > 0 {
		t.Logf("clone/fresh: %.2f — mechanism: zero migration replay (current chain v1+v2 is small, so absolute values are ms-level)", float64(clonePer)/float64(freshPer))
	}
}

// BenchmarkOpenControlClone puts the clone fixture path into standard
// benchmark output (ns/op + allocs via b.ReportAllocs):
//
//	go test -run '^$' -bench BenchmarkOpenControlClone ./internal/testutil/
func BenchmarkOpenControlClone(b *testing.B) {
	ensureBaseline(b)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		dst := filepath.Join(b.TempDir(), controlDBName)
		copyFile(b, filepath.Join(baselineDir, controlDBName), dst)
		db, err := sqlite.Open(sqlite.Config{Path: dst})
		if err != nil {
			b.Fatalf("open cloned control db: %v", err)
		}
		if err := db.Close(); err != nil {
			b.Fatalf("close cloned control db: %v", err)
		}
	}
}
