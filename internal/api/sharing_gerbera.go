package api

// sharing_gerbera.go — DLNA/UPnP 媒体服务(Gerbera)Provider 的观察/plan/
// 生命周期产品面(naslo-lim.7;architecture.md §5.2 2026-10-07 协议选型
// 裁决:「DLNA 媒体服务(Gerbera)采纳为新增 Provider,Gerbera 自带媒体
// 库/扫描语义,内容源与 Shared Folder 的关系按真实后端语义建模,不预置
// 为文件树协议 binding」)。形状照 s3gateway.go 裁剪(独立 service + 消
// 费者小接口,装配逐字段投影;archtest 规则 b:本文件不 import providers)。
//
// 端点(全部会话门;写方法 CSRF 由装配层 CSRFMiddleware 把守):
//
//	GET /api/v1/sharing/gerbera/instances/{instanceUid}/observation
//	    对登记实例跑完整观察:门面(L1 description.xml + 友好名/UDN 核
//	    对)、plan/config 双文件结构(L2)与字节身份(L3)、容器轴、端口
//	    占用轴。plan 缺席(首落盘前)= 证据按缺席呈现 + Detail 说明,面
//	    不发明观察。typed 拒绝逐字透传。
//	PUT /api/v1/sharing/gerbera/instances/{instanceUid}/plan
//	    提交新一代 serving 声明(ExpectedDigest 基线缝:期望摘要 = 调用方
//	    最后读回的落盘 plan digest,空 = 首落盘;漂移 = typed
//	    RESOURCE_VERSION_CONFLICT,零触碰)。内容源以 Shared Folder 身份
//	    引用(folderUid——§3.2「路径只是访问位置」),宿主路径由装配在
//	    提交时解析并落进确认基线。NAS Admin 角色门先于形状门；
//	    影响面、实例身份、后端能力与条件写检查保留，发生在宿主触碰之前。
//	POST /api/v1/sharing/gerbera/instances/{instanceUid}/deploy
//	    部署/重建容器(引擎方言闸 → 占用闸 → docker run -d → 门面结算;
//	    podman typed 拒,naslo-tp9;声明端口被占 typed
//	    RESOURCE_CONFLICT——libupnp 静默漂移端口的实测语义)。需要
//	    NAS Admin 角色；不依赖实例 Process 授权。
//	POST /api/v1/sharing/gerbera/instances/{instanceUid}/stop
//	    移除容器(幂等缺席;结算 = 移除后的状态读回)。需要
//	    NAS Admin 角色；不依赖实例 Process 授权。
//
// 诚实边界(§5.2「无法安全管理的外部配置保持只读」;providers/gerbera
// doc.go 在册):
//   - DLNA 面是匿名 LAN 面:没有逐主体凭据/ACL 词;授权只活在内容源
//     集合的边界上(未授权内容对协议面不存在,实机钉死)。视图不发明
//     逐用户授权字段。
//   - docker 二进制缺席/引擎探测失败/引擎判别 podman:lifecycle 动词
//     typed 拒绝(诚实缺席/podman 判别),观察面照常服务——禁用的是
//     生命周期管理面,不是观察面。
//   - 后端无配置热加载(实测钉死):plan 提交的回执携带 restartPending,
//     运行中容器在重建(deploy)之前继续服务旧代际。
//
// 依赖方向(archtest 规则 b):证据轴/回执词汇的校验单点在 Provider 缝;
// wire 视图由装配(cmd/nasd(已退役,naslo-mht4)/gerberawiring.go)逐字段搬运。会话门/严格
// 解码/预算/错误信封与 s3gateway.go 同姿势。

import (
	"context"
	"net/http"
	"time"

	"naslo/internal/errs"
)

// MaxGerberaPlanBodyBytes 是 plan 提交体预算(内容源行是小定形对象;
// 64 KiB 对数百内容源仍宽裕)。
const MaxGerberaPlanBodyBytes = 64 << 10

// GerberaFaceProbeView 是门面轴证据投影(gerbera.FaceProbe 逐字段镜像)。
type GerberaFaceProbeView struct {
	Outcome              string `json:"outcome"`
	Detail               string `json:"detail,omitempty"`
	ObservedFriendlyName string `json:"observedFriendlyName,omitempty"`
	ObservedUDN          string `json:"observedUDN,omitempty"`
}

// GerberaContainerView 是容器轴证据投影(gerbera.ContainerState 逐字段
// 镜像;Present=false = 未部署/已移除的事实,缺席不是错误)。
type GerberaContainerView struct {
	Present bool   `json:"present"`
	Running bool   `json:"running"`
	Status  string `json:"status,omitempty"`
	Detail  string `json:"detail,omitempty"`
}

// GerberaOccupancyView 是占用轴证据投影(gerbera.Occupancy 逐字段镜像;
// UDP 1900 的占用是观察事实,不是冲突——协作共存合法,结算在门面)。
type GerberaOccupancyView struct {
	UDPOccupied    bool     `json:"udpOccupied"`
	UDPHolders     []string `json:"udpHolders,omitempty"`
	TCPOccupied    bool     `json:"tcpOccupied"`
	TCPHolders     []string `json:"tcpHolders,omitempty"`
	UnreadableRows int      `json:"unreadableRows,omitempty"`
}

