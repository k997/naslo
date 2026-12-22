package api

// certs.go — NAS 自身 TLS 证书服务的传输面（naslo-hm4.1，architecture.md
// §12："TLS 只服务 NAS 自身；自签证书需客户端信任处理，不能反向要求 Core
// 建证书中心"；02-requirements §19；票面验收：自签安装后 HTTPS 可用、
// 浏览器信任路径有明确引导、HTTP 不再强制）。
//
// 依赖方向（archtest 规则 (b)/(e)，status.go/bundle.go 同模式）：api 是
// 公共设施，不 import internal/domain/certs；代际事实经 CertStore 消费者
// 小接口进入，装配（cmd/nasd）在域 Store 之上投影。typed 拒绝逐字透传，
// 响应只走 errs 信封。
//
// 面与形状：
//   - GET  /api/v1/certs          ACTIVE 身份 + retained 代际 + 信任引导；
//   - POST /api/v1/certs/self-signed  铸新自签代并晋升（轮换）；
//   - POST /api/v1/certs/import       导入候选（叶子级准入在域）；
//   - POST /api/v1/certs/rollback     显式回滚到保留材料。
//
// 诚实边界（不因有 HTTP 面而改写）：
//   - 写应答返回的是晋升后重新读回的盘上状态（域的写后必观察），不是
//     "运行中的服务已加载新材料"的断言——无进程内 reload 的本 build 里
//     新材料重启后生效，serving 侧的观察属装配面；
//   - 信任引导只陈述 NAS 侧可核验的事实（指纹/有效期/SAN/来源）与操作
//     者在客户端的动作路径；NAS 不能把信任装进浏览器/客户端 OS 信任库，
//     不提供证书下载面，不做 ACME——这些是 doc.go（域）记录的产品边界，
//     本面逐字继承，不承诺做不到的分发。
//
// 面内纪律（identity-security.md §4）：会话门复用 SessionCookieName +
// SessionResolver 既有模式；全部端点再过注入的 CertAuthorizer（装配接
// RBAC 事实；nil 构造参数是装配错误，不默认放行）。CSRF 由装配层既有
// CSRFMiddleware 包裹本 mux（setup/files 同姿势，POST 是 unsafe 方法）。
// 读写管道是本面私有副本（bundle.go 同款姿势：不与并行改动中的既有文件
// 共享非导出符号）。

import (
	"context"
	"net/http"
	"strings"
	"time"

	"naslo/internal/errs"
)

// MaxCertsBodyBytes 是导入请求体预算：一张叶子证书链加私钥的 PEM
// （EC/RSA-2048 级别合计几 KiB）余量充足；64 KiB 通用档原样适用。
const MaxCertsBodyBytes = 64 << 10

// CertIdentity 是一次证书身份的传输投影（域 Identity 的逐字段投影，cmd
// 适配器完成；nil 永不出现在写路径应答里——写应答必是晋升后读回的身份）。
type CertIdentity struct {
	Fingerprint string   `json:"fingerprint"`
	Subject     string   `json:"subject"`
	DNSNames    []string `json:"dnsNames"`
	IPAddresses []string `json:"ipAddresses"`
	NotBefore   string   `json:"notBefore"`
	NotAfter    string   `json:"notAfter"`
	SelfSigned  bool     `json:"selfSigned"`
	Source      string   `json:"source"`
	// Generation 为空 = 初始对（从未轮换过的实例），json 省略。
	Generation string `json:"generation,omitempty"`
	// Expired 由投影方按当下时间判定，读面不要求客户端自行比钟。
	Expired bool `json:"expired"`
}

// CertGeneration 是 retained 代际列表的一行；Problem 非空 = 该代际不可
// 加载（列表诚实呈现，不静默隐藏）。
type CertGeneration struct {
	ID          string `json:"id"`
	Fingerprint string `json:"fingerprint,omitempty"`
	NotAfter    string `json:"notAfter,omitempty"`
	Problem     string `json:"problem,omitempty"`
}

