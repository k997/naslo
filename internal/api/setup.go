package api

// Setup wizard HTTP surface (naslo-2j9, architecture.md §13 首装向导):
// bootstrap token validation + administrator establishment, then NAS name,
// timezone and network confirmation (manager 部署;naslo-w7pju 部署矩阵
// 修正——core-only 不问),storage discovery and the optional storage
// space quick-create (naslo-d3z.7, setup_storage_space.go) — every step
// after bootstrap is skippable and the wizard completes on defaults.
//
// Dependency direction (archtest rule (b)/(e): api is 公共设施 and must
// not import domain/sqlite/providers/platform): this file consumes the
// domain through consumer-side small interfaces — BootstrapIssuer,
// SessionResolver, StorageProber — implemented by adapters the assembly
// (cmd/nasd) wires over internal/domain/identity/auth, the bootstrap
// service, and internal/platform/hw. Handlers never receive raw domain
// types: BootstrapOutcome.SessionToken exists only to be placed in the
// session cookie and is never serialized into a response body.
//
// Transport discipline (docs/lessons/identity-security.md §4, the parts
// this surface owes): JSON through jsonx.DecodeStrict (unknown fields and
// duplicate keys rejected as SCHEMA_INVALID), timestamps through
// jsonx.FormatTime, HTTP statuses exclusively from errs.Code.HTTPStatus()
// with the {"error":{...}} envelope, layered body limit (64 KiB generic,
// 413 reports the effective value), session cookies Secure + HttpOnly +
// SameSite=Strict, and one public answer shape for every rejection (the
// token is never echoed; refusal messages never distinguish consumed from
// expired — the domain's single UNAUTHORIZED answer is carried verbatim).

import (
	"context"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"naslo/internal/errs"
	"naslo/internal/jsonx"
)

// SessionCookieName is the wizard's session cookie. It is scoped to
// /api/v1: the wizard's session is established BY the bootstrap token and
// lives only to drive the remaining wizard steps.
const SessionCookieName = "naslo_session"

// cookieMaxAge bounds the wizard cookie's client-side lifetime. It mirrors
// the domain's absolute session lifetime (12h): the server-side idle/
// absolute gates remain the authority, the cookie expiry is the courtesy
// expiry the client honors.
const cookieMaxAge = 12 * time.Hour

// MaxSetupBodyBytes is the request body budget for every setup endpoint
// (generic 64 KiB tier, identity-security.md §4 分层 body limit).
const MaxSetupBodyBytes = 64 << 10

// bootstrapTokenShape is the minted bootstrap token form: 64 lowercase hex
// characters (32 CSPRNG bytes, ids.NewHex). A token that cannot match any
// minted token is refused at the schema edge (422) — it can never be a
// live credential, and refusing it here costs the store nothing.
var bootstrapTokenShape = regexp.MustCompile(`^[0-9a-f]{64}$`)

// Bootstrap paths echo the domain's classification (bootstrap.TargetAbsent
// / TargetEstablished) in wire vocabulary.
const (
	BootstrapPathFirstInstall  = "FIRST_INSTALL"
	BootstrapPathAdoptExisting = "ADOPT_EXISTED"
)

// BootstrapOutcome is the domain bootstrap service's answer, projected to
// the wire vocabulary. SessionToken is the raw bearer session token:
// consumed only by the Set-Cookie, never JSON-serialized.
type BootstrapOutcome struct {
	Path         string // BootstrapPathFirstInstall | BootstrapPathAdoptExisting
	UID          string
	Name         string
	SessionToken string `json:"-"`
}

// BootstrapIssuer is the consumer-side view of the domain bootstrap
// service (internal/domain/identity/bootstrap.Service.Complete). The
// assembly adapter maps the domain's Outcome onto BootstrapOutcome and
// carries the typed errors through verbatim.
type BootstrapIssuer interface {
	Complete(ctx context.Context, token, password string) (BootstrapOutcome, error)
}

// SessionPrincipal identifies the authenticated actor behind a wizard
// request.
type SessionPrincipal struct {
	UID  string
	Name string
}

// SessionResolver is the consumer-side view of session authentication
// (auth.SessionStore.Resolve narrowed to the fields this surface reads).
// The assembly adapter performs the type projection; typed refusals
// (UNAUTHORIZED for invalid sessions, INTERNAL for fail-closed authority
// reads) flow through.
type SessionResolver interface {
	ResolveSession(rawToken string, now time.Time) (SessionPrincipal, error)
}

// StorageDevice is one discoverable block device in the wizard's storage
// discovery step, projected from the hardware observation (the assembly
// adapter maps hw.DeviceNode-shaped facts into this DTO; the api layer
// never sees hw types).
type StorageDevice struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Type       string `json:"type"`
	SizeBytes  int64  `json:"sizeBytes"`
	Model      string `json:"model,omitempty"`
	Filesystem string `json:"filesystem,omitempty"`
	Mounted    bool   `json:"mounted"`
}

// StorageProber is the consumer-side view of storage discovery. A nil
// prober (not wired) makes GET /api/v1/setup/storage answer 501 — the
// wizard's storage step stays skippable.
type StorageProber interface {
	DiscoverStorage(ctx context.Context) ([]StorageDevice, error)
}

// StepSource distinguishes an operator-set value, an explicit skip, and a
// default applied at completion — the wizard's honesty ledger: recorded
// facts, explicit refusals to choose, and fallbacks never wear the same
// face.
type StepSource string

