package api

// apps.go — 应用生命周期 HTTP 面(naslo-ufl,naslo-4kl 扩口,naslo-bvc
// 增 compose 只读投影,naslo-qwbcp 增 compose 漂移观察+确认,architecture.md
// §7):单应用记录、启停(Start/Stop)、基本状态观察(ObserveRuntime)、
// 有界日志回看(AppLogs,§7「管理含日志」)、卸载(Uninstall,默认保留
// 数据)、删除数据(DeleteData,单独确认)、升级(Upgrade,§7 用户触发,
// 确认门)、compose 声明投影(AppCompose,naslo-bvc:端口/数据映射展示
// 面,现读现解析不落库)、compose 漂移观察+确认(naslo-qwbcp:GET drift
// 是登录会话读面,POST acknowledge 是 admin 写门——外部修改→观察→人工
// 接受新基线的产品闭环)。词汇逐字对齐 §7:「NAS 只管理安装/导入、启停、
// 日志、端口、数据映射和基本状态」「Generic App 更新由用户触发」「卸载
// 默认保留数据,删除数据单独确认」。
//
// 已裁决且端口就绪才落路由(M9 前置核对,诚实缺席纪律):安装已由
// catalog 面(naslo-6xx.3)承载;启停/观察/日志/升级/卸载/删除数据经
// apps.Runtime 端口(Up/Down/Ps/Logs/Upgrade)在本面落地。日志是有界
// 回看 GET(tail 1..10000,provider 的 pinned 预算),不是长连流——
// 流式日志如裁决需要另行开票(naslo-4kl 范围裁决)。**健康面(inspect
// Health)未落**:apps.Runtime 端口至今不含 Health(ps 方言的空 Health
// 如实呈现,权威的 "none" 词属 inspect 健康面)——能力在路由面缺席,
// 不是 404 伪装,是尚未装配的能力,不得在本面伪造。Official 应用的
// 生命周期归其专用集成代码(§7),通用路径由域 typed 拒绝
// (NOT_IMPLEMENTED)逐字透传。
//
// 依赖方向(bundle.go/catalog.go 同款,archtest 规则 (b)):api 不 import
// 业务领域;域事实经本文件的消费者侧小接口(AppsLifecycleSurface)进入,
// 视图是本文件的投影类型(装配适配器从 internal/domain/apps 投影;
// typed 拒绝逐字透传,三值回执的 Err 由装配折成该面 error)。
//
// 运行状态是观察事实不是存储状态(§7):runtime 应答携带引擎读回的
// services 列表与 settle 事实(redriven/adjudicated/parked),无
// desired-state 字段,不发明产品状态词。
//
// 面内纪律(identity-security.md §4,catalog.go 同款私有副本):会话门
// 复用 SessionCookieName + SessionResolver;JSON 严格解码(unknown
// field/重复键=422);请求体预算 16 KiB(本面仅有的两个请求体是
// delete-data 与 upgrade 的确认布尔);错误一律 errs 信封;CSRF 由装配层
// 既有 CSRFMiddleware 包裹本 mux。卸载/删除数据/升级的乐观并发:If-Match
// 携带调用方读到的 entityVersion(sharing DeleteFolder 同款;缺席 428
// PRECONDITION_REQUIRED——不可证版本不写记录、不执行破坏性动作)。

import (
	"context"
	"net/http"
	"strconv"
	"time"

	"naslo/internal/errs"
)

// MaxAppsDataDeleteBodyBytes 是 delete-data 确认体的预算(一个布尔)。
const MaxAppsDataDeleteBodyBytes = 16 << 10

// AppView 是一条应用记录的投影(卸载/删除数据的并发基线是 EntityVersion)。
type AppView struct {
	UID    string `json:"uid"`
	Name   string `json:"name"`
	Kind   string `json:"kind"`
	Status string `json:"status"`
	// ComposeProject 是被导入实例的原 compose 项目名(naslo-q8s4p;仅
	// ExternalCompose 运行导入登记携带,Generic/Official 恒空)。它不是
	// 寻址输入——引擎寻址词只从服务端记录取值;本字段是接管事实的呈现。
	ComposeProject string `json:"composeProject"`
	// Management 是接管事实词(naslo-q8s4p):"" = 未接管(生命周期动词
	// 维持导入拒绝语义);"TakenOver" = 已接管(生命周期按原项目名驱动)。
	Management    string `json:"management"`
	EntityVersion int64  `json:"entityVersion"`
	DataDestroyed bool   `json:"dataDestroyed"`
	CreatedAt     string `json:"createdAt"`
	UpdatedAt     string `json:"updatedAt"`
}

