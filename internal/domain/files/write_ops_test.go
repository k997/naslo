//go:build linux

package files

// write_ops_test.go — 同步单对象写动词的验收(naslo-tijz):mkdir/create/
// rename/delete 的真实文件效果、typed 拒绝、逐请求授权、保留命名空间
// 拒绝、符号链接不跟随、UNCERTAIN 不假装成功,以及批 delete 对目录源的
// 有界删除。全部走真临时目录 + 真锚定原语(与生产同路径)。

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"naslo/internal/errs"
	"naslo/internal/operation"
	"naslo/internal/platform/faccess"
	"naslo/internal/testutil"
)

// writeCallAuthorizer 记录每次授权调用(动词/根/路径),可按策略拒绝——
// 钉死"每次操作执行时重新验证"与动作词选择。
type writeCallAuthorizer struct {
	mu    sync.Mutex
	calls []writeAuthCall
	deny  func(action, rootID, rel string) error
}

type writeAuthCall struct {
	principal, action, rootID, rel string
}

func (a *writeCallAuthorizer) Authorize(_ context.Context, principal, action, rootID, rel string) error {
	a.mu.Lock()
	a.calls = append(a.calls, writeAuthCall{principal, action, rootID, rel})
	a.mu.Unlock()
	if a.deny != nil {
		return a.deny(action, rootID, rel)
	}
	return nil
}

// AuthorizeRoot 记同形条目(rel 空 = 根段调用,naslo-df5ix)。
func (a *writeCallAuthorizer) AuthorizeRoot(_ context.Context, principal, action, rootID string) error {
	return a.Authorize(context.Background(), principal, action, rootID, "")
}

func (a *writeCallAuthorizer) snapshot() []writeAuthCall {
	a.mu.Lock()
	defer a.mu.Unlock()
	out := make([]writeAuthCall, len(a.calls))
	copy(out, a.calls)
	return out
}

func writeFixtureWith(t *testing.T, auth Authorizer) *filesFixture {
	t.Helper()
	return newFilesFixture(t, Config{Authorizer: auth})
}

func TestMkdirCreatesDirectoryAndObserves(t *testing.T) {
	f := writeFixtureWith(t, allowAllAuthorizer{})
	res, err := f.svc.Mkdir(context.Background(), "alice", testRootID, "docs")
	if err != nil {
		t.Fatalf("Mkdir: %v", err)
	}
	if res.Path != "docs" || !res.IsDir || res.RootID != testRootID {
		t.Fatalf("unexpected result: %+v", res)
	}
	if !f.existsRel("docs") {
		t.Fatal("directory was not created on disk")
	}
	st := f.statRel(t, "docs")
	if !st.IsDir() {
		t.Fatalf("created object is not a directory: %v", st.Mode())
	}
	// 单层语义:父目录存在时再建一层(文件管理器"新建文件夹"的形状)。
	res, err = f.svc.Mkdir(context.Background(), "alice", testRootID, "docs/reports")
	if err != nil {
		t.Fatalf("Mkdir nested: %v", err)
	}
	if res.Path != "docs/reports" || !f.existsRel("docs/reports") {
		t.Fatalf("nested directory was not created: %+v", res)
	}
}

func TestMkdirRefusals(t *testing.T) {
	f := writeFixtureWith(t, allowAllAuthorizer{})
	f.mkdirRel(t, "exists")
	f.writeRel(t, "afile", "x")
	cases := []struct {
		name, rel string
		wantCode  errs.Code
	}{
		{"target exists (dir)", "exists", errs.CodeAlreadyExists},
		{"target exists (file)", "afile", errs.CodeAlreadyExists},
		{"parent missing", "nope/sub", errs.CodeNotFound},
		{"parent is a file", "afile/sub", errs.CodeNotFound},
		{"root itself", ".", errs.CodeSchemaInvalid},
		{"absolute", "/etc/passwd", errs.CodeSchemaInvalid},
		{"traversal", "../escape", errs.CodeSchemaInvalid},
		{"staging namespace", ".naslo-staging/x", errs.CodeSchemaInvalid},
		{"trash namespace", ".naslo-trash/x", errs.CodeSchemaInvalid},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := f.svc.Mkdir(context.Background(), "alice", testRootID, tc.rel)
			if err == nil {
				t.Fatalf("Mkdir(%q) succeeded, want refusal %s", tc.rel, tc.wantCode)
			}
			if !errs.Is(err, tc.wantCode) {
				t.Fatalf("Mkdir(%q) = %v, want code %s", tc.rel, err, tc.wantCode)
			}
		})
	}
	// 被拒的调用没有在盘上留下任何对象。
	for _, rel := range []string{"nope", "afile/sub", "escape"} {
		if f.existsRel(rel) {
			t.Fatalf("refused mkdir left %q on disk", rel)
		}
	}
}