const (
	StepSourceSet     StepSource = "SET"
	StepSourceSkipped StepSource = "SKIPPED"
	StepSourceDefault StepSource = "DEFAULT"
)

// Step is one wizard step's recorded answer.
type Step struct {
	Source StepSource `json:"source"`
	Value  string     `json:"value,omitempty"`
}

// NetworkStep records the network confirmation: an operator-confirmed
// mode (and address when one was supplied).
type NetworkStep struct {
	Source  StepSource `json:"source"`
	Mode    string     `json:"mode,omitempty"`
	Address string     `json:"address,omitempty"`
}

// StorageStep records the storage discovery answer: a chosen device id
// (validated against the hardware observation) or the skip.
type StorageStep struct {
	Source   StepSource `json:"source"`
	DeviceID string     `json:"deviceId,omitempty"`
}

// Wizard bootstrap states.
const (
	BootstrapStatePending     = "PENDING"
	BootstrapStateEstablished = "ESTABLISHED"
	BootstrapStateAdopted     = "ADOPTED"
)

// Wizard defaults applied to SKIPPED steps at completion (the 全跳过 path:
// a wizard whose every step was skipped still produces a usable, fully
// recorded configuration).
const (
	DefaultNASName  = "nas"
	DefaultTimezone = "UTC"
	DefaultNetMode  = "unconfirmed"
)

// Wizard step keys projected on SetupState.UnavailableSteps (naslo-7unim).
// `users` is the one section with no state field — it records nothing
// (discovery + explicit import only); the others mirror the state
// document's field names exactly, so one word names one step on both
// faces. timezone/network 回归为 manager 条件步(naslo-w7pju 部署矩阵:
// 2026-11-11 用户裁决——时区/网络仅在启用 Manager 的部署询问,core-only
// 裁剪;推翻 naslo-39jx1 的全形态移除)。
const (
	WizardStepTimezone     = "timezone"
	WizardStepNetwork      = "network"
	WizardStepStorage      = "storage"
	WizardStepStorageSpace = "storageSpace"
	WizardStepUsers        = "users"
)

// SetupState is the wizard's durable state document.
type SetupState struct {
	Bootstrap string `json:"bootstrap"`
	AdminUID  string `json:"adminUid,omitempty"`
	AdminName string `json:"adminName,omitempty"`
	// Role 是「本次回答的调用方」的产品角色投影(naslo-8rqx):普通
	// 用户=USER、管理员=ADMIN(词汇镜像 identity.RoleAdmin/RoleUser,
	// 两值,api 不 import domain)。这是逐请求的会话事实,不是向导状态
	// 文档的事实——只由 stateForCaller 在响应投影路径上写入,永不被
	// 持久化(每次 Load 都读到空串;omitempty 使落盘形状不含该字段)。
	// GET /api/v1/setup 是 web boot 探测(router probeSetup)的会话/状态
	// 读面:前端据此裁剪 Settings 的管理入口可见集合(§11.1 授权先决定
	// 可见集合),后端每请求的门仍是权威。
	Role string `json:"role,omitempty"`
	// ManagerPlane 是「本部署提供 Manager 面」的装配事实投影(naslo-q0k1t
	// 存储单一入口):存储空间步在两种部署形态都在场,其形状由它表达——
	// true = 全目标(goal 选择 + 方案 + 创建 + 既有目录登记);false =
	// 仅既有目录登记(root registry 是 Core 原生面,plan/create 不存在)。
	// 与 Role/UnavailableSteps 同纪律:逐请求写入、永不落盘(每次 Load
	// 都读到 nil;指针 + omitempty 使落盘形状不含该字段——false 是有意义的
	// 裁剪事实,不能用值 bool 的 omitempty,那会把 core-only 的 false 吞掉,
	// 令消费方无法区分「core-only」与「旧二进制未投影」)。缺失(旧二进制
	// /未投影)按 true 回落——投影出现前的所有部署都带 Manager 面,与
	// unavailableSteps 缺失→空集=全可用同一姿势,零回归。
	ManagerPlane *bool `json:"managerPlane,omitempty"`
	// UnavailableSteps 是本部署不提供的步骤键(naslo-7unim;architecture.md
	// §13「网络、存储池、协议共享及其他高权限设置仅在启用 Manager 时
	// 出现」)。与 Role 同纪律:逐请求的装配事实投影,不是向导状态文档的
	// 事实——只由 stateForCaller 在响应投影路径上写入,永不被持久化
	// (每次 Load 都读到空;omitempty 使落盘形状不含该字段)。缺失(旧
	// 二进制/未投影)= 空集,消费方按「全部步骤可用」回落。
	//
	// 词汇是 SetupState 自己的字段名(network|storage|storageSpace|users):
	// 一个步骤一个词,不另立第三套命名。被裁的步骤既不进完成门的缺项
	// 检查,也不在完成时被记账——"本部署没问过"与"操作者跳过"是两个
	// 事实,绝不共用 SKIPPED 那张脸。
	UnavailableSteps []string `json:"unavailableSteps,omitempty"`
	NASName          Step     `json:"nasName"`
	// Timezone / Network 是 manager 条件步(naslo-w7pju 部署矩阵):仅在
	// 启用 Manager 的部署询问与作答;core-only 落 unavailableSteps,状态
	// 字段零值不写,完成门不问。旧装机已记录的事实原样保留(纪律 8)。
	Timezone     Step             `json:"timezone"`
	Network      NetworkStep      `json:"network"`
	Storage      StorageStep      `json:"storage"`
	StorageSpace StorageSpaceStep `json:"storageSpace"`
	Completed    bool             `json:"completed"`
	CompletedAt  string           `json:"completedAt,omitempty"`
	UpdatedAt    string           `json:"updatedAt"`
}