// CertState 是证书存储的一次观察投影。Present=false = 实例尚无材料
// （合法缺席，Active 为 null，不是错误）。
type CertState struct {
	Present    bool             `json:"present"`
	Active     *CertIdentity    `json:"active"`
	Retained   []CertGeneration `json:"retained"`
	HasPointer bool             `json:"hasPointer"`
}

// CertTrustGuidance 是自签信任路径的引导投影（票面"浏览器信任路径有
// 明确引导"）。Steps 是产品级动作事实，措辞归本面；Web 端负责 i18n。
type CertTrustGuidance struct {
	SelfSigned  bool     `json:"selfSigned"`
	Fingerprint string   `json:"fingerprint,omitempty"`
	Steps       []string `json:"steps"`
}

// CertStore 是本面的消费者小接口：返回值即投影（装配适配器在域 Store
// 之上投影 Identity/State → DTO，并在真实持久化边界发射 §12 的 cert.*
// 审计——actor 是发起写动词的会话主体 UID，审计行的 actor；naslo-i7ou.5）。
// typed 拒绝逐字透传。
type CertStore interface {
	Inspect(ctx context.Context) (CertState, error)
	RotateSelfSigned(ctx context.Context, actor string) (CertState, error)
	Import(ctx context.Context, actor string, certificatePEM, privateKeyPEM []byte) (CertState, error)
	Rollback(ctx context.Context, actor, target string) (CertState, error)
}

// CertAuthorizer 是管理授权门（"证书轮换/导入是管理动作"）：装配接
// RBAC 事实（如 admin-only），返回 typed 拒绝逐字透传。nil 构造参数是
// 装配错误——没有授权门的证书写面不允许存在。
type CertAuthorizer func(principal SessionPrincipal) error

// CertDeps 是装配注入面。
type CertDeps struct {
	Store     CertStore
	Sessions  SessionResolver
	Authorize CertAuthorizer
	// Reauth 是三个写动词的 5 分钟单次步升守卫(naslo-s1ynj 件2,
	// identity_admin.go reserveSensitiveMutation 同形状):rotate/import/
	// rollback 替换 NAS 自身 TLS 服务端身份,与凭据变更族同敏感级——
	// 角色门只裁「谁能做」,步升才证明「此刻由本人授权了这次具体变更」。
	// nil = 三写动词在请求面 typed 拒绝(fail-closed,
	// reserveSensitiveMutation 的缺席守卫形状),GET 读面不受影响;缺口
	// 在请求面诚实显形,绝不静默降级成「仅角色门」。生产装配必须注入
	// (managercore wiring 的接线缺口在装配侧收口)。
	Reauth ReauthProtector
	Now    func() time.Time // nil → time.Now
}

// certsReauthTarget 是三个写动词的票目标键:NAS 自身 TLS 身份,与 §12
// cert.* 审计行的固定 scope 词 nas:tls 同源(审计与票绑定的是同一对象)。
const certsReauthTarget = "nas:tls"

// CertService 服务 /api/v1/certs。
type CertService struct {
	store     CertStore
	sessions  SessionResolver
	authorize CertAuthorizer
	reauth    ReauthProtector
	now       func() time.Time
}

// NewCertService 接线证书面。Store、Sessions、Authorize 全部必填
// （fail-open 禁止）。Reauth 为 nil 时三写动词在请求面 typed 拒绝
// (见 CertDeps.Reauth)。
func NewCertService(deps CertDeps) (*CertService, error) {
	if deps.Store == nil {
		return nil, errs.E(errs.CodeInternal, "api: certs requires a store")
	}
	if deps.Sessions == nil {
		return nil, errs.E(errs.CodeInternal, "api: certs requires a session resolver")
	}
	if deps.Authorize == nil {
		return nil, errs.E(errs.CodeInternal, "api: certs requires an authorizer")
	}
	now := deps.Now
	if now == nil {
		now = time.Now
	}
	return &CertService{store: deps.Store, sessions: deps.Sessions, authorize: deps.Authorize, reauth: deps.Reauth, now: now}, nil
}

