package identity

// 用户/组管理产品面的域钉测(naslo-hm4.6)。覆盖:列表的 §B14 过滤(默认
// 无 APP,includeApps 才含)、角色逐行带出(无角色 ≠ USER 角色)、损坏
// 角色行的 fail-closed、创建动词的「角色先于任何写入」(无效角色零行落
// 库)、同名不同源不合并、SetUserState 的 USER-only 裁决与词汇子集、组
// 列表与创建、成员动词回归。

import (
	"context"
	"database/sql"
	"strings"
	"testing"

	"naslo/internal/errs"
)

func TestListUserAccountsFiltersAndJoinsRoles(t *testing.T) {
	db := mustOpenDB(t)
	ctx := context.Background()

	alice := mustCreate(t, db, SourceLocal, TypeUser, "alice")
	bob := mustCreate(t, db, SourceLinuxLocal, TypeUser, "bob")
	app := mustCreate(t, db, SourceLocal, TypeApp, "svc-jellyfin")
	if _, err := SetPrincipalRole(ctx, db, alice.UID, RoleAdmin); err != nil {
		t.Fatalf("grant alice ADMIN: %v", err)
	}
	// 组与 GROUP 型行永不进用户列表。
	if _, err := CreateGroup(ctx, db, "media"); err != nil {
		t.Fatalf("create group: %v", err)
	}

	t.Run("default list is USER-only with roles", func(t *testing.T) {
		rows, err := ListUserAccounts(ctx, db, false)
		if err != nil {
			t.Fatalf("list: %v", err)
		}
		if len(rows) != 2 {
			t.Fatalf("rows = %+v, want exactly alice+bob(APP/组不进普通用户列表)", rows)
		}
		byUID := map[string]UserAccount{}
		for _, r := range rows {
			byUID[r.UID] = r
		}
		if r := byUID[alice.UID]; r.Role != RoleAdmin {
			t.Fatalf("alice role = %q, want ADMIN", r.Role)
		}
		if r := byUID[bob.UID]; r.Role != "" {
			t.Fatalf("bob role = %q, want empty(未授予 ≠ USER 角色)", r.Role)
		}
		if r := byUID[bob.UID]; r.Source != SourceLinuxLocal {
			t.Fatalf("bob source = %q, want LINUX_LOCAL(§C6 来源如实)", r.Source)
		}
	})
	t.Run("includeApps is the advanced view", func(t *testing.T) {
		rows, err := ListUserAccounts(ctx, db, true)
		if err != nil {
			t.Fatalf("list: %v", err)
		}
		if len(rows) != 3 {
			t.Fatalf("rows = %d, want 3(APP 行只在高级视图)", len(rows))
		}
		var sawApp bool
		for _, r := range rows {
			if r.UID == app.UID && r.Type == TypeApp {
				sawApp = true
			}
		}
		if !sawApp {
			t.Fatalf("advanced view missing the APP row: %+v", rows)
		}
	})
}

func TestScanUserAccountRefusesCorruptRole(t *testing.T) {
	// 存量行角色词汇外是证据通道失效:scan 层 typed INTERNAL 拒绝(fail-
	// closed)。DB 侧 principal_roles.role 的 CHECK 约束是回底,该行进不了
	// 库,所以这里直接钉 scan 层——词汇单点的最后一道闸不靠 DB 恰好在场。
	canned := []string{"usr-1", "LOCAL", "USER", "alice", "ACTIVE",
		"2026-01-01T00:00:00.000000000Z", "2026-01-01T00:00:00.000000000Z", "WIZARD"}
	if _, err := scanUserAccount(cannedScanner{fields: canned}); !errs.Is(err, errs.CodeInternal) {
		t.Fatalf("err = %v, want typed INTERNAL(fail-closed)", err)
	}
	// NULL 角色 = 未授予,不是错误。
	noRole := []string{"usr-1", "LINUX_LOCAL", "USER", "bob", "ACTIVE",
		"2026-01-01T00:00:00.000000000Z", "2026-01-01T00:00:00.000000000Z", ""}
	acc, err := scanUserAccount(cannedScanner{fields: noRole, nullRole: true})
	if err != nil {
		t.Fatalf("null role: %v", err)
	}
	if acc.Role != "" {
		t.Fatalf("role = %q, want empty(未授予)", acc.Role)
	}
}

// cannedScanner is a minimal scanner for the joined user-account row: a
// fixed field list, with role optionally presented as NULL.
type cannedScanner struct {
	fields   []string
	nullRole bool
}

