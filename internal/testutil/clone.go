package testutil

// 基线克隆(docs/lessons/testing.md §2.1、docs/lessons/persistence.md §7):
// 每进程一次真 bootstrap(sync.Once,基线库放 os.MkdirTemp 而非 t.TempDir)
// → 干净关闭得不可变基线 → 每测试整文件克隆(只复制主库文件,不复制
// -shm/-wal)→ Bootstrap:false 打开,迁移链零重放。API 形状对照旧仓
// Nexora/internal/testutil/control.go,适配 naslo 的
// Open(Config{Path, Bootstrap, BusyTimeout})签名——旧仓的 limits 参数在
// naslo 的 Config 里不存在,整体去掉;需要自定义 BusyTimeout 的 fixture
// 用 CloneBaselineFile + sqlite.Open 自行组合。
//
// 旧仓 8s→0.3s 的数量级来自长迁移链;naslo 当前链只有 v1+v2,绝对值在
// 毫秒级——机制(零迁移重放)先钉住,链变长后收益自动兑现。示例测试
// clone_test.go 打印如实对照数字。

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"naslo/internal/sqlite"
)

// controlDBName is the file name clones use inside the caller's temp
// directory (matching the historical fixture layout).
const controlDBName = "control.db"

// baselineOnce builds the baseline control database exactly once per test
// process. Once also publishes baselineDir/baselineErr to every concurrent
// caller: the build happens before any clone, and late callers (including
// t.Parallel tests) observe the completed result.
var (
	baselineOnce sync.Once
	baselineDir  string
	baselineErr  error
)

// buildBaseline runs one genuine sqlite.Open(Bootstrap: true) in a
// process-level temp directory — never a t.TempDir, which a single test's
// cleanup would delete — and closes the database fully. The baseline claims
// the core role (naslo-816pl): it IS the control database, and archive
// fixtures built from clones must carry the same role word a production
// core world carries. Tests that need a manager world open a fresh
// Bootstrap database with sqlite.Config.Role = sqlite.RoleManager. The clean close
// checkpoints the WAL and removes the sidecar files, so the baseline is a
// single self-contained, immutable, already-migrated file. A leftover
// sidecar means the close was not clean; the baseline is refused instead of
// cloning a database whose last transactions live only in the WAL.
func buildBaseline() {
	dir, err := os.MkdirTemp("", "naslo-control-baseline-")
	if err != nil {
		baselineErr = fmt.Errorf("testutil: create baseline dir: %w", err)
		return
	}
	db, err := sqlite.Open(sqlite.Config{
		Path:      filepath.Join(dir, controlDBName),
		Bootstrap: true,
		Role:      sqlite.RoleCore,
	})
	if err != nil {
		_ = os.RemoveAll(dir)
		baselineErr = fmt.Errorf("testutil: bootstrap baseline control db: %w", err)
		return
	}
	if err := db.Close(); err != nil {
		_ = os.RemoveAll(dir)
		baselineErr = fmt.Errorf("testutil: close baseline control db: %w", err)
		return
	}
	for _, side := range []string{"-wal", "-shm"} {
		if _, err := os.Stat(filepath.Join(dir, controlDBName+side)); err == nil {
			_ = os.RemoveAll(dir)
			baselineErr = fmt.Errorf("testutil: baseline close left %s sidecar; not a clean close", side)
			return
		}
	}
	baselineDir = dir
	// The baseline directory is intentionally never removed: it stays
	// readable for the whole process (clones are whole-file copies of it),
	// and one small directory per test process is reaped by the OS.
}

// ensureBaseline builds the process-wide baseline exactly once and fails the
// calling test when it is unavailable.
func ensureBaseline(tb testing.TB) {
	tb.Helper()
	baselineOnce.Do(buildBaseline)
	if baselineErr != nil {
		tb.Fatalf("testutil: baseline control db unavailable: %v", baselineErr)
	}
}