// AppRuntimeServiceState 是一个服务的观察投影(引擎原词;ps 方言里
// Health 空 = 无 HEALTHCHECK 声明,绝不折算 healthy——权威的 "none"
// 词属 inspect 健康面,不在本端口)。
type AppRuntimeServiceState struct {
	Service   string `json:"service"`
	Container string `json:"container"`
	Image     string `json:"image,omitempty"`
	State     string `json:"state"`
	Health    string `json:"health"`
	ExitCode  int    `json:"exitCode"`
}

// AppRuntimeView 是一次生命周期动词的观察应答:引擎读回的 services 与
// settle 事实如实呈现(Command 是域词汇 up|down|ps|upgrade;无产品状态词)。
type AppRuntimeView struct {
	Command     string                   `json:"command"`
	UID         string                   `json:"uid"`
	Services    []AppRuntimeServiceState `json:"services"`
	Redriven    int                      `json:"redriven"`
	Adjudicated bool                     `json:"adjudicated"`
	Parked      bool                     `json:"parked"`
}

// AppLogsView 是一次有界日志回看的应答:Text 是引擎读回的 tail 行
// (空文本 = 安静项目的诚实事实,不是缺省占位);Service 是请求选择器
// 的逐字回显("" = 全部服务),Tail 是请求预算的逐字回显。
type AppLogsView struct {
	Command     string `json:"command"` // "logs"
	UID         string `json:"uid"`
	Service     string `json:"service"`
	Tail        int    `json:"tail"`
	Text        string `json:"text"`
	Redriven    int    `json:"redriven"`
	Adjudicated bool   `json:"adjudicated"`
	Parked      bool   `json:"parked"`
}

// AppComposeView 是一份 compose 声明的只读投影(naslo-bvc;§7「端口、
// 数据映射」展示面):域面现读盘面文件、现解析、不落库——应答是盘面
// 此刻的事实(外部改动由漂移检测另行呈现,本面如实跟随)。解析失败
// typed 逐字透传(文件被删/改坏是真实状态)。dataMappings(naslo-0g55d)
// 是映射表的产品层声明(与 services[].volumes 的 compose 声明双源如实:
// 映射行是 app 级产品引用,compose 行是引擎声明词——两个词表互不派生、
// 互不改写,一致性由用户/装配保证)。
type AppComposeView struct {
	UID          string                  `json:"uid"`
	Services     []AppComposeServiceView `json:"services"`
	DataMappings []AppDataMappingView    `json:"dataMappings,omitempty"`
}

// AppDataMappingView 是一条数据映射声明的投影(naslo-0g55d;app_volumes
// 行,§7「数据映射」):target 是容器内挂载点,refKind ∈ Space|Folder,
// refUid 是被引用 Storage Space/Shared Folder 的稳定 UID,refPath 是空间
// 内相对路径(空 = 整空间;Folder 恒空)。产品层词汇,宿主路径不在面上
// ——运行时确认的真实挂载(含引擎读回的宿主源)走 GET /mounts 收据。
type AppDataMappingView struct {
	UID       string `json:"uid"`
	Target    string `json:"target"`
	RefKind   string `json:"refKind"`
	RefUID    string `json:"refUid"`
	RefPath   string `json:"refPath,omitempty"`
	CreatedAt string `json:"createdAt"`
}

// appsAddVolumeRequest 是添加映射的 wire 形状(catalog.go 的
// AppVolumeMappingRequest 同一词表:安装参数与装后 CRUD 共用一个导出
// 类型,域 VolumeSpec 同字段,不复制两遍会漂移的实现)。
type appsAddVolumeRequest = AppVolumeMappingRequest

