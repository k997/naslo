package recovery

// livehold_test.go — 防御性停服探针钉测(naslo-n272)。现象 → restore 的
// 停服前提只是文档约定(nasd 仍运行时操作员误跑 restore),restore.go 直接
// rename 活库:nasd 已打开 fd 继续写被改名的回滚产物,新库提升后既有连接
// 与新路径脑裂,revokeSessionsBeforePromotion 只作用文件层面管不住活进程。
// 根因 → 替换前没有「活库无人持有」的证据面;纯操作员约定不是防线。
// 修复 → 替换前(任何数据目录变更之前)对活库主文件做持有探针:生产探针
// 尝试 fcntl 全文件写锁,拿不到=有进程持有→typed PRECONDITION_REQUIRED
// 拒绝,报告「先 systemctl stop nasd」;探针可注入(测试替身)。
// 原则 → 能被误操作击穿的「前提」必须有防御性证据面;拒绝时零变更。
//
// rollback 同形腿(naslo-hi4y):回滚同样 rename 活库(活库改名进弃置
// 产物),脑裂面与 restore 逐字同形——同一探针、同一 typed 拒绝语义、
// 同一零变更纪律,钉测见文末两条 TestRollback*。
//
// 探针锁语义实机结论(2026-10-20,Linux,modernc.org/sqlite v1.60.1,
// 跨进程实验逐腿钉死,见 naslo-n272 提交信息):活 WAL 连接(写池空闲/
// 写事务中/query-only)恒持主库与 -shm 的 fcntl 记录锁;flock 探不到
// (SQLite 不用 flock);-wal 无持久锁;持有进程 SIGKILL 后锁即释放
// (陈旧 sidecar 在场但无锁,不误拒);fcntl 按进程判定,探针对本进程
// 自身连接天然失明(nas-recovery 的只读盘点连接不会误报)。

import (
	"bufio"
	"bytes"
	"context"
	"os"
	"os/exec"
	"strings"
	"testing"

	"naslo/internal/errs"
	"naslo/internal/sqlite"
)

// TestRestoreRefusedWhileLiveDBHeldAcrossProcesses:真实跨进程腿——另一
// 进程以 nasd 同款打开形状持有活库时,RestoreOffline 必须在任何变更之前
// typed 拒绝(W0 零变更);持有进程死亡后重跑,探针放行、完整替库成功。
// 本测试不用注入缝:它钉的是生产探针对真实文件锁的判定力。
func TestRestoreRefusedWhileLiveDBHeldAcrossProcesses(t *testing.T) {
	env := newRestoreEnv(t)
	ctx := context.Background()

	// 持有进程:以 nasd 的生产打开形状(sqlite.Open 双池+WAL)持有活库。
	cmd := exec.Command(os.Args[0], "-test.run=^TestRestoreLiveHoldHelper$", "-test.count=1")
	cmd.Env = append(os.Environ(),
		"NASLO_RESTORE_HOLD_CHILD=1",
		"NASLO_RESTORE_HOLD_DB="+env.liveDBPath())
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
	// 兜底收尸:任何断言失败路径都不给孤儿持有进程留活口。
	defer func() { _ = cmd.Process.Kill(); _ = cmd.Wait() }()
	ready := make(chan string, 1)
	go func() {
		line, _ := bufio.NewReader(stdout).ReadString('\n')
		ready <- line
	}()
	if line := <-ready; !strings.HasPrefix(line, "READY") {
		t.Fatalf("holder child did not report READY (line %q, stderr %s)", line, childErr.String())
	}

	// nasd 仍在运行:restore 必须 typed 拒绝,零变更(修前直接 rename
	// 活库即红)。
	receipt, err := RestoreOffline(ctx, confirmOpts(env))
	if err == nil {
		t.Fatal("restore proceeded while another process holds the live database; the rename would split nasd's open fd onto the rollback artifact (naslo-n272 red)")
	}
	if !errs.Is(err, errs.CodePreconditionRequired) {
		t.Fatalf("held-live restore = %v, want typed PRECONDITION_REQUIRED", err)
	}
	if !strings.Contains(err.Error(), "nasd") {
		t.Fatalf("refusal must tell the operator to stop nasd first, got %v", err)
	}
	// W0 零变更:活库原位原字节、无回滚产物、无 marker、回执零值。
	if d, _, derr := sha256File(env.liveDBPath()); derr != nil || d != env.oldDigest {
		t.Fatalf("live db must be untouched (digest %q err %v), want the old world %q", d, derr, env.oldDigest)
	}
	if _, serr := os.Stat(env.rollbackArtifactPath()); !os.IsNotExist(serr) {
		t.Fatalf("rollback artifact exists after refusal (stat err %v)", serr)
	}
	if m, merr := LoadCommitMarker(env.dir); merr != nil || m != nil {
		t.Fatalf("marker after refusal = %+v (%v), want none", m, merr)
	}
	if receipt.MarkerConsumed || receipt.RollbackArtifact != "" {
		t.Fatalf("receipt after refusal = %+v, want zero value", receipt)
	}

	// 持有进程死亡(SIGKILL:不给干净关闭,锁靠内核回收):重跑放行,
	// 完整替库成功——探针不把崩溃后的世界误锁死。
	if err := cmd.Process.Kill(); err != nil {
		t.Fatalf("kill holder child: %v", err)
	}
	_ = stdin.Close()
	_ = cmd.Wait()

	rerun, err := RestoreOffline(ctx, confirmOpts(env))
	if err != nil {
		t.Fatalf("restore after the holder died must proceed, got %v", err)
	}
	if rerun.DBIncarnation != env.facts.Manifest.DBIncarnation {
		t.Fatalf("incarnation after free restore = %q, want %q",
			rerun.DBIncarnation, env.facts.Manifest.DBIncarnation)
	}
	if _, serr := os.Stat(env.rollbackArtifactPath()); serr != nil {
		t.Fatalf("rollback artifact missing after free restore: %v", serr)
	}
}