// Handler 构建本面路由。方法+路径模式让未注册方法一律 405。
func (s *CertService) Handler() http.Handler {
	mux := http.NewServeMux()
	g := newSessionGate(s.sessions, s.now, "certs")
	mux.Handle("GET /api/v1/certs", g.admin(principalAdmin(s.authorize), s.handleGet))
	mux.Handle("POST /api/v1/certs/self-signed", g.admin(principalAdmin(s.authorize), s.handleRotate))
	mux.Handle("POST /api/v1/certs/import", g.admin(principalAdmin(s.authorize), s.handleImport))
	mux.Handle("POST /api/v1/certs/rollback", g.admin(principalAdmin(s.authorize), s.handleRollback))
	return mux
}

// handleGet 是读面：观察状态 + 信任引导（引导按 ACTIVE 身份的来源事实
// 组合；缺席也有诚实的一行——材料在 HTTPS 监听首启时铸造）。
func (s *CertService) handleGet(w http.ResponseWriter, r *http.Request, _ SessionPrincipal) {
	state, err := s.store.Inspect(r.Context())
	if err != nil {
		writeError(w, "certs", err)
		return
	}
	writeJSON(w, http.StatusOK, s.view(state))
}

// handleRotate 铸新自签代并晋升。三个写动词先过步升守卫
// (reserveSensitiveMutation,naslo-s1ynj 件2):无票 typed 428,store 在
// 票预订之后才可触达;结局决定票的归宿——成功消费,typed 拒绝按其契约
// 证明零副作用消费,其余挂起等观察。无体动词的意图恒 {}(与 identity
// invalidate 同形)。应答是晋升后读回的状态（写后必观察）。
// 会话主体 UID 随行进审计（cert.rotate 的 actor）。
func (s *CertService) handleRotate(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	reservation, ok := reserveSensitiveMutation(w, r, s.reauth, principal, ReauthOpCertRotate, certsReauthTarget, []byte(`{}`))
	if !ok {
		return
	}
	state, err := s.store.RotateSelfSigned(r.Context(), principal.UID)
	if err != nil {
		writeSensitiveMutationError(r.Context(), w, "certs", s.reauth, reservation, err)
		return
	}
	if !settleSensitiveSuccess(r.Context(), w, s.reauth, reservation) {
		return
	}
	writeJSON(w, http.StatusOK, s.view(state))
}

type certsImportRequest struct {
	CertificatePEM string `json:"certificatePem"`
	PrivateKeyPEM  string `json:"privateKeyPem"`
}

// handleImport 校验请求形状后交给域准入。意图绑定完整请求体(SMB 凭据
// 供给同形状):票绑的是「这批具体材料」,台账只落 HMAC 摘要,PEM 永不
// 进日志、错误消息、应答或持久行。私钥材料只经内存传给域,永不进日志、
// 错误消息、应答或审计 details（cert.import 只记代际/公开指纹/来源）。
func (s *CertService) handleImport(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	var req certsImportRequest
	intent, ok := decodeJSONCapture(w, r, "certs", &req, MaxCertsBodyBytes)
	if !ok {
		return
	}
	if strings.TrimSpace(req.CertificatePEM) == "" {
		writeError(w, "certs", errs.E(errs.CodeSchemaInvalid, "certs: certificatePem is required", "field", "certificatePem"))
		return
	}
	if strings.TrimSpace(req.PrivateKeyPEM) == "" {
		writeError(w, "certs", errs.E(errs.CodeSchemaInvalid, "certs: privateKeyPem is required", "field", "privateKeyPem"))
		return
	}
	reservation, ok := reserveSensitiveMutation(w, r, s.reauth, principal, ReauthOpCertImport, certsReauthTarget, intent)
	if !ok {
		return
	}
	state, err := s.store.Import(r.Context(), principal.UID, []byte(req.CertificatePEM), []byte(req.PrivateKeyPEM))
	if err != nil {
		writeSensitiveMutationError(r.Context(), w, "certs", s.reauth, reservation, err)
		return
	}
	if !settleSensitiveSuccess(r.Context(), w, s.reauth, reservation) {
		return
	}
	writeJSON(w, http.StatusOK, s.view(state))
}

// RollbackTargetInitial 是回滚到初始自签对的保留目标词（域词汇原样暴露）。
const RollbackTargetInitial = "initial"

