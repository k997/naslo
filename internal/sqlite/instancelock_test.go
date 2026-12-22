package sqlite

// 单实例护栏钉测(naslo-89cn)。现象 → NX-0501 的孤儿 run 归档安全性
// 完全依赖「每 pass 全程持有进程内 worker slot」,而仓库无机制阻止第二
// 个 nasd 打开同一控制库:双进程时第二个 RunSync 可 CAS 归档第一个进程
// 仍在推进的活 run,同 job 双 pass 并发写两端点与账本。
// 根因 → 控制库打开面没有跨进程所有权证据;worker slot 只是进程内事实。
// 修复 → Open 对 <db>.instance.lock 持排他 flock(独立于 SQLite 自身的
// fcntl 锁面),拿不到即 typed INSTANCE_HELD 拒绝并报持有者线索;Close/
// 进程死亡释放。
// 原则 → 「必须有 owner 才能推进」的判定需要跨进程可证明的所有权证据;
// 进程内约定挡不住第二个进程。
//
// 锁语义实机结论(2026-10-20,Linux 6.2,modernc.org/sqlite v1.60.1,
// 实验程序逐腿钉死,见票 naslo-89cn 提交信息):
//   - modernc SQLite 在 Linux 上用 fcntl POSIX 记录锁,不用 flock:对活
//     WAL 连接所在的主库/-shm 文件,flock EX 恒可获取,fcntl WRLCK 恒失败;
//   - flock 与 fcntl 是两套独立机制:护栏锁文件用 flock 不与 SQLite 的
//     任何锁(WAL 与否)互扰——这是选 flock 的结构性理由,不是巧合。

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"naslo/internal/errs"
)

// wantInstanceHeld 以字面量钉 wire 码:测试独立于实现常量,同时把
// INSTANCE_HELD 这个对外契约值钉死。
const wantInstanceHeld = errs.Code("INSTANCE_HELD")

// TestSecondOpenOfSameDatabaseRefused:同一库文件上的第二个打开序列必须
// typed 拒绝——无论来自另一个进程还是本进程的第二个句柄(flock 按打开
// 文件描述符判定,同进程两个 fd 同样互斥)。
func TestSecondOpenOfSameDatabaseRefused(t *testing.T) {
	path := filepath.Join(t.TempDir(), "control.db")
	first, err := Open(Config{Path: path, Bootstrap: true})
	if err != nil {
		t.Fatalf("first open: %v", err)
	}
	defer func() { _ = first.Close() }()

	second, err := Open(Config{Path: path})
	if err == nil {
		_ = second.Close()
		t.Fatal("second open on the same database file succeeded; a second control-plane handle on one database must be refused (this is the naslo-89cn red: two nasd processes could both run sync passes against one control database)")
	}
	if !errs.Is(err, wantInstanceHeld) {
		t.Fatalf("second open = %v, want typed %s", err, wantInstanceHeld)
	}
	// 拒绝必须带可回查的线索:锁文件路径与持有者提示。
	var te *errs.Error
	if !errors.As(err, &te) || te.Details["lock"] == "" {
		t.Fatalf("refusal must name the lock file path, got %+v", te)
	}
}

// TestInstanceLockReleasedOnClose:干净 Close 释放护栏——重启序列
// (open→close→open)是合法形状,不得被误伤。
func TestInstanceLockReleasedOnClose(t *testing.T) {
	path := filepath.Join(t.TempDir(), "control.db")
	first, err := Open(Config{Path: path, Bootstrap: true})
	if err != nil {
		t.Fatalf("first open: %v", err)
	}
	if err := first.Close(); err != nil {
		t.Fatalf("first close: %v", err)
	}
	second, err := Open(Config{Path: path})
	if err != nil {
		t.Fatalf("reopen after clean close must succeed, got %v", err)
	}
	_ = second.Close()
}

// TestRefusedMissingOpenStillTouchesNothing:缺库不 bootstrap 的拒绝
// 保持「文件系统零触碰」——护栏的获取必须排在该分类之后,不得先落锁文件。
func TestRefusedMissingOpenStillTouchesNothing(t *testing.T) {
	path := filepath.Join(t.TempDir(), "absent.db")
	_, err := Open(Config{Path: path})
	if !errs.Is(err, CodeRecoveryRequired) {
		t.Fatalf("missing without bootstrap = %v, want RECOVERY_REQUIRED", err)
	}
	for _, p := range []string{path, path + ".instance.lock"} {
		if _, serr := os.Stat(p); !os.IsNotExist(serr) {
			t.Fatalf("refused open must not create %s", p)
		}
	}
}

