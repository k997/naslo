package identity

// Principal 行与 CRUD（naslo-7e8）：多来源 User/Group/App Identity 主体、
// 产品角色（Admin|User 两角色）。模型依据 architecture.md §6.1：主体用
// 稳定 ID 与来源区分，同名不合并（唯一键是 (source,name)，不是 name）；
// NAS Admin/Normal User 决定产品管理权限，不自动等同文件读写。
//
// 纪律：CRUD 走 naslo/internal/sqlite 的 Mutate/Read（本域只声明消费侧
// 小接口 ControlDB，方法集与控制库一致，装配层注入 *sqlite.DB）；写后
// RowsAffected 两段式（err 先上抛，0 行不是成功）；时间戳
// jsonx.FormatTime 定宽 UTC；UID naslo/internal/ids 按类型前缀铸造、服务
// 端生成、从不复用；错误 naslo/internal/errs（全部复用既有码，无新码）。
// 昂贵计算不进写事务——本表面只有行级 SQL，无此类步骤。

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"naslo/internal/errs"
	"naslo/internal/ids"
	"naslo/internal/jsonx"
	"naslo/internal/sqlite"
	"naslo/internal/sqlite/opdb"
)

// ControlDB is the persistence surface the identity domain consumes: the
// consumer-side small interface matching the control database's Mutate/
// Read (naslo/internal/sqlite.DB satisfies it; the assembly injects it).
// The raw query surface inside a transaction is sqlite.Querier.
type ControlDB interface {
	Mutate(ctx context.Context, fn func(tx *sql.Tx) error) error
	Read(ctx context.Context, fn func(q sqlite.Querier) error) error
}

// Identity sources（principals.source CHECK）。LDAP/AD 是为外部目录保留
// 的接入词汇：外部账号只发现、由用户导入，M1 不含目录同步实现。
// SourceLinuxLocal 是 CLI 创建的 OS 用户导入后的来源（naslo-hm4.4，
// requirements §7「Linux local」来源族）：与 LOCAL（NAS-managed）是两个
// 来源，(source,name) 唯一键下同名不合并；登录链身份解析只查 LOCAL
// （LookupLoginPrincipal），导入的外部身份不在密码登录解析面上，且导入
// 不写凭据行——「不能密码登录」由结构表达，不由状态表达。
const (
	SourceLocal      = "LOCAL"
	SourceLinuxLocal = "LINUX_LOCAL"
	SourceLDAP       = "LDAP"
	SourceAD         = "AD"
)

// Principal types（principals.type CHECK，v051）：User、Group、App
// Identity、Protocol 四类主体（architecture.md §6.1）。系统账号和应用身份
// 默认不混入普通人类用户列表——那是列表层的呈现规则，不是类型词汇。
// PROTOCOL 是协议专用账户（naslo-8pdi）：无 NASlo Web/Shell 登录能力、
// 仅用于受支持文件协议（默认 SMB）认证的主体——密码登录解析只查
// source=LOCAL AND type=USER（LookupLoginPrincipal），PROTOCOL 结构上就
// 不在登录解析面；产品角色也只授予 USER（SetPrincipalRole 既有裁决）。
const (
	TypeUser     = "USER"
	TypeGroup    = "GROUP"
	TypeApp      = "APP"
	TypeProtocol = "PROTOCOL"
)

// Principal lifecycle states（principals.state CHECK）。与 auth 包
// principals.json 的生命周期词汇逐字一致——两个存储讲同一种生命周期语言，
// 只有 ACTIVE（或遗留缺失）可认证。M1 不建模状态迁移合法性（哪条迁移
// 路径合法是后续产品问题）；本表面只做词汇内的 state 设置。
const (
	StateProvisioning = "PROVISIONING"
	StateActive       = "ACTIVE"
	StateDisabled     = "DISABLED"
	StateDeleting     = "DELETING"
	StateTombstoned   = "TOMBSTONED"
)

// Product roles（principal_roles.role CHECK）：产品角色两值足够
// (architecture.md §6.1)。ADMIN 决定产品管理权限（rights.RightManageSystem
// 是其权利词汇）；USER 是普通用户。角色只授予 USER 型主体。
const (
	RoleAdmin = "ADMIN"
	RoleUser  = "USER"
)