func (s cannedScanner) Scan(dest ...any) error {
	for i, d := range dest {
		switch d := d.(type) {
		case *string:
			*d = s.fields[i]
		case *sql.NullString:
			if i == len(s.fields)-1 && s.nullRole {
				*d = sql.NullString{}
			} else {
				*d = sql.NullString{String: s.fields[i], Valid: true}
			}
		default:
			return sql.ErrNoRows
		}
	}
	return nil
}

func TestCreateUser(t *testing.T) {
	db := mustOpenDB(t)
	ctx := context.Background()

	t.Run("creates LOCAL/USER with role", func(t *testing.T) {
		p, err := CreateUser(ctx, db, UserCreateSpec{Name: "  alice  ", Role: RoleAdmin})
		if err != nil {
			t.Fatalf("create: %v", err)
		}
		if p.Source != SourceLocal || p.Type != TypeUser || p.Name != "alice" {
			t.Fatalf("principal = %+v", p)
		}
		role, ok, err := PrincipalRole(ctx, db, p.UID)
		if err != nil || !ok || role != RoleAdmin {
			t.Fatalf("role = %q ok=%v err=%v, want ADMIN", role, ok, err)
		}
	})
	t.Run("default is registration without a role", func(t *testing.T) {
		p, err := CreateUser(ctx, db, UserCreateSpec{Name: "bob"})
		if err != nil {
			t.Fatalf("create: %v", err)
		}
		if _, ok, err := PrincipalRole(ctx, db, p.UID); err != nil || ok {
			t.Fatalf("bob got a role (创建是登记,不是授权): ok=%v err=%v", ok, err)
		}
	})
	t.Run("invalid role leaves no row behind", func(t *testing.T) {
		if _, err := CreateUser(ctx, db, UserCreateSpec{Name: "carol", Role: "WIZARD"}); !errs.Is(err, errs.CodeSchemaInvalid) {
			t.Fatalf("err = %v, want typed SCHEMA_INVALID", err)
		}
		if _, err := FindPrincipal(ctx, db, SourceLocal, "carol"); !errs.Is(err, errs.CodeNotFound) {
			t.Fatalf("carol row exists after invalid-role refusal: %v(不做半创建)", err)
		}
	})
	t.Run("empty name refused", func(t *testing.T) {
		if _, err := CreateUser(ctx, db, UserCreateSpec{Name: "   "}); !errs.Is(err, errs.CodeSchemaInvalid) {
			t.Fatalf("err = %v, want typed SCHEMA_INVALID", err)
		}
	})
	t.Run("same name across sources does not merge", func(t *testing.T) {
		if _, err := CreateUser(ctx, db, UserCreateSpec{Name: "alice"}); !errs.Is(err, errs.CodeAlreadyExists) {
			t.Fatalf("same-source duplicate err = %v, want ALREADY_EXISTS", err)
		}
		if _, err := ImportExternalUser(ctx, db, cannedHostSource{users: []HostUser{
			{Name: "alice", UID: 1000, GID: 1000, Class: HostUserClassNormal},
		}}, "alice", ""); err != nil {
			t.Fatalf("LINUX_LOCAL same-name import: %v", err)
		}
	})
}

func TestSetUserStateHoldsUsersOnly(t *testing.T) {
	db := mustOpenDB(t)
	ctx := context.Background()
	user := mustCreate(t, db, SourceLocal, TypeUser, "alice")
	group := mustCreate(t, db, SourceLocal, TypeGroup, "media")
	app := mustCreate(t, db, SourceLocal, TypeApp, "svc")

	if err := SetUserState(ctx, db, user.UID, StateDisabled); err != nil {
		t.Fatalf("disable user: %v", err)
	}
	p, err := GetPrincipal(ctx, db, user.UID)
	if err != nil || p.State != StateDisabled {
		t.Fatalf("state = %+v err=%v, want DISABLED", p, err)
	}
	if err := SetUserState(ctx, db, user.UID, StateActive); err != nil {
		t.Fatalf("re-enable user: %v", err)
	}
	for _, tc := range []struct {
		name string
		uid  string
	}{
		{"group is not a user-face target", group.UID},
		{"app identity is not a user-face target", app.UID},
	} {
		if err := SetUserState(ctx, db, tc.uid, StateDisabled); !errs.Is(err, errs.CodeUnsupported) {
			t.Fatalf("%s: err = %v, want typed UNSUPPORTED", tc.name, err)
		}
	}
	// 产品面词汇子集:PROVISIONING/DELETING/TOMBSTONED 是内部生命周期
	// 词汇,不进用户面(停用/启用才是本面动作)。
	if err := SetUserState(ctx, db, user.UID, StateTombstoned); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("tombstoned via user face err = %v, want typed SCHEMA_INVALID", err)
	}
	if err := SetUserState(ctx, db, "usr-missing", StateDisabled); !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("missing uid err = %v, want NOT_FOUND", err)
	}
}

