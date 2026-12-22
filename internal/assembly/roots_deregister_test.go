package assembly

// roots_deregister_test.go — DeregisterRoot 解除登记面钉测(naslo-ukf44
// 腿①/腿②;architecture.md §4.1「停止管理与销毁是不同操作」、§2「纯元
// 数据移除在短事务中一并核对引用、目标版本并完成移除」):
//   - 登记链建行后绑定腿从未落地的无绑定孤儿行(entity_version==1 且
//     External——纳管/释放/观察任一推进都会让版本 ≥2)必须有受控出路:
//     经 DeleteSpace 的完整事务内引用守卫清除,而不是 NOT_FOUND 永久占名
//     (空间名 UNIQUE,v005,重登记无法覆盖孤儿);
//   - 已释放空间(v2+ External 无绑定)是台账不是孤儿:再解除仍 typed
//     NOT_FOUND,行保留(解除登记语义「删绑定行、空间行保留」不回退);
//   - 非本面登记的空间(Provider 不是 fslocal)不在本面处置权内:typed
//     拒绝,不越权动管理面台账;
//   - 孤儿出路按行形跨链成立:来源不可考的 v1+External+无绑定遗留行同样
//     经 DeleteSpace 守卫清除(腿①补后生产链不再产生新孤儿,命中的只会
//     是历史遗留行);
//   - 已知限制(非疏漏):库内存在任意备份任务行时,无绑定孤儿落 Delete-
//     Space 守卫的「检查不完整 fail-closed」第三段裁决,出路被 typed 拒、
//     行保留;
//   - 预检枚举在解除事务上执行:同事务未提交的在册共享目录必须进阻塞
//     清单(建 folder 不推进空间 entity_version,事务外独立读看不见它);
//   - 已提交的在册共享目录阻塞解除(DEPENDENCY_BLOCKED,零效应)。

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"naslo/internal/domain/protection"
	"naslo/internal/domain/sharing"
	"naslo/internal/domain/storage"
	"naslo/internal/errs"
	"naslo/internal/jsonx"
	"naslo/internal/sqlite/opdb"
)

// TestDeregisterBlockersObserveTheReleaseTransaction 钉测(naslo-ukf44
// 腿②,architecture.md §2):预检枚举必须在解除事务上执行——建共享目录
// 不推进空间 entity_version,预检是事务外独立读时,落在预检与解除之间的
// 引用拦不住(修前红演示:同事务未提交的在册目录对独立读不可见,阻塞清
// 单漏判,解除放行)。
func TestDeregisterBlockersObserveTheReleaseTransaction(t *testing.T) {
	db := mustRootRegistryDB(t)
	ctx := context.Background()
	dir := mustRootDir(t)
	surface := RootRegistrySurface{DB: db, NestedMounts: stubNestedScanner(nil, nil)}

	view, err := surface.RegisterRoot(ctx, "u-admin", "vault", dir)
	if err != nil {
		t.Fatalf("register root: %v", err)
	}

	err = db.Mutate(ctx, func(tx *sql.Tx) error {
		// 进行中事务里的未提交在册共享目录(opdb 直插只为测试搭 in-tx 世
		// 界;CreateFolder 自带 Mutate,进不了外层事务)。
		n, err := opdb.New(tx).InsertSharingFolder(ctx, opdb.InsertSharingFolderParams{
			ID: "shf-inflight", Name: "media", SpaceID: view.UID, Path: "media",
			ReadOnly: 0, ProtocolHidden: 0, UiHidden: 0, Status: sharing.FolderActive,
			CreatedAt: jsonx.FormatTime(time.Now()), UpdatedAt: jsonx.FormatTime(time.Now()),
		})
		if err != nil {
			return err
		}
		if n != 1 {
			return fmt.Errorf("seed in-transaction folder affected %d rows", n)
		}
		blockers, err := deregisterBlockers(ctx, tx, view.UID, dir)
		if err != nil {
			return err
		}
		for _, b := range blockers {
			if strings.Contains(b, "shared folder") {
				// 观察到了同事务未提交行 → sentinel 退出,Mutate 回滚,
				// 测试世界零残留。
				return errs.E(errs.CodeInternal, "observed: "+b)
			}
		}
		return errs.E(errs.CodeInternal, "blockers miss the in-transaction uncommitted shared folder (precheck reads outside the release transaction)")
	})
	// 观察成功即 sentinel 错误(Mutate 回滚);漏判即测试红。
	if err == nil || !strings.Contains(err.Error(), "observed: shared folder") {
		t.Fatalf("in-transaction folder not observed by the precheck: err = %v", err)
	}
}

