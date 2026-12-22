package api

// identity_admin.go — 用户与用户组管理面(naslo-hm4.6;qna/02 §B14/§C6/
// §C16/C17、architecture.md §6.1、02-requirements §7)。hm4.4 的
// identity_users.go 是宿主账户的发现/导入面;本文件是导入/登记之后的产品
// 管理面:
//
//	GET    /api/v1/identity/accounts                            用户列表(USER 型;
//	                                                         includeApp=true 才含
//	                                                         App Identity——§B14
//	                                                         「高级视图可见」)
//	POST   /api/v1/identity/accounts                            创建 NAS-managed 用户
//	POST   /api/v1/identity/accounts/{uid}/role                 角色授予(ADMIN/USER,
//	                                                         §C16/C17)
//	POST   /api/v1/identity/accounts/{uid}/state                停用/启用(ACTIVE|
//	                                                         DISABLED)
//	POST   /api/v1/identity/accounts/{uid}/credential           建立/重置本地口令
//	                                                         (首次=credential.set,
//	                                                         重置=credential.reset)
//	GET    /api/v1/identity/accounts/{uid}/deletion             删除预检(数据归属
//	                                                         清单 + 是否需要
//	                                                         §C13 决议)
//	POST   /api/v1/identity/accounts/{uid}/deletion             删除(§C13 决议
//	                                                         {mode,targetUid?};
//	                                                         无决议遇归属面
//	                                                         409 阻塞清单)
//	POST   /api/v1/identity/accounts/{uid}/invalidation         外部身份标失效
//	                                                         (§C14,LINUX_LOCAL
//	                                                         专属;不清引用)
//	GET    /api/v1/identity/groups                           组列表
//	POST   /api/v1/identity/groups                           创建组
//	GET    /api/v1/identity/groups/{uid}/members             组成员列表
//	POST   /api/v1/identity/groups/{uid}/members             加成员
//	DELETE /api/v1/identity/groups/{uid}/members/{memberUid} 移除成员
//
// 纪律(identity_users.go 同款):
//   - 授权:会话门 + 管理员门(audit.go 同款闭包;用户/组管理与宿主账户
//     枚举同为管理事实,§C16 Admin 是产品角色;角色逐次读 principal_roles
//     不缓存)。
//   - 依赖方向(archtest (a)/(b)):本文件只 import 标准库与 internal/
//     {errs,jsonx};域事实经消费者小接口(IdentityAdminSurface/
//     CredentialAdminSurface)进入,装配层投影域类型与 auth store;typed
//     拒绝逐字透传,错误一律 errs 信封。
//   - 列表是来源/状态/角色的如实投影(§C6 来源可见):source 原样透传
//     (LOCAL/LINUX_LOCAL/LDAP/AD 词汇单点在域),无角色行如实呈「无角色」
//     (不折叠成 USER),无凭据行如实呈 credentialEstablished=false——
//     导入的外部身份「不能密码登录」是结构事实(§6.1),由本面如实呈现。
//   - 删除与失效在面内(naslo-zgx.1,§6.1/§C13/§C14):删除预检列出数据
//     归属清单,删除携带显式决议(TRANSFER/RETAIN/CONFIRM——§C13 采纳 B,
//     缺省拒);LINUX_LOCAL 主体的删除在域内恒拒,失效动词(标 TOMBSTONED)
//     是它的修复路径,引用不清除。域 typed 拒绝逐字透传。
//   - 审计:全部管理动作经注入的 IdentityActionAuditor 落账(动作词汇是
//     audit 白名单的镜像字面量,词汇单点在域,写面校验是回底);构造期
//     必注入(sessionRevocationAuditor 同裁决:审计是正确性挂件)。

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"time"

	"naslo/internal/errs"
	"naslo/internal/jsonx"
)

// MaxIdentityAdminBodyBytes 是本面请求体预算(通用 64 KiB 档)。
const MaxIdentityAdminBodyBytes = 64 << 10

// 管理动作的 audit 白名单镜像字面量(词汇单点在 internal/domain/audit;
// 本面只持常量,装配层写面校验是回底)。仅剩本面仍在发射的词:PROTOCOL/
// SMB 宿主效果先行面(naslo-x1ir② 事后语义)。纯 DB 管理动词的词
// (principal.create/delete/invalidate、principal.enable/disable 的 USER
// 腿、role.grant/revoke、credential.set/reset、group.member_add/remove)
// 已随 naslo-x1ir① 移入 identity 域同事务发射,字面量钉测在域。
const (
	auditPrincipalCreate  = "principal.create"
	auditPrincipalDelete  = "principal.delete"
	auditPrincipalDisable = "principal.disable"
	auditPrincipalEnable  = "principal.enable"
	auditCredentialSet    = "credential.set"
	auditCredentialReset  = "credential.reset"
	auditCredentialRemove = "credential.remove"
	// auditLoginLimitClear 是纯 IP 限流键管理清账的审计词(naslo-uig20,
	// 词汇单点在 internal/domain/audit,DDL CHECK 由 v086 扩)。
	auditLoginLimitClear = "login_limit.clear"
)

// 产品角色词汇的镜像字面量已随 naslo-x1ir① 撤出:role.grant/role.revoke
// 的方向判定与词汇单点在 identity 域(同事务发射,audit_tx.go 钉测钉回
// audit 白名单),本面不再持第二份。

// 用户面可设置的生命周期子集:停用/启用。PROVISIONING/DELETING/
// TOMBSTONED 是内部生命周期词汇,不进产品面(SCHEMA_INVALID)。
const (
	userStateActive   = "ACTIVE"
	userStateDisabled = "DISABLED"
)

// PrincipalView 是主体创建类动词的回答形状(hm4.4 ImportedPrincipalView
// 的别名——同一条 wire 形状,两处注解各说各的来源,不复制字段清单)。
type PrincipalView = ImportedPrincipalView

// UserAccountView 是用户管理列表的一行(域 UserAccount 的 wire 投影):
// type 恒 USER,includeApp=true 时可为 APP(§B14 高级视图行);role 为空
// = 未授予(与 USER 角色是两个事实);credentialEstablished 由凭据面逐行
// 补齐(无凭据行的导入身份如实呈现 false)。
type UserAccountView struct {
	UID                   string `json:"uid"`
	Source                string `json:"source"`
	Type                  string `json:"type"`
	Name                  string `json:"name"`
	State                 string `json:"state"`
	Role                  string `json:"role,omitempty"`
	CreatedAt             string `json:"createdAt"`
	CredentialEstablished bool   `json:"credentialEstablished"`
	SMBSupplied           bool   `json:"smbSupplied"`
	UnixName              string `json:"unixName,omitempty"`
	UnixUID               int64  `json:"unixUid,omitempty"`
	UnixGID               int64  `json:"unixGid,omitempty"`
	SMBGateState          string `json:"smbGateState,omitempty"`
	SMBOperation          string `json:"smbOperation,omitempty"`
	SMBOutcome            string `json:"smbOutcome,omitempty"`
	SMBDetail             string `json:"smbDetail,omitempty"`
}