var (
	sourceVocabulary = map[string]bool{SourceLocal: true, SourceLinuxLocal: true, SourceLDAP: true, SourceAD: true}
	typeVocabulary   = map[string]bool{TypeUser: true, TypeGroup: true, TypeApp: true, TypeProtocol: true}
	stateVocabulary  = map[string]bool{
		StateProvisioning: true, StateActive: true, StateDisabled: true,
		StateDeleting: true, StateTombstoned: true,
	}
	roleVocabulary = map[string]bool{RoleAdmin: true, RoleUser: true}
)

// uidPrefix 按 type 给出 UID 前缀。前缀是域自有常量，ids.NewUID 校验。
var uidPrefix = map[string]string{
	TypeUser:     "usr-",
	TypeGroup:    "grp-",
	TypeApp:      "app-",
	TypeProtocol: "pro-",
}

// Principal is one principals row.
type Principal struct {
	UID       string
	Source    string
	Type      string
	Name      string
	State     string
	CreatedAt time.Time
	UpdatedAt time.Time
}

// PrincipalSpec is the create input. State 省略时创建为 ACTIVE（M1 无
// credential-setup 流程，PROVISIONING 词汇留给未来流程）。
type PrincipalSpec struct {
	Source string
	Type   string
	Name   string
	State  string
}

// validate checks the spec against the frozen vocabularies. Name 规范化为
// 去首尾空白后的非空串（"alice " 与 "alice" 不得成为两个主体）。
func (s PrincipalSpec) validate() (PrincipalSpec, error) {
	if !sourceVocabulary[s.Source] {
		return s, errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("principal source %q is not in the vocabulary (LOCAL/LINUX_LOCAL/LDAP/AD)", s.Source),
			"field", "source")
	}
	if !typeVocabulary[s.Type] {
		return s, errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("principal type %q is not in the vocabulary (USER/GROUP/APP/PROTOCOL)", s.Type),
			"field", "type")
	}
	name := strings.TrimSpace(s.Name)
	if name == "" {
		return s, errs.E(errs.CodeSchemaInvalid, "principal name must not be empty", "field", "name")
	}
	s.Name = name
	if s.State == "" {
		s.State = StateActive
	}
	if !stateVocabulary[s.State] {
		return s, errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("principal state %q is not in the vocabulary", s.State),
			"field", "state")
	}
	return s, nil
}

// CreatePrincipal inserts one principal row. 同名不同源两行合法；同源同名
// 是 typed ALREADY_EXISTS。UID 服务端自铸（ids.NewUID 按类型前缀）。
func CreatePrincipal(ctx context.Context, db ControlDB, spec PrincipalSpec) (Principal, error) {
	spec, err := spec.validate()
	if err != nil {
		return Principal{}, err
	}
	return createPrincipal(ctx, db, ids.NewUID(uidPrefix[spec.Type]), spec)
}

// CreatePrincipalWithUID inserts one principal row under a CALLER-supplied
// stable uid (naslo-uww: bootstrap.AdminProvisioner 的落地点——首装 admin 的
// uid 由 auth 文件 store 铸造，控制面镜像必须落在同一个 uid 上，控制平面与
// 凭据平面讲的才是同一个身份）。uid 必须携带该 type 自己的前缀（usr- 只能
// 是 USER，绝不冒充 GROUP），后缀限定在 ids.NewUID 铸造的 raw-URL base64
// 字母表内——标识符空间保持一种形状。RowsAffected 两段式与 CreatePrincipal
// 完全共用内部实现（createPrincipal/createPrincipalTx，不复制逻辑）；
// 同源同名冲突仍是 typed ALREADY_EXISTS。
func CreatePrincipalWithUID(ctx context.Context, db ControlDB, uid string, spec PrincipalSpec) (Principal, error) {
	spec, err := spec.validate()
	if err != nil {
		return Principal{}, err
	}
	if err := validatePrincipalUID(uid, spec.Type); err != nil {
		return Principal{}, err
	}
	return createPrincipal(ctx, db, uid, spec)
}

// createPrincipal is the shared insert path: the uid arrives validated (self-
// minted by CreatePrincipal, caller-provided by CreatePrincipalWithUID), the
// row lands inside one Mutate transaction with the two-stage RowsAffected
// check.
func createPrincipal(ctx context.Context, db ControlDB, uid string, spec PrincipalSpec) (Principal, error) {
	var created Principal
	err := db.Mutate(ctx, func(tx *sql.Tx) error {
		var err error
		created, err = createPrincipalTx(ctx, tx, uid, spec)
		return err
	})
	if err != nil {
		return Principal{}, err
	}
	return created, nil
}

