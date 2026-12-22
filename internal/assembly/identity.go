package assembly

// identity.go — 身份侧装配事实(naslo-qko 收敛,cmd/nasd(已退役,naslo-mht4)/wiring.go 与
// cmd/nasd-e2e/harness.go 的成片复制在此同源):控制面落点词汇常量、
// bootstrap/会话/密码登录/passkey 各面的类型投影适配器、objectToken
// 签名密钥铸造。api 消费者面形状无 ctx 的方法一律挂 detached
// Background(naslo-avp 起域方法是 DB 触达读,本组合面所有无 ctx 消费
// 者面的适配器同此纪律,不逐个复注)。

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"time"

	"naslo/internal/api"
	"naslo/internal/domain/audit"
	"naslo/internal/domain/identity"
	"naslo/internal/domain/identity/auth"
	"naslo/internal/domain/identity/bootstrap"
	"naslo/internal/errs"
	"naslo/internal/jsonx"
	"naslo/internal/sqlite"
)

// 控制面资源在数据目录下的文件名——跨进程共享资产的路径语义单一事实
// 来源(naslo-qko 起:安装脚本/nas-recovery/nasd 与 nasd-e2e harness
// 必须落在同一路径,词汇只有这一份)。
const (
	// ControlDBFileName 是 SQLite 控制库(§1:SQLite 是唯一控制面数据库)。
	ControlDBFileName = "naslo.db"
	// StateDirName 是首装向导状态文件(api.SetupStateStore)所在子目录。
	StateDirName = "state"
	// ViewRootDirName 是 files 批服务的默认视根子目录(数据目录之下)。
	// 存储导入面落地前(§6.2 Files 只访问已导入空间)的既定落点;根集合
	// 随共享目录/导入域扩展时由该域取代,组合根届时只换装配不改域。
	ViewRootDirName = "data"
	// TokenKeyFileName 是 files 读面 objectToken 的 HMAC 签名密钥文件名
	// (数据目录之下,0600;首次装配铸造 48 个 crypto/rand 字节,重启
	// 复用——已签发 token 仍可验)。
	TokenKeyFileName = "token.key"
	// LoginLimiterFileName 是持久化登录限流器的快照文件名(数据目录
	// 之下;路径语义归装配,域对路径盲——auth.NewPersistentLoginLimiter
	// 的交接注释)。重启不洗白攻击者退避(login_limit.go Restart
	// behavior)。
	LoginLimiterFileName = "login_limits.json"
)

// BootstrapIssuerAdapter 实现 api.BootstrapIssuer:调 bootstrap.Service.
// Complete,把领域 Outcome 投影为 api.BootstrapOutcome(TargetAbsent →
// FIRST_INSTALL,TargetEstablished → ADOPT_EXISTED)。领域 typed 拒绝
// (UNAUTHORIZED/SCHEMA_INVALID/PRECONDITION_REQUIRED)逐字透传;
// SessionToken 只进 api 层的 Set-Cookie,适配器不经手它之外的任何呈现。
type BootstrapIssuerAdapter struct {
	Svc *bootstrap.Service
}

func (a BootstrapIssuerAdapter) Complete(ctx context.Context, token, password string) (api.BootstrapOutcome, error) {
	out, err := a.Svc.Complete(ctx, token, password)
	if err != nil {
		return api.BootstrapOutcome{}, err
	}
	path := api.BootstrapPathFirstInstall
	switch out.State {
	case bootstrap.TargetAbsent:
	case bootstrap.TargetEstablished:
		path = api.BootstrapPathAdoptExisting
	default:
		// Complete 成功只携带两个完成态;出现第三个是不变量破坏,
		// 不猜意图。
		return api.BootstrapOutcome{}, errs.E(errs.CodeInternal,
			fmt.Sprintf("naslo: bootstrap service returned non-completing state %q", out.State))
	}
	return api.BootstrapOutcome{
		Path:         path,
		UID:          out.UID,
		Name:         out.Name,
		SessionToken: out.SessionToken,
	}, nil
}

