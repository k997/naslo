package api

// auth.go — 密码登录端点 POST /api/v1/login(naslo-aja;M1 遗留的组装缺口,
// 226/0t4.2 双报告:域原语齐备而 API 面缺席,日常会话建立只有首装
// bootstrap 一条路,mobile.go 覆盖审计「多 NAS 切换」行的"真缺口在会话
// 建立"即指此处)。
//
// 请求体 {"loginName","password"},严格解码(jsonx.DecodeStrict:未知
// 字段/重复键/拖尾数据=422)+ 64 KiB 通用 body 预算(identity-security.md
// §4 分层 body limit,setup.go 同档)。
//
// 顺序裁决(每步一个注释,理由钉死):
//
//	(1) 严格解码 + body 预算 —— 传输形状。
//	(2) 字段 schema 边(非空、≤1024 字节、无控制字符)—— 422,不消耗
//	    限速次数、不进 KDF(login_limit.go 头注释:输入超限的 422 拒绝与
//	    「不消耗限速次数、不哈希」由 API 面执行,避免长度 oracle;1024
//	    上限逐字对钉域 MaxPasswordBytes,一个不可能存在的凭据在 schema
//	    边拒绝,绝不烧 2-worker 哈希预算)。形状拒绝对所有账号逐字同形,
//	    不是枚举通道。
//	(3) 限流门(LoginRateLimiter.LoginRetryAfter)—— 退避未到期:503。
//	    errs 词汇无 429(核对 errs.go 全表,TOO_MANY_REQUESTS 缺席;errs
//	    禁碰,不发明新码)。诚实裁决用 SERVER_BUSY(503,RETRY_READ):
//	    退避是「等一等就自愈」的瞬态拒绝(工程纪律 6:区分瞬态与确定性
//	    失败;RETRY_READ 是唯一按等待重试的重试类),SCHEMA_INVALID
//	    (422/TERMINAL)会把「稍后重试」谎报成「永不重试」。retryAfterSeconds
//	    细节照实携带(退避时长本是公开设计:1s→60s 封顶,identity-
//	    security.md §2)。门内拒绝不跑口令工作(login_limit.go:退避不得
//	    白得哈希),也不记失败——退避已由既有失败设定,被封住的尝试根本
//	    到不了认证。
//	(4) 口令认证(PasswordAuthenticator → 域 AuthenticatePassword)——
//	    未知登录名/无本地凭据/生命周期拒绝/错密码在域内等成本消化
//	    (EqualCostVerify,decoy 哈希)并经 226 的审计缝发结构化事实;
//	    公开答案只有一个:同一个 401 信封,消息逐字固定、无 details、
//	    不回显 loginName(反枚举:未知用户与错密码逐字节同响应,
//	    identity-security.md §2/§4)。
//	(4.5) 第二因子判定(Factors → 域 JudgeTOTPLogin,naslo-hm4.2)——
//	    严格排在口令成功之后:码在册而缺席 → 401 "second factor
//	    required"(不计失败账);码不对/重放 → 记失败账 + 与口令错误
//	    逐字同形的 401(码穷举者无法分辨口令阶段是否已通过——因子
//	    失败不区分任何事)。Factors 未装配 = 口令-only 既有语义。
//	(5) 会话签发(LoginSessionIssuer → 域 SessionStore.Issue,D-20:铸造
//	    权威态前先查主体权威)。签发失败是基础设施错误,typed 透传为
//	    500,不是认证失败:不计失败账、也不清账——本次登录没有完成。
//	(6) 成功清账(LoginRecordSuccess → 域 RecordSuccess:成功后立即恢复,
//	    不等计时器)。放在签发成功之后:认证+签发才算「登录成功」;仅
//	    认证成功而签发失败的 500 不清账(下次尝试仍受既有退避约束,
//	    保守方向)。
//	(7) CSRF 双签发(IssueCSRFCookie,f10 签发点纪律:会话 cookie 在哪里
//	    建立,naslo_csrf 就必须同时在哪里签发)。铸造失败整体放弃本次
//	    会话建立(handleBootstrap 同型)——绝不签发「有会话、无 CSRF
//	    cookie」的死锁态,所有 unsafe 调用 403 不可用。
//	(8) 双 Set-Cookie + 响应体:session cookie 形状与 bootstrap 逐字同
//	    (Path=/api——naslo-im5 裁决:与 /api/media、/api/photos 产品面
//	    共用同一 NAS 会话;HttpOnly、Secure、SameSite=Strict、MaxAge=12h);
//	    naslo_csrf 由 IssueCSRFCookie 签发(可读、Path=/,f10 的浏览器
//	    实测裁决)。响应体照 bootstrapResponse 形状投影
//	    {uid,name,sessionExpiresAt};sessionExpiresAt 是 now+cookieMaxAge
//	    ( courtesy 过期镜像域绝对 TTL,服务端 idle/absolute 门仍是权威;
//	    bootstrap 同款),raw token 只进 Set-Cookie,永不进响应体。
//
// 限流记账在哪层(票面裁决):API 层。理由:limiter key = loginName +
// socket peer IP(login_limit.go §2,永不 X-Forwarded-For)——对端地址
// 只有传输面知道,域刻意对 IP 盲(等成本认证不读请求);且域
// AuthenticatePassword 的失败分支已发审计缝(226),再往域塞记账会把两
// 份攻击面事实(审计/退避)耦合进一个签名。最小面:api 持三方法消费者
// 接口(key 构造是域的安全细节,留在域;cmd 适配器用 auth.LoginKey 闭合,
// 形状见 auth_test.go 的 testLimiterAdapter——naslo-1hp 接线时的交接点)。
// 成功清账:域 RecordSuccess 已存在且有钉测(login_limit_test.go
// TestLoginLimiterRecoversAfterDelay / TestPersistentLoginLimiterSurvivesRestart),
// 无缺失,本面只组装。
//
// bootstrap 失败计不计登录失败(票面裁决):不计。limiter 只组装在密码
// 登录面;bootstrap 的凭据是 15 分钟一次性 64-hex token(非可枚举口令,
// 暴力面在熵不在限速),其失败阶梯(token 形状 422 / 已消费·过期同一
// UNAUTHORIZED)独立成立,不进登录退避账;反向亦然——登录失败不进
// bootstrap 状态。两个会话建立点的拒绝账本互不污染。
//
// 装配交接(naslo-aja → naslo-1hp,cmd 禁碰):cmd/nasd(已退役,naslo-mht4)/wiring.go 在
// newAssembly 用 auth.NewLoginLimiter(filepath.Join(cfg.DataDir,
// "login_limits.json")) 或 NewLoginLimiter() 造 limiter(持久路径由装配
// 给,文件名装配定),按 setupSvc 同款挂进 buildMux 的 apiMux:
//
//	loginSvc, err := api.NewLoginService(api.LoginDeps{
//	    Credentials: passwordAuthenticatorAdapter{store},   // (p, epoch, ok) → LoginCredentials
//	    Sessions:    sessionIssuerAdapter{sessions},        // Issue 三返 → 单返
//	    Limiter:     loginLimiterAdapter{limiter},          // auth.LoginKey 闭合成 key
//	})
//	apiMux.Handle("/api/v1/login", loginSvc.Handler())  // POST /api/v1/login
//
// 三个域类型 *auth.Store / *auth.SessionStore / *auth.LoginLimiter 经上述
// 薄适配器满足本文件接口(archtest 规则 (e):api 是公共设施,不 import
// domain;auth_test.go 有跨包钉测证明适配可行)。
//
// 依赖方向(archtest (b)/(e),sync.go/bundle.go 同款):本文件只 import
// 标准库与 internal/{errs,jsonx};域事实经消费者小接口进入;typed 拒绝
// 逐字透传;错误一律 errs 信封(writeError/setup.go);CSRF 由装配层既有
// CSRFMiddleware 统一包裹(门语义:login 请求自身无会话 cookie → 天然
// 豁免;登录后携带会话的 unsafe 调用必须回显 naslo_csrf,auth_test.go
// 有装配语义钉测)。