// validatePrincipalUID pins a caller-supplied uid to the type's id shape:
// the type's own prefix plus a non-empty ids alphabet suffix.
func validatePrincipalUID(uid, typ string) error {
	prefix := uidPrefix[typ]
	if uid == "" {
		return errs.E(errs.CodeSchemaInvalid, "principal uid must not be empty", "field", "uid")
	}
	if !strings.HasPrefix(uid, prefix) || len(uid) == len(prefix) {
		return errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("principal uid %q does not carry the %s prefix %q", uid, typ, prefix),
			"field", "uid")
	}
	for _, r := range uid[len(prefix):] {
		if !isIDChar(r) {
			return errs.E(errs.CodeSchemaInvalid,
				fmt.Sprintf("principal uid %q contains %q outside the identifier alphabet", uid, string(r)),
				"field", "uid")
		}
	}
	return nil
}

// isIDChar accepts the raw-URL base64 alphabet ids.NewUID mints.
func isIDChar(r rune) bool {
	return r >= 'A' && r <= 'Z' || r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '-' || r == '_'
}

// createPrincipalTx inserts inside the caller's transaction: the uid arrives
// from the shared path (服务端自铸或调用方提供，两条路径都在此之前完成
// 校验), the row written with the two-stage RowsAffected check.
func createPrincipalTx(ctx context.Context, tx *sql.Tx, uid string, spec PrincipalSpec) (Principal, error) {
	now := time.Now()
	p := Principal{
		UID:       uid,
		Source:    spec.Source,
		Type:      spec.Type,
		Name:      spec.Name,
		State:     spec.State,
		CreatedAt: now,
		UpdatedAt: now,
	}
	n, err := opdb.New(tx).InsertPrincipal(ctx, opdb.InsertPrincipalParams{
		ID: p.UID, Source: p.Source, Type: p.Type, Name: p.Name, State: p.State,
		CreatedAt: jsonx.FormatTime(p.CreatedAt), UpdatedAt: jsonx.FormatTime(p.UpdatedAt),
	})
	if err != nil {
		return Principal{}, sqlite.MapUnique(err,
			fmt.Sprintf("principal %q already exists for source %s", p.Name, p.Source))
	}
	if n != 1 {
		return Principal{}, errsInternal(fmt.Sprintf("identity: insert principal affected %d rows, want 1", n))
	}
	stored, err := getPrincipal(ctx, tx, p.UID)
	if errs.Is(err, errs.CodeNotFound) {
		return Principal{}, errsInternal(fmt.Sprintf("identity: principal %s missing after insert", p.UID))
	}
	if err != nil {
		return Principal{}, err
	}
	if !samePrincipalRecord(stored, p) {
		return Principal{}, errsInternal(fmt.Sprintf("identity: principal %s insert readback differs from accepted values", p.UID))
	}
	return stored, nil
}

// GetPrincipal loads one principal by stable UID; a missing row is typed
// NOT_FOUND.
func GetPrincipal(ctx context.Context, db ControlDB, uid string) (Principal, error) {
	var p Principal
	err := db.Read(ctx, func(q sqlite.Querier) error {
		var err error
		p, err = getPrincipal(ctx, q, uid)
		return err
	})
	return p, err
}

// FindPrincipal resolves the (source, name) natural key: 同名不同源两行
// 都可解析，name 单独不是键。
func FindPrincipal(ctx context.Context, db ControlDB, source, name string) (Principal, error) {
	var p Principal
	err := db.Read(ctx, func(q sqlite.Querier) error {
		var err error
		p, err = findPrincipal(ctx, q, source, name)
		return err
	})
	return p, err
}