func TestGroupsListAndCreate(t *testing.T) {
	db := mustOpenDB(t)
	ctx := context.Background()
	if _, err := CreateGroup(ctx, db, "  media  "); err != nil {
		t.Fatalf("create: %v", err)
	}
	mustCreate(t, db, SourceLinuxLocal, TypeGroup, "external")
	mustCreate(t, db, SourceLocal, TypeUser, "alice") // 不进组列表
	groups, err := ListGroups(ctx, db)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(groups) != 2 {
		t.Fatalf("groups = %+v, want exactly media+external", groups)
	}
	if groups[0].Name != "external" || groups[1].Name != "media" {
		t.Fatalf("order = %s,%s, want (source,name) deterministic", groups[0].Name, groups[1].Name)
	}
	if _, err := CreateGroup(ctx, db, "media"); !errs.Is(err, errs.CodeAlreadyExists) {
		t.Fatalf("duplicate err = %v, want ALREADY_EXISTS", err)
	}
	// 组成员动词回归钉:加/列/删路径依旧闭合(member 复用上面那行 alice)。
	members0, err := ListUserAccounts(ctx, db, false)
	if err != nil {
		t.Fatalf("list users: %v", err)
	}
	var memberUID string
	for _, r := range members0 {
		if r.Name == "alice" {
			memberUID = r.UID
		}
	}
	if memberUID == "" {
		t.Fatalf("alice missing from the user list: %+v", members0)
	}
	if err := AddGroupMember(ctx, db, groups[1].UID, memberUID); err != nil {
		t.Fatalf("add member: %v", err)
	}
	members, err := GroupMembers(ctx, db, groups[1].UID)
	if err != nil || len(members) != 1 || members[0].UID != memberUID {
		t.Fatalf("members = %+v err=%v", members, err)
	}
	if err := RemoveGroupMember(ctx, db, groups[1].UID, memberUID); err != nil {
		t.Fatalf("remove member: %v", err)
	}
	if err := RemoveGroupMember(ctx, db, groups[1].UID, memberUID); !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("absent pair err = %v, want NOT_FOUND(0 行不是成功)", err)
	}
}

// TestCreateUserNameShapeGate 钉住 NAS-managed 名字的可服务形状
// (naslo-e0cz):LOCAL 登录名映射为宿主 Unix/Samba 账号名(architecture.md
// §6.1 Unix name 绑定),创建面只接受协议面可渲染的交集词形——越形名字
// 一旦进入 SMB 发射集会使全量渲染面失败。LINUX_LOCAL 导入保持自己的
// 宽松边界(外部宿主既成事实),由发射面单点点名拒收。
func TestCreateUserNameShapeGate(t *testing.T) {
	db := mustOpenDB(t)
	ctx := context.Background()
	t.Run("out-of-shape names refused with no row", func(t *testing.T) {
		for _, name := range []string{"张三", "user name", "-lead", "9start", "a:b", strings.Repeat("a", 33)} {
			if _, err := CreateUser(ctx, db, UserCreateSpec{Name: name}); !errs.Is(err, errs.CodeSchemaInvalid) {
				t.Fatalf("create %q: err = %v, want typed SCHEMA_INVALID", name, err)
			}
			if _, err := FindPrincipal(ctx, db, SourceLocal, name); !errs.Is(err, errs.CodeNotFound) {
				t.Fatalf("row for %q exists after refusal (不做半创建): %v", name, err)
			}
		}
	})
	t.Run("boundary shapes accepted", func(t *testing.T) {
		for _, name := range []string{"a", "_", strings.Repeat("a", 32), "a.b_c-d"} {
			if _, err := CreateUser(ctx, db, UserCreateSpec{Name: name}); err != nil {
				t.Fatalf("create %q: %v", name, err)
			}
		}
	})
	t.Run("LINUX_LOCAL import keeps its own edge", func(t *testing.T) {
		if _, err := ImportExternalUser(ctx, db, cannedHostSource{users: []HostUser{
			{Name: "张三", UID: 1010, GID: 1010, Class: HostUserClassNormal},
		}}, "张三", ""); err != nil {
			t.Fatalf("import out-of-shape host name: %v", err)
		}
	})
}
