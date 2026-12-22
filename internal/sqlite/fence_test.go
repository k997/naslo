package sqlite

// fence window 与反向恢复的钉测(naslo-lrj.4):
//
//   - 单一 fence window:fixation 相位内发起的并发 Mutate 只能阻塞在
//     写池上(唯一写连接被窗口检出),短 ctx 到期 = typed 拒绝——窗口
//     没有被交错;窗口关闭后同一写入照常落库(确定性:并发写同步地
//     跑在 fixate 回调里,ctx 有界,零 sleep);
//   - 窗口后的写不在窗口快照里;下一次 fenced 备份携带它(两臂);
//   - fixate 出错 = 事务回滚 + 不落目标文件(fail-closed);
//   - RestoreSnapshot 用 Online Backup API 反向替换活库内容,恢复后
//     读回即所见;活库自身作源是 typed 拒绝,缺席源是 typed NOT_FOUND。

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"naslo/internal/errs"
)

func mustMutate(t *testing.T, db *DB, stmt string, args ...any) {
	t.Helper()
	if err := db.Mutate(context.Background(), func(tx *sql.Tx) error {
		_, err := tx.Exec(stmt, args...)
		return err
	}); err != nil {
		t.Fatalf("mutate %s: %v", stmt, err)
	}
}

// TestBackupFencedWindowRefusesConcurrentWriter 钉单一 fence window:
// fixate 回调内同步发起的并发 Mutate(150ms ctx)阻塞在写池上直至
// ctx 到期——typed 拒绝而非交错;窗口关闭后同一写入照常落库。
func TestBackupFencedWindowRefusesConcurrentWriter(t *testing.T) {
	db := mustOpen(t, Config{Path: filepath.Join(t.TempDir(), "fenced.db"), Bootstrap: true})
	defer func() { _ = db.Close() }()
	mustMutate(t, db, "CREATE TABLE t (v INTEGER)")

	var windowRefusal error
	fixate := func(tx *sql.Tx) error {
		// 窗口已封(唯一写连接被检出):这次 Mutate 只能阻塞在池上,
		// 150ms ctx 到期即窗口内被拒的确定性证据(零 sleep、零竞态)。
		ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
		defer cancel()
		windowRefusal = db.Mutate(ctx, func(tx *sql.Tx) error {
			_, err := tx.Exec("INSERT INTO t (v) VALUES (1)")
			return err
		})
		return nil
	}
	snapshot := filepath.Join(t.TempDir(), "snap.db")
	if err := db.BackupFenced(context.Background(), snapshot, fixate); err != nil {
		t.Fatalf("BackupFenced: %v", err)
	}
	if windowRefusal == nil {
		t.Fatal("concurrent Mutate inside the fence window succeeded; the window is not single")
	}
	if !strings.Contains(windowRefusal.Error(), "begin write tx") {
		t.Fatalf("refusal must come from the blocked write begin, got: %v", windowRefusal)
	}
	// 窗口关闭后同一写入照常。
	mustMutate(t, db, "INSERT INTO t (v) VALUES (2)")
	var n int
	if err := db.Read(context.Background(), func(q Querier) error {
		return q.QueryRowContext(context.Background(), "SELECT count(*) FROM t").Scan(&n)
	}); err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatalf("rows after window = %d, want 1", n)
	}
}

// TestBackupFencedSnapshotExcludesPostWindowWrite 两臂:窗口后的写不在
// 窗口快照里;下一次 fenced 备份携带它。
func TestBackupFencedSnapshotExcludesPostWindowWrite(t *testing.T) {
	db := mustOpen(t, Config{Path: filepath.Join(t.TempDir(), "fenced.db"), Bootstrap: true})
	defer func() { _ = db.Close() }()
	mustMutate(t, db, "CREATE TABLE t (v INTEGER)")
	mustMutate(t, db, "INSERT INTO t (v) VALUES (7)")

	snapshot := filepath.Join(t.TempDir(), "snap.db")
	if err := db.BackupFenced(context.Background(), snapshot, func(tx *sql.Tx) error { return nil }); err != nil {
		t.Fatalf("BackupFenced: %v", err)
	}
	// 窗口之后的写:必须在窗口快照之外。
	mustMutate(t, db, "INSERT INTO t (v) VALUES (8)")

	first := mustOpen(t, Config{Path: snapshot, Bootstrap: false})
	var n int
	if err := first.Read(context.Background(), func(q Querier) error {
		return q.QueryRowContext(context.Background(), "SELECT count(*) FROM t").Scan(&n)
	}); err != nil {
		t.Fatal(err)
	}
	_ = first.Close()
	if n != 1 {
		t.Fatalf("post-window write leaked into the fenced snapshot: %d rows, want 1", n)
	}

	snapshot2 := filepath.Join(t.TempDir(), "snap2.db")
	if err := db.BackupFenced(context.Background(), snapshot2, func(tx *sql.Tx) error { return nil }); err != nil {
		t.Fatalf("BackupFenced #2: %v", err)
	}
	second := mustOpen(t, Config{Path: snapshot2, Bootstrap: false})
	if err := second.Read(context.Background(), func(q Querier) error {
		return q.QueryRowContext(context.Background(), "SELECT count(*) FROM t").Scan(&n)
	}); err != nil {
		t.Fatal(err)
	}
	_ = second.Close()
	if n != 2 {
		t.Fatalf("second snapshot lost the post-window write: %d rows, want 2", n)
	}
}

