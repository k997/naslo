package storage

// space_bindings_register_test.go — CreateSpaceWithBinding 同事务登记钉测
// (naslo-ukf44 腿①;architecture.md §2 产品对象创建的原子性):
//   - 拒绝即零行:名字 UNIQUE 冲突(创建腿)在 Combined 函数内同事务回滚,
//     不留半个登记事实——分步两事务世界里「第一笔成、第二笔败」正是无绑
//     定 External 孤儿的来源;Combined 函数内已无输入可达的采纳腿失败,
//     那个窗口即本票消除的对象;
//   - Managed 起步的 spec 入口 typed 拒(登记即 External 起步,校验先于
//     一切写入);
//   - 幸福链:空间行 + storage.create 审计行 + 绑定行一个 Mutate 落地,
//     返回采纳后的行(Managed,entity_version +1)。

import (
	"context"
	"testing"

	"naslo/internal/errs"
)

func TestCreateSpaceWithBindingFailureLeavesZeroPartialRows(t *testing.T) {
	db := mustOpenGrantDB(t)
	ctx := context.Background()
	host := mustHostPath(t, db, "/srv/vault")

	// 同名空间已在册(任何链):登记撞名字 UNIQUE(v005)。同事务意味着
	// 拒绝即零行——不留下任何半个登记事实(分步两事务的世界里,第一笔
	// 成功第二笔失败正是孤儿行的来源;Combined 函数内已无输入可达的采纳
	// 腿失败——那个窗口即本票消除的对象,回滚 pin 走创建腿的 UNIQUE 冲突)。
	if _, err := CreateSpace(ctx, db, SpaceSpec{Name: "vault"}); err != nil {
		t.Fatalf("seed name holder: %v", err)
	}
	_, _, err := CreateSpaceWithBinding(ctx, db, SpaceSpec{
		Name:         "vault",
		Management:   ManagementExternal,
		Availability: AvailabilityUnknown,
	}, BindingSpec{Provider: "test-tree", FsUUID: "fs-vault", Path: host})
	if !errs.Is(err, errs.CodeAlreadyExists) {
		t.Fatalf("name collision err = %v, want typed ALREADY_EXISTS", err)
	}
	bindings, err := ListBindings(ctx, db)
	if err != nil {
		t.Fatalf("list bindings: %v", err)
	}
	if len(bindings) != 0 {
		t.Fatalf("refused registration left %d binding row(s); want zero", len(bindings))
	}
	spaces, err := ListSpaces(ctx, db)
	if err != nil {
		t.Fatalf("list spaces: %v", err)
	}
	if len(spaces) != 1 {
		t.Fatalf("spaces = %d, want exactly the pre-existing name holder", len(spaces))
	}

	// Managed 起步的 spec 在入口 typed 拒(登记即 External 起步,纳管是
	// 同一事务内的显式授权;CreateManagedSpaceWithZFSIntent 同款门)——
	// 校验先于一切写入,零行零绑定。
	_, _, err = CreateSpaceWithBinding(ctx, db, SpaceSpec{
		Name:       "other",
		Management: ManagementManaged,
	}, BindingSpec{Provider: "test-tree", FsUUID: "fs-other", Path: host})
	if !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("managed-start spec err = %v, want typed SCHEMA_INVALID", err)
	}
}

func TestCreateSpaceWithBindingLandsOneTransaction(t *testing.T) {
	db := mustOpenGrantDB(t)
	ctx := context.Background()
	host := mustHostPath(t, db, "/srv/vault")

	space, binding, err := CreateSpaceWithBinding(ctx, db, SpaceSpec{
		Name:         "vault",
		Management:   ManagementExternal,
		Availability: AvailabilityUnknown,
	}, BindingSpec{
		Provider: "test-tree", FsUUID: "fs-vault", Path: host,
	}, WithSpaceAudit(SpaceAuditFact{Actor: "usr-admin0000000000", Details: map[string]string{"chain": "test"}}))
	if err != nil {
		t.Fatalf("register space with binding: %v", err)
	}
	// 返回采纳后的行:Managed、版本 +1、绑定行在册。
	final, err := GetSpace(ctx, db, space.UID)
	if err != nil {
		t.Fatalf("reload space: %v", err)
	}
	if final.Management != ManagementManaged || final.EntityVersion != 2 {
		t.Fatalf("space after registration = %s/%d, want Managed/2 (adoption advanced the row in the same transaction)", final.Management, final.EntityVersion)
	}
	got, err := GetBinding(ctx, db, space.UID)
	if err != nil {
		t.Fatalf("load binding: %v", err)
	}
	if got.UID != binding.UID || got.Provider != "test-tree" || got.Path != host {
		t.Fatalf("binding = %+v, want the registered fact", got)
	}
}
