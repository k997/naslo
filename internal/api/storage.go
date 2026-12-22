package api

// storage.go — Storage Space / 磁盘观察 HTTP 面(naslo-axg,
// architecture.md §5.1/§3.2):空间列表+详情(含后端绑定与 drift 呈现)、
// 基线确认(§4.3「接受 B 只更新基线」的域动词)、磁盘观察列表+详情。
//
// 端点裁决(读域面后定,依据 internal/domain/storage 既有动词):
//
//	GET  /api/v1/storage/spaces
//	    空间全列表。管理类别(External/Managed)、可用性
//	    (Available/Unavailable/Unknown——Unknown 是观察缺失,不是健康)、
//	    双 revision 与 entityVersion 都是行事实;drift 是域纯函数
//	    SpaceDrift 的结果(Managed 且两 revision 不等 = 自基线以来观察
//	    到了移动;External 空间恒 false——外部变化直接刷新展示,不存在
//	    "覆盖用户基线"的冲突,§4.2)。
//	GET  /api/v1/storage/spaces/{uid}
//	    空间详情:列表字段 + 后端绑定行(强字段 fsUuid/wwn/serial 至少
//	    其一,装配从 space_bindings 投影;External 空间无绑定,如实
//	    null)。绑定的 Path 是访问位置(挂载根),从不参与"是否同一
//	    对象"(§3.2)。
//	POST /api/v1/storage/spaces/{uid}/baseline
//	    确认基线(域 ConfirmBaseline:confirmed_revision 推进到当前
//	    observed_revision——§4.3"用户接受当前状态 = 更新基线,不自动
//	    重放任何写")。If-Match 携带调用方读到的 entityVersion
//	    (upload commit 先例):缺席/非整数 428;stale 提交域回 typed
//	    RESOURCE_VERSION_CONFLICT 携带当前版本(§4.3 三栏语义:拒绝旧
//	    提交并回传现状,客户端基于新基线重读重提,不盲重试)。
//	GET  /api/v1/storage/disks
//	    本 boot 世代最新一笔已结算设备扫描的投影。没有已落账扫描时
//	    scan 如实 null、disks 为 [](新 boot 永不把上一 boot 的行当
//	    自己的最新事实,域 DeviceScanStore 契约);fresh=false 表示该
//	    行存在但过期/覆盖不全(域 latestFresh 裁决,本面不复算)。
//	GET  /api/v1/storage/disks/{device}
//	    单盘详情。{device} 是 boot 期内核身份 major:minor(如 "8:0",
//	    台账行的身份键)——设备名是别名,从不当身份(§3.2);缺席
//	    typed NOT_FOUND 逐字透传。
//
// 磁盘视图的诚实缺省(域登记,naslo-axg):域观察向量(devicegraph.
// ObservedDevice)没有 model/temperature/SMART 字段位——视图如实不设
// 这些字段,不发明占位;健康侧唯一信号是 ioErrCount(nil=计数缺席或
// 不可读,Unknown 而非零,更不是健康)。「用途」在扫描台账里以判定
// 证据呈现(judgement + reasons:DEVICE_MOUNTED/SYSTEM_*/HOLDER_*/
// FOREIGN_POOL_MEMBER…,typed 证据可逐字上屏);挂载点级用途事实
// (ObservedDeviceMount)不进扫描台账(CommittedScan 只保留判定结果),
// 视图因此没有 mounts 字段——这是域台账形状,不是本面裁剪。
//
// 依赖方向(catalog.go/sync.go 同款,archtest 规则 (b)/(e)):api 是公共
// 设施,不 import internal/domain/storage;域事实经 StorageSpaceSurface/
// StorageDiskSurface 消费者小接口进入,视图是本文件的投影类型(Folder/
// Space/Binding 行结构无 json 标签,本类型定义 wire 形状,装配逐字段
// 搬运);typed 拒绝逐字透传。空间面与磁盘面拆成两个小接口:前者活在
// 控制 DB 行上,后者活在设备扫描台账上,装配可独立接线。
//
// 面内纪律(identity-security.md §4):会话门复用 SessionCookieName +
// SessionResolver(notify.go 同型);JSON 严格解码(unknown field/
// 重复键=422);错误一律 errs 信封;CSRF 由装配层既有 CSRFMiddleware
// 包裹本 mux(POST 是 unsafe 方法,notify.go 同姿势,不在此重复)。