// TestBackupFencedFixationFailureAborts fixate 出错:事务回滚、目标
// 文件不落、活动库未动。
func TestBackupFencedFixationFailureAborts(t *testing.T) {
	db := mustOpen(t, Config{Path: filepath.Join(t.TempDir(), "fenced.db"), Bootstrap: true})
	defer func() { _ = db.Close() }()
	mustMutate(t, db, "CREATE TABLE t (v INTEGER)")
	mustMutate(t, db, "INSERT INTO t (v) VALUES (1)")

	snapshot := filepath.Join(t.TempDir(), "snap.db")
	fixate := func(tx *sql.Tx) error { return errors.New("scripted fixation failure") }
	if err := db.BackupFenced(context.Background(), snapshot, fixate); err == nil {
		t.Fatal("fixate failure must abort the fenced backup")
	}
	if _, err := os.Stat(snapshot); !os.IsNotExist(err) {
		t.Fatalf("aborted fenced backup left a target file behind: %v", err)
	}
	var n int
	if err := db.Read(context.Background(), func(q Querier) error {
		return q.QueryRowContext(context.Background(), "SELECT count(*) FROM t").Scan(&n)
	}); err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatalf("live database rows = %d, want 1", n)
	}
}

// TestBackupFencedRequiresFixation nil fixate 是配置 bug(typed 拒绝,
// 不是普通 Backup 的别名)。
func TestBackupFencedRequiresFixation(t *testing.T) {
	db := mustOpen(t, Config{Path: filepath.Join(t.TempDir(), "fenced.db"), Bootstrap: true})
	defer func() { _ = db.Close() }()
	if err := db.BackupFenced(context.Background(), filepath.Join(t.TempDir(), "s.db"), nil); !errs.Is(err, errs.CodeInternal) {
		t.Fatalf("nil fixate: want typed INTERNAL, got %v", err)
	}
}

// TestRestoreSnapshotReplacesLiveContent 反向恢复:快照内容替换活库
// (快照后的写被恢复抹掉),恢复后读回即快照事实,写路径照常。
func TestRestoreSnapshotReplacesLiveContent(t *testing.T) {
	db := mustOpen(t, Config{Path: filepath.Join(t.TempDir(), "live.db"), Bootstrap: true})
	defer func() { _ = db.Close() }()
	mustMutate(t, db, "CREATE TABLE t (v INTEGER)")
	mustMutate(t, db, "INSERT INTO t (v) VALUES (1)")

	snapshot := filepath.Join(t.TempDir(), "snap.db")
	if err := db.Backup(context.Background(), snapshot); err != nil {
		t.Fatalf("Backup: %v", err)
	}
	// 快照之后的写:恢复必须抹掉它。
	mustMutate(t, db, "INSERT INTO t (v) VALUES (2)")

	if err := db.RestoreSnapshot(context.Background(), snapshot); err != nil {
		t.Fatalf("RestoreSnapshot: %v", err)
	}
	var n int
	if err := db.Read(context.Background(), func(q Querier) error {
		return q.QueryRowContext(context.Background(), "SELECT count(*) FROM t").Scan(&n)
	}); err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatalf("live rows after restore = %d, want 1 (post-snapshot write must be gone)", n)
	}
	// 恢复后的库仍是活的:写路径照常。
	mustMutate(t, db, "INSERT INTO t (v) VALUES (3)")
}

// TestRestoreSnapshotRefusesForeignSources 活库自身作源 = typed 拒绝
// (自替换是未定义结局);缺席源 = typed NOT_FOUND。
func TestRestoreSnapshotRefusesForeignSources(t *testing.T) {
	db := mustOpen(t, Config{Path: filepath.Join(t.TempDir(), "live.db"), Bootstrap: true})
	defer func() { _ = db.Close() }()
	if err := db.RestoreSnapshot(context.Background(), db.path); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("self source: want typed refusal, got %v", err)
	}
	if err := db.RestoreSnapshot(context.Background(), filepath.Join(t.TempDir(), "missing.db")); !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("missing source: want typed NOT_FOUND, got %v", err)
	}
}