import (
	"context"
	"log"
	"math"
	"net"
	"net/http"
	"strconv"
	"time"

	"naslo/internal/errs"
	"naslo/internal/jsonx"
)

const (
	// LoginPath 是登录端点路径(装配挂载点,见文件头交接注释)。
	LoginPath = "/api/v1/login"
	// MaxLoginBodyBytes 是登录请求体预算(通用 64 KiB 档)。
	MaxLoginBodyBytes = 64 << 10
	// MaxLoginFieldBytes 是登录字段的字节上限,逐字对钉域
	// MaxPasswordBytes=1024(password.go;auth_test.go 跨包钉测):新口令
	// 策略上限即登录输入上限——一个不可能存在的凭据在 schema 边拒绝,
	// 不进 KDF、不消耗限速次数(login_limit.go 头注释的 API 面职责)。
	MaxLoginFieldBytes = 1024
)

// 登录/会话读面投影的主体产品角色词汇(naslo-8rqx):逐字镜像域身份
// 词汇 identity.RoleAdmin/RoleUser(principal.go「产品角色两值足够」),
// api 是公共设施不 import domain(archtest (b)/(e)),镜像不发明第三
// 个词——无角色行的 USER 主体就是普通用户,投影 USER。
const (
	// LoginRoleAdmin 标记 NAS Admin。
	LoginRoleAdmin = "ADMIN"
	// LoginRoleUser 标记普通用户。
	LoginRoleUser = "USER"
)

