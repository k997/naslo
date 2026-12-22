package webdav

// boundedFS 边界测试族(naslo-0t4.4;naslo-uvhn 加固;docs/
// architecture.md §5.2:「Provider 必须在真实数据面落实共享边界、权限与
// 逃逸限制;纳管前识别危险链接/嵌套挂载并验证所选后端的限制能力。无法
// 落实所承诺边界时不能开放」)。
//
// 全部腿打真实文件系统(t.TempDir):x/net 默认 Dir 的文档逐字承认不防
// symlink 逃逸,本文件钉死 boundedFS 的反向事实——symlink 对协议面形状
// 不可见、O_NOFOLLOW/RESOLVE_NO_SYMLINKS 堵死穿透创建、链接删除不跟
// 随、根自身不可触碰、嵌套挂载 404 不可见(openat2 RESOLVE_NO_XDEV 的
// 真实 tmpfs 竖切腿,unshare 用户命名空间内实挂)。
//
// 并发竞态腿(换中间目录为 symlink 后抢 open)在本实现下没有可命中的
// 预检窗口(解析与打开是同一次 openat2,约束由内核原子执行),不以伪
// 竞态测试伪装;VM 实机竖切按票 naslo-uvhn 验收 2 登记 tests/vm 后续。

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/unix"

	"naslo/internal/errs"
)

func boundaryTree(t *testing.T) (root, outside string) {
	t.Helper()
	base := t.TempDir()
	root = filepath.Join(base, "mount")
	outside = filepath.Join(base, "outside")
	for _, d := range []string{root, outside, filepath.Join(root, "sub")} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(root, "plain.txt"), []byte("PLAIN"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(outside, "secret.txt"), []byte("SECRET"), 0o644); err != nil {
		t.Fatal(err)
	}
	return root, outside
}

// mustBounded 构造 boundedFS(naslo-uvhn:newBoundedFS 带构造期失败——
// 真实目录必须成功,失败即夹具坏了)。
func mustBounded(t *testing.T, root string) boundedFS {
	t.Helper()
	b, err := newBoundedFS(root)
	if err != nil {
		t.Fatalf("newBoundedFS(%s): %v", root, err)
	}
	return b
}

// sentinelUntouched 断言门外哨兵分毫未动(所有逃逸形状测试的共同读回)。
func sentinelUntouched(t *testing.T, outside string) {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(outside, "secret.txt"))
	if err != nil || string(data) != "SECRET" {
		t.Fatalf("target readback = %q, %v; want SECRET untouched", data, err)
	}
}

func TestSegmentsMatrix(t *testing.T) {
	cases := []struct {
		name    string
		in      string
		want    []string
		refusal bool
	}{
		{name: "root", in: "/", want: nil},
		{name: "empty", in: "", want: nil},
		{name: "single", in: "/docs", want: []string{"docs"}},
		{name: "nested", in: "/a/b/c", want: []string{"a", "b", "c"}},
		// path.Clean 先行:穿越形状在受限命名空间内部归一化(根锚定的
		// 逐段下降使它们永不逃逸),不存留为段;钉死的是归一化结果。
		{name: "dot-dot normalizes inside", in: "/a/../b", want: []string{"b"}},
		{name: "dot segment normalizes", in: "/a/./b", want: []string{"a", "b"}},
		{name: "bare dot-dot re-anchors at root", in: "..", want: nil},
		{name: "root-anchored dot-dot", in: "/..", want: nil},
		{name: "NUL", in: "/a\x00b", refusal: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := segments(tc.in)
			if tc.refusal {
				if err == nil || !errs.Is(err, errs.CodeSchemaInvalid) {
					t.Fatalf("segments(%q) = %v, %v; want typed refusal", tc.in, got, err)
				}
				return
			}
			if err != nil {
				t.Fatalf("segments(%q): %v", tc.in, err)
			}
			if len(got) != len(tc.want) {
				t.Fatalf("segments(%q) = %v, want %v", tc.in, got, tc.want)
			}
			for i := range tc.want {
				if got[i] != tc.want[i] {
					t.Fatalf("segments(%q)[%d] = %q, want %q", tc.in, i, got[i], tc.want[i])
				}
			}
		})
	}
}