// SetupDeps carries the injected consumer surfaces; assembly supplies
// every one of them in production.
type SetupDeps struct {
	Bootstrap BootstrapIssuer
	Sessions  SessionResolver
	Storage   StorageProber       // nil: discovery answers 501, step stays skippable
	Spaces    StorageSpaceSurface // nil: quick-create record's observe leg answers 501, step stays skippable
	// NoManagerPlane 声明本部署不提供可选 NAS Manager 面(/api/v1/manager/*
	// 命名空间缺席;architecture.md §1.1/§13)。它决定 §13「网络、存储池、
	// 协议共享及其他高权限设置仅在启用 Manager 时出现」在向导里的落点
	// (naslo-7unim):Manager 缺席时网络确认、存储空间快创与本地用户导入
	// 三个步骤的前端面在结构上不可达(前两者的 plan/create 与后者的
	// host-users 面只挂在 managercore),渲染它们是必然失败的按钮。
	//
	// 缺席必须显式声明(词汇与 HarnessConfig.NoManager 同形):零值 =
	// 有 Manager = 既有全量向导,所以漏注入回落的是改动前的行为,不会
	// 悄悄裁掉一个真实存在的能力。这是装配事实,不是探测——与
	// capabilities 面 manager 行同源。
	NoManagerPlane bool
	// AdminRole is the consumer-side view of the product-role fact
	// (principal_roles 逐次读,不缓存;与 cmd/nasd 管理门同源)。向导状态
	// 文档记录管理员身份(naslo-w1n3):非 admin 会话的回答剥除 adminUid/
	// adminName。三态由形状自证:(true,nil) admin → 全量状态;(false,nil)
	// 其它主体 → 剥除后的状态;err = 权威读失败 → typed 拒绝(fail-closed,
	// 绝不把读失败折成「非管理员」或「管理员」继续答)。必注入(构造期
	// nil 拒绝——audit/authorize 同裁决:正确性挂件不是可选功能)。
	AdminRole func(ctx context.Context, uid string) (bool, error)
	Dir       string // state directory for setup.json
	Now       func() time.Time
}

// SetupService serves /api/v1/setup.
type SetupService struct {
	bootstrap      BootstrapIssuer
	sessions       SessionResolver
	storage        StorageProber
	spaces         StorageSpaceSurface
	noManagerPlane bool
	adminRole      func(ctx context.Context, uid string) (bool, error)
	state          *SetupStateStore
	now            func() time.Time
}

// NewSetupService wires the wizard. Bootstrap, Sessions and AdminRole are
// required: a wizard that cannot authenticate its operator is not a wizard,
// and a state face that cannot tell the operator from other principals
// leaks the administrator identity (naslo-w1n3).
func NewSetupService(deps SetupDeps) (*SetupService, error) {
	if deps.Bootstrap == nil {
		return nil, errs.E(errs.CodeInternal, "api: setup requires a bootstrap issuer")
	}
	if deps.Sessions == nil {
		return nil, errs.E(errs.CodeInternal, "api: setup requires a session resolver")
	}
	if deps.AdminRole == nil {
		return nil, errs.E(errs.CodeInternal, "api: setup requires an admin role gate")
	}
	state, err := NewSetupStateStore(deps.Dir)
	if err != nil {
		return nil, err
	}
	now := deps.Now
	if now == nil {
		now = time.Now
	}
	return &SetupService{
		bootstrap:      deps.Bootstrap,
		sessions:       deps.Sessions,
		storage:        deps.Storage,
		spaces:         deps.Spaces,
		noManagerPlane: deps.NoManagerPlane,
		adminRole:      deps.AdminRole,
		state:          state,
		now:            now,
	}, nil
}

// unavailableSteps 返回本部署不提供的向导步骤键(naslo-7unim)。判据全部
// 是装配事实,不做探测:
//
//   - timezone / network / users 的前端面只在 Manager 命名空间下存在
//     (naslo-w7pju 部署矩阵:时区/网络仅在启用 Manager 的部署询问——
//     2026-11-11 用户裁决;host-users 的观察导入本就只在 managercore),
//     Manager 缺席时它们落 typed 404——§13 把这些「高权限设置」明确划
//     归「仅在启用 Manager 时出现」;
//   - storage 的发现腿由 StorageProber 的在场与否决定(既有诚实缺席形态
//     501),未注入即本部署不提供设备发现——这条不看 Manager,因为发现
//     腿本身是 Core 侧的消费者接口,与网络/共享的管理面不是一回事。
//
// storageSpace 不在此列(naslo-q0k1t 存储单一入口,2026-11-11 用户裁决:
// 首装的存储面只有一个入口):存储空间步在两种部署形态都在场——core-only
// 仅既有目录登记(root registry 是 Core 原生面),manager 全目标;步的
// 「形状」由 ManagerPlane 投影表达,不由「步的缺席」表达。
func (s *SetupService) unavailableSteps() []string {
	var steps []string
	if s.storage == nil {
		steps = append(steps, WizardStepStorage)
	}
	if s.noManagerPlane {
		steps = append(steps, WizardStepTimezone, WizardStepNetwork, WizardStepUsers)
	}
	return steps
}