// UserDeletionHoldingsView is the account deletion preflight: evidence-backed
// blockers and whether §C13 resolution is required. PROTOCOL rows also carry
// typed lifecycle facts; blockers remain data references and are unchanged.
type UserDeletionHoldingsView struct {
	UID                string                        `json:"uid"`
	Blockers           []string                      `json:"blockers"`
	RequiresResolution bool                          `json:"requiresResolution"`
	Lifecycle          *AccountDeletionLifecycleView `json:"lifecycle,omitempty"`
}

type AccountDeletionSMBGateState string

const (
	AccountDeletionSMBGateNone        AccountDeletionSMBGateState = "NONE"
	AccountDeletionSMBGatePlaceholder AccountDeletionSMBGateState = "PLACEHOLDER"
	AccountDeletionSMBGateEstablished AccountDeletionSMBGateState = "ESTABLISHED"
	AccountDeletionSMBGateUncertain   AccountDeletionSMBGateState = "UNCERTAIN"
	AccountDeletionSMBGateDisabled    AccountDeletionSMBGateState = "DISABLED"
	AccountDeletionSMBGateWithdrawn   AccountDeletionSMBGateState = "WITHDRAWN"
	AccountDeletionSMBGateUnknown     AccountDeletionSMBGateState = "UNKNOWN"
)

type AccountDeletionConnectionScope string

const (
	AccountDeletionConnectionScopeShare   AccountDeletionConnectionScope = "SHARE"
	AccountDeletionConnectionScopeUnknown AccountDeletionConnectionScope = "UNKNOWN"
)

// AccountDeletionLifecycleView contains the facts that a PROTOCOL deletion
// coordinator will execute before removing the Naslo principal. These facts
// are separate from data blockers and are localized by the client.
type AccountDeletionLifecycleView struct {
	ActiveNasloSessions               int                            `json:"activeNasloSessions"`
	PrincipalDisableRequired          bool                           `json:"principalDisableRequired"`
	SMBWithdrawalRequired             bool                           `json:"smbWithdrawalRequired"`
	SMBSupplied                       bool                           `json:"smbSupplied"`
	SMBGateState                      AccountDeletionSMBGateState    `json:"smbGateState"`
	ConnectionTerminationScope        AccountDeletionConnectionScope `json:"connectionTerminationScope"`
	OtherClientTreesMayBeDisconnected bool                           `json:"otherClientTreesMayBeDisconnected"`
	UnixIdentityBindingRetained       bool                           `json:"unixIdentityBindingRetained"`
	HostUnixAccountDeleted            bool                           `json:"hostUnixAccountDeleted"`
	FilesDeleted                      bool                           `json:"filesDeleted"`
}

// GroupView 是组管理列表的一行/创建动词的回答。
type GroupView struct {
	UID       string `json:"uid"`
	Name      string `json:"name"`
	State     string `json:"state"`
	CreatedAt string `json:"createdAt"`
}

// GroupMemberView 是组成员列表的一行(成员都是 USER 型主体;角色不入本
// 投影——组成员关系与产品角色是两条独立的轴)。
type GroupMemberView struct {
	UID   string `json:"uid"`
	Name  string `json:"name"`
	State string `json:"state"`
}

// CredentialView 是凭据建立动词的回答:目标主体的凭据世代与是否首次建立。
type CredentialView struct {
	UID             string `json:"uid"`
	CredentialEpoch int64  `json:"credentialEpoch"`
	Established     bool   `json:"established"`
}

// IdentityAdminSurface is the consumer-side view of the user/group
// management verbs (域 users.go/group.go 的收窄;typed refusals flow
// through verbatim)。变更动词携带 actorUID(会话门解析的会话主体):纯 DB
// 管理动词的审计行在域内骑业务写自己的事务发射(naslo-x1ir①,§12「审计
// 失败只能使同一数据库事务回滚」),actor 随行落 actor_id。
type IdentityAdminSurface interface {
	ListUserAccounts(ctx context.Context, includeApps bool) ([]UserAccountView, error)
	// CreateUserAccount 创建 NAS-managed 用户并同事务发射 principal.create。
	CreateUserAccount(ctx context.Context, actorUID, name, role string) (PrincipalView, error)
	// SetUserRole 返回该主体的旧角色("" = 此前无角色行)。旧角色的读回、
	// 覆盖写与 role.grant/role.revoke 审计行在域的同一写事务内(无读-写
	// 窗口,方向由事务内的 previous 事实判定,naslo-w1n3/x1ir①);typed
	// refusals flow through verbatim。
	SetUserRole(ctx context.Context, actorUID, uid, role string) (previousRole string, err error)
	// SetUserState 停用/启用并同事务发射 principal.disable/enable
	// (naslo-x1ir①)。
	SetUserState(ctx context.Context, actorUID, uid, state string) error
	// 删除三动词(naslo-zgx.1):预检(数据归属清单)/删除(§C13 决议,同事务
	// 发射 principal.delete,naslo-x1ir①)/外部身份失效(§C14,同事务发射
	// principal.invalidate)。typed refusals flow through verbatim——删除
	// 决议缺席或未结算面的 409 DEPENDENCY_BLOCKED 携带逐字阻塞清单。
	UserDeletionHoldings(ctx context.Context, uid string) (UserDeletionHoldingsView, error)
	DeleteUserAccount(ctx context.Context, actorUID, uid, mode, targetUID string) error
	InvalidateUserIdentity(ctx context.Context, actorUID, uid string) (PrincipalView, error)
	ListGroups(ctx context.Context) ([]GroupView, error)
	// CreateGroup 创建组并同事务发射 principal.create(GROUP 事实)。
	CreateGroup(ctx context.Context, actorUID, name string) (GroupView, error)
	GroupMembers(ctx context.Context, groupUID string) ([]GroupMemberView, error)
	// AddGroupMember / RemoveGroupMember 增删成员并同事务发射
	// group.member_add / group.member_remove(naslo-x1ir①)。
	AddGroupMember(ctx context.Context, actorUID, groupUID, memberUID string) error
	RemoveGroupMember(ctx context.Context, actorUID, groupUID, memberUID string) error
}