func TestBoundedFSRootIsUntouchable(t *testing.T) {
	root, _ := boundaryTree(t)
	b := mustBounded(t, root)
	ctx := context.Background()
	for name, act := range map[string]error{
		"mkdir-root":     b.Mkdir(ctx, "/", 0o755),
		"removeall-root": b.RemoveAll(ctx, "/"),
		"rename-old":     b.Rename(ctx, "/", "/x"),
		"rename-new":     b.Rename(ctx, "/plain.txt", "/"),
	} {
		if !errs.Is(act, errs.CodeSchemaInvalid) {
			t.Fatalf("%s: %v, want typed refusal (the mount root is never created/removed/renamed)", name, act)
		}
	}
}

func TestBoundedFSSymlinkFileIsInvisible(t *testing.T) {
	root, outside := boundaryTree(t)
	if err := os.Symlink(filepath.Join(outside, "secret.txt"), filepath.Join(root, "lurk")); err != nil {
		t.Fatal(err)
	}
	b := mustBounded(t, root)
	ctx := context.Background()

	// Stat:O_PATH 解析,symlink 不可见(链中或末段都不行)。
	if _, err := b.Stat(ctx, "/lurk"); !os.IsNotExist(err) {
		t.Fatalf("Stat of a symlink = %v, want invisible", err)
	}
	// 打开(读):ELOOP 折叠为不可见。
	if _, err := b.OpenFile(ctx, "/lurk", os.O_RDONLY, 0); !os.IsNotExist(err) {
		t.Fatalf("open of a symlink = %v, want invisible", err)
	}
	// PROPFIND 形状(目录句柄读)同样拿不到目标信息。
	if _, err := b.Stat(ctx, "/lurk/"); !os.IsNotExist(err) {
		t.Fatalf("Stat with trailing slash = %v, want invisible", err)
	}
	sentinelUntouched(t, outside)
}

func TestBoundedFSRefusesCreateThroughSymlink(t *testing.T) {
	root, outside := boundaryTree(t)
	if err := os.Symlink(filepath.Join(outside, "secret.txt"), filepath.Join(root, "lurk")); err != nil {
		t.Fatal(err)
	}
	b := mustBounded(t, root)
	// O_CREATE 穿透 symlink 的写:NO_SYMLINKS 使 openat2 以 ELOOP 失败,
	// 目标文件不被创建也不被截断。
	if _, err := b.OpenFile(context.Background(), "/lurk", os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o644); !os.IsNotExist(err) {
		t.Fatalf("O_CREATE through a symlink = %v, want invisible", err)
	}
	sentinelUntouched(t, outside)
}

func TestBoundedFSSymlinkParentIsInvisible(t *testing.T) {
	root, outside := boundaryTree(t)
	if err := os.Symlink(outside, filepath.Join(root, "door")); err != nil {
		t.Fatal(err)
	}
	b := mustBounded(t, root)
	ctx := context.Background()

	// 目录 symlink 在链中:整路径按不存在处理(不泄露边界形状)。
	if _, err := b.Stat(ctx, "/door/secret.txt"); !os.IsNotExist(err) {
		t.Fatalf("Stat through a symlink dir = %v, want invisible", err)
	}
	if _, err := b.OpenFile(ctx, "/door/secret.txt", os.O_RDONLY, 0); !os.IsNotExist(err) {
		t.Fatalf("open through a symlink dir = %v, want invisible", err)
	}
	if err := b.Mkdir(ctx, "/door/room", 0o755); !os.IsNotExist(err) {
		t.Fatalf("mkdir through a symlink dir = %v, want invisible", err)
	}
	if err := b.RemoveAll(ctx, "/door/secret.txt"); !os.IsNotExist(err) {
		t.Fatalf("remove through a symlink dir = %v, want invisible", err)
	}
	sentinelUntouched(t, outside)
}