// TestInstanceLockHeldAcrossProcesses:真实双进程腿——子进程持库,
// 父进程的 Open 必须 typed 拒绝并报持有者(pid);子进程被 SIGKILL(非
// 干净关闭)后锁随进程死亡释放,父进程可重开。「进程退出后锁可重开」
// 用 SIGKILL 钉:证明释放靠内核回收 fd,不依赖应用程序的关闭路径。
func TestInstanceLockHeldAcrossProcesses(t *testing.T) {
	path := filepath.Join(t.TempDir(), "control.db")
	first, err := Open(Config{Path: path, Bootstrap: true})
	if err != nil {
		t.Fatalf("bootstrap parent database: %v", err)
	}
	if err := first.Close(); err != nil {
		t.Fatalf("close parent database before handing it to the child: %v", err)
	}

	cmd := exec.Command(os.Args[0], "-test.run=^TestInstanceLockHolderHelper$", "-test.count=1")
	cmd.Env = append(os.Environ(),
		"NASLO_INSTANCE_LOCK_CHILD=1",
		"NASLO_INSTANCE_LOCK_DB="+path)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	var childErr bytes.Buffer
	cmd.Stderr = &childErr
	if err := cmd.Start(); err != nil {
		t.Fatalf("start holder child: %v", err)
	}
	ready := make(chan string, 1)
	go func() {
		line, _ := bufio.NewReader(stdout).ReadString('\n')
		ready <- line
	}()
	if line := <-ready; !strings.HasPrefix(line, "READY") {
		_ = cmd.Process.Kill()
		t.Fatalf("holder child did not report READY (line %q, stderr %s)", line, childErr.String())
	}

	// 子进程持库:本进程的第二个打开序列必须 typed 拒绝,持有者线索
	// 指向子进程 pid。
	_, err = Open(Config{Path: path})
	if err == nil {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		t.Fatal("open while another process holds the database succeeded; this is the naslo-89cn red (two nasd processes on one control database)")
	}
	if !errs.Is(err, wantInstanceHeld) {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		t.Fatalf("cross-process second open = %v, want typed %s", err, wantInstanceHeld)
	}
	var te *errs.Error
	if !errors.As(err, &te) {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		t.Fatalf("cross-process refusal must be a typed error, got %T", err)
	}
	if want := fmt.Sprintf("pid=%d", cmd.Process.Pid); !strings.Contains(te.Details["holder"], want) {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		t.Fatalf("holder hint %q must name the live child (%s)", te.Details["holder"], want)
	}

	// SIGKILL:不给子进程任何干净关闭的机会——重开成功证明锁释放
	// 属于内核 fd 回收语义,崩溃的持有者不会把库永久锁死。
	if err := cmd.Process.Kill(); err != nil {
		t.Fatalf("kill holder child: %v", err)
	}
	_ = stdin.Close()
	_ = cmd.Wait()

	reopened, err := Open(Config{Path: path})
	if err != nil {
		t.Fatalf("reopen after holder process death must succeed, got %v", err)
	}
	_ = reopened.Close()
}

// TestInstanceLockHolderHelper 是 TestInstanceLockHeldAcrossProcesses 的
// 子进程腿:仅在被显式注入环境时工作,否则跳过。
func TestInstanceLockHolderHelper(t *testing.T) {
	if os.Getenv("NASLO_INSTANCE_LOCK_CHILD") != "1" {
		t.Skip("helper process only")
	}
	db, err := Open(Config{Path: os.Getenv("NASLO_INSTANCE_LOCK_DB")})
	if err != nil {
		fmt.Fprintf(os.Stderr, "child open: %v\n", err)
		os.Exit(2)
	}
	fmt.Println("READY")
	// 持库直到父进程关闭 stdin 或 SIGKILL。
	_, _ = io.Copy(io.Discard, os.Stdin)
	_ = db.Close()
}

// TestFileLevelAliasOpenRefused(naslo-tnh5):库文件级别名(hardlink;单
// 文件 bind-mount 是同一「一个 inode 两条路径」形状)下,两个路径各落
// 各的 <路径>.instance.lock——不同目录、不同锁文件,两个打开序列的
// flock 全部成功,修前第二打开整个成功,BackupFenced 单写论证被击穿
// (备份工具对活库 hardlink 快照后误当生产库打开正是此形状)。修后:
// 护栏在库主文件 inode 上另持排他 flock(flock 锚定 inode,任一路径
// 打开的同一文件互斥;与 SQLite 自身的 fcntl 锁面互不相扰——实机结论
// 见文件头),并把库 dev/inode 写进锁文件作持有者线索;别名路径的第
// 二打开序列必须 typed INSTANCE_HELD 拒绝。
func TestFileLevelAliasOpenRefused(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "control.db")
	first, err := Open(Config{Path: path, Bootstrap: true})
	if err != nil {
		t.Fatalf("first open: %v", err)
	}
	defer func() { _ = first.Close() }()

	aliasDir := t.TempDir()
	alias := filepath.Join(aliasDir, "snapshot.db")
	if err := os.Link(path, alias); err != nil {
		t.Fatalf("hardlink alias: %v", err)
	}
	second, err := Open(Config{Path: alias})
	if err == nil {
		_ = second.Close()
		t.Fatal("open via a hardlink alias succeeded; the alias flocked its own <alias>.instance.lock while pointing at the same database inode (naslo-tnh5 red: file-level alias double open breaks the single-writer argument)")
	}
	if !errs.Is(err, wantInstanceHeld) {
		t.Fatalf("alias open = %v, want typed %s", err, wantInstanceHeld)
	}
	var te *errs.Error
	if !errors.As(err, &te) || te.Details["identity"] == "" {
		t.Fatalf("alias refusal must name the contested database identity, got %+v", te)
	}
}

// TestDirectorySymlinkAliasStillOneLockFile:目录级符号链接别名必须仍被
// 拒绝——修前即安全(别名路径的锁文件与原路径锁文件同目录 inode + 同
// 名 = 同一锁文件,flock 互斥),修复引入 EvalSymlinks(父目录)规范化
// 后不得回退;本用例把该安全性钉成显式回归测试。
func TestDirectorySymlinkAliasStillOneLockFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "control.db")
	first, err := Open(Config{Path: path, Bootstrap: true})
	if err != nil {
		t.Fatalf("first open: %v", err)
	}
	defer func() { _ = first.Close() }()

	linkDir := filepath.Join(t.TempDir(), "linked-dir")
	if err := os.Symlink(dir, linkDir); err != nil {
		t.Fatalf("symlink directory alias: %v", err)
	}
	_, err = Open(Config{Path: filepath.Join(linkDir, "control.db")})
	if !errs.Is(err, wantInstanceHeld) {
		t.Fatalf("directory-symlink alias open = %v, want typed %s (one database, one lock file — this safety predates naslo-tnh5 and must not regress)", err, wantInstanceHeld)
	}
}
