package protection

// config_role_gate_test.go — 配置归档的库角色闸(naslo-816pl)。
//
// 缺陷:contentd 与 nas-manager 对各自库跑同一条迁移链,两库 nas_meta
// 形状相同、无角色标记;configarchive 五道闸中身份闸只拒孤儿,Manager
// 世界内容表全空=零孤儿全过——一份内部自洽的 Manager 库导出包导入 Core
// 会过全部闸并静默把内容世界替换成管理面世界。
//
// 钉测腿:
//   - 错角色包(manager 世界导出)导入 Core → typed CONFIG_ARCHIVE_INVALID,
//     拒绝原因点名角色(修前红:包过全部闸,预览成功);
//   - 同角色包导入照常(既有 round-trip 已覆盖,本文件补 manifest 角色
//     携带与角色闸正向断言);
//   - manifest 角色与快照自身 nas_meta 不一致(撕裂/伪造)→ 窗完整性闸拒绝。

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"naslo/internal/errs"
	"naslo/internal/sqlite"
)

// managerWorldPackage 铸一份「内部自洽的 Manager 库」导出包:独立
// manager 角色库(内容表全空、零孤儿、完整性与外键干净——按旧闸门
// 逐道都是健康的),经同一导出器打成归档。这正是票面的攻击形状。
func managerWorldPackage(t *testing.T) ExportReceipt {
	t.Helper()
	mgr, err := sqlite.Open(sqlite.Config{
		Path:      filepath.Join(t.TempDir(), "naslo-manager.db"),
		Bootstrap: true,
		Role:      sqlite.RoleManager,
	})
	if err != nil {
		t.Fatalf("open manager world: %v", err)
	}
	t.Cleanup(func() { _ = mgr.Close() })
	receipt, err := ExportConfigArchive(context.Background(), mgr, fakeVault{},
		ExportOptions{Recipient: "age1fixture", Dir: t.TempDir()})
	if err != nil {
		t.Fatalf("export manager world: %v", err)
	}
	return receipt
}

// TestConfigImportRefusesManagerWorldPackage 是票面主腿:Manager 库导出
// 包导入 Core 必须 typed 拒绝,且拒绝原因点名角色事实。
func TestConfigImportRefusesManagerWorldPackage(t *testing.T) {
	core := openTransferDB(t)
	seedSpace(t, core, "spc-1", "pool-a")
	receipt := managerWorldPackage(t)

	if receipt.Manifest.DBRole != string(sqlite.RoleManager) {
		t.Fatalf("manager package manifest role = %q, want %q (the export must carry the role word)",
			receipt.Manifest.DBRole, sqlite.RoleManager)
	}

	_, err := PreviewConfigImport(context.Background(), core, fakeVault{}, receipt.ArchivePath, "id")
	wantTyped(t, err, "manager-world package into core", CodeArchiveInvalid)
	var ee *errs.Error
	if !errors.As(err, &ee) {
		t.Fatalf("role refusal is not a typed error: %v", err)
	}
	if !strings.Contains(ee.Message, "role") || !strings.Contains(ee.Details["snapshotRole"], string(sqlite.RoleManager)) {
		t.Fatalf("role refusal must name the role facts, got message %q details %v", ee.Message, ee.Details)
	}

	// 主库内容世界一个字节未动(预览零变更)。
	assertRefs(t, "core world after refused manager package", projectOf(t, core),
		ResourceRef{Kind: "space", ID: "spc-1", Name: "pool-a"})
}

// TestConfigExportCarriesCoreRoleAndRoundTrips:同角色包照常导入;导出
// manifest 携带 core 角色词,预览/导入全程一致。
func TestConfigExportCarriesCoreRoleAndRoundTrips(t *testing.T) {
	ctx := context.Background()
	core := openTransferDB(t)
	seedSpace(t, core, "spc-1", "pool-a")
	receipt := exportForTest(t, core, fakeVault{})
	if receipt.Manifest.DBRole != string(sqlite.RoleCore) {
		t.Fatalf("core export manifest role = %q, want %q", receipt.Manifest.DBRole, sqlite.RoleCore)
	}
	preview, err := PreviewConfigImport(ctx, core, fakeVault{}, receipt.ArchivePath, "id")
	if err != nil {
		t.Fatalf("same-role preview: %v", err)
	}
	if preview.Manifest.DBRole != string(sqlite.RoleCore) {
		t.Fatalf("preview manifest role = %q, want core", preview.Manifest.DBRole)
	}
	applied, err := ApplyConfigImport(ctx, core, fakeVault{}, &fakeRevoker{n: 0},
		receipt.ArchivePath, "id", receipt.ManifestDigest, true)
	if err != nil {
		t.Fatalf("same-role apply: %v", err)
	}
	if applied.SchemaVersion != receipt.Manifest.SchemaVersion {
		t.Fatalf("apply receipt %+v disagrees with the manifest", applied)
	}
}

// TestConfigArchiveRejectsRoleForMismatch:manifest 携带的角色与快照自
// 身 nas_meta 不一致 = 撕裂或伪造的清单,窗完整性闸拒绝(不问预期角色
// 是什么,先要求包内自洽)。
func TestConfigArchiveRejectsRoleForMismatch(t *testing.T) {
	core := openTransferDB(t)
	seedSpace(t, core, "spc-1", "pool-a")
	snapshot := exportSnapshot(t, core)
	crafted := craftArchive(t, t.TempDir(), snapshot, func(m *configManifest) {
		m.DBRole = string(sqlite.RoleManager) // 快照自称 core,清单谎报 manager
	})
	_, err := PreviewConfigImport(context.Background(), core, fakeVault{}, crafted, "id")
	wantTyped(t, err, "manifest role disagrees with snapshot", CodeArchiveInvalid)
}

// TestConfigImportRefusesRolelessPackage:角色词为空的库(工具面/测试
// 首建、从未被装配进程认领)导出包对 roleful 消费面是「无法证明这份
// 世界是谁的」——typed 拒绝,不猜内容形状(fail-closed)。
func TestConfigImportRefusesRolelessPackage(t *testing.T) {
	abstract, err := sqlite.Open(sqlite.Config{
		Path: filepath.Join(t.TempDir(), "abstract.db"), Bootstrap: true,
	})
	if err != nil {
		t.Fatalf("open roleless world: %v", err)
	}
	t.Cleanup(func() { _ = abstract.Close() })
	receipt, err := ExportConfigArchive(context.Background(), abstract, fakeVault{},
		ExportOptions{Recipient: "age1fixture", Dir: t.TempDir()})
	if err != nil {
		t.Fatalf("export roleless world: %v", err)
	}
	if receipt.Manifest.DBRole != "" {
		t.Fatalf("roleless export manifest role = %q, want empty", receipt.Manifest.DBRole)
	}
	core := openTransferDB(t)
	_, err = PreviewConfigImport(context.Background(), core, fakeVault{}, receipt.ArchivePath, "id")
	wantTyped(t, err, "roleless package into core", CodeArchiveInvalid)
	var ee *errs.Error
	if !errors.As(err, &ee) {
		t.Fatalf("roleless refusal is not a typed error: %v", err)
	}
	if ee.Details["processRole"] != string(sqlite.RoleCore) || ee.Details["snapshotRole"] != "" {
		t.Fatalf("roleless refusal must name both role facts, got %v", ee.Details)
	}
}