// TestBoundedFSMidSymlinkEscapeAllVerbs:静态逃逸形状全动词(naslo-uvhn
// 验收 1)。中间组件是指向门外的 symlink 时,每个动词都必须按 404 不可
// 见拒绝——包括旧测试没覆盖的 RemoveAll 深路径与 Rename 两侧。
func TestBoundedFSMidSymlinkEscapeAllVerbs(t *testing.T) {
	root, outside := boundaryTree(t)
	// door → outside;door 下没有任何真实条目,门外有 secret.txt。
	if err := os.Symlink(outside, filepath.Join(root, "door")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "src.txt"), []byte("SRC"), 0o644); err != nil {
		t.Fatal(err)
	}
	b := mustBounded(t, root)
	ctx := context.Background()

	if _, err := b.Stat(ctx, "/door/secret.txt"); !os.IsNotExist(err) {
		t.Fatalf("stat through mid symlink = %v, want invisible", err)
	}
	if _, err := b.OpenFile(ctx, "/door/secret.txt", os.O_RDONLY, 0); !os.IsNotExist(err) {
		t.Fatalf("open(read) through mid symlink = %v, want invisible", err)
	}
	if _, err := b.OpenFile(ctx, "/door/new.txt", os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o644); !os.IsNotExist(err) {
		t.Fatalf("open(create) through mid symlink = %v, want invisible", err)
	}
	if err := b.Mkdir(ctx, "/door/room", 0o755); !os.IsNotExist(err) {
		t.Fatalf("mkdir through mid symlink = %v, want invisible", err)
	}
	if err := b.RemoveAll(ctx, "/door/secret.txt"); !os.IsNotExist(err) {
		t.Fatalf("remove through mid symlink = %v, want invisible", err)
	}
	if err := b.Rename(ctx, "/door/secret.txt", "/stolen.txt"); !os.IsNotExist(err) {
		t.Fatalf("rename old-side through mid symlink = %v, want invisible", err)
	}
	if err := b.Rename(ctx, "/src.txt", "/door/dest.txt"); !os.IsNotExist(err) {
		t.Fatalf("rename new-side through mid symlink = %v, want invisible", err)
	}
	// 门外没有被动过:secret 原样,门外也没有新建物。
	sentinelUntouched(t, outside)
	if _, err := os.Lstat(filepath.Join(outside, "dest.txt")); !os.IsNotExist(err) {
		t.Fatalf("a file materialized outside via rename: %v", err)
	}
	if _, err := os.Lstat(filepath.Join(outside, "new.txt")); !os.IsNotExist(err) {
		t.Fatalf("a file materialized outside via create: %v", err)
	}
	if _, err := os.Lstat(filepath.Join(outside, "room")); !os.IsNotExist(err) {
		t.Fatalf("a directory materialized outside via mkdir: %v", err)
	}
	// src.txt 没有被改名走。
	if _, err := os.Lstat(filepath.Join(root, "src.txt")); err != nil {
		t.Fatalf("the rename source vanished: %v", err)
	}
}

// TestBoundedFSRemoveRemovesLinkNotTarget:末段 symlink 的删除落在链接条
// 目本身(unlink 不跟随):用户自建链接必须可清理,目标永不受伤——这是
// 相反方向 fail-open 的堵法。链接作为目录子项时同样按条目清理。
func TestBoundedFSRemoveRemovesLinkNotTarget(t *testing.T) {
	root, outside := boundaryTree(t)
	link := filepath.Join(root, "lurk")
	if err := os.Symlink(filepath.Join(outside, "secret.txt"), link); err != nil {
		t.Fatal(err)
	}
	b := mustBounded(t, root)
	if err := b.RemoveAll(context.Background(), "/lurk"); err != nil {
		t.Fatalf("remove of a symlink entry: %v", err)
	}
	if _, err := os.Lstat(link); !os.IsNotExist(err) {
		t.Fatalf("the link itself still exists: %v", err)
	}
	sentinelUntouched(t, outside)
}