// TestDeregisterRootRefusesActiveSharedFolder 回归钉:已提交的在册共享
// 目录阻塞解除登记(DEPENDENCY_BLOCKED 携阻塞清单;阻塞清单词形与腿②
// 改造前逐字一致——形状不回退),零效应:空间行、绑定行原样。
func TestDeregisterRootRefusesActiveSharedFolder(t *testing.T) {
	db := mustRootRegistryDB(t)
	ctx := context.Background()
	dir := mustRootDir(t)
	surface := RootRegistrySurface{DB: db, NestedMounts: stubNestedScanner(nil, nil)}

	view, err := surface.RegisterRoot(ctx, "u-admin", "vault", dir)
	if err != nil {
		t.Fatalf("register root: %v", err)
	}
	if _, err := sharing.CreateFolder(ctx, db, sharing.FolderSpec{
		Name: "media", SpaceUID: view.UID, Path: "media",
	}); err != nil {
		t.Fatalf("create shared folder: %v", err)
	}

	err = surface.DeregisterRoot(ctx, "u-admin", view.UID)
	if !errs.Is(err, errs.CodeDependencyBlocked) {
		t.Fatalf("deregister with active folder: err = %v, want typed DEPENDENCY_BLOCKED", err)
	}
	var e *errs.Error
	if !errors.As(err, &e) || !strings.Contains(e.Details["blockers"], "shared folder") {
		t.Fatalf("refusal %v details do not carry the folder blocker", err)
	}
	if _, err := storage.GetSpace(ctx, db, view.UID); err != nil {
		t.Fatalf("blocked deregistration must not move the space row: %v", err)
	}
	if _, err := storage.GetBinding(ctx, db, view.UID); err != nil {
		t.Fatalf("blocked deregistration must not drop the binding: %v", err)
	}
}