// TestRestoreSnapshotRefusesLiveFileAliases(naslo-ptcm F):源即活库守卫
// 必须穿透路径别名——db.path 是 canonicalDatabasePath 规范形态(父目录
// 过 EvalSymlinks),仅 filepath.Abs 的等值检查关不住两类形状:
//
//   - 符号链接父目录指向活库:别名串与 db.path 字面不等,等值检查必过;
//   - 活库 hardlink:任何路径规范化都穿透不了别名 inode,须对持有中的
//     库文件 fd 做 (dev,ino) 级比对(照 TestFileLevelAliasOpenRefused
//     形状)。
//
// 两类都必须 typed 拒绝。生产路径不可达(源来自受控快照目录),这是纵深
// 防御缺口,不是可达面修复。
func TestRestoreSnapshotRefusesLiveFileAliases(t *testing.T) {
	dir := t.TempDir()
	db := mustOpen(t, Config{Path: filepath.Join(dir, "live.db"), Bootstrap: true})
	defer func() { _ = db.Close() }()

	// 夹具一:符号链接父目录指向活库。
	linkDir := filepath.Join(t.TempDir(), "linked-dir")
	if err := os.Symlink(dir, linkDir); err != nil {
		t.Fatalf("symlink directory alias: %v", err)
	}
	if err := db.RestoreSnapshot(context.Background(), filepath.Join(linkDir, "live.db")); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("symlinked-parent alias restore = %v, want typed refusal (an Abs-only equality check cannot see through the parent symlink)", err)
	}

	// 夹具二:活库 hardlink。
	hardlink := filepath.Join(t.TempDir(), "snapshot.db")
	if err := os.Link(filepath.Join(dir, "live.db"), hardlink); err != nil {
		t.Fatalf("hardlink alias: %v", err)
	}
	if err := db.RestoreSnapshot(context.Background(), hardlink); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("hardlink alias restore = %v, want typed refusal (no path normalization sees through a hardlink — the (dev,ino) comparison must)", err)
	}
}

// TestBackupRefusesLiveFileAliases(naslo-kh6j):Backup/BackupFenced 的目标
// 即活库守卫,TestRestoreSnapshotRefusesLiveFileAliases 的镜像(ptcm F 只
// 修了恢复方向,备份方向的目标路径两道守卫此前缺席)。备份入口先
// removeBackupTarget(targetPath) 再落新文件——若目标经目录符号链接/
// hardlink 解析到活库主文件,会先 unlink 活库主文件及 -wal/-shm 三件套。
// 同样两类形状:
//
//   - 符号链接父目录指向活库:别名串与 db.path 字面不等,等值检查必过;
//   - 活库 hardlink:路径规范化穿透不了别名 inode,须对持有中的库文件
//     fd 做 (dev,ino) 级比对。
//
// 两个入口(Backup 与 BackupFenced)对两类形状都必须 typed 拒绝。生产
// 调用方(MkdirTemp 路径)使别名目标不可达,这是纵深防御缺口,不是可达
// 面修复。
func TestBackupRefusesLiveFileAliases(t *testing.T) {
	dir := t.TempDir()
	db := mustOpen(t, Config{Path: filepath.Join(dir, "live.db"), Bootstrap: true})
	defer func() { _ = db.Close() }()
	mustMutate(t, db, "CREATE TABLE t (v INTEGER)")

	// 夹具一:符号链接父目录指向活库。
	linkDir := filepath.Join(t.TempDir(), "linked-dir")
	if err := os.Symlink(dir, linkDir); err != nil {
		t.Fatalf("symlink directory alias: %v", err)
	}
	alias := filepath.Join(linkDir, "live.db")
	if err := db.Backup(context.Background(), alias); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("symlinked-parent alias backup = %v, want typed refusal (the entry unlinks the target trio before copying — the guard must fire first)", err)
	}
	if err := db.BackupFenced(context.Background(), alias, func(tx *sql.Tx) error { return nil }); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("symlinked-parent alias fenced backup = %v, want typed refusal", err)
	}

	// 夹具二:活库 hardlink。
	hardlink := filepath.Join(t.TempDir(), "snapshot.db")
	if err := os.Link(filepath.Join(dir, "live.db"), hardlink); err != nil {
		t.Fatalf("hardlink alias: %v", err)
	}
	if err := db.Backup(context.Background(), hardlink); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("hardlink alias backup = %v, want typed refusal (no path normalization sees through a hardlink — the (dev,ino) comparison must)", err)
	}
	if err := db.BackupFenced(context.Background(), hardlink, func(tx *sql.Tx) error { return nil }); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("hardlink alias fenced backup = %v, want typed refusal", err)
	}

	// 守卫拒绝后活库本体必须原封未动(被拒绝的入口不得留下半途副作用)。
	var n int
	if err := db.Read(context.Background(), func(q Querier) error {
		return q.QueryRowContext(context.Background(), "SELECT count(*) FROM sqlite_master WHERE type='table' AND name='t'").Scan(&n)
	}); err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatalf("live database was disturbed by a refused backup: table t missing")
	}
}