func TestMkdirRefusesSymlinkParent(t *testing.T) {
	f := writeFixtureWith(t, allowAllAuthorizer{})
	outside := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(f.root, "link")); err != nil {
		t.Fatal(err)
	}
	// 父段是符号链接:walkWrite 的 O_NOFOLLOW 拒绝,逃逸目标目录绝不建成。
	_, err := f.svc.Mkdir(context.Background(), "alice", testRootID, "link/sub")
	if err == nil {
		t.Fatal("Mkdir through a symlinked parent succeeded, want refusal")
	}
	if entries, rerr := os.ReadDir(outside); rerr != nil || len(entries) != 0 {
		t.Fatalf("escape target was touched: entries=%v err=%v", entries, rerr)
	}
}

func TestMkdirUnauthorizedRefusesBeforeAnyProbe(t *testing.T) {
	auth := &writeCallAuthorizer{deny: func(action, rootID, rel string) error {
		return errs.E(errs.CodePermissionDenied, "write-test: no write grant")
	}}
	f := writeFixtureWith(t, auth)
	_, err := f.svc.Mkdir(context.Background(), "alice", testRootID, "docs")
	if !errs.Is(err, errs.CodePermissionDenied) {
		t.Fatalf("Mkdir = %v, want PERMISSION_DENIED", err)
	}
	if f.existsRel("docs") {
		t.Fatal("unauthorized mkdir created the directory")
	}
	calls := auth.snapshot()
	if len(calls) != 1 || calls[0].action != "files.write" || calls[0].rel != "docs" {
		t.Fatalf("unexpected authorization calls: %+v", calls)
	}
}

func TestMkdirDurabilityUncertainIsNotSuccess(t *testing.T) {
	f := writeFixtureWith(t, allowAllAuthorizer{})
	realFsync := fsyncFdFn
	t.Cleanup(func() { fsyncFdFn = realFsync })
	fsyncFdFn = func(int) error { return errors.New("write-test: fsync lost") }
	_, err := f.svc.Mkdir(context.Background(), "alice", testRootID, "docs")
	if !errs.Is(err, errs.CodeOperationUncertain) {
		t.Fatalf("Mkdir = %v, want OPERATION_UNCERTAIN", err)
	}
	// 目录确实建成了(效果可见),但结局报未决——调用方重新观察,不盲重试。
	if !f.existsRel("docs") {
		t.Fatal("the directory should exist on disk (effect happened; only durability is unproven)")
	}
}

func TestCreateFileAtomicSemantics(t *testing.T) {
	f := writeFixtureWith(t, allowAllAuthorizer{})
	f.mkdirRel(t, "notes")
	res, err := f.svc.CreateFile(context.Background(), "alice", testRootID, "notes/todo.txt")
	if err != nil {
		t.Fatalf("CreateFile: %v", err)
	}
	if res.IsDir || res.Size != 0 || res.Path != "notes/todo.txt" {
		t.Fatalf("unexpected result: %+v", res)
	}
	if got := f.readRel(t, "notes/todo.txt"); got != "" {
		t.Fatalf("created file is not empty: %q", got)
	}
	// O_EXCL:已存在即拒绝,绝不截断既有内容。
	f.writeRel(t, "notes/todo.txt", "precious")
	_, err = f.svc.CreateFile(context.Background(), "alice", testRootID, "notes/todo.txt")
	if !errs.Is(err, errs.CodeAlreadyExists) {
		t.Fatalf("second CreateFile = %v, want ALREADY_EXISTS", err)
	}
	if got := f.readRel(t, "notes/todo.txt"); got != "precious" {
		t.Fatalf("existing content was disturbed: %q", got)
	}
	// 父目录缺失同样 typed 拒绝。
	if _, err := f.svc.CreateFile(context.Background(), "alice", testRootID, "nope/f.txt"); !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("CreateFile with missing parent = %v, want NOT_FOUND", err)
	}
}

func TestCreateFileUnauthorized(t *testing.T) {
	f := writeFixtureWith(t, refusingAuthorizer{})
	if _, err := f.svc.CreateFile(context.Background(), "alice", testRootID, "a.txt"); !errs.Is(err, errs.CodePermissionDenied) {
		t.Fatalf("CreateFile = %v, want PERMISSION_DENIED", err)
	}
	if f.existsRel("a.txt") {
		t.Fatal("unauthorized create left a file on disk")
	}
}