// ProtocolAccountAdminSurface carries the protocol-specific actions that live
// under the canonical accounts resource tree. Password bytes are accepted
// only for the duration of SupplySMBAccount and are never persisted by Naslo.
type ProtocolAccountAdminSurface interface {
	ListIdentityAccounts(ctx context.Context, includeApps bool) ([]UserAccountView, error)
	CreateProtocolAccount(ctx context.Context, name string) (PrincipalView, error)
	AccountType(ctx context.Context, uid string) (string, error)
	SetProtocolAccountState(ctx context.Context, uid, state string) (SMBAccountEffectView, error)
	ProtocolDeletionHoldings(ctx context.Context, uid string) (UserDeletionHoldingsView, error)
	DeleteProtocolAccount(ctx context.Context, uid, mode, targetUID string) error
	SupplySMBAccount(ctx context.Context, uid, password string) (SMBAccountEffectView, error)
	WithdrawSMBAccount(ctx context.Context, uid string) (SMBAccountEffectView, error)
}

type SMBAccountEffectView struct {
	State                string   `json:"state,omitempty"`
	Operation            string   `json:"operation,omitempty"`
	Generation           int64    `json:"generation"`
	Outcome              string   `json:"outcome"`
	SupplyOutcome        string   `json:"supplyOutcome"`
	ConfigurationOutcome string   `json:"configurationOutcome"`
	ConnectionOutcome    string   `json:"connectionOutcome"`
	Completed            []string `json:"completed"`
	Detail               string   `json:"detail,omitempty"`
}

// CredentialAdminSurface is the consumer-side view of the credential
// establishment face (auth store 的 DeriveCredential→EstablishDerived-
// Credential 两步收窄;昂贵计算在装配适配器内、任何写事务之外完成)。
// EstablishCredential 携带 actorUID:credential.set/reset 审计行在 store
// 的同一写事务内发射(naslo-x1ir①),actor=管理员、target=被重置主体。
type CredentialAdminSurface interface {
	EstablishCredential(ctx context.Context, actorUID, uid, password string) (epoch int64, established bool, err error)
	CredentialEstablished(ctx context.Context, uid string) (bool, error)
}

// IdentityActionResult 是 SMB/protocol 事后审计面的三态结果词汇
// (naslo-x1ir②;audit.Result 的本面镜像,词汇单点在 internal/domain/audit,
// 钉测逐字钉死):只有副作用已进入执行而效果无法证明时才记 UNCERTAIN,
// 不得折算 FAILED(§12:未派发、已拒绝、确定失败及审计写失败都不构成
// UNCERTAIN)。纯 DB 管理动词不经本词汇——它们的审计行在域内同事务发射,
// 只发成功腿,拒绝与失败走 typed 错误通道。
type IdentityActionResult string

const (
	ActionResultOK        IdentityActionResult = "OK"
	ActionResultFailed    IdentityActionResult = "FAILED"
	ActionResultUncertain IdentityActionResult = "UNCERTAIN"
)

// smbAuditOutcome maps the SMB effect view's outcome word onto the audit
// tri-state: SUCCEEDED→OK;FAILED→FAILED;UNCERTAIN→UNCERTAIN 并携带 typed
// reason(非 OK 事件的 §12 公共键);词汇外的值保守折 FAILED 并点名
// unknown_outcome_word(不把未知观察记成成功)。
func smbAuditOutcome(outcome string) (IdentityActionResult, string) {
	switch outcome {
	case "SUCCEEDED":
		return ActionResultOK, ""
	case "FAILED":
		return ActionResultFailed, ""
	case "UNCERTAIN":
		return ActionResultUncertain, "outcome_uncertain"
	default:
		return ActionResultFailed, "unknown_outcome_word"
	}
}

// IdentityActionAuditor 是 SMB/protocol 宿主效果先行动作的审计缝(装配落
// audit_events;缺席 = 无审计,但构造期要求显式注入——sessionRevocation
// Auditor 同裁决)。 naslo-x1ir② 按票面标注:这些动作(smb 供给/撤回/
// protocol 状态与建删)的宿主效果先于审计发生——smbpasswd 已执行——§12
// 「审计失败不能回滚已经发生的宿主效果」,故保留事后语义:审计写失败
// loudly 记日志、不回滚业务、不伪装成效果失败,结果按三态如实结算
// (UNCERTAIN 不折 FAILED)。纯 DB 管理动词不走本缝(域内同事务发射)。
type IdentityActionAuditor interface {
	RecordIdentityAction(ctx context.Context, actorUID, action, target string, result IdentityActionResult, details map[string]string)
}

// LoginLimitClearer 是登录限流纯 IP 键的管理清账视图(naslo-uig20:域
// auth.LoginLimiter.ClearIPKeys 收窄)。返回值是删除条数的观察事实。
type LoginLimitClearer interface {
	LoginClearIPKeys() int
}

// IdentityAdminDeps carries the injected surfaces; Surface/Credentials/
// Sessions/Authorize/Audit are required (工程纪律 7:没有凭据面或审计缝的
// 用户管理面不是可部署能力,构造期拒绝组装)。LoginLimitClear 同为必选
// (naslo-uig20:纯 IP 限流键的管理清账动词是反代形态全体性登录 DoS 的
// 唯一恢复路径,缺席的清账面=缺席的恢复路径;limiter 在登录面恒装配,
// 本面从同一实例闭合,不存在合理缺席)。
type IdentityAdminDeps struct {
	Surface         IdentityAdminSurface
	Protocol        ProtocolAccountAdminSurface
	Credentials     CredentialAdminSurface
	Sessions        SessionResolver
	Authorize       func(ctx context.Context, uid string) error
	Reauth          ReauthProtector
	Audit           IdentityActionAuditor
	LoginLimitClear LoginLimitClearer
	Now             func() time.Time // nil = time.Now(测试注入)
}

// IdentityAdminService serves /api/v1/identity/accounts 与 /api/v1/identity/
// groups 两棵子树。
type IdentityAdminService struct {
	surface         IdentityAdminSurface
	protocol        ProtocolAccountAdminSurface
	credentials     CredentialAdminSurface
	sessions        SessionResolver
	authorize       func(ctx context.Context, uid string) error
	reauth          ReauthProtector
	audit           IdentityActionAuditor
	loginLimitClear LoginLimitClearer
	now             func() time.Time
}

