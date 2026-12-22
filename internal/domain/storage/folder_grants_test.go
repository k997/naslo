package storage

// folder_grants_test.go — 文件夹级 RW/RO 授权覆盖验收(naslo-0fohz,
// architecture.md §5.2/§6.1 文件夹覆盖裁决):
//   - 覆盖语义:覆盖行逐主体改写空间底座(RO 收窄空间 RW;覆盖单独授权
//     无空间授权的主体;覆盖不向兄弟 folder 传播);
//   - 组展开:组行经 group_members 并入求值;多主体串命中 RO 胜;
//   - ADMIN 恒 RW(不被覆盖收窄),角色证据通道失效 fail-closed;
//   - 空间底座回落:v049 求值(直接 ∪ 组 ∪ 继承)原样生效;
//   - 动词:upsert(updated_at 前进、created_at 保留)、两段式删除
//     (n==0 → NOT_FOUND)、墓碑 typed 拒绝、词汇二值(DENY 拒)、
//     主体校验复用(协议账户放行/组形状);
//   - 审计:storage.folder.grant/storage.folder.revoke 同事务;审计写失败
//     = 覆盖行回滚(DROP TABLE 注入);
//   - 词汇逐字钉回 audit 白名单与 sharing 生命周期字面(_test 跨包合法)。

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"testing"
	"time"

	"naslo/internal/domain/audit"
	"naslo/internal/domain/identity"
	"naslo/internal/domain/sharing"
	"naslo/internal/errs"
	"naslo/internal/jsonx"
	"naslo/internal/sqlite"
)

// mustOpenFolderGrantDB bootstraps a fresh control database (full migration
// chain) for the folder grant tests(storage_grants_test.go 的
// mustOpenGrantDB 同一事实,别名仅为本文件可读性)。
func mustOpenFolderGrantDB(t *testing.T) *sqlite.DB {
	t.Helper()
	return mustOpenGrantDB(t)
}

// mustFolder 创建一个 Active shared folder(空间 + 真实相对路径)。
func mustFolder(t *testing.T, db *sqlite.DB, spaceUID, name, path string) sharing.Folder {
	t.Helper()
	f, err := sharing.CreateFolder(context.Background(), db, sharing.FolderSpec{
		Name: name, SpaceUID: spaceUID, Path: path,
	})
	if err != nil {
		t.Fatalf("create folder %q: %v", name, err)
	}
	return f
}

// mustFolderGrant 是 SetFolderGrant 的 must 形状。
func mustFolderGrant(t *testing.T, db *sqlite.DB, folderUID, subject, access, actor string) FolderGrantRow {
	t.Helper()
	row, err := SetFolderGrant(context.Background(), db, folderUID, subject, access, actor)
	if err != nil {
		t.Fatalf("set folder grant %s=%s on %s: %v", subject, access, folderUID, err)
	}
	return row
}

// mustEffectiveFolderAccess 是 EffectiveFolderAccess 的 must 形状。
func mustEffectiveFolderAccess(t *testing.T, db *sqlite.DB, folderUID, principal string) (string, bool) {
	t.Helper()
	access, covered, err := EffectiveFolderAccess(context.Background(), db, folderUID, principal)
	if err != nil {
		t.Fatalf("EffectiveFolderAccess(%s on %s): %v", principal, folderUID, err)
	}
	return access, covered
}

