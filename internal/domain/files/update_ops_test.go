//go:build linux

package files

// update_ops_test.go — 条件覆盖写动词的验收(naslo-98xy):真实文件效果、
// 版本前置条件、typed 拒绝、逐请求授权、UNCERTAIN 不假装成功、保留命名
// 空间拒绝、权限位保真、配额闸零效应拒绝。全部走真临时目录 + 真锚定
// 原语(与生产同路径,write_ops_test.go 同款纪律)。

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"naslo/internal/errs"
)

func TestUpdateReplacesContentAndObserves(t *testing.T) {
	f := writeFixtureWith(t, allowAllAuthorizer{})
	f.writeRel(t, "notes/todo.md", "old body")
	before := f.identity(t, "notes/todo.md")
	wantMode := f.statRel(t, "notes/todo.md").Mode().Perm()

	res, err := f.svc.UpdateFile(context.Background(), "alice", testRootID, "notes/todo.md",
		[]byte("new body\n"), &before)
	if err != nil {
		t.Fatalf("UpdateFile: %v", err)
	}
	if res.Path != "notes/todo.md" || res.RootID != testRootID {
		t.Fatalf("unexpected result: %+v", res)
	}
	if got := f.readRel(t, "notes/todo.md"); got != "new body\n" {
		t.Fatalf("content was not replaced: %q", got)
	}
	if res.Size != int64(len("new body\n")) {
		t.Fatalf("result size = %d, want %d", res.Size, len("new body\n"))
	}
	// 写后必观察:返回版本 = 生效后目标的真实身份,且与替换前不同
	// (替换是新 inode,版本轴不变)。
	after := f.identity(t, "notes/todo.md")
	if res.Version != after {
		t.Fatalf("result version %+v != fresh observation %+v", res.Version, after)
	}
	if after == before {
		t.Fatal("the version evidence did not move across the replacement")
	}
	// 权限位跟随被替换对象(替换是同一对象的再内容化)。
	if got := f.statRel(t, "notes/todo.md").Mode().Perm(); got != wantMode {
		t.Fatalf("mode = %v, want preserved %v", got, wantMode)
	}
	// staging 保留段零残留(目录本身是共享保留段,存在是常态;更新面
	// 的痕迹是 upd-* 平铺文件)。
	if leftovers := updateTempsOnDisk(f); len(leftovers) > 0 {
		t.Fatalf("the update left staging evidence behind: %v", leftovers)
	}
}

// updateTempsOnDisk 列出夹具 staging 保留段内的 upd-* 平铺文件(测试辅助:
// 零残留断言只针对更新面自己的痕迹)。
func updateTempsOnDisk(f *filesFixture) []string {
	entries, err := os.ReadDir(filepath.Join(f.root, stagingNamespace))
	if err != nil {
		return nil
	}
	var out []string
	for _, de := range entries {
		if !de.IsDir() && strings.HasPrefix(de.Name(), updateStagingPrefix) {
			out = append(out, de.Name())
		}
	}
	return out
}

func TestUpdateConditionalConflict(t *testing.T) {
	f := writeFixtureWith(t, allowAllAuthorizer{})
	f.writeRel(t, "doc.txt", "v1")
	stale := f.identity(t, "doc.txt")
	// 外部写(编辑器打开期间文件被换):期望身份失效。
	f.writeRel(t, "doc.txt", "v2 by someone else")
	_, err := f.svc.UpdateFile(context.Background(), "alice", testRootID, "doc.txt",
		[]byte("my edit"), &stale)
	if !errs.Is(err, errs.CodeVersionConflict) {
		t.Fatalf("UpdateFile = %v, want RESOURCE_VERSION_CONFLICT", err)
	}
	if got := f.readRel(t, "doc.txt"); got != "v2 by someone else" {
		t.Fatalf("the concurrent write was disturbed: %q", got)
	}
}

func TestUpdateUnconditionalWithoutExpect(t *testing.T) {
	f := writeFixtureWith(t, allowAllAuthorizer{})
	f.writeRel(t, "doc.txt", "v1")
	res, err := f.svc.UpdateFile(context.Background(), "alice", testRootID, "doc.txt",
		[]byte("forced"), nil)
	if err != nil {
		t.Fatalf("UpdateFile: %v", err)
	}
	if got := f.readRel(t, "doc.txt"); got != "forced" || res.Size != int64(len("forced")) {
		t.Fatalf("unconditional replacement did not land: %+v %q", res, got)
	}
}

func TestUpdateEmptyContentTruncates(t *testing.T) {
	f := writeFixtureWith(t, allowAllAuthorizer{})
	f.writeRel(t, "log.txt", "entries")
	id := f.identity(t, "log.txt")
	res, err := f.svc.UpdateFile(context.Background(), "alice", testRootID, "log.txt", []byte{}, &id)
	if err != nil {
		t.Fatalf("UpdateFile empty: %v", err)
	}
	if res.Size != 0 || f.readRel(t, "log.txt") != "" {
		t.Fatalf("empty replacement did not truncate: %+v %q", res, f.readRel(t, "log.txt"))
	}
}