// AppVolumeMountsView 是一次真实挂载观察的投影(naslo-0g55d 运行时确认;
// §7「数据映射」的观察收据):mounts 是引擎 inspect 读回的逐容器真实
// 挂载(engine 原词 type/name/source/destination/rw,宿主源如实携带),
// check 与映射表逐行对照(mounted=容器内 target 在场的可证事实),
// unmappedTargets 是映射表未声明的读回挂载(compose 自带声明如实呈报)。
type AppVolumeMountsView struct {
	UID             string                    `json:"uid"`
	Mounts          []AppContainerMountsView  `json:"mounts"`
	Check           []AppVolumeMountCheckView `json:"check"`
	UnmappedTargets []string                  `json:"unmappedTargets,omitempty"`
}

// AppContainerMountsView 是一个容器的真实挂载读回(容器名是引擎自己的;
// 空挂载列表 = 该容器不挂载任何东西的可证事实)。
type AppContainerMountsView struct {
	Container string                  `json:"container"`
	Mounts    []AppContainerMountView `json:"mounts"`
}

// AppContainerMountView 是一条引擎读回的挂载行(词源保持引擎原词,
// 不翻译不折算;name/driver 仅 volume 挂载携带,bind 行缺席)。
type AppContainerMountView struct {
	Type        string `json:"type"`
	Name        string `json:"name,omitempty"`
	Source      string `json:"source"`
	Destination string `json:"destination"`
	Mode        string `json:"mode,omitempty"`
	RW          bool   `json:"rw"`
	Propagation string `json:"propagation,omitempty"`
}

// AppVolumeMountCheckView 是一条映射的对照结论(与映射表同序):mounted
// 是 target 级可证事实(不主张宿主路径相等——observedSource 携带引擎读回
// 的宿主源,深核对由调用方据双源事实进行)。
type AppVolumeMountCheckView struct {
	VolumeUID      string `json:"volumeUid"`
	Target         string `json:"target"`
	Mounted        bool   `json:"mounted"`
	ObservedSource string `json:"observedSource,omitempty"`
}

// AppDriftView 是一次 compose 漂移观察的投影(naslo-qwbcp;§7「保留外部
// 修改」):State 是域三词 Clean|Changed|Missing 逐字——Missing 是文件被
// 外部删除的诚实事实,不折算成 Changed/NotFound;Baseline 是记录的基线
// 指纹(空 = 从未记录),Current 是现算指纹(Missing 时为空)。
type AppDriftView struct {
	UID      string `json:"uid"`
	State    string `json:"state"`
	Baseline string `json:"baseline"`
	// Current 是现算指纹;文件缺席(Missing)时为空(omitted)。
	Current string `json:"current,omitempty"`
}

// AppComposeServiceView 是投影里的一个服务(词源保持引擎原词,不翻译
// 不折算;端口 Published 逐字保留——单端口或区间串)。
type AppComposeServiceView struct {
	Name        string                     `json:"name"`
	Image       string                     `json:"image,omitempty"`
	Ports       []AppComposePortView       `json:"ports,omitempty"`
	Volumes     []AppComposeVolumeView     `json:"volumes,omitempty"`
	DependsOn   []AppComposeDependencyView `json:"dependsOn,omitempty"`
	Healthcheck *AppComposeHealthcheckView `json:"healthcheck,omitempty"`
	Profiles    []string                   `json:"profiles,omitempty"`
}

type AppComposePortView struct {
	Published string `json:"published,omitempty"`
	Target    int    `json:"target"`
	Protocol  string `json:"protocol,omitempty"`
	HostIP    string `json:"hostIp,omitempty"`
}

type AppComposeVolumeView struct {
	Kind     string `json:"kind"`
	Source   string `json:"source,omitempty"`
	Target   string `json:"target"`
	ReadOnly bool   `json:"readOnly,omitempty"`
}

type AppComposeDependencyView struct {
	Service   string `json:"service"`
	Condition string `json:"condition,omitempty"`
	Required  bool   `json:"required"`
}

type AppComposeHealthcheckView struct {
	Test        []string `json:"test,omitempty"`
	Interval    string   `json:"interval,omitempty"` // Go 时长串;零值省略 = 未声明
	Timeout     string   `json:"timeout,omitempty"`
	StartPeriod string   `json:"startPeriod,omitempty"`
	Retries     uint64   `json:"retries,omitempty"`
	Disable     bool     `json:"disable,omitempty"`
}