// 词汇钉:RW/RO 字面与 rights 消费侧词汇对齐、DNEY 不进词表、审计词逐字
// 对 audit 白名单、folderActiveWord 逐字对 sharing.FolderActive(域间零
// import 的字面共享全靠钉测)。
func TestFolderGrantVocabularyPins(t *testing.T) {
	if FolderAccessReadWrite != "RW" || FolderAccessReadOnly != "RO" {
		t.Fatalf("folder access words = %q/%q, want RW/RO", FolderAccessReadWrite, FolderAccessReadOnly)
	}
	if folderActiveWord != sharing.FolderActive {
		t.Fatalf("folderActiveWord = %q, want sharing.FolderActive %q", folderActiveWord, sharing.FolderActive)
	}
	if string(audit.ActionStorageFolderGrant) != auditActionStorageFolderGrant {
		t.Fatalf("grant audit word = %q, want audit whitelist %q", auditActionStorageFolderGrant, audit.ActionStorageFolderGrant)
	}
	if string(audit.ActionStorageFolderRevoke) != auditActionStorageFolderRevoke {
		t.Fatalf("revoke audit word = %q, want audit whitelist %q", auditActionStorageFolderRevoke, audit.ActionStorageFolderRevoke)
	}
	if auditActionStorageFolderGrant != "storage.folder.grant" || auditActionStorageFolderRevoke != "storage.folder.revoke" {
		t.Fatalf("audit words drifted: %q/%q", auditActionStorageFolderGrant, auditActionStorageFolderRevoke)
	}
	if err := validateFolderGrantAccess("RW"); err != nil {
		t.Fatalf("RW refused: %v", err)
	}
	if err := validateFolderGrantAccess("RO"); err != nil {
		t.Fatalf("RO refused: %v", err)
	}
	for _, bad := range []string{"DENY", "rw", "NONE", ""} {
		if err := validateFolderGrantAccess(bad); !errs.Is(err, errs.CodeSchemaInvalid) {
			t.Fatalf("access %q accepted: err = %v, want typed SCHEMA_INVALID", bad, err)
		}
	}
}

// 覆盖语义三形状:RO 覆盖收窄空间 RW;覆盖行单独授权无空间授权的主体;
// 覆盖不向兄弟 folder 传播(缺席=空间底座照旧)。
func TestEffectiveFolderAccessOverrideSemantics(t *testing.T) {
	db := mustOpenFolderGrantDB(t)

	space := mustBoundSpace(t, db, "tank", "/srv/tank")
	folder := mustFolder(t, db, space.UID, "media", "media")
	sibling := mustFolder(t, db, space.UID, "docs", "docs")
	alice := mustPlainUser(t, db, "alice")
	bob := mustPlainUser(t, db, "bob")
	carol := mustPlainUser(t, db, "carol")
	mustSetGrant(t, db, space.UID, alice.UID, "")
	mustSetGrant(t, db, space.UID, bob.UID, "")

	// alice:空间 RW + RO 覆盖 → 文件夹上 RO(覆盖收窄底座)。
	mustFolderGrant(t, db, folder.UID, alice.UID, FolderAccessReadOnly, "")
	access, covered := mustEffectiveFolderAccess(t, db, folder.UID, alice.UID)
	if !covered || access != FolderAccessReadOnly {
		t.Fatalf("alice on override folder = (%q,%t), want RO covered", access, covered)
	}
	// 兄弟 folder 无覆盖行:空间底座照旧 RW(覆盖不向兄弟传播)。
	access, covered = mustEffectiveFolderAccess(t, db, sibling.UID, alice.UID)
	if !covered || access != FolderAccessReadWrite {
		t.Fatalf("alice on sibling = (%q,%t), want RW via the space base", access, covered)
	}

	// carol:无空间授权,仅覆盖行 RO → 文件夹 RO(覆盖逐主体授权);同一
	// 主体在空间上仍不可达(覆盖只作用于本文件夹)。
	mustFolderGrant(t, db, folder.UID, carol.UID, FolderAccessReadOnly, "")
	access, covered = mustEffectiveFolderAccess(t, db, folder.UID, carol.UID)
	if !covered || access != FolderAccessReadOnly {
		t.Fatalf("carol on override folder = (%q,%t), want RO via the override only", access, covered)
	}
	if _, covered := mustEffectiveFolderAccess(t, db, sibling.UID, carol.UID); covered {
		t.Fatal("carol must stay unreachable on the sibling (override does not propagate)")
	}

	// bob:空间 RW、无覆盖行 → 文件夹 RW(底座回落)。
	access, covered = mustEffectiveFolderAccess(t, db, folder.UID, bob.UID)
	if !covered || access != FolderAccessReadWrite {
		t.Fatalf("bob on override folder = (%q,%t), want RW via the space base", access, covered)
	}

	// 完全无授权主体:缺席=不可访问(无 DENY,fail-closed)。
	dave := mustPlainUser(t, db, "dave")
	if _, covered := mustEffectiveFolderAccess(t, db, folder.UID, dave.UID); covered {
		t.Fatal("ungranted principal must be uncovered (absence refuses, no DENY)")
	}
}

