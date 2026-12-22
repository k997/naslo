package assembly

// roots_register_nested_test.go — RegisterRoot 登记面注册期嵌套挂载扫描
// 钉测(naslo-67zwb,architecture.md §5.2「纳管前识别危险链接/嵌套挂载」;
// internal/domain/files/datapath.go 头注宣称的注册期防线必须在本登记面
// 成立,不是「代码存在+单测绿」):
//   - 扫描替身报告一个嵌套挂载 → RegisterRoot typed NESTED_MOUNTS 拒绝,
//     零空间行零绑定行落库(拒绝发生在一切台账写入之前);
//   - 扫描替身失败(挂载表读不出)→ typed OBSERVATION_STALE——证据通道
//     失效不是「没有嵌套挂载」(纪律 5,诚实降级不 fail-open);
//   - 替身空集 → 照常登记(既有登记链不回归);
//   - 端口缺席(nil)→ 生产默认直调 files.ScanNestedMountsFromProc:
//     本测钉默认接线真实消费实机 mountinfo(干净临时目录空集 → 登记)。

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"naslo/internal/domain/storage"
	"naslo/internal/errs"
	"naslo/internal/sqlite"
)

// mustRootRegistryDB bootstraps a fresh control database for the registry
// tests (full migration chain, same shape as the storage package helpers).
func mustRootRegistryDB(t *testing.T) *sqlite.DB {
	t.Helper()
	db, err := sqlite.Open(sqlite.Config{
		Path:      filepath.Join(t.TempDir(), "control-"+strings.ReplaceAll(t.Name(), "/", "_")+".db"),
		Bootstrap: true,
	})
	if err != nil {
		t.Fatalf("open control db: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

// mustRootDir 建一个真实存在的宿主目录(登记面写前观察要求目录存在)。
func mustRootDir(t *testing.T) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "data")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("create root dir: %v", err)
	}
	return dir
}

// stubNestedScanner 是 NestedMountScanner 的固定答案替身:任何 mountRoot
// 都返回同一份 (nested, err)。
func stubNestedScanner(nested []string, err error) storage.NestedMountScanner {
	return func(string) ([]string, error) { return nested, err }
}

// assertNoRegistryRows 拒绝零效应:零空间行零绑定行(拒绝先于一切写入)。
func assertNoRegistryRows(t *testing.T, db *sqlite.DB) {
	t.Helper()
	ctx := context.Background()
	bindings, err := storage.ListBindings(ctx, db)
	if err != nil {
		t.Fatalf("list bindings: %v", err)
	}
	if len(bindings) != 0 {
		t.Fatalf("refused registration left %d binding row(s); want zero", len(bindings))
	}
	spaces, err := storage.ListSpaces(ctx, db)
	if err != nil {
		t.Fatalf("list spaces: %v", err)
	}
	if len(spaces) != 0 {
		t.Fatalf("refused registration left %d space row(s); want zero", len(spaces))
	}
}

func TestRegisterRootRefusesNestedMounts(t *testing.T) {
	db := mustRootRegistryDB(t)
	ctx := context.Background()
	dir := mustRootDir(t)
	surface := RootRegistrySurface{DB: db, NestedMounts: stubNestedScanner([]string{dir + "/inner"}, nil)}

	_, err := surface.RegisterRoot(ctx, "u-admin", "vault", dir)
	if !errs.Is(err, storage.CodeNestedMounts) {
		t.Fatalf("register root with nested mount err = %v, want NESTED_MOUNTS", err)
	}
	assertNoRegistryRows(t, db)
}

func TestRegisterRootNestedScanFailureIsObservationStale(t *testing.T) {
	db := mustRootRegistryDB(t)
	ctx := context.Background()
	dir := mustRootDir(t)
	surface := RootRegistrySurface{DB: db,
		NestedMounts: stubNestedScanner(nil, errors.New("mount table unreadable"))}

	_, err := surface.RegisterRoot(ctx, "u-admin", "vault", dir)
	if !errs.Is(err, errs.CodeObservationStale) {
		t.Fatalf("register root with unreadable mount table err = %v, want OBSERVATION_STALE", err)
	}
	assertNoRegistryRows(t, db)
}

func TestRegisterRootWithCleanScanRegisters(t *testing.T) {
	db := mustRootRegistryDB(t)
	ctx := context.Background()
	dir := mustRootDir(t)
	surface := RootRegistrySurface{DB: db, NestedMounts: stubNestedScanner(nil, nil)}

	view, err := surface.RegisterRoot(ctx, "u-admin", "vault", dir)
	if err != nil {
		t.Fatalf("register root with clean scan: %v", err)
	}
	if view.UID == "" || view.Path != dir || view.Provider != "fslocal" {
		t.Fatalf("registered view mismatch: %+v", view)
	}
	bindings, err := storage.ListBindings(ctx, db)
	if err != nil {
		t.Fatalf("list bindings: %v", err)
	}
	if len(bindings) != 1 || bindings[0].SpaceUID != view.UID || bindings[0].Path != dir {
		t.Fatalf("registration did not land exactly the observed binding: %+v vs %s", bindings, dir)
	}
}

// nil 端口 = 生产默认直调实机 mountinfo 扫描:干净临时目录之下无嵌套挂载,
// 登记必须照常成立——钉默认接线是真实消费(不是静默跳过)。
func TestRegisterRootDefaultScannerIsRealProcScan(t *testing.T) {
	db := mustRootRegistryDB(t)
	ctx := context.Background()
	dir := mustRootDir(t)
	surface := RootRegistrySurface{DB: db}

	if _, err := surface.RegisterRoot(ctx, "u-admin", "vault", dir); err != nil {
		t.Fatalf("register root with default (nil) scanner: %v", err)
	}
	assertRegistryRowsExactlyOne(t, db, dir)
}

func assertRegistryRowsExactlyOne(t *testing.T, db *sqlite.DB, dir string) {
	t.Helper()
	bindings, err := storage.ListBindings(context.Background(), db)
	if err != nil {
		t.Fatalf("list bindings: %v", err)
	}
	if len(bindings) != 1 || bindings[0].Path != dir {
		t.Fatalf("registration did not land exactly the observed binding: %+v vs %s", bindings, dir)
	}
}
