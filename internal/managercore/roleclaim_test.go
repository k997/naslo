package managercore

// roleclaim_test.go — nas-manager 装配的库角色认领钉测(naslo-816pl):
// Manager 只认领 manager 角色的自持库;同角色重开绿;把 Core 库指进
// Manager 数据目录是 typed RECOVERY_REQUIRED。

import (
	"context"
	"path/filepath"
	"testing"

	"naslo/internal/domain/system"
	"naslo/internal/errs"
	"naslo/internal/sqlite"
)

func readManagerDBRole(t *testing.T, db *sqlite.DB) string {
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

// TestManagerAssemblyClaimsManagerRole:Build 后自持库携带 manager 角色
// 词;关库后同数据目录重建装配照常。
func TestManagerAssemblyClaimsManagerRole(t *testing.T) {
	asm, dir := assembleManager(t)
	if got := readManagerDBRole(t, asm.db); got != string(sqlite.RoleManager) {
		t.Fatalf("manager assembly database role = %q, want %q", got, sqlite.RoleManager)
	}
	if err := asm.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
	again, err := Build(AssemblyConfig{
		DataDir: dir, Version: "test-manager", ServiceToken: testServiceToken,
		CoreURL: deadCoreURL(t),
		UPS:     managerTestUPSObserver{},
		OnGuardStop: func(system.Observation, string) {
			t.Errorf("manager test assembly fired the host stop leg unexpectedly")
		},
	})
	if err != nil {
		t.Fatalf("same-role rebuild: %v", err)
	}
	if got := readManagerDBRole(t, again.db); got != string(sqlite.RoleManager) {
		t.Fatalf("round-trip role = %q, want %q", got, sqlite.RoleManager)
	}
	if err := again.Close(); err != nil {
		t.Fatalf("close rebuilt: %v", err)
	}
}

// TestManagerAssemblyRefusesCoreWorld:Core 角色的库被放到 Manager 自持库
// 路径上,Build 必须 typed 拒绝。
func TestManagerAssemblyRefusesCoreWorld(t *testing.T) {
	dir := t.TempDir()
	corePath := filepath.Join(dir, ManagerDBFileName)
	core, err := sqlite.Open(sqlite.Config{
		Path: corePath, Bootstrap: true, Role: sqlite.RoleCore,
	})
	if err != nil {
		t.Fatalf("seed core world: %v", err)
	}
	if err := core.Close(); err != nil {
		t.Fatalf("close core world: %v", err)
	}
	_, err = Build(AssemblyConfig{
		DataDir: dir, Version: "test-manager", ServiceToken: testServiceToken,
		CoreURL: deadCoreURL(t),
		UPS:     managerTestUPSObserver{},
		OnGuardStop: func(system.Observation, string) {
			t.Errorf("manager test assembly fired the host stop leg unexpectedly")
		},
	})
	if !errs.Is(err, sqlite.CodeRecoveryRequired) {
		t.Fatalf("manager Build over a core-role database = %v, want RECOVERY_REQUIRED", err)
	}
}