// GerberaL2View 是结构轴证据投影(gerbera.L2Result 逐字段镜像)。
type GerberaL2View struct {
	Outcome string `json:"outcome"`
	Detail  string `json:"detail,omitempty"`
}

// GerberaL3View 是字节轴证据投影(gerbera.L3Result 逐字段镜像)。
type GerberaL3View struct {
	Outcome        string `json:"outcome"`
	Diagnosis      string `json:"diagnosis,omitempty"`
	ExpectedDigest string `json:"expectedDigest,omitempty"`
	ObservedDigest string `json:"observedDigest,omitempty"`
}

// GerberaObservationView 是观察端点的应答形状。PlanPersisted=false =
// 首落盘前(实例已登记但还没有 NAS 渲染面):Evidence 缺席、Detail 说明,
// 不发明观察。
type GerberaObservationView struct {
	InstanceUID    string                `json:"instanceUid"`
	PlanPersisted  bool                  `json:"planPersisted"`
	PlanDigest     string                `json:"planDigest,omitempty"`
	Availability   string                `json:"availability,omitempty"`
	Face           *GerberaFaceProbeView `json:"face,omitempty"`
	Plan           *GerberaL2View        `json:"plan,omitempty"`
	Config         *GerberaL2View        `json:"config,omitempty"`
	RenderedPlan   *GerberaL3View        `json:"renderedPlan,omitempty"`
	RenderedConfig *GerberaL3View        `json:"renderedConfig,omitempty"`
	Container      *GerberaContainerView `json:"container,omitempty"`
	Occupancy      *GerberaOccupancyView `json:"occupancy,omitempty"`
	Detail         string                `json:"detail,omitempty"`
}

// GerberaSourceSpec 是一个内容源授权声明:Shared Folder 以稳定产品身份
// 引用(§3.2:路径只是访问位置)。Name 是容器内挂载段名(保守字母表,
// 越形 422)。
type GerberaSourceSpec struct {
	FolderUID string `json:"folderUid"`
	Name      string `json:"name"`
}

// GerberaPlanRequest 是新一代 serving 声明的提交体。ExpectedPlanDigest
// 是基线缝(空 = 首落盘)。宿主路径不在提交面:装配按 folderUid 解析并
// 落进确认基线(挂载恒 ro,不在提交面——按构造成立,无谎报面)。
type GerberaPlanRequest struct {
	ExpectedPlanDigest string              `json:"expectedPlanDigest"`
	FriendlyName       string              `json:"friendlyName"`
	Port               int                 `json:"port"`
	IP                 string              `json:"ip,omitempty"`
	Image              string              `json:"image"`
	Sources            []GerberaSourceSpec `json:"sources"`
}

// GerberaPlanReceiptView 是 plan 提交的三态回执。State 落 applied/unknown
// 词汇(文件面裁决);PlanDigest 是提交后写后读回的落盘 digest(调用方
// 的下一个基线;读失败如实缺席)。restartPending 恒 true(后端无热加载,
// 实测钉死):运行中容器在重建(deploy)之前继续服务旧代际。
type GerberaPlanReceiptView struct {
	State          string                  `json:"state"`
	PlanDigest     string                  `json:"planDigest,omitempty"`
	ConfigDigest   string                  `json:"configDigest,omitempty"`
	RestartPending bool                    `json:"restartPending"`
	Detail         string                  `json:"detail,omitempty"`
	Observation    *GerberaObservationView `json:"observation,omitempty"`
}

// GerberaDeployReceiptView 是 deploy/stop 的回执。deploy 的 State 落
// deployed/unknown 词汇(结算上限 = 容器在跑 + 门面已服务);stop 回答
// 移除后的容器状态(缺席 = 完成)。
type GerberaDeployReceiptView struct {
	State     string                `json:"state"`
	Container *GerberaContainerView `json:"container,omitempty"`
	Face      *GerberaFaceProbeView `json:"face,omitempty"`
	Occupancy *GerberaOccupancyView `json:"occupancy,omitempty"`
	Detail    string                `json:"detail,omitempty"`
}

// GerberaSurface 是 Gerbera 观察/plan/生命周期面的消费者小接口(装配在
// providers/gerbera 的 Control/Observe/lifecycle 之上实现并投影;typed
// 拒绝逐字透传)。
type GerberaSurface interface {
	// Observation 对登记实例跑完整观察(门面/文件/容器/占用轴)。
	Observation(ctx context.Context, instanceUID string) (GerberaObservationView, error)
	// ApplyPlan 提交新一代 serving 声明(基线缝/影响面/身份闸单点在缝)。
	// actor 是发起提交的会话主体 UID(sharing.gerbera.plan_apply 审计行的
	// actor,§12;装配层落账,network.apply 的装配缝同款);空 = 无主体的
	// 内部调用,不落账(无主体无账)。
	ApplyPlan(ctx context.Context, instanceUID string, req GerberaPlanRequest, actor string) (GerberaPlanReceiptView, error)
	// Deploy 部署/重建容器并按门面结算(引擎闸/占用闸在缝)。actor 是发起
	// 部署的会话主体 UID(naslo-3erh:生命周期动词是管理写面,主体透传
	// surface——ApplyPlan 的 actor 缝同姿势)。
	Deploy(ctx context.Context, instanceUID string, actor string) (GerberaDeployReceiptView, error)
	// Stop 移除容器(幂等缺席)。actor 同 Deploy 的主体缝。
	Stop(ctx context.Context, instanceUID string, actor string) (GerberaDeployReceiptView, error)
}

