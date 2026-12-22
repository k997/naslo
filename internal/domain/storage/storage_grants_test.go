package storage

// storage_grants_test.go — Storage 授权行与有效授权求值验收(naslo-oivm.1,
// architecture.md §5.1/§6.1/§6.2):
//   - 求值三形状:admin 全量(有绑定空间)/直接+继承(父授权覆盖后代)/
//     子级授权不向上;
//   - 求值零缓存、只认绑定行真实挂载路径(无绑定=不可达);
//   - AuthorizeStorageRW 单空间判定 typed 拒(PERMISSION_DENIED/NOT_FOUND);
//   - 授权行动词:upsert、同事务主体存在性、无绑定空间 DEPENDENCY_BLOCKED;
//   - 审计:storage.grant/storage.revoke 同事务;审计写失败=授权行回滚
//     (2ea0 形状,审计面损坏以 DROP TABLE 注入);
//   - 删除守卫:授权行是引用面,阻塞空间删除;
//   - 词汇逐字钉回 identity 角色面/audit 白名单(_test 跨包合法)。
//
// 主体词汇:裸主体 UID(非 GROUP:USER/APP/PROTOCOL,naslo-8pdi 起协议
// 专用账户放行,TestSetStorageGrantAdmitsProtocolAccount 钉回)或
// "group:<组UID>"。

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"naslo/internal/domain/audit"
	"naslo/internal/domain/identity"
	"naslo/internal/errs"
	"naslo/internal/jsonx"
	"naslo/internal/sqlite"
)

