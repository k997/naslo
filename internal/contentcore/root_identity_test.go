package contentcore

// root_identity_test.go — Files 面访问时的空间根身份复核(naslo-m3p0i)。
// architecture.md §3.2「路径相同不证明是同一对象…不能因同名重建而继承
// 旧授权」、§5.1「每次访问重新核对 Storage 根身份」:登记时铸造的
// dir:<dev>:<ino>(assembly/roots.go observeRootDir,落 space_bindings.
// FsUUID)是账本对根对象的身份事实;Files 读面逐请求钉扎的必须是这同一个
// 对象。同路径下被替换的目录(新 inode)不得静默继承旧空间的授权——与
// 协议面(servicepathauthority.go:dir: 锚不等即不签发)同判。托管空间
// (fs UUID 锚)无可比的目录身份,行为不变(对照组)。

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
	"testing"

	"naslo/internal/domain/files"
	"naslo/internal/domain/storage"
	"naslo/internal/errs"
	"naslo/internal/sqlite"
	"naslo/internal/testutil"
)

// filesRootAnchor 是测试里构造 files.RootAnchor 的简写(词形对照用)。
func filesRootAnchor(dev, ino int64) files.RootAnchor {
	return files.RootAnchor{Dev: dev, Ino: ino}
}

// dirIdentityOf 以登记面同一词形读一个目录的 dir:<dev>:<ino> 身份。
func dirIdentityOf(t *testing.T, path string) string {
	t.Helper()
	fi, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat %s: %v", path, err)
	}
	st, ok := fi.Sys().(*syscall.Stat_t)
	if !ok {
		t.Fatalf("stat %s: no inode identity", path)
	}
	return fmt.Sprintf("dir:%d:%d", st.Dev, st.Ino)
}

// adoptDirSpace 以给定账本身份词把 dir 登记成一个带绑定路径的空间。
func adoptDirSpace(t *testing.T, db *sqlite.DB, name, fsUUID, dir string) storage.Space {
	t.Helper()
	ctx := context.Background()
	space, err := storage.CreateSpace(ctx, db, storage.SpaceSpec{Name: name})
	if err != nil {
		t.Fatalf("create space %s: %v", name, err)
	}
	if _, err := storage.AdoptSpace(ctx, db, space.UID, space.EntityVersion, storage.BindingSpec{
		Provider: "fslocal", FsUUID: fsUUID, Path: dir,
	}); err != nil {
		t.Fatalf("adopt space %s: %v", name, err)
	}
	return space
}

// TestFilesGatewayRefusesReplacedRoot:登记的目录在同路径被换掉之后,
// Files 读面必须 typed 拒绝(DEPENDENCY_BLOCKED + reason ROOT_IDENTITY_
// DRIFT),而不是把旧空间的授权套到替身目录上;身份一致时照常服务。
func TestFilesGatewayRefusesReplacedRoot(t *testing.T) {
	db := testutil.OpenControlClone(t)
	ctx := context.Background()
	base := t.TempDir()
	dir := filepath.Join(base, "media")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "keep.txt"), []byte("x"), 0o644); err != nil {
		t.Fatalf("seed: %v", err)
	}
	space := adoptDirSpace(t, db, "media", dirIdentityOf(t, dir), dir)
	gw := storageRootsGateway{db}

	// 对照:账本身份与钉扎到的对象一致——照常服务。
	if _, _, _, _, err := gw.ListDir(ctx, space.UID, "", "", 10); err != nil {
		t.Fatalf("identity held: ListDir must serve, got %v", err)
	}

	// 同路径换目录:原目录挪走,原地新建一个(新 inode)。
	if err := os.Rename(dir, dir+"-moved"); err != nil {
		t.Fatalf("move the registered directory away: %v", err)
	}
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatalf("mkdir the stand-in: %v", err)
	}
	_, _, _, _, err := gw.ListDir(ctx, space.UID, "", "", 10)
	if !errs.Is(err, errs.CodeDependencyBlocked) {
		t.Fatalf("a replaced root must be refused with DEPENDENCY_BLOCKED, got %v", err)
	}
	var typed *errs.Error
	if !errors.As(err, &typed) {
		t.Fatalf("refusal must be a typed error, got %T", err)
	}
	if got := typed.Details["reason"]; got != "ROOT_IDENTITY_DRIFT" {
		t.Fatalf("refusal reason = %q, want ROOT_IDENTITY_DRIFT", got)
	}
}

