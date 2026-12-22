//go:build linux

package files

// writeface_dq6_test.go — naslo-dq6 写面 *at 安全序列迁移的红/绿钉测。
//
// 每个攻击面向一条确定性测试(修前红证据逐字保存在票验收里):
//
//	(a) 视根内 symlink → Submit 锚定根外目标 → stageFile 复制根外内容
//	    → TestDQ6SubmitRefusesSymlinkedSource(受理面拒绝)
//	    → TestDQ6CopyOfSymlinkedSourceNeverCopiesOutsideContent(执行面拒绝)
//	(b) 嵌套挂载子树 dev 判定只比 src/dest 不比根锚
//	    → TestDQ6AnchoredDevGateRefusesForeignSubtreeAtSubmit(fstatat dev 注入)
//	(c) 锚定与操作之间换名 TOCTOU
//	    → TestDQ6DeleteRefusesSwappedParentAndForeignDecoy(机制断言:复核后
//	      父目录换名+同名诱饵,身份复验必须拒绝对名字下陌生对象的破坏;
//	      路径串实现会把诱饵当目标删除)
//	(d) 删 symlink 时锚定目标身份、unlink 删链接名,对象归因错位
//	    → TestDQ6DeleteOfSymlinkedSourceNeverUnlinksTheLink
//	    → TestDQ6TrashSubmitRefusesSymlinkedSource(回收站同病)
//	(e) publish rename 成功后 lstat/fsync 失败被记 FAILED 终态
//	    → TestDQ6PublishReceiptFailureAfterRenameIsUncertainNotFailed(copy)
//	    → TestDQ6StagedPublishReceiptFailureIsUncertainNotFailed(move 续做)
//	(f) ListDir("") 根 pin F_DUPFD 共享 file description,并发列举丢单
//	    → TestDQ6ListDirKeepsRootDescriptionOffsetIntact(机制红:列举不得
//	      移动根 pin 共享 description 的 offset)
//	    → TestDQ6ConcurrentListingsPageComplete(修复后稳定性)
//	(g) 跨根 move 条件删源只重证四元组、不重核内容(naslo-7td3)
//	    → TestDQ6CrossFsDeleteRechecksDigestOverRestoredMtime(机制红:属主
//	      级写者原地改写同长内容 + Chtimes 还原精确 mtimeNs,四元组全过,
//	      只能靠 staging digest 重核拒绝;源保留、副本保留、UNRESOLVED)
//	    → TestDQ6CrossFsDeleteDigestRecheckPassesUntamperedSource(对照腿:
//	      不注入钩子,正常流程 digest 重核通过 → DONE;mtime 漂移形状由
//	      四元组重证负责,见 recovery_nx0376_test.go ⑳)

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/sys/unix"

	"naslo/internal/errs"
	"naslo/internal/operation"
	"naslo/internal/testutil"
)

// dq6Service builds a Submit-capable service over a fresh control clone.
func dq6Service(t *testing.T, root string) *Service {
	t.Helper()
	db := testutil.OpenControlClone(t)
	svc, err := NewService(db, Config{Roots: mapRootResolver{testRootID: root}, Authorizer: allowAllAuthorizer{}, Auditor: txAuditEmitter{}})
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	if err := svc.RegisterKinds(operation.NewRunner(db, nil)); err != nil {
		t.Fatalf("RegisterKinds: %v", err)
	}
	return svc
}

// ---------------------------------------------------------------------------
// (a)+(d) 受理面:symlink 源必须在锚定处被拒绝(锚只认 NOFOLLOW 身份)。
// ---------------------------------------------------------------------------

func TestDQ6SubmitRefusesSymlinkedSource(t *testing.T) {
	root := t.TempDir()
	svc := dq6Service(t, root)

	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "secret.txt"), []byte("OUTSIDE"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(outside, "secret.txt"), filepath.Join(root, "link.txt")); err != nil {
		t.Fatal(err)
	}

	for _, kind := range []string{KindCopy, KindDelete} {
		req := BatchRequest{RootID: testRootID, DstRootID: testRootID, Kind: kind, Principal: "alice", Items: []Item{{Src: "link.txt"}}}
		if kind != KindDelete {
			req.Items[0].Dst = "out/link.txt"
		}
		if _, err := svc.Submit(t.Context(), req); err == nil {
			t.Fatalf("%s: Submit accepted a symlinked source (the anchor followed the link to an outside-root object)", kind)
		}
	}
	// The link itself is untouched by the refusals.
	st, err := os.Lstat(filepath.Join(root, "link.txt"))
	if err != nil || st.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("link.txt disturbed by the refused submissions: %v", err)
	}
}

// ---------------------------------------------------------------------------
// (a) 执行面:即使一张把根外目标身份钉进证据行的 PENDING copy 行漏网,
// 执行腿也不得经 symlink 读到根外内容。
// ---------------------------------------------------------------------------

func TestDQ6CopyOfSymlinkedSourceNeverCopiesOutsideContent(t *testing.T) {
	f := newFilesFixture(t, Config{})
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "secret.txt"), []byte("OUTSIDE-SECRET"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(outside, "secret.txt"), filepath.Join(f.root, "link.bin")); err != nil {
		t.Fatal(err)
	}
	f.mkdirRel(t, "out")

	// The evidence row pins the OUTSIDE target's identity — exactly what a
	// following os.Stat anchor would have recorded at acceptance.
	st, err := os.Stat(filepath.Join(outside, "secret.txt"))
	if err != nil {
		t.Fatal(err)
	}
	batch := testBatchUID()
	it := item(KindCopy, "link.bin", "out/copy.bin")
	it.SrcIdentity, it.HasSrcIdentity = identityOf(st), true
	insertCrash(t, f, batch, it)

	res, err := redrive(t, f, batch)
	if err == nil && res.Done == 1 {
		t.Fatalf("copy of a symlinked source settled DONE (result %+v): the executor read through the link", res)
	}
	if _, serr := os.Lstat(filepath.Join(f.root, "out", "copy.bin")); serr == nil {
		t.Fatal("outside-root content was copied into the view root through a symlink")
	}
	if got, rerr := os.ReadFile(filepath.Join(outside, "secret.txt")); rerr != nil || string(got) != "OUTSIDE-SECRET" {
		t.Fatalf("outside object disturbed: %q err=%v", got, rerr)
	}
}