// TestBoundedFSRemoveAllWalksSubtreeWithSymlinks:正常子树删除走自研
// no-xdev 遍历——目录递归、symlink 子项按条目 unlink(不跟随)、普通文
// 件删除,门外目标分毫不动。
func TestBoundedFSRemoveAllWalksSubtreeWithSymlinks(t *testing.T) {
	root, outside := boundaryTree(t)
	deep := filepath.Join(root, "deep", "deeper")
	if err := os.MkdirAll(deep, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(deep, "file.txt"), []byte("X"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(outside, "secret.txt"), filepath.Join(deep, "lurk")); err != nil {
		t.Fatal(err)
	}
	b := mustBounded(t, root)
	if err := b.RemoveAll(context.Background(), "/deep"); err != nil {
		t.Fatalf("remove subtree: %v", err)
	}
	if _, err := os.Lstat(filepath.Join(root, "deep")); !os.IsNotExist(err) {
		t.Fatalf("the subtree root still exists: %v", err)
	}
	sentinelUntouched(t, outside)
}

func TestBoundedFSRenameDoesNotFollowSymlinks(t *testing.T) {
	root, outside := boundaryTree(t)
	link := filepath.Join(root, "lurk")
	if err := os.Symlink(filepath.Join(outside, "secret.txt"), link); err != nil {
		t.Fatal(err)
	}
	b := mustBounded(t, root)
	ctx := context.Background()

	// 用普通文件改名盖到 symlink 名上:rename 替换的是链接条目本身,
	// 目标文件永不受伤。
	if err := os.WriteFile(filepath.Join(root, "src.txt"), []byte("SRC"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := b.Rename(ctx, "/src.txt", "/lurk"); err != nil {
		t.Fatalf("rename onto a symlink name: %v", err)
	}
	sentinelUntouched(t, outside)
	if _, err := os.Lstat(link); err != nil {
		t.Fatalf("the renamed entry should now be the regular file: %v", err)
	}
	// 末段 symlink 的改名移动的是链接条目本身(rename 不跟随)——与
	// 「链接可清理」同一语义,目标永不受伤。
	if err := os.Symlink(outside, filepath.Join(root, "door")); err != nil {
		t.Fatal(err)
	}
	if err := b.Rename(ctx, "/door", "/moved-door"); err != nil {
		t.Fatalf("rename of a symlink entry itself: %v", err)
	}
	if _, err := os.Lstat(filepath.Join(root, "door")); !os.IsNotExist(err) {
		t.Fatalf("the link should have moved: %v", err)
	}
	if _, err := os.Lstat(filepath.Join(root, "moved-door")); err != nil {
		t.Fatalf("the link should now sit at the new name: %v", err)
	}
	// 链中 symlink(非末段)照旧不可见:不能把门外内容搬进来。
	if err := b.Rename(ctx, "/moved-door/secret.txt", "/stolen.txt"); !os.IsNotExist(err) {
		t.Fatalf("rename through a symlink dir = %v, want invisible", err)
	}
	sentinelUntouched(t, outside)
}

func TestBoundedFSReadWriteRoundtrip(t *testing.T) {
	root, _ := boundaryTree(t)
	b := mustBounded(t, root)
	ctx := context.Background()

	f, err := b.OpenFile(ctx, "/sub/new.txt", os.O_RDWR|os.O_CREATE|os.O_TRUNC, 0o644)
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if _, err := f.Write([]byte("HELLO")); err != nil {
		t.Fatal(err)
	}
	f.Close()

	fi, err := b.Stat(ctx, "/sub/new.txt")
	if err != nil || fi.Size() != 5 {
		t.Fatalf("stat = %v, %v", fi, err)
	}
	g, err := b.OpenFile(ctx, "/sub/new.txt", os.O_RDONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 8)
	n, _ := g.Read(buf)
	g.Close()
	if string(buf[:n]) != "HELLO" {
		t.Fatalf("readback = %q, want HELLO", buf[:n])
	}

	if err := b.Mkdir(ctx, "/sub/newdir", 0o755); err != nil {
		t.Fatal(err)
	}
	if err := b.Mkdir(ctx, "/sub/newdir", 0o755); !os.IsExist(err) {
		t.Fatalf("mkdir of an existing dir = %v, want ErrExist (protocol face 405)", err)
	}
}

// TestBoundedFSRootPinning:fd 锚定的根语义(naslo-uvhn)。构造期:缺失
// 或 symlink 的根 typed 拒绝装载(fail-closed,与「无法落实所承诺边界
// 时不能开放」一致)。构造后:根路径被移走/替换不再影响服务面——锚是
// 构造时的目录对象本身,路径字符串永不重新解析,门外内容不可经旧路径
// 触达。
func TestBoundedFSRootPinning(t *testing.T) {
	base := t.TempDir()
	root := filepath.Join(base, "mount")
	if err := os.Mkdir(root, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "inside.txt"), []byte("INSIDE"), 0o644); err != nil {
		t.Fatal(err)
	}

	// 根缺失:构造期 typed 拒绝(NOT_FOUND)。
	if b, err := newBoundedFS(filepath.Join(base, "gone")); err == nil || !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("newBoundedFS on a missing root = %v, %v; want typed NOT_FOUND refusal", b, err)
	}
	// 根自身是 symlink:构造期 typed 拒绝(O_NOFOLLOW;不装钉)。内核对
	// symlink→目录 + O_DIRECTORY|O_NOFOLLOW 给 ENOTDIR(files 域
	// datapath.go 同款怪癖),对 symlink→文件给 ELOOP:两种码都钉 fail
	// closed,判据是 typed 拒绝而非具体码。
	linked := filepath.Join(base, "linked")
	if err := os.Symlink(base, linked); err != nil {
		t.Fatal(err)
	}
	if b, err := newBoundedFS(linked); err == nil ||
		!(errs.Is(err, errs.CodeNotFound) || errs.Is(err, errs.CodeUnsupported)) {
		t.Fatalf("newBoundedFS on a symlinked root = %v, %v; want typed refusal (fail-closed)", b, err)
	}

	b := mustBounded(t, root)
	// 钉扎后根路径被挪走并换成指向门外目录的 symlink:服务继续锚定原
	// 对象;新位置/门外的内容不经由协议面出现。
	if err := os.Rename(root, root+".moved"); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(base, root); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(base, "canary.txt"), []byte("CANARY"), 0o644); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	fi, err := b.Stat(ctx, "/")
	if err != nil || !fi.IsDir() {
		t.Fatalf("root stat after path swap = %v, %v; want the pinned dir", fi, err)
	}
	f, err := b.OpenFile(ctx, "/inside.txt", os.O_RDONLY, 0)
	if err != nil {
		t.Fatalf("open of pinned content after path swap: %v", err)
	}
	f.Close()
	// 门外 canary 不在锚定树里:不可见。
	if _, err := b.Stat(ctx, "/canary.txt"); !os.IsNotExist(err) {
		t.Fatalf("stat of a path outside the pinned anchor = %v, want invisible", err)
	}
}

