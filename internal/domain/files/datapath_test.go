//go:build linux

package files

// datapath_test.go — 读面数据通路钉测(naslo-d9x.3):真临时目录、真 fd。
//
// 场景与旧仓对应:
//   - 逐段 openat 复验(symlink 越 root 拒、O_NOFOLLOW;旧仓 filefs.go IO-03)
//   - 嵌套挂载注入红测(旧仓 NX-0533:嵌套挂载越权读;DATA-006 dev≠父=子挂载)
//   - NX-0388① 成本形状:分页扫描只对页窗口 fstat,绝不全目录统计
//   - `.zfs` 与快照保留名双拒(architecture.md §6.2)
//   - NX-0503 纪律:遍历失败是 typed 失败,绝不冒充"不存在"或空目录成功
//   - ScanNestedMounts:/proc 格式 fixture 自读 + 前缀陷阱

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"

	"golang.org/x/sys/unix"

	"naslo/internal/errs"
)

// openTestRoot opens a pinned root over dir and closes it at test end.
func openTestRoot(t *testing.T, dir string) *Root {
	t.Helper()
	root, err := OpenRoot(dir)
	if err != nil {
		t.Fatalf("OpenRoot(%s): %v", dir, err)
	}
	t.Cleanup(func() { _ = root.Close() })
	return root
}

func writeTestFile(t *testing.T, dir, rel, content string) {
	t.Helper()
	p := filepath.Join(dir, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestOpenRootPinsIdentityAndReadsThroughHandles(t *testing.T) {
	dir := t.TempDir()
	writeTestFile(t, dir, "docs/a.txt", "alpha-bytes")
	root := openTestRoot(t, dir)

	id := root.Identity()
	if id.Ino == 0 {
		t.Fatal("root identity not pinned from the opened fd")
	}
	h, err := root.Open("docs/a.txt")
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer h.Close()
	if h.Identity().Dev != id.Dev {
		t.Fatalf("file dev %d != root dev %d: same-FS object must match the anchor", h.Identity().Dev, id.Dev)
	}
	if h.Identity().Ino == 0 {
		t.Fatal("open handle carries no inode")
	}
	size, err := h.Size()
	if err != nil || size != int64(len("alpha-bytes")) {
		t.Fatalf("Size = %d, %v", size, err)
	}
	buf := make([]byte, 5)
	if n, err := h.ReadAt(buf, 3); err != nil || n != 5 || string(buf) != "ha-by" {
		t.Fatalf("ReadAt(3) = %q, %d, %v", string(buf), n, err)
	}
	info, present, err := root.Stat("docs/a.txt")
	if err != nil || !present || info.IsDir || info.Size != int64(len("alpha-bytes")) {
		t.Fatalf("Stat = %+v, present %v, err %v", info, present, err)
	}
	rootInfo, present, err := root.Stat("")
	if err != nil || !present || !rootInfo.IsDir || rootInfo.Identity.Ino != id.Ino {
		t.Fatalf("Stat(root) = %+v, present %v, err %v", rootInfo, present, err)
	}
	if _, err := root.Open(""); err == nil {
		t.Fatal("Open must refuse naming the root directory")
	}
}

// TestSymlinkEscapeRefused — 旧仓 filefs.go O_NOFOLLOW 纪律:读面不跟随任何
// 符号链接;symlink 目录穿越与 symlink 文件目标都在逐段复验处落码。
func TestSymlinkEscapeRefused(t *testing.T) {
	dir := t.TempDir()
	outside := t.TempDir()
	writeTestFile(t, outside, "secret.txt", "ESCAPED")
	if err := os.Symlink(outside, filepath.Join(dir, "link")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(outside, "secret.txt"), filepath.Join(dir, "secret-link")); err != nil {
		t.Fatal(err)
	}
	root := openTestRoot(t, dir)

	// The refusal axis, not the code cosmetics, is the invariant (see the
	// mapOpenErring comment: the kernel answers ENOTDIR for "symlink where a
	// directory is required" — O_DIRECTORY|O_NOFOLLOW — and ELOOP for a
	// symlink opened as a file; both are refusals).
	if _, err := root.Open("link/secret.txt"); !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("symlinked directory traversal must be refused, got %v", err)
	}
	if _, err := root.Open("secret-link"); !errs.Is(err, errs.CodeUnsupported) {
		t.Fatalf("symlinked file open must be refused, got %v", err)
	}
	// Stat sees the symlink ITSELF (no-follow), never the target's identity.
	_, present, err := root.Stat("link")
	if err != nil || !present {
		t.Fatalf("lstat of the symlink itself: present %v err %v", present, err)
	}
	secret, present, err := root.Stat("secret-link")
	if err != nil || !present {
		t.Fatalf("lstat of the linked name: present %v err %v", present, err)
	}
	if secret.Identity.Ino == 0 || !present {
		t.Fatal("symlink identity observation missing")
	}
	// The link is LISTED by name (the directory entry exists) — the data
	// plane just refuses to traverse it.
	page, _, err := root.ListDir("", "", 10)
	if err != nil {
		t.Fatal(err)
	}
	var sawLink bool
	for _, e := range page.Entries {
		if e.Name == "link" {
			sawLink = true
		}
	}
	if !sawLink {
		t.Fatal("listing must show the directory entry (the refusal is on traversal)")
	}
}

// TestOpenRootRefusesSymlinkedRoot — root 本身是 symlink:O_NOFOLLOW 拒,
// 注册面不接受链接根。
func TestOpenRootRefusesSymlinkedRoot(t *testing.T) {
	dir := t.TempDir()
	link := filepath.Join(t.TempDir(), "linkroot")
	if err := os.Symlink(dir, link); err != nil {
		t.Fatal(err)
	}
	// A symlinked root is refused at the O_NOFOLLOW edge (the kernel answers
	// ENOTDIR for a symlink-to-directory behind O_DIRECTORY|O_NOFOLLOW).
	if _, err := OpenRoot(link); !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("symlinked root must be refused, got %v", err)
	}
}