// SessionResolverAdapter 实现 api.SessionResolver:auth.SessionStore.
// Resolve 的会话经 authority(同一个 *auth.Store)回读主体显示名。
// naslo-avp 起回读是 DB 触达读:未命中仍是装配破坏的不变量(typed
// INTERNAL,绝不返回半个 principal);读错误上抛(证据通道失效必须
// typed 拒绝,不折成「主体不存在」)。
type SessionResolverAdapter struct {
	Sessions *auth.SessionStore
	Creds    *auth.Store
}

func (a SessionResolverAdapter) ResolveSession(rawToken string, now time.Time) (api.SessionPrincipal, error) {
	sess, err := a.Sessions.Resolve(context.Background(), rawToken, now)
	if err != nil {
		return api.SessionPrincipal{}, err
	}
	p, ok, err := a.Creds.LookupUID(context.Background(), sess.PrincipalUID)
	if err != nil {
		return api.SessionPrincipal{}, err
	}
	if !ok {
		return api.SessionPrincipal{}, errs.E(errs.CodeInternal,
			fmt.Sprintf("naslo: session principal %s is not resolvable", sess.PrincipalUID))
	}
	return api.SessionPrincipal{UID: p.UID, Name: p.Name}, nil
}

// SessionRevokerAdapter 实现 api.SessionRevoker:直转 auth.SessionStore.
// Revoke(持久化与 OnRevoke 通知——SSE 拆流——都在域内收口)。
type SessionRevokerAdapter struct {
	Sessions *auth.SessionStore
}

func (a SessionRevokerAdapter) RevokeSession(rawToken string) (bool, error) {
	return a.Sessions.Revoke(context.Background(), rawToken)
}

// AdminProvisioner 实现 bootstrap.AdminProvisioner:把首装 admin(uid 由
// auth 文件 store 铸造)镜像进控制平面——principals 行(LOCAL/USER)+
// ADMIN 产品角色。EnsureAdmin 幂等:行已存在 → 只补角色;并发认领下
// CreatePrincipalWithUID 报 ALREADY_EXISTS → 承认对方已建行、同样补角色。
// 两次 Mutate 之间进程崩溃留下的"有行无角色"由同 uid 重试收敛(首装期
// 只有这一条写路径,重试就是补偿)。
type AdminProvisioner struct {
	DB *sqlite.DB
}

func (p *AdminProvisioner) EnsureAdmin(ctx context.Context, uid, name string) error {
	if uid == "" {
		return errs.E(errs.CodeInternal, "naslo: admin provisioning requires a uid")
	}
	_, err := identity.GetPrincipal(ctx, p.DB, uid)
	switch {
	case err == nil:
		// 幂等重试:行已在,补角色即可。
	case errs.Is(err, errs.CodeNotFound):
		if _, err := identity.CreatePrincipalWithUID(ctx, p.DB, uid, identity.PrincipalSpec{
			Source: identity.SourceLocal,
			Type:   identity.TypeUser,
			Name:   name,
		}); err != nil && !errs.Is(err, errs.CodeAlreadyExists) {
			return err
		}
	default:
		return err
	}
	_, err = identity.SetPrincipalRole(ctx, p.DB, uid, identity.RoleAdmin)
	return err
}

// PasswordAuthenticatorAdapter 实现 api.PasswordAuthenticator:一次域
// AuthenticatePassword 的三返投影为单一答案。ok=false 覆盖未知登录名/
// 无本地凭据/生命周期拒绝/错密码——等成本反枚举在域,本适配器零改字。
type PasswordAuthenticatorAdapter struct {
	Store *auth.Store
}

func (a PasswordAuthenticatorAdapter) AuthenticatePassword(loginName, password string) (api.LoginCredentials, bool) {
	p, epoch, ok := a.Store.AuthenticatePassword(context.Background(), loginName, password)
	if !ok {
		return api.LoginCredentials{}, false
	}
	return api.LoginCredentials{UID: p.UID, Name: p.Name, CredentialEpoch: epoch}, true
}