// ---------------------------------------------------------------------------
// (d) 删除腿:锚定身份与 unlink 对象必须同一(symlink 源拒绝,链接名永不
// 被当作其目标身份的对象删除)。
// ---------------------------------------------------------------------------

func TestDQ6DeleteOfSymlinkedSourceNeverUnlinksTheLink(t *testing.T) {
	f := newFilesFixture(t, Config{})
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "secret.txt"), []byte("OUTSIDE-SECRET"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(outside, "secret.txt"), filepath.Join(f.root, "link.bin")); err != nil {
		t.Fatal(err)
	}

	st, err := os.Stat(filepath.Join(outside, "secret.txt"))
	if err != nil {
		t.Fatal(err)
	}
	batch := testBatchUID()
	it := item(KindDelete, "link.bin", "")
	it.SrcIdentity, it.HasSrcIdentity = identityOf(st), true
	insertCrash(t, f, batch, it)

	res, err := redrive(t, f, batch)
	if err == nil && res.Done == 1 {
		t.Fatalf("delete of a symlinked source settled DONE: the evidence row names the outside target but the unlink removed the link name (attribution mismatch)")
	}
	if _, serr := os.Lstat(filepath.Join(f.root, "link.bin")); serr != nil {
		t.Fatal("the symlink name was removed while the evidence row anchored the outside target's identity")
	}
	if got, rerr := os.ReadFile(filepath.Join(outside, "secret.txt")); rerr != nil || string(got) != "OUTSIDE-SECRET" {
		t.Fatalf("outside object disturbed: %q err=%v", got, rerr)
	}
}

// ---------------------------------------------------------------------------
// (d) 回收站同病:SubmitTrash 对 symlink 源的锚定与 rename 必须拒绝。
// ---------------------------------------------------------------------------

func TestDQ6TrashSubmitRefusesSymlinkedSource(t *testing.T) {
	f := newFilesFixture(t, Config{})
	if err := f.svc.EnableTrash(t.Context(), "folder-1", "space-1", ""); err != nil {
		t.Fatalf("EnableTrash: %v", err)
	}
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "secret.txt"), []byte("OUTSIDE-SECRET"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(outside, "secret.txt"), filepath.Join(f.root, "link.bin")); err != nil {
		t.Fatal(err)
	}

	if _, err := f.svc.SubmitTrash(t.Context(), TrashRequest{
		Principal: "alice", FolderUID: "folder-1", Path: "link.bin",
	}); err == nil {
		t.Fatal("SubmitTrash accepted a symlinked source: the intent anchors the outside target while the rename moves the link name")
	}
	if _, serr := os.Lstat(filepath.Join(f.root, "link.bin")); serr != nil {
		t.Fatal("the symlink was quarantined despite the refusal contract")
	}
	if got, rerr := os.ReadFile(filepath.Join(outside, "secret.txt")); rerr != nil || string(got) != "OUTSIDE-SECRET" {
		t.Fatalf("outside object disturbed: %q err=%v", got, rerr)
	}
}

// ---------------------------------------------------------------------------
// (b) 嵌套挂载 dev 闸:锚定的子项 dev 必须与根锚比较(fstatat dev 注入,
// datapath_test.go 读面同形;写面当前根本不经 fstatat,注入无效即红)。
// ---------------------------------------------------------------------------

func TestDQ6AnchoredDevGateRefusesForeignSubtreeAtSubmit(t *testing.T) {
	root := t.TempDir()
	svc := dq6Service(t, root)

	if err := os.MkdirAll(filepath.Join(root, "vol"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "vol", "f.bin"), []byte("subtree"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "out"), 0o755); err != nil {
		t.Fatal(err)
	}

	var rootSt unix.Stat_t
	if err := unix.Fstatat(unix.AT_FDCWD, root, &rootSt, 0); err != nil {
		t.Fatal(err)
	}
	real := fstatatFn
	fstatatFn = func(fd int, name string) (unix.Stat_t, error) {
		st, err := real(fd, name)
		if err == nil && name == "f.bin" {
			// Simulate the nested mount: the child sits on a foreign device
			// relative to the root anchor (dev injection per DATA-006).
			st.Dev = rootSt.Dev + 1
		}
		return st, err
	}
	t.Cleanup(func() { fstatatFn = real })

	if _, err := svc.Submit(t.Context(), BatchRequest{
		RootID: testRootID, DstRootID: testRootID, Kind: KindMove, Principal: "alice",
		Items: []Item{{Src: "vol/f.bin", Dst: "out/f.bin"}},
	}); !errs.Is(err, CodeMountBoundary) {
		t.Fatalf("Submit through a dev-switched subtree must refuse with MOUNT_BOUNDARY, got %v", err)
	}
}

// ---------------------------------------------------------------------------
// (c) 锚定与操作之间的换名 TOCTOU(机制断言,服务级):
// 删除腿复核身份后、破坏动词前,父目录组件被换名并留下同名诱饵文件——
// 锚定实现必须识别"名字下的对象不再是钉扎身份的对象":身份复验比对
// 记录的 dev/ino/mtime/size,换名后的替身无法冒充,删除对诱饵与换走的
// 原对象都不得发生(路径串实现按名字解析,会把诱饵当目标删除)。
// ---------------------------------------------------------------------------