// TestReservedNamesDoubleRefused — `.zfs` 与快照保留名双拒:任一段命中
// (根层、嵌套层)都落 SCHEMA_INVALID;open/stat/list 三个面一致;
// staging 命名空间(model.go)在数据面同样不可见。
func TestReservedNamesDoubleRefused(t *testing.T) {
	dir := t.TempDir()
	writeTestFile(t, dir, "a/x.txt", "x")
	for _, mk := range []string{".zfs", "snapshot", "x/snapshot", ".naslo-staging"} {
		if err := os.MkdirAll(filepath.Join(dir, filepath.FromSlash(mk)), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	root := openTestRoot(t, dir)

	for _, rel := range []string{
		".zfs", ".zfs/snap-1/secret", "a/.zfs/x", "snapshot", "snapshot/vol", "a/snapshot/x",
		".naslo-staging", "a/.naslo-staging/part.bin",
	} {
		if _, err := root.Open(rel); !errs.Is(err, errs.CodeSchemaInvalid) {
			t.Fatalf("Open(%q) must be a reserved-name refusal, got %v", rel, err)
		}
		if _, present, err := root.Stat(rel); !errs.Is(err, errs.CodeSchemaInvalid) || present {
			t.Fatalf("Stat(%q) must refuse reserved names, got present=%v err=%v", rel, present, err)
		}
		if _, _, err := root.ListDir(rel, "", 10); !errs.Is(err, errs.CodeSchemaInvalid) {
			t.Fatalf("ListDir(%q) must refuse reserved names, got %v", rel, err)
		}
	}
	// Listings never show the reserved entries: the names vanish from the
	// exported tree (never listed, never tokenized).
	page, _, err := root.ListDir("", "", 50)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range page.Entries {
		if IsReservedSegment(e.Name) {
			t.Fatalf("listing exposed reserved namespace %q", e.Name)
		}
	}
}

// TestPathShapeRefused — 逐段复验的输入面:`..`、绝对路径、尾斜杠、空段、
// "."段全部 SCHEMA_INVALID(域层是最终守门人,API 层的校验只是纵深)。
func TestPathShapeRefused(t *testing.T) {
	dir := t.TempDir()
	root := openTestRoot(t, dir)
	for _, rel := range []string{"../escape", "a/../../escape", "/etc/passwd", "a//b", "a/./b", "a/", "..", "."} {
		if _, err := root.Open(rel); !errs.Is(err, errs.CodeSchemaInvalid) {
			t.Fatalf("Open(%q) must be a shape refusal, got %v", rel, err)
		}
	}
}

// TestOpenNonRegularRefused — IO-03:非 regular file(FIFO)在打开后的 fstat
// 上落码;O_NONBLOCK 保证探测不被 FIFO 阻塞(此测试若挂死即该腿缺失)。
func TestOpenNonRegularRefused(t *testing.T) {
	dir := t.TempDir()
	if err := unix.Mkfifo(filepath.Join(dir, "pipe"), 0o600); err != nil {
		t.Skipf("mkfifo unavailable: %v", err)
	}
	root := openTestRoot(t, dir)
	if _, err := root.Open("pipe"); !errs.Is(err, errs.CodeUnsupported) {
		t.Fatalf("FIFO open must be refused as non-regular, got %v", err)
	}
}

// TestListStatsOnlyWindow — NX-0388①:分页遍历的名字扫描每页全读,
// fstatat 只对页窗口支付;9 条目 limit 3 的三页,每页恰 3 次 fstatat
// (O(N) 名字 + O(limit) 统计/页,绝不再对窗口外条目 stat)。
func TestListStatsOnlyWindow(t *testing.T) {
	dir := t.TempDir()
	names := []string{"a", "b", "c", "d", "e", "f", "g", "h", "i"}
	for _, n := range names {
		writeTestFile(t, dir, n+".txt", n)
	}
	root := openTestRoot(t, dir)

	real := fstatatFn
	var stats int
	fstatatFn = func(fd int, name string) (unix.Stat_t, error) {
		stats++
		return real(fd, name)
	}
	t.Cleanup(func() { fstatatFn = real })

	after := ""
	for page := 1; page <= 3; page++ {
		stats = 0
		res, _, err := root.ListDir("", after, 3)
		if err != nil {
			t.Fatal(err)
		}
		if stats != 3 {
			t.Fatalf("page %d paid %d fstatat calls, want exactly 3 (window-only stats)", page, stats)
		}
		after = res.NextAfter
		if page < 3 && res.Complete {
			t.Fatalf("page %d reported complete early", page)
		}
	}
}

// TestListWindowRaceIsTypedFailure — 窗口外条目在扫描前消失不影响页(它们
// 从未被观察);getdents 与 fstatat 之间消失的窗口内条目 → typed 失败
// (遍历失败不得当空目录成功,NX-0503 纪律)。
func TestListWindowRaceIsTypedFailure(t *testing.T) {
	dir := t.TempDir()
	for _, n := range []string{"a", "b", "c", "d"} {
		writeTestFile(t, dir, n+".txt", n)
	}
	root := openTestRoot(t, dir)
	page1, dirID, err := root.ListDir("", "", 2)
	if err != nil || dirID.Ino == 0 {
		t.Fatalf("page 1: %v", err)
	}
	if len(page1.Entries) != 2 || page1.NextAfter != "b.txt" || page1.Complete {
		t.Fatalf("page 1 = %+v", page1)
	}

	// Out of the window: d.txt disappears before the next scan; the page
	// proceeds (it is never observed, so it cannot fail the page).
	if err := os.Remove(filepath.Join(dir, "d.txt")); err != nil {
		t.Fatal(err)
	}
	page2, _, err := root.ListDir("", page1.NextAfter, 2)
	if err != nil {
		t.Fatalf("out-of-window deletion must not fail the page: %v", err)
	}
	if len(page2.Entries) != 1 || page2.Entries[0].Name != "c.txt" || !page2.Complete {
		t.Fatalf("page 2 = %+v", page2)
	}

	// A true getdents→fstatat race: the window entry vanishes between the
	// name scan and its stat (injected at the stat seam).
	real := fstatatFn
	var fired bool
	fstatatFn = func(fd int, name string) (unix.Stat_t, error) {
		if name == "c.txt" && !fired {
			fired = true
			if err := os.Remove(filepath.Join(dir, "c.txt")); err != nil {
				t.Fatal(err)
			}
		}
		return real(fd, name)
	}
	t.Cleanup(func() { fstatatFn = real })
	if _, _, err := root.ListDir("", page1.NextAfter, 2); !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("in-window getdents→stat race must be a typed failure, got %v", err)
	}
}

// TestNestedMountDevSwitchRefused — 嵌套挂载注入红测(旧仓 NX-0533:
// "进程内检查代码存在且单测绿 ≠ 生产数据路径经过它"、DATA-006
// "子 dev≠父 dev = 子挂载"):
//
// 挂载在"目录列举/打开窗口"之间切换进 root 子树时,数据面的逐段复验在
// 打开后的 fstat 上看见 dev≠锚 dev,整条路径落 MOUNT_BOUNDARY(403)。
// 比较轴是子项打开后自己的 fd fstat——任何"先按名字 stat、再按名字打开"
// 的实现都有被挂载切换穿过的窗口,本测试把该形状钉死。
func TestNestedMountDevSwitchRefused(t *testing.T) {
	dir := t.TempDir()
	writeTestFile(t, dir, "vol/f.txt", "inside")
	root := openTestRoot(t, dir)

	// Baseline: the clean walk serves the file.
	h, err := root.Open("vol/f.txt")
	if err != nil {
		t.Fatalf("baseline Open: %v", err)
	}
	h.Close()

	// Mount-table observation leg: a mount point strictly below the root is
	// visible to the registration-side scanner (ScanNestedMountsFromProc on
	// this plain temp dir finds nothing — the negative control).
	nested, err := ScanNestedMountsFromProc(dir)
	if err != nil {
		t.Fatalf("proc scan: %v", err)
	}
	if len(nested) != 0 {
		t.Fatalf("plain temp dir reported nested mounts: %v", nested)
	}

	// Real bind mount when the environment permits it (CAP_SYS_ADMIN): the
	// strongest form of the red test. Without privilege the dev-injection
	// below carries the same invariant deterministically.
	mounted := false
	if err := unix.Mount("naslo-d9x3-test", filepath.Join(dir, "vol"), "tmpfs", 0, ""); err == nil {
		mounted = true
		t.Cleanup(func() { _ = unix.Unmount(filepath.Join(dir, "vol"), 0) })
	}
	if mounted {
		if _, err := root.Open("vol/f.txt"); !errs.Is(err, CodeMountBoundary) {
			t.Fatalf("open through a real nested mount must be MOUNT_BOUNDARY, got %v", err)
		}
		if _, _, err := root.ListDir("vol", "", 10); !errs.Is(err, CodeMountBoundary) {
			t.Fatalf("listing inside a real nested mount must be MOUNT_BOUNDARY, got %v", err)
		}
	}

	// dev-switch injection (mount namespace 不可用时的 /proc 自读 fixture
	// 模拟的 fd 面等价物):any opened fd whose stat inode matches the child
	// directory's inode reports a FOREIGN device — exactly what the kernel
	// answers after a mount was switched in under the path. The traversal
	// must refuse AT THE CHILD'S OPENED FD.
	volInfo, err := os.Stat(filepath.Join(dir, "vol"))
	if err != nil {
		t.Fatal(err)
	}
	volIno := volInfo.Sys().(*syscall.Stat_t).Ino
	real := fstatFn
	fstatFn = func(fd int) (unix.Stat_t, error) {
		st, err := real(fd)
		if err == nil && st.Ino == volIno {
			st.Dev = 0xdead
		}
		return st, err
	}
	t.Cleanup(func() { fstatFn = real })

	if _, err := root.Open("vol/f.txt"); !errs.Is(err, CodeMountBoundary) {
		t.Fatalf("dev-switched child must refuse with MOUNT_BOUNDARY, got %v", err)
	}
	if _, _, err := root.ListDir("vol", "", 10); !errs.Is(err, CodeMountBoundary) {
		t.Fatalf("listing a dev-switched directory must refuse, got %v", err)
	}
	if _, present, err := root.Stat("vol/f.txt"); !errs.Is(err, CodeMountBoundary) || present {
		t.Fatalf("stat through a dev-switched directory must refuse, got present=%v err=%v", present, err)
	}
}

// TestStatListLeafForeignDev — naslo-5vxg:Stat 叶子与 ListDir 页窗口的
// fstatat 面此前不做 dev 复验,嵌套挂载点在列表面呈现为普通可导航条目
// (挂载点真实 Dev/Ino 经 identity 暴露给客户端),与 walk 段(openSegment)
// 和打开面「子项 dev==锚 dev」的边界判定不一致。本测试在 fstatatFn 缝上
// 按名注入异 dev:walk 段照常(openSegment 走 fstatFn 打开面),叶子与页
// 窗口见异 dev 时 Stat 落 MOUNT_BOUNDARY(与 openSegment 同轴),ListDir
// 跳过该条目(与 IsReservedSegment 的不可见语义同构),兄弟条目照常服务。
func TestStatListLeafForeignDev(t *testing.T) {
	dir := t.TempDir()
	writeTestFile(t, dir, "vol/a.txt", "a")
	writeTestFile(t, dir, "vol/mounted.txt", "m")
	root := openTestRoot(t, dir)

	// Baseline (no injection): leaf stat and listing serve both entries.
	if _, present, err := root.Stat("vol/a.txt"); err != nil || !present {
		t.Fatalf("baseline stat: present=%v err=%v", present, err)
	}
	page, _, err := root.ListDir("vol", "", 10)
	if err != nil || len(page.Entries) != 2 {
		t.Fatalf("baseline list = %+v, err %v", page, err)
	}

	// Injection keyed by name: a mount switched in under the path is exactly
	// the shape "fstatat on the child answers a foreign dev".
	real := fstatatFn
	fstatatFn = func(fd int, name string) (unix.Stat_t, error) {
		st, err := real(fd, name)
		if err == nil && name == "mounted.txt" {
			st.Dev = 0xdead
		}
		return st, err
	}
	t.Cleanup(func() { fstatatFn = real })

	// Walk face unaffected (openSegment stats the opened fd): the same-dev
	// sibling still serves through both the walk and the leaf stat.
	if _, present, err := root.Stat("vol/a.txt"); err != nil || !present {
		t.Fatalf("sibling stat under injection: present=%v err=%v", present, err)
	}
	// Foreign-dev leaf: MOUNT_BOUNDARY typed refusal, never a plain NodeInfo.
	if _, present, err := root.Stat("vol/mounted.txt"); !errs.Is(err, CodeMountBoundary) || present {
		t.Fatalf("stat of a foreign-dev leaf must be MOUNT_BOUNDARY, got present=%v err=%v", present, err)
	}
	// Foreign-dev page-window entry: invisible in the listing; the sibling
	// stays visible.
	page, _, err = root.ListDir("vol", "", 10)
	if err != nil {
		t.Fatal(err)
	}
	var sawSibling bool
	for _, e := range page.Entries {
		if e.Name == "mounted.txt" {
			t.Fatalf("listing exposed a foreign-dev entry %q", e.Name)
		}
		if e.Name == "a.txt" {
			sawSibling = true
		}
	}
	if !sawSibling {
		t.Fatalf("listing hid the same-dev sibling: %+v", page.Entries)
	}
}

// TestListAllForeignDevWindowPagesOn — naslo-5vxg 的分页轴:整窗条目全部
// 异 dev 被跳过时,页不得退化成「空页+空锚+未完」(archive 扫描会以
// no-progress typed 失败收场,API 分页则原地打转)。页锚钉在窗口边界
// (names[end-1]),分页必须有限步收敛并只收齐同 dev 条目。
func TestListAllForeignDevWindowPagesOn(t *testing.T) {
	dir := t.TempDir()
	for _, n := range []string{"a.txt", "m1.txt", "m2.txt", "z.txt"} {
		writeTestFile(t, dir, "vol/"+n, n)
	}
	root := openTestRoot(t, dir)

	real := fstatatFn
	fstatatFn = func(fd int, name string) (unix.Stat_t, error) {
		st, err := real(fd, name)
		if err == nil && (name == "m1.txt" || name == "m2.txt") {
			st.Dev = 0xdead
		}
		return st, err
	}
	t.Cleanup(func() { fstatatFn = real })

	var got []string
	after := ""
	for i := 0; ; i++ {
		if i > 8 {
			t.Fatalf("pagination did not terminate, collected %v", got)
		}
		page, _, err := root.ListDir("vol", after, 2)
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range page.Entries {
			got = append(got, e.Name)
		}
		if page.Complete {
			break
		}
		if page.NextAfter == "" {
			t.Fatalf("incomplete page must carry a progress anchor, entries %+v", page.Entries)
		}
		after = page.NextAfter
	}
	if len(got) != 2 || got[0] != "a.txt" || got[1] != "z.txt" {
		t.Fatalf("pagination collected %v, want [a.txt z.txt]", got)
	}
}

func TestScanNestedMountsFixture(t *testing.T) {
	// /proc/self/mountinfo 行格式(节选真实字段序:ID parent major:minor
	// root mountpoint options … fstype source superopts)。
	const table = "" +
		"60 51 0:45 / /mnt/naslo-root rw,relatime shared:29 - tmpfs tmpfs rw\n" +
		"71 60 8:3 /sub /mnt/naslo-root/docs/vol rw - ext4 /dev/sda1 rw\n" +
		"72 60 0:45 / /mnt/naslo-root/docs/nested rw shared:35 - tmpfs tmpfs rw\n" +
		"73 51 8:3 /other /mnt/elsewhere rw - ext4 /dev/sda1 rw\n" +
		"74 51 8:3 /other /mnt/naslo-root2/decoy rw - ext4 /dev/sda1 rw\n" +
		"garbage line\n" +
		"75 74\n"
	got := ScanNestedMounts("/mnt/naslo-root", []byte(table))
	want := []string{"/mnt/naslo-root/docs/vol", "/mnt/naslo-root/docs/nested"}
	if len(got) != len(want) || got[0] != want[0] || got[1] != want[1] {
		t.Fatalf("ScanNestedMounts = %v, want %v", got, want)
	}
	// The root's own mount row is NOT nested; a sibling mount is not nested;
	// the "/mnt/naslo-root2" prefix trap must not match (boundary slash).
}

// TestScanNestedMountsRootIsTreeRoot — naslo-7nt0 钉测:root 是文件系统树
// 根 / 时,前缀判据不得退化成 "//"(恒空——/ 之下的一切挂载点全部漏报,
// 注册期扫描对 / 根形同虚设)。判据是单段 "/" 前缀 + 排除根自身的挂载行:
// / 自己的行不是嵌套,/boot、/proc、/mnt/… 全部照常入表。
func TestScanNestedMountsRootIsTreeRoot(t *testing.T) {
	const table = "" +
		"60 0 0:45 / / rw,relatime shared:29 - tmpfs tmpfs rw\n" +
		"61 60 8:3 /boot /boot rw - ext4 /dev/sda1 rw\n" +
		"62 60 0:46 / /proc rw - proc proc rw\n" +
		"63 60 8:4 /vol /srv/spaces/x/vol rw - ext4 /dev/sda2 rw\n" +
		"64 60 8:3 /other /mnt/elsewhere rw - ext4 /dev/sda1 rw\n"
	got := ScanNestedMounts("/", []byte(table))
	want := []string{"/boot", "/proc", "/srv/spaces/x/vol", "/mnt/elsewhere"}
	if len(got) != len(want) {
		t.Fatalf("ScanNestedMounts(\"/\", …) = %v, want %v: the tree root reported no nested mounts (prefix trap \"//\")", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("ScanNestedMounts(\"/\")[%d] = %q, want %q", i, got[i], want[i])
		}
	}
	// 挂一漏百的另一轴:非 / 根在带尾斜杠的词形下仍按去尾斜杠比较。
	if got := ScanNestedMounts("/mnt/elsewhere/", []byte(table)); len(got) != 0 {
		t.Fatalf("ScanNestedMounts(\"/mnt/elsewhere/\") = %v, want empty: a root's own mount row is not nested", got)
	}
}

// TestScanNestedMountsUnescapesMountPoint — naslo-gw23 钉测:mountinfo 的
// 挂载点字段按内核规则做八进制转义(\040 空格/\011 tab/\012 newline/
// \134 反斜杠,proc(5)),rootPath 是原始串——比较前必须对挂载点做反转义,
// 否则含空格路径下的嵌套挂载全部漏报(NX-0533 防线弱化)。
func TestScanNestedMountsUnescapesMountPoint(t *testing.T) {
	const table = "" +
		"80 51 0:50 / /data/my\\040dir rw - tmpfs tmpfs rw\n" +
		"81 80 8:3 /sub /data/my\\040dir/sub rw - ext4 /dev/sda1 rw\n" +
		"82 80 8:3 /tab /data/my\\040dir/t\\011b rw - ext4 /dev/sda1 rw\n" +
		"83 80 8:3 /bs /data/my\\040dir/other\\134path rw - ext4 /dev/sda1 rw\n" +
		"84 51 8:3 /x /data/my rw - ext4 /dev/sda1 rw\n"
	got := ScanNestedMounts("/data/my dir", []byte(table))
	want := []string{"/data/my dir/sub", "/data/my dir/t\tb", "/data/my dir/other\\path"}
	if len(got) != len(want) {
		t.Fatalf("ScanNestedMounts = %v, want %v: escaped mount points below the root were missed", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("ScanNestedMounts[%d] = %q, want %q (unescaped real path)", i, got[i], want[i])
		}
	}
	// The root's own escaped mount row is not nested; the plain /data/my
	// sibling (prefix trap) is not below the root.
}

func TestScanNestedMountsFromProcSelf(t *testing.T) {
	// Self-read of the real kernel mount table: a fresh temp dir can never
	// have a mount under it (the scan must answer empty, not error).
	dir := t.TempDir()
	nested, err := ScanNestedMountsFromProc(dir)
	if err != nil {
		t.Fatalf("ScanNestedMountsFromProc: %v", err)
	}
	if len(nested) != 0 {
		t.Fatalf("temp dir reported nested mounts: %v", nested)
	}
}