// mustOpenGrantDB bootstraps a fresh control database (full migration
// chain) for the grant tests.
func mustOpenGrantDB(t *testing.T) *sqlite.DB {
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

// mustBoundSpace 创建空间并纳管到给定挂载路径(强字段满足 DDL CHECK,
// 路径即求值的事实依据)。绑定路径映射到本测试的真实目录树
// (mustHostPath):naslo-0jac8③ 起继承判定按解析后真实路径比较,虚构
// 字面路径(fail-closed 不解析)无法表达祖先关系;字面嵌套/兄弟/同路径
// 的形状在映射后逐字保持。
func mustBoundSpace(t *testing.T, db *sqlite.DB, name, path string) Space {
	t.Helper()
	if path == "" {
		return mustCreateSpace(t, db, name)
	}
	return mustBoundSpaceAt(t, db, name, mustHostPath(t, db, path))
}

// mustBoundSpaceAt 在给定的真实宿主路径纳管空间(调用方负责路径形态:
// 符号链接测试需要「字面嵌套、真实不嵌套」的绑定)。
func mustBoundSpaceAt(t *testing.T, db *sqlite.DB, name, hostPath string) Space {
	t.Helper()
	ctx := context.Background()
	s := mustCreateSpace(t, db, name)
	if _, err := AdoptSpace(ctx, db, s.UID, s.EntityVersion, BindingSpec{
		Provider: "test-tree", FsUUID: "fs-" + name, Path: hostPath,
	}); err != nil {
		t.Fatalf("adopt space %q at %q: %v", name, hostPath, err)
	}
	return s
}

// grantPathBases 给每个测试库一个真实目录基(同一测试的全部字面绑定路径
// 映射到同一棵树,祖先/兄弟/同路径关系保持)。
var grantPathBases sync.Map // *sqlite.DB → base dir

// grantPathBase 返回本测试库的宿主路径基(首访创建,测试结束由 t.TempDir
// 回收)。
func grantPathBase(t *testing.T, db *sqlite.DB) string {
	t.Helper()
	if v, ok := grantPathBases.Load(db); ok {
		return v.(string)
	}
	base := t.TempDir()
	grantPathBases.Store(db, base)
	t.Cleanup(func() { grantPathBases.Delete(db) })
	return base
}

// mustHostPath 把一个字面绑定路径(/srv/export 一类)映射到本测试的真实
// 目录树并建出目录:同字面路径落在同一真实目录,嵌套关系逐字保持。
func mustHostPath(t *testing.T, db *sqlite.DB, literal string) string {
	t.Helper()
	clean := filepath.Clean(literal)
	if !filepath.IsAbs(clean) {
		t.Fatalf("test binding path %q must be absolute", literal)
	}
	host := filepath.Join(grantPathBase(t, db), strings.TrimPrefix(clean, "/"))
	if err := os.MkdirAll(host, 0o755); err != nil {
		t.Fatalf("create host dir for binding %q: %v", literal, err)
	}
	return host
}

func mustAdminUser(t *testing.T, db *sqlite.DB, name string) identity.Principal {
	t.Helper()
	p, err := identity.CreateUser(context.Background(), db, identity.UserCreateSpec{Name: name})
	if err != nil {
		t.Fatalf("create user %q: %v", name, err)
	}
	if _, err := identity.SetPrincipalRole(context.Background(), db, p.UID, identity.RoleAdmin); err != nil {
		t.Fatalf("grant admin role to %q: %v", name, err)
	}
	return p
}

func mustPlainUser(t *testing.T, db *sqlite.DB, name string) identity.Principal {
	t.Helper()
	p, err := identity.CreateUser(context.Background(), db, identity.UserCreateSpec{Name: name})
	if err != nil {
		t.Fatalf("create user %q: %v", name, err)
	}
	return p
}

func mustSetGrant(t *testing.T, db *sqlite.DB, spaceUID, subject, actor string) StorageGrantRow {
	t.Helper()
	row, err := SetStorageGrant(context.Background(), db, spaceUID, subject, actor)
	if err != nil {
		t.Fatalf("set grant %s on %s: %v", subject, spaceUID, err)
	}
	return row
}

// --- 求值三形状 -------------------------------------------------------------

// admin 全量:RoleAdmin 主体拿到全部有绑定空间;无绑定行(External)的
// 空间不可达,对 admin 也不例外(求值只认绑定行真实挂载路径)。
func TestEffectiveStorageRWAdminCoversAllBoundSpaces(t *testing.T) {
	db := mustOpenGrantDB(t)
	ctx := context.Background()

	bound1 := mustBoundSpace(t, db, "tank", "/srv/tank")
	bound2 := mustBoundSpace(t, db, "media", "/srv/media")
	mustBoundSpace(t, db, "external", "") // 无绑定:对谁都不可达
	admin := mustAdminUser(t, db, "boss")

	got, err := EffectiveStorageRW(ctx, db, admin.UID)
	if err != nil {
		t.Fatalf("EffectiveStorageRW(admin): %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("admin coverage size = %d (%v), want exactly the 2 bound spaces", len(got), got)
	}
	for _, uid := range []string{bound1.UID, bound2.UID} {
		if _, ok := got[uid]; !ok {
			t.Fatalf("admin coverage missing bound space %s (got %v)", uid, got)
		}
	}
}

// 直接+继承:父级授权覆盖父空间自身与绑定路径之下的全部后代空间;
// 组授权经成员关系并入;无绑定空间被授权时不产生任何覆盖。
func TestEffectiveStorageRWDirectAndInherited(t *testing.T) {
	db := mustOpenGrantDB(t)
	ctx := context.Background()

	parent := mustBoundSpace(t, db, "srv", "/srv/export")
	child := mustBoundSpace(t, db, "media", "/srv/export/media")
	grandchild := mustBoundSpace(t, db, "movies", "/srv/export/media/movies")
	outside := mustBoundSpace(t, db, "other", "/home")
	unbound := mustBoundSpace(t, db, "loose", "")

	alice := mustPlainUser(t, db, "alice")
	group, err := identity.CreateGroup(ctx, db, "media-team")
	if err != nil {
		t.Fatalf("create group: %v", err)
	}
	if err := identity.AddGroupMember(ctx, db, group.UID, alice.UID); err != nil {
		t.Fatalf("add alice to group: %v", err)
	}

	// 组授权在父空间:alice 经成员关系继承(直接授权 ∪ 组授权)。
	mustSetGrant(t, db, parent.UID, "group:"+group.UID, "usr-admin0000000000")

	got, err := EffectiveStorageRW(ctx, db, alice.UID)
	if err != nil {
		t.Fatalf("EffectiveStorageRW(alice): %v", err)
	}
	for _, want := range []string{parent.UID, child.UID, grandchild.UID} {
		if _, ok := got[want]; !ok {
			t.Fatalf("alice coverage missing %s (got %v): parent grant must cover the space itself and every descendant binding path", want, got)
		}
	}
	if _, ok := got[outside.UID]; ok {
		t.Fatalf("alice coverage includes unrelated space %s: prefix discipline broken (got %v)", outside.UID, got)
	}
	if _, ok := got[unbound.UID]; ok {
		t.Fatalf("alice coverage includes unbound space %s: 无绑定=不可达 (got %v)", unbound.UID, got)
	}
}

// 子级授权不向上:子空间上的授权只覆盖子空间及其后代,绝不扩展到父级
// 或兄弟空间(§5.1)。
func TestEffectiveStorageRWChildGrantDoesNotPropagateUp(t *testing.T) {
	db := mustOpenGrantDB(t)
	ctx := context.Background()

	parent := mustBoundSpace(t, db, "srv", "/srv/export")
	child := mustBoundSpace(t, db, "media", "/srv/export/media")
	sibling := mustBoundSpace(t, db, "docs", "/srv/export/docs")
	bob := mustPlainUser(t, db, "bob")

	mustSetGrant(t, db, child.UID, bob.UID, "usr-admin0000000000")

	got, err := EffectiveStorageRW(ctx, db, bob.UID)
	if err != nil {
		t.Fatalf("EffectiveStorageRW(bob): %v", err)
	}
	if _, ok := got[child.UID]; !ok {
		t.Fatalf("bob coverage missing the directly granted child %s (got %v)", child.UID, got)
	}
	for _, forbidden := range []string{parent.UID, sibling.UID} {
		if _, ok := got[forbidden]; ok {
			t.Fatalf("bob coverage includes %s: a child grant must never propagate up or sideways (got %v)", forbidden, got)
		}
	}
}

// 撤销父级授权只撤销由该授权产生的继承权:子级直接授权继续有效。
func TestEffectiveStorageRWRevokingParentKeepsDirectChildGrant(t *testing.T) {
	db := mustOpenGrantDB(t)
	ctx := context.Background()

	parent := mustBoundSpace(t, db, "srv", "/srv/export")
	child := mustBoundSpace(t, db, "media", "/srv/export/media")
	carol := mustPlainUser(t, db, "carol")

	mustSetGrant(t, db, parent.UID, carol.UID, "usr-admin0000000000")
	mustSetGrant(t, db, child.UID, carol.UID, "usr-admin0000000000")
	if err := DeleteStorageGrant(ctx, db, parent.UID, carol.UID, ""); err != nil {
		t.Fatalf("delete parent grant: %v", err)
	}

	got, err := EffectiveStorageRW(ctx, db, carol.UID)
	if err != nil {
		t.Fatalf("EffectiveStorageRW(carol): %v", err)
	}
	if _, ok := got[child.UID]; !ok {
		t.Fatalf("carol lost the independent child grant %s after the parent revoke (got %v)", child.UID, got)
	}
	if _, ok := got[parent.UID]; ok {
		t.Fatalf("carol still covers the revoked parent %s (got %v)", parent.UID, got)
	}
}

// 证据通道失效 fail-closed:角色证据读不出(表缺席)时求值报错,绝不
// 以"非 admin"静默降级继续。
func TestEffectiveStorageRWFailsClosedWhenRoleEvidenceUnavailable(t *testing.T) {
	db := mustOpenGrantDB(t)
	ctx := context.Background()
	mustBoundSpace(t, db, "tank", "/srv/tank")
	admin := mustAdminUser(t, db, "boss")

	if err := db.Mutate(ctx, func(tx *sql.Tx) error {
		_, err := tx.Exec("DROP TABLE principal_roles")
		return err
	}); err != nil {
		t.Fatalf("drop principal_roles: %v", err)
	}
	if _, err := EffectiveStorageRW(ctx, db, admin.UID); err == nil {
		t.Fatal("EffectiveStorageRW must fail closed when the role evidence channel is unreadable, not silently degrade to the non-admin branch")
	}
}

// 段边界:/srv/exported 不得被 /srv/export 的授权覆盖(前缀按 / 边界,
// 不做裸字符串 HasPrefix)。
func TestEffectiveStorageRWRespectsSegmentBoundary(t *testing.T) {
	db := mustOpenGrantDB(t)
	ctx := context.Background()

	anchor := mustBoundSpace(t, db, "export", "/srv/export")
	lookalike := mustBoundSpace(t, db, "exported", "/srv/exported")
	dan := mustPlainUser(t, db, "dan")
	mustSetGrant(t, db, anchor.UID, dan.UID, "usr-admin0000000000")

	got, err := EffectiveStorageRW(ctx, db, dan.UID)
	if err != nil {
		t.Fatalf("EffectiveStorageRW(dan): %v", err)
	}
	if _, ok := got[lookalike.UID]; ok {
		t.Fatalf("dan coverage includes %q: %q is not under %q by segment boundary", lookalike.UID, "/srv/exported", "/srv/export")
	}
	if _, ok := got[anchor.UID]; !ok {
		t.Fatalf("dan coverage missing the granted space itself %s", anchor.UID)
	}
}

// 同字面路径两空间互不为后代(naslo-cvn4):S/T 绑定同一字面路径、仅 S
// 有授权行时,S 的授权只覆盖 S 自身与真后代,绝不传播到同路径他空间 T
// (T 只能靠自己的授权行可达);继承展开与 ListInheritedGrants 读面、
// wiring 前缀投影(相等不算后代)三处同一语义。
func TestEffectiveStorageRWSameLiteralPathSpacesDoNotPropagate(t *testing.T) {
	db := mustOpenGrantDB(t)
	ctx := context.Background()

	s := mustBoundSpace(t, db, "srv-a", "/srv/export")
	twin := mustBoundSpace(t, db, "srv-b", "/srv/export") // 同字面路径他空间
	descendant := mustBoundSpace(t, db, "media", "/srv/export/media")
	alice := mustPlainUser(t, db, "alice")
	mustSetGrant(t, db, s.UID, alice.UID, "usr-admin0000000000")

	// (a) 求值面:S 的授权覆盖 S 自身,不覆盖同路径他空间 T。
	got, err := EffectiveStorageRW(ctx, db, alice.UID)
	if err != nil {
		t.Fatalf("EffectiveStorageRW(alice): %v", err)
	}
	if _, ok := got[s.UID]; !ok {
		t.Fatalf("alice coverage missing the granted space itself %s (got %v)", s.UID, got)
	}
	if _, ok := got[twin.UID]; ok {
		t.Fatalf("alice coverage includes same-path space %s: 相等路径不算后代,S 的授权不传播到同字面路径的他空间 (got %v)", twin.UID, got)
	}
	if err := AuthorizeStorageRW(ctx, db, alice.UID, twin.UID); !errs.Is(err, errs.CodePermissionDenied) {
		t.Fatalf("AuthorizeStorageRW(alice, twin): err = %v, want typed PERMISSION_DENIED", err)
	}

	// (b) 读面一致:T 的继承来源为空(S 在同路径上不是 T 的祖先)。
	inherited, err := ListInheritedGrants(ctx, db, twin.UID)
	if err != nil {
		t.Fatalf("ListInheritedGrants(twin): %v", err)
	}
	if len(inherited) != 0 {
		t.Fatalf("twin inherited rows = %v, want none (同路径他空间不是后代)", inherited)
	}

	// (d) 真后代继承不回归:S 的授权仍覆盖路径之下的后代空间。
	if _, ok := got[descendant.UID]; !ok {
		t.Fatalf("alice coverage missing descendant %s (got %v): 真后代的继承不得回归", descendant.UID, got)
	}

	// (c) 自身/他者授权行为不变:T 有自己的授权行才可达(typed 语义:
	// 无行→不可达,有行→RW)。
	mustSetGrant(t, db, twin.UID, alice.UID, "usr-admin0000000000")
	got, err = EffectiveStorageRW(ctx, db, alice.UID)
	if err != nil {
		t.Fatalf("EffectiveStorageRW(alice) after twin grant: %v", err)
	}
	if _, ok := got[twin.UID]; !ok {
		t.Fatalf("alice coverage missing twin %s after its own grant row (got %v)", twin.UID, got)
	}
}

// TestEffectiveStorageRWInheritanceResolvesRealPaths(修前红,naslo-0jac8③):
// 授权继承按绑定路径的字面 Clean 前缀判定时,「字面嵌套但真实路径不嵌套」
// 的形态会让 B 空间从 A 的授权继承——绑定行存的是观察时 Clean 后的字面
// 路径,而 §5.1 的祖先关系是规范化真实路径的祖先关系。
//
// 本测构造:/base/tree/export 是真目录;A 绑定它;/base/tree/export/media
// 是符号链接,指向 /base/elsewhere(树外真目录);B 绑定该符号链接路径。
// 字面看 B 在 A 之下,真实看 B 与 A 无关:
//
//   - 现状(修前):B 从 A 继承授权——本测试断言「会继承」先行证实缝隙;
//   - 修后:A 的授权只覆盖 A 自己;解析失败(fail-closed)不继承;正常
//     字面+真实嵌套仍继承(对照腿)。
func TestEffectiveStorageRWInheritanceResolvesRealPaths(t *testing.T) {
	db := mustOpenGrantDB(t)
	ctx := context.Background()
	base := t.TempDir()

	exportDir := filepath.Join(base, "tree", "export")
	if err := os.MkdirAll(exportDir, 0o755); err != nil {
		t.Fatalf("mkdir export dir: %v", err)
	}
	elsewhereDir := filepath.Join(base, "elsewhere")
	if err := os.MkdirAll(elsewhereDir, 0o755); err != nil {
		t.Fatalf("mkdir elsewhere dir: %v", err)
	}
	// 字面嵌套:export/media → 树外真目录(符号链接)。
	linkDir := filepath.Join(exportDir, "media")
	if err := os.Symlink(elsewhereDir, linkDir); err != nil {
		t.Fatalf("symlink %s -> %s: %v", linkDir, elsewhereDir, err)
	}

	parent := mustBoundSpaceAt(t, db, "export", exportDir)
	linked := mustBoundSpaceAt(t, db, "linked", linkDir)
	// 对照腿:真实且字面都嵌套的后代(不回归)。
	realSub := filepath.Join(exportDir, "real-sub")
	if err := os.MkdirAll(realSub, 0o755); err != nil {
		t.Fatalf("mkdir real-sub: %v", err)
	}
	realChild := mustBoundSpaceAt(t, db, "real-child", realSub)
	alice := mustPlainUser(t, db, "alice")
	group := mustGroupForList(t, db) // 仅用于噪声主体,不参与断言
	_ = group
	mustSetGrant(t, db, parent.UID, alice.UID, "usr-admin0000000000")

	got, err := EffectiveStorageRW(ctx, db, alice.UID)
	if err != nil {
		t.Fatalf("EffectiveStorageRW(alice): %v", err)
	}
	if _, ok := got[parent.UID]; !ok {
		t.Fatalf("alice coverage missing the granted space itself %s (got %v)", parent.UID, got)
	}
	// 修前形状:字面前缀让 linked 继承。修后必须不继承。
	if _, ok := got[linked.UID]; ok {
		t.Fatalf("alice coverage includes %s: a binding whose literal path nests but whose resolved real path points outside must not inherit (literal-prefix hole)", linked.UID)
	}
	if err := AuthorizeStorageRW(ctx, db, alice.UID, linked.UID); !errs.Is(err, errs.CodePermissionDenied) {
		t.Fatalf("AuthorizeStorageRW(alice, linked): err = %v, want typed PERMISSION_DENIED (the real path is outside the anchor)", err)
	}
	// 读面一致:linked 的继承来源为空。
	inherited, err := ListInheritedGrants(ctx, db, linked.UID)
	if err != nil {
		t.Fatalf("ListInheritedGrants(linked): %v", err)
	}
	if len(inherited) != 0 {
		t.Fatalf("linked inherited rows = %v, want none (真实路径不嵌套)", inherited)
	}
	// 对照腿:正常嵌套(字面与真实都嵌套)不回归。
	if _, ok := got[realChild.UID]; !ok {
		t.Fatalf("alice coverage missing real descendant %s (got %v): normal nested bindings must keep inheriting", realChild.UID, got)
	}
	if err := AuthorizeStorageRW(ctx, db, alice.UID, realChild.UID); err != nil {
		t.Fatalf("alice on real descendant: %v", err)
	}
}

// TestEffectiveStorageRWInheritanceFailsClosedOnUnresolvablePath(修前红,
// naslo-0jac8③):绑定路径在求值时解析失败(目录已消失)必须 fail-closed
// ——不继承(而不是回落到字面比较,让指向远端的过期绑定继续吃授权)。
// 已授权的空间自身仍按「直接授权行」覆盖(那是行事实,不是路径推断)。
func TestEffectiveStorageRWInheritanceFailsClosedOnUnresolvablePath(t *testing.T) {
	db := mustOpenGrantDB(t)
	ctx := context.Background()
	base := t.TempDir()

	parentDir := filepath.Join(base, "export")
	if err := os.MkdirAll(filepath.Join(parentDir, "gone"), 0o755); err != nil {
		t.Fatalf("mkdir parent tree: %v", err)
	}
	parent := mustBoundSpaceAt(t, db, "export", parentDir)
	child := mustBoundSpaceAt(t, db, "gone-child", filepath.Join(parentDir, "gone"))
	bob := mustPlainUser(t, db, "bob")
	mustSetGrant(t, db, parent.UID, bob.UID, "usr-admin0000000000")

	// 父级授权在崩溃前:child 真实嵌套,继承成立(对照腿)。
	got, err := EffectiveStorageRW(ctx, db, bob.UID)
	if err != nil {
		t.Fatalf("EffectiveStorageRW(bob): %v", err)
	}
	if _, ok := got[child.UID]; !ok {
		t.Fatalf("bob coverage missing nested child %s before the directory vanishes (got %v)", child.UID, got)
	}

	// 子空间绑定目录消失:解析失败。修前字面比较仍判继承;修后 fail-closed
	// 不继承(不可证的祖先关系不是祖先关系)。
	if err := os.RemoveAll(filepath.Join(parentDir, "gone")); err != nil {
		t.Fatalf("remove child dir: %v", err)
	}
	got, err = EffectiveStorageRW(ctx, db, bob.UID)
	if err != nil {
		t.Fatalf("EffectiveStorageRW(bob) after the binding dir vanished: %v", err)
	}
	if _, ok := got[child.UID]; ok {
		t.Fatalf("bob coverage includes %s whose binding path no longer resolves: inheritance must fail closed (got %v)", child.UID, got)
	}
	if _, ok := got[parent.UID]; !ok {
		t.Fatalf("bob lost the directly granted space %s (the grant row is a row fact, not a path inference)", parent.UID)
	}
}

// --- AuthorizeStorageRW -----------------------------------------------------

func TestAuthorizeStorageRWVerdicts(t *testing.T) {
	db := mustOpenGrantDB(t)
	ctx := context.Background()

	parent := mustBoundSpace(t, db, "srv", "/srv/export")
	child := mustBoundSpace(t, db, "media", "/srv/export/media")
	outside := mustBoundSpace(t, db, "other", "/home")
	admin := mustAdminUser(t, db, "boss")
	alice := mustPlainUser(t, db, "alice")
	mustSetGrant(t, db, parent.UID, alice.UID, "usr-admin0000000000")

	if err := AuthorizeStorageRW(ctx, db, alice.UID, child.UID); err != nil {
		t.Fatalf("alice on descendant: %v", err)
	}
	if err := AuthorizeStorageRW(ctx, db, alice.UID, parent.UID); err != nil {
		t.Fatalf("alice on granted space itself: %v", err)
	}
	err := AuthorizeStorageRW(ctx, db, alice.UID, outside.UID)
	if !errs.Is(err, errs.CodePermissionDenied) {
		t.Fatalf("alice on unrelated space: err = %v, want typed PERMISSION_DENIED", err)
	}
	if err := AuthorizeStorageRW(ctx, db, admin.UID, outside.UID); err != nil {
		t.Fatalf("admin on bound space: %v", err)
	}
	if err := AuthorizeStorageRW(ctx, db, admin.UID, "spc-missing00000000"); !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("admin on missing space: err = %v, want typed NOT_FOUND", err)
	}
	if err := AuthorizeStorageRW(ctx, db, alice.UID, "spc-missing00000000"); !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("alice on missing space: err = %v, want typed NOT_FOUND", err)
	}
}