func TestRenameSameRootFileAndDirectory(t *testing.T) {
	f := writeFixtureWith(t, allowAllAuthorizer{})
	f.writeRel(t, "old.txt", "payload")
	f.mkdirRel(t, "olddir")
	f.writeRel(t, "olddir/inner.txt", "inner")
	res, err := f.svc.Rename(context.Background(), "alice", testRootID, "old.txt", "new.txt")
	if err != nil {
		t.Fatalf("Rename file: %v", err)
	}
	if res.Path != "new.txt" || res.SrcPath != "old.txt" || res.IsDir {
		t.Fatalf("unexpected rename result: %+v", res)
	}
	if f.existsRel("old.txt") || !f.existsRel("new.txt") {
		t.Fatal("file rename did not take effect")
	}
	if got := f.readRel(t, "new.txt"); got != "payload" {
		t.Fatalf("content moved with the wrong object: %q", got)
	}
	// 目录重命名(含内容)。
	res, err = f.svc.Rename(context.Background(), "alice", testRootID, "olddir", "newdir")
	if err != nil {
		t.Fatalf("Rename dir: %v", err)
	}
	if !res.IsDir || res.Path != "newdir" {
		t.Fatalf("unexpected dir rename result: %+v", res)
	}
	if !f.existsRel("newdir/inner.txt") || f.existsRel("olddir") {
		t.Fatal("directory rename did not carry the tree")
	}
	// 同根移位到另一目录。
	f.mkdirRel(t, "target")
	if _, err := f.svc.Rename(context.Background(), "alice", testRootID, "new.txt", "target/moved.txt"); err != nil {
		t.Fatalf("Rename into subdir: %v", err)
	}
	if !f.existsRel("target/moved.txt") {
		t.Fatal("relocation within the root did not take effect")
	}
}

func TestRenameRefusals(t *testing.T) {
	f := writeFixtureWith(t, allowAllAuthorizer{})
	f.writeRel(t, "src.txt", "a")
	f.writeRel(t, "occupied.txt", "b")
	cases := []struct {
		name, src, dst string
		wantCode       errs.Code
	}{
		{"destination occupied", "src.txt", "occupied.txt", errs.CodeAlreadyExists},
		{"source missing", "ghost.txt", "whatever.txt", errs.CodeNotFound},
		{"source equals destination", "src.txt", "src.txt", errs.CodeSchemaInvalid},
		{"destination parent missing", "src.txt", "nope/x.txt", errs.CodeNotFound},
		{"traversal destination", "src.txt", "../escape.txt", errs.CodeSchemaInvalid},
		{"staging destination", "src.txt", ".naslo-staging/x", errs.CodeSchemaInvalid},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := f.svc.Rename(context.Background(), "alice", testRootID, tc.src, tc.dst)
			if !errs.Is(err, tc.wantCode) {
				t.Fatalf("Rename(%q→%q) = %v, want %s", tc.src, tc.dst, err, tc.wantCode)
			}
		})
	}
	// 全部拒绝后现场未动。
	if !f.existsRel("src.txt") || f.readRel(t, "src.txt") != "a" {
		t.Fatal("the source was disturbed by a refused rename")
	}
	if f.existsRel("escape.txt") || f.existsRel(".naslo-staging") {
		t.Fatal("a refused rename escaped the tree")
	}
}

func TestRenameAuthorizationWordsPerLeg(t *testing.T) {
	auth := &writeCallAuthorizer{}
	f := writeFixtureWith(t, auth)
	f.writeRel(t, "a.txt", "x")
	if _, err := f.svc.Rename(context.Background(), "bob", testRootID, "a.txt", "b.txt"); err != nil {
		t.Fatalf("Rename: %v", err)
	}
	calls := auth.snapshot()
	if len(calls) != 2 {
		t.Fatalf("want 2 authorization legs, got %+v", calls)
	}
	if calls[0].action != "files.move" || calls[0].rel != "a.txt" || calls[0].principal != "bob" {
		t.Fatalf("source leg mis-authorized: %+v", calls[0])
	}
	if calls[1].action != "files.write" || calls[1].rel != "b.txt" {
		t.Fatalf("destination leg mis-authorized: %+v", calls[1])
	}
}

func TestRenameDestinationWriteUnauthorized(t *testing.T) {
	// 源腿放行、目标腿拒绝:重命名绝不发生(逐腿判权,不是"能读源就能写目标")。
	auth := &writeCallAuthorizer{deny: func(action, rootID, rel string) error {
		if action == "files.write" {
			return errs.E(errs.CodePermissionDenied, "write-test: destination not writable")
		}
		return nil
	}}
	f := writeFixtureWith(t, auth)
	f.writeRel(t, "a.txt", "x")
	if _, err := f.svc.Rename(context.Background(), "alice", testRootID, "a.txt", "b.txt"); !errs.Is(err, errs.CodePermissionDenied) {
		t.Fatalf("Rename = %v, want PERMISSION_DENIED", err)
	}
	if !f.existsRel("a.txt") || f.existsRel("b.txt") {
		t.Fatal("the rename happened despite the destination refusal")
	}
}