type certsRollbackRequest struct {
	Target string `json:"target"`
}

// handleRollback 显式回滚。形状拒绝(空/超长目标)先于取票——结构上
// 注定失败的写不消耗票。目标形态只在边界查空与长度；unknown/损坏等
// 语义拒绝是域的 typed 词汇（NOT_FOUND / CERT_MATERIAL_INVALID /
// SCHEMA_INVALID），逐字透传(经写面错误结算:确定性拒绝消费票)。意图
// 绑定请求体(目标代际词)。会话主体 UID 随行进审计（cert.rollback
// 的 actor）。
func (s *CertService) handleRollback(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	var req certsRollbackRequest
	intent, ok := decodeJSONCapture(w, r, "certs", &req, MaxCertsBodyBytes)
	if !ok {
		return
	}
	target := strings.TrimSpace(req.Target)
	if target == "" || len(target) > 128 {
		writeError(w, "certs", errs.E(errs.CodeSchemaInvalid,
			"certs: target must be \"initial\" or a retained generation id", "field", "target"))
		return
	}
	reservation, ok := reserveSensitiveMutation(w, r, s.reauth, principal, ReauthOpCertRollback, certsReauthTarget, intent)
	if !ok {
		return
	}
	state, err := s.store.Rollback(r.Context(), principal.UID, target)
	if err != nil {
		writeSensitiveMutationError(r.Context(), w, "certs", s.reauth, reservation, err)
		return
	}
	if !settleSensitiveSuccess(r.Context(), w, s.reauth, reservation) {
		return
	}
	writeJSON(w, http.StatusOK, s.view(state))
}

// view 组装应答投影：状态 + 按 ACTIVE 身份事实组合的信任引导。
func (s *CertService) view(state CertState) struct {
	Present    bool               `json:"present"`
	Active     *CertIdentity      `json:"active"`
	Retained   []CertGeneration   `json:"retained"`
	HasPointer bool               `json:"hasPointer"`
	Trust      *CertTrustGuidance `json:"trust"`
} {
	out := struct {
		Present    bool               `json:"present"`
		Active     *CertIdentity      `json:"active"`
		Retained   []CertGeneration   `json:"retained"`
		HasPointer bool               `json:"hasPointer"`
		Trust      *CertTrustGuidance `json:"trust"`
	}{Present: state.Present, Active: state.Active, Retained: state.Retained, HasPointer: state.HasPointer}
	if out.Retained == nil {
		out.Retained = []CertGeneration{}
	}
	out.Trust = s.trustGuidance(state.Active)
	return out
}

// trustGuidance 是信任路径的引导组合（票面验收的"明确引导"）。边界逐字
// 陈述：NAS 不向客户端分发信任（做不到的不承诺），指纹是操作者带外核对
// 的锚，长期消除警告的路径是导入客户端已信任的证书。
func (s *CertService) trustGuidance(active *CertIdentity) *CertTrustGuidance {
	g := &CertTrustGuidance{Steps: []string{}}
	if active == nil {
		g.Steps = append(g.Steps,
			"No TLS material exists yet; the initial self-signed certificate is minted when the HTTPS listener first boots.",
		)
		return g
	}
	g.SelfSigned = active.SelfSigned
	g.Fingerprint = active.Fingerprint
	if active.SelfSigned {
		g.Steps = append(g.Steps,
			"Verify this fingerprint against the SHA-256 fingerprint printed on the NAS console at boot (out-of-band); trust only an exact match.",
			"Browsers will warn on first visit; after verifying the fingerprint, add a per-browser exception or install this certificate into the client OS trust store.",
			"The NAS cannot install trust onto client devices; trusting each client is an operator step.",
			"To remove warnings long-term, import a certificate your clients already trust (POST /api/v1/certs/import); ACME enrollment is not provided.",
		)
		return g
	}
	g.Steps = append(g.Steps,
		"The active certificate was imported; its trust follows the issuer that signed it.",
		"Verify client trust against that issuer out-of-band; the NAS does not distribute trust to clients.",
	)
	return g
}