// SessionIssuerAdapter 实现 api.LoginSessionIssuer:域 SessionStore.Issue
// 的三返收窄为单返(raw token 之外的本面不消费;typed 错误逐字透传)。
type SessionIssuerAdapter struct {
	Sessions *auth.SessionStore
}

func (a SessionIssuerAdapter) IssueSession(principalUID string, credentialEpoch int64, now time.Time) (string, error) {
	raw, _, err := a.Sessions.Issue(context.Background(), principalUID, credentialEpoch, now)
	return raw, err
}

// LoginLimiterAdapter 实现 api.LoginRateLimiter:key 构造(loginName+"\0"+
// peerIP)是域安全细节,适配器经 auth.LoginKey 闭合(auth_test.go
// testLimiterAdapter 交接样板的生产版);api 面只见 (loginName, peerIP),
// 永不 X-Forwarded-For。LoginFailuresInWindow 实现 api.LoginFailureCounter
// (naslo-hm4.2 可选接口升级,NewLoginService 构造期对 Limiter 断言):
// 限流键滚动窗内失败计数的只读视图,是「异常登录」告警的事实判据;
// 计数器缺席时告警面静默关闭(宁缺不噪)——harness 未装配 Alerts 挂
// sink,多出的方法对它行为中性。
type LoginLimiterAdapter struct {
	Limiter *auth.LoginLimiter
}

func (a LoginLimiterAdapter) LoginRetryAfter(loginName, peerIP string, now time.Time) time.Duration {
	return a.Limiter.RetryAfter(auth.LoginKey(loginName, peerIP), now)
}

func (a LoginLimiterAdapter) LoginRecordFailure(loginName, peerIP string, now time.Time) {
	a.Limiter.RecordFailure(auth.LoginKey(loginName, peerIP), now)
}

func (a LoginLimiterAdapter) LoginRecordSuccess(loginName, peerIP string) {
	a.Limiter.RecordSuccess(auth.LoginKey(loginName, peerIP))
}

func (a LoginLimiterAdapter) LoginFailuresInWindow(loginName, peerIP string, now time.Time) int {
	return a.Limiter.FailuresInWindow(auth.LoginKey(loginName, peerIP), now)
}

// LoginClearIPKeys 实现 api.LoginLimitClearer(naslo-uig20):纯 IP 限流键
// 的管理员清账动词,域 ClearIPKeys 的逐字透传(删全部纯 IP 键,(name,peer)
// 键不动),返回删除条数观察值。
func (a LoginLimiterAdapter) LoginClearIPKeys() int {
	return a.Limiter.ClearIPKeys()
}

// PasskeyManagerAdapter / PasskeyLoginAdapter 把域 auth.PasskeyFace 收窄
// 成 api.PasskeyCredentialManager / api.PasskeyLoginVerifier(naslo-bnw,
// internal/api/passkey.go 文件头「装配交接」的闭合):typed 拒绝逐字透传,
// options JSON 逐字透传(域是库 wire 的唯一解释者)。ListPasskeys 的
// DTO 投影在此完成(域 PasskeyInfo → api.PasskeyDevice,时间戳
// jsonx 定宽 UTC;lastUsedAt 零值 → 空串 = 从未用)。
type PasskeyManagerAdapter struct {
	Face *auth.PasskeyFace
}

func (a PasskeyManagerAdapter) BeginPasskeyRegistration(uid string, now time.Time) (json.RawMessage, error) {
	return a.Face.BeginPasskeyRegistration(context.Background(), uid, now)
}

func (a PasskeyManagerAdapter) FinishPasskeyRegistration(uid, label string, response []byte, now time.Time) (string, int64, error) {
	return a.Face.FinishPasskeyRegistration(context.Background(), uid, label, response, now)
}

func (a PasskeyManagerAdapter) RemovePasskey(uid, credentialID string, now time.Time) (int64, error) {
	return a.Face.RemovePasskey(context.Background(), uid, credentialID, now)
}