func TestDeleteFileAndObserve(t *testing.T) {
	f := writeFixtureWith(t, allowAllAuthorizer{})
	f.writeRel(t, "gone.txt", "bye")
	res, err := f.svc.Delete(context.Background(), "alice", testRootID, "gone.txt")
	if err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if res.Path != "gone.txt" || res.IsDir {
		t.Fatalf("unexpected result: %+v", res)
	}
	if f.existsRel("gone.txt") {
		t.Fatal("the file was not deleted")
	}
	// 已缺失的对象:typed NOT_FOUND,不冒充幂等成功。
	if _, err := f.svc.Delete(context.Background(), "alice", testRootID, "gone.txt"); !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("second Delete = %v, want NOT_FOUND", err)
	}
}

func TestDeleteUnlinksSymlinkNotTarget(t *testing.T) {
	f := writeFixtureWith(t, allowAllAuthorizer{})
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "keep.txt"), []byte("outside"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(outside, "keep.txt"), filepath.Join(f.root, "link")); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Delete(context.Background(), "alice", testRootID, "link"); err != nil {
		t.Fatalf("Delete symlink: %v", err)
	}
	if f.existsRel("link") {
		t.Fatal("the symlink was not removed")
	}
	if _, err := os.Lstat(filepath.Join(outside, "keep.txt")); err != nil {
		t.Fatalf("the symlink target outside the root was destroyed: %v", err)
	}
}

func TestDeleteDirectoryTree(t *testing.T) {
	f := writeFixtureWith(t, allowAllAuthorizer{})
	f.mkdirRel(t, "tree/a/b")
	f.writeRel(t, "tree/a/b/deep.txt", "deep")
	f.writeRel(t, "tree/top.txt", "top")
	f.writeRel(t, "sibling.txt", "keep")
	if _, err := f.svc.Delete(context.Background(), "alice", testRootID, "tree"); err != nil {
		t.Fatalf("Delete tree: %v", err)
	}
	if f.existsRel("tree") {
		t.Fatal("the directory tree was not removed")
	}
	// 计划外对象未被触碰。
	if !f.existsRel("sibling.txt") {
		t.Fatal("a sibling outside the deleted tree was removed")
	}
}

// TestDeleteDirectoryTreeDurabilityUncertainIsNotSuccess — 目录腿的持久性
// 证明(naslo-lfe2h):removeUnder 原语全程无 fsync,同步单删必须在树删后
// fsync 父目录;证明失败 = 效果已发生(树确实没了)而持久性未证 →
// OPERATION_UNCERTAIN,永不假装成功(文件头注契约;与 TestMkdirDurability
// UncertainIsNotSuccess、批删除 runDelete 的 fsyncDirRel 结算同一形态)。
// fsync 走 fsyncFdFn 缝注入,与生产同路径。
func TestDeleteDirectoryTreeDurabilityUncertainIsNotSuccess(t *testing.T) {
	f := writeFixtureWith(t, allowAllAuthorizer{})
	f.mkdirRel(t, "doomed/a")
	f.writeRel(t, "doomed/a/deep.txt", "deep")
	realFsync := fsyncFdFn
	t.Cleanup(func() { fsyncFdFn = realFsync })
	fsyncFdFn = func(int) error { return errors.New("write-test: fsync lost") }
	_, err := f.svc.Delete(context.Background(), "alice", testRootID, "doomed")
	if !errs.Is(err, errs.CodeOperationUncertain) {
		t.Fatalf("Delete tree = %v, want OPERATION_UNCERTAIN", err)
	}
	// 树确实删掉了(效果可见),只是持久性未证——调用方重新观察,不盲重试。
	if f.existsRel("doomed") {
		t.Fatal("the tree should be gone from disk (effect happened; only durability is unproven)")
	}
}

// TestDeleteDirectoryTreeParentFsyncRunsThroughSeam — 成功腿的绑定轴
// (naslo-4lr 同姿势):目录腿的持久性 fsync 必须经 fsyncFdFn 落在被钉扎
// 的父目录对象上(顶层删除 = 根自身),绕缝的直接 unix.Fsync 不可注入、
// 不可观测,seam 无记录即红。
func TestDeleteDirectoryTreeParentFsyncRunsThroughSeam(t *testing.T) {
	f := writeFixtureWith(t, allowAllAuthorizer{})
	f.mkdirRel(t, "tree/a")
	f.writeRel(t, "tree/a/deep.txt", "deep")
	rec := recordSeamFsyncs(t)
	if _, err := f.svc.Delete(context.Background(), "alice", testRootID, "tree"); err != nil {
		t.Fatalf("Delete tree: %v", err)
	}
	if f.existsRel("tree") {
		t.Fatal("the directory tree was not removed")
	}
	rec.require(t, "Delete tree parent", filepath.Dir(filepath.Join(f.root, "tree")))
}

