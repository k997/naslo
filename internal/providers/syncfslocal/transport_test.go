//go:build linux

package syncfslocal

// transport_test.go — naslo-bfvli A 半的钉测:每个方法的 happy path 与
// typed 拒绝路径,以及围栏正确性(漂移/占用/缺席必须零写入、目标字节
// 原样保留)。全部用真实临时目录与真实控制库(完整迁移链),不掺假。

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"naslo/internal/domain/storage"
	domainsync "naslo/internal/domain/sync"
	"naslo/internal/errs"
	"naslo/internal/sqlite"
)

// fixture 是一套 ready-to-use 端点世界:控制库 + 源/目的两个已登记空间。
type fixture struct {
	t      *testing.T
	db     *sqlite.DB
	tr     *Transport
	src    domainsync.EndpointSelector
	dst    domainsync.EndpointSelector
	srcDir string
	dstDir string
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	db, err := sqlite.Open(sqlite.Config{
		Path:      filepath.Join(t.TempDir(), "control.db"),
		Bootstrap: true,
	})
	if err != nil {
		t.Fatalf("open control db: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return &fixture{t: t, db: db, tr: New(db)}
}

// boundRoot 登记一个宿主目录为已纳管空间并返回 selector。
func (f *fixture) boundRoot(name, dir string) domainsync.EndpointSelector {
	f.t.Helper()
	ctx := context.Background()
	space, err := storage.CreateSpace(ctx, f.db, storage.SpaceSpec{Name: name})
	if err != nil {
		f.t.Fatalf("create space %q: %v", name, err)
	}
	if _, err := storage.AdoptSpace(ctx, f.db, space.UID, space.EntityVersion, storage.BindingSpec{
		Provider: "fslocal", FsUUID: "dir:1:2", Path: dir,
	}); err != nil {
		f.t.Fatalf("adopt %q: %v", name, err)
	}
	return domainsync.EndpointSelector{StorageUID: space.UID}
}

// readWindow 把窗口消费完并返回字节。
func readWindow(t *testing.T, w domainsync.SourceContent) []byte {
	t.Helper()
	defer func() { _ = w.Content.(io.Closer).Close() }()
	b, err := io.ReadAll(w.Content)
	if err != nil {
		t.Fatalf("consume source window: %v", err)
	}
	return b
}

// ---------------------------------------------------------------------------
// 端点解析
// ---------------------------------------------------------------------------

func TestResolveRootDistinguishesUnboundFromUnaddressable(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	dir := t.TempDir()

	bound := f.boundRoot("bound", dir)
	root, ok, err := ResolveRoot(ctx, f.db, bound.StorageUID)
	if err != nil || !ok || root != dir {
		t.Fatalf("ResolveRoot(bound) = (%q, %v, %v), want (%q, true, nil)", root, ok, err, dir)
	}

	// 无绑定行 = 不是本机端点(分支判定事实,不是错误)。
	unbound, err := storage.CreateSpace(ctx, f.db, storage.SpaceSpec{Name: "unbound"})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok, err := ResolveRoot(ctx, f.db, unbound.UID); err != nil || ok {
		t.Fatalf("ResolveRoot(unbound) = (_, %v, %v), want (false, nil)", ok, err)
	}

	// 绑定存在但路径为空 = 不可寻址,typed NOT_FOUND(与 restoreRootResolver
	// 同词形),绝不回落成「不是本机端点」。
	empty, err := storage.CreateSpace(ctx, f.db, storage.SpaceSpec{Name: "empty-path"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := storage.AdoptSpace(ctx, f.db, empty.UID, empty.EntityVersion, storage.BindingSpec{
		Provider: "fslocal", FsUUID: "dir:9:9",
	}); err != nil {
		t.Fatal(err)
	}
	_, ok, err = ResolveRoot(ctx, f.db, empty.UID)
	if ok || !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("ResolveRoot(empty path) = (_, %v, %v), want typed NOT_FOUND", ok, err)
	}

	// 没有控制库 = 装配错误,绝不当作「没有本机端点」。
	if _, _, err := ResolveRoot(ctx, nil, bound.StorageUID); !errs.Is(err, errs.CodeInternal) {
		t.Fatalf("ResolveRoot(nil db) err = %v, want INTERNAL", err)
	}
}

// ---------------------------------------------------------------------------
// 身份
// ---------------------------------------------------------------------------

func TestIdentityStableAndDriftsWhenScopeDirectoryIsReplaced(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	root := t.TempDir()
	f.src = f.boundRoot("src", root)
	sub := filepath.Join(root, "sub")
	if err := os.Mkdir(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	ep := domainsync.EndpointSelector{StorageUID: f.src.StorageUID, Scope: "sub"}

	first, err := f.tr.Identity(ctx, ep)
	if err != nil {
		t.Fatalf("identity: %v", err)
	}
	second, err := f.tr.Identity(ctx, ep)
	if err != nil {
		t.Fatalf("identity (repeat): %v", err)
	}
	if first.IdentityDigest == "" || first.IdentityDigest != second.IdentityDigest {
		t.Fatalf("identity is not stable: %q vs %q", first.IdentityDigest, second.IdentityDigest)
	}
	if first.StorageUID != ep.StorageUID || first.Incarnation != 1 {
		t.Fatalf("identity shape = %+v", first)
	}

	// 同路径整体替换(换 inode)= 身份漂移。
	if err := os.RemoveAll(sub); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	third, err := f.tr.Identity(ctx, ep)
	if err != nil {
		t.Fatalf("identity (replaced): %v", err)
	}
	if third.IdentityDigest == first.IdentityDigest {
		t.Fatal("replacing the scope directory must change the identity digest")
	}
}

// boundRootID 在 fixture 上登记并记住 selector(上面的测试需要同一 uid
// 二次寻址)。
// ---------------------------------------------------------------------------
// 枚举
// ---------------------------------------------------------------------------

func TestScanEnumeratesRegularFilesAndSkipsSymlinksAndStaging(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	root := t.TempDir()
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "secret.txt"), []byte("outside"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "deep", "nested"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "a.txt"), []byte("alpha"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "deep", "nested", "b.txt"), []byte("bravo"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(outside, "secret.txt"), filepath.Join(root, "link.txt")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(root, "linkdir")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, tempPrefix+"stg-orphan"), []byte("staging"), 0o600); err != nil {
		t.Fatal(err)
	}
	f.srcDir = root
	f.src = f.boundRoot("scan-src", root)

	scan, err := f.tr.Scan(ctx, f.src)
	if err != nil {
		t.Fatalf("scan: %v", err)
	}
	if !scan.Complete {
		t.Fatal("scan must be complete for a readable tree")
	}
	if scan.ScanID == "" {
		t.Fatal("scan carries no scan id")
	}
	got := map[string]domainsync.FileEntry{}
	for _, e := range scan.Entries {
		got[e.Rel] = e
	}
	if len(got) != 2 {
		t.Fatalf("scan entries = %v, want exactly a.txt and deep/nested/b.txt (symlinks and staging are not content)", got)
	}
	for rel, want := range map[string]string{"a.txt": "alpha", "deep/nested/b.txt": "bravo"} {
		entry, ok := got[rel]
		if !ok {
			t.Fatalf("scan missed %q: %v", rel, got)
		}
		if entry.Digest != sha256Hex(want) || entry.Version != "sha256:"+sha256Hex(want) || entry.Size != int64(len(want)) {
			t.Fatalf("entry %q = %+v, want content-level version/digest of %q", rel, entry, want)
		}
	}
}

func TestScanBudgetOverrunReportsIncompleteAndKeepsProvenEntries(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	root := t.TempDir()
	for _, name := range []string{"a.txt", "b.txt", "c.txt"} {
		if err := os.WriteFile(filepath.Join(root, name), []byte(name), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	f.src = f.boundRoot("budget-src", root)
	f.tr.maxScanEntries = 2

	scan, err := f.tr.Scan(ctx, f.src)
	if err != nil {
		t.Fatalf("scan: %v", err)
	}
	if scan.Complete {
		t.Fatal("budget overrun must report Complete=false (a partial tree is never a deletion basis)")
	}
	if len(scan.Entries) > 2 {
		t.Fatalf("budget overrun returned %d entries, want at most the budget (2)", len(scan.Entries))
	}
}

// ---------------------------------------------------------------------------
// 路径词法(scope/rel 逐段校验)
// ---------------------------------------------------------------------------

func TestAddressingRejectsEscapesAndStagingNames(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "a.txt"), []byte("alpha"), 0o600); err != nil {
		t.Fatal(err)
	}
	f.src = f.boundRoot("lex-src", root)

	badRels := []string{
		"..",
		"../a.txt",
		"deep/../../a.txt",
		"a\x00.txt",
		"/absolute.txt",
		"trailing/",
		tempPrefix + "stg-x",
		strings.Repeat("x", 256),
	}
	for _, rel := range badRels {
		if _, err := f.tr.Read(ctx, f.src, rel); !errs.Is(err, errs.CodeSchemaInvalid) {
			t.Errorf("Read(%q) err = %v, want typed SCHEMA_INVALID", rel, err)
		}
	}
	// scope 逃逸同样拒绝。
	escape := domainsync.EndpointSelector{StorageUID: f.src.StorageUID, Scope: ".."}
	if _, err := f.tr.Scan(ctx, escape); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Errorf("Scan(scope=..) err = %v, want typed SCHEMA_INVALID", err)
	}
}

func TestAddressingSymlinkIsNeverFollowed(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	root := t.TempDir()
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "secret.txt"), []byte("outside"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(outside, "secret.txt"), filepath.Join(root, "link.txt")); err != nil {
		t.Fatal(err)
	}
	f.src = f.boundRoot("link-src", root)

	if _, err := f.tr.Read(ctx, f.src, "link.txt"); !errs.Is(err, errs.CodeUnsupported) {
		t.Fatalf("Read(symlink) err = %v, want typed UNSUPPORTED (symlinks are never mapped content)", err)
	}
	if _, err := f.tr.Verify(ctx, f.src, "link.txt"); !errs.Is(err, errs.CodeUnsupported) {
		t.Fatalf("Verify(symlink) err = %v, want typed UNSUPPORTED", err)
	}
	// 中间段符号链接同样拒绝(逐段 O_NOFOLLOW)。
	linkDir := filepath.Join(root, "linkdir")
	if err := os.Symlink(outside, linkDir); err != nil {
		t.Fatal(err)
	}
	if _, err := f.tr.Read(ctx, f.src, "linkdir/secret.txt"); !errs.Is(err, errs.CodeUnsupported) {
		t.Fatalf("Read(through symlink dir) err = %v, want typed UNSUPPORTED", err)
	}
}