func TestUpdateRefusals(t *testing.T) {
	f := writeFixtureWith(t, allowAllAuthorizer{})
	f.writeRel(t, "plain.txt", "keep")
	f.mkdirRel(t, "adir")
	if err := os.Symlink("plain.txt", filepath.Join(f.root, "link.txt")); err != nil {
		t.Fatal(err)
	}
	want := []struct {
		name, rel string
		code      errs.Code
	}{
		{"missing object", "ghost.txt", errs.CodeNotFound},
		{"directory target", "adir", errs.CodeUnsupported},
		{"symlink target is not followed", "link.txt", errs.CodeUnsupported},
		{"missing parent", "nope/f.txt", errs.CodeNotFound},
		{"root itself", ".", errs.CodeSchemaInvalid},
		{"staging namespace", ".naslo-staging/x", errs.CodeSchemaInvalid},
		{"traversal", "../escape.txt", errs.CodeSchemaInvalid},
	}
	for _, tc := range want {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := f.svc.UpdateFile(context.Background(), "alice", testRootID, tc.rel, []byte("x"), nil); !errs.Is(err, tc.code) {
				t.Fatalf("UpdateFile(%q) = %v, want %s", tc.rel, err, tc.code)
			}
		})
	}
	if got := f.readRel(t, "plain.txt"); got != "keep" {
		t.Fatalf("a refused update disturbed an unrelated file: %q", got)
	}
	if _, err := os.Stat(filepath.Join(f.root, "escape.txt")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("a refused update escaped the tree")
	}
}

func TestUpdateUnauthorized(t *testing.T) {
	f := writeFixtureWith(t, refusingAuthorizer{})
	f.writeRel(t, "a.txt", "original")
	if _, err := f.svc.UpdateFile(context.Background(), "alice", testRootID, "a.txt", []byte("x"), nil); !errs.Is(err, errs.CodePermissionDenied) {
		t.Fatalf("UpdateFile = %v, want PERMISSION_DENIED", err)
	}
	if got := f.readRel(t, "a.txt"); got != "original" {
		t.Fatalf("unauthorized update disturbed the file: %q", got)
	}
}

func TestUpdateDurabilityUncertainIsNotSuccess(t *testing.T) {
	f := writeFixtureWith(t, allowAllAuthorizer{})
	f.writeRel(t, "d.txt", "old")
	realFsync := fsyncFdFn
	t.Cleanup(func() { fsyncFdFn = realFsync })
	// 只让父目录的持久性证明失败(第一次 fsync 是 staging 文件自身,
	// 必须成功)——效果已落地、持久性未证 → UNCERTAIN,不假装成功。
	calls := 0
	fsyncFdFn = func(int) error {
		calls++
		if calls >= 2 {
			return errors.New("update-test: parent fsync lost")
		}
		return nil
	}
	if _, err := f.svc.UpdateFile(context.Background(), "alice", testRootID, "d.txt", []byte("new"), nil); !errs.Is(err, errs.CodeOperationUncertain) {
		t.Fatalf("UpdateFile = %v, want OPERATION_UNCERTAIN", err)
	}
	if got := f.readRel(t, "d.txt"); got != "new" {
		t.Fatalf("the replacement should be visible on disk (only durability is unproven): %q", got)
	}
}

func TestUpdateStagingFileFsyncFailureLeavesNoTrace(t *testing.T) {
	f := writeFixtureWith(t, allowAllAuthorizer{})
	f.writeRel(t, "s.txt", "old")
	realFsync := fsyncFdFn
	t.Cleanup(func() { fsyncFdFn = realFsync })
	fsyncFdFn = func(int) error { return errors.New("update-test: staging fsync lost") }
	if _, err := f.svc.UpdateFile(context.Background(), "alice", testRootID, "s.txt", []byte("new"), nil); err == nil {
		t.Fatal("UpdateFile succeeded despite a failed durability proof")
	}
	if got := f.readRel(t, "s.txt"); got != "old" {
		t.Fatalf("the failed update disturbed the file: %q", got)
	}
	if leftovers := updateTempsOnDisk(f); len(leftovers) > 0 {
		t.Fatalf("the failed update left staging evidence behind: %v", leftovers)
	}
}

func TestUpdateQuotaGateRefusalIsZeroEffect(t *testing.T) {
	f := writeFixtureWith(t, allowAllAuthorizer{})
	f.writeRel(t, "q.txt", "original")
	restore := SwapQuotaGateForTest(&stubQuotaGate{evalErr: quotaRefusal()})
	defer restore()
	if _, err := f.svc.UpdateFile(context.Background(), "alice", testRootID, "q.txt", []byte("new"), nil); err == nil {
		t.Fatal("UpdateFile passed a refusing quota gate")
	}
	if got := f.readRel(t, "q.txt"); got != "original" {
		t.Fatalf("a gate-refused update disturbed the file: %q", got)
	}
	if f.existsRel(".naslo-staging") {
		t.Fatal("a gate-refused update left staging evidence behind")
	}
}

