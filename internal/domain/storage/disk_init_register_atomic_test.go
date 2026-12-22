package storage

// disk_init_register_atomic_test.go — disk-init 登记腿同事务落地钉测
// (naslo-ukf44 腿①补;architecture.md §2 产品对象创建的原子性):登记腿
// CreateSpace→AdoptSpace 分步两事务时,采纳腿失败(任意故障:进程崩溃、
// 依赖面冲突)或崩溃落在两步之间,留下 v1+External+无绑定的孤儿行——空
// 间名 UNIQUE(v005)使 disk-init 按原名重试永远撞 ALREADY_EXISTS,与根登
// 记面同款窗口(naslo-ukf44 腿①已堵根登记面,本测钉登记腿不回退)。
//
// 修前红机制(bindingFaultDB):Mutate 执行后事务内出现 space_bindings 行
// 即注入 typed 失败——分步世界里命中的是采纳腿的 Mutate(回滚只撤采纳,
// 创建腿的行已提交成孤儿);同事务世界里命中登记 Mutate 本身(整链回滚,
// 零行)。schema 无绑定路径唯一约束(v005:space_bindings 仅 space_id
// UNIQUE),「预置同挂载点使采纳腿撞唯一约束」的世界不存在——事务级故障
// 注入是本窗口唯一可达的确定性机制。

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"naslo/internal/errs"
	"naslo/internal/sqlite"
)

// bindingFaultDB 是登记腿采纳失败的确定性注入缝:包装真实控制库,Mutate
// 的 fn 成功后检查事务内是否出现 space_bindings 行,首次出现即注入 typed
// 失败(整个事务回滚)。读路径与无绑定行的 Mutate 原样透传。
type bindingFaultDB struct {
	db     ControlDB
	failed bool
}

func (f *bindingFaultDB) Mutate(ctx context.Context, fn func(tx *sql.Tx) error) error {
	return f.db.Mutate(ctx, func(tx *sql.Tx) error {
		if err := fn(tx); err != nil {
			return err
		}
		var bindings int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM space_bindings`).Scan(&bindings); err != nil {
			return err
		}
		if bindings > 0 && !f.failed {
			f.failed = true
			return errs.E(errs.CodeInternal, "injected: the binding write never settles (adoption-leg fault)")
		}
		return nil
	})
}

func (f *bindingFaultDB) Read(ctx context.Context, fn func(q sqlite.Querier) error) error {
	return f.db.Read(ctx, fn)
}

// TestDiskInitRegisterRollsBackLedgerWhenAdoptionFails(修前红):采纳腿
// 注入失败 → 登记事实零行零绑定(修前:创建腿的行已提交,孤儿占名)。
func TestDiskInitRegisterRollsBackLedgerWhenAdoptionFails(t *testing.T) {
	root := t.TempDir()
	mountPoint := filepath.Join(root, "tank-init")
	if err := os.MkdirAll(mountPoint, 0o755); err != nil {
		t.Fatal(err)
	}
	realDB := mustOpenDB(t)
	fault := &bindingFaultDB{db: realDB}
	init, _ := newTestInitOnDB(t, fault, initScans(), initResolver(), mountPoint)
	req := initReq()
	req.RegisterSpace = true
	req.Name = "tank"
	req.MountPoint = mountPoint

	_, err := init.Init(context.Background(), req)
	if err == nil || !strings.Contains(err.Error(), "injected: the binding write never settles") {
		t.Fatalf("adoption-leg fault err = %v, want the injected typed failure", err)
	}
	// 采纳腿失败 = 登记事实不存在:空间行必须随采纳腿一并回滚(分步世界
	// 里它已提交成 v1+External+无绑定孤儿,名字被占,disk-init 重试撞名)。
	spaces, listErr := ListSpaces(context.Background(), realDB)
	if listErr != nil || len(spaces) != 0 {
		t.Fatalf("failed registration left %d space row(s) (err %v); want zero — the creation leg must roll back with the adoption leg", len(spaces), listErr)
	}
	bindings, listErr := ListBindings(context.Background(), realDB)
	if listErr != nil || len(bindings) != 0 {
		t.Fatalf("failed registration left %d binding row(s) (err %v); want zero", len(bindings), listErr)
	}
}