// TestBoundedFSVanishedRootIsInvisible:钉扎后根被外力 unlink——fd 会替
// inode 续命,但 fstat 锚 fd 的 nlink==0 是数据面事实"共享已消失":一切
// 动词如实 404,不伪装健康(vertical_test 的
// TestVerticalMountRootMissingIsHonest 钉协议面同形,naslo-uvhn 的
// fd 锚定裁决保留该语义)。
func TestBoundedFSVanishedRootIsInvisible(t *testing.T) {
	base := t.TempDir()
	root := filepath.Join(base, "mount")
	if err := os.Mkdir(root, 0o755); err != nil {
		t.Fatal(err)
	}
	b := mustBounded(t, root)
	if err := os.Remove(root); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if _, err := b.Stat(ctx, "/"); !os.IsNotExist(err) {
		t.Fatalf("stat of a vanished root = %v, want invisible", err)
	}
	if _, err := b.OpenFile(ctx, "/", os.O_RDONLY, 0); !os.IsNotExist(err) {
		t.Fatalf("open of a vanished root = %v, want invisible", err)
	}
	if _, err := b.OpenFile(ctx, "/x.txt", os.O_RDONLY, 0); !os.IsNotExist(err) {
		t.Fatalf("open under a vanished root = %v, want invisible", err)
	}
	if err := b.Mkdir(ctx, "/d", 0o755); !os.IsNotExist(err) {
		t.Fatalf("mkdir under a vanished root = %v, want invisible", err)
	}
	if err := b.RemoveAll(ctx, "/d"); !os.IsNotExist(err) {
		t.Fatalf("removeall under a vanished root = %v, want invisible", err)
	}
	if err := b.Rename(ctx, "/a", "/b"); !os.IsNotExist(err) {
		t.Fatalf("rename under a vanished root = %v, want invisible", err)
	}
}

