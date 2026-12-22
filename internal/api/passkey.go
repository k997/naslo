package api

// passkey.go — Passkey(WebAuthn)的登录腿与管理面(naslo-bnw,
// architecture.md §12「认证包括口令、TOTP、满足可信 secure origin 时的
// Passkey…」;用户 2026-10-07 裁决:现成库路线,协议不自研)。登录链的
// 口令半边在 auth.go;TOTP 三端点在 totp.go;本文件是 passkey 的注册/
// 断言/移除/列表五端点与两个消费者小接口的住址。helper 无关:纯 Web 层,
// 不经手 nas-helper。
//
// 端点(装配挂载点见文件尾;全部会话语义照 TOTP/登录先例):
//
//	POST /api/v1/account/passkey/setup    会话门+reauth 票(naslo-zhop,
//	                                      §4.1 凭据变更族):开始绑定,
//	                                      返回浏览器的 publicKey
//	                                      creation options(JSON,库的
//	                                      wire 形状逐字透传)。绑定的
//	                                      新鲜凭据证明钉在这步:finish
//	                                      只能认领本步铸造的仪式(域
//	                                      claimCeremony 原子 DELETE),
//	                                      而仪式挑战只进本响应——无票
//	                                      者起不了自己的仪式,也读不到
//	                                      别人仪式的挑战。
//	POST /api/v1/account/passkey/enable   会话门:{"label","credential"}
//	                                      确认绑定:库验证 attestation,
//	                                      凭据落库+代次+1(改密吊销旧会话
//	                                      同一语义——发起绑定的会话自己也
//	                                      死,响应照常送达,下一请求 401)。
//	                                      不单独要票:attestation 响应在
//	                                      票签发时不可知,意图不可预绑定;
//	                                      其前置门槛由 setup 的票经仪式
//	                                      认领传递(naslo-zhop 裁决)。
//	POST /api/v1/account/passkey/remove   会话门+reauth 票(naslo-zhop):
//	                                      {"id"} 移除(设备丢失恢复面:
//	                                      不需要丢失设备在场或证明;代次
//	                                      +1 全灭会话)。票绑定意图
//	                                      {"id":...}(目标 = 会话主体)。
//	GET  /api/v1/account/passkeys         会话门:在册设备列表(只读投影)。
//	POST /api/v1/login/passkey/options    免会话:开始断言(discoverable
//	                                      登录,无用户名),返回 assertion
//	                                      options。
//	POST /api/v1/login/passkey/verify     免会话:验证断言 → 成功签发
//	                                      会话(双 cookie 形状与密码登录
//	                                      逐字同)。
//
// reauth 票形状(naslo-zhop,与 identity_admin 敏感动词同形):操作
// account.passkey.setup / account.passkey.remove,目标 = 会话主体自己的
// uid,意图 = 请求体(setup 无体 → {});经 reserveSensitiveMutation/
// 结算管线消费,单次、五分钟、绑定会话与意图。
//
// 顺序裁决(登录腿,对照 auth.go (3)-(8)):
//
//	(1) 严格解码 + body 预算 + credential 响应子对象必须逐字 JSON 对象
//	    (422 形状面,不进域验证)。
//	(2) 域断言验证(微秒级 HMAC 签名,无 KDF):失败 → 解析过主体则记
//	    限流失败账(键 = 主体登录名+对端 IP,喂给密码面的退避与告警边沿
//	    ——passkey 失败与口令失败是同一账户上的同一类攻击信号;同时记
//	    纯 IP 键,断言面前置门的可读键)+ 单一公开答案 401 "login:
//	    invalid credentials"(与口令错误逐字同形,不区分句柄未知/签名
//	    错/仪式已消费)。验证前的退避门按纯 IP 键前置(请求无登录名,
//	    主体键验证前不可读;退避命中 → 503 与口令面同形,不消耗
//	    ceremony,naslo-o2bh);成功路径不需要门(断言有效即攻击结束,
//	    继续 503 只是惩罚证明了自己的人)。
//	(3) 会话签发 + 成功清账 + 异常登录告警(hm4.2 事实缝原样复用:成功
//	    且其限流键窗内有失败 → LoginAlertFact 照发,字段同构)。
//	(4) CSRF 双签发 + 双 Set-Cookie + 响应体(照 loginResponse 形状)。
//
// 装配纪律(工程纪律 7):Manager/Sessions/Limiter 缺一即拒组装;Alerts
// 可选(nil = 静默,与登录面同一姿态)。Limier 必装的原因:失败记账是
// 告警边沿的输入,记账面缺席的告警是假能力。
//
// 依赖方向(archtest (e),totp.go 同款):api 不 import domain;域事实经
// PasskeyCredentialManager / PasskeyLoginVerifier 消费者小接口进入,options
// JSON 是逐字透传的 RawMessage(域是库 wire 的唯一解释者,本面不戳穿)。
// cmd 适配器在 auth.PasskeyFace 之上闭合,装配交接(照 auth.go 文件头
// 先例,cmd 禁碰故只在此钉形状):
//
//	face, err := store.PasskeyFace(auth.PasskeyConfig{RPID: <部署域>,
//	    RPDisplayName: "Naslo", RPOrigins: <部署 origin 集合>})
//	pkSvc, err := api.NewPasskeyService(api.PasskeyDeps{
//	    Manager:  passkeyManagerAdapter{face: face},
//	    Login:    passkeyLoginAdapter{face: face},
//	    Sessions: sessionResolverAdapter{sessions: sessions, creds: store},
//	    Limiter:  loginLimiterAdapter{limiter: limiter},   // 与登录面同一实例
//	    Alerts:   newLoginAlertSink(notifySvc.Enqueue),    // hm4.2 同一发布器
//	    Reauth:   reauthSvc, // naslo-zhop:setup/remove 的步升票面(同一
//	                          // ReauthService,先于本面构造,见 wiring.go)
//	})
//	apiMux.Handle("/api/v1/account/passkey", pkSvc.Handler())   // + "/…/"
//	apiMux.Handle("/api/v1/login/passkey/",  pkSvc.Handler())   // 同一 Handler
//	// 生产 routes 表(cmd/nasd buildMux)与 harness 同款;GET 列表在
//	// "/api/v1/account/passkeys",挂载模式须覆盖两个前缀(Handler 内部
//	// 按完整路径分派,前缀挂载不截断路径)。