// GerberaAuthorizer checks the current NAS Admin role before management writes.
// Missing authorization wiring refuses construction.
type GerberaAuthorizer func(principal SessionPrincipal) error

// GerberaDeps 的域面、会话门、管理角色门与拒绝审计全部必填。
type GerberaDeps struct {
	AuditLifecycleRejection LifecycleRejectionAuditor
	Surface                 GerberaSurface
	Sessions                SessionResolver
	Authorize               GerberaAuthorizer // plan 提交与生命周期的管理角色门
}

// GerberaService 服务 DLNA 媒体服务(Gerbera)Provider 面。
type GerberaService struct {
	auditLifecycleRejection LifecycleRejectionAuditor
	surface                 GerberaSurface
	sessions                SessionResolver
	authorize               GerberaAuthorizer
}

// NewGerberaService 接线 Gerbera 面。
func NewGerberaService(deps GerberaDeps) (*GerberaService, error) {
	if deps.Surface == nil {
		return nil, errs.E(errs.CodeInternal, "api: gerbera service requires a surface")
	}
	if deps.Sessions == nil {
		return nil, errs.E(errs.CodeInternal, "api: gerbera service requires a session resolver")
	}
	if deps.Authorize == nil {
		return nil, errs.E(errs.CodeInternal, "api: gerbera service requires a plan authorizer")
	}
	if deps.AuditLifecycleRejection == nil {
		return nil, errs.E(errs.CodeInternal, "api: lifecycle management requires a rejection auditor")
	}

	return &GerberaService{auditLifecycleRejection: deps.AuditLifecycleRejection, surface: deps.Surface, sessions: deps.Sessions, authorize: deps.Authorize}, nil
}

// Handler 构建本面路由。方法+路径模式让未注册方法一律 405。
func (s *GerberaService) Handler() http.Handler {
	mux := http.NewServeMux()
	g := newSessionGate(s.sessions, time.Now, "gerbera")
	mux.Handle("GET /api/v1/sharing/gerbera/instances/{instanceUid}/observation", g.session(s.handleObservation))
	mux.Handle("PUT /api/v1/sharing/gerbera/instances/{instanceUid}/plan", g.admin(principalAdmin(s.authorize), s.handleApplyPlan))
	mux.Handle("POST /api/v1/sharing/gerbera/instances/{instanceUid}/deploy", g.admin(func(r *http.Request, p SessionPrincipal) error {
		err := s.authorize(p)
		if err != nil {
			s.auditLifecycleRejection(r.Context(), p.UID, r.PathValue("instanceUid"), "sharing.gerbera.deploy", err)
		}
		return err
	}, s.handleDeploy))
	mux.Handle("POST /api/v1/sharing/gerbera/instances/{instanceUid}/stop", g.admin(func(r *http.Request, p SessionPrincipal) error {
		err := s.authorize(p)
		if err != nil {
			s.auditLifecycleRejection(r.Context(), p.UID, r.PathValue("instanceUid"), "sharing.gerbera.stop", err)
		}
		return err
	}, s.handleStop))
	return mux
}

func (s *GerberaService) handleObservation(w http.ResponseWriter, r *http.Request, _ SessionPrincipal) {
	view, err := s.surface.Observation(r.Context(), r.PathValue("instanceUid"))
	if err != nil {
		writeError(w, "gerbera", err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

func (s *GerberaService) handleApplyPlan(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	var in GerberaPlanRequest
	if !decodeJSON(w, r, "gerbera", &in, MaxGerberaPlanBodyBytes) {
		return
	}
	view, err := s.surface.ApplyPlan(r.Context(), r.PathValue("instanceUid"), in, principal.UID)
	if err != nil {
		writeError(w, "gerbera", err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

// handleDeploy 部署/重建容器。会话主体 UID 随调用进域面(naslo-3erh:
// 生命周期动词是管理写面,主体透传 surface——ApplyPlan 同姿势)。
func (s *GerberaService) handleDeploy(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	view, err := s.surface.Deploy(r.Context(), r.PathValue("instanceUid"), principal.UID)
	if err != nil {
		writeError(w, "gerbera", err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

// handleStop 移除容器(幂等缺席),主体透传同 handleDeploy。
func (s *GerberaService) handleStop(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	view, err := s.surface.Stop(r.Context(), r.PathValue("instanceUid"), principal.UID)
	if err != nil {
		writeError(w, "gerbera", err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}