// AppsLifecycleSurface 是生命周期传输面的消费者侧小接口(装配从
// internal/domain/apps.Service 投影;typed 拒绝逐字透传)。回执 Err 非
// 零时装配以 (zero view, err) 应答——本面只见 errs 信封,三值合同由域
// 与装配持有。
type AppsLifecycleSurface interface {
	GetApp(ctx context.Context, uid string) (AppView, error)
	Start(ctx context.Context, actorID, uid string) (AppRuntimeView, error)
	Stop(ctx context.Context, actorID, uid string) (AppRuntimeView, error)
	ObserveRuntime(ctx context.Context, uid string) (AppRuntimeView, error)
	AppLogs(ctx context.Context, uid, service string, tail int) (AppLogsView, error)
	Upgrade(ctx context.Context, actorID, uid string, expectedVersion int64, confirmUpgrade bool) (AppRuntimeView, error)
	Uninstall(ctx context.Context, actorID, uid string, expectedVersion int64) (AppView, error)
	DeleteData(ctx context.Context, actorID, uid string, expectedVersion int64, confirmDataLoss bool) (AppView, error)
	// TakeOver 显式接管一个导入 ExternalCompose 实例的生命周期(naslo-q8s4p):
	// 确认布尔 + If-Match 锚 + 安全姿态豁免开关(naslo-41uf1 同形状)都在域。
	TakeOver(ctx context.Context, actorID, uid string, expectedVersion int64, confirmTakeover, acceptSecurityDeviations bool) (AppView, error)
	// AppCompose 是 compose 声明的只读投影(naslo-bvc;装后展示面:
	// 端口/数据映射,§7)。现读现解析,不落库;无 compose 面的记录
	// typed UNSUPPORTED,解析失败 typed 逐字透传。
	AppCompose(ctx context.Context, uid string) (AppComposeView, error)
	// ObserveComposeDrift 是 compose 漂移的只读观察(naslo-qwbcp):域
	// 现算盘面指纹与记录基线比对,三词 Clean|Changed|Missing 逐字。无
	// compose 面的记录 typed NOT_FOUND(漂移面对它不存在)。
	ObserveComposeDrift(ctx context.Context, uid string) (AppDriftView, error)
	// AcknowledgeCompose 接受 compose 文件当前内容为新基线(naslo-qwbcp;
	// §7「保留外部修改」的收口):expectedVersion 是 If-Match 语义的 CAS
	// 锚(域判零行冲突 RESOURCE_VERSION_CONFLICT),acceptSecurityDeviations
	// 是安全姿态豁免开关(naslo-41uf1 同形状;网络边界门不豁免)。域拒绝
	// 逐字透传;成功应答是基线推进后的记录。
	AcknowledgeCompose(ctx context.Context, actorID, uid string, expectedVersion int64, acceptSecurityDeviations bool) (AppView, error)
	// 数据映射面(naslo-0g55d,§7「NAS 只管理……数据映射」;QNA 02 F6=A
	// 采纳:Generic App 可选 Storage Space/Shared Folder 作为 volume 映射):
	// List 是会话读面(应用详情可读,compose/drift 同门);Add/Remove 是
	// 管理写面(admin 门,start/stop 同门)。域门(Active 应用才可配置、
	// 引用缺席/墓碑 NOT_FOUND、同 target 撞 ALREADY_EXISTS、删除零行
	// NOT_FOUND)逐字透传。
	ListVolumes(ctx context.Context, uid string) ([]AppDataMappingView, error)
	AddVolume(ctx context.Context, actorID, uid string, req AppVolumeMappingRequest) (AppDataMappingView, error)
	RemoveVolume(ctx context.Context, actorID, uid, volumeUID string) error
	// ObserveVolumeMounts 是数据映射的运行时确认(naslo-0g55d):引擎
	// inspect 读回的真实挂载与映射表对照的双源收据。会话读面;域门
	// (生命周期观察门/引擎不可证降级)逐字透传。
	ObserveVolumeMounts(ctx context.Context, uid string) (AppVolumeMountsView, error)
}

// AppsDeps 是装配注入面。四项全部必填(缺会话门、生命周期面、发现/
// 导入面或管理角色门的应用管理面不允许存在,fail-open 禁止;发现/导入面为
// naslo-6xx.15,engine observer 未接线的装配由域在调用时 typed 拒绝
// ——面在场、能力如实缺席,与 Runtime 缺席同款)。
type AppsDeps struct {
	Lifecycle AppsLifecycleSurface
	// Discovery 是已运行容器发现/导入缝(apps_discovery.go;装配从域
	// Service 投影)。
	Discovery ExternalDiscoverySurface
	Sessions  SessionResolver
	Authorize AppsAuthorizer   // 管理生命周期写面的角色门,必填
	Now       func() time.Time // nil → time.Now
}