import (
	"context"
	"encoding/json"
	"log"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	"naslo/internal/errs"
	"naslo/internal/jsonx"
)

// PasskeyCredentialManager 是管理面的域投影(域 PasskeyFace 的四个动词
// 收窄)。options 是逐字透传的库 wire JSON;typed 拒绝逐字透传。
type PasskeyCredentialManager interface {
	BeginPasskeyRegistration(uid string, now time.Time) (publicKeyOptions json.RawMessage, err error)
	FinishPasskeyRegistration(uid, label string, response []byte, now time.Time) (credentialID string, credentialEpoch int64, err error)
	RemovePasskey(uid, credentialID string, now time.Time) (credentialEpoch int64, err error)
	ListPasskeys(uid string) ([]PasskeyDevice, error)
}

// PasskeyLoginVerifier 是登录腿的域投影。ok=false 时 creds 可为零值
// (句柄未解析,无账可记)或已解析身份(签名/克隆拒绝——据此记失败账)。
type PasskeyLoginVerifier interface {
	BeginPasskeyLogin(now time.Time) (publicKeyOptions json.RawMessage, err error)
	FinishPasskeyLogin(response []byte, now time.Time) (creds PasskeyCredentials, ok bool, err error)
}

// PasskeyCredentials 是断言成功(或解析后拒绝)的登录身份投影(域
// PasskeyLoginIdentity 的本面镜像,cmd 适配器逐字段映射)。
type PasskeyCredentials struct {
	UID             string
	Name            string
	CredentialEpoch int64
}

// PasskeyDevice 是一枚在册 passkey 的 wire 投影(id 是 base64url 凭据
// 标识,移除面的地址;lastUsedAt 空串 = 从未用)。
type PasskeyDevice struct {
	ID             string   `json:"id"`
	Label          string   `json:"label"`
	AAGUID         string   `json:"aaguid"`
	Transports     []string `json:"transports"`
	BackupEligible bool     `json:"backupEligible"`
	BackupState    bool     `json:"backupState"`
	SignCount      uint32   `json:"signCount"`
	CreatedAt      string   `json:"createdAt"`
	LastUsedAt     string   `json:"lastUsedAt"`
}

