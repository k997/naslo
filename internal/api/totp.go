package api

// totp.go — TOTP 第二因子的管理面(naslo-hm4.2,architecture.md §12
// 「认证包括口令、TOTP…」;02-requirements-summary.md §19)。登录链的
// 强制半边在 auth.go(LoginDeps.Factors);本文件是绑定/确认/解除三
// 端点与两个消费者小接口的住址。
//
// 端点(全部会话门,unsafe 方法由装配层 CSRFMiddleware 把守):
//
//	POST /api/v1/account/totp/setup   开始绑定:铸密钥,返回 base32
//	                                  密钥 + otpauth:// 配对 URI。
//	                                  幂等性:重复调用以最后一次
//	  PENDING 为准;已 ACTIVE 的因子不动(轮换期间旧因子继续可用,
//	  确认成功那一刻才换)。不要 reauth 票(naslo-zhop 裁决):PENDING
//	  种子不是激活的登录法,enable 才是凭据变更;无票者拿到种子也
//	  过不了确认步。
//	POST /api/v1/account/totp/enable  会话门+reauth 票(naslo-zhop,
//	  §4.1 凭据变更族):{"code"} 确认绑定:验证通过后 PENDING→ACTIVE
//	  + 凭据代次 +1(改密吊销旧会话同一语义——发起绑定的会话自己也
//	  会死,响应照常送达,下一请求 401,客户端带 TOTP 重新登录)。
//	POST /api/v1/account/totp/disable 会话门+reauth 票(naslo-zhop):
//	  {"code"} 解除绑定:验证 ACTIVE 因子的码;同样代次 +1 全灭会话。
//
// reauth 票形状(naslo-zhop,与 identity_admin 敏感动词同形):操作
// account.totp.enable / account.totp.disable,目标 = 会话主体自己的
// uid。票意图是 {}——6 位验证码是 30 秒时效的事实,签发时不可知、
// 不可预绑定;新鲜凭据证明由取票步承担(当前口令或既有
// passkey+现行第二因素),码本身仍由域逐请求验证(防重放语义在域)。
//
// 顺序裁决:管理面在会话门之后,不存在登录面的反枚举语境(身份已由
// 会话证明),码验证失败给 typed UNAUTHORIZED 逐字消息;状态错(无
// PENDING/无 ACTIVE)是 SCHEMA_INVALID——状态与凭据两类拒绝分开。
//
// 装配纪律(工程纪律 7:能力不完整就拒绝):TOTPService 构造期必须
// 拿到 Judge(与登录面 LoginDeps.Factors 同一接口)和 Reauth(无票的
// 绑定确认/解除是会话窃取者植入/拆除独立持久登录法的通道)。只装管理
// 面不装登录判定面的装配,会 enroll 出登录面永远不强制第二因子的记录——
// 那不是能力,是假安全,构造期红。
//
// 依赖方向(archtest (e),notify.go 同款):api 不 import domain;域
// 事实经 TOTPCredentialManager / LoginFactorJudge 消费者小接口进入,
// cmd 适配器在 auth.Store 之上闭合。读写管道是本面私有副本(bundle.go/
// notify.go 同款姿势:不与并行改动中的既有文件共享非导出符号)。

import (
	"net/http"
	"time"

	"naslo/internal/errs"
)

// LoginFactor 是登录面第二因子的四值判定(api 镜像;cmd 适配器从域
// TOTPLoginFactor 逐值映射)。None/OK 放行,Required/Invalid 的公开
// 应答裁决在 handleLogin(顺序裁决 (4.5))。
type LoginFactor int

const (
	// FactorNone:该主体没有 ACTIVE 第二因子,口令即完整凭据。
	FactorNone LoginFactor = iota
	// FactorOK:验证通过。
	FactorOK
	// FactorRequired:因子在册,请求未携带验证码。
	FactorRequired
	// FactorInvalid:验证码不对或重放。公开应答与口令错误逐字同形。
	FactorInvalid
)

// LoginFactorJudge 是登录面的第二因子判定视图。实现严格排在口令验证
// 成功之后调用(uid 是已通过口令验证的主体);未知 uid 答 None——会话
// 签发的 D-20 权威查证是真正的门,本判定不复制它。
type LoginFactorJudge interface {
	JudgeLoginFactor(uid, code string, now time.Time) LoginFactor
}