// productRoleWord 把注入的 admin 角色布尔投影为 wire 的两值产品角色词。
// 登录解析只查 source=LOCAL AND type=USER 的主体(LookupLoginPrincipal),
// 非 admin 的已认证主体一律是普通用户——词表没有也不发明第三个词。
func productRoleWord(admin bool) string {
	if admin {
		return LoginRoleAdmin
	}
	return LoginRoleUser
}

// LoginCredentials 是一次成功口令认证的投影:主体标识 + 该凭据的世代
// (epoch 原样交给会话签发,写进 session 行——改密后 Resolve 的世代门
// 拒绝旧会话)。域 auth.Principal 的 Rights 不进本投影:登录面不发授权,
// 授权在每请求的会话解析与权限求值(architecture.md §6.1)。
type LoginCredentials struct {
	UID             string
	Name            string
	CredentialEpoch int64
}

// PasswordAuthenticator 是消费者侧的口令认证视图(域
// auth.Store.AuthenticatePassword 收窄)。ok=false 覆盖未知登录名、无
// 本地凭据、生命周期拒绝与错密码——一个布尔,调用方无法也不必区分
// (等成本反枚举在域,本面只消费单一答案)。
type PasswordAuthenticator interface {
	AuthenticatePassword(loginName, password string) (LoginCredentials, bool)
}

// LoginSessionIssuer 是消费者侧的会话签发视图(域
// auth.SessionStore.Issue 收窄:raw token 之外的三返——Session 结构——
// 本面不需要,sessionExpiresAt 按 bootstrap 先例投影 now+cookieMaxAge)。
// 签发失败(含 D-20 权威查证 fail-closed 的 typed INTERNAL)逐字透传。
type LoginSessionIssuer interface {
	IssueSession(principalUID string, credentialEpoch int64, now time.Time) (rawToken string, err error)
}