// OpenControlClone clones the process-wide baseline control database (one
// real bootstrap migrated to the current chain tail) into the calling test's
// temp directory and opens the clone for reads and writes, Bootstrap:false.
// Returns the opened database; its Close is registered with t.Cleanup and
// therefore runs after every cleanup the caller registers afterwards (testing
// runs cleanups LIFO).
//
// Correctness notes:
//   - The baseline is built before any test opens a clone and is never
//     opened again afterwards: the only accesses are whole-file copies, so
//     clones cannot pollute it and concurrent tests cannot race it.
//   - Every clone lands in its own t.TempDir(), so parallel tests and
//     repeated runs under go test -count>1 each get a fresh, isolated file.
//   - The clone carries the full migration-chain schema; sqlite.Open
//     verifies the recorded schema_version and applies no migration work.
//   - Only the main database file is copied — never -shm/-wal. The baseline
//     close is verified sidecar-free (buildBaseline refuses otherwise), so
//     the main file is the complete database.
func OpenControlClone(t *testing.T) *sqlite.DB {
	t.Helper()
	ensureBaseline(t)
	dst := filepath.Join(t.TempDir(), controlDBName)
	copyFile(t, filepath.Join(baselineDir, controlDBName), dst)
	db, err := sqlite.Open(sqlite.Config{Path: dst})
	if err != nil {
		t.Fatalf("testutil: open cloned control db: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

// OpenControlCloneAt is OpenControlClone with the caller choosing the clone's
// file path instead of the helper's own t.TempDir. Fixtures whose subject
// derives paths from an instance directory (WAL sidecar assertions,
// restart-and-reopen flows) need the live control database at a SPECIFIC
// path — dir/control.db — which OpenControlClone cannot produce: every
// t.TempDir call creates a new numbered subdirectory, not the caller's
// directory. The parent directory of path must already exist (a t.TempDir is
// the normal caller). The opened database's Close is registered with
// t.Cleanup.
func OpenControlCloneAt(t *testing.T, path string) *sqlite.DB {
	t.Helper()
	ensureBaseline(t)
	copyFile(t, filepath.Join(baselineDir, controlDBName), path)
	db, err := sqlite.Open(sqlite.Config{Path: path})
	if err != nil {
		t.Fatalf("testutil: open cloned control db at %s: %v", path, err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

// ReopenControlDB opens an EXISTING control database at path (Bootstrap:
// false steady-state open, zero migration work) without copying anything.
// It is the restart half of OpenControlCloneAt: a fixture opens a clone at
// a known path, writes state, closes the database cleanly, and reopens the
// SAME file to prove the durable facts survive the process boundary. The
// opened database's Close is registered with t.Cleanup.
func ReopenControlDB(t *testing.T, path string) *sqlite.DB {
	t.Helper()
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("testutil: reopen control db at %s: %v", path, err)
	}
	db, err := sqlite.Open(sqlite.Config{Path: path})
	if err != nil {
		t.Fatalf("testutil: reopen control db at %s: %v", path, err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

// CloneBaselineFile copies the process-wide baseline control database into
// dir under the given file name and returns the destination path. Unlike
// OpenControlClone it does NOT open the copy: it is for boot-path fixtures
// whose subject performs its own sqlite.Open — a cmd/nasd boot, for example.
// The copy already sits at the migration chain tail, so that open verifies
// schema_version and applies zero migrations: the fixture keeps its own
// bootstrap semantics (fresh principals, first-install classification) while
// the per-test v1..vN migration replay — the sqlite package's own test
// subject — is lifted.
func CloneBaselineFile(t *testing.T, dir, name string) string {
	t.Helper()
	ensureBaseline(t)
	dst := filepath.Join(dir, name)
	copyFile(t, filepath.Join(baselineDir, controlDBName), dst)
	return dst
}

// copyFile copies src to dst, failing the test on any error.
func copyFile(tb testing.TB, src, dst string) {
	tb.Helper()
	in, err := os.Open(src)
	if err != nil {
		tb.Fatalf("testutil: open %s: %v", src, err)
	}
	defer in.Close()
	out, err := os.Create(dst)
	if err != nil {
		tb.Fatalf("testutil: create %s: %v", dst, err)
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		tb.Fatalf("testutil: copy %s to %s: %v", src, dst, err)
	}
	if err := out.Close(); err != nil {
		tb.Fatalf("testutil: close %s: %v", dst, err)
	}
}