// AppsAuthorizer 是应用生命周期与发现导入管理写面的授权门(t80:管理写
// 仅 NAS Admin;读面仍按登录会话授权)。
type AppsAuthorizer func(principal SessionPrincipal) error

// AppsService 服务 /api/v1/apps/{uid} 生命周期子树(catalog 面同树,
// 更长 pattern 优先;注册根见 Handler)。
type AppsService struct {
	lifecycle AppsLifecycleSurface
	discovery ExternalDiscoverySurface
	sessions  SessionResolver
	authorize AppsAuthorizer
	now       func() time.Time
}

// NewAppsService 接线生命周期面。
func NewAppsService(deps AppsDeps) (*AppsService, error) {
	if deps.Lifecycle == nil {
		return nil, errs.E(errs.CodeInternal, "api: apps requires a lifecycle surface")
	}
	if deps.Discovery == nil {
		return nil, errs.E(errs.CodeInternal, "api: apps requires an external-container discovery surface")
	}
	if deps.Sessions == nil {
		return nil, errs.E(errs.CodeInternal, "api: apps requires a session resolver")
	}
	if deps.Authorize == nil {
		return nil, errs.E(errs.CodeInternal, "api: apps requires an admin authorizer")
	}
	now := deps.Now
	if now == nil {
		now = time.Now
	}
	return &AppsService{lifecycle: deps.Lifecycle, discovery: deps.Discovery,
		sessions: deps.Sessions, authorize: deps.Authorize, now: now}, nil
}

// Handler 构建本面路由(方法+路径模式让未注册方法一律 405)。挂载由
// 装配以比 catalog 子树更长的 pattern 完成(/api/v1/apps/{uid} 族;
// /api/v1/apps/external 族是字面量,精确压过 {uid} 通配)。
func (s *AppsService) Handler() http.Handler {
	g := newSessionGate(s.sessions, s.now, "apps")
	mux := http.NewServeMux()
	mux.Handle("GET /api/v1/apps/{uid}", g.session(s.handleGetApp))
	mux.Handle("GET /api/v1/apps/{uid}/compose", g.session(s.handleAppCompose))
	// naslo-qwbcp(漂移观察+确认):观察是『应用详情、Compose 声明』的
	// 会话读面(不套 admin 写门);确认是把外部修改立为新基线的写动作,
	// admin 门(naslo-zrco 管理写面)。
	mux.Handle("GET /api/v1/apps/{uid}/compose/drift", g.session(s.handleAppComposeDrift))
	mux.Handle("POST /api/v1/apps/{uid}/compose/acknowledge", g.admin(principalAdmin(s.authorize), s.handleAppComposeAcknowledge))
	// naslo-0g55d(数据映射面):List 是『应用详情』的会话读面(§7 数据
	// 映射展示;compose/drift 同门);Add/Remove 是管理写动作,admin 门
	// (start/stop 同门)。运行时确认(GET /mounts)是观察收据,会话读面。
	mux.Handle("GET /api/v1/apps/{uid}/volumes", g.session(s.handleListVolumes))
	mux.Handle("POST /api/v1/apps/{uid}/volumes", g.admin(principalAdmin(s.authorize), s.handleAddVolume))
	mux.Handle("DELETE /api/v1/apps/{uid}/volumes/{volumeUid}", g.admin(principalAdmin(s.authorize), s.handleRemoveVolume))
	mux.Handle("GET /api/v1/apps/{uid}/mounts", g.session(s.handleVolumeMounts))
	mux.Handle("POST /api/v1/apps/{uid}/start", g.admin(principalAdmin(s.authorize), s.handleStart))
	mux.Handle("POST /api/v1/apps/{uid}/stop", g.admin(principalAdmin(s.authorize), s.handleStop))
	mux.Handle("GET /api/v1/apps/{uid}/runtime", g.session(s.handleRuntime))
	mux.Handle("GET /api/v1/apps/{uid}/logs", g.session(s.handleLogs))
	mux.Handle("POST /api/v1/apps/{uid}/upgrade", g.admin(principalAdmin(s.authorize), s.handleUpgrade))
	mux.Handle("POST /api/v1/apps/{uid}/takeover", g.admin(principalAdmin(s.authorize), s.handleTakeOver))
	mux.Handle("DELETE /api/v1/apps/{uid}", g.admin(principalAdmin(s.authorize), s.handleUninstall))
	mux.Handle("POST /api/v1/apps/{uid}/data/delete", g.admin(principalAdmin(s.authorize), s.handleDeleteData))
	s.registerExternalRoutes(mux, g)
	return mux
}