// TestRestoreRefusedWithInjectedHeldProbe:注入缝替身腿(验收 1)——探针
// 报「锁被持有」时,RestoreOffline 必须在任何 rename(以及任何数据目录
// 变更:recovery 目录、marker)之前 typed 拒绝。缝的存在让「持有」成为
// 可确定性注入的事实,不依赖真实锁竞争。
func TestRestoreRefusedWithInjectedHeldProbe(t *testing.T) {
	env := newRestoreEnv(t)
	ctx := context.Background()
	before := treeDigest(t, env.dir)

	opts := confirmOpts(env)
	opts.LiveHoldProbe = func(path string) (bool, string) {
		if path != env.liveDBPath() {
			t.Errorf("probe path = %q, want the live database path %q", path, env.liveDBPath())
		}
		return true, "injected stand-in: lock held"
	}
	receipt, err := RestoreOffline(ctx, opts)
	if err == nil {
		t.Fatal("restore proceeded with the held-lock stand-in injected (naslo-n272 acceptance: typed refusal required)")
	}
	if !errs.Is(err, errs.CodePreconditionRequired) {
		t.Fatalf("injected-held restore = %v, want typed PRECONDITION_REQUIRED", err)
	}
	if !strings.Contains(err.Error(), "systemctl stop nasd") {
		t.Fatalf("refusal must carry the operator action, got %v", err)
	}
	if receipt.MarkerConsumed || receipt.RollbackArtifact != "" {
		t.Fatalf("receipt after refusal = %+v, want zero value", receipt)
	}
	// 零变更按整树钉:数据目录逐字节原样(修前此处已经 rename 过活库)。
	if after := treeDigest(t, env.dir); after != before {
		t.Fatalf("data dir changed by the refusal:\nbefore %s\nafter  %s", before, after)
	}
}

// TestRollbackRefusedWhileLiveDBHeldAcrossProcesses:回滚半边的真实跨
// 进程腿(naslo-hi4y)——替库完成后(回滚产物在场),另一进程以 nasd
// 同款打开形状持有活库时,RollbackOffline 必须在任何变更之前 typed 拒绝
// (零变更);持有进程死亡后重跑,探针放行、回滚完成。不用注入缝:钉的
// 是生产探针对真实文件锁的判定力(与 restore 侧跨进程腿同形)。
func TestRollbackRefusedWhileLiveDBHeldAcrossProcesses(t *testing.T) {
	env := newRestoreEnv(t)
	ctx := context.Background()

	// 回滚的世界前提:先替库,产物在场、活库是恢复世界。
	if _, err := RestoreOffline(ctx, confirmOpts(env)); err != nil {
		t.Fatalf("restore (rollback precondition): %v", err)
	}
	settled, _, err := sha256File(env.liveDBPath())
	if err != nil {
		t.Fatalf("digest restored world: %v", err)
	}

	// 持有进程:以 nasd 的生产打开形状(sqlite.Open 双池+WAL)持有活库。
	cmd := exec.Command(os.Args[0], "-test.run=^TestRestoreLiveHoldHelper$", "-test.count=1")
	cmd.Env = append(os.Environ(),
		"NASLO_RESTORE_HOLD_CHILD=1",
		"NASLO_RESTORE_HOLD_DB="+env.liveDBPath())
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
	defer func() { _ = cmd.Process.Kill(); _ = cmd.Wait() }()
	ready := make(chan string, 1)
	go func() {
		line, _ := bufio.NewReader(stdout).ReadString('\n')
		ready <- line
	}()
	if line := <-ready; !strings.HasPrefix(line, "READY") {
		t.Fatalf("holder child did not report READY (line %q, stderr %s)", line, childErr.String())
	}

	// nasd 仍在运行:rollback 必须 typed 拒绝,零变更(修前直接 rename
	// 活库即红——脑裂面与 restore 同形,naslo-hi4y)。
	receipt, err := RollbackOffline(ctx, RollbackOptions{DataDir: env.dir, Confirm: true})
	if err == nil {
		t.Fatal("rollback proceeded while another process holds the live database; the rename would split nasd's open fd onto the discarded artifact (naslo-hi4y red)")
	}
	if !errs.Is(err, errs.CodePreconditionRequired) {
		t.Fatalf("held-live rollback = %v, want typed PRECONDITION_REQUIRED", err)
	}
	if !strings.Contains(err.Error(), "nasd") {
		t.Fatalf("refusal must tell the operator to stop nasd first, got %v", err)
	}
	// 零变更:活库原位原字节、回滚产物仍在、弃置产物不在、回执零值。
	if d, _, derr := sha256File(env.liveDBPath()); derr != nil || d != settled {
		t.Fatalf("live db must be untouched (digest %q err %v), want the restored world %q", d, derr, settled)
	}
	if _, serr := os.Stat(env.rollbackArtifactPath()); serr != nil {
		t.Fatalf("rollback artifact must remain after refusal: %v", serr)
	}
	if _, serr := os.Stat(env.liveDBPath() + discardArtifactSuffix); !os.IsNotExist(serr) {
		t.Fatalf("discarded artifact exists after refusal (stat err %v)", serr)
	}
	if receipt.DiscardedArtifact != "" || receipt.AlreadyRolledBack {
		t.Fatalf("receipt after refusal = %+v, want zero value", receipt)
	}

	// 持有进程死亡(SIGKILL:锁靠内核回收):重跑放行,回滚完成——探针
	// 不把崩溃后的世界误锁死。
	if err := cmd.Process.Kill(); err != nil {
		t.Fatalf("kill holder child: %v", err)
	}
	_ = stdin.Close()
	_ = cmd.Wait()

	rerun, err := RollbackOffline(ctx, RollbackOptions{DataDir: env.dir, Confirm: true})
	if err != nil {
		t.Fatalf("rollback after the holder died must proceed, got %v", err)
	}
	if got := peekIncarnation(t, env.liveDBPath()); got != env.incarnation {
		t.Fatalf("incarnation after free rollback = %q, want the old world %q", got, env.incarnation)
	}
	if _, err := os.Stat(rerun.DiscardedArtifact); err != nil {
		t.Fatalf("discarded artifact missing after free rollback: %v", err)
	}
}