// LoginRateLimiter 是消费者侧的登录限流视图。方法按调用方需要塑形:
// (loginName, peerIP) 进、时长/动作出,key 构造(loginName+"\0"+peerIP,
// 永不 X-Forwarded-For)是域的安全细节,由装配适配器经 auth.LoginKey
// 闭合——本面不复制安全相关的格式。三方法签名对钉域语义:
// RetryAfter>0=退避未到期;RecordFailure 计一次认证失败(指数退避);
// RecordSuccess 成功清账。
type LoginRateLimiter interface {
	LoginRetryAfter(loginName, peerIP string, now time.Time) time.Duration
	LoginRecordFailure(loginName, peerIP string, now time.Time)
	LoginRecordSuccess(loginName, peerIP string)
}

// LoginDeps 携带注入的消费者面;装配必须给全(无限流的登录面不是可
// 部署能力——工程纪律 7:能力不完整就拒绝,不静默降级成不限速登录)。
// Factors/Alerts 是 naslo-hm4.2 的增量可选项(nil 合法,cmd 既有装配
// 字面量零改动可编译):
//
//   - Factors(LoginFactorJudge,构造期不强制但生产装配必须安装):第
//     二因子判定。nil 时第二因子不在登录面强制——TOTP 管理面
//     (NewTOTPService)构造期要求同一个 Judge,因此「能 enroll 必有
//     判定面」由装配不变式钉住;未装 Judge 的存量装配保持口令-only
//     行为不变(向后兼容,不改变既有部署的登录语义)。
//   - Alerts(LoginAlertSink):异常登录告警缝,nil = 静默(正确性
//     不挂在可选钩子上,与登录失败审计缝同一纪律)。告警还要求
//     Limiter 实现 LoginFailureCounter(可选接口升级断言);计数器缺
//     席时告警面关闭(宁缺不噪,见 login_alert.go)。
type LoginDeps struct {
	Credentials PasswordAuthenticator
	Sessions    LoginSessionIssuer
	Limiter     LoginRateLimiter
	// AdminRole 是主体产品角色事实的可选消费者视图(naslo-8rqx,形状与
	// SetupDeps.AdminRole 同源:principal_roles 逐次读、不缓存,装配经
	// identity.PrincipalRole 闭合)。nil = 本面不投影 role(响应体省略
	// 该字段)——登录不发授权,授权仍在每请求的会话解析与权限求值;生产
	// 装配(cmd/nasd wiring.go)必注入。三态:(true,nil) ADMIN /
	// (false,nil) USER / err = 权威读失败 → typed 拒绝(fail-closed,
	// 绝不把读失败折成任一角色继续答)。
	AdminRole func(ctx context.Context, uid string) (bool, error)
	// Factors / Alerts 是增量可选项(见上方裁决)。
	Factors LoginFactorJudge
	Alerts  LoginAlertSink
	Now     func() time.Time // nil = time.Now(测试注入)
}

// LoginService 服务 POST /api/v1/login。
type LoginService struct {
	credentials PasswordAuthenticator
	sessions    LoginSessionIssuer
	limiter     LoginRateLimiter
	adminRole   func(ctx context.Context, uid string) (bool, error)
	factors     LoginFactorJudge
	alerts      LoginAlertSink
	// failureCounter 是 Limiter 的可选只读计数视图(接口升级断言),
	// 告警事实的「窗口内失败次数」输入。
	failureCounter LoginFailureCounter
	now            func() time.Time
}

// NewLoginService 接线登录面。三个依赖缺一即拒组装(启动期红,不带病
// 上线)。
func NewLoginService(deps LoginDeps) (*LoginService, error) {
	if deps.Credentials == nil {
		return nil, errs.E(errs.CodeInternal, "api: login requires a password authenticator")
	}
	if deps.Sessions == nil {
		return nil, errs.E(errs.CodeInternal, "api: login requires a session issuer")
	}
	if deps.Limiter == nil {
		return nil, errs.E(errs.CodeInternal, "api: login requires a rate limiter (an unthrottled password surface is not deployable)")
	}
	now := deps.Now
	if now == nil {
		now = time.Now
	}
	s := &LoginService{
		credentials: deps.Credentials,
		sessions:    deps.Sessions,
		limiter:     deps.Limiter,
		adminRole:   deps.AdminRole,
		factors:     deps.Factors,
		alerts:      deps.Alerts,
		now:         now,
	}
	// 可选能力断言:limiter 适配器若携带窗口失败计数,告警面开启
	// (NewSessionStore 的 authority.(*Store) 同款先例;断言缺席 = 计数
	// 不可得 = 告警面静默关闭,见 login_alert.go)。
	if counter, ok := deps.Limiter.(LoginFailureCounter); ok {
		s.failureCounter = counter
	}
	return s, nil
}