// stepUnavailable 报告某个向导步骤是否落在本部署的缺席集合里。
func (s *SetupService) stepUnavailable(key string) bool {
	for _, k := range s.unavailableSteps() {
		if k == key {
			return true
		}
	}
	return false
}

// requireWizardStarted 是向导状态门(会话门之后、handler 之前):向导状态
// 文档读取失败 typed 拒绝;bootstrap 仍未完成 428(与收敛前 guard 的
// session → state → pending 次序逐字同形,前半在 sessionGate)。
func (s *SetupService) requireWizardStarted(next sessionHandler) sessionHandler {
	return func(w http.ResponseWriter, r *http.Request, p SessionPrincipal) {
		st, err := s.state.Load()
		if err != nil {
			writeError(w, "setup", err)
			return
		}
		if st.Bootstrap == BootstrapStatePending {
			writeError(w, "setup", errs.E(errs.CodePreconditionRequired,
				"setup: complete the bootstrap step before running the wizard"))
			return
		}
		next(w, r, p)
	}
}

// requireAdminRole 是向导写步骤的 admin 角色门(naslo-o7qc):适配注入的
// AdminRole 三态事实到路由级 adminGate 形状(identityAdminAuthorize/
// contextAdmin 同款闭包形状,装配注入已在构造期)。三态裁决与
// stateForCaller 同源:读失败 typed 拒绝(fail-closed,绝不折成「非管理
// 员」继续),非 admin PERMISSION_DENIED。挂载次序 = 会话门 → 角色门 →
// 向导状态门(admin_gate_test.go 全族次序裁决);读面(GET 状态)与
// bootstrap/public-state 不收门;存储发现读面在向导完成后按 naslo-semx1
// 腿⑦收口(428,与写面同款——handler 内裁决)。
func (s *SetupService) requireAdminRole(r *http.Request, p SessionPrincipal) error {
	admin, err := s.adminRole(r.Context(), p.UID)
	if err != nil {
		return err
	}
	if !admin {
		return errs.E(errs.CodePermissionDenied,
			"setup: wizard write steps require the admin role", "principal", p.UID)
	}
	return nil
}

// Handler builds the wizard's routing. Go's method+path patterns answer
// wrong-method requests with 405 for every registered path.
func (s *SetupService) Handler() http.Handler {
	mux := http.NewServeMux()
	g := newSessionGate(s.sessions, s.now, "setup").withAuthMessage("setup: wizard session required")
	// 向导写步骤统一走会话门 → admin 角色门 → 向导状态门(naslo-o7qc;
	// reauth.go 同款 admin 组合形状)。
	admin := func(next sessionHandler) http.Handler { return g.admin(s.requireAdminRole, next) }
	mux.Handle("POST /api/v1/setup/bootstrap", g.public(http.HandlerFunc(s.handleBootstrap)))
	mux.Handle("GET /api/v1/setup", g.session(s.requireWizardStarted(s.handleGet)))
	// Anonymous by design (naslo-fwob): the wizard-first probe must answer
	// before any session exists; the body stays a single boolean.
	mux.Handle("GET /api/v1/setup/public-state", g.public(http.HandlerFunc(s.handlePublicState)))
	mux.Handle("POST /api/v1/setup/nas", admin(s.requireWizardStarted(s.handleNAS)))
	mux.Handle("POST /api/v1/setup/timezone", admin(s.requireWizardStarted(s.handleTimezone)))
	mux.Handle("POST /api/v1/setup/network", admin(s.requireWizardStarted(s.handleNetwork)))
	mux.Handle("GET /api/v1/setup/storage", g.session(s.requireWizardStarted(s.handleStorageList)))
	mux.Handle("POST /api/v1/setup/storage", admin(s.requireWizardStarted(s.handleStorageChoose)))
	mux.Handle("POST /api/v1/setup/storage-space", admin(s.requireWizardStarted(s.handleStorageSpace)))
	mux.Handle("POST /api/v1/setup/complete", admin(s.requireWizardStarted(s.handleComplete)))
	return mux
}

// --- bootstrap: the one-time-token authorization act ----------------------

type bootstrapRequest struct {
	Token    string `json:"token"`
	Password string `json:"password,omitempty"`
}

type bootstrapResponse struct {
	Path             string `json:"path"`
	UID              string `json:"uid"`
	Name             string `json:"name"`
	SessionExpiresAt string `json:"sessionExpiresAt"`
}