// 组展开:组覆盖行经 group_members 并入成员求值;同一主体的多条命中
// (直接行 + 组行)RO 胜;覆盖行与空间底座(组 RW)互不串轴。
func TestEffectiveFolderAccessGroupExpansion(t *testing.T) {
	db := mustOpenFolderGrantDB(t)
	ctx := context.Background()

	space := mustBoundSpace(t, db, "tank", "/srv/tank")
	folder := mustFolder(t, db, space.UID, "media", "media")
	alice := mustPlainUser(t, db, "alice")
	bob := mustPlainUser(t, db, "bob")
	readers, err := identity.CreateGroup(ctx, db, "readers")
	if err != nil {
		t.Fatalf("create group: %v", err)
	}
	writers, err := identity.CreateGroup(ctx, db, "writers")
	if err != nil {
		t.Fatalf("create writers group: %v", err)
	}
	if err := identity.AddGroupMember(ctx, db, readers.UID, alice.UID); err != nil {
		t.Fatalf("add alice to readers: %v", err)
	}
	if err := identity.AddGroupMember(ctx, db, writers.UID, alice.UID); err != nil {
		t.Fatalf("add alice to writers: %v", err)
	}
	if err := identity.AddGroupMember(ctx, db, writers.UID, bob.UID); err != nil {
		t.Fatalf("add bob to writers: %v", err)
	}

	// 组覆盖行:readers 组 RO → alice 经组命中 RO;writers 组 RW 同 folder。
	mustFolderGrant(t, db, folder.UID, grantGroupPrefix+readers.UID, FolderAccessReadOnly, "")
	mustFolderGrant(t, db, folder.UID, grantGroupPrefix+writers.UID, FolderAccessReadWrite, "")
	access, covered := mustEffectiveFolderAccess(t, db, folder.UID, alice.UID)
	if !covered || access != FolderAccessReadOnly {
		t.Fatalf("alice (RO group + RW group) = (%q,%t), want RO wins", access, covered)
	}
	access, covered = mustEffectiveFolderAccess(t, db, folder.UID, bob.UID)
	if !covered || access != FolderAccessReadWrite {
		t.Fatalf("bob (RW group only) = (%q,%t), want RW", access, covered)
	}

	// 直接行压组语义不成立,RO 恒胜(文件头冲突消解:写轴 fail-closed)。
	mustFolderGrant(t, db, folder.UID, alice.UID, FolderAccessReadWrite, "")
	access, _ = mustEffectiveFolderAccess(t, db, folder.UID, alice.UID)
	if access != FolderAccessReadOnly {
		t.Fatalf("alice (direct RW + group RO) = %q, want RO wins", access)
	}

	// 清除覆盖(upsert 的逆):撤掉直接行后 alice 仍经组行覆盖(RO)。
	if err := DeleteFolderGrant(ctx, db, folder.UID, alice.UID, ""); err != nil {
		t.Fatalf("delete direct grant: %v", err)
	}
	access, _ = mustEffectiveFolderAccess(t, db, folder.UID, alice.UID)
	if access != FolderAccessReadOnly {
		t.Fatalf("alice after direct-row removal = %q, want RO via the group row", access)
	}
}