func TestDQ6DeleteRefusesSwappedParentAndForeignDecoy(t *testing.T) {
	content := "delete-me-wherever-my-parent-goes"
	decoy := "decoy-never-delete-me"

	f := newFilesFixture(t, Config{})
	f.writeRel(t, "work/dir1/file.bin", content)
	batch := testBatchUID()
	it := item(KindDelete, "work/dir1/file.bin", "")
	it.SrcIdentity, it.HasSrcIdentity = f.identity(t, "work/dir1/file.bin"), true
	insertCrash(t, f, batch, it)

	// The re-attesting stat of the delete leg performs the swap: dir1 is
	// renamed away and a fresh dir1 with a same-named decoy file stands in
	// — the name resolves, the object does not.
	swapped := false
	srcAbs := filepath.Join(f.root, filepath.FromSlash("work/dir1/file.bin"))
	swap := func(rootID, rel string) (os.FileInfo, error) {
		p := filepath.Join(rootID, filepath.FromSlash(rel))
		st, err := os.Stat(p)
		if err == nil && !swapped && p == srcAbs {
			swapped = true
			_ = os.Rename(filepath.Join(f.root, "work", "dir1"), filepath.Join(f.root, "work", "dir1-moved"))
			if err := os.MkdirAll(filepath.Join(f.root, "work", "dir1"), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(f.root, "work", "dir1", "file.bin"), []byte(decoy), 0o600); err != nil {
				t.Fatal(err)
			}
			// Re-stat the decoy so the swap is observed as a present name
			// (path-based implementations resolve the name after the swap).
			return os.Stat(p)
		}
		return st, err
	}
	f.svc.cfg.Hooks.StatFile = swap

	res, err := redrive(t, f, batch)
	if err != nil {
		t.Fatalf("redrive: %v", err)
	}
	items := itemsOf(t, f, batch)
	if len(items) != 1 || items[0].State != StateFailed || items[0].ErrorCode != CodeSourceChanged {
		t.Fatalf("delete against a swapped parent = %+v (result %+v err %v), want FAILED/SOURCE_CHANGED: the anchored identity re-attestation must refuse to destroy a foreign object standing under the name",
			items, res, err)
	}
	// The swapped-away original and the decoy are both intact: the delete
	// landed on neither object.
	if got, rerr := os.ReadFile(filepath.Join(f.root, "work", "dir1-moved", "file.bin")); rerr != nil || string(got) != content {
		t.Fatalf("the swapped-away pinned object was disturbed: %q err=%v", got, rerr)
	}
	if got, rerr := os.ReadFile(filepath.Join(f.root, "work", "dir1", "file.bin")); rerr != nil || string(got) != decoy {
		t.Fatalf("the decoy standing under the resolved name was destroyed: %q err=%v", got, rerr)
	}
}

// TestDQ6DeleteActFollowsPinnedDirfdThroughHandshake — (c) 票面建议的机制断言
// 在本实现形态(token 化临时名握手)下的落点:claim(rename 进 token 独占名)
// 之后、破坏动词之前,父目录组件的名字被换走——破坏动作必须仍落在被钉扎的
// 父 fd + token 名上(claim 后对象在独占名下,路径字符串不再参与对象解析;
// 路径串实现此刻重解析即落空或改删他物)。unlink 后的 durability fsync 同样
// 绑定被钉扎的父 fd(残差裁决:naslo-dq6 fsync 残差)——父目录换名后
// durability 仍可证,item 落 DONE;fsync 绑定轴由
// TestDQ6DeleteDurabilityFsyncBindsToPinnedParent 单独钉。
func TestDQ6DeleteActFollowsPinnedDirfdThroughHandshake(t *testing.T) {
	content := "claimed-under-the-token-then-the-path-moved"

	f := newFilesFixture(t, Config{})
	f.writeRel(t, "work/dir1/file.bin", content)
	batch := testBatchUID()
	it := item(KindDelete, "work/dir1/file.bin", "")
	it.SrcIdentity, it.HasSrcIdentity = f.identity(t, "work/dir1/file.bin"), true
	insertCrash(t, f, batch, it)

	token := deleteToken(opView{batchUID: batch}, 0)
	tmp := deleteTempPrefix + token
	swapped := false
	real := fstatatFn
	fstatatFn = func(dirfd int, name string) (unix.Stat_t, error) {
		st, err := real(dirfd, name)
		if err == nil && name == tmp && !swapped {
			swapped = true
			// The swap lands inside the handshake window: the object is
			// already claimed under the token temp name; the path-string
			// namespace moves underneath it.
			_ = os.Rename(filepath.Join(f.root, "work", "dir1"), filepath.Join(f.root, "work", "dir1-moved"))
		}
		return st, err
	}
	t.Cleanup(func() { fstatatFn = real })

	res, err := redrive(t, f, batch)
	if err != nil {
		t.Fatalf("redrive: %v", err)
	}
	items := itemsOf(t, f, batch)
	if len(items) != 1 || items[0].State != StateDone {
		t.Fatalf("delete whose parent moved mid-handshake = %+v (result %+v err %v), want DONE: the unlink and its durability proof both resolve through the pinned parent fd + token name, not the moved path string", items, res, err)
	}
	// The pinned object was destroyed through the claim name: the moved
	// directory object holds neither the file nor the token temp any more,
	// and nothing else was touched.
	if _, serr := os.Lstat(filepath.Join(f.root, "work", "dir1-moved", "file.bin")); serr == nil {
		t.Fatal("the pinned object survived: the destructive act did not follow the pinned parent fd + token name")
	}
	if _, serr := os.Lstat(filepath.Join(f.root, "work", "dir1-moved", tmp)); serr == nil {
		t.Fatal("the token temp name survived the handshake")
	}
	entries, rerr := os.ReadDir(filepath.Join(f.root, "work", "dir1-moved"))
	if rerr != nil || len(entries) != 0 {
		t.Fatalf("the moved directory was disturbed: entries=%v err=%v", entries, rerr)
	}
}