// Handler 构建登录路由。Go 的 method+path pattern 对其他方法答 405。
func (s *LoginService) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.Handle(http.MethodPost+" "+LoginPath, http.HandlerFunc(s.handleLogin))
	return mux
}

type loginRequest struct {
	LoginName string `json:"loginName"`
	Password  string `json:"password"`
	// TOTP 是可选的第二因子验证码(naslo-hm4.2)。无第二因子的主体
	// 携带它时被静默忽略(多余的码不是信号);schema 边见 handleLogin。
	TOTP string `json:"totp,omitempty"`
}

// loginResponse 照 bootstrapResponse 形状投影(uid/name/
// sessionExpiresAt + naslo-8rqx 的 role)。raw token 永不出现在这里——
// 只进 Set-Cookie。Role 是主体产品角色事实的投影(AdminRole 注入时;
// 两值词汇见 LoginRoleAdmin/LoginRoleUser),不是授权授予——授权仍在
// 每请求的会话解析与权限求值(architecture.md §6.1);前端只据此裁剪
// 可见集合(§11.1),不得据此放行任何动词。nil 角色源 = 字段省略。
type loginResponse struct {
	UID              string `json:"uid"`
	Name             string `json:"name"`
	SessionExpiresAt string `json:"sessionExpiresAt"`
	Role             string `json:"role,omitempty"`
}