// NewIdentityAdminService wires the user/group management face.
func NewIdentityAdminService(deps IdentityAdminDeps) (*IdentityAdminService, error) {
	switch {
	case deps.Surface == nil:
		return nil, errs.E(errs.CodeInternal, "api: identity admin requires a user surface")
	case deps.Credentials == nil:
		return nil, errs.E(errs.CodeInternal, "api: identity admin requires a credential surface")
	case deps.Sessions == nil:
		return nil, errs.E(errs.CodeInternal, "api: identity admin requires a session resolver")
	case deps.Authorize == nil:
		return nil, errs.E(errs.CodeInternal, "api: identity admin requires an authorization gate")
	case deps.Reauth == nil:
		return nil, errs.E(errs.CodeInternal, "api: identity admin requires a reauthentication guard")
	case deps.Audit == nil:
		return nil, errs.E(errs.CodeInternal, "api: identity admin requires an action auditor")
	case deps.LoginLimitClear == nil:
		return nil, errs.E(errs.CodeInternal, "api: identity admin requires a login limit clear surface")
	}
	now := deps.Now
	if now == nil {
		now = time.Now
	}
	return &IdentityAdminService{
		surface:         deps.Surface,
		protocol:        deps.Protocol,
		credentials:     deps.Credentials,
		sessions:        deps.Sessions,
		authorize:       deps.Authorize,
		reauth:          deps.Reauth,
		audit:           deps.Audit,
		loginLimitClear: deps.LoginLimitClear,
		now:             now,
	}, nil
}

// Handler builds the routing. Go 的 method+path pattern 对其他方法答 405。
func (s *IdentityAdminService) Handler() http.Handler {
	mux := http.NewServeMux()
	g := newSessionGate(s.sessions, s.now, "identity").withFallbackFace("setup")
	mux.Handle("GET /api/v1/identity/accounts", g.admin(contextAdmin(s.authorize), s.handleListUsers))
	mux.Handle("POST /api/v1/identity/accounts", g.admin(contextAdmin(s.authorize), s.handleCreateUser))
	mux.Handle("POST /api/v1/identity/accounts/{uid}/role", g.admin(contextAdmin(s.authorize), s.handleSetRole))
	mux.Handle("POST /api/v1/identity/accounts/{uid}/state", g.admin(contextAdmin(s.authorize), s.handleSetState))
	mux.Handle("POST /api/v1/identity/accounts/{uid}/credential", g.admin(contextAdmin(s.authorize), s.handleEstablishCredential))
	mux.Handle("GET /api/v1/identity/accounts/{uid}/deletion", g.admin(contextAdmin(s.authorize), s.handleDeletionPrecheck))
	mux.Handle("POST /api/v1/identity/accounts/{uid}/deletion", g.admin(contextAdmin(s.authorize), s.handleDeleteUser))
	mux.Handle("POST /api/v1/identity/accounts/{uid}/invalidation", g.admin(contextAdmin(s.authorize), s.handleInvalidateUser))
	mux.Handle("POST /api/v1/identity/accounts/{uid}/smb/credential", g.admin(contextAdmin(s.authorize), s.handleSupplySMBCredential))
	mux.Handle("POST /api/v1/identity/accounts/{uid}/smb/withdrawal", g.admin(contextAdmin(s.authorize), s.handleWithdrawSMBCredential))
	mux.Handle("GET /api/v1/identity/groups", g.admin(contextAdmin(s.authorize), s.handleListGroups))
	mux.Handle("POST /api/v1/identity/groups", g.admin(contextAdmin(s.authorize), s.handleCreateGroup))
	mux.Handle("GET /api/v1/identity/groups/{uid}/members", g.admin(contextAdmin(s.authorize), s.handleListMembers))
	mux.Handle("POST /api/v1/identity/groups/{uid}/members", g.admin(contextAdmin(s.authorize), s.handleAddMember))
	mux.Handle("DELETE /api/v1/identity/groups/{uid}/members/{memberUid}", g.admin(contextAdmin(s.authorize), s.handleRemoveMember))
	mux.Handle("POST /api/v1/identity/login-limit/clear", g.admin(contextAdmin(s.authorize), s.handleClearLoginLimit))
	return mux
}

// handleClearLoginLimit serves POST /api/v1/identity/login-limit/clear
// (naslo-uig20;产品入口接线 naslo-6l3zh):管理员清账动词,删除全部纯 IP
// 限流键。反代形态下该键被全体客户端共享,单个用户成功永远清不掉它(成
// 功清账只清 (name,peer)),喷洒可无限期维持全体性登录 503——本动词是
// 不等窗口自然过期的恢复路径。无请求体(清账是全量动作,无按名/按 IP
// 选择面);(name,peer) 键不动,直连形态暴力破解保护不因清账弱化。
// 步升(naslo-6l3zh):清账改变的是限流攻击态(内存+快照文件,非权威数
// 据),但它是「管理员解除全体登录封锁」的管理决定,持管理员会话者可借
// 它洗掉自己后续穷举的退避——与本面其余敏感动词同族,必须以
// identity.login_limit.clear 过一次性重新认证(reserve→do→settle 闭环,
// 票只铸不结会让一次性授权台账悬空)。审计落 login_limit.clear 审计行
// (事后语义:清账效果在内存已生效,审计写失败只 loudly 记日志,
// IdentityAuditAdapter 契约)。
func (s *IdentityAdminService) handleClearLoginLimit(w http.ResponseWriter, r *http.Request, actor SessionPrincipal) {
	reservation, ok := reserveSensitiveMutation(w, r, s.reauth, actor,
		ReauthOpIdentityLoginLimitClear, "login-limiter", []byte(`{}`))
	if !ok {
		return
	}
	cleared := s.loginLimitClear.LoginClearIPKeys()
	s.audit.RecordIdentityAction(r.Context(), actor.UID, auditLoginLimitClear, "login-limiter",
		ActionResultOK, map[string]string{"cleared": strconv.Itoa(cleared), "scope": "ip_keys"})
	if !settleSensitiveSuccess(r.Context(), w, s.reauth, reservation) {
		return
	}
	writeJSON(w, http.StatusOK, loginLimitClearResponse{Cleared: cleared})
}

// loginLimitClearResponse 是清账动词的回答:被删除的纯 IP 键条数观察值。
type loginLimitClearResponse struct {
	Cleared int `json:"cleared"`
}