func (s *SetupService) handleBootstrap(w http.ResponseWriter, r *http.Request) {
	var req bootstrapRequest
	if !decodeJSON(w, r, "setup", &req, MaxSetupBodyBytes) {
		return
	}
	if !bootstrapTokenShape.MatchString(req.Token) {
		writeError(w, "setup", errs.E(errs.CodeSchemaInvalid,
			"setup: token must be 64 lowercase hex characters", "field", "token"))
		return
	}
	// The wizard's bootstrap act happens exactly once per install: once
	// the administrator is established/adopted, the token path is closed
	// (后续 steps authenticate with the session).
	st, err := s.state.Load()
	if err != nil {
		writeError(w, "setup", err)
		return
	}
	if st.Bootstrap != BootstrapStatePending {
		writeError(w, "setup", errs.E(errs.CodePreconditionRequired,
			"setup: bootstrap already completed; the wizard continues with the session cookie"))
		return
	}
	out, err := s.bootstrap.Complete(r.Context(), req.Token, req.Password)
	if err != nil {
		// Typed domain refusals (UNAUTHORIZED invalid/expired token,
		// SCHEMA_INVALID password policy / password-on-adoption,
		// PRECONDITION_REQUIRED incomplete world) flow through verbatim.
		writeError(w, "setup", err)
		return
	}
	stateName := BootstrapStateEstablished
	if out.Path == BootstrapPathAdoptExisting {
		stateName = BootstrapStateAdopted
	}
	err = s.state.Update(func(st *SetupState) error {
		st.Bootstrap = stateName
		st.AdminUID = out.UID
		st.AdminName = out.Name
		return nil
	})
	if err != nil {
		writeError(w, "setup", err)
		return
	}
	// CSRF 双提交的服务端半环(naslo-f10,docs/lessons/identity-security.md
	// §4):会话建立点同时签发 app-shell 可读的 naslo_csrf,客户端
	// (web/src/api/client.ts)在每个 unsafe 方法回显它。铸造失败则整体
	// 放弃本次 bootstrap——绝不签发"有会话、无 CSRF cookie"的死锁态。
	// 签发点纪律:未来新增登录端点必须同样签发(见 IssueCSRFCookie)。
	if err := IssueCSRFCookie(w); err != nil {
		writeError(w, "setup", err)
		return
	}
	// 会话 cookie 形状与登录面逐字同(auth.go);Path=/api 覆盖版本化
	// API 与产品面,不随 / 根静态资源发送(naslo-im5 裁决;
	// Secure/HttpOnly/Strict 不变)。
	http.SetCookie(w, &http.Cookie{
		Name:     SessionCookieName,
		Value:    out.SessionToken,
		Path:     "/api",
		MaxAge:   int(cookieMaxAge.Seconds()),
		HttpOnly: true,
		Secure:   true,
		SameSite: http.SameSiteStrictMode,
	})
	writeJSON(w, http.StatusOK, bootstrapResponse{
		Path:             out.Path,
		UID:              out.UID,
		Name:             out.Name,
		SessionExpiresAt: jsonx.FormatTime(s.now().UTC().Add(cookieMaxAge)),
	})
}

// --- authenticated wizard steps -------------------------------------------

// stateForCaller 是状态投影的可见性收口(naslo-w1n3):向导状态文档记录
// 管理员身份,登录名是登录面反枚举设计保护的事实(auth.go 头注 (4)),
// 不得从向导状态旁路泄漏——非 admin 会话的回答剥除 adminUid/adminName
// (已完成初始化后 setup 面对非 admin 无业务意义;admin 的全量视图不变)。
// naslo-8rqx:同一权威读同时投影调用方自己的产品角色(Role 字段,两值
// 词汇)——GET /api/v1/setup 是 web boot 探测的读面,前端需要主体角色
// 事实裁剪 Settings 管理入口;这里只投影「调用方自己」的角色,不泄露
// 任何他人事实。权威读失败 typed 上抛,由调用方拒绝(fail-closed,不猜)。
func (s *SetupService) stateForCaller(ctx context.Context, uid string, st SetupState) (SetupState, error) {
	admin, err := s.adminRole(ctx, uid)
	if err != nil {
		return SetupState{}, err
	}
	st.Role = productRoleWord(admin)
	// 部署适用性投影(naslo-7unim;naslo-q0k1t 增 ManagerPlane):与 Role
	// 同一姿势——逐请求写入、永不落盘。它们回答「本部署提供哪些步骤/
	// 存储面什么形状」,前端据此裁剪 section、变形存储入口,完成门据此
	// 放行被裁步骤(两侧同源,不是一个客户端猜测)。
	mp := !s.noManagerPlane
	st.ManagerPlane = &mp
	st.UnavailableSteps = s.unavailableSteps()
	if !admin {
		st.AdminUID = ""
		st.AdminName = ""
	}
	return st, nil
}

func (s *SetupService) handleGet(w http.ResponseWriter, r *http.Request, p SessionPrincipal) {
	st, err := s.state.Load()
	if err != nil {
		writeError(w, "setup", err)
		return
	}
	st, err = s.stateForCaller(r.Context(), p.UID, st)
	if err != nil {
		writeError(w, "setup", err)
		return
	}
	writeJSON(w, http.StatusOK, st)
}

// publicStateResponse is the entire body of the wizard's one anonymous
// surface: a single boolean (naslo-fwob). The SPA needs "is this box
// uninitialized" to route wizard-first before any session exists; anything
// more would leak system state to unauthenticated callers.
type publicStateResponse struct {
	Initialized bool `json:"initialized"`
}

// handlePublicState answers GET /api/v1/setup/public-state without the
// session guard — deliberately the only anonymous GET under /api/v1/setup.
// It reflects exactly SetupState.Completed (a missing setup.json is the
// PENDING initial state, hence false) and nothing else.
func (s *SetupService) handlePublicState(w http.ResponseWriter, r *http.Request) {
	st, err := s.state.Load()
	if err != nil {
		writeError(w, "setup", err)
		return
	}
	writeJSON(w, http.StatusOK, publicStateResponse{Initialized: st.Completed})
}

