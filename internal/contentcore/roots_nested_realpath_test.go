package contentcore

// roots_nested_realpath_test.go — Files roots 嵌套标注按真实路径单点判定
// (naslo-ukf44 腿③接线)。
//
// architecture.md §5.1「父子关系按规范化真实路径的祖先关系确定」:授权
// 求值/继承(storage_grants)、拓扑投影(space_topology)、销毁预检
// (destructive_gate)已统一到 storage 域的真实路径祖先判定;ListRoots 的
// NestedUnder 标注是同一祖先关系的第四个消费方。修前按字面前缀比对:
// 经符号链接纳管的父空间,其授权沿真实路径向子空间继承,Files 根列表却
//把两者报成互不相干的两条顶层——同一祖先关系两个裁判。
//
// 真实路径不可证(未装载/解析失败)的条目:祖先关系不可证 → 顶层,不落字
// 面回退(与 EffectiveStorageRW「解析失败不继承」同一纪律)。

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"naslo/internal/domain/storage"
)

func TestListRootsNestedUnderJudgesRealPaths(t *testing.T) {
	ctx := context.Background()
	db := mustOpenCoreDB(t)
	admin := mustAdmin(t, db, "roots-admin")

	root := t.TempDir()
	host := filepath.Join(root, "host")
	if err := os.MkdirAll(filepath.Join(host, "sub", "leaf"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "other"), 0o755); err != nil {
		t.Fatal(err)
	}
	// 父空间经符号链接纳管:绑定字面路径 <root>/alias,真实路径 <root>/host
	// ——与子空间绑定字面路径 <root>/host/sub 没有字面前缀关系。
	if err := os.Symlink(host, filepath.Join(root, "alias")); err != nil {
		t.Fatal(err)
	}
	bind := func(name, path string) string {
		t.Helper()
		space, _, err := storage.CreateSpaceWithBinding(ctx, db,
			storage.SpaceSpec{Name: name, Management: storage.ManagementExternal},
			storage.BindingSpec{Provider: "fslocal", FsUUID: "fs-" + name, Path: path})
		if err != nil {
			t.Fatalf("register space %q at %q: %v", name, path, err)
		}
		return space.UID
	}
	parent := bind("parent", filepath.Join(root, "alias"))
	child := bind("child", filepath.Join(host, "sub"))
	leaf := bind("leaf", filepath.Join(host, "sub", "leaf"))
	other := bind("other", filepath.Join(root, "other"))
	// 未装载的路径树:字面上严格嵌套,真实路径不可证。
	gone := bind("gone", filepath.Join(root, "gone"))
	goneChild := bind("gone-child", filepath.Join(root, "gone", "child"))

	roots, err := storageRootsSource{db: db}.ListRoots(ctx, admin.UID)
	if err != nil {
		t.Fatalf("ListRoots: %v", err)
	}
	nested := make(map[string]string, len(roots))
	for _, r := range roots {
		nested[r.ID] = r.NestedUnder
	}
	if len(nested) != 6 {
		t.Fatalf("fixture premise broken: %d roots listed, want 6 (admin sees every bound space)", len(nested))
	}
	for _, tc := range []struct{ id, want, why string }{
		{child, parent, "the child's real path lies under the symlink-registered parent's real path"},
		{leaf, child, "the deepest proven ancestor wins"},
		{parent, "", "the parent is top-level"},
		{other, "", "a sibling is top-level"},
		{goneChild, "", "an unprovable real path proves no ancestry — top-level, never a literal-prefix fallback"},
		{gone, "", "an unprovable real path is top-level"},
	} {
		if nested[tc.id] != tc.want {
			t.Errorf("NestedUnder = %q, want %q (%s)", nested[tc.id], tc.want, tc.why)
		}
	}
}