func (s *AppsService) handleGetApp(w http.ResponseWriter, r *http.Request, _ SessionPrincipal) {
	app, err := s.lifecycle.GetApp(r.Context(), r.PathValue("uid"))
	if err != nil {
		writeError(w, "apps", err)
		return
	}
	writeJSON(w, http.StatusOK, app)
}

// handleAppCompose 只读投影(naslo-bvc):GET,无 If-Match、无副作用。
func (s *AppsService) handleAppCompose(w http.ResponseWriter, r *http.Request, _ SessionPrincipal) {
	view, err := s.lifecycle.AppCompose(r.Context(), r.PathValue("uid"))
	if err != nil {
		writeError(w, "apps", err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

// handleAppComposeDrift 是 compose 漂移的只读观察(naslo-qwbcp):GET,
// 无 If-Match、无副作用——现算指纹是观测,不是记录;域 typed 拒绝
// 逐字透传。
func (s *AppsService) handleAppComposeDrift(w http.ResponseWriter, r *http.Request, _ SessionPrincipal) {
	view, err := s.lifecycle.ObserveComposeDrift(r.Context(), r.PathValue("uid"))
	if err != nil {
		writeError(w, "apps", err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

// handleListVolumes 是映射清单的会话读面(naslo-0g55d;§7 应用详情):
// GET,无 If-Match、无副作用。缺席应用是域 typed NOT_FOUND。
func (s *AppsService) handleListVolumes(w http.ResponseWriter, r *http.Request, _ SessionPrincipal) {
	mappings, err := s.lifecycle.ListVolumes(r.Context(), r.PathValue("uid"))
	if err != nil {
		writeError(w, "apps", err)
		return
	}
	writeJSON(w, http.StatusOK, struct {
		UID      string               `json:"uid"`
		Mappings []AppDataMappingView `json:"mappings"`
	}{UID: r.PathValue("uid"), Mappings: mappings})
}

// handleAddVolume 是映射的管理写动作(naslo-0g55d):admin 门;域门
// (Active 应用 / 引用存在性 / 同 target 撞)逐字透传,本面只做形状门与
// 逐字转发。成功应答是落定后的映射行。
func (s *AppsService) handleAddVolume(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	var req appsAddVolumeRequest
	if !decodeJSON(w, r, "apps", &req, MaxAppsDataDeleteBodyBytes) {
		return
	}
	view, err := s.lifecycle.AddVolume(r.Context(), principal.UID, r.PathValue("uid"), req)
	if err != nil {
		writeError(w, "apps", err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

// handleRemoveVolume 是映射删除的管理写动作(naslo-0g55d):admin 门;
// 域门(零行 NOT_FOUND——删除不是可重复授予)逐字透传。204 = 删除成立。
func (s *AppsService) handleRemoveVolume(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	if err := s.lifecycle.RemoveVolume(r.Context(), principal.UID, r.PathValue("uid"), r.PathValue("volumeUid")); err != nil {
		writeError(w, "apps", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// handleVolumeMounts 是数据映射的运行时确认(naslo-0g55d):GET,会话
// 读面,无副作用——观察收据是双源事实(引擎读回 × 映射表),域 typed
// 拒绝(观察门/引擎不可证)逐字透传。
func (s *AppsService) handleVolumeMounts(w http.ResponseWriter, r *http.Request, _ SessionPrincipal) {
	view, err := s.lifecycle.ObserveVolumeMounts(r.Context(), r.PathValue("uid"))
	if err != nil {
		writeError(w, "apps", err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

// appsAcknowledgeComposeRequest 是确认体的 wire 形状(naslo-qwbcp):
// expectedVersion 是 If-Match 语义的乐观并发锚(与行版本 CAS,零行冲突
// 由域 typed RESOURCE_VERSION_CONFLICT 归因),acceptSecurityDeviations
// 是高危安全姿态的显式豁免开关(缺席 = 不豁免,姿态门按默认拒绝裁决;
// 41uf1 同形状)。
type appsAcknowledgeComposeRequest struct {
	ExpectedVersion          int64 `json:"expectedVersion"`
	AcceptSecurityDeviations bool  `json:"acceptSecurityDeviations,omitempty"`
}

// handleAppComposeAcknowledge 是基线重置的显式写动作(naslo-qwbcp):
// admin 门;域门(姿态门未豁免/网络边界门/NOT_FOUND/RESOURCE_VERSION_
// CONFLICT)逐字透传,本面只做形状门与逐字转发。确认成功应答是基线
// 推进后的记录投影(调用方据 entityVersion 重锚)。
func (s *AppsService) handleAppComposeAcknowledge(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	var req appsAcknowledgeComposeRequest
	if !decodeJSON(w, r, "apps", &req, MaxAppsDataDeleteBodyBytes) {
		return
	}
	app, err := s.lifecycle.AcknowledgeCompose(r.Context(), principal.UID, r.PathValue("uid"),
		req.ExpectedVersion, req.AcceptSecurityDeviations)
	if err != nil {
		writeError(w, "apps", err)
		return
	}
	writeJSON(w, http.StatusOK, app)
}

func (s *AppsService) handleStart(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	view, err := s.lifecycle.Start(r.Context(), principal.UID, r.PathValue("uid"))
	if err != nil {
		writeError(w, "apps", err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

func (s *AppsService) handleStop(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	view, err := s.lifecycle.Stop(r.Context(), principal.UID, r.PathValue("uid"))
	if err != nil {
		writeError(w, "apps", err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

func (s *AppsService) handleRuntime(w http.ResponseWriter, r *http.Request, _ SessionPrincipal) {
	view, err := s.lifecycle.ObserveRuntime(r.Context(), r.PathValue("uid"))
	if err != nil {
		writeError(w, "apps", err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

// handleLogs 有界日志回看(§7 管理含日志):tail 必给(1..10000 的
// 区间钉在域/provider,本面只做整数形状门——非整数 SCHEMA_INVALID),
// service 查询参数可选(缺 = 全部服务)。区间外的整数由 provider 的
// pinned 语法 typed 拒绝逐字透传。GET 只读,无 If-Match、无幂等键。
func (s *AppsService) handleLogs(w http.ResponseWriter, r *http.Request, _ SessionPrincipal) {
	rawTail := r.URL.Query().Get("tail")
	if rawTail == "" {
		writeError(w, "apps", errs.E(errs.CodeSchemaInvalid,
			"apps: the logs tail is required (1..10000 lines)", "field", "tail"))
		return
	}
	tail, err := strconv.Atoi(rawTail)
	if err != nil {
		writeError(w, "apps", errs.E(errs.CodeSchemaInvalid,
			"apps: the logs tail must be an integer number of lines", "field", "tail"))
		return
	}
	view, err := s.lifecycle.AppLogs(r.Context(), r.PathValue("uid"), r.URL.Query().Get("service"), tail)
	if err != nil {
		writeError(w, "apps", err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

type appsUpgradeRequest struct {
	ConfirmUpgrade bool `json:"confirmUpgrade"`
}

// handleUpgrade 用户触发的升级(§7「Generic App 更新由用户触发」;
// 破坏性面:确认门 + 三态 + 绝不自动重试)。确认门形态与 DeleteData
// 同款(recovery ApplyUpgrade 的 Confirm bool 同型):If-Match 携带
// 预览读到的 entityVersion 作确认锚(锚漂移 409,调用方重读重确认),
// confirmUpgrade 是显式确认布尔(缺席/false 428,零效应)。升级不写
// 记录:应答是收敛腿的观察(compose 读回),不是新版本号。
func (s *AppsService) handleUpgrade(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	expected, ok := s.ifMatch(w, r)
	if !ok {
		return
	}
	var req appsUpgradeRequest
	if !decodeJSON(w, r, "apps", &req, MaxAppsDataDeleteBodyBytes) {
		return
	}
	view, err := s.lifecycle.Upgrade(r.Context(), principal.UID, r.PathValue("uid"), expected, req.ConfirmUpgrade)
	if err != nil {
		writeError(w, "apps", err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

// handleUninstall 停止管理一个应用(§7 卸载默认保留数据)。If-Match 是
// 调用方读到的 entityVersion(sharing handleDeleteFolder 同款)。
func (s *AppsService) handleUninstall(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	expected, ok := s.ifMatch(w, r)
	if !ok {
		return
	}
	app, err := s.lifecycle.Uninstall(r.Context(), principal.UID, r.PathValue("uid"), expected)
	if err != nil {
		writeError(w, "apps", err)
		return
	}
	writeJSON(w, http.StatusOK, app)
}

type appsDeleteDataRequest struct {
	ConfirmDataLoss bool `json:"confirmDataLoss"`
}

type appsTakeOverRequest struct {
	ConfirmTakeover bool `json:"confirmTakeover"`
	// AcceptSecurityDeviations 是高危安全姿态的显式豁免开关(naslo-41uf1
	// 同形状;缺席 = 不豁免,姿态门按默认拒绝裁决)。
	AcceptSecurityDeviations bool `json:"acceptSecurityDeviations,omitempty"`
}

// handleTakeOver 显式接管一个导入 ExternalCompose 实例的生命周期
// (naslo-q8s4p,2026-11-16 用户裁决):If-Match 携带调用方读到的
// entityVersion 作确认锚(锚漂移 409,重读重确认),confirmTakeover 是
// 显式确认布尔(缺席/false 428,零效应),acceptSecurityDeviations 豁免
// 接管时现解析声明的高危姿态(默认拒绝)。接管事实落审计与实例状态;
// 应答是接管后的记录(基线随 CAS 前进)。
func (s *AppsService) handleTakeOver(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	expected, ok := s.ifMatch(w, r)
	if !ok {
		return
	}
	var req appsTakeOverRequest
	if !decodeJSON(w, r, "apps", &req, MaxAppsDataDeleteBodyBytes) {
		return
	}
	app, err := s.lifecycle.TakeOver(r.Context(), principal.UID, r.PathValue("uid"), expected,
		req.ConfirmTakeover, req.AcceptSecurityDeviations)
	if err != nil {
		writeError(w, "apps", err)
		return
	}
	writeJSON(w, http.StatusOK, app)
}

// handleDeleteData 销毁一个已卸载应用的自有数据(§7 删除数据单独确认):
// If-Match + 确认布尔都必给,域层对 false/重复销毁/在册应用各自 typed
// 拒绝,本面只做形状门与逐字转发。
func (s *AppsService) handleDeleteData(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	expected, ok := s.ifMatch(w, r)
	if !ok {
		return
	}
	var req appsDeleteDataRequest
	if !decodeJSON(w, r, "apps", &req, MaxAppsDataDeleteBodyBytes) {
		return
	}
	app, err := s.lifecycle.DeleteData(r.Context(), principal.UID, r.PathValue("uid"), expected, req.ConfirmDataLoss)
	if err != nil {
		writeError(w, "apps", err)
		return
	}
	writeJSON(w, http.StatusOK, app)
}

// ifMatch 解析乐观并发基线(缺席/非整数都是 428:不可证版本不动记录)。
func (s *AppsService) ifMatch(w http.ResponseWriter, r *http.Request) (int64, bool) {
	return ifMatchEntityVersion(w, r, "apps")
}

// ifMatchEntityVersion 是 If-Match 乐观并发基线的唯一解析点(卸载/删除
// 数据/升级共用;apps.go 与 officialapps.go 两个面同词同形,不复制两遍
// 会漂移的实现)。缺席/非整数都是 428:不可证版本不写记录、不执行破坏性
// 动作。face 只进 428 的词面(既有词逐字保留)。
func ifMatchEntityVersion(w http.ResponseWriter, r *http.Request, face string) (int64, bool) {
	raw := r.Header.Get("If-Match")
	if raw == "" {
		writeError(w, face, errs.E(errs.CodePreconditionRequired,
			face+": this verb requires an If-Match entity version (read the app first)",
			"field", "If-Match"))
		return 0, false
	}
	expected, err := strconv.ParseInt(raw, 10, 64)
	if err != nil {
		writeError(w, face, errs.E(errs.CodePreconditionRequired,
			face+": If-Match must be the entity version as a bare integer",
			"field", "If-Match"))
		return 0, false
	}
	return expected, true
}