type nasRequest struct {
	Name string `json:"name,omitempty"`
	Skip bool   `json:"skip,omitempty"`
}

func (s *SetupService) handleNAS(w http.ResponseWriter, r *http.Request, p SessionPrincipal) {
	var req nasRequest
	if !decodeJSON(w, r, "setup", &req, MaxSetupBodyBytes) {
		return
	}
	var step Step
	if req.Skip {
		if strings.TrimSpace(req.Name) != "" {
			writeError(w, "setup", errs.E(errs.CodeSchemaInvalid,
				"setup: skip must not carry a name", "field", "name"))
			return
		}
		step = Step{Source: StepSourceSkipped}
	} else {
		name := strings.TrimSpace(req.Name)
		if name == "" {
			writeError(w, "setup", errs.E(errs.CodeSchemaInvalid,
				"setup: name is required (or set skip=true)", "field", "name"))
			return
		}
		if !printableWithin(name, 64) {
			writeError(w, "setup", errs.E(errs.CodeSchemaInvalid,
				"setup: name must be 1-64 printable characters", "field", "name"))
			return
		}
		step = Step{Source: StepSourceSet, Value: name}
	}
	if !s.record(w, func(st *SetupState) { st.NASName = step }) {
		return
	}
	s.writeStateResponse(w, r, p)
}

type timezoneRequest struct {
	Timezone string `json:"timezone,omitempty"`
	Skip     bool   `json:"skip,omitempty"`
}

func (s *SetupService) handleTimezone(w http.ResponseWriter, r *http.Request, p SessionPrincipal) {
	var req timezoneRequest
	if !decodeJSON(w, r, "setup", &req, MaxSetupBodyBytes) {
		return
	}
	var step Step
	if req.Skip {
		if strings.TrimSpace(req.Timezone) != "" {
			writeError(w, "setup", errs.E(errs.CodeSchemaInvalid,
				"setup: skip must not carry a timezone", "field", "timezone"))
			return
		}
		step = Step{Source: StepSourceSkipped}
	} else {
		tz := strings.TrimSpace(req.Timezone)
		if tz == "" {
			writeError(w, "setup", errs.E(errs.CodeSchemaInvalid,
				"setup: timezone is required (or set skip=true)", "field", "timezone"))
			return
		}
		// IANA validation through the standard library — an unparseable
		// zone is a deterministic schema refusal (422), never a silent
		// fallback to UTC.
		if _, err := time.LoadLocation(tz); err != nil {
			writeError(w, "setup", errs.E(errs.CodeSchemaInvalid,
				"setup: timezone is not a valid IANA identifier", "field", "timezone"))
			return
		}
		step = Step{Source: StepSourceSet, Value: tz}
	}
	if !s.record(w, func(st *SetupState) { st.Timezone = step }) {
		return
	}
	s.writeStateResponse(w, r, p)
}

type networkRequest struct {
	Mode    string `json:"mode,omitempty"`
	Address string `json:"address,omitempty"`
	Skip    bool   `json:"skip,omitempty"`
}

var networkModes = map[string]bool{"dhcp": true, "static": true}

func (s *SetupService) handleNetwork(w http.ResponseWriter, r *http.Request, p SessionPrincipal) {
	var req networkRequest
	if !decodeJSON(w, r, "setup", &req, MaxSetupBodyBytes) {
		return
	}
	var step NetworkStep
	if req.Skip {
		if strings.TrimSpace(req.Mode) != "" || strings.TrimSpace(req.Address) != "" {
			writeError(w, "setup", errs.E(errs.CodeSchemaInvalid,
				"setup: skip must not carry mode/address", "field", "mode"))
			return
		}
		step = NetworkStep{Source: StepSourceSkipped}
	} else {
		mode := strings.TrimSpace(req.Mode)
		if !networkModes[mode] {
			writeError(w, "setup", errs.E(errs.CodeSchemaInvalid,
				"setup: mode must be dhcp or static (or set skip=true)", "field", "mode"))
			return
		}
		address := strings.TrimSpace(req.Address)
		if address != "" && !printableWithin(address, 256) {
			writeError(w, "setup", errs.E(errs.CodeSchemaInvalid,
				"setup: address must be at most 256 printable characters", "field", "address"))
			return
		}
		step = NetworkStep{Source: StepSourceSet, Mode: mode, Address: address}
	}
	if !s.record(w, func(st *SetupState) { st.Network = step }) {
		return
	}
	s.writeStateResponse(w, r, p)
}

func (s *SetupService) handleStorageList(w http.ResponseWriter, r *http.Request, _ SessionPrincipal) {
	// 完成后收口(naslo-semx1 腿⑦,与写面 naslo-kt5f 同款):本面把
	// DiscoverStorage 的全量投影(id/type/size/model/filesystem/mounted)
	// 交给任意登录会话——宿主硬件事实;向导完成后它不是任何页面的活性
	// 依赖(前端只在向导存储步调用),继续开放只是泄露面。Completed
	// 之后按 428 关闭,与步骤写面同一词形:状态文档是既成事实。
	st, err := s.state.Load()
	if err != nil {
		writeError(w, "setup", err)
		return
	}
	if st.Completed {
		writeError(w, "setup", errs.E(errs.CodePreconditionRequired,
			"setup: the wizard is already completed; storage discovery is closed"))
		return
	}
	if s.storage == nil {
		writeError(w, "setup", errs.E(errs.CodeNotImplemented,
			"setup: storage discovery is not wired on this deployment; the step can be skipped"))
		return
	}
	devices, err := s.storage.DiscoverStorage(r.Context())
	if err != nil {
		writeError(w, "setup", err)
		return
	}
	if devices == nil {
		devices = []StorageDevice{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"devices": devices})
}