import (
	"context"
	"net/http"
	"strconv"
	"time"

	"naslo/internal/errs"
)

// StorageSpaceView 是一条 storage_spaces 行的投影(域 Space 的逐字段
// 镜像 + drift 呈现位)。Drift 是域纯函数 SpaceDrift 的结果,不是第三
// 状态:Managed 且 confirmed/observed revision 不等 = Clean/Changed 轴
// 的 Changed 呈现(§3.2 变化轴不落库)。
type StorageSpaceView struct {
	UID               string `json:"uid"`
	Name              string `json:"name"`
	Management        string `json:"management"`
	Availability      string `json:"availability"`
	ConfirmedRevision int64  `json:"confirmedRevision"`
	ObservedRevision  int64  `json:"observedRevision"`
	EntityVersion     int64  `json:"entityVersion"`
	Drift             bool   `json:"drift"`
	CreatedAt         string `json:"createdAt"`
	UpdatedAt         string `json:"updatedAt"`
}

// StorageSpaceBindingView 是一条 space_bindings 行的投影(域 Binding 的
// 逐字段镜像):空间的后端绑定事实(Provider 实例 + 强身份字段 + 访问
// 根)。强字段至少其一非空(域 DDL CHECK/validate 钉死),缺席字段如实
// 省略——"未记录不参与身份比对"。
type StorageSpaceBindingView struct {
	UID       string `json:"uid"`
	SpaceUID  string `json:"spaceUid"`
	Provider  string `json:"provider"`
	FsUUID    string `json:"fsUuid,omitempty"`
	WWN       string `json:"wwn,omitempty"`
	Serial    string `json:"serial,omitempty"`
	Path      string `json:"path,omitempty"`
	CreatedAt string `json:"createdAt"`
}

// StorageSpaceDetailView 是空间详情:列表字段 + 后端绑定(External 空间
// 无绑定行,如实 null)。
type StorageSpaceDetailView struct {
	StorageSpaceView
	Binding *StorageSpaceBindingView `json:"binding"`
}

// StorageScanView 是一笔已结算设备扫描的呈现投影(域 CommittedScan 的
// 镜像 + fresh 呈现位)。Coverage 是 COMPLETE/PARTIAL/FAILED 三态;
// SourceErrs 是 PARTIAL/FAILED 背后的失败源清单(缺口清单,不是空集)。
// Fresh 是域 latestFresh 的裁决(COMPLETE 且采集时间在 MaxAge 之内),
// 本面不复算。
type StorageScanView struct {
	ScanID      string   `json:"scanId"`
	BootID      string   `json:"bootId"`
	Coverage    string   `json:"coverage"`
	Fresh       bool     `json:"fresh"`
	StartedAt   string   `json:"startedAt"`
	CollectedAt string   `json:"collectedAt"`
	CommittedAt string   `json:"committedAt"`
	SourceErrs  []string `json:"sourceErrs,omitempty"`
}

// StorageDiskView 是一台候选盘的投影(域 JudgedDevice/ObservedDevice 的
// 逐字段镜像):boot 期身份 major:minor、别名 name、签名事实与五级判定。
// model/temperature/SMART 无域字段位,如实缺席(见文件头登记);
// IOErrCount nil = 计数缺席或不可读(Unknown)。WWN/Serial 是字段位而非
// 承诺:观察源未携带时保持空,不发明占位。
type StorageDiskView struct {
	MajorMinor string `json:"majorMinor"`
	Name       string `json:"name"`
	DeviceType string `json:"deviceType"`
	SizeBytes  int64  `json:"sizeBytes"`
	ReadOnly   bool   `json:"readOnly,omitempty"`
	Fstype     string `json:"fstype,omitempty"`
	UUID       string `json:"uuid,omitempty"`
	Label      string `json:"label,omitempty"`
	WWN        string `json:"wwn,omitempty"`
	Serial     string `json:"serial,omitempty"`
	// Transport/DeviceClass/SharedAccess 是设备分类呈现事实(2026-10-21
	// 设备分类裁决:分类用于展示/风险提示/准入路由,与判定分开报告,
	// 分类不构成拒绝条件)。SharedAccess=true 表示传输层证据表明设备可能
	// 被多个主机访问(iscsi/nvme-fabric)。
	Transport    string   `json:"transport,omitempty"`
	DeviceClass  string   `json:"deviceClass,omitempty"`
	SharedAccess bool     `json:"sharedAccess,omitempty"`
	IOErrCount   *int64   `json:"ioErrCount,omitempty"`
	Judgement    string   `json:"judgement"`
	Reasons      []string `json:"reasons"`
}

