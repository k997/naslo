package identity

// audit_tx.go — identity 管理写面的同事务审计发射缝(naslo-x1ir;
// architecture.md §12「审计失败只能使同一数据库事务回滚,不能回滚已经
// 发生的宿主效果」)。
//
// 形状(files 域 audit_tx.go / content 域同款消费者侧缝,scope 面
// *Audited 变体同款命名):域不 import audit 域(archtest 规则 (a)),
// AuditEmitter 是消费侧小接口,cmd/nasd-assembly 注入 audit 域的
// AppendTx 同事务写手;本域声明自己发射的事实,词汇以包内字面量承载、
// 由 audit_tx_test.go 逐字钉回 internal/domain/audit 白名单(漂移即红)。
//
// 纯 DB 管理动词的 *Audited 变体把审计行骑进业务写自己的 Mutate:业务
// 写与读回成功后发射,发射失败即整个事务回滚——管理写零幸存(不留没有
// 账的授权/删除/停用)。SMB/protocol 宿主效果先行的面不经本缝(§12:
// 审计失败不能回滚已发生的宿主效果),保留事后语义由调用面标注。
//
// 结果词汇:本缝只发成功腿(result=OK)——typed 拒绝与确定失败走错误
// 通道逐字透传,不落账(管理面既有先例「失败分支不落账」);拒绝与失败
// 的审计结算归调用面的三态缝,不在域。

import (
	"context"
	"database/sql"
	"fmt"
	"strings"

	"naslo/internal/errs"
	"naslo/internal/ids"
)

// 动作/来源/结果词汇字面量(audit_tx_test.go 逐字钉回 audit 域常量;
// 漂移即红)。管理动作是 §12 委托面的 legacy 词,跑 details 自由键
// (snake_case 上限内),typed reason 约束归新词管理动作。
const (
	auditActionPrincipalCreate     = "principal.create"
	auditActionPrincipalDelete     = "principal.delete"
	auditActionPrincipalInvalidate = "principal.invalidate"
	auditActionPrincipalDisable    = "principal.disable"
	auditActionPrincipalEnable     = "principal.enable"
	auditActionRoleGrant           = "role.grant"
	auditActionRoleRevoke          = "role.revoke"
	auditActionGroupMemberAdd      = "group.member_add"
	auditActionGroupMemberRemove   = "group.member_remove"

	auditSourceAPI     = "API"
	auditSourceUnknown = "UNKNOWN"

	auditResultOK = "OK"
)

// IdentityAuditEvent is one audit fact the identity domain emits. The
// string fields carry audit-domain vocabulary spellings; the injected
// emitter validates them against the audit vocabulary and writes the row
// inside the caller's transaction — same-transaction shape: an audit
// refusal rolls the business write back.
type IdentityAuditEvent struct {
	Source  string
	ActorID string
	Action  string
	Target  string
	Result  string
	Details map[string]string
}

// AuditEmitter is the audit emission seam (architecture.md §2: 域不
// import 其他域;声明小接口由装配注入)。The audit domain's
// same-transaction writer is injected at assembly; the vocabulary this
// domain emits is pinned to the audit domain by audit_tx_test.go.
type AuditEmitter interface {
	// AppendIdentityAuditTx appends one identity audit event inside the
	// caller's transaction: audit failure = business rollback.
	AppendIdentityAuditTx(ctx context.Context, tx *sql.Tx, ev IdentityAuditEvent) error
}

// AuditCaller carries the emission face's source and authenticated actor.
// 生产装配传 {Source: "API", ActorID: 会话主体};Source 缺省归 UNKNOWN
// (零值 = 来源未申报,instance 面 AuditContext 同款诚实缺省),actor 空
// 落 actor_id NULL(§12:主体无法识别时 actor_id 为空)。
type AuditCaller struct {
	Source  string
	ActorID string
}