func (a PasskeyManagerAdapter) ListPasskeys(uid string) ([]api.PasskeyDevice, error) {
	infos, err := a.Face.ListPasskeys(context.Background(), uid)
	if err != nil {
		return nil, err
	}
	out := make([]api.PasskeyDevice, 0, len(infos))
	for _, in := range infos {
		lastUsed := ""
		if !in.LastUsedAt.IsZero() {
			lastUsed = jsonx.FormatTime(in.LastUsedAt)
		}
		out = append(out, api.PasskeyDevice{
			ID: in.ID, Label: in.Label, AAGUID: in.AAGUID,
			Transports:     append([]string(nil), in.Transports...),
			BackupEligible: in.BackupEligible, BackupState: in.BackupState,
			SignCount: in.SignCount,
			CreatedAt: jsonx.FormatTime(in.CreatedAt), LastUsedAt: lastUsed,
		})
	}
	return out, nil
}

type PasskeyLoginAdapter struct {
	Face *auth.PasskeyFace
}

func (a PasskeyLoginAdapter) BeginPasskeyLogin(now time.Time) (json.RawMessage, error) {
	return a.Face.BeginPasskeyLogin(context.Background(), now)
}

func (a PasskeyLoginAdapter) FinishPasskeyLogin(response []byte, now time.Time) (api.PasskeyCredentials, bool, error) {
	creds, ok, err := a.Face.FinishPasskeyLogin(context.Background(), response, now)
	return api.PasskeyCredentials{UID: creds.UID, Name: creds.Name, CredentialEpoch: creds.CredentialEpoch}, ok, err
}

// ExternalIdentityAdapter 实现 api.ExternalIdentitySurface(naslo-hm4.4):
// 本地用户发现/导入三动词的域调用点投影——观察/建议/导入三动词同走
// source() 收敛(naslo-3o0i:建议/导入曾直传裸 Source,生产装配
// {DB: db} 的缺席 Source 在域内 nil 解引用,panic 杀连接),建议走域
// ExternalUserImportSuggestions、导入走域 ImportExternalUser。域 typed
// 拒绝逐字透传;DTO 投影逐字段(域 HostUser → api.HostUserView 等),
// class 词汇原样不改写。导入是显式动词:本适配器没有任何自动导入调用
// 点,发现 ≠ 导入(api 面的 POST 导入端点是唯一入口)。
type ExternalIdentityAdapter struct {
	DB     *sqlite.DB
	Source identity.HostUserSource
}

// source 收敛:Source 缺席即生产观察源(读 /etc/passwd)——缺席不是
// 换语义,是同一权威文件的默认落点;测试经 Source 注入罐头。
func (a ExternalIdentityAdapter) source() identity.HostUserSource {
	if a.Source != nil {
		return a.Source
	}
	return identity.PasswdFileSource{}
}

func (a ExternalIdentityAdapter) ObserveHostUsers(ctx context.Context) ([]api.HostUserView, error) {
	users, err := a.source().ObserveHostUsers(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]api.HostUserView, 0, len(users))
	for _, u := range users {
		out = append(out, hostUserView(u))
	}
	return out, nil
}

func (a ExternalIdentityAdapter) ExternalUserImportSuggestions(ctx context.Context) ([]api.ImportSuggestionView, error) {
	suggestions, err := identity.ExternalUserImportSuggestions(ctx, a.DB, a.source())
	if err != nil {
		return nil, err
	}
	out := make([]api.ImportSuggestionView, 0, len(suggestions))
	for _, s := range suggestions {
		out = append(out, api.ImportSuggestionView{
			Name:         s.User.Name,
			UID:          s.User.UID,
			GID:          s.User.GID,
			Home:         s.User.Home,
			Shell:        s.User.Shell,
			Class:        s.User.Class,
			Imported:     s.Imported,
			PrincipalUID: s.PrincipalUID,
		})
	}
	return out, nil
}