func TestDeleteUnauthorized(t *testing.T) {
	f := writeFixtureWith(t, refusingAuthorizer{})
	f.writeRel(t, "keep.txt", "x")
	if _, err := f.svc.Delete(context.Background(), "alice", testRootID, "keep.txt"); !errs.Is(err, errs.CodePermissionDenied) {
		t.Fatalf("Delete = %v, want PERMISSION_DENIED", err)
	}
	if !f.existsRel("keep.txt") {
		t.Fatal("unauthorized delete removed the object")
	}
}

func TestWriteVerbsRejectReservedNamespaces(t *testing.T) {
	f := writeFixtureWith(t, allowAllAuthorizer{})
	reserved := []string{".naslo-staging/x", ".naslo-trash/y", ".zfs/snapshot/z", "snapshot/a"}
	for _, rel := range reserved {
		if _, err := f.svc.Mkdir(context.Background(), "alice", testRootID, rel); !errs.Is(err, errs.CodeSchemaInvalid) {
			t.Fatalf("Mkdir(%q) = %v, want SCHEMA_INVALID", rel, err)
		}
		if _, err := f.svc.Delete(context.Background(), "alice", testRootID, rel); !errs.Is(err, errs.CodeSchemaInvalid) {
			t.Fatalf("Delete(%q) = %v, want SCHEMA_INVALID", rel, err)
		}
		if _, err := f.svc.Rename(context.Background(), "alice", testRootID, "a", rel); !errs.Is(err, errs.CodeSchemaInvalid) {
			t.Fatalf("Rename dst(%q) = %v, want SCHEMA_INVALID", rel, err)
		}
	}
}

func TestWriteVerbsRejectUnaddressableRoot(t *testing.T) {
	f := writeFixtureWith(t, allowAllAuthorizer{})
	_, err := f.svc.Mkdir(context.Background(), "alice", "spc-nope", "docs")
	if !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("Mkdir on an unbound root = %v, want NOT_FOUND", err)
	}
}

func TestBatchDeleteDirectorySource(t *testing.T) {
	// 批 files.delete 对目录源走有界 deepest-first 删除(naslo-tijz 增量):
	// 多选删除目录与删除文件同一动词、同一 DANGEROUS 确认门。
	svc, runner, f := acceptFixture(t)
	if err := runner.Start(t.Context()); err != nil {
		t.Fatalf("runner start: %v", err)
	}
	defer runner.Stop(t.Context())
	f.mkdirRel(t, "tree/sub")
	f.writeRel(t, "tree/sub/x.txt", "x")
	f.writeRel(t, "tree/y.txt", "y")
	f.writeRel(t, "keep.txt", "keep")
	op, err := svc.Submit(context.Background(), BatchRequest{
		Kind: KindDelete, Principal: "alice", RootID: testRootID,
		Items: []Item{{Src: "tree"}, {Src: "keep.txt"}},
	})
	if err != nil {
		t.Fatalf("Submit: %v", err)
	}
	if op.Danger != "DANGEROUS" {
		t.Fatalf("delete batch danger = %q, want DANGEROUS", op.Danger)
	}
	if _, err := runner.Confirm(context.Background(), op.ID); err != nil {
		t.Fatalf("Confirm: %v", err)
	}
	res := waitTerminal(t, runner, op.ID)
	if res.Done != 2 || res.Failed != 0 || res.Unresolved != 0 {
		t.Fatalf("batch result = %+v, want 2 done", res)
	}
	if f.existsRel("tree") || f.existsRel("keep.txt") {
		t.Fatal("the batch delete did not take effect")
	}
}

// acceptTreeFixture  adds a second root (cross-root copy/move legs on one
// device — the nested-space shape the executor keys on: distinct root paths).
func acceptTreeFixture(t *testing.T) (*Service, *operation.Runner, *filesFixture, string) {
	t.Helper()
	db := testutil.OpenControlClone(t)
	root := t.TempDir()
	other := t.TempDir()
	svc, err := NewService(db, Config{
		Roots:       mapRootResolver{testRootID: root, "spc-other": other},
		YieldWindow: DefaultYieldWindow, Authorizer: allowAllAuthorizer{}, Auditor: txAuditEmitter{},
	})
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	r := operation.NewRunner(db, nil)
	if err := svc.RegisterKinds(r); err != nil {
		t.Fatalf("RegisterKinds: %v", err)
	}
	if err := r.Start(t.Context()); err != nil {
		t.Fatalf("runner start: %v", err)
	}
	t.Cleanup(func() { r.Stop(t.Context()) })
	f := &filesFixture{t: t, svc: svc, root: root, staging: filepath.Join(root, stagingNamespace)}
	f.mkdirRel(t, "out")
	return svc, r, f, other
}

