package api

import (
	"context"
	"net/http"
	"time"

	"naslo/internal/errs"
)

// MaxNativeServiceBodyBytes 是登记请求体预算（unit 名词形封闭）。
const MaxNativeServiceBodyBytes = 16 << 10

// NativeServiceView 是一份登记投影(登记事实 + 实时状态,
// naslo-jaq)。Unit/Binary 来自受控记录(NAS 自有身份锚);IdentityState
// 是身份连续性两态(Disputed 时管理写入已被域闸暂停)。
// Active/Enabled 是列表应答内附的实时观察(词事实,与单实例状态端点
// 同一通道同一词汇):nil = 该服务本次未观察到(观察通道缺席——systemctl
// 类未注册/逐台读失败,原因在该服务 StateWord 的 detail);非 nil = 词
// 与 known/notFound 事实逐字透传,绝不折算成产品状态词。
type NativeServiceView struct {
	UID           string                  `json:"uid"`
	Unit          string                  `json:"unit"`
	Binary        string                  `json:"binary,omitempty"`
	IdentityState string                  `json:"identityState"`
	DisputeReason string                  `json:"disputeReason,omitempty"`
	Creation      string                  `json:"creation"`
	Active        *NativeServiceStateWord `json:"active,omitempty"`
	Enabled       *NativeServiceStateWord `json:"enabled,omitempty"`
	CreatedAt     string                  `json:"createdAt"`
	UpdatedAt     string                  `json:"updatedAt"`
}

// NativeServiceStateWord 是一条状态查询的诚实投影（systemd 词逐字 +
// known/notFound 事实；detail 是通道缺席/词表外的如实细节）。wire 标签
// 与域面 WordFact 逐字一致。
type NativeServiceStateWord struct {
	Word     string `json:"word"`
	Known    bool   `json:"known"`
	NotFound bool   `json:"notFound,omitempty"`
	Detail   string `json:"detail,omitempty"`
}

// NativeServiceStateView 是状态观察投影（is-active / is-enabled 两轴独
// 立，互不冒充）。
type NativeServiceStateView struct {
	UID     string                 `json:"uid"`
	Unit    string                 `json:"unit"`
	Active  NativeServiceStateWord `json:"active"`
	Enabled NativeServiceStateWord `json:"enabled"`
}

// NativeServiceControlView 是一次启停的三态回执投影（域 ControlReceipt
// 逐字段；ActiveWord 是 is-active 重观察的读回事实）。
type NativeServiceControlView struct {
	UID         string `json:"uid"`
	Unit        string `json:"unit"`
	Verb        string `json:"verb"`
	State       string `json:"state"`
	ActiveWord  string `json:"activeWord"`
	ActiveKnown bool   `json:"activeKnown"`
	Detail      string `json:"detail,omitempty"`
}

type NativeServiceImpactView struct {
	InstanceUID string   `json:"instanceUid"`
	Provider    string   `json:"provider"`
	Action      string   `json:"action"`
	Affected    []string `json:"affected"`
	Reason      string   `json:"reason,omitempty"`
}

// NativeServiceRetireView 是登记退场的回执投影：停止管理的事实（登记
// 行与记录是否在案并被删）；宿主 unit 不被触碰。
type NativeServiceRetireView struct {
	UID           string `json:"uid"`
	Unit          string `json:"unit"`
	RowExisted    bool   `json:"rowExisted"`
	RecordRemoved bool   `json:"recordRemoved"`
}

// NativeServiceRegisterRequest 是登记请求体：unit 必填（service 型
// unit 名，词形门单点在域/helper），binary 可省（已有服务导入不发明
// 数据）。
type NativeServiceRegisterRequest struct {
	Unit   string `json:"unit"`
	Binary string `json:"binary,omitempty"`
}

// NativeServicesSurface adapts native Control observations and management
// actions. API management writes require the current NAS Admin role.
// Register/retire audit events share their registration transaction;
// lifecycle actions carry the authenticated actor and observed outcome.
type NativeServicesSurface interface {
	ListServices(ctx context.Context) ([]NativeServiceView, error)
	RegisterService(ctx context.Context, actorID, unit, binary string) (NativeServiceView, error)
	ServiceState(ctx context.Context, uid string) (NativeServiceStateView, error)
	// Start/stop carry the authenticated management actor to lifecycle audit.
	StartService(ctx context.Context, actorID, uid string) (NativeServiceControlView, error)
	StopService(ctx context.Context, actorID, uid string) (NativeServiceControlView, error)
	ServiceImpact(ctx context.Context, uid, action string) (NativeServiceImpactView, error)
	RetireService(ctx context.Context, actorID, uid string) (NativeServiceRetireView, error)
}

type NativeServiceAuthorizer func(principal SessionPrincipal) error

// NativeServicesDeps 的域面、会话门、角色门与拒绝审计全部必填；缺失即拒绝装配。
type NativeServicesDeps struct {
	AuditLifecycleRejection LifecycleRejectionAuditor
	Surface                 NativeServicesSurface
	Sessions                SessionResolver
	Authorize               NativeServiceAuthorizer // 管理写面的角色门,必填
	Now                     func() time.Time        // nil → time.Now
}

// NativeServicesService 服务 /api/v1/services 子树。
type NativeServicesService struct {
	auditLifecycleRejection LifecycleRejectionAuditor
	surface                 NativeServicesSurface
	sessions                SessionResolver
	authorize               NativeServiceAuthorizer
	now                     func() time.Time
}