func (a ExternalIdentityAdapter) ImportExternalUser(ctx context.Context, name, role string) (api.ImportedPrincipalView, error) {
	p, err := identity.ImportExternalUser(ctx, a.DB, a.source(), name, role)
	if err != nil {
		return api.ImportedPrincipalView{}, err
	}
	return ImportedPrincipalViewOf(p), nil
}

// ImportedPrincipalViewOf projects a domain Principal onto the import
// verb's wire shape(逐字段;时间戳 jsonx 定宽 UTC)。导出供 api 钉测
// 与未来消费方共用同一投影,不复制字段清单。
func ImportedPrincipalViewOf(p identity.Principal) api.ImportedPrincipalView {
	return api.ImportedPrincipalView{
		UID:       p.UID,
		Source:    p.Source,
		Type:      p.Type,
		Name:      p.Name,
		State:     p.State,
		CreatedAt: jsonx.FormatTime(p.CreatedAt),
	}
}

func hostUserView(u identity.HostUser) api.HostUserView {
	return api.HostUserView{
		Name: u.Name, UID: u.UID, GID: u.GID,
		Home: u.Home, Shell: u.Shell, Class: u.Class,
	}
}

// identityAuditEmitter 是 identity 域审计发射缝(AuditEmitter)的生产实现
// (naslo-x1ir①,files/content 两域的 domainAuditEmitter 同款适配):逐字段
// 投影成 audit.Event 后调用 audit.AppendTx——同事务形状、词汇校验与 typed
// 拒绝全部保留在 audit 域,拒绝即回滚调用方的业务写。装配层闭合使
// cmd/nasd 装配面零改动:UserAdminAdapter.Emit 缺席时 emitter() 收敛到本
// 实现(ExternalIdentityAdapter.source 同款缺省纪律)。
type identityAuditEmitter struct{}

var _ identity.AuditEmitter = identityAuditEmitter{}

// AppendIdentityAuditTx 投影 identity 域的管理审计事实到 audit.Event,在
// 调用方事务内落行。
func (identityAuditEmitter) AppendIdentityAuditTx(ctx context.Context, tx *sql.Tx, ev identity.IdentityAuditEvent) error {
	return audit.AppendTx(ctx, tx, audit.Event{
		Source: audit.Source(ev.Source), ActorID: ev.ActorID,
		Action: audit.Action(ev.Action), Target: ev.Target,
		Result: audit.Result(ev.Result), Details: ev.Details,
	})
}

// UserAdminAdapter 实现 api.IdentityAdminSurface(naslo-hm4.6;删除/失效
// 三动词 naslo-zgx.1):用户/组管理动词的域调用点投影——列表走
// identity.ListUserAccounts,创建/角色/状态/删除/失效/组动词走 *Audited
// 变体(naslo-x1ir①):审计行骑业务写自己的事务,审计 INSERT 失败整支
// 回滚——不留没有账的管理写(§12)。actor 由 api 会话门透传(AuditCaller
// source=API);域 typed 拒绝逐字透传;DTO 投影逐字段(时间戳 jsonx 定宽
// UTC)。来源/角色/状态原样透传不改写(§C6:来源如实呈现;词汇单点在域)。
type UserAdminAdapter struct {
	DB     *sqlite.DB
	Source identity.HostUserSource // nil = 生产观察源(读 /etc/passwd)
	Emit   identity.AuditEmitter   // nil = 生产发射缝(identityAuditEmitter)
}

// source 收敛:Source 缺席即生产观察源(ExternalIdentityAdapter 同款——
// 缺席不是换语义,是同一权威文件的默认落点)。
func (a UserAdminAdapter) source() identity.HostUserSource {
	if a.Source != nil {
		return a.Source
	}
	return identity.PasswdFileSource{}
}

// emitter 收敛:Emit 缺席即生产发射缝(投影 audit.AppendTx)。测试注入
// 罐头发射器;生产装配零注入即全缝在位。
func (a UserAdminAdapter) emitter() identity.AuditEmitter {
	if a.Emit != nil {
		return a.Emit
	}
	return identityAuditEmitter{}
}

