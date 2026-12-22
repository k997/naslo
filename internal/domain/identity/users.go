package identity

// 用户与用户组管理产品面的域半边(naslo-hm4.6;qna/02 §B14/§C6/§C16/C17、
// architecture.md §6.1、02-requirements §7)。既有 CRUD(principal.go)与
// 组成员关系(group.go)之上补的是「产品面视图与入口」:
//
//   - ListUserAccounts:USER 型主体的管理列表视图(LEFT JOIN 角色一行带
//     出)。普通列表恒不含 APP 主体(§B14:App Identity 默认不显示在普通
//     Human User 列表);includeApps=true 是高级视图的显式选择,APP 行
//     原样带 type 呈现、只读。宿主系统账号(uid<1000)不是 principals 行,
//     结构上就不在本列表(它们只走 host-users 观察面,external.go)。
//   - CreateUser:NAS-managed(LOCAL)用户的唯一创建入口。角色先于任何
//     写入校验(不做半创建,ImportExternalUser 同纪律);创建是登记,不
//     是授权——role 缺省无角色。同源同名 typed ALREADY_EXISTS;LOCAL 的
//     name 即登录名(LookupLoginPrincipal 唯一解析),凭据另行走凭据面
//     (auth store,装配层桥接——本包不 import auth,依赖方向 (a))。
//   - SetUserState:停用/启用的用户面入口——USER 型之外 typed 拒绝(组
//     与应用身份不走用户生命周期面),生命周期词汇内的 state 设置委托
//     SetPrincipalState 既有动词。
//   - ListGroups:GROUP 型主体列表(组管理页的列表腿;成员关系读写走
//     group.go 既有动词)。
//
// 来源如实携带(§C6:至少详情页可见——本面每行都带 source):LOCAL=
// NAS-managed、LINUX_LOCAL=导入的 OS 用户、LDAP/AD 预留词汇。角色逐行
// 读不缓存;存储行损坏(角色词汇外)是证据通道失效,typed INTERNAL 拒绝
// 整份列表,绝不带残表继续(诚实降级,拒绝 fail-open)。

import (
	"context"
	"database/sql"
	"fmt"
	"regexp"
	"strings"

	"naslo/internal/errs"
	"naslo/internal/sqlite"
	"naslo/internal/sqlite/opdb"
)

// UserAccount is one user-management row: a USER (or, in the advanced
// view, APP) principal plus its product role. Role 为空串 = 未授予
// (「无角色」与「角色 USER」是两个事实,不得折叠)。
type UserAccount struct {
	Principal
	Role string
}

// ListUserAccounts reads the user-management list: USER rows always, APP
// rows only when includeApps (§B14 高级视图)。确定性序(type, source,
// name, id);任一行角色词汇外 = 存储破损,typed INTERNAL 拒绝整份。
func ListUserAccounts(ctx context.Context, db ControlDB, includeApps bool) ([]UserAccount, error) {
	// IN (?, ?) 双参数:非高级视图第二参数重复 USER——参数化查询,词汇
	// 常量进占位符,不做字符串拼 SQL。
	secondType := TypeUser
	if includeApps {
		secondType = TypeApp
	}
	var out []UserAccount
	err := db.Read(ctx, func(q sqlite.Querier) error {
		rows, err := opdb.New(sqlite.ReadOnly{Querier: q}).ListUserAccounts(ctx, opdb.ListUserAccountsParams{
			UserType: TypeUser, SecondaryType: secondType,
		})
		if err != nil {
			return fmt.Errorf("identity: list user accounts: %w", err)
		}
		for _, row := range rows {
			acc, err := userAccountFromRecord(row)
			if err != nil {
				return err
			}
			out = append(out, acc)
		}
		return nil
	})
	return out, err
}