// TestFilesGatewayManagedSpaceKeepsServing:托管空间以 fs UUID 为账本身份,
// 没有可比的目录身份——读面行为不随本票改变(不凭空造锚,也不因此
// 拒绝)。
func TestFilesGatewayManagedSpaceKeepsServing(t *testing.T) {
	db := testutil.OpenControlClone(t)
	ctx := context.Background()
	base := t.TempDir()
	dir := filepath.Join(base, "pool")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	space := adoptDirSpace(t, db, "pool", "uuid-m3p0i-pool", dir)
	if _, _, _, _, err := (storageRootsGateway{db}).ListDir(ctx, space.UID, "", "", 10); err != nil {
		t.Fatalf("managed space must keep serving, got %v", err)
	}
	if _, anchored, err := (storageRootsResolver{db}).RootAnchor(ctx, space.UID); err != nil || anchored {
		t.Fatalf("managed space carries no directory anchor: anchored=%v err=%v", anchored, err)
	}
}

// TestRootResolverAnchorStaysLedgerFact:写面寻址的身份半边返回的是账本
// 登记的锚——目录在同路径被替换后锚不随磁盘事实漂移(钉扎后的比对由
// files 域完成,写面据此与读面、协议面同判)。
func TestRootResolverAnchorStaysLedgerFact(t *testing.T) {
	db := testutil.OpenControlClone(t)
	ctx := context.Background()
	base := t.TempDir()
	dir := filepath.Join(base, "media")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	registered := dirIdentityOf(t, dir)
	space := adoptDirSpace(t, db, "media", registered, dir)
	if err := os.Rename(dir, dir+"-moved"); err != nil {
		t.Fatalf("move the registered directory away: %v", err)
	}
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatalf("mkdir the stand-in: %v", err)
	}
	anchor, anchored, err := (storageRootsResolver{db}).RootAnchor(ctx, space.UID)
	if err != nil || !anchored {
		t.Fatalf("RootAnchor: anchored=%v err=%v", anchored, err)
	}
	if got := fmt.Sprintf("dir:%d:%d", anchor.Dev, anchor.Ino); got != registered {
		t.Fatalf("ledger anchor = %s, want the registered identity %s", got, registered)
	}
	if _, anchored, err := (storageRootsResolver{db}).RootAnchor(ctx, "spc-absent"); !errs.Is(err, errs.CodeNotFound) || anchored {
		t.Fatalf("unaddressable root: anchored=%v err=%v, want typed NOT_FOUND", anchored, err)
	}
}

// TestDirAnchorOf:账本身份词 → 根锚的解析词汇。dir: 词按登记面词形解析;
// 非 dir: 词(托管空间 fs UUID)无目录锚;dir: 词而形不对是存储完整性事实
// (typed INTERNAL,不当作无锚放行——纪律 5)。
func TestDirAnchorOf(t *testing.T) {
	anchor, ok, err := dirAnchorOf("dir:8:12345", "spc-x")
	if err != nil || !ok || anchor != (filesRootAnchor(8, 12345)) {
		t.Fatalf("dir:8:12345 → %+v ok=%v err=%v", anchor, ok, err)
	}
	if _, ok, err := dirAnchorOf("", "spc-x"); err != nil || ok {
		t.Fatalf("empty identity: ok=%v err=%v, want no anchor", ok, err)
	}
	if _, ok, err := dirAnchorOf("uuid-1234-abcd", "spc-x"); err != nil || ok {
		t.Fatalf("fs UUID identity: ok=%v err=%v, want no anchor", ok, err)
	}
	for _, malformed := range []string{"dir:", "dir:8", "dir:8:", "dir:a:b", "dir:8:9:10", "dir::"} {
		if _, ok, err := dirAnchorOf(malformed, "spc-x"); !errs.Is(err, errs.CodeInternal) || ok {
			t.Fatalf("%q: ok=%v err=%v, want typed INTERNAL", malformed, ok, err)
		}
	}
}