// NewNativeServicesService 接线原生服务面。
func NewNativeServicesService(deps NativeServicesDeps) (*NativeServicesService, error) {
	if deps.Surface == nil {
		return nil, errs.E(errs.CodeInternal, "api: native services requires a surface")
	}
	if deps.Sessions == nil {
		return nil, errs.E(errs.CodeInternal, "api: native services requires a session resolver")
	}
	if deps.Authorize == nil {
		return nil, errs.E(errs.CodeInternal, "api: native services requires an admin authorizer")
	}
	if deps.AuditLifecycleRejection == nil {
		return nil, errs.E(errs.CodeInternal, "api: lifecycle management requires a rejection auditor")
	}

	now := deps.Now
	if now == nil {
		now = time.Now
	}
	return &NativeServicesService{auditLifecycleRejection: deps.AuditLifecycleRejection, surface: deps.Surface, sessions: deps.Sessions, authorize: deps.Authorize, now: now}, nil
}

// Handler 构建本面路由（方法+路径模式让未注册方法一律 405）。
func (s *NativeServicesService) Handler() http.Handler {
	mux := http.NewServeMux()
	g := newSessionGate(s.sessions, s.now, "native services")
	mux.Handle("GET /api/v1/services", g.session(s.handleList))
	mux.Handle("POST /api/v1/services", g.admin(principalAdmin(s.authorize), s.handleRegister))
	mux.Handle("GET /api/v1/services/{uid}", g.session(s.handleState))
	mux.Handle("DELETE /api/v1/services/{uid}", g.admin(principalAdmin(s.authorize), s.handleRetire))
	mux.Handle("POST /api/v1/services/{uid}/start", g.admin(func(r *http.Request, p SessionPrincipal) error {
		err := s.authorize(p)
		if err != nil {
			s.auditLifecycleRejection(r.Context(), p.UID, r.PathValue("uid"), "nativesvc.start", err)
		}
		return err
	}, s.handleStart))
	mux.Handle("POST /api/v1/services/{uid}/stop", g.admin(func(r *http.Request, p SessionPrincipal) error {
		err := s.authorize(p)
		if err != nil {
			s.auditLifecycleRejection(r.Context(), p.UID, r.PathValue("uid"), "nativesvc.stop", err)
		}
		return err
	}, s.handleStop))
	mux.Handle("GET /api/v1/services/{uid}/impact", g.session(s.handleImpact))
	return mux
}

func (s *NativeServicesService) handleList(w http.ResponseWriter, r *http.Request, _ SessionPrincipal) {
	views, err := s.surface.ListServices(r.Context())
	if err != nil {
		writeError(w, "native services", err)
		return
	}
	if views == nil {
		views = []NativeServiceView{}
	}
	writeJSON(w, http.StatusOK, views)
}

// handleRegister 登记（产品管理写入，管理角色门 naslo-t80 家族）。会话
// 主体 UID 随调用进域面，成为 nativesvc.register 审计事件的 actor。
func (s *NativeServicesService) handleRegister(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	var in NativeServiceRegisterRequest
	if !decodeJSON(w, r, "native services", &in, MaxNativeServiceBodyBytes) {
		return
	}
	view, err := s.surface.RegisterService(r.Context(), principal.UID, in.Unit, in.Binary)
	if err != nil {
		writeError(w, "native services", err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

func (s *NativeServicesService) handleState(w http.ResponseWriter, r *http.Request, _ SessionPrincipal) {
	view, err := s.surface.ServiceState(r.Context(), r.PathValue("uid"))
	if err != nil {
		writeError(w, "native services", err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

// handleRetire 停止管理（产品管理写入，管理角色门 naslo-t80 家族）。
// 会话主体 UID 随调用进域面，成为 nativesvc.retire 审计事件的 actor。
func (s *NativeServicesService) handleRetire(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	view, err := s.surface.RetireService(r.Context(), principal.UID, r.PathValue("uid"))
	if err != nil {
		writeError(w, "native services", err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

// handleStart 管理启动（API Admin 角色门，域面保留身份与执行检查）。会话主体
// UID 随调用进域面（naslo-3erh：启停是管理写面，主体透传 surface——
// 登记/退场 同姿势）。
func (s *NativeServicesService) handleStart(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	view, err := s.surface.StartService(r.Context(), principal.UID, r.PathValue("uid"))
	if err != nil {
		writeError(w, "native services", err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

// handleStop 管理停止（同 handleStart 的门序与主体透传）。
func (s *NativeServicesService) handleStop(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	view, err := s.surface.StopService(r.Context(), principal.UID, r.PathValue("uid"))
	if err != nil {
		writeError(w, "native services", err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

// handleImpact 影响面预检。action 是必带查询参数（缺席是传输形状缺口，
// 422 本面；词汇校验经 surface 单点在域）。纯读预检，保持会话门；
// 管理写入另过 NAS Admin 门。
func (s *NativeServicesService) handleImpact(w http.ResponseWriter, r *http.Request, _ SessionPrincipal) {
	action := r.URL.Query().Get("action")
	if action == "" {
		writeError(w, "native services", errs.E(errs.CodeSchemaInvalid,
			"native services: impact requires an action query parameter (e.g. process.start)",
			"field", "action"))
		return
	}
	view, err := s.surface.ServiceImpact(r.Context(), r.PathValue("uid"), action)
	if err != nil {
		writeError(w, "native services", err)
		return
	}
	writeJSON(w, http.StatusOK, nativeImpactNotNil(view))
}

// 空集列归一为 []（nil 切片在 wire 上是 null，诚实缺席是 []）。
func nativeImpactNotNil(v NativeServiceImpactView) NativeServiceImpactView {
	if v.Affected == nil {
		v.Affected = []string{}
	}
	return v
}