// TestRollbackRefusedWithInjectedHeldProbe:回滚半边的注入缝替身腿
// (naslo-hi4y,与 restore 侧同形)——探针报「锁被持有」时,
// RollbackOffline 必须在任何数据目录变更(含产物库的会话撤销)之前
// typed 拒绝。
func TestRollbackRefusedWithInjectedHeldProbe(t *testing.T) {
	env := newRestoreEnv(t)
	ctx := context.Background()
	if _, err := RestoreOffline(ctx, confirmOpts(env)); err != nil {
		t.Fatalf("restore (rollback precondition): %v", err)
	}
	before := treeDigest(t, env.dir)

	opts := RollbackOptions{DataDir: env.dir, Confirm: true}
	opts.LiveHoldProbe = func(path string) (bool, string) {
		if path != env.liveDBPath() {
			t.Errorf("probe path = %q, want the live database path %q", path, env.liveDBPath())
		}
		return true, "injected stand-in: lock held"
	}
	receipt, err := RollbackOffline(ctx, opts)
	if err == nil {
		t.Fatal("rollback proceeded with the held-lock stand-in injected (naslo-hi4y acceptance: typed refusal required)")
	}
	if !errs.Is(err, errs.CodePreconditionRequired) {
		t.Fatalf("injected-held rollback = %v, want typed PRECONDITION_REQUIRED", err)
	}
	if !strings.Contains(err.Error(), "systemctl stop nasd") {
		t.Fatalf("refusal must carry the operator action, got %v", err)
	}
	if receipt.DiscardedArtifact != "" || receipt.AlreadyRolledBack {
		t.Fatalf("receipt after refusal = %+v, want zero value", receipt)
	}
	// 零变更按整树钉:数据目录逐字节原样(含回滚产物——修前撤销会话
	// 已先改写产物库)。
	if after := treeDigest(t, env.dir); after != before {
		t.Fatalf("data dir changed by the refusal:\nbefore %s\nafter  %s", before, after)
	}
}

// TestRestoreLiveHoldHelper 是上面跨进程腿的子进程:仅在被显式注入环境时
// 工作,以生产形状打开指定库并持到被父进程 SIGKILL。
func TestRestoreLiveHoldHelper(t *testing.T) {
	if os.Getenv("NASLO_RESTORE_HOLD_CHILD") != "1" {
		t.Skip("helper process only")
	}
	db, err := sqlite.Open(sqlite.Config{Path: os.Getenv("NASLO_RESTORE_HOLD_DB")})
	if err != nil {
		t.Logf("child open: %v", err)
		os.Exit(2)
	}
	if _, err := os.Stdout.WriteString("READY\n"); err != nil {
		os.Exit(3)
	}
	<-make(chan struct{}) // 持库直到父进程 SIGKILL(子进程永不返回)
	_ = db.Close()
}