// LookupLoginPrincipal resolves the login chain's loginName → principal
// query (naslo-avp): LOCAL 来源的 USER 型主体按 name 精确匹配。别名是
// 登录标识的唯一性裁决——principals.name 对 LOCAL 即登录名(EnsureAdmin
// 以登录名落行的先例),这是登录链 loginName→principal 的唯一查询,登录
// 面不得再 invent 第二条解析路径。返回三态:命中 (Principal, true, nil)
// ——含任意生命周期 state,活性判定归调用方;未命中 (Principal{}, false,
// nil) 是决定性答案,不是错误;读失败上抛(证据通道失效必须 typed 拒绝,
// 绝不折成「没有这个人」——诚实降级,拒绝 fail-open)。行扫描复用
// scanPrincipal 单点。
func LookupLoginPrincipal(ctx context.Context, db ControlDB, loginName string) (Principal, bool, error) {
	var p Principal
	var found bool
	err := db.Read(ctx, func(q sqlite.Querier) error {
		row, err := opdb.New(sqlite.ReadOnly{Querier: q}).GetLocalUserByLogin(ctx, loginName)
		switch {
		case errors.Is(err, sql.ErrNoRows):
			return nil // 未命中:决定性 false,不是错误
		case err != nil:
			return fmt.Errorf("identity: lookup local user login: %w", err)
		}
		p, err = principalFromRecord(row)
		if err != nil {
			return err
		}
		found = true
		return nil
	})
	if err != nil {
		return Principal{}, false, err
	}
	return p, found, nil
}

// ListPrincipals returns every principal in deterministic order.
func ListPrincipals(ctx context.Context, db ControlDB) ([]Principal, error) {
	var out []Principal
	err := db.Read(ctx, func(q sqlite.Querier) error {
		var err error
		out, err = listPrincipals(ctx, q)
		return err
	})
	return out, err
}

// errsInternal builds a typed INTERNAL error for package invariants (a bug
// or an unusable store, never a caller mistake).
func errsInternal(msg string) error {
	return errs.E(errs.CodeInternal, msg)
}

// getPrincipal reads one principal row on the caller's query surface.
func getPrincipal(ctx context.Context, q sqlite.Querier, uid string) (Principal, error) {
	row, err := opdb.New(sqlite.ReadOnly{Querier: q}).GetPrincipalByUID(ctx, uid)
	if errors.Is(err, sql.ErrNoRows) {
		return Principal{}, errs.E(errs.CodeNotFound, "principal not found")
	}
	if err != nil {
		return Principal{}, fmt.Errorf("identity: scan principal: %w", err)
	}
	return principalFromRecord(row)
}

// findPrincipal reads the (source, name) natural key on the caller's query
// surface.
func findPrincipal(ctx context.Context, q sqlite.Querier, source, name string) (Principal, error) {
	row, err := opdb.New(sqlite.ReadOnly{Querier: q}).GetPrincipalBySourceAndName(ctx, opdb.GetPrincipalBySourceAndNameParams{
		Source: source,
		Name:   name,
	})
	if errors.Is(err, sql.ErrNoRows) {
		return Principal{}, errs.E(errs.CodeNotFound, "principal not found")
	}
	if err != nil {
		return Principal{}, fmt.Errorf("identity: scan principal: %w", err)
	}
	return principalFromRecord(row)
}