// PasskeyDeps 是装配注入面;纪律见文件头。Sessions(会话门,管理面)与
// Issuer(会话签发,登录腿)是会话店的两个既有消费者视图(auth.go/
// setup.go 同款);Limiter 与登录面同一实例(同一退避账本,passkey 失败
// 与口令失败记同一把键);Reauth 是 setup/remove 的一次性重新认证票面
// (naslo-zhop,§4.1 凭据变更族——缺票的绑定面是可植入持久登录法的
// 会话窃取通道,构造期拒组装)。
type PasskeyDeps struct {
	Manager  PasskeyCredentialManager
	Login    PasskeyLoginVerifier
	Sessions SessionResolver
	Issuer   LoginSessionIssuer
	Limiter  LoginRateLimiter
	Alerts   LoginAlertSink // nil = 静默(与登录面同一姿态)
	// AdminRole 是主体产品角色事实的可选消费者视图(naslo-8rqx,
	// LoginDeps.AdminRole 同源同语义:登录成功响应投影 role;nil = 不
	// 投影,boot 读面 GET /api/v1/setup 仍携带该事实)。
	AdminRole func(ctx context.Context, uid string) (bool, error)
	Reauth    ReauthProtector
	Now       func() time.Time
}

// PasskeyService 服务 passkey 的管理面与登录腿。failureCounter 是
// Limiter 的可选只读计数视图(接口升级断言,构造期一次;缺席 = 告警面
// 静默关闭,宁缺不噪——与 LoginService 同款)。
type PasskeyService struct {
	manager        PasskeyCredentialManager
	login          PasskeyLoginVerifier
	sessions       SessionResolver
	issuer         LoginSessionIssuer
	limiter        LoginRateLimiter
	alerts         LoginAlertSink
	adminRole      func(ctx context.Context, uid string) (bool, error)
	reauth         ReauthProtector
	failureCounter LoginFailureCounter
	now            func() time.Time
}

// NewPasskeyService 接线 passkey 面。依赖缺一即拒组装(启动期红)。
func NewPasskeyService(deps PasskeyDeps) (*PasskeyService, error) {
	if deps.Manager == nil {
		return nil, errs.E(errs.CodeInternal, "api: passkey requires a credential manager")
	}
	if deps.Login == nil {
		return nil, errs.E(errs.CodeInternal, "api: passkey requires a login verifier")
	}
	if deps.Sessions == nil {
		return nil, errs.E(errs.CodeInternal, "api: passkey requires a session resolver")
	}
	if deps.Issuer == nil {
		return nil, errs.E(errs.CodeInternal, "api: passkey requires a session issuer")
	}
	if deps.Limiter == nil {
		return nil, errs.E(errs.CodeInternal,
			"api: passkey requires a rate limiter (failure accounting feeds the login alert seam; an unaccounted surface is not a deployable capability)")
	}
	if deps.Reauth == nil {
		return nil, errs.E(errs.CodeInternal,
			"api: passkey requires a reauthentication guard (credential binding without a fresh-credential proof is a session-theft persistence channel)")
	}
	now := deps.Now
	if now == nil {
		now = time.Now
	}
	s := &PasskeyService{
		manager: deps.Manager, login: deps.Login, sessions: deps.Sessions,
		issuer: deps.Issuer, limiter: deps.Limiter, alerts: deps.Alerts,
		adminRole: deps.AdminRole, reauth: deps.Reauth, now: now,
	}
	// 可选能力断言(auth.go 同款):计数器缺席 = 告警面静默关闭。
	if counter, ok := deps.Limiter.(LoginFailureCounter); ok {
		s.failureCounter = counter
	}
	return s, nil
}