func writeUnder(t *testing.T, base, rel, content string) {
	t.Helper()
	p := filepath.Join(base, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func readUnder(t *testing.T, base, rel string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(base, filepath.FromSlash(rel)))
	if err != nil {
		t.Fatalf("read %s under base: %v", rel, err)
	}
	return string(b)
}

func existsUnder(base, rel string) bool {
	_, err := os.Lstat(filepath.Join(base, filepath.FromSlash(rel)))
	return err == nil
}

// seedTree 构造一棵含嵌套目录、空目录与多文件的源树。
func seedTree(t *testing.T, f *filesFixture) {
	f.mkdirRel(t, "tree/a/b")
	f.mkdirRel(t, "tree/empty")
	f.writeRel(t, "tree/top.txt", "top")
	f.writeRel(t, "tree/a/mid.bin", "middle")
	f.writeRel(t, "tree/a/b/deep.txt", "deep")
}

func TestCrossRootCopyDirectoryTree(t *testing.T) {
	svc, r, f, other := acceptTreeFixture(t)
	seedTree(t, f)
	op, err := svc.Submit(context.Background(), BatchRequest{
		Kind: KindCopy, Principal: "alice", RootID: testRootID, DstRootID: "spc-other",
		Items: []Item{{Src: "tree", Dst: "newtree"}},
	})
	if err != nil {
		t.Fatalf("Submit: %v", err)
	}
	res := waitTerminal(t, r, op.ID)
	if res.Done != 1 || res.Failed != 0 || res.Unresolved != 0 {
		t.Fatalf("tree copy result = %+v, want 1 done", res)
	}
	// 目标根出现完整镜像(含空目录),源树原样保留。
	for _, rel := range []string{"newtree/top.txt", "newtree/a/mid.bin", "newtree/a/b/deep.txt"} {
		if !existsUnder(other, rel) {
			t.Fatalf("copied tree member missing: %s", rel)
		}
	}
	if got := readUnder(t, other, "newtree/a/b/deep.txt"); got != "deep" {
		t.Fatalf("copied content = %q, want deep", got)
	}
	if !existsUnder(other, "newtree/empty") {
		t.Fatal("the empty directory was not preserved by the tree copy")
	}
	for _, rel := range []string{"tree/top.txt", "tree/a/mid.bin", "tree/a/b/deep.txt", "tree/empty"} {
		if !f.existsRel(rel) {
			t.Fatalf("copy disturbed the source tree: %s", rel)
		}
	}
}

func TestCrossRootMoveDirectoryTree(t *testing.T) {
	svc, r, f, other := acceptTreeFixture(t)
	seedTree(t, f)
	op, err := svc.Submit(context.Background(), BatchRequest{
		Kind: KindMove, Principal: "alice", RootID: testRootID, DstRootID: "spc-other",
		Items: []Item{{Src: "tree", Dst: "newtree"}},
	})
	if err != nil {
		t.Fatalf("Submit: %v", err)
	}
	res := waitTerminal(t, r, op.ID)
	if res.Done != 1 || res.Failed != 0 || res.Unresolved != 0 {
		t.Fatalf("tree move result = %+v, want 1 done", res)
	}
	// 目标根完整镜像;源树在内容重证一致后整树删除。
	if got := readUnder(t, other, "newtree/top.txt"); got != "top" {
		t.Fatalf("moved content = %q, want top", got)
	}
	if !existsUnder(other, "newtree/a/b/deep.txt") || !existsUnder(other, "newtree/empty") {
		t.Fatal("the moved tree is incomplete at the destination")
	}
	if f.existsRel("tree") {
		t.Fatal("the source tree survived a completed cross-root move")
	}
}

func TestSameRootMoveDirectory(t *testing.T) {
	svc, r, f, _ := acceptTreeFixture(t)
	seedTree(t, f)
	op, err := svc.Submit(context.Background(), BatchRequest{
		Kind: KindMove, Principal: "alice", RootID: testRootID, DstRootID: testRootID,
		Items: []Item{{Src: "tree", Dst: "moved"}},
	})
	if err != nil {
		t.Fatalf("Submit: %v", err)
	}
	res := waitTerminal(t, r, op.ID)
	if res.Done != 1 || res.Failed != 0 {
		t.Fatalf("same-root tree move result = %+v, want 1 done", res)
	}
	if !f.existsRel("moved/a/b/deep.txt") || f.existsRel("tree") {
		t.Fatal("the same-root tree rename did not carry the tree atomically")
	}
}

func TestCopyTreeRefusesSymlinkMember(t *testing.T) {
	svc, _, f, _ := acceptTreeFixture(t)
	seedTree(t, f)
	if err := os.Symlink("/etc/hostname", filepath.Join(f.root, "tree", "link")); err != nil {
		t.Fatal(err)
	}
	_, err := svc.Submit(context.Background(), BatchRequest{
		Kind: KindCopy, Principal: "alice", RootID: testRootID, DstRootID: "spc-other",
		Items: []Item{{Src: "tree", Dst: "newtree"}},
	})
	if !errs.Is(err, errs.CodeUnsupported) {
		t.Fatalf("Submit with a symlinked tree member = %v, want UNSUPPORTED", err)
	}
}

func TestCopyTreeTargetOccupied(t *testing.T) {
	svc, r, f, other := acceptTreeFixture(t)
	seedTree(t, f)
	writeUnder(t, other, "newtree/incumbent.txt", "mine")
	op, err := svc.Submit(context.Background(), BatchRequest{
		Kind: KindCopy, Principal: "alice", RootID: testRootID, DstRootID: "spc-other",
		Items: []Item{{Src: "tree", Dst: "newtree"}},
	})
	if err != nil {
		t.Fatalf("Submit: %v", err)
	}
	res := waitTerminal(t, r, op.ID)
	if res.Failed != 1 || res.Done != 0 {
		t.Fatalf("occupied tree copy result = %+v, want 1 failed", res)
	}
	if res.FailedItems[0].Code != CodeTargetOccupied {
		t.Fatalf("failure code = %q, want %s", res.FailedItems[0].Code, CodeTargetOccupied)
	}
	if got := readUnder(t, other, "newtree/incumbent.txt"); got != "mine" {
		t.Fatalf("the incumbent object was disturbed: %q", got)
	}
}

func TestCrossRootMoveFileFirstPassCompletes(t *testing.T) {
	// 回归(naslo-tijz):首趟跨根移动在一趟内走完 PENDING→STAGED→
	// publish→DELETE_PENDING→条件删源,删源腿的内容重核必须读到刚落账的
	// 暂存 digest(修复前内存记录不同步,首趟必然误判 UNRESOLVED)。
	svc, r, f, other := acceptTreeFixture(t)
	f.writeRel(t, "work/x.bin", "cross-root-file-move")
	if err := os.MkdirAll(filepath.Join(other, "out"), 0o755); err != nil {
		t.Fatal(err)
	}
	op, err := svc.Submit(context.Background(), BatchRequest{
		Kind: KindMove, Principal: "alice", RootID: testRootID, DstRootID: "spc-other",
		Items: []Item{{Src: "work/x.bin", Dst: "out/x.bin"}},
	})
	if err != nil {
		t.Fatalf("Submit: %v", err)
	}
	res := waitTerminal(t, r, op.ID)
	if res.Done != 1 || res.Failed != 0 || res.Unresolved != 0 {
		t.Fatalf("cross-root file move result = %+v, want 1 done", res)
	}
	if f.existsRel("work/x.bin") {
		t.Fatal("the source survived a completed cross-root move")
	}
	if got := readUnder(t, other, "out/x.bin"); got != "cross-root-file-move" {
		t.Fatalf("moved content = %q", got)
	}
}

// 真机实证(naslo-kcwy 轮):zfs 池根为 root 属主时,池根下 mkdir 的
// mkdirat 以 EACCES 落定——必须映射 typed PERMISSION_DENIED 逐字
// (头注「权限 → 逐字透传」),而不是裸包装进 500 内部错误。
// EACCES 腿的前提是「内核对当前调用方真的拒」(naslo-6tbiy):特权身份
// (容器/CI root 的 CAP_DAC_OVERRIDE)覆盖 DAC,在 0555 父目录里 mkdir
// 照样成功,拒绝前提在该环境不可复现——前提探针按 faccess 包 euid 先例
// 显式 skip 带观测结局,不静默放行;探针命中 ProvenNo 的环境(开发机)
// typed 断言原样保留。
func TestMkdirPermissionDeniedIsTypedNotInternal(t *testing.T) {
	f := writeFixtureWith(t, allowAllAuthorizer{})
	ro := filepath.Join(f.root, "ro")
	if err := os.Mkdir(ro, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(ro, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(ro, 0o755) })

	if v, _ := faccess.Access(ro, faccess.ModeWrite); v != faccess.ProvenNo {
		t.Skipf("kernel DAC denial not producible for this caller (0555-parent write ask = %s; privileged caller overrides DAC, same euid gate as the faccess package precedent): the EACCES leg is skipped, not silently passed", v)
	}

	_, err := f.svc.Mkdir(context.Background(), "alice", testRootID, "ro/child")
	if err == nil {
		t.Fatal("Mkdir in a read-only parent succeeded, want typed refusal")
	}
	if !errs.Is(err, errs.CodePermissionDenied) {
		t.Fatalf("Mkdir = %v, want code %s", err, errs.CodePermissionDenied)
	}
}

// TestStageTreeMemberOccupiedIsRefusedNeverTruncated(naslo-exke3):staging
// 命名空间是 SMB 可写段——清场与逐文件创建之间被植入的目标名是外来
// 占名者,O_EXCL 创建 typed 拒绝(TARGET_OCCUPIED),绝不截断覆盖。
func TestStageTreeMemberOccupiedIsRefusedNeverTruncated(t *testing.T) {
	srcDir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(srcDir, "tree"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(srcDir, "tree", "member.txt"), []byte("real member"), 0o644); err != nil {
		t.Fatal(err)
	}
	src, err := OpenRoot(srcDir)
	if err != nil {
		t.Fatal(err)
	}
	defer src.Close()
	stagingDir := t.TempDir()
	staging, err := OpenRoot(stagingDir)
	if err != nil {
		t.Fatal(err)
	}
	defer staging.Close()
	stagedRel := "fbatch-x/tree-0/member.txt"
	if err := staging.mkdirAllWrite([]string{"fbatch-x", "tree-0"}, 0o700); err != nil {
		t.Fatal(err)
	}
	// 占名者先到(清场后的植入形状):外来内容不是本批的暂存副本。
	foreign := filepath.Join(stagingDir, stagedRel)
	if err := os.WriteFile(foreign, []byte("foreign material"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err = stageTreeFile(src, "tree", "member.txt", staging, stagedRel)
	if !errs.Is(err, CodeTargetOccupied) {
		t.Fatalf("occupied staged member err = %v, want TARGET_OCCUPIED", err)
	}
	b, rerr := os.ReadFile(foreign)
	if rerr != nil || string(b) != "foreign material" {
		t.Fatalf("the foreign object must survive verbatim, got %q (%v)", b, rerr)
	}
}

// TestBatchMoveAuthorizationWordsPerLeg 钉 naslo-ioh00:批 move 的目标腿
// 授权词与受理门(Submit KindMove)及 Rename 一致——源腿 files.move、目标
// 腿 files.write。修复前执行腿目标用 files.move,与受理门(以及 Rename、
// stageVerifiedPublish 恢复腿)不一致,未来按词区分的授权器会得到受理
// 通过/执行拒绝的分歧。
func TestBatchMoveAuthorizationWordsPerLeg(t *testing.T) {
	auth := &writeCallAuthorizer{}
	db := testutil.OpenControlClone(t)
	root := t.TempDir()
	svc, err := NewService(db, Config{Roots: mapRootResolver{testRootID: root}, YieldWindow: DefaultYieldWindow, Authorizer: auth, Auditor: txAuditEmitter{}})
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	r := operation.NewRunner(db, nil)
	if err := svc.RegisterKinds(r); err != nil {
		t.Fatalf("RegisterKinds: %v", err)
	}
	if err := r.Start(t.Context()); err != nil {
		t.Fatalf("runner start: %v", err)
	}
	defer r.Stop(t.Context())
	f := &filesFixture{t: t, svc: svc, root: root, staging: filepath.Join(root, stagingNamespace)}
	f.mkdirRel(t, "out")
	f.writeRel(t, "a.txt", "x")

	op, err := svc.Submit(t.Context(), BatchRequest{
		RootID: testRootID, DstRootID: testRootID, Kind: KindMove, Principal: "bob",
		Items: []Item{{Src: "a.txt", Dst: "out/a.txt"}},
	})
	if err != nil {
		t.Fatalf("submit move: %v", err)
	}
	res := waitTerminal(t, r, op.ID)
	if res.Done != 1 || res.Failed != 0 {
		t.Fatalf("move result = %+v, want 1 done", res)
	}
	calls := auth.snapshot()
	var srcLeg, dstLeg *writeAuthCall
	for i := range calls {
		switch {
		case calls[i].action == "files.move" && calls[i].rel == "a.txt" && srcLeg == nil:
			srcLeg = &calls[i]
		case calls[i].rel == "out/a.txt" && dstLeg == nil:
			dstLeg = &calls[i]
		}
	}
	if srcLeg == nil || dstLeg == nil {
		t.Fatalf("authorization legs missing: %+v", calls)
	}
	if dstLeg.action != "files.write" {
		t.Fatalf("destination leg action = %q, want files.write (accept-gate and Rename word)", dstLeg.action)
	}
	if srcLeg.principal != "bob" || dstLeg.principal != "bob" {
		t.Fatalf("legs mis-attributed: %+v %+v", srcLeg, dstLeg)
	}
}