// listPrincipals reads every principal row on the caller's query surface.
func listPrincipals(ctx context.Context, q sqlite.Querier) ([]Principal, error) {
	rows, err := opdb.New(sqlite.ReadOnly{Querier: q}).ListPrincipals(ctx)
	if err != nil {
		return nil, fmt.Errorf("identity: list principals: %w", err)
	}
	out := make([]Principal, 0, len(rows))
	for _, row := range rows {
		p, err := principalFromRecord(row)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, nil
}

// scanner is the subset of *sql.Row / *sql.Rows the principal scan needs.
type scanner interface{ Scan(dest ...any) error }

// scanPrincipal reads one principals row; an unparseable stored timestamp
// is a corrupt row and fails closed (typed INTERNAL), never silently zeroed.
func scanPrincipal(row scanner) (Principal, error) {
	var p Principal
	var created, updated string
	err := row.Scan(&p.UID, &p.Source, &p.Type, &p.Name, &p.State, &created, &updated)
	if errors.Is(err, sql.ErrNoRows) {
		return Principal{}, errs.E(errs.CodeNotFound, "principal not found")
	}
	if err != nil {
		return Principal{}, fmt.Errorf("identity: scan principal: %w", err)
	}
	return principalFromStoredFields(p.UID, p.Source, p.Type, p.Name, p.State, created, updated)
}

func principalFromRecord(row opdb.Principal) (Principal, error) {
	return principalFromStoredFields(row.ID, row.Source, row.Type, row.Name, row.State, row.CreatedAt, row.UpdatedAt)
}

func principalFromStoredFields(uid, source, typ, name, state, created, updated string) (Principal, error) {
	p := Principal{UID: uid, Source: source, Type: typ, Name: name, State: state}
	var err error
	if p.CreatedAt, err = jsonx.ParseTime(created); err != nil {
		return Principal{}, errsInternal(fmt.Sprintf("identity: principal %s has corrupt created_at %q", p.UID, created))
	}
	if p.UpdatedAt, err = jsonx.ParseTime(updated); err != nil {
		return Principal{}, errsInternal(fmt.Sprintf("identity: principal %s has corrupt updated_at %q", p.UID, updated))
	}
	return p, nil
}

func samePrincipalRecord(actual, expected Principal) bool {
	return actual.UID == expected.UID && actual.Source == expected.Source &&
		actual.Type == expected.Type && actual.Name == expected.Name && actual.State == expected.State &&
		jsonx.FormatTime(actual.CreatedAt) == jsonx.FormatTime(expected.CreatedAt) &&
		jsonx.FormatTime(actual.UpdatedAt) == jsonx.FormatTime(expected.UpdatedAt)
}

// SetPrincipalState moves the lifecycle state within the frozen vocabulary
// (M1 不建模迁移合法性). RowsAffected 两段式：0 行是 NOT_FOUND，不是成功。
func SetPrincipalState(ctx context.Context, db ControlDB, uid, state string) error {
	if !stateVocabulary[state] {
		return errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("principal state %q is not in the vocabulary", state), "field", "state")
	}
	return db.Mutate(ctx, func(tx *sql.Tx) error {
		return setPrincipalStateTx(ctx, tx, uid, state)
	})
}

// setPrincipalStateTx is the in-transaction half of SetPrincipalState,
// shared with product-face verbs that add their own guards in the same
// write transaction (SetUserState 的最后管理员守卫,naslo-rlt1)。
func setPrincipalStateTx(ctx context.Context, tx *sql.Tx, uid, state string) error {
	n, err := opdb.New(tx).UpdatePrincipalState(ctx, opdb.UpdatePrincipalStateParams{
		State: state, UpdatedAt: jsonx.FormatTime(time.Now()), ID: uid,
	})
	if err != nil {
		return err
	}
	if n == 0 {
		return errs.E(errs.CodeNotFound, "principal not found")
	}
	if n != 1 {
		return errsInternal(fmt.Sprintf("identity: set state affected %d rows, want 1", n))
	}
	stored, err := getPrincipal(ctx, tx, uid)
	if errs.Is(err, errs.CodeNotFound) {
		return errsInternal(fmt.Sprintf("identity: principal %s missing after state update", uid))
	}
	if err != nil {
		return err
	}
	if stored.State != state {
		return errsInternal(fmt.Sprintf("identity: principal %s state readback %q differs from accepted state %q", uid, stored.State, state))
	}
	return nil
}

// SetPrincipalRole assigns the product role of a USER principal (one row
// per principal; re-assign overwrites). GROUP/APP 主体没有产品角色——产品
// 管理权限是人的轴（architecture.md §6.1）。返回旧角色（"" = 此前无角色
// 行）：旧角色的读回与覆盖写在同一写事务内（无读-写窗口），管理面的审计
// 据此判定授予/撤销方向（naslo-w1n3）。
func SetPrincipalRole(ctx context.Context, db ControlDB, uid, role string) (string, error) {
	if !roleVocabulary[role] {
		return "", errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("role %q is not in the vocabulary (ADMIN/USER)", role), "field", "role")
	}
	var previous string
	err := db.Mutate(ctx, func(tx *sql.Tx) error {
		var err error
		previous, err = setPrincipalRoleTx(ctx, tx, uid, role)
		return err
	})
	if err != nil {
		return "", err
	}
	return previous, nil
}