// Handler 构建本面路由(管理四端点 + 登录两腿;装配把同一 Handler 挂在
// 两个前缀下,见文件头交接;未注册方法一律 405)。
func (s *PasskeyService) Handler() http.Handler {
	mux := http.NewServeMux()
	g := newSessionGate(s.sessions, s.now, "passkey")
	mux.Handle(http.MethodPost+" /api/v1/account/passkey/setup", g.session(s.handleSetup))
	mux.Handle(http.MethodPost+" /api/v1/account/passkey/enable", g.session(s.handleEnable))
	mux.Handle(http.MethodPost+" /api/v1/account/passkey/remove", g.session(s.handleRemove))
	mux.Handle(http.MethodGet+" /api/v1/account/passkeys", g.session(s.handleList))
	mux.Handle(http.MethodPost+" /api/v1/login/passkey/options", g.public(http.HandlerFunc(s.handleLoginOptions)))
	mux.Handle(http.MethodPost+" /api/v1/login/passkey/verify", g.public(http.HandlerFunc(s.handleLoginVerify)))
	return mux
}

// handleSetup 开始绑定:会话门+reauth 票(naslo-zhop)后铸 creation
// options;challenge 只进本响应,不进日志。票意图是 {}——本动词无请求
// 体,操作+目标(会话主体自己的 uid)就是完整变更意图;绑定的新鲜凭据
// 证明经仪式认领传递到 enable(文件头裁决)。
func (s *PasskeyService) handleSetup(w http.ResponseWriter, r *http.Request, p SessionPrincipal) {
	reservation, ok := reserveSensitiveMutation(w, r, s.reauth, p, ReauthOpAccountPasskeySetup, p.UID, []byte(`{}`))
	if !ok {
		return
	}
	options, err := s.manager.BeginPasskeyRegistration(p.UID, s.now())
	if err != nil {
		writeSensitiveMutationError(r.Context(), w, "passkey", s.reauth, reservation, err)
		return
	}
	if !settleSensitiveSuccess(r.Context(), w, s.reauth, reservation) {
		return
	}
	pkWriteRaw(w, http.StatusOK, options)
}

// passkeyEnableRequest 是 enable 的信封:label 是设备标签(用户可读),
// credential 是浏览器 credentials.create() 的逐字 JSON(库的解析器只认
// 这个形状——子对象原样透传,本面不改写字段)。
type passkeyEnableRequest struct {
	Label      string          `json:"label"`
	Credential json.RawMessage `json:"credential"`
}

type passkeyEnableResponse struct {
	Enabled         bool   `json:"enabled"`
	CredentialID    string `json:"credentialId"`
	CredentialEpoch int64  `json:"credentialEpoch"`
}

func (s *PasskeyService) handleEnable(w http.ResponseWriter, r *http.Request, p SessionPrincipal) {
	var req passkeyEnableRequest
	if !decodeJSON(w, r, "passkey", &req, MaxLoginBodyBytes) {
		return
	}
	if len(req.Credential) == 0 || !json.Valid(req.Credential) ||
		!strings.HasPrefix(strings.TrimSpace(string(req.Credential)), "{") {
		writeError(w, "passkey", errs.E(errs.CodeSchemaInvalid,
			"passkey: credential must be a JSON object", "field", "credential"))
		return
	}
	id, epoch, err := s.manager.FinishPasskeyRegistration(p.UID, req.Label, req.Credential, s.now())
	if err != nil {
		writeError(w, "passkey", err)
		return
	}
	// 域在提交后吊销该主体全部会话(含本请求的会话):响应照常送达,
	// 后续请求按 401 重新登录(totp.go handleEnable 同款裁决)。
	writeJSON(w, http.StatusOK, passkeyEnableResponse{
		Enabled: true, CredentialID: id, CredentialEpoch: epoch,
	})
}

// passkeyRemoveRequest 是 remove 的信封(id 是列表投影的 credentialId)。
type passkeyRemoveRequest struct {
	ID string `json:"id"`
}

type passkeyRemoveResponse struct {
	Removed         bool  `json:"removed"`
	CredentialEpoch int64 `json:"credentialEpoch"`
}