// requireAuditEmitter refuses emission-less audited verbs: 没有审计缝的
// 管理写面不是可部署能力(工程纪律 7;api 构造期 Audit 必注入同裁决),
// nil 不默认、不静默免审计。
func requireAuditEmitter(emit AuditEmitter) error {
	if emit == nil {
		return errs.E(errs.CodeInternal, "identity: audited verb requires an audit emitter (审计缝缺席的管理写不是可部署能力)")
	}
	return nil
}

// emitIdentityAuditTx projects one fact through the emitter inside the
// caller's transaction; the emitter's refusal (vocabulary drift, storage
// failure) rolls the whole business write back.
func emitIdentityAuditTx(ctx context.Context, tx *sql.Tx, emit AuditEmitter, caller AuditCaller, action, target string, details map[string]string) error {
	source := caller.Source
	if source == "" {
		source = auditSourceUnknown
	}
	return emit.AppendIdentityAuditTx(ctx, tx, IdentityAuditEvent{
		Source: source, ActorID: caller.ActorID, Action: action,
		Target: target, Result: auditResultOK, Details: details,
	})
}

// roleAuditAction decides the grant/revoke word from the in-transaction
// previous-role fact (naslo-w1n3 方向判据的域内落点):ADMIN→USER 是收回,
// 升级/平级/首次授予是授予。
func roleAuditAction(previous, role string) string {
	if previous == RoleAdmin && role == RoleUser {
		return auditActionRoleRevoke
	}
	return auditActionRoleGrant
}

// SetPrincipalRoleAudited assigns the product role and emits the
// role.grant/role.revoke row in the SAME write transaction (naslo-x1ir①):
// 审计 INSERT 失败即整支回滚,不留没有账的角色变更。details 携带方向事实
// (role=新角色;previous_role=旧角色,首次授予省略)——键取 §12 的
// snake_case 形;旧驼峰键 audit.AppendTx 按构造拒绝,事后缝里从未落过行。
func SetPrincipalRoleAudited(ctx context.Context, db ControlDB, uid, role string, caller AuditCaller, emit AuditEmitter) (string, error) {
	if !roleVocabulary[role] {
		return "", errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("role %q is not in the vocabulary (ADMIN/USER)", role), "field", "role")
	}
	if err := requireAuditEmitter(emit); err != nil {
		return "", err
	}
	var previous string
	err := db.Mutate(ctx, func(tx *sql.Tx) error {
		var err error
		previous, err = setPrincipalRoleTx(ctx, tx, uid, role)
		if err != nil {
			return err
		}
		details := map[string]string{"role": role}
		if previous != "" {
			details["previous_role"] = previous
		}
		return emitIdentityAuditTx(ctx, tx, emit, caller, roleAuditAction(previous, role), uid, details)
	})
	if err != nil {
		return "", err
	}
	return previous, nil
}

// SetUserStateAudited moves a USER principal's lifecycle state and emits
// the principal.disable/principal.enable row in the SAME write transaction
// (naslo-x1ir①):类型检查、最后一个 ACTIVE ADMIN 守卫(naslo-rlt1)、状态
// 写与审计行同事务,审计失败整支回滚。
func SetUserStateAudited(ctx context.Context, db ControlDB, uid, state string, caller AuditCaller, emit AuditEmitter) error {
	if state != StateActive && state != StateDisabled {
		return errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("state %q is not a user-face action (ACTIVE/DISABLED)", state), "field", "state")
	}
	if err := requireAuditEmitter(emit); err != nil {
		return err
	}
	return db.Mutate(ctx, func(tx *sql.Tx) error {
		if err := setUserStateTx(ctx, tx, uid, state); err != nil {
			return err
		}
		action := auditActionPrincipalDisable
		if state == StateActive {
			action = auditActionPrincipalEnable
		}
		return emitIdentityAuditTx(ctx, tx, emit, caller, action, uid, nil)
	})
}