// auditCaller 把会话主体装进域的发射上下文(来源恒 API:管理面全部骑
// /api/v1;词汇单点在 audit 域)。
func (a UserAdminAdapter) auditCaller(actorUID string) identity.AuditCaller {
	return identity.AuditCaller{Source: string(audit.SourceAPI), ActorID: actorUID}
}

func (a UserAdminAdapter) ListUserAccounts(ctx context.Context, includeApps bool) ([]api.UserAccountView, error) {
	accounts, err := identity.ListUserAccounts(ctx, a.DB, includeApps)
	if err != nil {
		return nil, err
	}
	out := make([]api.UserAccountView, 0, len(accounts))
	for _, acc := range accounts {
		out = append(out, api.UserAccountView{
			UID:       acc.UID,
			Source:    acc.Source,
			Type:      acc.Type,
			Name:      acc.Name,
			State:     acc.State,
			Role:      acc.Role,
			CreatedAt: jsonx.FormatTime(acc.CreatedAt),
		})
	}
	return out, nil
}

func (a UserAdminAdapter) CreateUserAccount(ctx context.Context, actorUID, name, role string) (api.PrincipalView, error) {
	p, err := identity.CreateUserAudited(ctx, a.DB, identity.UserCreateSpec{Name: name, Role: role}, a.auditCaller(actorUID), a.emitter())
	if err != nil {
		return api.PrincipalView{}, err
	}
	return ImportedPrincipalViewOf(p), nil
}

func (a UserAdminAdapter) SetUserRole(ctx context.Context, actorUID, uid, role string) (string, error) {
	// 旧角色逐字透传(域在同一写事务内回带,审计行按同事务内的方向事实
	// 发射,naslo-w1n3/x1ir①):装配不解释方向。
	return identity.SetPrincipalRoleAudited(ctx, a.DB, uid, role, a.auditCaller(actorUID), a.emitter())
}

func (a UserAdminAdapter) SetUserState(ctx context.Context, actorUID, uid, state string) error {
	return identity.SetUserStateAudited(ctx, a.DB, uid, state, a.auditCaller(actorUID), a.emitter())
}

func (a UserAdminAdapter) UserDeletionHoldings(ctx context.Context, uid string) (api.UserDeletionHoldingsView, error) {
	h, err := identity.GetUserDeletionHoldings(ctx, a.DB, uid)
	if err != nil {
		return api.UserDeletionHoldingsView{}, err
	}
	return api.UserDeletionHoldingsView{
		UID:                h.UID,
		Blockers:           h.Blockers,
		RequiresResolution: h.RequiresResolution,
	}, nil
}

func (a UserAdminAdapter) DeleteUserAccount(ctx context.Context, actorUID, uid, mode, targetUID string) error {
	_, err := identity.DeleteUserAudited(ctx, a.DB, uid, identity.UserDeleteResolution{
		Mode:      mode,
		TargetUID: targetUID,
	}, a.auditCaller(actorUID), a.emitter())
	return err
}

func (a UserAdminAdapter) InvalidateUserIdentity(ctx context.Context, actorUID, uid string) (api.PrincipalView, error) {
	p, err := identity.InvalidateExternalUserAudited(ctx, a.DB, a.source(), uid, a.auditCaller(actorUID), a.emitter())
	if err != nil {
		return api.PrincipalView{}, err
	}
	return ImportedPrincipalViewOf(p), nil
}

func (a UserAdminAdapter) ListGroups(ctx context.Context) ([]api.GroupView, error) {
	groups, err := identity.ListGroups(ctx, a.DB)
	if err != nil {
		return nil, err
	}
	out := make([]api.GroupView, 0, len(groups))
	for _, g := range groups {
		out = append(out, groupView(g))
	}
	return out, nil
}