// handleListUsers serves GET /api/v1/identity/accounts?includeApp=.
// 普通列表包含 USER 与 PROTOCOL；includeApp=true 是高级视图的显式选择,
// 其它取值 422。系统账号不是 principals 行,结构上不进入账户列表。逐行
// 补凭据/供给状态:任一行读取失败 typed 拒绝整份列表,绝不带半猜的行继续。
func (s *IdentityAdminService) handleListUsers(w http.ResponseWriter, r *http.Request, _ SessionPrincipal) {
	includeApps := false
	if v := r.URL.Query().Get("includeApp"); v != "" {
		b, err := strconv.ParseBool(v)
		if err != nil {
			writeError(w, "setup", errs.E(errs.CodeSchemaInvalid,
				"identity: includeApp must be a boolean", "includeApp", v))
			return
		}
		includeApps = b
	}
	var accounts []UserAccountView
	var err error
	if s.protocol != nil {
		accounts, err = s.protocol.ListIdentityAccounts(r.Context(), includeApps)
	} else {
		accounts, err = s.surface.ListUserAccounts(r.Context(), includeApps)
	}
	if err != nil {
		writeError(w, "setup", err)
		return
	}
	out := make([]UserAccountView, 0, len(accounts))
	for _, acc := range accounts {
		if acc.Type == "USER" || acc.Type == "APP" {
			established, err := s.credentials.CredentialEstablished(r.Context(), acc.UID)
			if err != nil {
				writeError(w, "setup", err)
				return
			}
			acc.CredentialEstablished = established
		}
		out = append(out, acc)
	}
	writeJSON(w, http.StatusOK, map[string][]UserAccountView{"accounts": out})
}

type createUserRequest struct {
	Type string `json:"type"`
	Name string `json:"name"`
	Role string `json:"role,omitempty"`
}

// handleCreateUser serves POST /api/v1/identity/accounts. 创建走域面(角色
// 先于任何写入);同源同名 ALREADY_EXISTS 透传。审计:USER 分支的
// principal.create 由域在同一写事务内发射(naslo-x1ir①,审计失败随建行
// 回滚);PROTOCOL 分支经事后缝落账(宿主效果先行面,见 IdentityAction
// Auditor 标注)。
func (s *IdentityAdminService) handleCreateUser(w http.ResponseWriter, r *http.Request, actor SessionPrincipal) {
	var req createUserRequest
	intent, ok := decodeJSONCapture(w, r, "identity", &req, MaxIdentityAdminBodyBytes)
	if !ok {
		return
	}
	if !HostUserNameWithin(req.Name) {
		writeError(w, "setup", errs.E(errs.CodeSchemaInvalid,
			"identity: name must be 1-256 bytes without control characters", "field", "name"))
		return
	}
	if req.Type != "USER" && req.Type != "PROTOCOL" {
		writeError(w, "setup", errs.E(errs.CodeSchemaInvalid, "identity: type must be USER or PROTOCOL", "field", "type"))
		return
	}
	if req.Type == "PROTOCOL" && (req.Role != "" || s.protocol == nil) {
		writeError(w, "setup", errs.E(errs.CodeSchemaInvalid, "identity: PROTOCOL accounts do not have product roles or a configured protocol supply surface"))
		return
	}
	reservation, ok := reserveSensitiveMutation(w, r, s.reauth, actor, ReauthOpIdentityAccountCreate, req.Name, intent)
	if !ok {
		return
	}
	var p PrincipalView
	var err error
	if req.Type == "PROTOCOL" {
		if req.Role != "" || s.protocol == nil {
			writeError(w, "setup", errs.E(errs.CodeSchemaInvalid, "identity: PROTOCOL accounts do not have product roles or a configured protocol supply surface"))
			return
		}
		p, err = s.protocol.CreateProtocolAccount(r.Context(), req.Name)
	} else if req.Type == "USER" {
		p, err = s.surface.CreateUserAccount(r.Context(), actor.UID, req.Name, req.Role)
	}
	if err != nil {
		writeSensitiveMutationError(r.Context(), w, "setup", s.reauth, reservation, err)
		return
	}
	if !settleSensitiveSuccess(r.Context(), w, s.reauth, reservation) {
		return
	}
	if req.Type == "PROTOCOL" {
		s.audit.RecordIdentityAction(r.Context(), actor.UID, auditPrincipalCreate, p.UID, ActionResultOK,
			map[string]string{"source": p.Source, "type": p.Type, "role": req.Role})
	}
	writeJSON(w, http.StatusOK, p)
}

type setRoleRequest struct {
	Role string `json:"role"`
}