// handleRemove 移除在册 passkey(会话门+reauth 票,naslo-zhop):设备丢失
// 恢复面——不需要丢失设备在场或证明,但需要新鲜凭据证明(无票的移除是
// 会话窃取者拆受害者登录法的通道)。票绑定意图 {"id":...}(目标 = 会话
// 主体自己的 uid);代次 +1 全灭会话语义不变。
func (s *PasskeyService) handleRemove(w http.ResponseWriter, r *http.Request, p SessionPrincipal) {
	var req passkeyRemoveRequest
	intent, ok := decodeJSONCapture(w, r, "passkey", &req, MaxLoginBodyBytes)
	if !ok {
		return
	}
	reservation, ok := reserveSensitiveMutation(w, r, s.reauth, p, ReauthOpAccountPasskeyRemove, p.UID, intent)
	if !ok {
		return
	}
	epoch, err := s.manager.RemovePasskey(p.UID, req.ID, s.now())
	if err != nil {
		writeSensitiveMutationError(r.Context(), w, "passkey", s.reauth, reservation, err)
		return
	}
	if !settleSensitiveSuccess(r.Context(), w, s.reauth, reservation) {
		return
	}
	writeJSON(w, http.StatusOK, passkeyRemoveResponse{Removed: true, CredentialEpoch: epoch})
}

func (s *PasskeyService) handleList(w http.ResponseWriter, r *http.Request, p SessionPrincipal) {
	devices, err := s.manager.ListPasskeys(p.UID)
	if err != nil {
		writeError(w, "passkey", err)
		return
	}
	writeJSON(w, http.StatusOK, struct {
		Passkeys []PasskeyDevice `json:"passkeys"`
	}{Passkeys: devices})
}

// handleLoginOptions 开始断言(免会话;挑战铸造面无凭证参与)。纯 IP
// 退避前置门与 verify 面同形(naslo-9tjp3):BeginPasskeyLogin 每请求
// 落一条 synchronous(FULL) 写事务(仪式 INSERT+修剪),匿名洪泛同时是
// 写放大与控制库单写者争用——退避由断言/登录失败的既有纯 IP 键驱动,
// 不新增键空间;TTL+修剪+body 预算仍是域内诚实边界(域文件头)。
func (s *PasskeyService) handleLoginOptions(w http.ResponseWriter, r *http.Request) {
	peer := loginPeerIP(r)
	if wait := s.limiter.LoginRetryAfter("", peer, s.now()); wait > 0 {
		writeError(w, "passkey", errs.E(errs.CodeServerBusy,
			"login: too many failed attempts; retry later",
			"retryAfterSeconds", strconv.Itoa(int(math.Ceil(wait.Seconds())))))
		return
	}
	options, err := s.login.BeginPasskeyLogin(s.now())
	if err != nil {
		writeError(w, "passkey", err)
		return
	}
	pkWriteRaw(w, http.StatusOK, options)
}

// passkeyLoginVerifyRequest 是断言腿的信封:credential 是浏览器
// credentials.get() 的逐字 JSON(子对象原样透传)。
type passkeyLoginVerifyRequest struct {
	Credential json.RawMessage `json:"credential"`
}

