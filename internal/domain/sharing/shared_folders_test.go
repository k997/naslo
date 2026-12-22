package sharing

// Shared Folder 薄模型验收测试(naslo-f7k.1):
//   - 重叠/别名测试移植(旧仓 Nexora internal/domains/sharing 的
//     sharing_test.go 与 overlap_alias_test.go 场景,场景号逐条注释):
//     路径规范化、准入拒绝、同 backing 别名域共判、独立 backing 不
//     误伤(NX-0144 全家);
//   - 墓碑防名字复用:删除后重建同名被挡、路径释放可复用;
//   - CAS:stale entity_version 的删除被 typed 拒绝;重复删除是确定
//     性冲突,不静默成功。
//
// 测试不 import 其他 domain 包(domain 间零直接 import 的既有模式):
// storage 域的行(v005 storage_spaces/space_bindings)以裸 SQL 种子,
// 正是默认别名兜底 SQL 读取的两张表。

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"testing"
	"time"

	"naslo/internal/errs"
	"naslo/internal/jsonx"
	"naslo/internal/sqlite"
)

// testEpoch 是种子行使用的定宽 UTC 时刻(时间戳格式纪律:30 字符定宽)。
var testEpoch = time.Date(2026, 10, 4, 12, 0, 0, 0, time.UTC)