// TestDeregisterRootClearsCrossChainOrphanByRowShape 钉测(naslo-ukf44 腿
// ①补):孤儿出路按**行形**(v1+External+无绑定)成立,不按登记来源——
// 来源不可考的跨链遗留行(直接落台账的形状,模拟任何非本面链在分步两事
// 务世界里留下的孤儿)同样经 DeleteSpace 全引用守卫清除。腿①补把
// disk-init 登记腿同事务化后,生产链不再产生新孤儿:本出路命中的只会是
// 历史遗留行(e2e 种子 cmd/nasd-e2e/storage_seed.go 仍刻意落无绑定行,
// 不走本面)。
func TestDeregisterRootClearsCrossChainOrphanByRowShape(t *testing.T) {
	db := mustRootRegistryDB(t)
	ctx := context.Background()
	surface := RootRegistrySurface{DB: db, NestedMounts: stubNestedScanner(nil, nil)}

	// 非本面链的遗留孤儿:直接落一行 v1 External 无绑定空间(不经任何域
	// 登记链——来源不可考正是历史遗留行的定义形状)。
	err := db.Mutate(ctx, func(tx *sql.Tx) error {
		n, err := opdb.New(tx).InsertStorageSpace(ctx, opdb.InsertStorageSpaceParams{
			ID:           "spc-legacy-orphan",
			Name:         "legacy-orphan",
			Management:   storage.ManagementExternal,
			Availability: storage.AvailabilityUnknown,
			CreatedAt:    jsonx.FormatTime(time.Now()),
			UpdatedAt:    jsonx.FormatTime(time.Now()),
		})
		if err != nil {
			return err
		}
		if n != 1 {
			return fmt.Errorf("seed legacy orphan affected %d rows, want 1", n)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("seed cross-chain orphan row: %v", err)
	}

	if err := surface.DeregisterRoot(ctx, "u-admin", "spc-legacy-orphan"); err != nil {
		t.Fatalf("deregister cross-chain orphan: %v", err)
	}
	if _, err := storage.GetSpace(ctx, db, "spc-legacy-orphan"); !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("cross-chain orphan after deregister: err = %v, want NOT_FOUND (the row-shape verdict clears any chain's leftover)", err)
	}
}

// TestDeregisterRootOrphanBlockedWhileAnyBackupTaskExists 钉测(naslo-ukf44
// 腿①补)——已知限制,非疏漏:DeleteSpace 的 backup_tasks 腿按三段裁决
// (naslo-d9x.10)「有任务行而无绑定路径 = 检查不完整,fail-closed」。无绑
// 定孤儿天然落第三段:库内存在任意备份任务行(即使与本空间无关)时,孤
// 儿出路被 typed DEPENDENCY_BLOCKED 拒绝(blockers 词形含 "reference check
// is incomplete"),行保留。既有守卫的裁决不为本出路放宽;先清/复核备份
// 任务,出路自行恢复。
func TestDeregisterRootOrphanBlockedWhileAnyBackupTaskExists(t *testing.T) {
	db := mustRootRegistryDB(t)
	ctx := context.Background()
	surface := RootRegistrySurface{DB: db, NestedMounts: stubNestedScanner(nil, nil)}

	orphan, err := storage.CreateSpace(ctx, db, storage.SpaceSpec{
		Name:         "vault",
		Management:   storage.ManagementExternal,
		Availability: storage.AvailabilityUnknown,
	})
	if err != nil {
		t.Fatalf("seed registration orphan: %v", err)
	}
	// 一条与本空间无关的备份任务(source 在孤儿树外;无绑定锚使归类本来
	// 就不可能——第三段裁决与 source 取值无关)。
	if _, err := protection.CreateTask(ctx, db, protection.TaskSpec{
		Name:          "elsewhere-backup",
		Source:        filepath.Join(t.TempDir(), "elsewhere"),
		Target:        filepath.Join(t.TempDir(), "repo"),
		ScheduleJSON:  []byte(`{}`),
		RetentionJSON: []byte(`{}`),
	}); err != nil {
		t.Fatalf("seed unrelated backup task: %v", err)
	}

	err = surface.DeregisterRoot(ctx, "u-admin", orphan.UID)
	if !errs.Is(err, errs.CodeDependencyBlocked) {
		t.Fatalf("orphan deregister with any backup task present: err = %v, want typed DEPENDENCY_BLOCKED (the guard's fail-closed verdict)", err)
	}
	var e *errs.Error
	if !errors.As(err, &e) || !strings.Contains(e.Details["blockers"], "reference check is incomplete") {
		t.Fatalf("refusal %v details do not carry the incomplete-check verdict", err)
	}
	// 拒绝即零效应:孤儿行保留(出路在守卫放行前不存在)。
	if _, err := storage.GetSpace(ctx, db, orphan.UID); err != nil {
		t.Fatalf("blocked orphan exit must keep the row: %v", err)
	}
}

func TestDeregisterRootClearsBindingLessOrphanThroughDeleteGuards(t *testing.T) {
	db := mustRootRegistryDB(t)
	ctx := context.Background()
	surface := RootRegistrySurface{DB: db, NestedMounts: stubNestedScanner(nil, nil)}

	// 修前世界的孤儿行形状:登记链第一笔写(空间行)落地、第二笔(绑定
	// 行)未落地——CreateSpace 单独成事务正是崩溃窗留下的行(v1/External/
	// 无绑定;CreateSpaceWithBinding 同事务化之前的遗留)。
	orphan, err := storage.CreateSpace(ctx, db, storage.SpaceSpec{
		Name:         "vault",
		Management:   storage.ManagementExternal,
		Availability: storage.AvailabilityUnknown,
	})
	if err != nil {
		t.Fatalf("seed registration orphan: %v", err)
	}
	if orphan.EntityVersion != 1 {
		t.Fatalf("seeded orphan entity_version = %d, want 1 (nothing advanced it)", orphan.EntityVersion)
	}

	// 修前:typed NOT_FOUND——孤儿永久占名(名字 UNIQUE 挡住重登记,
	// DeregisterRoot 先 GetBinding 对无绑定行回答 NOT_FOUND)。
	// 修后:孤儿经 DeleteSpace 全引用守卫受控清除(引用干净 → 行消失)。
	if err := surface.DeregisterRoot(ctx, "u-admin", orphan.UID); err != nil {
		t.Fatalf("deregister binding-less registration orphan: %v", err)
	}
	if _, err := storage.GetSpace(ctx, db, orphan.UID); !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("orphan space row after deregister: err = %v, want NOT_FOUND (the incomplete registration row is gone)", err)
	}
}