// TOTPCredentialManager 是管理面的域投影(域 Store 的
// Begin/Confirm/Disable 收窄)。typed 拒绝逐字透传:
//   - Begin:返回 base32 密钥与 otpauth:// 配对 URI;
//   - Confirm/Disable:返回提升后的凭据代次(会话已由域吊销钩子全灭,
//     代次仅用于响应投影/测试钉)。
type TOTPCredentialManager interface {
	BeginTOTPEnrollment(uid string, now time.Time) (secret, otpauthURI string, err error)
	ConfirmTOTPEnrollment(uid, code string, now time.Time) (credentialEpoch int64, err error)
	DisableTOTP(uid, code string, now time.Time) (credentialEpoch int64, err error)
}

// TOTPStatusReader 是状态读的消费者小接口(域 Store.HasActiveTOTP
// 收窄)。只回答"有无 ACTIVE 因子";uid 恒来自会话主体。
type TOTPStatusReader interface {
	TOTPActive(uid string) bool
}

// TOTPDeps 是装配注入面。Manager/Judge/Sessions/Reauth/Status 缺一即拒
// 组装(构造期红,见文件头装配纪律)。
type TOTPDeps struct {
	Manager  TOTPCredentialManager
	Judge    LoginFactorJudge
	Sessions SessionResolver
	Reauth   ReauthProtector  // naslo-zhop:enable/disable 的步升票面
	Status   TOTPStatusReader // 状态读(自助安全视图的存在性投影)
	Now      func() time.Time // nil → time.Now
}

// TOTPService 服务 /api/v1/account/totp。
type TOTPService struct {
	manager  TOTPCredentialManager
	judge    LoginFactorJudge
	sessions SessionResolver
	reauth   ReauthProtector
	status   TOTPStatusReader
	now      func() time.Time
}

// NewTOTPService 接线 TOTP 管理面。
func NewTOTPService(deps TOTPDeps) (*TOTPService, error) {
	if deps.Manager == nil {
		return nil, errs.E(errs.CodeInternal, "api: totp requires a credential manager")
	}
	if deps.Judge == nil {
		return nil, errs.E(errs.CodeInternal,
			"api: totp requires a login factor judge (an enrollment surface whose factor the login face cannot enforce is not a deployable capability)")
	}
	if deps.Sessions == nil {
		return nil, errs.E(errs.CodeInternal, "api: totp requires a session resolver")
	}
	if deps.Reauth == nil {
		return nil, errs.E(errs.CodeInternal,
			"api: totp requires a reauthentication guard (confirming or removing a second factor without a fresh-credential proof is a session-theft persistence channel)")
	}
	if deps.Status == nil {
		return nil, errs.E(errs.CodeInternal,
			"api: totp requires a status reader (a management face without a state read answers enroll-state questions by guessing)")
	}
	now := deps.Now
	if now == nil {
		now = time.Now
	}
	return &TOTPService{manager: deps.Manager, judge: deps.Judge, sessions: deps.Sessions,
		reauth: deps.Reauth, status: deps.Status, now: now}, nil
}

// Handler 构建本面路由;未注册方法一律 405。
func (s *TOTPService) Handler() http.Handler {
	mux := http.NewServeMux()
	g := newSessionGate(s.sessions, s.now, "totp")
	mux.Handle(http.MethodPost+" /api/v1/account/totp/setup", g.session(s.handleSetup))
	mux.Handle(http.MethodPost+" /api/v1/account/totp/enable", g.session(s.handleEnable))
	mux.Handle(http.MethodPost+" /api/v1/account/totp/disable", g.session(s.handleDisable))
	mux.Handle(http.MethodGet+" /api/v1/account/totp/status", g.session(s.handleStatus))
	return mux
}

// totpStatusResponse 是状态读的应答:active 只投影 ACTIVE 因子的在场。
// PENDING 种子不是在册登录法(naslo-zhop),不在此出现——客户端拿
// active=false 就开始新绑定是安全的(域对 ACTIVE 因子的 Begin 幂等
// 保护照常生效)。
type totpStatusResponse struct {
	Active bool `json:"active"`
}