// --- 授权行动词 -------------------------------------------------------------

func TestSetStorageGrantUpsertKeepsCreatedAt(t *testing.T) {
	db := mustOpenGrantDB(t)
	ctx := context.Background()
	space := mustBoundSpace(t, db, "tank", "/srv/tank")
	alice := mustPlainUser(t, db, "alice")

	first := mustSetGrant(t, db, space.UID, alice.UID, "")
	// fixture 显式两个时刻:首行时间戳直接钉回一个确定的过去时刻,第二次
	// 设值的 now 严格晚于它由构造保证——两次写入的时间戳分离不依赖墙钟
	// 推进(SetStorageGrant 无钟缝可注,最小改法是回写首行,零 sleep)。
	past := first.CreatedAt.Add(-time.Hour)
	if err := db.Mutate(ctx, func(tx *sql.Tx) error {
		res, err := tx.Exec(`UPDATE storage_grants SET created_at = ?, updated_at = ? WHERE space_id = ? AND subject = ?`,
			jsonx.FormatTime(past), jsonx.FormatTime(past), space.UID, alice.UID)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n != 1 {
			return fmt.Errorf("backdate first grant row affected %d rows, want 1", n)
		}
		return nil
	}); err != nil {
		t.Fatalf("backdate first grant row: %v", err)
	}
	second, err := SetStorageGrant(ctx, db, space.UID, alice.UID, "")
	if err != nil {
		t.Fatalf("re-set grant: %v", err)
	}
	if !second.CreatedAt.Equal(past) {
		t.Fatalf("upsert moved created_at: %v → %v (created_at must be preserved)", past, second.CreatedAt)
	}
	if !second.UpdatedAt.After(past) {
		t.Fatalf("upsert did not advance updated_at: %v → %v", past, second.UpdatedAt)
	}
	rows, err := ListStorageGrants(ctx, db, space.UID)
	if err != nil {
		t.Fatalf("list grants: %v", err)
	}
	if len(rows) != 1 {
		t.Fatalf("grant rows = %d, want 1 (upsert overwrites, never duplicates)", len(rows))
	}
	if rows[0].Subject != alice.UID {
		t.Fatalf("grant row subject = %q, want %q", rows[0].Subject, alice.UID)
	}
}