// handleSetRole serves POST /api/v1/identity/accounts/{uid}/role. 审计在域
// 内同事务发射(naslo-x1ir①):域面在同一写事务里读回旧角色、覆盖写并按
// 方向事实落 role.grant/role.revoke(naslo-w1n3 的方向判据域内化)——审计
// INSERT 失败整支回滚,不留没有账的角色变更。details 携带方向事实
// (role=新角色;previous_role=旧角色,首次授予省略)。
func (s *IdentityAdminService) handleSetRole(w http.ResponseWriter, r *http.Request, actor SessionPrincipal) {
	uid := strings.TrimSpace(r.PathValue("uid"))
	if uid == "" {
		writeError(w, "setup", errs.E(errs.CodeSchemaInvalid, "identity: uid is required"))
		return
	}
	var req setRoleRequest
	intent, ok := decodeJSONCapture(w, r, "identity", &req, MaxIdentityAdminBodyBytes)
	if !ok {
		return
	}
	reservation, ok := reserveSensitiveMutation(w, r, s.reauth, actor, ReauthOpIdentityAccountRole, uid, intent)
	if !ok {
		return
	}
	if _, err := s.surface.SetUserRole(r.Context(), actor.UID, uid, req.Role); err != nil {
		writeSensitiveMutationError(r.Context(), w, "setup", s.reauth, reservation, err)
		return
	}
	if !settleSensitiveSuccess(r.Context(), w, s.reauth, reservation) {
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

type setStateRequest struct {
	State string `json:"state"`
}

// handleSetState serves POST /api/v1/identity/accounts/{uid}/state. 产品面
// 词汇子集:只有 ACTIVE(启用)/DISABLED(停用);其它值 422,不透传给域。
// 审计:USER 分支由域同事务发射 principal.disable/enable(naslo-x1ir①);
// PROTOCOL 分支经事后缝落账——宿主效果先行(会话吊销/SMB 撤回已执行),
// 结果按三态如实结算,UNCERTAIN 不折 FAILED 并携带 typed reason
// (naslo-x1ir②)。
func (s *IdentityAdminService) handleSetState(w http.ResponseWriter, r *http.Request, actor SessionPrincipal) {
	uid := strings.TrimSpace(r.PathValue("uid"))
	if uid == "" {
		writeError(w, "setup", errs.E(errs.CodeSchemaInvalid, "identity: uid is required"))
		return
	}
	var req setStateRequest
	intent, ok := decodeJSONCapture(w, r, "identity", &req, MaxIdentityAdminBodyBytes)
	if !ok {
		return
	}
	if req.State != userStateActive && req.State != userStateDisabled {
		writeError(w, "setup", errs.E(errs.CodeSchemaInvalid,
			"identity: state must be ACTIVE or DISABLED", "field", "state"))
		return
	}
	reservation, ok := reserveSensitiveMutation(w, r, s.reauth, actor, ReauthOpIdentityAccountState, uid, intent)
	if !ok {
		return
	}
	if s.protocol != nil {
		accountType, err := s.protocol.AccountType(r.Context(), uid)
		if err != nil {
			writeSensitiveMutationError(r.Context(), w, "setup", s.reauth, reservation, err)
			return
		}
		if accountType == "PROTOCOL" {
			view, err := s.protocol.SetProtocolAccountState(r.Context(), uid, req.State)
			if err != nil {
				writeSensitiveMutationError(r.Context(), w, "setup", s.reauth, reservation, err)
				return
			}
			if !settleSensitiveEffect(r.Context(), w, s.reauth, reservation, view.Outcome) {
				return
			}
			action := auditPrincipalDisable
			if req.State == userStateActive {
				action = auditPrincipalEnable
			}
			result, reason := smbAuditOutcome(view.Outcome)
			details := map[string]string{"outcome": view.Outcome, "generation": strconv.FormatInt(view.Generation, 10)}
			if reason != "" {
				details["reason"] = reason
			}
			s.audit.RecordIdentityAction(r.Context(), actor.UID, action, uid, result, details)
			writeJSON(w, http.StatusOK, view)
			return
		}
	}
	if err := s.surface.SetUserState(r.Context(), actor.UID, uid, req.State); err != nil {
		writeSensitiveMutationError(r.Context(), w, "setup", s.reauth, reservation, err)
		return
	}
	if !settleSensitiveSuccess(r.Context(), w, s.reauth, reservation) {
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

type smbCredentialRequest struct {
	Password string `json:"password"`
}

func (s *IdentityAdminService) handleSupplySMBCredential(w http.ResponseWriter, r *http.Request, actor SessionPrincipal) {
	if s.protocol == nil {
		writeError(w, "setup", errs.E(errs.CodeInternal, "identity: SMB account supply is not configured"))
		return
	}
	uid := strings.TrimSpace(r.PathValue("uid"))
	if uid == "" {
		writeError(w, "setup", errs.E(errs.CodeSchemaInvalid, "identity: uid is required"))
		return
	}
	var req smbCredentialRequest
	intent, ok := decodeJSONCapture(w, r, "identity", &req, MaxIdentityAdminBodyBytes)
	if !ok {
		return
	}
	if !loginFieldWithin(req.Password, 1024) {
		writeError(w, "setup", errs.E(errs.CodeSchemaInvalid, "identity: SMB password must be non-empty, at most 1024 bytes and contain no control characters", "field", "password"))
		return
	}
	reservation, ok := reserveSensitiveMutation(w, r, s.reauth, actor, ReauthOpSMBCredentialSupply, uid, intent)
	if !ok {
		return
	}
	view, err := s.protocol.SupplySMBAccount(r.Context(), uid, req.Password)
	if err != nil {
		writeSensitiveMutationError(r.Context(), w, "setup", s.reauth, reservation, err)
		return
	}
	var action string
	operationUnidentified := false
	switch view.Operation {
	case "SUPPLY":
		action = auditCredentialSet
	case "RESET":
		action = auditCredentialReset
	default:
		// Never guess credential.reset when the host receipt did not identify
		// the operation. But the host effect (smbpasswd) has already happened,
		// so skipping the audit row would erase a side effect from the ledger
		// (naslo-jebw): the uncertain fact still lands as a neutral
		// credential.set row with operation_unidentified=true.
		view.Outcome = "UNCERTAIN"
		view.SupplyOutcome = "UNCERTAIN"
		if view.Detail != "" {
			view.Detail += "; "
		}
		view.Detail += "SMB supply receipt did not identify SUPPLY or RESET; audited as a neutral credential.set fact"
		action = auditCredentialSet
		operationUnidentified = true
	}
	result, reason := smbAuditOutcome(view.Outcome)
	details := map[string]string{"protocol": "SMB", "operation": view.Operation, "outcome": view.Outcome, "generation": strconv.FormatInt(view.Generation, 10)}
	if operationUnidentified {
		details["operation_unidentified"] = "true"
	}
	if reason != "" {
		details["reason"] = reason
	}
	s.audit.RecordIdentityAction(r.Context(), actor.UID, action, uid, result, details)
	if !settleSensitiveEffect(r.Context(), w, s.reauth, reservation, view.Outcome) {
		return
	}
	writeJSON(w, http.StatusOK, view)
}

func (s *IdentityAdminService) handleWithdrawSMBCredential(w http.ResponseWriter, r *http.Request, actor SessionPrincipal) {
	if s.protocol == nil {
		writeError(w, "setup", errs.E(errs.CodeInternal, "identity: SMB account withdrawal is not configured"))
		return
	}
	uid := strings.TrimSpace(r.PathValue("uid"))
	if uid == "" {
		writeError(w, "setup", errs.E(errs.CodeSchemaInvalid, "identity: uid is required"))
		return
	}
	reservation, ok := reserveSensitiveMutation(w, r, s.reauth, actor, ReauthOpSMBCredentialWithdraw, uid, []byte(`{}`))
	if !ok {
		return
	}
	view, err := s.protocol.WithdrawSMBAccount(r.Context(), uid)
	if err != nil {
		writeSensitiveMutationError(r.Context(), w, "setup", s.reauth, reservation, err)
		return
	}
	result, reason := smbAuditOutcome(view.Outcome)
	details := map[string]string{"protocol": "SMB", "outcome": view.Outcome, "generation": strconv.FormatInt(view.Generation, 10)}
	if reason != "" {
		details["reason"] = reason
	}
	s.audit.RecordIdentityAction(r.Context(), actor.UID, auditCredentialRemove, uid, result, details)
	if !settleSensitiveEffect(r.Context(), w, s.reauth, reservation, view.Outcome) {
		return
	}
	writeJSON(w, http.StatusOK, view)
}

type establishCredentialRequest struct {
	Password string `json:"password"`
}

// handleEstablishCredential serves POST /api/v1/identity/accounts/{uid}/
// credential. 口令形状边与登录面同款(loginFieldWithin,≤1024 字节无控制
// 字符);策略裁决(≥12 字符等)在域派生步。established=true 是首次建立
// (credential.set),false 是重置(credential.reset)——改密吊销旧会话由
// 域凭据面负责(epoch 提升 + 钩子),本面不重复。审计:credential.set/reset
// 由 auth store 在密封+凭据行自己的写事务内发射(naslo-x1ir①,审计失败
// 整支回滚);details 只落 credential_epoch 事实,口令材料永不入审计
// (audit 纪律)。
func (s *IdentityAdminService) handleEstablishCredential(w http.ResponseWriter, r *http.Request, actor SessionPrincipal) {
	uid := strings.TrimSpace(r.PathValue("uid"))
	if uid == "" {
		writeError(w, "setup", errs.E(errs.CodeSchemaInvalid, "identity: uid is required"))
		return
	}
	var req establishCredentialRequest
	intent, ok := decodeJSONCapture(w, r, "identity", &req, MaxIdentityAdminBodyBytes)
	if !ok {
		return
	}
	if !loginFieldWithin(req.Password, MaxLoginFieldBytes) {
		writeError(w, "setup", errs.E(errs.CodeSchemaInvalid,
			"identity: password must be 1-1024 bytes without control characters", "field", "password"))
		return
	}
	reservation, ok := reserveSensitiveMutation(w, r, s.reauth, actor, ReauthOpIdentityCredentialReset, uid, intent)
	if !ok {
		return
	}
	epoch, established, err := s.credentials.EstablishCredential(r.Context(), actor.UID, uid, req.Password)
	if err != nil {
		writeSensitiveMutationError(r.Context(), w, "setup", s.reauth, reservation, err)
		return
	}
	if !settleSensitiveSuccess(r.Context(), w, s.reauth, reservation) {
		return
	}
	writeJSON(w, http.StatusOK, CredentialView{UID: uid, CredentialEpoch: epoch, Established: established})
}

// handleDeletionPrecheck serves GET /api/v1/identity/accounts/{uid}/deletion.
// 删除预检(数据归属清单呈现面):域清点逐字透传,blockers nil 折成空数组
// (wire 形状稳定)。本动词零写入——归属清单是呈现,不是处置。
func (s *IdentityAdminService) handleDeletionPrecheck(w http.ResponseWriter, r *http.Request, _ SessionPrincipal) {
	uid := strings.TrimSpace(r.PathValue("uid"))
	if uid == "" {
		writeError(w, "setup", errs.E(errs.CodeSchemaInvalid, "identity: uid is required"))
		return
	}
	var holdings UserDeletionHoldingsView
	var err error
	if s.protocol != nil {
		var accountType string
		accountType, err = s.protocol.AccountType(r.Context(), uid)
		if err == nil && accountType == "PROTOCOL" {
			holdings, err = s.protocol.ProtocolDeletionHoldings(r.Context(), uid)
		} else if err == nil {
			holdings, err = s.surface.UserDeletionHoldings(r.Context(), uid)
		}
	} else {
		holdings, err = s.surface.UserDeletionHoldings(r.Context(), uid)
	}
	if err != nil {
		writeError(w, "setup", err)
		return
	}
	if holdings.Blockers == nil {
		holdings.Blockers = []string{}
	}
	writeJSON(w, http.StatusOK, holdings)
}

// deletion resolution modes are the domain's §C13 vocabulary; the api passes
// them through verbatim (词汇单点在域,词汇外的值由域 typed SCHEMA_INVALID
// 拒绝——本面不做第二份校验,透传即钉)。
type deleteUserRequest struct {
	Mode      string `json:"mode,omitempty"`
	TargetUID string `json:"targetUid,omitempty"`
}

// handleDeleteUser serves POST /api/v1/identity/accounts/{uid}/deletion.
// 「删除动作必须单独确认」(§4.3):删除是显式 POST 动词,携带 §C13 决议
// ({mode,targetUid?};省略 mode = 裸删除,遇归属面 409 带阻塞清单)。审计:
// USER 分支的 principal.delete 由域在处置腿+行删除自己的事务内发射
// (naslo-x1ir①,审计失败整支回滚),details 只落 mode/target_uid 事实;
// PROTOCOL 分支经事后缝落账(宿主效果先行面)。LINUX_LOCAL 主体的删除在
// 域内恒拒(§C14),修复路径随拒绝文案点名。
func (s *IdentityAdminService) handleDeleteUser(w http.ResponseWriter, r *http.Request, actor SessionPrincipal) {
	uid := strings.TrimSpace(r.PathValue("uid"))
	if uid == "" {
		writeError(w, "setup", errs.E(errs.CodeSchemaInvalid, "identity: uid is required"))
		return
	}
	var req deleteUserRequest
	intent, ok := decodeJSONCapture(w, r, "identity", &req, MaxIdentityAdminBodyBytes)
	if !ok {
		return
	}
	reservation, ok := reserveSensitiveMutation(w, r, s.reauth, actor, ReauthOpIdentityAccountDelete, uid, intent)
	if !ok {
		return
	}
	if s.protocol != nil {
		accountType, err := s.protocol.AccountType(r.Context(), uid)
		if err != nil {
			writeSensitiveMutationError(r.Context(), w, "setup", s.reauth, reservation, err)
			return
		}
		if accountType == "PROTOCOL" {
			if err := s.protocol.DeleteProtocolAccount(r.Context(), uid, req.Mode, req.TargetUID); err != nil {
				writeSensitiveMutationError(r.Context(), w, "setup", s.reauth, reservation, err)
				return
			}
			if !settleSensitiveSuccess(r.Context(), w, s.reauth, reservation) {
				return
			}
			details := map[string]string{"mode": req.Mode}
			if req.TargetUID != "" {
				details["target_uid"] = req.TargetUID
			}
			s.audit.RecordIdentityAction(r.Context(), actor.UID, auditPrincipalDelete, uid, ActionResultOK, details)
			w.WriteHeader(http.StatusNoContent)
			return
		}
	}
	if err := s.surface.DeleteUserAccount(r.Context(), actor.UID, uid, req.Mode, req.TargetUID); err != nil {
		writeSensitiveMutationError(r.Context(), w, "setup", s.reauth, reservation, err)
		return
	}
	if !settleSensitiveSuccess(r.Context(), w, s.reauth, reservation) {
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// handleInvalidateUser serves POST /api/v1/identity/accounts/{uid}/invalidation.
// §C14 外部身份标失效(LINUX_LOCAL 专属,域内写前重观察宿主账户):成功 =
// 主体置 TOMBSTONED,引用一行不清除;无请求体(形状上没有可携带的输入)。
// 审计:principal.invalidate 由域在 TOMBSTONED 写自己的事务内发射
// (naslo-x1ir①)。
func (s *IdentityAdminService) handleInvalidateUser(w http.ResponseWriter, r *http.Request, actor SessionPrincipal) {
	uid := strings.TrimSpace(r.PathValue("uid"))
	if uid == "" {
		writeError(w, "setup", errs.E(errs.CodeSchemaInvalid, "identity: uid is required"))
		return
	}
	reservation, ok := reserveSensitiveMutation(w, r, s.reauth, actor, ReauthOpIdentityAccountInvalidate, uid, []byte(`{}`))
	if !ok {
		return
	}
	p, err := s.surface.InvalidateUserIdentity(r.Context(), actor.UID, uid)
	if err != nil {
		writeSensitiveMutationError(r.Context(), w, "setup", s.reauth, reservation, err)
		return
	}
	if !settleSensitiveSuccess(r.Context(), w, s.reauth, reservation) {
		return
	}
	writeJSON(w, http.StatusOK, p)
}

// handleListGroups serves GET /api/v1/identity/groups.
func (s *IdentityAdminService) handleListGroups(w http.ResponseWriter, r *http.Request, _ SessionPrincipal) {
	groups, err := s.surface.ListGroups(r.Context())
	if err != nil {
		writeError(w, "setup", err)
		return
	}
	if groups == nil {
		groups = []GroupView{}
	}
	writeJSON(w, http.StatusOK, map[string][]GroupView{"groups": groups})
}

type createGroupRequest struct {
	Name string `json:"name"`
}

// handleCreateGroup serves POST /api/v1/identity/groups. 审计:principal.
// create 由域在建组自己的事务内发射(naslo-x1ir①,GROUP 事实)。建组是
// 本面的主体变更动词(§4.1 家族:用户创建/组成员变更都过一次性重新
// 认证),与 handleCreateAccount 同形走 reauth 步升(目标=组名自然键),
// naslo-utgzi①收口——本面不再有免步升的主体变更动词。
func (s *IdentityAdminService) handleCreateGroup(w http.ResponseWriter, r *http.Request, actor SessionPrincipal) {
	var req createGroupRequest
	intent, ok := decodeJSONCapture(w, r, "identity", &req, MaxIdentityAdminBodyBytes)
	if !ok {
		return
	}
	if !HostUserNameWithin(req.Name) {
		writeError(w, "setup", errs.E(errs.CodeSchemaInvalid,
			"identity: name must be 1-256 bytes without control characters", "field", "name"))
		return
	}
	reservation, ok := reserveSensitiveMutation(w, r, s.reauth, actor, ReauthOpIdentityGroupCreate, req.Name, intent)
	if !ok {
		return
	}
	g, err := s.surface.CreateGroup(r.Context(), actor.UID, req.Name)
	if err != nil {
		writeSensitiveMutationError(r.Context(), w, "setup", s.reauth, reservation, err)
		return
	}
	if !settleSensitiveSuccess(r.Context(), w, s.reauth, reservation) {
		return
	}
	writeJSON(w, http.StatusOK, g)
}

// handleListMembers serves GET /api/v1/identity/groups/{uid}/members.
func (s *IdentityAdminService) handleListMembers(w http.ResponseWriter, r *http.Request, _ SessionPrincipal) {
	uid := strings.TrimSpace(r.PathValue("uid"))
	if uid == "" {
		writeError(w, "setup", errs.E(errs.CodeSchemaInvalid, "identity: uid is required"))
		return
	}
	members, err := s.surface.GroupMembers(r.Context(), uid)
	if err != nil {
		writeError(w, "setup", err)
		return
	}
	if members == nil {
		members = []GroupMemberView{}
	}
	writeJSON(w, http.StatusOK, map[string][]GroupMemberView{"members": members})
}

type addMemberRequest struct {
	UID string `json:"uid"`
}

// handleAddMember serves POST /api/v1/identity/groups/{uid}/members.
func (s *IdentityAdminService) handleAddMember(w http.ResponseWriter, r *http.Request, actor SessionPrincipal) {
	groupUID := strings.TrimSpace(r.PathValue("uid"))
	if groupUID == "" {
		writeError(w, "setup", errs.E(errs.CodeSchemaInvalid, "identity: uid is required"))
		return
	}
	var req addMemberRequest
	intent, ok := decodeJSONCapture(w, r, "identity", &req, MaxIdentityAdminBodyBytes)
	if !ok {
		return
	}
	memberUID := strings.TrimSpace(req.UID)
	if memberUID == "" {
		writeError(w, "setup", errs.E(errs.CodeSchemaInvalid,
			"identity: member uid is required", "field", "uid"))
		return
	}
	reservation, ok := reserveSensitiveMutation(w, r, s.reauth, actor, ReauthOpGroupMemberAdd, groupUID, intent)
	if !ok {
		return
	}
	if err := s.surface.AddGroupMember(r.Context(), actor.UID, groupUID, memberUID); err != nil {
		writeSensitiveMutationError(r.Context(), w, "setup", s.reauth, reservation, err)
		return
	}
	if !settleSensitiveSuccess(r.Context(), w, s.reauth, reservation) {
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// handleRemoveMember serves DELETE /api/v1/identity/groups/{uid}/members/
// {memberUid}. 不存在的成员对是 NOT_FOUND(0 行不是成功)。审计:两个成员
// 动词由域在成员行自己的事务内发射 group.member_add/member_remove
// (naslo-x1ir①)。
func (s *IdentityAdminService) handleRemoveMember(w http.ResponseWriter, r *http.Request, actor SessionPrincipal) {
	groupUID := strings.TrimSpace(r.PathValue("uid"))
	memberUID := strings.TrimSpace(r.PathValue("memberUid"))
	if groupUID == "" || memberUID == "" {
		writeError(w, "setup", errs.E(errs.CodeSchemaInvalid, "identity: uid and memberUid are required"))
		return
	}
	intent, err := jsonx.CanonicalJSON(map[string]string{"memberUid": memberUID})
	if err != nil {
		writeError(w, "setup", errs.E(errs.CodeInternal, "identity: could not bind the group removal intent"))
		return
	}
	reservation, ok := reserveSensitiveMutation(w, r, s.reauth, actor, ReauthOpGroupMemberRemove, groupUID, intent)
	if !ok {
		return
	}
	if err := s.surface.RemoveGroupMember(r.Context(), actor.UID, groupUID, memberUID); err != nil {
		writeSensitiveMutationError(r.Context(), w, "setup", s.reauth, reservation, err)
		return
	}
	if !settleSensitiveSuccess(r.Context(), w, s.reauth, reservation) {
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