// setPrincipalRoleTx is the in-transaction half of SetPrincipalRole, shared
// with the audited variant (audit_tx.go,naslo-x1ir):主体读回、类型门、旧角色
// 同事务读回(naslo-w1n3)、最后一个 ACTIVE ADMIN 守卫(naslo-rlt1)、覆盖写
// 与读回全在此,返回旧角色("" = 此前无角色行)。
func setPrincipalRoleTx(ctx context.Context, tx *sql.Tx, uid, role string) (string, error) {
	p, err := getPrincipal(ctx, tx, uid)
	if err != nil {
		return "", err
	}
	if p.Type != TypeUser {
		return "", errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("principal %s is a %s, not a %s: product roles apply to users only", uid, p.Type, TypeUser))
	}
	// 旧角色先于覆盖写读回（同一写事务）：ErrNoRows = 此前无角色行
	// （寻常事实，previous 保持 ""）；其余读失败 typed 上抛。
	previous := ""
	if r, err := opdb.New(tx).GetPrincipalRole(ctx, uid); err == nil {
		previous = r
	} else if !errors.Is(err, sql.ErrNoRows) {
		return "", fmt.Errorf("identity: read prior principal role: %w", err)
	}
	// 最后一个 ACTIVE ADMIN 守卫（naslo-rlt1）：唯一 ACTIVE ADMIN 的
	// 降级在同一写事务内 typed 拒绝——零 ADMIN 后管理面永久 403，
	// 不可恢复。授予（含 ADMIN→ADMIN）不经过此分支。
	if p.State == StateActive && previous == RoleAdmin && role != RoleAdmin {
		if err := refuseLastActiveAdmin(ctx, tx, uid, "demote"); err != nil {
			return "", err
		}
	}
	if err := upsertPrincipalRoleTx(ctx, tx, uid, role); err != nil {
		return "", err
	}
	return previous, nil
}

// upsertPrincipalRoleTx writes the role row with the two-stage RowsAffected
// check and the post-write readback (写后必观察): readback 差异是 typed
// INTERNAL,绝不是成功。
func upsertPrincipalRoleTx(ctx context.Context, tx *sql.Tx, uid, role string) error {
	n, err := opdb.New(tx).UpsertPrincipalRole(ctx, opdb.UpsertPrincipalRoleParams{
		PrincipalID: uid, Role: role, CreatedAt: jsonx.FormatTime(time.Now()),
	})
	if err != nil {
		return err
	}
	if n != 1 {
		return errsInternal(fmt.Sprintf("identity: set role affected %d rows, want 1", n))
	}
	storedRole, err := opdb.New(tx).GetPrincipalRole(ctx, uid)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return errsInternal(fmt.Sprintf("identity: principal %s role missing after upsert", uid))
		}
		return fmt.Errorf("identity: read principal role after upsert: %w", err)
	}
	if storedRole != role {
		return errsInternal(fmt.Sprintf("identity: principal %s role readback %q differs from accepted role %q", uid, storedRole, role))
	}
	return nil
}

// PrincipalRole reports the principal's product role; ok=false when none
// is assigned (the principal may exist or not — callers needing existence
// check GetPrincipal).
func PrincipalRole(ctx context.Context, db ControlDB, uid string) (string, bool, error) {
	var role string
	var ok bool
	err := db.Read(ctx, func(q sqlite.Querier) error {
		var err error
		role, err = opdb.New(sqlite.ReadOnly{Querier: q}).GetPrincipalRole(ctx, uid)
		switch {
		case errors.Is(err, sql.ErrNoRows):
			return nil // no role assigned
		case err != nil:
			return fmt.Errorf("identity: read principal role: %w", err)
		}
		ok = true
		return nil
	})
	return role, ok, err
}

// DeletePrincipal removes a principal whose dependencies are settled. The
// deletion guard (delete_guard.go) runs FIRST inside the same write
// transaction: any live reference (sessions, group memberships in either
// direction, and every data-holding face — naslo-zgx.1) blocks with a typed
// DEPENDENCY_BLOCKED error carrying the 「表.列」 blocker list, and no DELETE
// statement is even attempted — the RESTRICT foreign keys are the backstop,
// never the error channel. The principal's own attributes go with it
// (deletePrincipalTx): product-role rows cascade (own attribute), and the
// credential/passkey/ceremony rows are destroyed explicitly (no FK — the
// destruction is this verb's documented contract, not the schema's).
func DeletePrincipal(ctx context.Context, db ControlDB, uid string) ([]string, error) {
	var blockers []string
	err := db.Mutate(ctx, func(tx *sql.Tx) error {
		var err error
		blockers, err = PrincipalDeletionBlockers(ctx, tx, uid)
		if err != nil {
			return err
		}
		if len(blockers) > 0 {
			return errs.E(errs.CodeDependencyBlocked,
				fmt.Sprintf("principal %s has %d unsettled reference(s); resolve them first", uid, len(blockers)),
				"uid", uid, "blockers", strings.Join(blockers, "; "))
		}
		return deletePrincipalTx(ctx, tx, uid)
	})
	if err != nil {
		return blockers, err
	}
	return nil, nil
}