type storageRequest struct {
	Device string `json:"device,omitempty"`
	Skip   bool   `json:"skip,omitempty"`
}

func (s *SetupService) handleStorageChoose(w http.ResponseWriter, r *http.Request, p SessionPrincipal) {
	var req storageRequest
	if !decodeJSON(w, r, "setup", &req, MaxSetupBodyBytes) {
		return
	}
	var step StorageStep
	if req.Skip {
		if strings.TrimSpace(req.Device) != "" {
			writeError(w, "setup", errs.E(errs.CodeSchemaInvalid,
				"setup: skip must not carry a device", "field", "device"))
			return
		}
		step = StorageStep{Source: StepSourceSkipped}
	} else {
		id := strings.TrimSpace(req.Device)
		if !printableWithin(id, 256) {
			writeError(w, "setup", errs.E(errs.CodeSchemaInvalid,
				"setup: device is required and must be at most 256 printable characters", "field", "device"))
			return
		}
		// 写后必观察: a recorded device must exist in the hardware
		// observation — an id no source reports cannot be confirmed.
		if s.storage == nil {
			writeError(w, "setup", errs.E(errs.CodeNotImplemented,
				"setup: storage discovery is not wired; the step can be skipped"))
			return
		}
		devices, err := s.storage.DiscoverStorage(r.Context())
		if err != nil {
			writeError(w, "setup", err)
			return
		}
		found := false
		for _, d := range devices {
			if d.ID == id {
				found = true
				break
			}
		}
		if !found {
			writeError(w, "setup", errs.E(errs.CodeNotFound,
				"setup: device id is not present in the current hardware observation", "device", id))
			return
		}
		step = StorageStep{Source: StepSourceSet, DeviceID: id}
	}
	if !s.record(w, func(st *SetupState) { st.Storage = step }) {
		return
	}
	s.writeStateResponse(w, r, p)
}

// completeRequest 是完成动作的确认体。`applyDefaults` 是显式的一键完成
// 语义(naslo-7unim):本部署适用的、操作者尚未作答的步骤按 DEFAULT 记账
// ——"操作者主动选择用默认值完成"与"操作者逐个跳过每一步"是同一个
// 意思的两种操作粒度,不是两个事实,所以两者共用 defaultApplied 账本。
// 缺席(false)保持原有严格门:未作答的适用步骤仍然 428 点名。
//
// "无字段"的既有形状保留:`{}` 是合法文档(空 body 仍是 422,decode 走
// jsonx.DecodeStrict)。web 向导只有 ONE 个完成按钮(naslo-8n0i4):提交
// 已填值(nas 名;manager 部署另有所填时区与触过的网络,naslo-w7pju)后
// 恒发送 `{"applyDefaults":true}`——未作答的适用步骤一次按默认记账,
// 不再有逐个「用默认值继续」的第二按钮;严格门(`{}`)保留为 wire 契约,
// 无 web 调用方。
type completeRequest struct {
	ApplyDefaults bool `json:"applyDefaults,omitempty"`
}