// TestDQ6DeleteDurabilityFsyncBindsToPinnedParent — 残差裁决(naslo-dq6)的
// 机制钉测:unlink 后的 durability fsync 必须落在握手内被钉扎的父目录对象上
// (claim 后即使父目录组件被换名、攻击者在原路径种下同名目录,fsync 也绝不
// 落在攻击者目录上——路径串重解析会让同名目录吸收 fsync,把未证 durable 的
// unlink 冒充成 DONE)。经 fsyncFdFn 缝记录每次 durability fsync 绑定的
// dev+ino:钉扎对象(换名后的 dir1-moved)必须在列,攻击者同名目录必须不在列。
func TestDQ6DeleteDurabilityFsyncBindsToPinnedParent(t *testing.T) {
	content := "durability-binds-to-the-pinned-parent"

	f := newFilesFixture(t, Config{})
	f.writeRel(t, "work/dir1/file.bin", content)
	batch := testBatchUID()
	it := item(KindDelete, "work/dir1/file.bin", "")
	it.SrcIdentity, it.HasSrcIdentity = f.identity(t, "work/dir1/file.bin"), true
	insertCrash(t, f, batch, it)

	movedPath := filepath.Join(f.root, "work", "dir1-moved")
	plantedPath := filepath.Join(f.root, "work", "dir1")

	token := deleteToken(opView{batchUID: batch}, 0)
	tmp := deleteTempPrefix + token
	swapped := false
	real := fstatatFn
	fstatatFn = func(dirfd int, name string) (unix.Stat_t, error) {
		st, err := real(dirfd, name)
		if err == nil && name == tmp && !swapped {
			swapped = true
			// The parent component is renamed away mid-handshake and an
			// attacker plants a same-name directory at the original path: a
			// path-based durability fsync would land THERE.
			_ = os.Rename(plantedPath, movedPath)
			if err := os.MkdirAll(plantedPath, 0o755); err != nil {
				t.Fatal(err)
			}
		}
		return st, err
	}
	t.Cleanup(func() { fstatatFn = real })

	// The durability seam records which object every fsync bound to.
	var mu sync.Mutex
	fsynced := map[string]bool{}
	realFsync := fsyncFdFn
	fsyncFdFn = func(fd int) error {
		var st unix.Stat_t
		if err := unix.Fstat(fd, &st); err != nil {
			t.Fatalf("fstat during durability fsync: %v", err)
		}
		mu.Lock()
		fsynced[fmt.Sprintf("%d:%d", st.Dev, st.Ino)] = true
		mu.Unlock()
		return realFsync(fd)
	}
	t.Cleanup(func() { fsyncFdFn = realFsync })

	statIno := func(t *testing.T, p string) string {
		t.Helper()
		var st unix.Stat_t
		if err := unix.Fstatat(unix.AT_FDCWD, p, &st, unix.AT_SYMLINK_NOFOLLOW); err != nil {
			t.Fatalf("fstatat %s: %v", p, err)
		}
		return fmt.Sprintf("%d:%d", st.Dev, st.Ino)
	}

	res, err := redrive(t, f, batch)
	if err != nil {
		t.Fatalf("redrive: %v", err)
	}
	items := itemsOf(t, f, batch)
	if len(items) != 1 || items[0].State != StateDone {
		t.Fatalf("delete with a swapped parent = %+v (result %+v err %v), want DONE: the durability fsync binds to the pinned parent fd, so the unlink is provably durable", items, res, err)
	}

	mu.Lock()
	defer mu.Unlock()
	if len(fsynced) == 0 {
		t.Fatal("the durability fsync never ran through the anchored seam: the unlink's durability was not proven on the pinned parent")
	}
	movedID := statIno(t, movedPath)
	plantedID := statIno(t, plantedPath)
	if !fsynced[movedID] {
		t.Fatalf("the durability fsync did not bind to the pinned parent directory (moved dir %s; fsynced=%v): it was redirected", movedID, fsynced)
	}
	if fsynced[plantedID] {
		t.Fatalf("the durability fsync bound to the attacker-planted same-name directory %s: fsynced=%v", plantedID, fsynced)
	}
	// The pinned object is destroyed; the planted directory holds nothing.
	if _, serr := os.Lstat(filepath.Join(movedPath, "file.bin")); serr == nil {
		t.Fatal("the pinned object survived the delete")
	}
	entries, rerr := os.ReadDir(movedPath)
	if rerr != nil || len(entries) != 0 {
		t.Fatalf("the moved directory was disturbed: entries=%v err=%v", entries, rerr)
	}
}

// ---------------------------------------------------------------------------
// naslo-4lr — move 补记臂(runMoveSourceGone)的 durability fsync 绑定轴。
// 补记臂没有存活的握手 pin(效果发生在既往崩溃窗口),可证的绑定轴是:
// fsync 经 fsyncFdFn seam 落在身份门(钉扎 inode probe)放行的锚定 walk
// 目录上;证明失败按三态落 UNRESOLVED,绝不 FAILED 谎报"move 没跑"。
// ---------------------------------------------------------------------------