// TestMethodsOnUnboundStorageAreTypedNotFound:方法的端点解析直接收 uid
// ——未登记空间(非本机端点)一律 typed NOT_FOUND,绝不当空树。
func TestMethodsOnUnboundStorageAreTypedNotFound(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	unbound := domainsync.EndpointSelector{StorageUID: "spc-unknown"}
	for name, call := range map[string]func() error{
		"Scan": func() error {
			_, err := f.tr.Scan(ctx, unbound)
			return err
		},
		"Identity": func() error {
			_, err := f.tr.Identity(ctx, unbound)
			return err
		},
		"Read": func() error {
			_, err := f.tr.Read(ctx, unbound, "a.txt")
			return err
		},
		"Verify": func() error {
			_, err := f.tr.Verify(ctx, unbound, "a.txt")
			return err
		},
		"ProbeCapabilities": func() error {
			_, err := f.tr.ProbeCapabilities(ctx, unbound)
			return err
		},
	} {
		if err := call(); !errs.Is(err, errs.CodeNotFound) {
			t.Errorf("%s(unbound uid) err = %v, want typed NOT_FOUND", name, err)
		}
	}
}

// TestScopeDirectoryAbsentIsTypedNotAddressable:绑定可寻址但 scope 目录
// 不在场——同样的 typed NOT_FOUND(该端点当前不可观察),不是空树。
func TestScopeDirectoryAbsentIsTypedNotAddressable(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	root := t.TempDir()
	f.src = f.boundRoot("scope-absent", root)
	ep := domainsync.EndpointSelector{StorageUID: f.src.StorageUID, Scope: "missing"}
	if _, err := f.tr.Scan(ctx, ep); !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("Scan(absent scope) err = %v, want typed NOT_FOUND", err)
	}
}