// userAccountFromRecord maps the generated LEFT JOIN row; a missing role is
// NULL (no role), not an empty persisted role value. 词汇外的存量角色值是行损坏。
func userAccountFromRecord(row opdb.ListUserAccountsRow) (UserAccount, error) {
	p, err := principalFromStoredFields(row.Uid, row.Source, row.Type, row.Name, row.State, row.CreatedAt, row.UpdatedAt)
	if err != nil {
		return UserAccount{}, err
	}
	acc := UserAccount{Principal: p}
	if row.Role.Valid {
		if !roleVocabulary[row.Role.String] {
			return UserAccount{}, errsInternal(fmt.Sprintf("identity: principal %s carries out-of-vocabulary role %q", acc.UID, row.Role.String))
		}
		acc.Role = row.Role.String
	}
	return acc, nil
}

// scanUserAccount preserves the scanner-level validation seam used by the
// package's focused corruption tests; production list reads use sqlc rows.
func scanUserAccount(row scanner) (UserAccount, error) {
	var stored opdb.ListUserAccountsRow
	if err := row.Scan(&stored.Uid, &stored.Source, &stored.Type, &stored.Name,
		&stored.State, &stored.CreatedAt, &stored.UpdatedAt, &stored.Role); err != nil {
		return UserAccount{}, fmt.Errorf("identity: scan user account: %w", err)
	}
	return userAccountFromRecord(stored)
}

// UserCreateSpec is the NAS-managed user create input: name (the LOCAL
// login name) and an optional product role (缺省无角色——创建是登记,不
// 是授权)。
type UserCreateSpec struct {
	Name string
	Role string
}

// CreateUser creates one NAS-managed (LOCAL/USER) principal, optionally
// granting its product role. 角色词汇先于任何写入(无效角色 = 零行落库,
// 不做半创建);名字规范化同 PrincipalSpec(trim + 非空);同源同名是
// typed ALREADY_EXISTS——(source,name) 唯一键下与 LINUX_LOCAL 同名
// 互不合并(architecture.md §6.1)。
func CreateUser(ctx context.Context, db ControlDB, spec UserCreateSpec) (Principal, error) {
	spec, err := validateUserCreateSpec(spec)
	if err != nil {
		return Principal{}, err
	}
	p, err := CreatePrincipal(ctx, db, PrincipalSpec{
		Source: SourceLocal,
		Type:   TypeUser,
		Name:   spec.Name,
	})
	if err != nil {
		return Principal{}, err
	}
	if spec.Role != "" {
		if _, err := SetPrincipalRole(ctx, db, p.UID, spec.Role); err != nil {
			return Principal{}, err
		}
	}
	return p, nil
}