func TestSetStorageGrantRefusals(t *testing.T) {
	db := mustOpenGrantDB(t)
	ctx := context.Background()
	bound := mustBoundSpace(t, db, "tank", "/srv/tank")
	unbound := mustBoundSpace(t, db, "loose", "")
	alice := mustPlainUser(t, db, "alice")
	group := mustGroupForList(t, db)

	// 无绑定空间:授权无对象(DEPENDENCY_BLOCKED,不静默落死行)。
	if _, err := SetStorageGrant(ctx, db, unbound.UID, alice.UID, ""); !errs.Is(err, errs.CodeDependencyBlocked) {
		t.Fatalf("set grant on unbound space: err = %v, want typed DEPENDENCY_BLOCKED", err)
	}
	// 空间不存在:NOT_FOUND。
	if _, err := SetStorageGrant(ctx, db, "spc-missing00000000", alice.UID, ""); !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("set grant on missing space: err = %v, want typed NOT_FOUND", err)
	}
	// 裸组 UID:永远匹配不到求值,SCHEMA_INVALID 并写明组形状。
	if _, err := SetStorageGrant(ctx, db, bound.UID, group.UID, ""); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("bare group uid subject: err = %v, want typed SCHEMA_INVALID", err)
	}
	// 引用不存在的主体:NOT_FOUND。
	if _, err := SetStorageGrant(ctx, db, bound.UID, "usr-missing00000000", ""); !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("missing principal subject: err = %v, want typed NOT_FOUND", err)
	}
	// 组形状必须指向 GROUP 主体。
	if _, err := SetStorageGrant(ctx, db, bound.UID, "group:"+alice.UID, ""); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("group:<user uid>: err = %v, want typed SCHEMA_INVALID", err)
	}
	// 空主体/带空白主体:SCHEMA_INVALID。
	if _, err := SetStorageGrant(ctx, db, bound.UID, "", ""); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("empty subject: err = %v, want typed SCHEMA_INVALID", err)
	}
	if _, err := SetStorageGrant(ctx, db, bound.UID, "usr-ali ce00000000", ""); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("subject with whitespace: err = %v, want typed SCHEMA_INVALID", err)
	}
}

