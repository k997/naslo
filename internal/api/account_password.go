package api

// account_password.go — 当前主体的口令自助修改面(naslo-vurw;
// architecture.md §6.1「用户可修改自己的密码」)。会话/偏好/TOTP/passkey
// 自助端点均在,唯口令自助此前缺席——唯一口令端点是 admin 门的
// POST /api/v1/identity/accounts/{uid}/credential;口令泄露场景下受害者
// 的唯一自救手段不在自己手里。本面补上它:
//
//	POST /api/v1/account/password {"currentPassword","newPassword"}
//
// 形状纪律(account_sessions/account_prefs/reauth 同族自助面):
//   - 会话门(非 admin 面):身份恒取会话主体,transport 不收声明身份
//     (请求体无 principal 字段,unknown-field 拒绝);PUT/POST 属 unsafe,
//     CSRF 由装配层 CSRFMiddleware 把守。
//   - 顺序裁决(auth.go 登录面/reauth.go handleIssue 同款):
//     (1) 严格解码 + body 预算 —— 传输形状;
//     (2) 两口令字段的 schema 边(loginFieldWithin,≤1024 字节无控制
//         字符,逐字对钉域 MaxPasswordBytes)—— 422,不消耗限速次数、
//         不进 KDF(避免长度 oracle,auth.go 裁决 (2));
//     (3) 限流门 —— 复用登录限流键形状((loginName, peerIP),永不
//         X-Forwarded-For):退避未到期 503 SERVER_BUSY 携带
//         retryAfterSeconds,不跑口令工作、不记失败(auth.go 裁决 (3));
//     (4) 当前口令验证(PasswordAuthenticator → 域 AuthenticatePassword,
//         等成本 decoy 反枚举在域)—— 不匹配/解析到别的主体:记限流
//         失败账 + 与登录面同形的固定 401 信封(无 details、不回显
//         主体);reauth.go handleIssue 同款(含 creds.UID != actor 的
//         折叠);
//     (5) 写半(RotateCredential → 装配适配器 DeriveCredential→
//         Store.RotateOwnPasswordAudited):新口令策略(≥12 字符等)与
//         Argon2 派生全在域内既有函数,写事务外完成(D-12 纪律 3);
//         epoch 提升 + 会话全灭 + credential.set 审计行(同事务)由域
//         收口。弱新密 typed 422 透传——此时当前口令已证明,不动限流账
//         (成功清账只在改密完整成功后,reauth 同款)。
//   - 会话代次语义:改密即该主体全部会话灭(含当前会话,admin 重置/
//     TOTP 绑定同语义)——响应照常送达,ReloginRequired=true 引导以
//     新口令重新登录;下一请求 401 由会话门接管。
//   - TOTP step-up 不在本面:当前口令验证即新鲜凭据证明(reauth 的
//     口令腿同款);是否纳入 reauth 词汇与 passkey/TOTP step-up 票
//     (naslo-zhop)同批裁决,本票不扩大。

import (
	"context"
	"math"
	"net/http"
	"strconv"
	"time"

	"naslo/internal/errs"
)

// AccountPasswordPath 是自助改密端点路径(装配挂载点)。
const AccountPasswordPath = "/api/v1/account/password"

// MaxAccountPasswordBodyBytes 是改密请求体预算(两个 ≤1024 字节字段 +
// JSON 外壳;与 account_prefs 同档)。
const MaxAccountPasswordBodyBytes = 4 << 10

// AccountCredentialRotator 是写半的消费者侧视图(装配适配器:
// auth.DeriveCredential 在任何写事务之外完成,D-12,然后域
// Store.RotateOwnPasswordAudited 落密封材料 + epoch 提升 + credential.set
// 审计行 + 会话吊销钩子)。typed 拒绝逐字透传:弱新密 SCHEMA_INVALID、
// 主体门 NOT_FOUND/PERMISSION_DENIED、无凭据行 UNAUTHORIZED。
type AccountCredentialRotator interface {
	RotateOwnPassword(ctx context.Context, uid, newPassword string, now time.Time) (epoch int64, err error)
}

// AccountPasswordDeps 是装配注入面(构造期 fail-closed:没有验证面、
// 写半、会话门或限流账本的改密面不是可部署能力——工程纪律 7,无限流的
// 口令面 = 在线爆破面)。
type AccountPasswordDeps struct {
	Passwords PasswordAuthenticator
	Rotate    AccountCredentialRotator
	Sessions  SessionResolver
	Limiter   LoginRateLimiter
	Now       func() time.Time // nil → time.Now
}

// AccountPasswordService 服务 POST /api/v1/account/password。
type AccountPasswordService struct {
	passwords PasswordAuthenticator
	rotate    AccountCredentialRotator
	sessions  SessionResolver
	limiter   LoginRateLimiter
	now       func() time.Time
}