func (s *LoginService) handleLogin(w http.ResponseWriter, r *http.Request) {
	var req loginRequest
	if !decodeJSON(w, r, "login", &req, MaxLoginBodyBytes) {
		return
	}
	// (2) 字段 schema 边:422,先于限流门与一切 KDF(顺序裁决见文件头)。
	// 两字段各自给 field 细节:形状拒绝按字段定位是通用输入校验语义,
	// 与账号是否存在无关,不构成枚举通道。
	if !loginFieldWithin(req.LoginName, MaxLoginFieldBytes) {
		writeError(w, "setup", errs.E(errs.CodeSchemaInvalid,
			"login: loginName must be 1-1024 bytes without control characters", "field", "loginName"))
		return
	}
	if !loginFieldWithin(req.Password, MaxLoginFieldBytes) {
		writeError(w, "setup", errs.E(errs.CodeSchemaInvalid,
			"login: password must be 1-1024 bytes without control characters", "field", "password"))
		return
	}
	// totp 字段 schema 边:可选,出现即必须恰好 6 位数字(逐字对钉域
	// TOTPDigits,totp.go 同款)。形状拒绝对所有账号逐字同形,不进限速
	// 账、不进任何验证(与口令字段同一纪律)。
	if req.TOTP != "" && !loginTOTPWithin(req.TOTP) {
		writeError(w, "setup", errs.E(errs.CodeSchemaInvalid,
			"login: totp must be exactly 6 digits", "field", "totp"))
		return
	}
	// (3) 限流门:退避未到期 → 503(SERVER_BUSY 裁决见文件头),不跑
	// 口令工作、不记失败。纯 IP 前置门在前(naslo-uefd,镜像 passkey 面
	// naslo-o2bh 的同款门):喷洒形态——每用户名只失败一次——(name,peer)
	// 键永不达阈值,唯一可读的攻击态在纯 IP 键上;该键是 IP 级事实,
	// 成功清账只清 (name,peer),不被单主体成功洗掉,自然过期。
	peer := loginPeerIP(r)
	if wait := s.limiter.LoginRetryAfter("", peer, s.now()); wait > 0 {
		writeError(w, "setup", errs.E(errs.CodeServerBusy,
			"login: too many failed attempts; retry later",
			"retryAfterSeconds", strconv.Itoa(int(math.Ceil(wait.Seconds())))))
		return
	}
	if wait := s.limiter.LoginRetryAfter(req.LoginName, peer, s.now()); wait > 0 {
		writeError(w, "setup", errs.E(errs.CodeServerBusy,
			"login: too many failed attempts; retry later",
			"retryAfterSeconds", strconv.Itoa(int(math.Ceil(wait.Seconds())))))
		return
	}
	// (4) 口令认证:唯一公开答案(反枚举,文件头裁决 (4))。
	creds, ok := s.credentials.AuthenticatePassword(req.LoginName, req.Password)
	if !ok {
		// 记账与应答同分支:失败计数驱动退避,应答不携带任何区分信号。
		s.limiter.LoginRecordFailure(req.LoginName, peer, s.now())
		s.limiter.LoginRecordFailure("", peer, s.now())
		writeError(w, "setup", errs.E(errs.CodeUnauthorized, "login: invalid credentials"))
		return
	}
	// (4.5) 第二因子判定(naslo-hm4.2):严格排在口令验证成功之后——
	// Required/Invalid 的区分只对已证明口令的调用方可见,不构成账号
	// 存在性 oracle。Factors 未装配 = 口令-only 面即既有语义(装配
	// 裁决见 LoginDeps;能 enroll 必有判定面由 TOTPService 构造期钉)。
	if s.factors != nil {
		switch s.factors.JudgeLoginFactor(creds.UID, req.TOTP, s.now()) {
		case FactorRequired:
			// 因子在册、码缺席:固定信封 + 稳定 reason details(naslo-omjb:
			// details.reason 是前端二因子分支的机器可读契约,message 只是
			// 展示面;固定词不含主体信号,且本分支只对已证明口令的调用方
			// 可见,不构成账号枚举通道)。不回显登录名。不计失败账——
			// 没有码被消费,退避不得由「没带码」累积。
			writeError(w, "setup", errs.E(errs.CodeUnauthorized, "login: second factor required",
				"reason", "second_factor_required"))
			return
		case FactorInvalid:
			// 码不对或重放:记账 + 与口令错误逐字同形的公开答案——
			// 码穷举者无法从应答分辨口令阶段是否已通过(反枚举:
			// 因子失败不区分任何事)。等成本无 Argon2 级开销(域验证
			// 是 HMAC 微秒级),无 decoy 需要。因子失败与口令失败同
			// 喂纯 IP 键(naslo-uefd)。
			s.limiter.LoginRecordFailure(req.LoginName, peer, s.now())
			s.limiter.LoginRecordFailure("", peer, s.now())
			writeError(w, "setup", errs.E(errs.CodeUnauthorized, "login: invalid credentials"))
			return
		}
		// FactorNone/FactorOK 放行。
	}
	// (4.6) 主体角色事实(naslo-8rqx):口令与因子已证,主体身份成立,
	// 读它的产品角色供响应体投影。排在会话签发之前(D-20 同姿态:铸造
	// 权威态前先读主体权威)——读失败 typed 透传为 500,不签会话、不计
	// 失败账也不清账(与签发腿同一裁决:本次登录没有完成)。角色只对已
	// 通过认证的调用方可见,不构成账号枚举通道。未注入角色源(nil)=
	// 不投影,既有语义。
	var roleWord string
	if s.adminRole != nil {
		admin, err := s.adminRole(r.Context(), creds.UID)
		if err != nil {
			writeError(w, "setup", err)
			return
		}
		roleWord = productRoleWord(admin)
	}
	// (5) 会话签发:D-20(铸造权威态前先查主体权威)。失败 typed 透传,
	// 不动限流账(文件头裁决 (5))。
	raw, err := s.sessions.IssueSession(creds.UID, creds.CredentialEpoch, s.now())
	if err != nil {
		writeError(w, "setup", err)
		return
	}
	// (6) 成功清账(文件头裁决 (6))。清账前读窗口失败数:异常登录
	// 告警的事实边沿(naslo-hm4.2)——成功且其限流键窗内有失败,是
	// 穷举到凭据那一类事件的真实信号。告警是旁观者:发射失败只记
	// 日志,登录结果与清账都不受影响(login_alert.go 契约)。发射点
	// 在会话签发成功之后:仅口令验证成功而签发失败的 500 不是登录。
	if s.alerts != nil && s.failureCounter != nil {
		if n := s.failureCounter.LoginFailuresInWindow(req.LoginName, peer, s.now()); n > 0 {
			fact := LoginAlertFact{
				LoginName:     req.LoginName,
				PrincipalUID:  creds.UID,
				PrincipalName: creds.Name,
				PeerIP:        peer,
				FailureCount:  n,
				At:            s.now(),
			}
			if err := s.alerts.LoginAlert(fact); err != nil {
				log.Printf("api: login alert not published (login=%q peer=%s): %v",
					req.LoginName, peer, err)
			}
		}
	}
	s.limiter.LoginRecordSuccess(req.LoginName, peer)
	// (7) CSRF 双签发(f10 签发点纪律)。铸造失败整体放弃本次会话建立。
	if err := IssueCSRFCookie(w); err != nil {
		writeError(w, "setup", err)
		return
	}
	// (8) 会话 cookie 形状与 handleBootstrap 逐字同;csrf cookie 已由
	// IssueCSRFCookie 写入(Path=/,可读)。Path=/api 覆盖版本化 API 与
	// 产品面(/api/media、/api/photos……),不随 / 根静态资源发送
	// (naslo-im5 裁决;Secure/HttpOnly/Strict 不变)。
	http.SetCookie(w, &http.Cookie{
		Name:     SessionCookieName,
		Value:    raw,
		Path:     "/api",
		MaxAge:   int(cookieMaxAge.Seconds()),
		HttpOnly: true,
		Secure:   true,
		SameSite: http.SameSiteStrictMode,
	})
	writeJSON(w, http.StatusOK, loginResponse{
		UID:              creds.UID,
		Name:             creds.Name,
		SessionExpiresAt: jsonx.FormatTime(s.now().UTC().Add(cookieMaxAge)),
		Role:             roleWord,
	})
}

// loginFieldWithin 是登录字段的 schema 边:非空、≤maxBytes 字节、无
// ASCII 控制字符。度量用字节不用 rune(identity-security.md §2:输入超
// 1024 字节=422;限流 key 与 KDF 输入携带的都是原始字节,长度 oracle
// 按字节计)。空口令绝不可能是凭据(新口令策略 ≥12 字符),提前拒绝
// 省一次 dummy 哈希。
func loginFieldWithin(s string, maxBytes int) bool {
	if s == "" || len(s) > maxBytes {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < 0x20 || s[i] == 0x7f {
			return false
		}
	}
	return true
}

// loginTOTPWithin 是 totp 字段的 schema 边:恰好 6 位 ASCII 数字(域
// TOTPDigits 的 api 镜像,totp.go 的 totpCodeWithin 同一裁决的本面
// 私有副本)。可选字段:空 = 未携带,由因子判定面给出 Required。
func loginTOTPWithin(code string) bool {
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

// loginPeerIP 取 socket 对端 IP(login_limit.go:key 的 IP 半边永不取
// X-Forwarded-For——可伪造头不得驱动限流)。无端口形态(异常 RemoteAddr)
// 原样使用:限流 key 只要求稳定,不要求语义完美。
func loginPeerIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}