// ---------------------------------------------------------------------------
// 读窗口
// ---------------------------------------------------------------------------

func TestReadWindowCarriesContentLevelVersionAndStableBytes(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "a.txt"), []byte("alpha"), 0o600); err != nil {
		t.Fatal(err)
	}
	f.src = f.boundRoot("read-src", root)

	scan, err := f.tr.Scan(ctx, f.src)
	if err != nil || len(scan.Entries) != 1 {
		t.Fatalf("scan = %+v, %v", scan, err)
	}
	window, err := f.tr.Read(ctx, f.src, "a.txt")
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if window.Digest != sha256Hex("alpha") || window.Version != "sha256:"+sha256Hex("alpha") || window.Size != 5 {
		t.Fatalf("window pins = %+v, want content digest of alpha", window)
	}
	if window.Digest != scan.Entries[0].Digest || window.Version != scan.Entries[0].Version {
		t.Fatalf("Read version %q must match Scan version %q", window.Version, scan.Entries[0].Version)
	}
	if got := string(readWindow(t, window)); got != "alpha" {
		t.Fatalf("window bytes = %q, want alpha", got)
	}
}

func TestReadWindowRefusesBytesThatChangedAfterPinning(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	root := t.TempDir()
	path := filepath.Join(root, "a.txt")
	if err := os.WriteFile(path, []byte("alpha"), 0o600); err != nil {
		t.Fatal(err)
	}
	f.src = f.boundRoot("unstable-src", root)

	window, err := f.tr.Read(ctx, f.src, "a.txt")
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	defer func() { _ = window.Content.(io.Closer).Close() }()
	// 窗口钉扎之后原地改写同一 inode(同尺寸,不同字节):窗口消费期
	// 重算摘要,必须在 EOF 处 typed SOURCE_UNSTABLE,绝不把新字节当成
	// 钉扎版本的内容交付。
	if err := os.WriteFile(path, []byte("bravo"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err = io.ReadAll(window.Content)
	if !errors.Is(err, domainsync.ErrSourceUnstable) {
		t.Fatalf("consume drifted window err = %v, want ErrSourceUnstable", err)
	}
}

func TestReadMissingSourceIsTypedAbsent(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	f.src = f.boundRoot("absent-src", t.TempDir())
	if _, err := f.tr.Read(ctx, f.src, "missing.txt"); !errors.Is(err, domainsync.ErrSourceAbsent) {
		t.Fatalf("Read(missing) err = %v, want ErrSourceAbsent", err)
	}
}

// ---------------------------------------------------------------------------
// 写面围栏
// ---------------------------------------------------------------------------

func TestWriteNoReplaceCreatesAndRefusesOccupiedWithoutTouchingBytes(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	srcDir := t.TempDir()
	dstDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(srcDir, "a.txt"), []byte("alpha"), 0o600); err != nil {
		t.Fatal(err)
	}
	f.src = f.boundRoot("wnr-src", srcDir)
	f.dst = f.boundRoot("wnr-dst", dstDir)

	window, err := f.tr.Read(ctx, f.src, "a.txt")
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	result, err := f.tr.WriteNoReplace(ctx, f.dst, "nested/dir/a.txt", window)
	if err != nil {
		t.Fatalf("WriteNoReplace: %v", err)
	}
	if result.Digest != sha256Hex("alpha") || result.Version != "sha256:"+sha256Hex("alpha") {
		t.Fatalf("write result = %+v, want the copied bytes' identity", result)
	}
	got, err := os.ReadFile(filepath.Join(dstDir, "nested", "dir", "a.txt"))
	if err != nil || string(got) != "alpha" {
		t.Fatalf("destination bytes = %q, %v", got, err)
	}

	// 已存在目标:typed ErrDestinationOccupied,目标字节原样保留,且不留下
	// 暂存物。
	occupant := filepath.Join(dstDir, "occupied.txt")
	if err := os.WriteFile(occupant, []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}
	srcWindow, err := f.tr.Read(ctx, f.src, "a.txt")
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if _, err := f.tr.WriteNoReplace(ctx, f.dst, "occupied.txt", srcWindow); !errors.Is(err, domainsync.ErrDestinationOccupied) {
		t.Fatalf("WriteNoReplace(occupied) err = %v, want ErrDestinationOccupied", err)
	}
	if got, err := os.ReadFile(occupant); err != nil || string(got) != "keep" {
		t.Fatalf("occupied target bytes = %q, %v; the no-replace create must never overwrite", got, err)
	}
	assertNoStagingLeftovers(t, dstDir)
}

func TestWriteConditionalReplaceDriftIsZeroWrite(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	srcDir := t.TempDir()
	dstDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(srcDir, "a.txt"), []byte("new-alpha"), 0o600); err != nil {
		t.Fatal(err)
	}
	f.src = f.boundRoot("wcr-src", srcDir)
	f.dst = f.boundRoot("wcr-dst", dstDir)

	target := filepath.Join(dstDir, "a.txt")
	if err := os.WriteFile(target, []byte("old-alpha"), 0o600); err != nil {
		t.Fatal(err)
	}
	base, err := f.tr.Verify(ctx, f.dst, "a.txt")
	if err != nil {
		t.Fatalf("verify baseline: %v", err)
	}

	// 围栏通过:替换成功,新字节落盘。
	window, err := f.tr.Read(ctx, f.src, "a.txt")
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if _, err := f.tr.WriteConditionalReplace(ctx, f.dst, "a.txt", base.Version, window); err != nil {
		t.Fatalf("WriteConditionalReplace: %v", err)
	}
	if got, err := os.ReadFile(target); err != nil || string(got) != "new-alpha" {
		t.Fatalf("destination after replace = %q, %v", got, err)
	}

	// 漂移:目的端被外部改写 → 期望版本不再成立,零写入。
	if err := os.WriteFile(target, []byte("external"), 0o600); err != nil {
		t.Fatal(err)
	}
	staleWindow, err := f.tr.Read(ctx, f.src, "a.txt")
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if _, err := f.tr.WriteConditionalReplace(ctx, f.dst, "a.txt", base.Version, staleWindow); !errors.Is(err, domainsync.ErrDestinationChanged) {
		t.Fatalf("WriteConditionalReplace(drift) err = %v, want ErrDestinationChanged", err)
	}
	if got, err := os.ReadFile(target); err != nil || string(got) != "external" {
		t.Fatalf("drifted destination bytes = %q, %v; a refused conditional replace must write nothing", got, err)
	}
	assertNoStagingLeftovers(t, dstDir)

	// 对象在围栏处缺席:同样是漂移(冻结事实失效),不是写入成功。
	staleWindow, err = f.tr.Read(ctx, f.src, "a.txt")
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if _, err := f.tr.WriteConditionalReplace(ctx, f.dst, "missing.txt", base.Version, staleWindow); !errors.Is(err, domainsync.ErrDestinationChanged) {
		t.Fatalf("WriteConditionalReplace(missing) err = %v, want ErrDestinationChanged", err)
	}
	if _, err := os.Stat(filepath.Join(dstDir, "missing.txt")); !os.IsNotExist(err) {
		t.Fatalf("refused conditional replace created the destination: %v", err)
	}
}