// buildMoveBookCrash constructs the 补记 crash window: the same-FS rename
// landed (source name free, destination carries the pinned inode), the
// receipt did not.
func buildMoveBookCrash(t *testing.T, srcRel, dstRel, content string) (*filesFixture, string, FileIdentity) {
	t.Helper()
	f := newFilesFixture(t, Config{})
	if dir := filepath.Dir(srcRel); dir != "." {
		f.mkdirRel(t, dir)
	}
	if dir := filepath.Dir(dstRel); dir != "." {
		f.mkdirRel(t, dir)
	}
	f.writeRel(t, srcRel, content)
	srcID := f.identity(t, srcRel)
	f.renameRel(t, srcRel, dstRel) // the crash landed the rename, not the receipt
	if dstID := f.identity(t, dstRel); !dstID.SameObject(srcID) {
		skipInodeAnchorUnavailable(t) // 逐字同语义的缺席出口 + 聚合登记(naslo-yibjk)
	}
	batch := testBatchUID()
	it := item(KindMove, srcRel, dstRel)
	it.SrcIdentity, it.HasSrcIdentity = srcID, true
	insertCrash(t, f, batch, it)
	return f, batch, srcID
}

// TestDQ6MoveBookFsyncBindsToAnchoredParents — 补记臂的 durability fsync 必须经
// fsyncFdFn seam 落在两个父目录对象上(路径串重解析绕过绑定轴,seam 无记录即红)。
func TestDQ6MoveBookFsyncBindsToAnchoredParents(t *testing.T) {
	f, batch, _ := buildMoveBookCrash(t, "work/m.txt", "out/m.txt", "booked-after-the-crash")

	var mu sync.Mutex
	fsynced := map[string]bool{}
	realFsync := fsyncFdFn
	fsyncFdFn = func(fd int) error {
		var st unix.Stat_t
		if err := unix.Fstat(fd, &st); err != nil {
			t.Fatalf("fstat during durability fsync: %v", err)
		}
		mu.Lock()
		fsynced[fmt.Sprintf("%d:%d", st.Dev, st.Ino)] = true
		mu.Unlock()
		return realFsync(fd)
	}
	t.Cleanup(func() { fsyncFdFn = realFsync })

	statIno := func(t *testing.T, rel string) string {
		t.Helper()
		var st unix.Stat_t
		if err := unix.Fstatat(unix.AT_FDCWD, filepath.Join(f.root, filepath.FromSlash(rel)), &st, unix.AT_SYMLINK_NOFOLLOW); err != nil {
			t.Fatalf("fstatat %s: %v", rel, err)
		}
		return fmt.Sprintf("%d:%d", st.Dev, st.Ino)
	}

	res, err := redrive(t, f, batch)
	if err != nil {
		t.Fatalf("redrive: %v", err)
	}
	items := itemsOf(t, f, batch)
	if len(items) != 1 || items[0].State != StateDone {
		t.Fatalf("move booking = %+v (result %+v err %v), want DONE", items, res, err)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(fsynced) == 0 {
		t.Fatal("the booking durability fsync never ran through the anchored seam (fsyncViewDir resolves by path re-resolution, outside the binding axis)")
	}
	for _, parent := range []string{"work", "out"} {
		if !fsynced[statIno(t, parent)] {
			t.Fatalf("the durability fsync did not bind to the %q parent directory (fsynced=%v)", parent, fsynced)
		}
	}
}

// TestDQ6MoveBookFsyncFailureIsUncertain — 补记的 durability 证明失败:效果
// 已可见(既往窗口的 rename),不得记 FAILED 谎报"move 没跑",必须
// UNRESOLVED+COMMIT_UNCERTAIN 交恢复(delete 腿先例)。
func TestDQ6MoveBookFsyncFailureIsUncertain(t *testing.T) {
	f, batch, _ := buildMoveBookCrash(t, "work/m.txt", "out/m.txt", "booking-with-a-failing-proof")

	realFsync := fsyncFdFn
	calls := 0
	fsyncFdFn = func(fd int) error {
		calls++
		if calls == 1 {
			return errors.New("injected durability proof failure")
		}
		return realFsync(fd)
	}
	t.Cleanup(func() { fsyncFdFn = realFsync })

	_, err := redrive(t, f, batch)
	items := itemsOf(t, f, batch)
	if len(items) != 1 || items[0].State != StateUnresolved || items[0].ErrorCode != CodeCommitUncertain {
		t.Fatalf("move booking with a failed durability proof = %+v (redrive err %v), want UNRESOLVED/%s: the rename already took effect, FAILED is a false terminal",
			items, err, CodeCommitUncertain)
	}
	if !strings.Contains(items[0].ErrorReason, "injected durability proof failure") {
		t.Fatalf("the injected failure did not flow through the durability leg: reason %q", items[0].ErrorReason)
	}
	// Both ends are untouched by the failed booking: the object stays at the
	// destination, the source name stays free.
	if got, rerr := os.ReadFile(filepath.Join(f.root, "out", "m.txt")); rerr != nil || string(got) != "booking-with-a-failing-proof" {
		t.Fatalf("the moved object was disturbed: %q err=%v", got, rerr)
	}
	if _, serr := os.Lstat(filepath.Join(f.root, "work", "m.txt")); serr == nil {
		t.Fatal("the source name was resurrected by the failed booking")
	}
}

// TestDQ6MoveBookPlantedParentNeverAbsorbsFsync — 机制钉测:攻击者把目的父
// 目录换走并在原路径种下不含钉扎对象的同名目录,身份门(钉扎 inode probe 沿
// 同一条锚定 walk 解析)先拒绝——durability fsync 一次都不运行,攻击者同名
// 目录永远吸收不到补记的 fsync(补记臂没有存活 pin,绑定轴 = 身份门放行的
// 锚定 walk;含钉扎对象自身的目录按既有补记语义放行,inode 无法伪造)。
func TestDQ6MoveBookPlantedParentNeverAbsorbsFsync(t *testing.T) {
	f, batch, _ := buildMoveBookCrash(t, "work/m.txt", "out/m.txt", "planted-tree-never-proven")

	// The attacker moves the real destination parent away and plants a
	// same-name empty directory at the original path BEFORE the recovery
	// pass: the pinned entry is not inside it.
	keepPath := filepath.Join(f.root, "out-kept")
	if err := os.Rename(filepath.Join(f.root, "out"), keepPath); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(f.root, "out"), 0o755); err != nil {
		t.Fatal(err)
	}

	var mu sync.Mutex
	fsynced := map[string]bool{}
	realFsync := fsyncFdFn
	fsyncFdFn = func(fd int) error {
		var st unix.Stat_t
		if err := unix.Fstat(fd, &st); err != nil {
			t.Fatalf("fstat during durability fsync: %v", err)
		}
		mu.Lock()
		fsynced[fmt.Sprintf("%d:%d", st.Dev, st.Ino)] = true
		mu.Unlock()
		return realFsync(fd)
	}
	t.Cleanup(func() { fsyncFdFn = realFsync })

	res, err := redrive(t, f, batch)
	items := itemsOf(t, f, batch)
	if len(items) != 1 || items[0].State == StateDone {
		t.Fatalf("move booking against a planted destination parent = %+v (result %+v err %v), want a non-DONE refusal: the planted tree does not carry the pinned anchor", items, res, err)
	}
	// The planted directory never absorbed a durability fsync, and the
	// displaced real parent (with the pinned object) is untouched.
	var plantedSt unix.Stat_t
	if err := unix.Fstatat(unix.AT_FDCWD, filepath.Join(f.root, "out"), &plantedSt, unix.AT_SYMLINK_NOFOLLOW); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	if fsynced[fmt.Sprintf("%d:%d", plantedSt.Dev, plantedSt.Ino)] {
		t.Fatalf("the durability fsync bound to the attacker-planted %q directory", "out")
	}
	if got, rerr := os.ReadFile(filepath.Join(keepPath, "m.txt")); rerr != nil || string(got) != "planted-tree-never-proven" {
		t.Fatalf("the displaced pinned object was disturbed: %q err=%v", got, rerr)
	}
	entries, rerr := os.ReadDir(filepath.Join(f.root, "out"))
	if rerr != nil || len(entries) != 0 {
		t.Fatalf("the planted directory was disturbed: entries=%v err=%v", entries, rerr)
	}
}