// TestSetStorageGrantAdmitsProtocolAccount(naslo-8pdi):协议专用账户
// (principals.type=PROTOCOL)是合法的授权目标——主体校验放行(裸 UID 非
// GROUP 即可,§6.1 能力矩阵「SMB 文件访问:协议专用账户=已授权 Storage」),
// 且求值按裸 UID 命中(直接授权 ∪ 继承)。
func TestSetStorageGrantAdmitsProtocolAccount(t *testing.T) {
	db := mustOpenGrantDB(t)
	ctx := context.Background()
	bound := mustBoundSpace(t, db, "tank", "/srv/tank")
	descendant := mustBoundSpace(t, db, "tank-media", "/srv/tank/media")
	p, err := identity.CreatePrincipal(ctx, db, identity.PrincipalSpec{
		Source: identity.SourceLocal,
		Type:   "PROTOCOL",
		Name:   "immich-smb",
	})
	if err != nil {
		t.Fatalf("create protocol principal: %v", err)
	}
	if _, err := SetStorageGrant(ctx, db, bound.UID, p.UID, ""); err != nil {
		t.Fatalf("set grant for protocol principal: %v", err)
	}
	covered, err := EffectiveStorageRW(ctx, db, p.UID)
	if err != nil {
		t.Fatalf("evaluate protocol principal coverage: %v", err)
	}
	if _, ok := covered[bound.UID]; !ok {
		t.Fatalf("protocol principal holds no grant on %s after direct grant", bound.UID)
	}
	if _, ok := covered[descendant.UID]; !ok {
		t.Fatalf("protocol principal grant on the parent does not reach descendant %s", descendant.UID)
	}
	if err := AuthorizeStorageRW(ctx, db, p.UID, descendant.UID); err != nil {
		t.Fatalf("authorize protocol principal on descendant: %v", err)
	}
	// 协议主体没有产品角色轴:role 面仍只对 USER 开口(SetPrincipalRole
	// 既有裁决),admin 臂不因类型扩展而打开。
	if _, err := identity.SetPrincipalRole(ctx, db, p.UID, identity.RoleAdmin); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("set role on protocol principal: err = %v, want typed SCHEMA_INVALID (roles apply to users only)", err)
	}
}