// StorageSpaceSurface 是空间面的消费者侧小接口(装配在
// internal/domain/storage 的行面之上实现;typed 拒绝逐字透传)。
type StorageSpaceSurface interface {
	ListSpaces(ctx context.Context) ([]StorageSpaceView, error)
	GetSpace(ctx context.Context, uid string) (StorageSpaceDetailView, error)
	ConfirmBaseline(ctx context.Context, uid string, expectedVersion int64, actorUID string) error
	// Release 停止管理(域 ReleaseSpace 的投影:naslo-gf3e 验收 ③——
	// Managed → External(CAS)+ 绑定行删除,空间行与底层真实资源保留;
	// §4.1「停止管理保留实际资源」)。expectedVersion 是调用方读到的
	// entityVersion(与基线确认同一 If-Match 先例)。
	Release(ctx context.Context, uid string, expectedVersion int64) error
}

// StorageDiskSurface 是磁盘观察面的消费者侧小接口(装配在设备扫描台账
// /协调器之上实现;LatestScan 返回本 boot 世代最新已结算扫描——nil 行
// 与 nil 错并存 = 该世代还没有任何扫描)。
type StorageDiskSurface interface {
	LatestScan(ctx context.Context) (*StorageScanView, []StorageDiskView, error)
	GetDisk(ctx context.Context, majorMinor string) (StorageDiskView, error)
}

// StorageBaselineAuthorizer 是空间全局确认基线的管理角色门(naslo-pkod,
// architecture.md §4.3)。装配逐请求读取当前角色;typed 拒绝逐字透传。
type StorageBaselineAuthorizer func(principal SessionPrincipal) error

// StorageDeps 是装配注入面。两个 Surface、Sessions 与 Authorize 必填
// (构造期 fail-closed:没有会话或基线管理角色门的存储面不允许存在)。
type StorageDeps struct {
	Spaces    StorageSpaceSurface
	Disks     StorageDiskSurface
	Sessions  SessionResolver
	Authorize StorageBaselineAuthorizer
	Now       func() time.Time // nil → time.Now
}

// StorageService 服务 /api/v1/storage。
type StorageService struct {
	spaces    StorageSpaceSurface
	disks     StorageDiskSurface
	sessions  SessionResolver
	authorize StorageBaselineAuthorizer
	now       func() time.Time
}

// NewStorageService 接线存储面。
func NewStorageService(deps StorageDeps) (*StorageService, error) {
	if deps.Spaces == nil {
		return nil, errs.E(errs.CodeInternal, "api: storage requires a space surface")
	}
	if deps.Disks == nil {
		return nil, errs.E(errs.CodeInternal, "api: storage requires a disk surface")
	}
	if deps.Sessions == nil {
		return nil, errs.E(errs.CodeInternal, "api: storage requires a session resolver")
	}
	if deps.Authorize == nil {
		return nil, errs.E(errs.CodeInternal, "api: storage requires a baseline authorizer")
	}
	now := deps.Now
	if now == nil {
		now = time.Now
	}
	return &StorageService{spaces: deps.Spaces, disks: deps.Disks, sessions: deps.Sessions, authorize: deps.Authorize, now: now}, nil
}

// Handler 构建本面路由。方法+路径模式让未注册方法一律 405。
func (s *StorageService) Handler() http.Handler {
	mux := http.NewServeMux()
	g := newSessionGate(s.sessions, s.now, "storage")
	mux.Handle("GET /api/v1/storage/spaces", g.session(s.handleListSpaces))
	mux.Handle("GET /api/v1/storage/spaces/{uid}", g.session(s.handleGetSpace))
	mux.Handle("POST /api/v1/storage/spaces/{uid}/baseline", g.admin(principalAdmin(s.authorize), s.handleConfirmBaseline))
	// 停止管理(naslo-gf3e 验收 ③):§5.1 的产品管理动作,与基线确认
	// 同权威(NAS Admin)、同门、同 CAS 词形(If-Match)。
	mux.Handle("POST /api/v1/storage/spaces/{uid}/release", g.admin(principalAdmin(s.authorize), s.handleReleaseSpace))
	mux.Handle("GET /api/v1/storage/disks", g.session(s.handleListDisks))
	mux.Handle("GET /api/v1/storage/disks/{device}", g.session(s.handleGetDisk))
	return mux
}