func TestDeregisterRootKeepsReleasedLedgerRowNotFound(t *testing.T) {
	db := mustRootRegistryDB(t)
	ctx := context.Background()
	dir := mustRootDir(t)
	surface := RootRegistrySurface{DB: db, NestedMounts: stubNestedScanner(nil, nil)}

	view, err := surface.RegisterRoot(ctx, "u-admin", "vault", dir)
	if err != nil {
		t.Fatalf("register root: %v", err)
	}
	if err := surface.DeregisterRoot(ctx, "u-admin", view.UID); err != nil {
		t.Fatalf("deregister registered root: %v", err)
	}
	// 已释放行(External、无绑定、版本已推进)是台账不是孤儿:再解除仍
	// typed NOT_FOUND,行保留(解除登记 = 删绑定行、空间行转 External)。
	if err := surface.DeregisterRoot(ctx, "u-admin", view.UID); !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("re-deregister released space: err = %v, want typed NOT_FOUND (ledger row is not an orphan)", err)
	}
	if _, err := storage.GetSpace(ctx, db, view.UID); err != nil {
		t.Fatalf("released ledger row must stay persisted: %v", err)
	}
}

func TestDeregisterRootRefusesForeignProvider(t *testing.T) {
	db := mustRootRegistryDB(t)
	ctx := context.Background()
	dir := filepath.Join(t.TempDir(), "managed")
	surface := RootRegistrySurface{DB: db, NestedMounts: stubNestedScanner(nil, nil)}

	// 非本面登记的空间:管理面词形(test-tree)的绑定——生命周期归创建
	// 它的管理面,本面 typed 拒绝。
	seeded, err := storage.CreateSpace(ctx, db, storage.SpaceSpec{Name: "managed"})
	if err != nil {
		t.Fatalf("seed managed space: %v", err)
	}
	if _, err := storage.AdoptSpace(ctx, db, seeded.UID, seeded.EntityVersion, storage.BindingSpec{
		Provider: "test-tree", FsUUID: "fs-managed", Path: dir,
	}); err != nil {
		t.Fatalf("adopt managed space: %v", err)
	}

	err = surface.DeregisterRoot(ctx, "u-admin", seeded.UID)
	if !errs.Is(err, errs.CodeDependencyBlocked) {
		t.Fatalf("deregister foreign-provider space: err = %v, want typed DEPENDENCY_BLOCKED", err)
	}
	if !strings.Contains(err.Error(), "was not registered through the root registry") {
		t.Fatalf("refusal %v does not name the plane ownership", err)
	}
}