// handleLoginVerify 验证断言并签发会话(顺序裁决见文件头)。失败记账
// 只对解析过主体的拒绝发生(域的返回契约);公开答案与口令错误逐字同形。
func (s *PasskeyService) handleLoginVerify(w http.ResponseWriter, r *http.Request) {
	var req passkeyLoginVerifyRequest
	if !decodeJSON(w, r, "passkey", &req, MaxLoginBodyBytes) {
		return
	}
	if len(req.Credential) == 0 || !json.Valid(req.Credential) ||
		!strings.HasPrefix(strings.TrimSpace(string(req.Credential)), "{") {
		writeError(w, "passkey", errs.E(errs.CodeSchemaInvalid,
			"passkey: credential must be a JSON object", "field", "credential"))
		return
	}
	peer := loginPeerIP(r)
	// (2.5) 限流门(naslo-o2bh):断言面验证前无主体可键(discoverable 请求
	// 无登录名,credential 对本面是透传字节)——唯一可前置读的键是纯 IP
	// 键(loginName="");已解析主体的失败记账因此同时喂 (主体,IP) 共享键
	// 与纯 IP 键(见失败分支)。退避未到期 → 503 SERVER_BUSY,拒绝词与
	// 口令面同形(auth.go (3) 的固定消息与 retryAfterSeconds 细节);不进
	// 域验证(ceremony 不被消耗)、不记失败——退避已由既有失败设定,被封
	// 住的尝试到不了认证。
	if wait := s.limiter.LoginRetryAfter("", peer, s.now()); wait > 0 {
		writeError(w, "passkey", errs.E(errs.CodeServerBusy,
			"login: too many failed attempts; retry later",
			"retryAfterSeconds", strconv.Itoa(int(math.Ceil(wait.Seconds())))))
		return
	}
	creds, ok, err := s.login.FinishPasskeyLogin(req.Credential, s.now())
	if err != nil {
		if creds.UID != "" {
			// 解析过主体的失败:记进该主体的限流键(passkey 失败与口令
			// 失败是同一账户上的同一类攻击信号;喂给密码面退避与告警
			// 边沿)+ 纯 IP 键(断言面下一 attempt 前置门的唯一可读键,
			// naslo-o2bh;成功清账只清共享键——纯 IP 键是 IP 级攻击态,
			// 不得被单主体成功洗掉,自然过期,60s 封顶)。未解析的失败
			// (creds 零值)无账可记。记账不改变公开答案。
			s.limiter.LoginRecordFailure(creds.Name, peer, s.now())
			s.limiter.LoginRecordFailure("", peer, s.now())
		}
		_ = ok
		if errs.Is(err, errs.CodeUnauthorized) {
			// 单一公开答案(反枚举信封;含仪式已消费/签名错/句柄未知)。
			writeError(w, "passkey", errs.E(errs.CodeUnauthorized, "login: invalid credentials"))
			return
		}
		// 基础设施/存储完整性事实:typed 透传(诚实降级,不折成凭据错)。
		writeError(w, "passkey", err)
		return
	}
	if !ok {
		writeError(w, "passkey", errs.E(errs.CodeUnauthorized, "login: invalid credentials"))
		return
	}
	// 会话签发(D-20 在域 Issue 内:铸造权威态前先查主体权威)。失败
	// typed 透传,不动限流账(auth.go 裁决 (5) 同款)。
	// 主体角色事实(naslo-8rqx,auth.go 裁决 (4.6) 同款):口令等价物
	// (断言)已证、主体身份成立,读产品角色供响应投影;读失败 typed
	// 透传,不签会话、不动限流账。nil 角色源 = 不投影。
	var roleWord string
	if s.adminRole != nil {
		admin, err := s.adminRole(r.Context(), creds.UID)
		if err != nil {
			writeError(w, "passkey", err)
			return
		}
		roleWord = productRoleWord(admin)
	}
	raw, err := s.issuer.IssueSession(creds.UID, creds.CredentialEpoch, s.now())
	if err != nil {
		writeError(w, "passkey", err)
		return
	}
	// 成功清账前读窗口失败数:异常登录告警的事实边沿(hm4.2 原样复用,
	// login_alert.go 契约;告警是旁观者,发射失败只记日志)。计数器缺席
	// 时告警面静默关闭(构造期断言)。
	if s.alerts != nil && s.failureCounter != nil {
		if n := s.failureCounter.LoginFailuresInWindow(creds.Name, peer, s.now()); n > 0 {
			fact := LoginAlertFact{
				LoginName:     creds.Name,
				PrincipalUID:  creds.UID,
				PrincipalName: creds.Name,
				PeerIP:        peer,
				FailureCount:  n,
				At:            s.now(),
			}
			if err := s.alerts.LoginAlert(fact); err != nil {
				log.Printf("api: passkey login alert not published (login=%q peer=%s): %v",
					creds.Name, peer, err)
			}
		}
	}
	s.limiter.LoginRecordSuccess(creds.Name, peer)
	// CSRF 双签发(f10 签发点纪律;auth.go 裁决 (7))。铸造失败整体放弃
	// 本次会话建立——绝不签发「有会话、无 CSRF cookie」的死锁态。
	if err := IssueCSRFCookie(w); err != nil {
		writeError(w, "passkey", err)
		return
	}
	// 双 cookie 形状与密码登录逐字同(auth.go 裁决 (8))。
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

func pkWriteRaw(w http.ResponseWriter, statusCode int, raw json.RawMessage) {
	if !json.Valid(raw) {
		writeJSON(w, http.StatusInternalServerError,
			errs.E(errs.CodeInternal, "passkey: options encoding failed").Envelope())
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(statusCode)
	_, _ = w.Write(raw)
}