// deletePrincipalTx destroys the principal's own attributes and removes the
// row, inside the caller's transaction. 凭据/passkey/在途仪式行随主体销毁
// (delete_guard.go 文件头的自身属性裁决;三表无外键,销毁是本动词的契约,
// 不是 schema 的),三枚确定性 ref 的密封凭据 blob(auth/password、
// auth/totp、auth/totpPending;口令 PHC/TOTP 密钥/pending 绑定材料)与
// 凭据行同生共死,同事务销毁并读回缺席核验(naslo-hatx,sync 端点删除的
// 同款裁决:「主体已删、密封凭据材料还在」的状态在库内不可表示)。产品
// 角色行经 FK CASCADE 随行。协议凭据供给行
// (identity_protocol_credentials,naslo-8pdi)同判据:主体自身属性,
// DeletePrincipalProtocolCredentials 显式销毁。
func deletePrincipalTx(ctx context.Context, tx *sql.Tx, uid string) error {
	q := opdb.New(tx)
	if _, err := q.AuthDeleteCredential(ctx, uid); err != nil {
		return fmt.Errorf("identity: destroy principal identity_credentials rows: %w", err)
	}
	if err := destroyPrincipalCredentialBlobsTx(ctx, tx, uid); err != nil {
		return err
	}
	if _, err := q.DeletePrincipalPasskeys(ctx, uid); err != nil {
		return fmt.Errorf("identity: destroy principal identity_passkeys rows: %w", err)
	}
	if _, err := q.DeletePrincipalWebAuthnCeremonies(ctx, sql.NullString{String: uid, Valid: true}); err != nil {
		return fmt.Errorf("identity: destroy principal identity_webauthn_ceremonies rows: %w", err)
	}
	if _, err := q.DeletePrincipalProtocolCredentials(ctx, uid); err != nil {
		return fmt.Errorf("identity: destroy principal identity_protocol_credentials rows: %w", err)
	}
	n, err := q.DeletePrincipal(ctx, uid)
	if err != nil {
		return err
	}
	if n == 0 {
		return errs.E(errs.CodeNotFound, "principal not found")
	}
	if n != 1 {
		return errsInternal(fmt.Sprintf("identity: delete principal affected %d rows, want 1", n))
	}
	remaining, err := q.CountPrincipalOwnedRows(ctx, uid)
	if err != nil {
		return fmt.Errorf("identity: observe deleted principal rows: %w", err)
	}
	if remaining != 0 {
		return errsInternal(fmt.Sprintf("identity: principal %s still has %d owned row(s) after delete", uid, remaining))
	}
	return nil
}

// destroyPrincipalCredentialBlobsTx destroys the principal's three
// deterministic sealed-credential blobs inside the caller's transaction and
// read-verifies their absence (写后必观察;sync/endpoints.go DeleteEndpoint
// 的同款姿势,naslo-ggo4/naslo-hatx:行与信封同生共死)。blob 缺席是幂等
// no-op(主体可能从未设置过对应凭据,DeleteSecret 对 0 行同样成功);
// 读回仍在 = typed INTERNAL(销毁未发生,绝不冒充成功)。历史遗留孤儿
// (本函数生效前删除的主体所留)照 naslo-ggo4 裁决不为此发明回收面。
func destroyPrincipalCredentialBlobsTx(ctx context.Context, tx *sql.Tx, uid string) error {
	for _, ref := range []string{PasswordSecretRef(uid), TOTPSecretRef(uid), TOTPPendingSecretRef(uid)} {
		if err := opdb.New(tx).DeleteSecret(ctx, ref); err != nil {
			return fmt.Errorf("identity: destroy sealed credential blob %s of principal %s: %w", ref, uid, err)
		}
		if _, err := opdb.New(sqlite.ReadOnly{Querier: tx}).GetSecret(ctx, ref); !errors.Is(err, sql.ErrNoRows) {
			if err != nil {
				return err
			}
			return errsInternal(fmt.Sprintf(
				"identity: sealed credential blob %s of principal %s survived its destruction readback", ref, uid))
		}
	}
	return nil
}