func TestUpdateUnaddressableRoot(t *testing.T) {
	f := writeFixtureWith(t, allowAllAuthorizer{})
	if _, err := f.svc.UpdateFile(context.Background(), "alice", "spc-nope", "a.txt", []byte("x"), nil); !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("UpdateFile on an unbound root = %v, want NOT_FOUND", err)
	}
}

func TestUpdateSweepReclaimsStaleOrphans(t *testing.T) {
	f := writeFixtureWith(t, allowAllAuthorizer{})
	// 一次崩溃残留:staging 保留段里的过期 upd-* 平铺文件(名字只有本
	// 进程铸造;上传/批操作的 <uid>/ 目录不受影响)。
	if err := os.MkdirAll(filepath.Join(f.root, stagingNamespace), 0o700); err != nil {
		t.Fatal(err)
	}
	orphan := filepath.Join(f.root, stagingNamespace, updateStagingPrefix+"fwt-orphan")
	if err := os.WriteFile(orphan, []byte("dead"), 0o644); err != nil {
		t.Fatal(err)
	}
	old := filepath.Join(f.root, stagingNamespace, updateStagingPrefix+"fwt-fresh")
	if err := os.WriteFile(old, []byte("live-window"), 0o644); err != nil {
		t.Fatal(err)
	}
	// 把孤儿拨回门槛之外(活跃持有以秒计;mtime 是唯一的年龄证据)。
	// Round(0) 先剥单调读数:Chtimes 走墙钟,带单调读数的 Add 不动墙钟。
	past := time.Now().Round(0).Add(-2 * updateTempMaxAge)
	if err := os.Chtimes(orphan, past, past); err != nil {
		t.Fatal(err)
	}
	f.writeRel(t, "t.txt", "v1")
	id := f.identity(t, "t.txt")
	if _, err := f.svc.UpdateFile(context.Background(), "alice", testRootID, "t.txt", []byte("v2"), &id); err != nil {
		t.Fatalf("UpdateFile: %v", err)
	}
	if _, err := os.Lstat(orphan); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("the stale orphan was not reclaimed by the passing update")
	}
	if _, err := os.Lstat(old); err != nil {
		t.Fatal("a fresh temp inside its live window was reclaimed")
	}
}

// TestSweepStaleUpdateTempsClosesStagingFdExactlyOnce 钉 update_ops 的 fd
// 单次关闭纪律(naslo-lhktb):sweepStaleUpdateTemps 曾以「裸 unix.Close +
// 永不 Close 的 os.NewFile」持有 staging 目录 fd——os.NewFile 无条件注册
// GC finalizer,手工 close 后 finalizer 会对已释放的 fd 号二次 close;fd
// 号被复用后,复用者的描述符被无辜关闭。修后 sweep 必须经 sf.Close()
// 恰好关闭一次(finalizer 随之清除)。测试形态:sweep 返回后立即占用其
// 释放的 fd 号(最低空闲位复用),强制两轮 GC 触发任何残留 finalizer,
// 复用者必须仍然可读。
func TestSweepStaleUpdateTempsClosesStagingFdExactlyOnce(t *testing.T) {
	f := writeFixtureWith(t, allowAllAuthorizer{})
	if err := os.MkdirAll(filepath.Join(f.root, stagingNamespace), 0o700); err != nil {
		t.Fatal(err)
	}
	orphan := filepath.Join(f.root, stagingNamespace, updateStagingPrefix+"lhktb-orphan")
	if err := os.WriteFile(orphan, []byte("dead"), 0o644); err != nil {
		t.Fatal(err)
	}
	past := time.Now().Round(0).Add(-2 * updateTempMaxAge)
	if err := os.Chtimes(orphan, past, past); err != nil {
		t.Fatal(err)
	}
	root, err := OpenRoot(f.root)
	if err != nil {
		t.Fatalf("OpenRoot: %v", err)
	}
	defer root.Close()
	sweepStaleUpdateTemps(root)
	if _, err := os.Lstat(orphan); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("sweep did not reclaim the stale orphan (前置:清扫确实执行)")
	}
	// 立即复用 sweep 刚释放的 fd 号:打开一个有内容的受害者文件。
	victim := filepath.Join(f.root, "victim.txt")
	if err := os.WriteFile(victim, []byte("alive"), 0o644); err != nil {
		t.Fatal(err)
	}
	vf, err := os.Open(victim)
	if err != nil {
		t.Fatalf("open victim: %v", err)
	}
	defer vf.Close()
	// 强制 finalizer 运行:任何仍挂着 finalizer 的 os.File 都在此关掉
	// 各自记录的 fd 号——修前 sweep 的 sf 会在这一步关掉 victim 的 fd。
	runtime.GC()
	runtime.GC()
	buf := make([]byte, 5)
	if _, err := vf.Read(buf); err != nil {
		t.Fatalf("victim fd was closed by a leftover finalizer (double close): %v", err)
	}
	if string(buf) != "alive" {
		t.Fatalf("victim read = %q, want %q", buf, "alive")
	}
}