// ---------------------------------------------------------------------------
// 验证与条件删除
// ---------------------------------------------------------------------------

func TestVerifyObservesContentAndReportsMissing(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "a.txt"), []byte("alpha"), 0o600); err != nil {
		t.Fatal(err)
	}
	f.dst = f.boundRoot("verify-dst", root)

	observed, err := f.tr.Verify(ctx, f.dst, "a.txt")
	if err != nil {
		t.Fatalf("verify: %v", err)
	}
	if observed.Digest != sha256Hex("alpha") || observed.Size != 5 || observed.Version != "sha256:"+sha256Hex("alpha") {
		t.Fatalf("verify observation = %+v", observed)
	}
	if _, err := f.tr.Verify(ctx, f.dst, "missing.txt"); !errors.Is(err, domainsync.ErrDestinationMissing) {
		t.Fatalf("Verify(missing) err = %v, want ErrDestinationMissing", err)
	}
}

func TestDeleteConditionalRefusesDriftAndDeletesOnlyPinnedContent(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	root := t.TempDir()
	target := filepath.Join(root, "a.txt")
	if err := os.WriteFile(target, []byte("pinned"), 0o600); err != nil {
		t.Fatal(err)
	}
	f.dst = f.boundRoot("delete-dst", root)

	pinned, err := f.tr.Verify(ctx, f.dst, "a.txt")
	if err != nil {
		t.Fatalf("verify: %v", err)
	}
	// 漂移:内容变了 → typed ErrDestinationChanged,零删除。
	if err := os.WriteFile(target, []byte("drifted"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := f.tr.DeleteConditional(ctx, f.dst, "a.txt", pinned.Version); !errors.Is(err, domainsync.ErrDestinationChanged) {
		t.Fatalf("DeleteConditional(drift) err = %v, want ErrDestinationChanged", err)
	}
	if got, err := os.ReadFile(target); err != nil || string(got) != "drifted" {
		t.Fatalf("drifted object = %q, %v; a refused conditional delete must delete nothing", got, err)
	}

	// 缺席:typed ErrDestinationMissing(冻结事实漂移,不是删除成功)。
	if err := f.tr.DeleteConditional(ctx, f.dst, "missing.txt", pinned.Version); !errors.Is(err, domainsync.ErrDestinationMissing) {
		t.Fatalf("DeleteConditional(missing) err = %v, want ErrDestinationMissing", err)
	}

	// 围栏成立:删除成功。
	current, err := f.tr.Verify(ctx, f.dst, "a.txt")
	if err != nil {
		t.Fatalf("verify current: %v", err)
	}
	if err := f.tr.DeleteConditional(ctx, f.dst, "a.txt", current.Version); err != nil {
		t.Fatalf("DeleteConditional: %v", err)
	}
	if _, err := os.Stat(target); !os.IsNotExist(err) {
		t.Fatalf("conditional delete left the object: %v", err)
	}
}

// ---------------------------------------------------------------------------
// 能力探针
// ---------------------------------------------------------------------------

func TestProbeCapabilitiesIsFullForReadableScope(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	root := t.TempDir()
	f.src = f.boundRoot("probe-src", root)
	caps, err := f.tr.ProbeCapabilities(ctx, f.src)
	if err != nil {
		t.Fatalf("probe: %v", err)
	}
	if caps != domainsync.FullCapabilities() {
		t.Fatalf("capabilities = %+v, want FullCapabilities (local fslocal is structurally complete)", caps)
	}
	// 探针非破坏性:目录仍为空。
	entries, err := os.ReadDir(root)
	if err != nil || len(entries) != 0 {
		t.Fatalf("probe wrote to the endpoint: entries = %v, %v", entries, err)
	}
}

// assertNoStagingLeftovers 断言目录(递归)下没有 transport 暂存物。
func assertNoStagingLeftovers(t *testing.T, root string) {
	t.Helper()
	err := filepath.Walk(root, func(p string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if strings.HasPrefix(info.Name(), tempPrefix) {
			t.Errorf("staging leftover after a refused write: %s", p)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk for staging leftovers: %v", err)
	}
}

// sha256Hex 返回内容的 sha256 十六进制。
func sha256Hex(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}