func (a UserAdminAdapter) CreateGroup(ctx context.Context, actorUID, name string) (api.GroupView, error) {
	g, err := identity.CreateGroupAudited(ctx, a.DB, name, a.auditCaller(actorUID), a.emitter())
	if err != nil {
		return api.GroupView{}, err
	}
	return groupView(g), nil
}

func (a UserAdminAdapter) GroupMembers(ctx context.Context, groupUID string) ([]api.GroupMemberView, error) {
	members, err := identity.GroupMembers(ctx, a.DB, groupUID)
	if err != nil {
		return nil, err
	}
	out := make([]api.GroupMemberView, 0, len(members))
	for _, m := range members {
		out = append(out, api.GroupMemberView{UID: m.UID, Name: m.Name, State: m.State})
	}
	return out, nil
}

func (a UserAdminAdapter) AddGroupMember(ctx context.Context, actorUID, groupUID, memberUID string) error {
	return identity.AddGroupMemberAudited(ctx, a.DB, groupUID, memberUID, a.auditCaller(actorUID), a.emitter())
}

func (a UserAdminAdapter) RemoveGroupMember(ctx context.Context, actorUID, groupUID, memberUID string) error {
	return identity.RemoveGroupMemberAudited(ctx, a.DB, groupUID, memberUID, a.auditCaller(actorUID), a.emitter())
}

func groupView(p identity.Principal) api.GroupView {
	return api.GroupView{
		UID: p.UID, Name: p.Name, State: p.State,
		CreatedAt: jsonx.FormatTime(p.CreatedAt),
	}
}

// CredentialAdminAdapter 实现 api.CredentialAdminSurface(naslo-hm4.6):
// 管理员建立/重置用户本地口令与凭据在场的只读判定。建立走 D-12 两步——
// auth.DeriveCredential(Argon2id,纯 CPU,任何写事务之外)先付昂贵半边,
// auth.Store.EstablishDerivedCredentialAudited 落密封材料 + 世代提升 +
// 同事务审计行 + 会话吊销
// 钩子;established 区分首次建立与重置(api 面按它写 credential.set/
// credential.reset 两类审计)。在场判定 = 凭据世代 > 0(无凭据行即 0,
// 「导入身份不能密码登录」由结构如实呈现);读失败 typed 上抛,fail-closed。
type CredentialAdminAdapter struct {
	Store *auth.Store
	Now   func() time.Time // nil = time.Now
}

func (a CredentialAdminAdapter) nowFunc() time.Time {
	if a.Now != nil {
		return a.Now()
	}
	return time.Now()
}

func (a CredentialAdminAdapter) EstablishCredential(ctx context.Context, actorUID, uid, password string) (int64, bool, error) {
	cred, err := auth.DeriveCredential(password)
	if err != nil {
		return 0, false, err
	}
	// 管理员面走同事务审计变体(naslo-x1ir①):credential.set/reset 审计行
	// 骑密封+凭据行自己的 Mutate,审计失败整支回滚;actor=管理员、
	// target=被重置主体。
	return a.Store.EstablishDerivedCredentialAudited(ctx, uid, cred, a.nowFunc(), actorUID)
}

func (a CredentialAdminAdapter) CredentialEstablished(ctx context.Context, uid string) (bool, error) {
	epoch, err := a.Store.CredentialEpoch(ctx, uid)
	if err != nil {
		return false, err
	}
	return epoch > 0, nil
}

// AccountPasswordAdapter 实现 api.AccountCredentialRotator(naslo-vurw,
// §6.1 自助改密写半):D-12 两步与 CredentialAdminAdapter 同形——
// auth.DeriveCredential(策略校验 + Argon2id,纯 CPU,任何写事务之外)
// 先付昂贵半边,auth.Store.RotateOwnPasswordAudited 落密封材料 + epoch
// 提升 + credential.set 自助审计行(actor=target=本人)+ 会话吊销钩子。
// 新口令策略拒绝(弱口令 SCHEMA_INVALID)由 DeriveCredential 原样上抛,
// 不复制第二份策略。now 由调用方(api 面注入钟)传递——凭据行 updated_at
// 的回读核对要求与调用方同一时刻。
type AccountPasswordAdapter struct {
	Store *auth.Store
}

