package contentcore

// roleclaim_test.go — contentd 装配的库角色认领钉测(naslo-816pl):
// Core 只能打开 core 角色的控制库;首开旧库/新库时由本进程写入该词;
// 同角色重开绿;把 Manager 库指进 Core 数据目录是 typed RECOVERY_REQUIRED。

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"naslo/internal/errs"
	"naslo/internal/sqlite"
)

func readDBRole(t *testing.T, db *sqlite.DB) string {
	t.Helper()
	var role string
	if err := db.Read(context.Background(), func(q sqlite.Querier) error {
		return q.QueryRowContext(context.Background(),
			"SELECT db_role FROM nas_meta WHERE singleton = 1").Scan(&role)
	}); err != nil {
		t.Fatalf("read db_role: %v", err)
	}
	return role
}

// TestCoreAssemblyClaimsCoreRole:Build 后库携带 core 角色词;关库后同
// 数据目录重建装配照常(同角色重开绿,零迁移)。
func TestCoreAssemblyClaimsCoreRole(t *testing.T) {
	dir := t.TempDir()
	asm, err := buildForTest(t, AssemblyConfig{DataDir: dir, Version: "role-core"})
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	if got := readDBRole(t, asm.db); got != string(sqlite.RoleCore) {
		t.Fatalf("core assembly database role = %q, want %q", got, sqlite.RoleCore)
	}
	if err := asm.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}

	again, err := buildForTest(t, AssemblyConfig{DataDir: dir, Version: "role-core"})
	if err != nil {
		t.Fatalf("same-role rebuild: %v", err)
	}
	defer func() { _ = again.Close() }()
	if got := readDBRole(t, again.db); got != string(sqlite.RoleCore) {
		t.Fatalf("round-trip role = %q, want %q", got, sqlite.RoleCore)
	}
}

// TestCoreAssemblyRefusesManagerWorld:把 Manager 角色的库放到 Core 控制
// 库路径上(错数据目录/跨角色拷贝),Build 必须 typed 拒绝——绝不静默
// 在别人的世界上跑核心迁移。
func TestCoreAssemblyRefusesManagerWorld(t *testing.T) {
	dir := t.TempDir()
	managerPath := filepath.Join(dir, ControlDBFileName)
	mgr, err := sqlite.Open(sqlite.Config{
		Path: managerPath, Bootstrap: true, Role: sqlite.RoleManager,
	})
	if err != nil {
		t.Fatalf("seed manager world: %v", err)
	}
	if err := mgr.Close(); err != nil {
		t.Fatalf("close manager world: %v", err)
	}
	if _, statErr := os.Stat(managerPath); statErr != nil {
		t.Fatalf("manager world file missing: %v", statErr)
	}
	_, err = buildForTest(t, AssemblyConfig{DataDir: dir, Version: "role-core"})
	if !errs.Is(err, sqlite.CodeRecoveryRequired) {
		t.Fatalf("core Build over a manager-role database = %v, want RECOVERY_REQUIRED", err)
	}
}