// CreateUserAudited creates one NAS-managed (LOCAL/USER) principal with its
// optional role and emits the principal.create row in the SAME write
// transaction (naslo-x1ir①)。普通 CreateUser 的建行/授角色是两支 Mutate
// (两写之间崩溃留「有行无角色」,由重试收敛);本变体三事一支事务——审计
// 失败连角色带主体行整支回滚,零半创建。
func CreateUserAudited(ctx context.Context, db ControlDB, spec UserCreateSpec, caller AuditCaller, emit AuditEmitter) (Principal, error) {
	spec, err := validateUserCreateSpec(spec)
	if err != nil {
		return Principal{}, err
	}
	if err := requireAuditEmitter(emit); err != nil {
		return Principal{}, err
	}
	var created Principal
	err = db.Mutate(ctx, func(tx *sql.Tx) error {
		p, err := createPrincipalTx(ctx, tx, ids.NewUID(uidPrefix[TypeUser]), PrincipalSpec{
			Source: SourceLocal, Type: TypeUser, Name: spec.Name, State: StateActive,
		})
		if err != nil {
			return err
		}
		if spec.Role != "" {
			// 新主体的角色授予是净升级(ACTIVE ADMIN 集合只增不减),
			// 守卫不适用;覆盖写读回同 setPrincipalRoleTx 的纪律。
			if err := upsertPrincipalRoleTx(ctx, tx, p.UID, spec.Role); err != nil {
				return err
			}
		}
		created = p
		details := map[string]string{"source": p.Source, "type": p.Type, "role": spec.Role}
		return emitIdentityAuditTx(ctx, tx, emit, caller, auditActionPrincipalCreate, p.UID, details)
	})
	if err != nil {
		return Principal{}, err
	}
	return created, nil
}

// CreateGroupAudited creates one NAS-managed (LOCAL/GROUP) principal and
// emits the principal.create row in the SAME write transaction
// (naslo-x1ir①);details 携带 GROUP 事实(与既有产品面投影同键)。
func CreateGroupAudited(ctx context.Context, db ControlDB, name string, caller AuditCaller, emit AuditEmitter) (Principal, error) {
	if err := requireAuditEmitter(emit); err != nil {
		return Principal{}, err
	}
	var created Principal
	err := db.Mutate(ctx, func(tx *sql.Tx) error {
		p, err := createPrincipalTx(ctx, tx, ids.NewUID(uidPrefix[TypeGroup]), PrincipalSpec{
			Source: SourceLocal, Type: TypeGroup, Name: strings.TrimSpace(name), State: StateActive,
		})
		if err != nil {
			return err
		}
		created = p
		return emitIdentityAuditTx(ctx, tx, emit, caller, auditActionPrincipalCreate, p.UID,
			map[string]string{"source": p.Source, "type": p.Type})
	})
	if err != nil {
		return Principal{}, err
	}
	return created, nil
}

// AddGroupMemberAudited adds one membership row and emits the
// group.member_add row in the SAME write transaction (naslo-x1ir①)。
func AddGroupMemberAudited(ctx context.Context, db ControlDB, groupUID, memberUID string, caller AuditCaller, emit AuditEmitter) error {
	if err := requireAuditEmitter(emit); err != nil {
		return err
	}
	return db.Mutate(ctx, func(tx *sql.Tx) error {
		if err := addGroupMemberTx(ctx, tx, groupUID, memberUID); err != nil {
			return err
		}
		return emitIdentityAuditTx(ctx, tx, emit, caller, auditActionGroupMemberAdd, groupUID,
			map[string]string{"member": memberUID})
	})
}