// ---------------------------------------------------------------------------
// (e) publish rename 成功后的回执失败:已发生的 namespace 效果不得记 FAILED
// 终态(谎报失败),必须 UNRESOLVED + COMMIT_UNCERTAIN 交恢复判定。
// 注入走双缝:修前经 Hooks.StatFile(按路径的 lstat 回执),修后经
// fstatatFn(按名锚定的 fstatat 回执)——同一判定点上失败。
// ---------------------------------------------------------------------------

// dq6Probe counts calls per path (the StatFile seam) and per name (the
// fstatat seam), failing the Nth call on the configured key.
type dq6Probe struct {
	mu        sync.Mutex
	paths     map[string]int
	names     map[string]int
	path      string // failing path key (StatFile seam, pre-migration)
	failPath  int
	name      string // failing name key (fstatatFn seam, post-migration)
	failName  int
	err       error
	realFstat func(dirfd int, name string) (unix.Stat_t, error)
}

func (p *dq6Probe) statHook(rootID, rel string) (os.FileInfo, error) {
	path := filepath.Join(rootID, filepath.FromSlash(rel))
	p.mu.Lock()
	p.paths[path]++
	n := p.paths[path]
	p.mu.Unlock()
	if path == p.path && n == p.failPath {
		return nil, p.err
	}
	return os.Stat(path)
}

func (p *dq6Probe) fstatat(dirfd int, name string) (unix.Stat_t, error) {
	p.mu.Lock()
	p.names[name]++
	n := p.names[name]
	p.mu.Unlock()
	if name == p.name && n == p.failName {
		return unix.Stat_t{}, p.err
	}
	return p.realFstat(dirfd, name)
}

func TestDQ6PublishReceiptFailureAfterRenameIsUncertainNotFailed(t *testing.T) {
	// The StatFile seam keeps the ledger identity legs path-based, so in
	// the anchored copy flow the ONLY fstatat of the base name "src.bin"
	// is the publish receipt leg off the destination name (#1).
	probe := &dq6Probe{paths: map[string]int{}, names: map[string]int{},
		failPath: 2, failName: 1, err: errors.New("injected receipt lstat failure")}
	f := newFilesFixture(t, Config{Hooks: Hooks{StatFile: probe.statHook}})
	content := "rename-took-effect-receipt-lost"
	f.writeRel(t, "work/src.bin", content)
	f.mkdirRel(t, "out")

	real := fstatatFn
	probe.realFstat = real
	fstatatFn = probe.fstatat
	t.Cleanup(func() { fstatatFn = real })

	destRel := "out/src.bin"
	destAbs := filepath.Join(f.root, filepath.FromSlash(destRel))
	probe.path = destAbs // pre-migration seam: the receipt lstat by path
	probe.name = "src.bin"

	batch := testBatchUID()
	it := item(KindCopy, "work/src.bin", destRel)
	it.SrcIdentity, it.HasSrcIdentity = f.identity(t, "work/src.bin"), true
	insertCrash(t, f, batch, it)

	_, err := redrive(t, f, batch)
	items := itemsOf(t, f, batch)
	if len(items) != 1 || items[0].State != StateUnresolved || items[0].ErrorCode != CodeCommitUncertain {
		t.Fatalf("publish with a failed post-rename receipt = %+v (redrive err %v), want UNRESOLVED/%s: the rename already took effect, FAILED is a false terminal",
			items, err, CodeCommitUncertain)
	}
	// The injected failure must be the POST-RENAME receipt leg itself: the
	// settled reason carries the injected error through the
	// publishApplied→UNRESOLVED mapping (a vacuous pass would settle
	// UNRESOLVED for an unrelated reason).
	if !strings.Contains(items[0].ErrorReason, "injected receipt lstat failure") {
		t.Fatalf("the receipt failure did not flow through the publish proof leg: reason %q", items[0].ErrorReason)
	}
	if _, serr := os.Lstat(destAbs); serr != nil {
		t.Fatalf("the published destination vanished: %v", serr)
	}
}