func TestDeleteStorageGrantRefusals(t *testing.T) {
	db := mustOpenGrantDB(t)
	ctx := context.Background()
	bound := mustBoundSpace(t, db, "tank", "/srv/tank")
	alice := mustPlainUser(t, db, "alice")

	// 行不存在:NOT_FOUND(调用方视图过期,不静默成功)。
	if err := DeleteStorageGrant(ctx, db, bound.UID, alice.UID, ""); !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("delete missing grant row: err = %v, want typed NOT_FOUND", err)
	}
	// 空间不存在:NOT_FOUND。
	if err := DeleteStorageGrant(ctx, db, "spc-missing00000000", alice.UID, ""); !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("delete grant on missing space: err = %v, want typed NOT_FOUND", err)
	}
}

// 授权行的移除不被解绑阻塞:停止管理(绑定行消失)后残留授权行仍必须
// 可清(否则解绑把行钉死);授权写入才要求可寻址绑定。
func TestDeleteStorageGrantAllowedAfterUnbind(t *testing.T) {
	db := mustOpenGrantDB(t)
	ctx := context.Background()
	space := mustBoundSpace(t, db, "tank", "/srv/tank")
	alice := mustPlainUser(t, db, "alice")
	mustSetGrant(t, db, space.UID, alice.UID, "")

	fresh, err := GetSpace(ctx, db, space.UID)
	if err != nil {
		t.Fatalf("re-read space: %v", err)
	}
	if err := ReleaseSpace(ctx, db, space.UID, fresh.EntityVersion); err != nil {
		t.Fatalf("release space: %v", err)
	}
	if err := DeleteStorageGrant(ctx, db, space.UID, alice.UID, ""); err != nil {
		t.Fatalf("delete grant after unbind: %v", err)
	}
}

func TestListStorageGrantsDeterministic(t *testing.T) {
	db := mustOpenGrantDB(t)
	ctx := context.Background()
	space := mustBoundSpace(t, db, "tank", "/srv/tank")
	alice := mustPlainUser(t, db, "alice")
	bob := mustPlainUser(t, db, "bob")
	mustSetGrant(t, db, space.UID, alice.UID, "")
	mustSetGrant(t, db, space.UID, bob.UID, "")
	mustSetGrant(t, db, space.UID, "group:"+mustGroupForList(t, db).UID, "")

	rows, err := ListStorageGrants(ctx, db, space.UID)
	if err != nil {
		t.Fatalf("list grants: %v", err)
	}
	if len(rows) != 3 {
		t.Fatalf("grant rows = %d, want 3", len(rows))
	}
	for i := 1; i < len(rows); i++ {
		if rows[i-1].Subject >= rows[i].Subject {
			t.Fatalf("grant rows not in subject order: %q then %q", rows[i-1].Subject, rows[i].Subject)
		}
		if rows[i].SpaceUID != space.UID {
			t.Fatalf("grant row space = %q, want %q", rows[i].SpaceUID, space.UID)
		}
	}
	if _, err := ListStorageGrants(ctx, db, "spc-missing00000000"); !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("list grants on missing space: err = %v, want typed NOT_FOUND", err)
	}
}