func mustOpenDB(t *testing.T) *sqlite.DB {
	t.Helper()
	db, err := sqlite.Open(sqlite.Config{
		Path:      t.TempDir() + "/control.db",
		Bootstrap: true,
	})
	if err != nil {
		t.Fatalf("open control db: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

// seedSpace 直插一条 storage_spaces 行与其 space_bindings 行(强字段
// fsUUID;provider/时间戳填定值)。这是"某块盘被登记为 Storage Space"
// 的落库形状;fsUUID 为空表示 External(无 binding 行)。
func seedSpace(t *testing.T, db *sqlite.DB, uid, name, fsUUID string) {
	t.Helper()
	err := db.Mutate(context.Background(), func(tx *sql.Tx) error {
		if _, err := tx.Exec(
			`INSERT INTO storage_spaces (id, name, management, availability,
			    confirmed_revision, observed_revision, entity_version, created_at, updated_at)
			 VALUES (?, ?, 'External', 'Unknown', 0, 0, 1, ?, ?)`,
			uid, name, jsonx.FormatTime(testEpoch), jsonx.FormatTime(testEpoch)); err != nil {
			return err
		}
		if fsUUID == "" {
			return nil
		}
		_, err := tx.Exec(
			`INSERT INTO space_bindings (id, space_id, provider, fs_uuid, wwn, serial, path, created_at)
			 VALUES (?, ?, 'fslocal', ?, '', '', '', ?)`,
			"sbnd-seed-"+uid, uid, fsUUID, jsonx.FormatTime(testEpoch))
		return err
	})
	if err != nil {
		t.Fatalf("seed space %s: %v", uid, err)
	}
}

// fakeAliasFacts/setFacts 注入装置已随别名端口缝收口删除(naslo-ccg.a):
// 同一 backing 事实的唯一活实现是包内 SQL 直读(alias.go sameBackingTx),
// 其契约由 TestSameBackingTxFallbackDomain 直调钉死。

// 旧场景:sharing_test.go/TestShareCanonicalizeNormalizesPath ——
// canonicalize 把 "/media//Movies/./" 归一为 "media/Movies" 落库。
func TestFolderCreationNormalizesPath(t *testing.T) {
	db := mustOpenDB(t)
	ctx := context.Background()
	seedSpace(t, db, "spc-a", "disk-a", "uuid-a")

	f, err := CreateFolder(ctx, db, FolderSpec{
		Name: "  Media  ", SpaceUID: "spc-a", Path: "/media//Movies/./", ReadOnly: true,
	})
	if err != nil {
		t.Fatalf("create folder: %v", err)
	}
	if f.Path != "media/Movies" {
		t.Errorf("stored path = %q, want media/Movies", f.Path)
	}
	if f.Name != "Media" {
		t.Errorf("stored name = %q, want Media (trimmed)", f.Name)
	}
	if !f.ReadOnly || f.Status != FolderActive || f.EntityVersion != 1 {
		t.Errorf("stored folder: %+v", f)
	}
	back, err := GetFolder(ctx, db, f.UID)
	if err != nil {
		t.Fatalf("get folder: %v", err)
	}
	if back.UID != f.UID || back.SpaceUID != "spc-a" || back.CreatedAt.IsZero() {
		t.Errorf("round-trip mismatch: %+v vs %+v", back, f)
	}
}

// 旧场景:sharing_test.go/TestShareAdmissionRejections —— path escape、
// 空路径、纯斜杠、点段、缺字段在准入处 typed SCHEMA_INVALID;未知 JSON
// 字段在旧仓由资源核 DecodeStrict 把守,naslo v1 的 spec 是 Go struct
// (无 JSON 入口),同形状约束由 BindingSpec.ConfigJSON 的 DecodeStrict
// 测试覆盖(share_bindings_test.go)。
func TestFolderAdmissionRejections(t *testing.T) {
	db := mustOpenDB(t)
	ctx := context.Background()
	seedSpace(t, db, "spc-a", "disk-a", "uuid-a")

	cases := map[string]FolderSpec{
		"path escape":   {Name: "x", SpaceUID: "spc-a", Path: "../x"},
		"empty path":    {Name: "x", SpaceUID: "spc-a", Path: ""},
		"slash only":    {Name: "x", SpaceUID: "spc-a", Path: "///"},
		"dot segments":  {Name: "x", SpaceUID: "spc-a", Path: "."},
		"missing name":  {Name: "  ", SpaceUID: "spc-a", Path: "a"},
		"missing space": {Name: "x", SpaceUID: "", Path: "a"},
	}
	for name, spec := range cases {
		if _, err := CreateFolder(ctx, db, spec); !errs.Is(err, errs.CodeSchemaInvalid) {
			t.Errorf("%s: err = %v, want SCHEMA_INVALID", name, err)
		}
	}
	// 未知空间:typed NOT_FOUND(反枚举形状同旧仓 StorageRefChecker)。
	if _, err := CreateFolder(ctx, db, FolderSpec{Name: "x", SpaceUID: "spc-missing", Path: "a"}); !errs.Is(err, errs.CodeNotFound) {
		t.Errorf("unknown space: err = %v, want NOT_FOUND", err)
	}
	// 被拒的尝试不落任何行。
	list, err := ListFolders(ctx, db)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(list) != 0 {
		t.Fatalf("rejected creates left rows: %+v", list)
	}
}

// 旧场景:reserved_path_test.go/TestShareAdmissionRejectsReservedNamespace
// —— 任何 .naslo- 组件(根、深度)在准入处拒绝,不留行。
func TestFolderAdmissionRejectsReservedNamespace(t *testing.T) {
	db := mustOpenDB(t)
	ctx := context.Background()
	seedSpace(t, db, "spc-a", "disk-a", "uuid-a")

	for _, path := range []string{".naslo-staging/data", "media/.naslo-trash/data", ".naslo-anything"} {
		if _, err := CreateFolder(ctx, db, FolderSpec{Name: "s-" + path, SpaceUID: "spc-a", Path: path}); !errs.Is(err, errs.CodeSchemaInvalid) {
			t.Fatalf("folder with path %q must be refused, got %v", path, err)
		}
	}
	list, _ := ListFolders(ctx, db)
	if len(list) != 0 {
		t.Fatalf("refused creates left rows: %+v", list)
	}
}

// 旧场景:sharing.go 注释的段边界语义(same-uid 重叠)——同一空间上
// 祖先/后代/相等路径拒绝;字符级前缀与无关路径放行。
func TestFolderOverlapRejectedOnSameSpace(t *testing.T) {
	db := mustOpenDB(t)
	ctx := context.Background()
	seedSpace(t, db, "spc-a", "disk-a", "uuid-a")

	if _, err := CreateFolder(ctx, db, FolderSpec{Name: "media", SpaceUID: "spc-a", Path: "media"}); err != nil {
		t.Fatalf("seed folder: %v", err)
	}
	// 子树重叠:typed DEPENDENCY_BLOCKED(409 Blocked,不重试)。
	_, err := CreateFolder(ctx, db, FolderSpec{Name: "movies", SpaceUID: "spc-a", Path: "media/movies"})
	if !errs.Is(err, errs.CodeDependencyBlocked) {
		t.Fatalf("descendant overlap: err = %v, want DEPENDENCY_BLOCKED", err)
	}
	// 等值重叠。
	if _, err := CreateFolder(ctx, db, FolderSpec{Name: "media2", SpaceUID: "spc-a", Path: "/media/"}); !errs.Is(err, errs.CodeDependencyBlocked) {
		t.Fatalf("equal overlap: err = %v, want DEPENDENCY_BLOCKED", err)
	}
	// 字符级前缀与无关路径不是重叠(旧仓 overlaps 表逐行)。
	if _, err := CreateFolder(ctx, db, FolderSpec{Name: "mediatwo", SpaceUID: "spc-a", Path: "media2"}); err != nil {
		t.Fatalf("segment-boundary path refused: %v", err)
	}
	if _, err := CreateFolder(ctx, db, FolderSpec{Name: "docs", SpaceUID: "spc-a", Path: "docs"}); err != nil {
		t.Fatalf("unrelated path refused: %v", err)
	}
}

// 旧场景:overlap_alias_test.go/TestShareOverlapAdmissionJoinsAliased
// BackingRows(NX-0144 red/green 钉):两条 Storage Space 行以相同强字段
// 指同一真实 backing(一块盘两个挂载点),共享落进一个重叠域——第二行上
// 的重叠路径被 typed 拒绝,且拒绝理由点名别名事实。
func TestFolderOverlapJoinsAliasedBackingRows(t *testing.T) {
	db := mustOpenDB(t)
	ctx := context.Background()
	// Two spaces, one backing: equal fs_uuid on both binding rows.
	seedSpace(t, db, "spc-a", "mnt-disk-1", "uuid-same")
	seedSpace(t, db, "spc-b", "mnt-disk-2", "uuid-same")

	if _, err := CreateFolder(ctx, db, FolderSpec{Name: "alias-a", SpaceUID: "spc-a", Path: "media"}); err != nil {
		t.Fatalf("seed folder: %v", err)
	}
	_, err := CreateFolder(ctx, db, FolderSpec{Name: "alias-b", SpaceUID: "spc-b", Path: "media/sub"})
	var e *errs.Error
	if !errors.As(err, &e) || e.Code != errs.CodeDependencyBlocked {
		t.Fatalf("folder on aliased backing: err = %v, want DEPENDENCY_BLOCKED", err)
	}
	if !strings.Contains(e.Message, "aliased space of the same backing") {
		t.Fatalf("rejection must name the alias fact that joined the conflict domain, got: %v", err)
	}
}

// 旧场景:overlap_alias_test.go/TestShareOverlapUnrelatedBackingsStay
// Independent(边界钉):不同强字段=不同真实 backing,同路径互不牵连;
// same-uid 重叠语义不回退。
func TestFolderOverlapUnrelatedBackingsStayIndependent(t *testing.T) {
	db := mustOpenDB(t)
	ctx := context.Background()
	seedSpace(t, db, "spc-a", "disk-one", "uuid-one")
	seedSpace(t, db, "spc-b", "disk-two", "uuid-two")

	if _, err := CreateFolder(ctx, db, FolderSpec{Name: "a-media", SpaceUID: "spc-a", Path: "media"}); err != nil {
		t.Fatalf("independent backing a: %v", err)
	}
	if _, err := CreateFolder(ctx, db, FolderSpec{Name: "b-media", SpaceUID: "spc-b", Path: "media"}); err != nil {
		t.Fatalf("identical path on unrelated backing must be admitted: %v", err)
	}
	if _, err := CreateFolder(ctx, db, FolderSpec{Name: "a-media-sub", SpaceUID: "spc-a", Path: "media/sub"}); !errs.Is(err, errs.CodeDependencyBlocked) {
		t.Fatalf("same-uid overlap regression: err = %v, want DEPENDENCY_BLOCKED", err)
	}
}

// 旧场景:overlap_alias_test.go/TestShareOverlapAdmissionJoinsAliasLinked
// Rows(alias ledger 腿)——naslo v1 没有 storage_aliases 表,该腿原本由
// 注入端口承载;注入缝零生产消费者已收口(naslo-ccg.a),别名链接域的
// 合成面不复存在。本测试改为直调兜底 SQL,钉 sameBackingTx 的契约:
// 同一非空强字段锚点兄弟成对入域(两读对称),结果恒含自身,不同强字段
// 互不牵连(经 CreateFolder 的端到端共判见
// TestFolderOverlapJoinsAliasedBackingRows)。
func TestSameBackingTxFallbackDomain(t *testing.T) {
	db := mustOpenDB(t)
	ctx := context.Background()
	// Three distinct strong fields: each row is its own single-row domain.
	seedSpace(t, db, "spc-a", "lnk-a", "uuid-lnk")
	seedSpace(t, db, "spc-b", "lnk-b", "uuid-other")
	seedSpace(t, db, "spc-c", "lnk-c", "uuid-third")

	domainOf := func(t *testing.T, uid string) []string {
		t.Helper()
		var out []string
		if err := db.Read(ctx, func(q sqlite.Querier) error {
			d, err := sameBackingTx(ctx, q, uid)
			if err != nil {
				return err
			}
			out = d
			return nil
		}); err != nil {
			t.Fatalf("sameBackingTx(%s): %v", uid, err)
		}
		return out
	}

	for _, uid := range []string{"spc-a", "spc-b", "spc-c"} {
		got := domainOf(t, uid)
		if len(got) != 1 || got[0] != uid {
			t.Fatalf("domain of %s = %v, want [%s] (distinct anchors stay independent, self always included)", uid, got, uid)
		}
	}

	// Same non-empty strong field on two rows: both reads land in one
	// domain ("同一块盘两个挂载点"的落库形态:两条 space_bindings 行共享
	// 同一 fs_uuid)。
	seedSpace(t, db, "spc-d", "lnk-d", "uuid-shared")
	seedSpace(t, db, "spc-e", "lnk-e", "uuid-shared")
	for _, uid := range []string{"spc-d", "spc-e"} {
		got := domainOf(t, uid)
		if !containsUID(got, "spc-d") || !containsUID(got, "spc-e") || len(got) != 2 {
			t.Fatalf("domain of %s = %v, want exactly the shared-backing pair {spc-d spc-e}", uid, got)
		}
	}
}

// 墓碑防名字复用:删除后名字入墓碑,重建同名被 typed ALREADY_EXISTS;
// 路径随删除释放,新名字可在同路径重建;ListFolders 不显示墓碑;对墓碑
// 的第二次删除是确定性冲突。
func TestFolderTombstoneBlocksNameReuse(t *testing.T) {
	db := mustOpenDB(t)
	ctx := context.Background()
	seedSpace(t, db, "spc-a", "disk-a", "uuid-a")

	f, err := CreateFolder(ctx, db, FolderSpec{Name: "media", SpaceUID: "spc-a", Path: "media"})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if err := DeleteFolder(ctx, db, f.UID, 1, ""); err != nil {
		t.Fatalf("delete: %v", err)
	}
	got, err := GetFolder(ctx, db, f.UID)
	if err != nil {
		t.Fatalf("tombstone must stay readable for name-reuse audit: %v", err)
	}
	if got.Status != FolderDeleted || got.EntityVersion != 2 {
		t.Fatalf("tombstone shape: %+v", got)
	}
	// 同名重建被挡(名字复用需证明旧能力已结束,lessons §1)。
	if _, err := CreateFolder(ctx, db, FolderSpec{Name: "media", SpaceUID: "spc-a", Path: "newspot"}); !errs.Is(err, errs.CodeAlreadyExists) {
		t.Fatalf("name reuse after delete: err = %v, want ALREADY_EXISTS (tombstone reserves the name)", err)
	}
	// 路径随删除释放:新名字可在同路径重建。
	if _, err := CreateFolder(ctx, db, FolderSpec{Name: "media2", SpaceUID: "spc-a", Path: "media"}); err != nil {
		t.Fatalf("path must be released by the tombstone: %v", err)
	}
	// 列表不含墓碑。
	list, _ := ListFolders(ctx, db)
	for _, fl := range list {
		if fl.UID == f.UID {
			t.Fatalf("tombstone leaked into the product list: %+v", list)
		}
	}
	// 重复删除:确定性冲突,不静默成功。
	if err := DeleteFolder(ctx, db, f.UID, 2, ""); !errs.Is(err, errs.CodeDependencyBlocked) {
		t.Fatalf("re-delete: err = %v, want DEPENDENCY_BLOCKED", err)
	}
}

// CAS:stale entity_version 的删除被 typed 版本冲突拒绝,行原样;
// 行不存在是 NOT_FOUND。
func TestFolderDeleteCAS(t *testing.T) {
	db := mustOpenDB(t)
	ctx := context.Background()
	seedSpace(t, db, "spc-a", "disk-a", "uuid-a")
	f, err := CreateFolder(ctx, db, FolderSpec{Name: "media", SpaceUID: "spc-a", Path: "media"})
	if err != nil {
		t.Fatalf("create: %v", err)
	}

	if err := DeleteFolder(ctx, db, f.UID, f.EntityVersion+1, ""); !errs.Is(err, errs.CodeVersionConflict) {
		t.Fatalf("stale delete: err = %v, want RESOURCE_VERSION_CONFLICT", err)
	}
	got, _ := GetFolder(ctx, db, f.UID)
	if got.Status != FolderActive || got.EntityVersion != f.EntityVersion {
		t.Fatalf("stale delete mutated the row: %+v", got)
	}
	if err := DeleteFolder(ctx, db, "shf-missing", 1, ""); !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("delete missing: err = %v, want NOT_FOUND", err)
	}
}

// 删除 folder 的 binding 语义由 naslo-d9x.10 收窄:binding 不再随墓碑
// 静默移除(附件裁决作废),改为删除守卫的阻塞面——正反腿钉测移至
// delete_guard_test.go(TestFolderDeleteBlockedByBindings /
// TestFolderDeleteRefusalLeavesWorldIntact / TestDeleteBindingCAS)。