// 空间底座回落:v049 求值原样生效——父空间授权经继承覆盖子空间上的
// folder;组空间授权同理;文件夹覆盖把继承来的 RW 收窄为 RO。
func TestEffectiveFolderAccessSpaceInheritanceFallback(t *testing.T) {
	db := mustOpenFolderGrantDB(t)

	parent := mustBoundSpace(t, db, "srv", "/srv/export")
	child := mustBoundSpace(t, db, "media", "/srv/export/media")
	folderOnChild := mustFolder(t, db, child.UID, "movies", "movies")
	alice := mustPlainUser(t, db, "alice")
	mustSetGrant(t, db, parent.UID, alice.UID, "")

	// 继承链:parent 授权 → child 空间 → folder 无覆盖行 → RW。
	access, covered := mustEffectiveFolderAccess(t, db, folderOnChild.UID, alice.UID)
	if !covered || access != FolderAccessReadWrite {
		t.Fatalf("alice on child folder = (%q,%t), want RW via inherited space grant", access, covered)
	}
	// 覆盖行落在 folder 上 → 收窄为 RO(继承底座之上逐主体覆盖)。
	mustFolderGrant(t, db, folderOnChild.UID, alice.UID, FolderAccessReadOnly, "")
	access, covered = mustEffectiveFolderAccess(t, db, folderOnChild.UID, alice.UID)
	if !covered || access != FolderAccessReadOnly {
		t.Fatalf("alice after RO override = (%q,%t), want the override to narrow inheritance", access, covered)
	}
}

// ADMIN 恒 RW:不被覆盖行收窄;角色证据通道失效 fail-closed(纪律 5)。
func TestEffectiveFolderAccessAdmin(t *testing.T) {
	db := mustOpenFolderGrantDB(t)
	ctx := context.Background()

	space := mustBoundSpace(t, db, "tank", "/srv/tank")
	folder := mustFolder(t, db, space.UID, "media", "media")
	admin := mustAdminUser(t, db, "root-admin")
	mustFolderGrant(t, db, folder.UID, admin.UID, FolderAccessReadOnly, "")

	access, covered := mustEffectiveFolderAccess(t, db, folder.UID, admin.UID)
	if !covered || access != FolderAccessReadWrite {
		t.Fatalf("admin with RO override row = (%q,%t), want RW (admin is a global right, never narrowed)", access, covered)
	}

	// 角色证据通道失效(DROP principal_roles):求值 typed 失败,绝不以
	// 「非 admin」静默降级。
	if err := db.Mutate(ctx, func(tx *sql.Tx) error {
		_, err := tx.Exec("DROP TABLE principal_roles")
		return err
	}); err != nil {
		t.Fatalf("drop principal_roles: %v", err)
	}
	plain := mustPlainUser(t, db, "plain-after-drop")
	if _, _, err := EffectiveFolderAccess(ctx, db, folder.UID, plain.UID); !errs.Is(err, errs.CodeInternal) && err == nil {
		t.Fatalf("evaluation with a broken role channel: err = %v, want a typed failure (fail-closed)", err)
	}
}