func (s *SetupService) handleComplete(w http.ResponseWriter, r *http.Request, p SessionPrincipal) {
	var req completeRequest
	if !decodeJSON(w, r, "setup", &req, MaxSetupBodyBytes) {
		return
	}
	unavailable := s.unavailableSteps()
	isUnavailable := func(key string) bool {
		for _, k := range unavailable {
			if k == key {
				return true
			}
		}
		return false
	}
	var missing []string
	var applied []string
	err := s.state.Update(func(st *SetupState) error {
		if st.Bootstrap == BootstrapStatePending {
			return errs.E(errs.CodePreconditionRequired,
				"setup: complete the bootstrap step before finishing the wizard")
		}
		if st.Completed {
			return errs.E(errs.CodeAlreadyExists,
				"setup: the wizard is already completed")
		}
		// 未作答的处置(naslo-7unim):本部署不提供的步骤不进缺项门——它
		// 没有被问过,就不能要求回答;它的状态字段保持零值(不写 SKIPPED,
		// 那是操作者主动跳过才有的脸)。适用步骤在 applyDefaults 下按
		// DEFAULT 记账,否则保持严格门。
		if st.NASName.Source == "" {
			if req.ApplyDefaults {
				st.NASName = Step{Source: StepSourceDefault, Value: DefaultNASName}
				applied = append(applied, "nasName")
			} else {
				missing = append(missing, "nasName")
			}
		} else if st.NASName.Source == StepSourceSkipped {
			st.NASName = Step{Source: StepSourceDefault, Value: DefaultNASName}
			applied = append(applied, "nasName")
		}
		// Timezone/Network(naslo-w7pju 部署矩阵):manager 部署照常作答
		// (缺项门 + applyDefaults + SKIPPED→DEFAULT 记账);core-only 被
		// 裁——不是问题,既不进缺项门也不被套默认,既有记录原样保留
		// (纪律 8:被裁不是删除既有事实的授权)。
		if isUnavailable(WizardStepTimezone) {
			// core-only:该步不是问题,状态字段零值/既有记录原样保留。
		} else if st.Timezone.Source == "" {
			if req.ApplyDefaults {
				st.Timezone = Step{Source: StepSourceDefault, Value: DefaultTimezone}
				applied = append(applied, "timezone")
			} else {
				missing = append(missing, "timezone")
			}
		} else if st.Timezone.Source == StepSourceSkipped {
			st.Timezone = Step{Source: StepSourceDefault, Value: DefaultTimezone}
			applied = append(applied, "timezone")
		}
		if isUnavailable(WizardStepNetwork) {
			// core-only:同上。
		} else if st.Network.Source == "" {
			if req.ApplyDefaults {
				st.Network = NetworkStep{Source: StepSourceDefault, Mode: DefaultNetMode}
				applied = append(applied, "network")
			} else {
				missing = append(missing, "network")
			}
		} else if st.Network.Source == StepSourceSkipped {
			st.Network = NetworkStep{Source: StepSourceDefault, Mode: DefaultNetMode}
			applied = append(applied, "network")
		}
		if isUnavailable(WizardStepStorage) {
			// 同上:被裁步骤不是问题,既有记录原样保留。
		} else if st.Storage.Source == "" {
			if req.ApplyDefaults {
				// Storage's default needs no value: §13 allows skipping
				// storage initialization outright (no device chosen is a
				// fact, not a default device).
				st.Storage = StorageStep{Source: StepSourceSkipped}
			} else {
				missing = append(missing, "storage")
			}
		} else if st.Storage.Source == StepSourceSkipped {
			// Storage's skip needs no default value: §13 allows skipping
			// storage initialization outright (skipped == no device,
			// recorded as SKIPPED — not a DEFAULT value).
			st.Storage = StorageStep{Source: StepSourceSkipped}
		}
		if isUnavailable(WizardStepStorageSpace) {
			// 同上:被裁步骤不是问题,既有记录原样保留。
		} else if st.StorageSpace.Source == "" {
			// The quick-create step is optional (§20): a never-answered
			// quick-create IS "no space created" — recorded as SKIPPED at
			// completion, outside missing and defaultApplied (the existing
			// all-skip contract pins defaultApplied at exactly the three
			// value defaults; see setup_storage_space.go).
			st.StorageSpace = StorageSpaceStep{Source: StepSourceSkipped}
		}
		if len(missing) > 0 {
			return errs.E(errs.CodePreconditionRequired,
				"setup: wizard steps are neither set nor skipped: "+strings.Join(missing, ", "))
		}
		st.Completed = true
		st.CompletedAt = jsonx.FormatTime(s.now().UTC())
		return nil
	})
	if err != nil {
		writeError(w, "setup", err)
		return
	}
	st, err := s.state.Load()
	if err != nil {
		writeError(w, "setup", err)
		return
	}
	st, err = s.stateForCaller(r.Context(), p.UID, st)
	if err != nil {
		writeError(w, "setup", err)
		return
	}
	// 空集是 [] 不是 null(nil slice 的 JSON 形状会把「没有默认可记」
	// 变成 null,消费方的数组契约随之破——devices/suggestions 同纪律)。
	if applied == nil {
		applied = []string{}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"state":          st,
		"defaultApplied": applied,
	})
}

// --- shared plumbing -------------------------------------------------------

// record persists one step answer (step mutators are total: recording a
// validated step cannot fail — only persisting it can).向导完成后步骤写
// 面关闭(naslo-kt5f):Completed 之后步骤不再是可回答的问题——任意
// 登录会话对已完成向导的步骤写按 PRECONDITION_REQUIRED 拒绝,状态文档
// 是既成事实,不是可重放的自由写面。handleComplete 走独立 Update 路径,
// 其 ALREADY_EXISTS 答案不受影响。
func (s *SetupService) record(w http.ResponseWriter, mutate func(*SetupState)) bool {
	if err := s.state.Update(func(st *SetupState) error {
		if st.Completed {
			return errs.E(errs.CodePreconditionRequired,
				"setup: the wizard is already completed; step answers are closed")
		}
		mutate(st)
		return nil
	}); err != nil {
		writeError(w, "setup", err)
		return false
	}
	return true
}

// writeStateResponse loads the state document and answers it through the
// caller-visibility gate (naslo-w1n3): the document carries the
// administrator identity, so non-admin sessions get it redacted.
func (s *SetupService) writeStateResponse(w http.ResponseWriter, r *http.Request, p SessionPrincipal) {
	st, err := s.state.Load()
	if err != nil {
		writeError(w, "setup", err)
		return
	}
	st, err = s.stateForCaller(r.Context(), p.UID, st)
	if err != nil {
		writeError(w, "setup", err)
		return
	}
	writeJSON(w, http.StatusOK, st)
}

// printableWithin bounds a free-text field: non-empty after the caller's
// trim, at most max runes, no ASCII control characters.
func printableWithin(s string, max int) bool {
	if s == "" {
		return false
	}
	if len([]rune(s)) > max {
		return false
	}
	for _, r := range s {
		if r < 0x20 || r == 0x7f {
			return false
		}
	}
	return true
}

func itoa(n int) string { return strconv.Itoa(n) }