func TestDQ6StagedPublishReceiptFailureIsUncertainNotFailed(t *testing.T) {
	// Staged-flow counterpart: with the StatFile seam active the single
	// fstatat of "xfs.bin" is the publish receipt leg (#1).
	probe := &dq6Probe{paths: map[string]int{}, names: map[string]int{},
		failPath: 2, failName: 1, err: errors.New("injected receipt lstat failure")}
	f := newFilesFixture(t, Config{Hooks: Hooks{StatFile: probe.statHook}})
	content := "staged-publish-receipt-lost"
	f.writeRel(t, "work/xfs.bin", content)
	f.mkdirRel(t, "out")

	real := fstatatFn
	probe.realFstat = real
	fstatatFn = probe.fstatat
	t.Cleanup(func() { fstatatFn = real })

	destRel := "out/xfs.bin"
	destAbs := filepath.Join(f.root, filepath.FromSlash(destRel))
	probe.path = destAbs
	probe.name = "xfs.bin"

	batch := testBatchUID()
	f.writeStaging(t, batch, "part-0.bin", content)
	it := item(KindMove, "work/xfs.bin", destRel)
	it.State = StateStaged
	it.SrcIdentity, it.HasSrcIdentity = f.identity(t, "work/xfs.bin"), true
	it.Digest = sha256hex(content)
	it.StagingDir, it.StagingFile = batch, "part-0.bin"
	insertCrash(t, f, batch, it)

	_, err := redrive(t, f, batch)
	items := itemsOf(t, f, batch)
	if len(items) != 1 || items[0].State != StateUnresolved || items[0].ErrorCode != CodeCommitUncertain {
		t.Fatalf("staged publish with a failed post-rename receipt = %+v (redrive err %v), want UNRESOLVED/%s", items, err, CodeCommitUncertain)
	}
	if !strings.Contains(items[0].ErrorReason, "injected receipt lstat failure") {
		t.Fatalf("the receipt failure did not flow through the publish proof leg: reason %q", items[0].ErrorReason)
	}
	if _, serr := os.Lstat(destAbs); serr != nil {
		t.Fatalf("the published destination vanished: %v", serr)
	}
}

// ---------------------------------------------------------------------------
// (f) ListDir 根 pin 共享 description:列举必须开新 description,根锚的
// 目录 offset 不得被列举移动(机制红:修前 F_DUPFD 共享 offset,Seek+读
// 目录直接移动根 pin 的共享 description)。
// ---------------------------------------------------------------------------

func TestDQ6ListDirKeepsRootDescriptionOffsetIntact(t *testing.T) {
	dir := t.TempDir()
	writeTestFile(t, dir, "a.txt", "a")
	writeTestFile(t, dir, "b.txt", "b")
	writeTestFile(t, dir, "c.txt", "c")
	root := openTestRoot(t, dir)

	if _, _, err := root.ListDir("", "", 2); err != nil {
		t.Fatalf("ListDir: %v", err)
	}
	off, err := unix.Seek(root.pin.fd, 0, unix.SEEK_CUR)
	if err != nil {
		t.Fatalf("lseek root pin: %v", err)
	}
	if off != 0 {
		t.Fatalf("ListDir moved the root pin's shared directory offset to %d: concurrent listings on one pinned root silently drop entries", off)
	}
}

func TestDQ6ConcurrentListingsPageComplete(t *testing.T) {
	dir := t.TempDir()
	want := make([]string, 0, 12)
	for i := 0; i < 12; i++ {
		name := fmt.Sprintf("f%02d.bin", i)
		writeTestFile(t, dir, name, name)
		want = append(want, name)
	}
	sort.Strings(want)
	root := openTestRoot(t, dir)

	var wg sync.WaitGroup
	errsCh := make(chan error, 4)
	for w := 0; w < 4; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			var got []string
			after := ""
			for {
				page, _, err := root.ListDir("", after, 3)
				if err != nil {
					errsCh <- err
					return
				}
				for _, e := range page.Entries {
					got = append(got, e.Name)
				}
				if page.Complete {
					break
				}
				after = page.NextAfter
			}
			if len(got) != len(want) {
				errsCh <- fmt.Errorf("concurrent listing saw %d entries, want %d (%v)", len(got), len(want), got)
				return
			}
			for i := range want {
				if got[i] != want[i] {
					errsCh <- fmt.Errorf("listing drift at %d: got %s want %s", i, got[i], want[i])
					return
				}
			}
		}()
	}
	wg.Wait()
	close(errsCh)
	for err := range errsCh {
		t.Fatal(err)
	}
}

// ---------------------------------------------------------------------------
// (g) naslo-7td3 — 跨根 move 条件删源的内容重核。四元组重证
// (dev/ino/mtimeNs/size)只对「mtime 漂移」形状负责;属主级写者(SMB2
// set_info / NFS utimensat)可原地改写同长内容并还原精确 mtimeNs,四元组
// 全过而内容已换——只有删源前的 staging digest 重核能拒绝这条形状。
// ---------------------------------------------------------------------------