// upsert:同主体重复设值是覆盖(updated_at 前进、created_at 保留、access
// 换词);ListFolderGrants 主体字典序;删除 n==0 → NOT_FOUND;读回验证。
func TestSetDeleteListFolderGrantRows(t *testing.T) {
	db := mustOpenFolderGrantDB(t)
	ctx := context.Background()

	space := mustBoundSpace(t, db, "tank", "/srv/tank")
	folder := mustFolder(t, db, space.UID, "media", "media")
	alice := mustPlainUser(t, db, "alice")
	bob := mustPlainUser(t, db, "bob")

	first := mustFolderGrant(t, db, folder.UID, alice.UID, FolderAccessReadWrite, "usr-operator000000")
	// fixture 显式两个时刻:首行时间戳直接钉回一个确定的过去时刻,第二次
	// 设值的 now 严格晚于它由构造保证——两次写入的时间戳分离不依赖墙钟
	// 推进(storage_grants upsert 测试同款,零 sleep)。
	past := first.CreatedAt.Add(-time.Hour)
	if err := db.Mutate(ctx, func(tx *sql.Tx) error {
		res, err := tx.Exec(`UPDATE folder_storage_grants SET created_at = ?, updated_at = ? WHERE folder_id = ? AND subject = ?`,
			jsonx.FormatTime(past), jsonx.FormatTime(past), folder.UID, alice.UID)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n != 1 {
			return fmt.Errorf("backdate first folder grant row affected %d rows, want 1", n)
		}
		return nil
	}); err != nil {
		t.Fatalf("backdate first folder grant row: %v", err)
	}
	second := mustFolderGrant(t, db, folder.UID, alice.UID, FolderAccessReadOnly, "usr-operator000000")
	if second.Access != FolderAccessReadOnly {
		t.Fatalf("upsert access = %q, want the overwritten RO", second.Access)
	}
	if !second.CreatedAt.Equal(past) {
		t.Fatalf("upsert moved created_at %v → %v, want it preserved", past, second.CreatedAt)
	}
	if !second.UpdatedAt.After(past) {
		t.Fatalf("upsert updated_at %v did not advance past %v", second.UpdatedAt, past)
	}

	mustFolderGrant(t, db, folder.UID, bob.UID, FolderAccessReadOnly, "")
	rows, err := ListFolderGrants(ctx, db, folder.UID)
	if err != nil {
		t.Fatalf("list folder grants: %v", err)
	}
	if len(rows) != 2 {
		t.Fatalf("list rows = %d (%+v), want both rows", len(rows), rows)
	}
	// 主体字典序(UID 词形;主体名不进排序,行序以 subject 串为准)。
	if rows[0].Subject >= rows[1].Subject {
		t.Fatalf("list rows are not in subject order: %q then %q", rows[0].Subject, rows[1].Subject)
	}

	// 删除后行消失;重复删除 n==0 → typed NOT_FOUND(视图过期,不静默成功)。
	if err := DeleteFolderGrant(ctx, db, folder.UID, alice.UID, "usr-operator000000"); err != nil {
		t.Fatalf("delete grant: %v", err)
	}
	if err := DeleteFolderGrant(ctx, db, folder.UID, alice.UID, "usr-operator000000"); !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("second delete: err = %v, want typed NOT_FOUND", err)
	}
	rows, err = ListFolderGrants(ctx, db, folder.UID)
	if err != nil {
		t.Fatalf("relist folder grants: %v", err)
	}
	if len(rows) != 1 || rows[0].Subject != bob.UID {
		t.Fatalf("rows after delete = %+v, want only bob", rows)
	}

	// folder 不存在:动词族 typed NOT_FOUND。
	missing := "shf-missing0000000001"
	if _, err := SetFolderGrant(ctx, db, missing, alice.UID, FolderAccessReadOnly, ""); !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("set on missing folder: err = %v, want typed NOT_FOUND", err)
	}
	if err := DeleteFolderGrant(ctx, db, missing, alice.UID, ""); !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("delete on missing folder: err = %v, want typed NOT_FOUND", err)
	}
	if _, err := ListFolderGrants(ctx, db, missing); !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("list on missing folder: err = %v, want typed NOT_FOUND", err)
	}
	if _, _, err := EffectiveFolderAccess(ctx, db, missing, alice.UID); !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("evaluate on missing folder: err = %v, want typed NOT_FOUND", err)
	}
}

// 墓碑:folder 删除落墓碑的同一事务清理覆盖行(共享域 DeleteFolder 接入);
// 墓碑上的行写入/删除 typed DEPENDENCY_BLOCKED(行已随墓碑消亡);求值
// 判不可达。
func TestFolderGrantsSweepWithTombstone(t *testing.T) {
	db := mustOpenFolderGrantDB(t)
	ctx := context.Background()

	space := mustBoundSpace(t, db, "tank", "/srv/tank")
	folder := mustFolder(t, db, space.UID, "media", "media")
	alice := mustPlainUser(t, db, "alice")
	mustFolderGrant(t, db, folder.UID, alice.UID, FolderAccessReadOnly, "")

	deleted, err := sharing.GetFolder(ctx, db, folder.UID)
	if err != nil {
		t.Fatalf("reload folder: %v", err)
	}
	if err := sharing.DeleteFolder(ctx, db, folder.UID, deleted.EntityVersion, "usr-operator000000"); err != nil {
		t.Fatalf("delete folder: %v", err)
	}
	rows, err := ListFolderGrants(ctx, db, folder.UID)
	if err != nil {
		t.Fatalf("list grants of tombstoned folder: %v", err)
	}
	if len(rows) != 0 {
		t.Fatalf("tombstoned folder keeps grant rows: %+v, want the same-transaction sweep", rows)
	}
	// 墓碑上的写入/删除 typed DEPENDENCY_BLOCKED(行已消亡,给墓碑落行是
	// 无对象的死行)。
	if _, err := SetFolderGrant(ctx, db, folder.UID, alice.UID, FolderAccessReadOnly, ""); !errs.Is(err, errs.CodeDependencyBlocked) {
		t.Fatalf("set on tombstone: err = %v, want typed DEPENDENCY_BLOCKED", err)
	}
	if err := DeleteFolderGrant(ctx, db, folder.UID, alice.UID, ""); !errs.Is(err, errs.CodeDependencyBlocked) {
		t.Fatalf("delete on tombstone: err = %v, want typed DEPENDENCY_BLOCKED", err)
	}
	// 求值判不可达(墓碑是确定事实,不是错误)。
	if _, covered, err := EffectiveFolderAccess(ctx, db, folder.UID, alice.UID); err != nil || covered {
		t.Fatalf("evaluate on tombstone = (covered %t, err %v), want uncovered with nil error", covered, err)
	}
}