func mustGroupForList(t *testing.T, db *sqlite.DB) identity.Principal {
	t.Helper()
	g, err := identity.CreateGroup(context.Background(), db, "list-team")
	if err != nil {
		t.Fatalf("create group: %v", err)
	}
	return g
}

// --- 继承来源标注 ------------------------------------------------------------

func TestListInheritedGrantsAnnotatesSources(t *testing.T) {
	db := mustOpenGrantDB(t)
	ctx := context.Background()

	parent := mustBoundSpace(t, db, "srv", "/srv/export")
	child := mustBoundSpace(t, db, "media", "/srv/export/media")
	lookalike := mustBoundSpace(t, db, "exported", "/srv/exported")
	alice := mustPlainUser(t, db, "alice")
	bob := mustPlainUser(t, db, "bob")
	carol := mustPlainUser(t, db, "carol")
	mustSetGrant(t, db, parent.UID, alice.UID, "")
	mustSetGrant(t, db, child.UID, bob.UID, "")
	mustSetGrant(t, db, lookalike.UID, carol.UID, "")

	// child 的继承来源:parent 上的 alice(路径前缀成立);同段异路径的
	// lookalike 不算祖先;child 自己的直接行不算继承。
	inherited, err := ListInheritedGrants(ctx, db, child.UID)
	if err != nil {
		t.Fatalf("ListInheritedGrants(child): %v", err)
	}
	if len(inherited) != 1 {
		t.Fatalf("inherited rows = %d (%v), want exactly alice via parent", len(inherited), inherited)
	}
	row := inherited[0]
	if row.Subject != alice.UID || row.SourceSpaceUID != parent.UID {
		t.Fatalf("inherited row = %+v, want subject %s via source space %s", row, alice.UID, parent.UID)
	}
	// 输出携带绑定行的字面路径(存储形状不变):对照本测试映射出的宿主
	// 绑定路径(naslo-0jac8③ 起 fixture 用真实目录,断言跟随绑定值)。
	if row.SourceSpacePath != mustHostPath(t, db, "/srv/export") || row.SourceSpaceName != "srv" {
		t.Fatalf("inherited row facts = %+v, want the parent's bound path and name", row)
	}

	// parent 自己没有祖先:继承来源为空(自身行是直接事实,不是继承)。
	selfInherited, err := ListInheritedGrants(ctx, db, parent.UID)
	if err != nil {
		t.Fatalf("ListInheritedGrants(parent): %v", err)
	}
	if len(selfInherited) != 0 {
		t.Fatalf("parent inherited rows = %v, want none (相等不算后代)", selfInherited)
	}

	// 无绑定空间不可达:没有继承来源可判。
	unbound := mustBoundSpace(t, db, "loose", "")
	looseInherited, err := ListInheritedGrants(ctx, db, unbound.UID)
	if err != nil {
		t.Fatalf("ListInheritedGrants(unbound): %v", err)
	}
	if len(looseInherited) != 0 {
		t.Fatalf("unbound space inherited rows = %v, want none (无绑定=不可达)", looseInherited)
	}

	if _, err := ListInheritedGrants(ctx, db, "spc-missing00000000"); !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("ListInheritedGrants on missing space: err = %v, want typed NOT_FOUND", err)
	}
}

// --- 同事务审计 -------------------------------------------------------------

func TestStorageGrantAuditRows(t *testing.T) {
	db := mustOpenGrantDB(t)
	ctx := context.Background()
	space := mustBoundSpace(t, db, "tank", "/srv/tank")
	alice := mustPlainUser(t, db, "alice")

	mustSetGrant(t, db, space.UID, alice.UID, "usr-operator000000")
	var details string
	var src, result, actor string
	if err := db.Read(ctx, func(q sqlite.Querier) error {
		return q.QueryRowContext(ctx,
			`SELECT source, actor_id, result, details_json FROM audit_events WHERE action = ? AND target = ?`,
			auditActionStorageGrant, space.UID).Scan(&src, &actor, &result, &details)
	}); err != nil {
		t.Fatalf("read %s audit row: %v", auditActionStorageGrant, err)
	}
	if src != string(audit.SourceAPI) || result != string(audit.ResultOK) || actor != "usr-operator000000" {
		t.Fatalf("grant audit row = source %q actor %q result %q, want API/operator/OK", src, actor, result)
	}
	if !strings.Contains(details, alice.UID) || !strings.Contains(details, "storage_grant") {
		t.Fatalf("grant audit details = %q, want kind=storage_grant and the subject", details)
	}

	if err := DeleteStorageGrant(ctx, db, space.UID, alice.UID, "usr-operator000000"); err != nil {
		t.Fatalf("delete grant: %v", err)
	}
	var n int
	if err := db.Read(ctx, func(q sqlite.Querier) error {
		return q.QueryRowContext(ctx,
			"SELECT count(*) FROM audit_events WHERE action = ? AND target = ?",
			auditActionStorageRevoke, space.UID).Scan(&n)
	}); err != nil {
		t.Fatalf("count %s audit rows: %v", auditActionStorageRevoke, err)
	}
	if n != 1 {
		t.Fatalf("%s audit rows = %d, want 1", auditActionStorageRevoke, n)
	}
}