// buildCrossFsStagedMove seeds the cross-FS move crash window at STAGED: the
// staging part is durable with its digest receipt and the source is anchored
// (redrive resumes the publish, then runs the conditional-delete leg — the
// ticket's tamper window sits between the durable copy and the source delete).
func buildCrossFsStagedMove(t *testing.T, hooks Hooks, srcRel, dstRel, content string) (*filesFixture, string, FileIdentity) {
	t.Helper()
	f := newFilesFixture(t, Config{Hooks: hooks})
	f.writeRel(t, srcRel, content)
	if dir := filepath.Dir(dstRel); dir != "." {
		f.mkdirRel(t, dir)
	}
	srcID := f.identity(t, srcRel)
	batch := testBatchUID()
	f.writeStaging(t, batch, "part-0.bin", content)
	it := item(KindMove, srcRel, dstRel)
	it.State = StateStaged
	it.SrcIdentity, it.HasSrcIdentity = srcID, true
	it.Digest = sha256hex(content)
	it.StagingDir, it.StagingFile = batch, "part-0.bin"
	insertCrash(t, f, batch, it)
	return f, batch, srcID
}

// TestDQ6CrossFsDeleteRechecksDigestOverRestoredMtime — 修前红:BeforeSourceDelete
// 注入「原地改写字节(同长)+ os.Chtimes 还原精确 mtimeNs + 保持 size」的属主级
// 写者形状。四元组重证必须全过(mtime 精确还原),只有 staging digest 重核能
// 拒绝:item 结算 UNRESOLVED/SOURCE_CHANGED,源保留(改写后字节原样保留,
// 绝不删除),目的端保留 staged 旧副本——§6.2「期间变化则保留源,报告已复制
// 源未删除」。
func TestDQ6CrossFsDeleteRechecksDigestOverRestoredMtime(t *testing.T) {
	const original = "attacker-restores-mtime-exactly"
	const rewrite = "ATTACKER-RESTORES-MTIME-EXACTLY" // same length, different bytes
	if len(original) != len(rewrite) {
		t.Fatalf("test shape: the rewrite must keep the size (%d vs %d)", len(original), len(rewrite))
	}

	var f *filesFixture
	var batch string
	f, batch, _ = buildCrossFsStagedMove(t, Hooks{
		BeforeSourceDelete: func(batchUID string, seq int) {
			p := filepath.Join(f.root, "work", "rewritten.bin")
			pinned := f.identity(t, "work/rewritten.bin")
			w, err := os.OpenFile(p, os.O_WRONLY, 0o600)
			if err != nil {
				t.Fatalf("tamper: open source: %v", err)
			}
			if _, err := w.WriteAt([]byte(rewrite), 0); err != nil {
				t.Fatalf("tamper: rewrite source in place: %v", err)
			}
			if err := w.Close(); err != nil {
				t.Fatalf("tamper: close source: %v", err)
			}
			// Owner-level-writer shape: restore the pinned mtimeNs exactly
			// (atime is not part of the anchor).
			mtime := time.Unix(pinned.MtimeNs/1e9, pinned.MtimeNs%1e9)
			if err := os.Chtimes(p, mtime, mtime); err != nil {
				t.Fatalf("tamper: restore source mtime: %v", err)
			}
			// Pin the attack shape itself: after the tamper the four tuple
			// still equals the pinned anchor, so only the content leg can
			// refuse (a host that cannot reproduce exact ns mtime fails HERE
			// with a diagnosable message, not as a wrong-leg green).
			if now := f.identity(t, "work/rewritten.bin"); now != pinned {
				t.Fatalf("test host could not restore the exact mtimeNs (pinned %+v, now %+v): the four-tuple leg would fire for the wrong reason", pinned, now)
			}
		},
	}, "work/rewritten.bin", "out/rewritten.bin", original)

	_, err := redrive(t, f, batch)
	requireUnresolved(t, err)
	items := itemsOf(t, f, batch)
	if len(items) != 1 || items[0].State != StateUnresolved || items[0].ErrorCode != CodeSourceChanged {
		t.Fatalf("cross-FS delete after an in-place rewrite with restored mtimeNs = %+v (err %v), want UNRESOLVED/SOURCE_CHANGED: the staged digest must be re-verified before the source delete", items, err)
	}
	if !strings.Contains(items[0].ErrorReason, "digest re-verification") {
		t.Fatalf("judgement reason = %q, want the digest re-verification leg (not the four-tuple mtime leg) to have fired", items[0].ErrorReason)
	}
	// The source is retained with the attacker's bytes; the destination
	// keeps the staged copy of the original content.
	if got := f.readRel(t, "work/rewritten.bin"); got != rewrite {
		t.Fatalf("source disturbed or stale: %q, want the rewritten bytes retained", got)
	}
	if got := f.readRel(t, "out/rewritten.bin"); got != original {
		t.Fatalf("destination copy = %q, want the staged original content", got)
	}
}

// TestDQ6CrossFsDeleteDigestRecheckPassesUntamperedSource — 对照腿:同一形状
// 不注入钩子,正常流程 digest 重核通过 → DONE,源删除、目的端即 staged 内容。
// digest 腿只对「mtime 精确还原+内容变」的形状负责;「改 mtime 不改内容」的
// 形状由四元组重证拒绝(recovery_nx0376_test.go ⑳),不在本腿重复钉。
func TestDQ6CrossFsDeleteDigestRecheckPassesUntamperedSource(t *testing.T) {
	content := "untampered-source-flows-to-done"
	f, batch, _ := buildCrossFsStagedMove(t, Hooks{}, "work/kept.bin", "out/kept.bin", content)

	res, err := redrive(t, f, batch)
	if err != nil {
		t.Fatalf("redrive: %v", err)
	}
	items := itemsOf(t, f, batch)
	if len(items) != 1 || items[0].State != StateDone {
		t.Fatalf("untampered cross-FS move = %+v (result %+v err %v), want DONE: the digest re-check must pass when the source content matches the staged receipt", items, res, err)
	}
	if f.existsRel("work/kept.bin") {
		t.Fatal("the conditional delete did not run on the untampered source")
	}
	if got := f.readRel(t, "out/kept.bin"); got != content {
		t.Fatalf("destination copy = %q, want %q", got, content)
	}
}