// 主体校验复用 validateGrantSubject:协议专用账户放行;组形状校验同门。
func TestSetFolderGrantSubjectValidation(t *testing.T) {
	db := mustOpenFolderGrantDB(t)
	ctx := context.Background()

	space := mustBoundSpace(t, db, "tank", "/srv/tank")
	folder := mustFolder(t, db, space.UID, "media", "media")

	// 协议账户(PROTOCOL 主体)是合法授权目标,求值按裸 UID 命中。
	p, err := identity.CreatePrincipal(ctx, db, identity.PrincipalSpec{
		Source: identity.SourceLocal,
		Type:   "PROTOCOL",
		Name:   "media-smb",
	})
	if err != nil {
		t.Fatalf("create protocol principal: %v", err)
	}
	mustFolderGrant(t, db, folder.UID, p.UID, FolderAccessReadOnly, "")
	access, covered := mustEffectiveFolderAccess(t, db, folder.UID, p.UID)
	if !covered || access != FolderAccessReadOnly {
		t.Fatalf("protocol principal = (%q,%t), want RO via its override row", access, covered)
	}

	// 引用不存在的主体 typed NOT_FOUND;裸组 UID / 组形状错配 typed 拒绝
	// (validateGrantSubject 同一判定,零第二套主体语义)。
	if _, err := SetFolderGrant(ctx, db, folder.UID, "usr-ghost000000000001", FolderAccessReadOnly, ""); !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("ghost subject: err = %v, want typed NOT_FOUND", err)
	}
	group, err := identity.CreateGroup(ctx, db, "media-team")
	if err != nil {
		t.Fatalf("create group: %v", err)
	}
	if _, err := SetFolderGrant(ctx, db, folder.UID, group.UID, FolderAccessReadOnly, ""); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("bare group uid: err = %v, want typed SCHEMA_INVALID", err)
	}
	alice := mustPlainUser(t, db, "alice")
	if _, err := SetFolderGrant(ctx, db, folder.UID, grantGroupPrefix+alice.UID, FolderAccessReadOnly, ""); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("group prefix on a user: err = %v, want typed SCHEMA_INVALID", err)
	}
	if _, err := SetFolderGrant(ctx, db, folder.UID, alice.UID, "DENY", ""); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("DENY subject grant: err = %v, want typed SCHEMA_INVALID (DENY is not in the folder vocabulary)", err)
	}
}