// RemoveGroupMemberAudited removes one membership row and emits the
// group.member_remove row in the SAME write transaction (naslo-x1ir①)。
func RemoveGroupMemberAudited(ctx context.Context, db ControlDB, groupUID, memberUID string, caller AuditCaller, emit AuditEmitter) error {
	if err := requireAuditEmitter(emit); err != nil {
		return err
	}
	return db.Mutate(ctx, func(tx *sql.Tx) error {
		if err := removeGroupMemberTx(ctx, tx, groupUID, memberUID); err != nil {
			return err
		}
		return emitIdentityAuditTx(ctx, tx, emit, caller, auditActionGroupMemberRemove, groupUID,
			map[string]string{"member": memberUID})
	})
}

// DeleteUserAudited removes one USER principal under an explicit §C13
// resolution and emits the principal.delete row in the SAME write
// transaction (naslo-x1ir①):处置腿、行删除与审计行同事务,审计失败整支
// 回滚(授权行原样、主体行原样)。details 携带 mode 与存在时的
// target_uid 事实(§C13 决议如实落账)。
func DeleteUserAudited(ctx context.Context, db ControlDB, uid string, resolution UserDeleteResolution, caller AuditCaller, emit AuditEmitter) ([]string, error) {
	if err := requireAuditEmitter(emit); err != nil {
		return nil, err
	}
	var blockers []string
	err := db.Mutate(ctx, func(tx *sql.Tx) error {
		var err error
		blockers, err = deleteUserTx(ctx, tx, uid, resolution)
		if err != nil {
			return err
		}
		details := map[string]string{"mode": resolution.Mode}
		if resolution.TargetUID != "" {
			details["target_uid"] = resolution.TargetUID
		}
		return emitIdentityAuditTx(ctx, tx, emit, caller, auditActionPrincipalDelete, uid, details)
	})
	if err != nil {
		return blockers, err
	}
	return nil, nil
}

// InvalidateExternalUserAudited marks an imported external identity invalid
// and emits the principal.invalidate row in the SAME write transaction as
// the TOMBSTONED write (naslo-x1ir①)。写前重观察宿主账户(§C14 既有裁决)
// 在事务外——观察是外部事实,审计缝只骑落库半边;引用一行不清除。
func InvalidateExternalUserAudited(ctx context.Context, db ControlDB, src HostUserSource, uid string, caller AuditCaller, emit AuditEmitter) (Principal, error) {
	if err := requireAuditEmitter(emit); err != nil {
		return Principal{}, err
	}
	if src == nil {
		return Principal{}, errsInternal("identity: invalidation anchors on fresh host observation; no observation source is wired")
	}
	p, err := GetPrincipal(ctx, db, uid)
	if err != nil {
		return Principal{}, err
	}
	if p.Type != TypeUser {
		return Principal{}, errs.E(errs.CodeUnsupported,
			fmt.Sprintf("principal %s is a %s, not a %s: the invalidation face holds users only", uid, p.Type, TypeUser),
			"uid", uid)
	}
	if p.Source != SourceLinuxLocal {
		return Principal{}, errs.E(errs.CodeUnsupported,
			fmt.Sprintf("principal %s is a %s identity: only imported external identities are invalidated (§C14); NAS-managed users are deleted through the deletion face", uid, p.Source),
			"uid", uid)
	}
	users, err := src.ObserveHostUsers(ctx)
	if err != nil {
		return Principal{}, err
	}
	for _, u := range users {
		if u.Name == p.Name {
			return Principal{}, errs.E(errs.CodePreconditionRequired,
				fmt.Sprintf("host account %q is still present in the fresh observation; the identity has not been deleted externally — disable the user instead", p.Name),
				"uid", uid, "name", p.Name)
		}
	}
	if err := db.Mutate(ctx, func(tx *sql.Tx) error {
		if err := setPrincipalStateTx(ctx, tx, uid, StateTombstoned); err != nil {
			return err
		}
		return emitIdentityAuditTx(ctx, tx, emit, caller, auditActionPrincipalInvalidate, uid, nil)
	}); err != nil {
		return Principal{}, err
	}
	return GetPrincipal(ctx, db, uid)
}