// localUserNamePattern 是 NAS-managed LOCAL 登录名的可服务形状:首字符
// [A-Za-z_],随后 [A-Za-z0-9._-],至多 32 字节。依据:LOCAL 登录名映射为
// 宿主 Unix/Samba 账号名(architecture.md §6.1 Unix name 绑定),协议面
// (SMB 账号门)只接受 useradd/smbpasswd 交集词形——创建面放行越形名字
// 会使该主体进入协议发射集时全量渲染面失败(naslo-e0cz)。LINUX_LOCAL
// 导入不套本门(外部宿主既成事实),由协议面发射单点点名拒收。
var localUserNamePattern = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9._-]{0,31}$`)

// ValidateLocalUserName reports whether name is servable as a NAS-managed
// LOCAL login name (Unix/Samba account intersection). It is the create-face
// edge shared by every CreateUser path.
func ValidateLocalUserName(name string) error {
	switch {
	case name == "":
		return errs.E(errs.CodeSchemaInvalid, "identity: user name must not be empty", "field", "name")
	case len(name) > 32:
		return errs.E(errs.CodeSchemaInvalid,
			"identity: user name exceeds 32 bytes (the Unix/Samba account name intersection NAS-managed logins map to)", "field", "name")
	case !localUserNamePattern.MatchString(name):
		return errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("identity: user name %q is outside the servable alphabet (first char [A-Za-z_], then [A-Za-z0-9._-], at most 32 bytes; the name maps to a Unix/Samba account)", name),
			"field", "name")
	}
	return nil
}

// validateUserCreateSpec checks the create input before any write (角色
// 词汇先于任何写入,不做半创建;名字规范化同 PrincipalSpec)。Shared with
// the audited variant (audit_tx.go,naslo-x1ir)。
func validateUserCreateSpec(spec UserCreateSpec) (UserCreateSpec, error) {
	name := strings.TrimSpace(spec.Name)
	if err := ValidateLocalUserName(name); err != nil {
		return spec, err
	}
	if spec.Role != "" && !roleVocabulary[spec.Role] {
		return spec, errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("role %q is not in the vocabulary (ADMIN/USER)", spec.Role), "field", "role")
	}
	spec.Name = name
	return spec, nil
}

// SetUserState moves a USER principal's lifecycle state (停用/启用)。
// 产品面只对 USER 型开口:组与应用身份不是本面目标(typed UNSUPPORTED,
// 逐字点名类型)。词汇是生命周期全集的产品面子集——只有 ACTIVE(启用)/
// DISABLED(停用)是本面动作;PROVISIONING/DELETING/TOMBSTONED 是内部
// 生命周期词汇,经本面设置是 SCHEMA_INVALID(M1 不建模迁移合法性,但
// 「哪些状态可被管理动作设置」是本面的形状,不是迁移裁决)。类型检查、
// 最后一个 ACTIVE ADMIN 守卫(naslo-rlt1)与状态写在同一写事务内——
// 守卫与写观察同一状态,无读-写窗口。
func SetUserState(ctx context.Context, db ControlDB, uid, state string) error {
	if state != StateActive && state != StateDisabled {
		return errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("state %q is not a user-face action (ACTIVE/DISABLED)", state), "field", "state")
	}
	return db.Mutate(ctx, func(tx *sql.Tx) error {
		return setUserStateTx(ctx, tx, uid, state)
	})
}

// setUserStateTx is the in-transaction half of SetUserState, shared with
// the audited variant (audit_tx.go,naslo-x1ir):主体读回、USER-only 门、
// 最后一个 ACTIVE ADMIN 守卫(naslo-rlt1)与状态写同事务,无读-写窗口。
func setUserStateTx(ctx context.Context, tx *sql.Tx, uid, state string) error {
	p, err := getPrincipal(ctx, tx, uid)
	if err != nil {
		return err
	}
	if p.Type != TypeUser {
		return errs.E(errs.CodeUnsupported,
			fmt.Sprintf("principal %s is a %s, not a %s: the user management face holds users only", uid, p.Type, TypeUser),
			"uid", uid)
	}
	// 唯一 ACTIVE ADMIN 的停用在同一写事务内 typed 拒绝;已停用主体
	// 的再停用不损失 ACTIVE ADMIN,守卫不触发。
	if p.State == StateActive && state == StateDisabled {
		if err := refuseLastAdminRemoval(ctx, tx, uid, "disable"); err != nil {
			return err
		}
	}
	return setPrincipalStateTx(ctx, tx, uid, state)
}

// ListGroups reads the group-management list: GROUP rows, deterministic
// order (source, name, id)。
func ListGroups(ctx context.Context, db ControlDB) ([]Principal, error) {
	var out []Principal
	err := db.Read(ctx, func(q sqlite.Querier) error {
		rows, err := opdb.New(sqlite.ReadOnly{Querier: q}).ListGroups(ctx, TypeGroup)
		if err != nil {
			return fmt.Errorf("identity: list groups: %w", err)
		}
		for _, row := range rows {
			p, err := principalFromRecord(row)
			if err != nil {
				return err
			}
			out = append(out, p)
		}
		return nil
	})
	return out, err
}

// CreateGroup creates one NAS-managed (LOCAL/GROUP) principal. 组没有产品
// 角色(SetPrincipalRole 的 USER-only 裁决是回底);同源同名 typed
// ALREADY_EXISTS。UID 服务端自铸(ids.NewUID,grp- 前缀,从不复用)。
func CreateGroup(ctx context.Context, db ControlDB, name string) (Principal, error) {
	return CreatePrincipal(ctx, db, PrincipalSpec{
		Source: SourceLocal,
		Type:   TypeGroup,
		Name:   strings.TrimSpace(name),
	})
}