// handleStatus 状态读(会话门,自助):身份恒取会话主体。
func (s *TOTPService) handleStatus(w http.ResponseWriter, r *http.Request, p SessionPrincipal) {
	writeJSON(w, http.StatusOK, totpStatusResponse{Active: s.status.TOTPActive(p.UID)})
}

type totpSetupResponse struct {
	Secret     string `json:"secret"`
	OtpauthURI string `json:"otpauthUri"`
}

// handleSetup 开始绑定。会话门后铸密钥;密钥只进本响应(绑定契约:
// 与 QR 码同级的投递),永不进日志。
func (s *TOTPService) handleSetup(w http.ResponseWriter, r *http.Request, p SessionPrincipal) {
	secret, uri, err := s.manager.BeginTOTPEnrollment(p.UID, s.now())
	if err != nil {
		writeError(w, "totp", err)
		return
	}
	writeJSON(w, http.StatusOK, totpSetupResponse{Secret: secret, OtpauthURI: uri})
}

type totpCodeRequest struct {
	Code string `json:"code"`
}

type totpEnableResponse struct {
	Enabled         bool  `json:"enabled"`
	CredentialEpoch int64 `json:"credentialEpoch"`
}

// handleEnable 确认绑定(会话门+reauth 票,naslo-zhop)。域在提交后吊销
// 该主体全部会话(含本请求的会话):响应照常送达,后续请求按 401 重新
// 登录。会话门的 Resolve 已在本请求开头通过;门后吊销对本次响应无影响
// (cookie 已送达客户端)。票意图 {} 的裁决见文件头。
func (s *TOTPService) handleEnable(w http.ResponseWriter, r *http.Request, p SessionPrincipal) {
	var req totpCodeRequest
	if !decodeJSON(w, r, "totp", &req, MaxLoginBodyBytes) {
		return
	}
	if !totpCodeWithin(req.Code) {
		writeError(w, "totp", errs.E(errs.CodeSchemaInvalid,
			"totp: code must be exactly 6 digits", "field", "code"))
		return
	}
	reservation, ok := reserveSensitiveMutation(w, r, s.reauth, p, ReauthOpAccountTOTPEnable, p.UID, []byte(`{}`))
	if !ok {
		return
	}
	epoch, err := s.manager.ConfirmTOTPEnrollment(p.UID, req.Code, s.now())
	if err != nil {
		writeSensitiveMutationError(r.Context(), w, "totp", s.reauth, reservation, err)
		return
	}
	if !settleSensitiveSuccess(r.Context(), w, s.reauth, reservation) {
		return
	}
	writeJSON(w, http.StatusOK, totpEnableResponse{Enabled: true, CredentialEpoch: epoch})
}

// handleDisable 解除绑定(语义与 enable 同构:会话门+reauth 票,
// naslo-zhop)。
func (s *TOTPService) handleDisable(w http.ResponseWriter, r *http.Request, p SessionPrincipal) {
	var req totpCodeRequest
	if !decodeJSON(w, r, "totp", &req, MaxLoginBodyBytes) {
		return
	}
	if !totpCodeWithin(req.Code) {
		writeError(w, "totp", errs.E(errs.CodeSchemaInvalid,
			"totp: code must be exactly 6 digits", "field", "code"))
		return
	}
	reservation, ok := reserveSensitiveMutation(w, r, s.reauth, p, ReauthOpAccountTOTPDisable, p.UID, []byte(`{}`))
	if !ok {
		return
	}
	epoch, err := s.manager.DisableTOTP(p.UID, req.Code, s.now())
	if err != nil {
		writeSensitiveMutationError(r.Context(), w, "totp", s.reauth, reservation, err)
		return
	}
	if !settleSensitiveSuccess(r.Context(), w, s.reauth, reservation) {
		return
	}
	writeJSON(w, http.StatusOK, totpEnableResponse{Enabled: false, CredentialEpoch: epoch})
}

// totpCodeWithin 是验证码的 schema 边:恰好 6 位 ASCII 数字(域
// TOTPDigits 的 api 镜像)。
func totpCodeWithin(code string) bool {
	if len(code) != 6 {
		return false
	}
	for i := 0; i < len(code); i++ {
		if code[i] < '0' || code[i] > '9' {
			return false
		}
	}
	return true
}