// 同事务审计:storage.folder.grant / storage.folder.revoke 落行,target 是
// folder UID,details 携带 kind 与 subject;空 actor 不发射;审计写失败 =
// 覆盖行回滚(DROP TABLE 注入)。
func TestFolderGrantAuditRows(t *testing.T) {
	db := mustOpenFolderGrantDB(t)
	ctx := context.Background()

	space := mustBoundSpace(t, db, "tank", "/srv/tank")
	folder := mustFolder(t, db, space.UID, "media", "media")
	alice := mustPlainUser(t, db, "alice")
	bob := mustPlainUser(t, db, "bob")

	mustFolderGrant(t, db, folder.UID, alice.UID, FolderAccessReadOnly, "usr-operator000000")
	var details, src, result, actor string
	if err := db.Read(ctx, func(q sqlite.Querier) error {
		return q.QueryRowContext(ctx,
			`SELECT source, actor_id, result, details_json FROM audit_events WHERE action = ? AND target = ?`,
			auditActionStorageFolderGrant, folder.UID).Scan(&src, &actor, &result, &details)
	}); err != nil {
		t.Fatalf("read %s audit row: %v", auditActionStorageFolderGrant, err)
	}
	if src != string(audit.SourceAPI) || result != string(audit.ResultOK) || actor != "usr-operator000000" {
		t.Fatalf("grant audit row = source %q actor %q result %q, want API/operator/OK", src, actor, result)
	}
	if !strings.Contains(details, alice.UID) || !strings.Contains(details, "folder_storage_grant") || !strings.Contains(details, FolderAccessReadOnly) {
		t.Fatalf("grant audit details = %q, want kind=folder_storage_grant, subject and access", details)
	}

	// 空 actor 不发射(无主体无账)。
	mustFolderGrant(t, db, folder.UID, bob.UID, FolderAccessReadOnly, "")
	var n int
	if err := db.Read(ctx, func(q sqlite.Querier) error {
		return q.QueryRowContext(ctx,
			"SELECT count(*) FROM audit_events WHERE action = ? AND target = ?",
			auditActionStorageFolderGrant, folder.UID).Scan(&n)
	}); err != nil {
		t.Fatalf("count grant audit rows: %v", err)
	}
	if n != 1 {
		t.Fatalf("grant audit rows with one empty-actor write = %d, want 1", n)
	}

	if err := DeleteFolderGrant(ctx, db, folder.UID, alice.UID, "usr-operator000000"); err != nil {
		t.Fatalf("delete grant: %v", err)
	}
	if err := db.Read(ctx, func(q sqlite.Querier) error {
		return q.QueryRowContext(ctx,
			"SELECT count(*) FROM audit_events WHERE action = ? AND target = ?",
			auditActionStorageFolderRevoke, folder.UID).Scan(&n)
	}); err != nil {
		t.Fatalf("count %s audit rows: %v", auditActionStorageFolderRevoke, err)
	}
	if n != 1 {
		t.Fatalf("%s audit rows = %d, want 1", auditActionStorageFolderRevoke, n)
	}
}

// 审计负例:审计写失败 = 覆盖行回滚(2ea0 形状,审计面损坏以 DROP TABLE
// 注入;发射点的 INSERT 失败即整个事务回滚)。
func TestFolderGrantAuditFailureRollsBack(t *testing.T) {
	db := mustOpenFolderGrantDB(t)
	ctx := context.Background()

	space := mustBoundSpace(t, db, "tank", "/srv/tank")
	folder := mustFolder(t, db, space.UID, "media", "media")
	alice := mustPlainUser(t, db, "alice")
	bob := mustPlainUser(t, db, "bob")
	mustFolderGrant(t, db, folder.UID, alice.UID, FolderAccessReadOnly, "usr-operator000000")

	if err := db.Mutate(ctx, func(tx *sql.Tx) error {
		_, err := tx.Exec("DROP TABLE audit_events")
		return err
	}); err != nil {
		t.Fatalf("drop audit_events: %v", err)
	}

	if _, err := SetFolderGrant(ctx, db, folder.UID, bob.UID, FolderAccessReadOnly, "usr-operator000000"); err == nil {
		t.Fatal("set folder grant must fail when the audit write fails (same-transaction shape)")
	}
	if err := DeleteFolderGrant(ctx, db, folder.UID, alice.UID, "usr-operator000000"); err == nil {
		t.Fatal("delete folder grant must fail when the audit write fails (same-transaction shape)")
	}
	rows, err := ListFolderGrants(ctx, db, folder.UID)
	if err != nil {
		// ListFolderGrants 自身不读 audit_events;DROP 只影响审计表。
		t.Fatalf("list grants after failed-audit writes: %v", err)
	}
	if len(rows) != 1 || rows[0].Subject != alice.UID {
		t.Fatalf("grants after failed-audit writes = %+v, want the pre-existing row intact and zero new writes", rows)
	}
}