// TestBoundedFSOpenat2ProbeFailClosed:内核无 openat2(ENOSYS/EINVAL,
// Linux<5.6)时构造期 typed 拒绝(UNSUPPORTED),绝不回落 Lstat 预检
// (naslo-uvhn 修复设计 2)。探针注入钉死该内核依赖失败形状——真实
// 旧内核无法在单测环境复现。
func TestBoundedFSOpenat2ProbeFailClosed(t *testing.T) {
	root := t.TempDir()
	for _, tc := range []struct {
		name string
		err  error
	}{
		{"ENOSYS", unix.ENOSYS},
		{"EINVAL", unix.EINVAL},
	} {
		t.Run(tc.name, func(t *testing.T) {
			orig := openat2Fn
			openat2Fn = func(int, string, *unix.OpenHow) (int, error) { return -1, tc.err }
			defer func() { openat2Fn = orig }()
			b, err := newBoundedFS(root)
			if err == nil || !errs.Is(err, errs.CodeUnsupported) {
				t.Fatalf("newBoundedFS without openat2 = %v, %v; want typed UNSUPPORTED refusal (fail-closed, no fallback)", b, err)
			}
		})
	}
}

// TestBoundedFSSymlinkedDirEntryIsInvisible:根下的 symlink 目录条目对
// 协议面形状不可见(§5.2「纳管前识别危险链接/嵌套挂载」——包装层不
// 区分来源,一切 symlink 形状一律不可见;真实嵌套挂载的判定在
// TestBoundedFSNestedMountBoundary)。
func TestBoundedFSSymlinkedDirEntryIsInvisible(t *testing.T) {
	base := t.TempDir()
	root := filepath.Join(base, "mount")
	other := filepath.Join(base, "other")
	for _, d := range []string{root, other} {
		if err := os.Mkdir(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(other, "data.txt"), []byte("OTHER"), 0o644); err != nil {
		t.Fatal(err)
	}
	b := mustBounded(t, root)
	if err := os.Symlink(other, filepath.Join(root, "bind")); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Stat(context.Background(), "/bind/data.txt"); !os.IsNotExist(err) {
		t.Fatalf("stat through a symlinked dir = %v, want invisible", err)
	}
	if !strings.Contains(root, "mount") {
		t.Fatal("sanity")
	}
}

// --- 嵌套挂载竖切腿(unshare 用户命名空间 + 真实 tmpfs) ------------------
//
// naslo-uvhn 验收 3:注册后 mount 子树内新挂进的嵌套挂载,webdav 面按
// MOUNT_BOUNDARY 同形 404 拒绝,与 files 域判定对齐。openat2 的
// RESOLVE_NO_XDEV 由内核在解析时原子执行——真实挂载点是唯一诚实的测
// 法(st_dev 无法用 Lstat 缝模拟出"内核视角")。
//
// 环境门(cmd/nas-helper/network_vertical_test.go 同姿势):unshare 用户
// 命名空间不可用的宿主诚实跳过;tests/vm 的实机腿按票面验收 2/3 另行
// 登记(本测试不动 tests/vm)。

const nestedMountEnv = "NASLO_WEBDAV_MOUNTNS_VERTICAL"

// unshareMountAvailable 探测本宿主能否在用户命名空间内挂 tmpfs(探测即
// 真实 mount+umount,不是二进制存在性检查)。
func unshareMountAvailable(t *testing.T) {
	t.Helper()
	d, err := os.MkdirTemp("", "naslo-probe")
	if err != nil {
		t.Skipf("cannot create probe dir: %v", err)
	}
	defer os.RemoveAll(d)
	script := "mount -t tmpfs tmpfs " + d + " && umount " + d
	if out, err := exec.Command("unshare", "-rm", "sh", "-c", script).CombinedOutput(); err != nil {
		t.Skipf("unshare -rm with tmpfs mount unavailable on this host: %v\n%s", err, out)
	}
}

func TestBoundedFSNestedMountBoundary(t *testing.T) {
	if os.Getenv(nestedMountEnv) == "" {
		unshareMountAvailable(t)
		bin, err := os.Executable()
		if err != nil {
			t.Fatalf("executable: %v", err)
		}
		cmd := exec.Command("unshare", "-rm", bin,
			"-test.run", "TestBoundedFSNestedMountBoundary$", "-test.timeout", "120s")
		cmd.Env = append(os.Environ(), nestedMountEnv+"=1")
		out, err := cmd.CombinedOutput()
		if err != nil && !strings.Contains(string(out), "=== RUN") {
			t.Skipf("mount-ns slice unavailable in this environment: %v\n%s", err, out)
		}
		if err != nil {
			t.Fatalf("mount-ns slice failed:\n%s", out)
		}
		// 子进程里的 skip(命名空间内环境差异)如实转发为 skip,不冒充
		// 通过。
		if strings.Contains(string(out), "SKIP") {
			t.Skipf("mount-ns slice skipped inside the namespace:\n%s", out)
		}
		t.Logf("mount-ns slice output:\n%s", out)
		return
	}

	// —— 以下运行在 unshare -rm 的子进程里(uid 映射为 0,tmpfs 可挂)。
	base := t.TempDir()
	root := filepath.Join(base, "mount")
	tree := filepath.Join(root, "tree")
	mnt := filepath.Join(tree, "mnt")
	for _, d := range []string{root, tree, mnt} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(root, "plain.txt"), []byte("PLAIN"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tree, "keep.txt"), []byte("KEEP"), 0o644); err != nil {
		t.Fatal(err)
	}
	// 真实嵌套挂载:注册(构造)后挂在 mount 子树内——票面的分裂形状。
	if err := unix.Mount("tmpfs", mnt, "tmpfs", 0, ""); err != nil {
		t.Fatalf("tmpfs mount inside the user namespace: %v", err)
	}
	defer unix.Unmount(mnt, 0)
	if err := os.WriteFile(filepath.Join(mnt, "secret.txt"), []byte("MOUNT-SECRET"), 0o644); err != nil {
		t.Fatal(err)
	}
	// 哨兵读回helper:挂载内物是否被动过。
	mountSecret := func() string {
		data, err := os.ReadFile(filepath.Join(mnt, "secret.txt"))
		if err != nil {
			return "READ-ERR: " + err.Error()
		}
		return string(data)
	}

	b := mustBounded(t, root)
	ctx := context.Background()

	// 挂载点与其下内容:全动词 404 不可见(MOUNT_BOUNDARY 同形)。
	if _, err := b.Stat(ctx, "/tree/mnt"); !os.IsNotExist(err) {
		t.Fatalf("stat of a nested mountpoint = %v, want invisible", err)
	}
	if _, err := b.Stat(ctx, "/tree/mnt/secret.txt"); !os.IsNotExist(err) {
		t.Fatalf("stat inside a nested mount = %v, want invisible", err)
	}
	if _, err := b.OpenFile(ctx, "/tree/mnt/secret.txt", os.O_RDONLY, 0); !os.IsNotExist(err) {
		t.Fatalf("read inside a nested mount = %v, want invisible", err)
	}
	if _, err := b.OpenFile(ctx, "/tree/mnt/new.txt", os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o644); !os.IsNotExist(err) {
		t.Fatalf("create inside a nested mount = %v, want invisible", err)
	}
	if _, err := os.Lstat(filepath.Join(mnt, "new.txt")); !os.IsNotExist(err) {
		t.Fatalf("a file materialized inside the nested mount: %v", err)
	}
	if err := b.Mkdir(ctx, "/tree/mnt/d", 0o755); !os.IsNotExist(err) {
		t.Fatalf("mkdir on a nested mountpoint = %v, want invisible", err)
	}
	if _, err := os.Lstat(filepath.Join(mnt, "d")); !os.IsNotExist(err) {
		t.Fatalf("a directory materialized inside the nested mount: %v", err)
	}
	// Rename 两侧:旧侧在挂载内(搬不走)、新侧落进挂载点(送不进)。
	if err := b.Rename(ctx, "/tree/mnt/secret.txt", "/stolen.txt"); !os.IsNotExist(err) {
		t.Fatalf("rename out of a nested mount = %v, want invisible", err)
	}
	if err := b.Rename(ctx, "/plain.txt", "/tree/mnt/renamed.txt"); !os.IsNotExist(err) {
		t.Fatalf("rename into a nested mount = %v, want invisible", err)
	}
	if data, err := os.ReadFile(filepath.Join(root, "plain.txt")); err != nil || string(data) != "PLAIN" {
		t.Fatalf("plain.txt moved despite refusal: %q, %v", data, err)
	}
	if _, err := os.Lstat(filepath.Join(mnt, "renamed.txt")); !os.IsNotExist(err) {
		t.Fatalf("a file materialized inside the nested mount via rename: %v", err)
	}
	// RemoveAll 直击挂载点:拒绝,挂载内物原样。
	if err := b.RemoveAll(ctx, "/tree/mnt"); !os.IsNotExist(err) {
		t.Fatalf("removeall of a nested mountpoint = %v, want invisible", err)
	}
	if got := mountSecret(); got != "MOUNT-SECRET" {
		t.Fatalf("mount content disturbed: %q", got)
	}
	// RemoveAll 含挂载点的子树:零触碰拒绝——keep.txt 原样、挂载内物原
	// 样,不做半删除。
	if err := b.RemoveAll(ctx, "/tree"); !os.IsNotExist(err) {
		t.Fatalf("removeall of a subtree containing a nested mount = %v, want invisible refusal", err)
	}
	if data, err := os.ReadFile(filepath.Join(tree, "keep.txt")); err != nil || string(data) != "KEEP" {
		t.Fatalf("zero-touch refusal violated: keep.txt = %q, %v", data, err)
	}
	if got := mountSecret(); got != "MOUNT-SECRET" {
		t.Fatalf("mount content disturbed during subtree removal: %q", got)
	}

	// 同挂载正面控制:边界外的动词照常工作(含正常子树删除)。
	if err := b.Mkdir(ctx, "/sub", 0o755); err != nil {
		t.Fatalf("plain mkdir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(root, "sub", "f.txt"), []byte("F"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := b.RemoveAll(ctx, "/sub"); err != nil {
		t.Fatalf("plain subtree remove: %v", err)
	}
	f, err := b.OpenFile(ctx, "/plain.txt", os.O_RDONLY, 0)
	if err != nil {
		t.Fatalf("plain open: %v", err)
	}
	f.Close()
}