// 审计负例:审计写失败 = 授权行回滚(2ea0 形状,审计面损坏以
// DROP TABLE 注入;发射点的 INSERT 失败即整个事务回滚)。
func TestStorageGrantAuditFailureRollsBack(t *testing.T) {
	db := mustOpenGrantDB(t)
	ctx := context.Background()
	space := mustBoundSpace(t, db, "tank", "/srv/tank")
	alice := mustPlainUser(t, db, "alice")
	bob := mustPlainUser(t, db, "bob")
	mustSetGrant(t, db, space.UID, alice.UID, "usr-operator000000")

	if err := db.Mutate(ctx, func(tx *sql.Tx) error {
		_, err := tx.Exec("DROP TABLE audit_events")
		return err
	}); err != nil {
		t.Fatalf("drop audit_events: %v", err)
	}

	if _, err := SetStorageGrant(ctx, db, space.UID, bob.UID, "usr-operator000000"); err == nil {
		t.Fatal("set grant must fail when the audit write fails (same-transaction shape)")
	}
	if err := DeleteStorageGrant(ctx, db, space.UID, alice.UID, "usr-operator000000"); err == nil {
		t.Fatal("delete grant must fail when the audit write fails (same-transaction shape)")
	}
	rows, err := ListStorageGrants(ctx, db, space.UID)
	if err != nil {
		// ListStorageGrants 自身不读 audit_events;DROP 只影响审计表。
		t.Fatalf("list grants after failed-audit writes: %v", err)
	}
	if len(rows) != 1 || rows[0].Subject != alice.UID {
		t.Fatalf("grants after failed-audit writes = %+v, want the pre-existing row intact and zero new writes", rows)
	}
}

// 空 actor 不发射(系统级无会话动作无账可记)。
func TestStorageGrantWithoutActorSkipsAudit(t *testing.T) {
	db := mustOpenGrantDB(t)
	ctx := context.Background()
	space := mustBoundSpace(t, db, "tank", "/srv/tank")
	alice := mustPlainUser(t, db, "alice")
	mustSetGrant(t, db, space.UID, alice.UID, "")
	var n int
	if err := db.Read(ctx, func(q sqlite.Querier) error {
		return q.QueryRowContext(ctx,
			"SELECT count(*) FROM audit_events WHERE target = ?", space.UID).Scan(&n)
	}); err != nil {
		t.Fatalf("count audit rows: %v", err)
	}
	if n != 0 {
		t.Fatalf("audit rows with empty actor = %d, want 0 (无主体不发射)", n)
	}
}

// --- 删除守卫:授权行是引用面 ------------------------------------------------

func TestSpaceDeletionBlockedByGrantRows(t *testing.T) {
	db := mustOpenGrantDB(t)
	ctx := context.Background()
	space := mustBoundSpace(t, db, "tank", "/srv/tank")
	alice := mustPlainUser(t, db, "alice")
	mustSetGrant(t, db, space.UID, alice.UID, "")

	fresh, err := GetSpace(ctx, db, space.UID)
	if err != nil {
		t.Fatalf("re-read space: %v", err)
	}
	_, err = DeleteSpace(ctx, db, space.UID, fresh.EntityVersion)
	if !errs.Is(err, errs.CodeDependencyBlocked) {
		t.Fatalf("delete space with live grants: err = %v, want typed DEPENDENCY_BLOCKED", err)
	}
	var blockers []string
	if err := db.Read(ctx, func(q sqlite.Querier) error {
		var err error
		blockers, err = SpaceDeletionBlockers(ctx, q, space.UID)
		return err
	}); err != nil {
		t.Fatalf("read blockers: %v", err)
	}
	found := false
	for _, b := range blockers {
		if strings.Contains(b, "storage_grants.space_id") && strings.Contains(b, alice.UID) {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("blocker list must name storage_grants.space_id with the subject, got %v", blockers)
	}

	// 清掉授权行后删除照常(守卫不虚报)。
	if err := DeleteStorageGrant(ctx, db, space.UID, alice.UID, ""); err != nil {
		t.Fatalf("delete grant: %v", err)
	}
	fresh, err = GetSpace(ctx, db, space.UID)
	if err != nil {
		t.Fatalf("re-read space: %v", err)
	}
	if _, err := DeleteSpace(ctx, db, space.UID, fresh.EntityVersion); err != nil {
		t.Fatalf("delete space after grants cleared: %v", err)
	}
}

// --- 词汇钉测 ---------------------------------------------------------------

// 动作词汇逐字钉 audit 域白名单(域间零 import;_test 跨包合法;词汇
// 单点在 internal/domain/audit,漂移即红)。
func TestStorageGrantAuditWordsPinned(t *testing.T) {
	if auditActionStorageGrant != audit.ActionStorageGrant {
		t.Fatalf("storage grant audit word %q drifts from the audit whitelist %q",
			auditActionStorageGrant, audit.ActionStorageGrant)
	}
	if auditActionStorageRevoke != audit.ActionStorageRevoke {
		t.Fatalf("storage revoke audit word %q drifts from the audit whitelist %q",
			auditActionStorageRevoke, audit.ActionStorageRevoke)
	}
}

// admin 判定的角色字面钉 identity 角色面(principal_roles.role CHECK 词汇,
// v003 frozen;域间零 import,字面在本域以常量承载,漂移即红)。
func TestAdminRoleWordPinned(t *testing.T) {
	if roleAdminWord != identity.RoleAdmin {
		t.Fatalf("admin role word %q drifts from the identity role vocabulary %q",
			roleAdminWord, identity.RoleAdmin)
	}
}

// errs 类型化形状的整体防回归:求值/动词的拒绝都走 errs.Error 信封。
func TestGrantRefusalsAreTypedErrs(t *testing.T) {
	db := mustOpenGrantDB(t)
	ctx := context.Background()
	unbound := mustBoundSpace(t, db, "loose", "")
	_, err := SetStorageGrant(ctx, db, unbound.UID, "usr-alice0000000000", "")
	var e *errs.Error
	if !errors.As(err, &e) {
		t.Fatalf("refusals must be *errs.Error (typed envelope), got %T", err)
	}
}