type storageSpacesResponse struct {
	Spaces []StorageSpaceView `json:"spaces"`
}

func (s *StorageService) handleListSpaces(w http.ResponseWriter, r *http.Request, _ SessionPrincipal) {
	spaces, err := s.spaces.ListSpaces(r.Context())
	if err != nil {
		writeError(w, "storage", err)
		return
	}
	if spaces == nil {
		spaces = []StorageSpaceView{}
	}
	writeJSON(w, http.StatusOK, storageSpacesResponse{Spaces: spaces})
}

func (s *StorageService) handleGetSpace(w http.ResponseWriter, r *http.Request, _ SessionPrincipal) {
	view, err := s.spaces.GetSpace(r.Context(), r.PathValue("uid"))
	if err != nil {
		writeError(w, "storage", err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

// handleConfirmBaseline 确认基线(§4.3「接受 B 只更新基线」)。If-Match
// 是调用方读到的 entityVersion(upload commit 先例):缺席/非整数 428;
// CAS 与分类(NOT_FOUND/RESOURCE_VERSION_CONFLICT)
// 全在域,typed 拒绝逐字透传。成功应答只回 UID:基线推进后的当前事实
// 由客户端重读 GET 详情获得(§4.3:基于 B 重新提交)。
func (s *StorageService) handleConfirmBaseline(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	expected, err := strconv.ParseInt(r.Header.Get("If-Match"), 10, 64)
	if err != nil {
		writeError(w, "storage", errs.E(errs.CodePreconditionRequired,
			"storage: baseline confirmation requires an If-Match entity version (read the space first)",
			"field", "If-Match"))
		return
	}
	uid := r.PathValue("uid")
	if err := s.spaces.ConfirmBaseline(r.Context(), uid, expected, principal.UID); err != nil {
		writeError(w, "storage", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"uid": uid})
}

// handleReleaseSpace 停止管理(naslo-gf3e 验收 ③,§4.1「停止管理保留
// 实际资源」):Managed → External(CAS)+ 绑定行删除;解绑不卸载、不
// 格式化、不删数据——域 ReleaseSpace 的原语逐字透传。If-Match 是调用方
// 读到的 entityVersion(baseline 同形):缺席/非整数 428;stale 提交域回
// typed RESOURCE_VERSION_CONFLICT 携带当前版本。管理权威与基线确认同族
// (空间级管理决定,仅 NAS Admin),共用同一角色门。成功应答只回 UID:
// 停止管理后的当前事实由客户端重读 GET 详情获得。
func (s *StorageService) handleReleaseSpace(w http.ResponseWriter, r *http.Request, _ SessionPrincipal) {
	expected, err := strconv.ParseInt(r.Header.Get("If-Match"), 10, 64)
	if err != nil {
		writeError(w, "storage", errs.E(errs.CodePreconditionRequired,
			"storage: releasing a space requires an If-Match entity version (read the space first)",
			"field", "If-Match"))
		return
	}
	uid := r.PathValue("uid")
	if err := s.spaces.Release(r.Context(), uid, expected); err != nil {
		writeError(w, "storage", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"uid": uid})
}

type storageDisksResponse struct {
	// Scan 是本 boot 世代最新已结算扫描;该世代还没有任何扫描时如实
	// null(新 boot 永不继承上一 boot 的行)。
	Scan  *StorageScanView  `json:"scan"`
	Disks []StorageDiskView `json:"disks"`
}

func (s *StorageService) handleListDisks(w http.ResponseWriter, r *http.Request, _ SessionPrincipal) {
	scan, disks, err := s.disks.LatestScan(r.Context())
	if err != nil {
		writeError(w, "storage", err)
		return
	}
	if disks == nil {
		disks = []StorageDiskView{}
	}
	writeJSON(w, http.StatusOK, storageDisksResponse{Scan: scan, Disks: disks})
}

func (s *StorageService) handleGetDisk(w http.ResponseWriter, r *http.Request, _ SessionPrincipal) {
	view, err := s.disks.GetDisk(r.Context(), r.PathValue("device"))
	if err != nil {
		writeError(w, "storage", err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}