func (a AccountPasswordAdapter) RotateOwnPassword(ctx context.Context, uid, newPassword string, now time.Time) (int64, error) {
	cred, err := auth.DeriveCredential(newPassword)
	if err != nil {
		return 0, err
	}
	return a.Store.RotateOwnPasswordAudited(ctx, uid, cred, now)
}

// IdentityAuditAdapter 实现 api.IdentityActionAuditor(naslo-hm4.6):SMB/
// protocol 宿主效果先行动作的事后审计落账(naslo-x1ir②按票面标注:这些
// 动作的效果先于审计发生——smbpasswd 已执行——§12「审计失败不能回滚已经
// 发生的宿主效果」,事后审计写失败不回滚业务、不伪装成效果失败,loudly
// 记日志,按真实观察结算)。结果收三态(OK/FAILED/UNCERTAIN,api 面词汇),
// UNCERTAIN 如实落库不折 FAILED(§12:只有副作用已进入执行而效果无法证明
// 时才记 UNCERTAIN);词汇外的结果词是调用面/词汇漂移,typed 拒绝进日志,
// 绝不落行。纯 DB 管理动词不经本适配器——它们的审计行在域内同事务发射
// (audit_tx.go)。动作词汇经 audit.AppendTx 白名单回底:词汇外的 action
// 是调用面/词汇漂移,typed 拒绝进日志,绝不落白名单外行。
type IdentityAuditAdapter struct {
	DB *sqlite.DB
}

func (a IdentityAuditAdapter) RecordIdentityAction(ctx context.Context, actorUID, action, target string, result api.IdentityActionResult, details map[string]string) {
	var auditResult audit.Result
	switch result {
	case api.ActionResultOK:
		auditResult = audit.ResultOK
	case api.ActionResultFailed:
		auditResult = audit.ResultFailed
	case api.ActionResultUncertain:
		auditResult = audit.ResultUncertain
	default:
		log.Printf("naslo: identity action audit refused an out-of-vocabulary result %q (actor=%s action=%s target=%s): typed INTERNAL, nothing written",
			string(result), actorUID, action, target)
		return
	}
	err := a.DB.Mutate(ctx, func(tx *sql.Tx) error {
		return audit.AppendTx(ctx, tx, audit.Event{
			Source:  audit.SourceAPI,
			ActorID: actorUID,
			Action:  audit.Action(action),
			Target:  target,
			Result:  auditResult,
			Details: details,
		})
	})
	if err != nil {
		log.Printf("naslo: identity action audit write failed (actor=%s action=%s target=%s): %v",
			actorUID, action, target, err)
	}
}

// EnsureTokenKeyFile 保证 0600 的 objectToken 签名密钥文件存在(48 个
// crypto/rand 字节);已存在则复用(重启后已签发 token 仍可验)。api 层的
// loadTokenKey 是 fail-closed 权威:模式不符拒绝启动,这里只管创建。
// 写入语义(O_EXCL + fsync + 并发创建宽容)以原 e2e 形态为准(naslo-qko
// 统一):Stat 与写入之间的并发创建者胜出、双方复用同一钥;fsync 保证
// 首铸不因掉电丢失而作废全部已签发 token。
func EnsureTokenKeyFile(path string) error {
	if _, err := os.Stat(path); err == nil {
		return nil
	}
	key := make([]byte, 48)
	if _, err := rand.Read(key); err != nil {
		return fmt.Errorf("naslo: generate token key: %w", err)
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		if errors.Is(err, os.ErrExist) {
			return nil // 并发创建:对方已写,复用即可
		}
		return fmt.Errorf("naslo: create token key: %w", err)
	}
	if _, err := f.Write(key); err != nil {
		_ = f.Close()
		return fmt.Errorf("naslo: write token key: %w", err)
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		return fmt.Errorf("naslo: sync token key: %w", err)
	}
	return f.Close()
}