// NewAccountPasswordService 接线自助改密面;四依赖缺一即拒组装。
func NewAccountPasswordService(deps AccountPasswordDeps) (*AccountPasswordService, error) {
	switch {
	case deps.Passwords == nil:
		return nil, errs.E(errs.CodeInternal, "api: account password requires a password authenticator")
	case deps.Rotate == nil:
		return nil, errs.E(errs.CodeInternal, "api: account password requires a credential rotator")
	case deps.Sessions == nil:
		return nil, errs.E(errs.CodeInternal, "api: account password requires a session resolver")
	case deps.Limiter == nil:
		return nil, errs.E(errs.CodeInternal, "api: account password requires a rate limiter (an unthrottled password surface is not deployable)")
	}
	now := deps.Now
	if now == nil {
		now = time.Now
	}
	return &AccountPasswordService{
		passwords: deps.Passwords,
		rotate:    deps.Rotate,
		sessions:  deps.Sessions,
		limiter:   deps.Limiter,
		now:       now,
	}, nil
}

// Handler 构建本面路由;方法+路径模式让未注册方法一律 405。
func (s *AccountPasswordService) Handler() http.Handler {
	mux := http.NewServeMux()
	g := newSessionGate(s.sessions, s.now, "account")
	mux.Handle(http.MethodPost+" "+AccountPasswordPath, g.session(s.serveChange))
	return mux
}

// accountPasswordRequest 是改密请求体:两口令字段必填,无 principal/
// 时间戳字段——主体来自会话,时间服务端铸造。
type accountPasswordRequest struct {
	CurrentPassword string `json:"currentPassword"`
	NewPassword     string `json:"newPassword"`
}

// accountPasswordResponse 引导客户端以新口令重新登录(全会话已灭)。
type accountPasswordResponse struct {
	CredentialEpoch int64 `json:"credentialEpoch"`
	ReloginRequired bool  `json:"reloginRequired"`
}

// serveChange 受理自助改密(顺序裁决见文件头)。
func (s *AccountPasswordService) serveChange(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	var req accountPasswordRequest
	if !decodeJSON(w, r, "account", &req, MaxAccountPasswordBodyBytes) {
		return
	}
	// (2) 字段 schema 边:422,先于限流门与一切 KDF;按字段定位是通用
	// 输入校验语义,与账号无关,不构成枚举通道(auth.go 同裁决)。
	if !loginFieldWithin(req.CurrentPassword, MaxLoginFieldBytes) {
		writeError(w, "account", errs.E(errs.CodeSchemaInvalid,
			"account: currentPassword must be 1-1024 bytes without control characters", "field", "currentPassword"))
		return
	}
	if !loginFieldWithin(req.NewPassword, MaxLoginFieldBytes) {
		writeError(w, "account", errs.E(errs.CodeSchemaInvalid,
			"account: newPassword must be 1-1024 bytes without control characters", "field", "newPassword"))
		return
	}
	// (3) 限流门:与登录/reauth/passkey 同一账本同一键((loginName,
	// peerIP))——自助改密的错旧密是同一在线爆破面。纯 IP 键前置门与
	// 双记账与 auth.go (3) 逐字同形(naslo-4j85a):喷洒形态(每用户名
	// 只失败一次)唯一可读的攻击态在纯 IP 键,漏记即检测缺口。
	peer := loginPeerIP(r)
	if wait := s.limiter.LoginRetryAfter("", peer, s.now()); wait > 0 {
		writeError(w, "account", errs.E(errs.CodeServerBusy,
			"account: too many failed attempts; retry later",
			"retryAfterSeconds", strconv.Itoa(int(math.Ceil(wait.Seconds())))))
		return
	}
	if wait := s.limiter.LoginRetryAfter(principal.Name, peer, s.now()); wait > 0 {
		writeError(w, "account", errs.E(errs.CodeServerBusy,
			"account: too many failed attempts; retry later",
			"retryAfterSeconds", strconv.Itoa(int(math.Ceil(wait.Seconds())))))
		return
	}
	// (4) 当前口令验证:等成本反枚举在域;公开答案只有一个(含解析到
	// 别的主体的折叠)。失败记限流账,与登录面同形(共享键+纯 IP 键)。
	creds, ok := s.passwords.AuthenticatePassword(principal.Name, req.CurrentPassword)
	if !ok || creds.UID != principal.UID {
		s.limiter.LoginRecordFailure(principal.Name, peer, s.now())
		s.limiter.LoginRecordFailure("", peer, s.now())
		writeError(w, "account", errs.E(errs.CodeUnauthorized, "account: invalid credentials"))
		return
	}
	// (5) 写半:策略/派生/epoch/审计/会话全灭都在域收口;typed 拒绝
	// 逐字透传。当前口令已证明——本分支不动限流账。
	epoch, err := s.rotate.RotateOwnPassword(r.Context(), principal.UID, req.NewPassword, s.now())
	if err != nil {
		writeError(w, "account", err)
		return
	}
	// (6) 成功清账:改密完整成功才清失败账(reauth/登录同款,保守方向)。
	s.limiter.LoginRecordSuccess(principal.Name, peer)
	// 全会话(含当前)已由域吊销;响应照常送达(totp.go handleEnable
	// 同款裁决),引导重新登录。
	writeJSON(w, http.StatusOK, accountPasswordResponse{CredentialEpoch: epoch, ReloginRequired: true})
}
