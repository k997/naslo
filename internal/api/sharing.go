package api

import (
	"context"
	"encoding/json"
	"log"
	"net/http"
	"strconv"
	"time"

	"naslo/internal/errs"
)

// MaxSharingFolderBodyBytes / MaxSharingBindingBodyBytes:创建与挂接的请
// 求体预算(小定形;binding 配置对象是协议特有键值,域约束为合法 JSON
// 对象,无第二套上限)。
const (
	MaxSharingFolderBodyBytes  = 16 << 10
	MaxSharingBindingBodyBytes = 16 << 10
)

// SharingFolderView 是一条 shared_folders 行的投影(域 Folder 的逐字段
// 镜像;EntityVersion 是乐观并发计数器,删除经 If-Match 逐字回传)。
// ProtocolHidden/UIHidden 是隐藏两维(qna/02 §B10「协议层隐藏与 NAS UI
// 隐藏分开」):协议面消费 protocolHidden(SMB 渲染为 browseable=no),
// 产品列表消费 uiHidden;两维独立设置、互不派生。
type SharingFolderView struct {
	UID            string `json:"uid"`
	Name           string `json:"name"`
	SpaceUID       string `json:"spaceUid"`
	Path           string `json:"path"`
	ReadOnly       bool   `json:"readOnly"`
	ProtocolHidden bool   `json:"protocolHidden"`
	UIHidden       bool   `json:"uiHidden"`
	Status         string `json:"status"`
	EntityVersion  int64  `json:"entityVersion"`
	CreatedAt      string `json:"createdAt"`
	UpdatedAt      string `json:"updatedAt"`
}

// SharingFolderCreate 是创建(导入)请求体(域 FolderSpec 的镜像)。
// Name 是产品显示名(UNIQUE,含墓碑保留名);SpaceUID 必填;Path 是空间
// 视图根内的相对路径,域 NormalizePath 规范化落库(拒绝 ".." 逃逸/空
// 路径/NUL/超长/保留前缀);ReadOnly 是产品级收窄位;ProtocolHidden/
// UIHidden 是隐藏两维,缺省 false(既有共享行为不变)。词汇校验单点在域。
type SharingFolderCreate struct {
	Name           string `json:"name"`
	SpaceUID       string `json:"spaceUid"`
	Path           string `json:"path"`
	ReadOnly       bool   `json:"readOnly"`
	ProtocolHidden bool   `json:"protocolHidden"`
	UIHidden       bool   `json:"uiHidden"`
}

// SharingFolderUpdate 是更新请求体(PUT 全量替换:name/path/readOnly 与
// 隐藏两维都要携带,布尔缺省即 false——本面没有部分更新形状)。隐藏两维
// 独立替换(qna/02 §B10),改其一不经本面派生另一维。SpaceUID 不在体内:
// 一个共享不跨多个空间,跨空间是删除+重建(域裁决)。
type SharingFolderUpdate struct {
	Name           string `json:"name"`
	Path           string `json:"path"`
	ReadOnly       bool   `json:"readOnly"`
	ProtocolHidden bool   `json:"protocolHidden"`
	UIHidden       bool   `json:"uiHidden"`
}

// SharingBindingView 是一条 share_bindings 行的投影(域 Binding 的逐字段
// 镜像)。Config 是协议特有配置对象(域 ConfigJSON 存的是合法 JSON 对象
// 文本,投影为 wire 上的嵌套对象;域约束"未记录"=空串,本面如实省略)。
// AccessSemantics 是 NATIVE/POSIX_PORTABLE/WINDOWS_ACL 词汇(域冻结,
// 本面不复制校验);Status 是 Enabled/Disabled 事实(启停动词缺口见文件
// 头登记)。
type SharingBindingView struct {
	UID             string          `json:"uid"`
	FolderUID       string          `json:"folderUid"`
	Protocol        string          `json:"protocol"`
	ShareName       string          `json:"shareName"`
	AccessSemantics string          `json:"accessSemantics"`
	Config          json.RawMessage `json:"config,omitempty"`
	Status          string          `json:"status"`
	EntityVersion   int64           `json:"entityVersion"`
	CreatedAt       string          `json:"createdAt"`
	UpdatedAt       string          `json:"updatedAt"`
}

// SharingBindingCreate 是挂接请求体(域 BindingSpec 的镜像;Config 是
// 嵌套对象,本面携带原文、装配把它逐字转写为域 ConfigJSON 文本——域以
// DecodeStrict 复验 JSON 对象形状,重复键在两处都被拒)。
type SharingBindingCreate struct {
	Protocol        string          `json:"protocol"`
	ShareName       string          `json:"shareName"`
	AccessSemantics string          `json:"accessSemantics"`
	Config          json.RawMessage `json:"config,omitempty"`
}

// SharingDrainView 是一次协议撤权终止的三态回执投影(域
// ShareDrainReceipt 的逐字段镜像;§6.1「不能证明旧连接失效时报告范围与
// 状态」)。State 是 drained/still-connected/unknown;unknown 不是成功,
// 也不盲重试——Detail 携带范围与成因。
type SharingDrainView struct {
	State  string `json:"state"`
	Share  string `json:"share"`
	Detail string `json:"detail,omitempty"`
}

// SharingInstanceDispositionItem 是最后 binding 移除后对一个已登记实例
// 的 §5.2 处置陈述(§5.2 处置表:NAS-created 默认保留实例,用户明确
// cleanup 且重验后才可按确认范围停止/清除;External/Imported 默认仅结
// 束 NAS 管理关系/移除引用,保留外部实例——两种分支都不自动产生停止或
// 删除授权)。Disposition 词汇:instance-retained / reference-removed。
type SharingInstanceDispositionItem struct {
	InstanceUID string `json:"instanceUid"`
	Provider    string `json:"provider"`
	Creation    string `json:"creation"`
	Disposition string `json:"disposition"`
	Detail      string `json:"detail,omitempty"`
}

// SharingLastBindingDispositionView 是「删除了该协议最后一条 binding」
// 时的实例处置评估(§5.2:最后一条 NAS binding 被移除只意味着可以评估
// 实例处置,不自动产生停止或删除授权)。Instances 按该协议服务 Provider
// 类别的登记行逐一陈述;空集 = 本装配对该协议没有登记实例面(诚实缺席,
// 不是「无处置」的谎,Detail 携带成因)。
type SharingLastBindingDispositionView struct {
	Protocol     string                           `json:"protocol"`
	ProviderKind string                           `json:"providerKind,omitempty"`
	Instances    []SharingInstanceDispositionItem `json:"instances"`
	Detail       string                           `json:"detail,omitempty"`
}

// SharingBindingDeleteView 是删除 binding 的回执:行移除事实 + 协议腿
// 三态结局 + (该协议最后一条 binding 被移除时的)实例处置评估。
type SharingBindingDeleteView struct {
	BindingUID string           `json:"bindingUid"`
	FolderUID  string           `json:"folderUid"`
	Drain      SharingDrainView `json:"drain"`
	// LastBindingDisposition 仅在该协议已无任何 binding 时携带(其余
	// 场景实例处置无从谈起,omitted ≠ 评估过为空)。
	LastBindingDisposition *SharingLastBindingDispositionView `json:"lastBindingDisposition,omitempty"`
}

// SharingConflictWarning 是一条权限语义冲突告警(域 ConflictWarning 的
// 逐字段镜像,wire 标签逐字一致,呈现层可直接上屏)。Kind 固定
// PERMISSION_SEMANTICS_MISMATCH;Detail 逐字写明双方协议与语义。
type SharingConflictWarning struct {
	FolderUID string `json:"folderUid"`
	ProtocolA string `json:"protocolA"`
	ProtocolB string `json:"protocolB"`
	Kind      string `json:"kind"`
	Detail    string `json:"detail"`
}

// SharingNestedExportWarning 是一条 NFS 嵌套导出提示(naslo-uwy6;§5.2
// 「嵌套导出须提示权限范围和文件系统边界风险」)。ParentPath/ChildPath
// 是宿主侧规范化绝对路径(检测 = 路径祖先判定,providers/nfs.NestedExports
// 纯函数);Detail 逐字写明两种风险:父导出客户端可经父路径触及子目录
// (子导出的窄授权不构成对父客户端的边界)与跨文件系统嵌套的边界行为
// 差异。提示不阻塞写入(§5.2「不强行统一」同款姿态:提示缺口,不是
// 数据逃逸)。
type SharingNestedExportWarning struct {
	ParentPath string `json:"parentPath"`
	ChildPath  string `json:"childPath"`
	Detail     string `json:"detail"`
}

// SharingSurface 是 sharing 传输面的消费者侧小接口(装配在
// internal/domain/sharing 之上实现;typed 拒绝逐字透传)。
type SharingSurface interface {
	ListFolders(ctx context.Context) ([]SharingFolderView, error)
	GetFolder(ctx context.Context, uid string) (SharingFolderView, error)
	CreateFolder(ctx context.Context, in SharingFolderCreate) (SharingFolderView, error)
	UpdateFolder(ctx context.Context, uid string, expectedVersion int64, in SharingFolderUpdate) (SharingFolderView, error)
	// DeleteFolder 的 actor 是会话主体(naslo-2ea0:share.delete 审计行随
	// 墓碑事务落账,actor 由本面透传)。
	DeleteFolder(ctx context.Context, uid string, expectedVersion int64, actor string) error
	ListBindings(ctx context.Context, folderUID string) ([]SharingBindingView, error)
	CreateBinding(ctx context.Context, folderUID string, in SharingBindingCreate) (SharingBindingView, []SharingConflictWarning, error)
	// EnableBinding/DisableBinding 是启停动词的传输形状(naslo-lzw):
	// expectedVersion 是调用方读到的 entityVersion(If-Match 通道);域
	// 事实切换 + 装配侧协议渲染/Apply 的 typed 拒绝逐字透传。
	EnableBinding(ctx context.Context, folderUID, bindingUID string, expectedVersion int64) (SharingBindingView, error)
	DisableBinding(ctx context.Context, folderUID, bindingUID string, expectedVersion int64) (SharingBindingView, error)
	// DeleteBinding 是 binding 移除的传输形状(naslo-allv;§5.2「停用或
	// 删除 binding 只处理其协议资源」):expectedVersion 是调用方读到的
	// entityVersion(If-Match 通道)。域先协议腿(撤权终止,三态回执)
	// 后行移除,装配随后驱动该协议渲染腿;回执携带 drain 三态与(最后
	// 一条 binding 场景的)实例处置评估。typed 拒绝逐字透传。
	DeleteBinding(ctx context.Context, folderUID, bindingUID string, expectedVersion int64) (SharingBindingDeleteView, error)
	FolderConflicts(ctx context.Context, folderUID string) ([]SharingConflictWarning, error)
}

// SharingAuthorizer checks NAS Admin for Shared Folder/binding management.
// Ordinary data access remains governed by Storage authorization.
type SharingAuthorizer func(principal SessionPrincipal) error

// SharingDeps 是装配注入面。Surface、Sessions 与 Authorize 必填(构造期
// fail-closed:没有会话门或角色门的共享面不允许存在)。Instances 可选
// (nil = 实例级读路由——登记清单 admin 门 + 影响面预检会话门——不挂载,
// 面缺席诚实呈现)。
// FTPSFTP 可选:nil = FTP/SFTP 四条路由不挂载(面缺席诚实呈现——生产装配
// 无条件注入,见 cmd/nasd(已退役,naslo-mht4)/sftpwiring.go);FTPSFTPAuthorize 在 FTPSFTP
// 注入时必填(naslo-89e3,协议账号面 admin 门)。
type SharingDeps struct {
	Surface   SharingSurface
	Instances SharingInstancesSurface // 可选;nil = 无实例级路由
	// NestedExportHints 是 NFS 嵌套导出提示的计算缝(naslo-uwy6;可选;
	// nil = 本装配没有 NFS 渲染面,create 应答如实省略提示字段)。成功
	// create 后调用一次,提示集随 201 应答携带(与语义冲突告警同一随行
	// 通道,不阻塞写入);计算失败 typed 留痕、字段如实缺席——创建事实
	// 与协议腿回执已由 surface 结算,这里是派生数据的呈现面,不因提示
	// 失败推翻已成立的应答。
	NestedExportHints func(ctx context.Context) ([]SharingNestedExportWarning, error)
	// FTPSFTP 是 FTP/SFTP(SFTPGo)Provider 的观察与运行时账号供给面
	// (naslo-gdd;可选;nil = 四条路由不挂载,面缺席诚实呈现——生产装配
	// 无条件注入,见 cmd/nasd(已退役,naslo-mht4)/sftpwiring.go)。
	FTPSFTP SharingFTPSFTPSurface
	// FTPSFTPAuthorize 是 FTP/SFTP 协议账号面(users 读回 + 供给/撤回)的
	// 当前 NAS Admin 角色门。FTPSFTP 注入时必填；缺失即拒绝装配。
	FTPSFTPAuthorize SharingFTPSFTPAuthorizer
	// FTPSFTPReauth 是协议账号供给/撤回的 5 分钟单次步升守卫(naslo-ipkw7.1;
	// §4.1「凭据变更」清单。SMB 凭据供给同族,identity_admin.go 的
	// reserveSensitiveMutation 先例)。FTPSFTP 注入时必填:角色门只裁「谁
	// 能做」,步升才证明「此刻由本人授权了这次具体变更」——没有步升的
	// 凭据写面不允许上线(fail-closed,构造期拒绝),不是可选美化。
	FTPSFTPReauth ReauthProtector
	Sessions      SessionResolver
	Authorize     SharingAuthorizer
	Now           func() time.Time // nil → time.Now
}

// SharingService 服务 /api/v1/sharing。
type SharingService struct {
	surface           SharingSurface
	instances         SharingInstancesSurface
	nestedExportHints func(ctx context.Context) ([]SharingNestedExportWarning, error)
	ftsftp            SharingFTPSFTPSurface
	ftpsftpAuthorize  SharingFTPSFTPAuthorizer
	ftpsftpReauth     ReauthProtector
	sessions          SessionResolver
	authorize         SharingAuthorizer
	now               func() time.Time
}

// NewSharingService 接线共享面。
func NewSharingService(deps SharingDeps) (*SharingService, error) {
	if deps.Surface == nil {
		return nil, errs.E(errs.CodeInternal, "api: sharing requires a surface")
	}
	if deps.Sessions == nil {
		return nil, errs.E(errs.CodeInternal, "api: sharing requires a session resolver")
	}
	if deps.Authorize == nil {
		return nil, errs.E(errs.CodeInternal, "api: sharing requires an authorizer")
	}
	if deps.FTPSFTP != nil && deps.FTPSFTPAuthorize == nil {
		return nil, errs.E(errs.CodeInternal, "api: sharing ftpsftp surface requires an authorizer")
	}
	// 凭据供给/撤回是敏感写面(naslo-ipkw7.1):没有步升守卫时拒绝装配这
	// 张面,而不是静默降级成「只有角色门」。测试桩与部署装配都必须显式
	// 提供守卫——这正是让缺口在构造期暴露的意义。
	if deps.FTPSFTP != nil && deps.FTPSFTPReauth == nil {
		return nil, errs.E(errs.CodeInternal, "api: sharing ftpsftp surface requires a step-up (reauth) guard for credential supply and withdrawal")
	}
	now := deps.Now
	if now == nil {
		now = time.Now
	}
	return &SharingService{surface: deps.Surface, instances: deps.Instances,
		nestedExportHints: deps.NestedExportHints,
		ftsftp:            deps.FTPSFTP,
		ftpsftpAuthorize:  deps.FTPSFTPAuthorize,
		ftpsftpReauth:     deps.FTPSFTPReauth,
		sessions:          deps.Sessions, authorize: deps.Authorize, now: now}, nil
}

// Handler 构建本面路由。方法+路径模式让未注册方法一律 405。
func (s *SharingService) Handler() http.Handler {
	mux := http.NewServeMux()
	g := newSessionGate(s.sessions, s.now, "sharing")
	mux.Handle("GET /api/v1/sharing/folders", g.session(s.handleListFolders))
	mux.Handle("POST /api/v1/sharing/folders", g.admin(principalAdmin(s.authorize), s.handleCreateFolder))
	mux.Handle("GET /api/v1/sharing/folders/{uid}", g.session(s.handleGetFolder))
	mux.Handle("PUT /api/v1/sharing/folders/{uid}", g.admin(principalAdmin(s.authorize), s.handleUpdateFolder))
	mux.Handle("DELETE /api/v1/sharing/folders/{uid}", g.admin(principalAdmin(s.authorize), s.handleDeleteFolder))
	mux.Handle("GET /api/v1/sharing/folders/{uid}/bindings", g.session(s.handleListBindings))
	mux.Handle("POST /api/v1/sharing/folders/{uid}/bindings", g.admin(principalAdmin(s.authorize), s.handleCreateBinding))
	mux.Handle("POST /api/v1/sharing/folders/{uid}/bindings/{bindingUid}/enable", g.admin(principalAdmin(s.authorize), s.handleBindingEnable))
	mux.Handle("POST /api/v1/sharing/folders/{uid}/bindings/{bindingUid}/disable", g.admin(principalAdmin(s.authorize), s.handleBindingDisable))
	mux.Handle("DELETE /api/v1/sharing/folders/{uid}/bindings/{bindingUid}", g.admin(principalAdmin(s.authorize), s.handleBindingDelete))
	mux.Handle("GET /api/v1/sharing/folders/{uid}/conflicts", g.session(s.handleFolderConflicts))
	// Optional read-only instance surface; production injects it. The list
	// (naslo-6gtip) rides the admin gate — registration rows are this NAS's
	// infrastructure topology (externalrepo 读面提门 naslo-5exs 同判法);
	// the per-instance impact pre-check keeps its session gate (the
	// confirmation-flow UI leg, naslo-lim.2).
	if s.instances != nil {
		mux.Handle("GET /api/v1/sharing/instances", g.admin(principalAdmin(s.authorize), s.handleListInstances))
		mux.Handle("GET /api/v1/sharing/instances/{instanceUid}/impact", g.session(s.handleInstanceImpact))
	}
	// FTP/SFTP(SFTPGo)观察与运行时账号供给组(naslo-gdd,sharing_ftpsftp.go):
	// 仅在装配注入 FTPSFTP surface 时存在——缺席落 404(诚实缺席);生产
	// 装配无条件注入,manifest/spec 同批在册。
	if s.ftsftp != nil {
		mux.Handle("GET /api/v1/sharing/ftpsftp/{instanceUid}/observation", g.session(s.handleFTPSFTPObservation))
		mux.Handle("GET /api/v1/sharing/ftpsftp/{instanceUid}/users", g.admin(principalAdmin(s.ftpsftpAuthorize), s.handleFTPSFTPUsersList))
		mux.Handle("PUT /api/v1/sharing/ftpsftp/{instanceUid}/users/{username}", g.admin(principalAdmin(s.ftpsftpAuthorize), s.handleFTPSFTPUserSet))
		mux.Handle("DELETE /api/v1/sharing/ftpsftp/{instanceUid}/users/{username}", g.admin(principalAdmin(s.ftpsftpAuthorize), s.handleFTPSFTPUserClear))
	}
	return mux
}

type sharingFoldersResponse struct {
	Folders []SharingFolderView `json:"folders"`
}

func (s *SharingService) handleListFolders(w http.ResponseWriter, r *http.Request, _ SessionPrincipal) {
	folders, err := s.surface.ListFolders(r.Context())
	if err != nil {
		writeError(w, "sharing", err)
		return
	}
	if folders == nil {
		folders = []SharingFolderView{}
	}
	writeJSON(w, http.StatusOK, sharingFoldersResponse{Folders: folders})
}

// handleCreateFolder 创建(=导入已有目录)。写族管理角色门先于形状门
// (naslo-t80)。域准入(空间不存在/路径重叠/名字撞墓碑)typed 拒绝逐字
// 透传;uid 服务端铸造,请求体没有 uid。
func (s *SharingService) handleCreateFolder(w http.ResponseWriter, r *http.Request, _ SessionPrincipal) {
	var in SharingFolderCreate
	if !decodeJSON(w, r, "sharing", &in, MaxSharingFolderBodyBytes) {
		return
	}
	view, err := s.surface.CreateFolder(r.Context(), in)
	if err != nil {
		writeError(w, "sharing", err)
		return
	}
	writeJSON(w, http.StatusCreated, view)
}

func (s *SharingService) handleGetFolder(w http.ResponseWriter, r *http.Request, _ SessionPrincipal) {
	view, err := s.surface.GetFolder(r.Context(), r.PathValue("uid"))
	if err != nil {
		writeError(w, "sharing", err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

// handleDeleteFolder 停止共享。写族管理角色门(naslo-t80)。If-Match 是
// 调用方读到的 entityVersion(upload commit 先例):缺席/非整数 428;其余
// 判断(CAS、墓碑、存在性)全在域,typed 拒绝逐字透传。
func (s *SharingService) handleDeleteFolder(w http.ResponseWriter, r *http.Request, p SessionPrincipal) {
	expected, err := strconv.ParseInt(r.Header.Get("If-Match"), 10, 64)
	if err != nil {
		writeError(w, "sharing", errs.E(errs.CodePreconditionRequired,
			"sharing: delete requires an If-Match entity version (read the folder first)",
			"field", "If-Match"))
		return
	}
	if err := s.surface.DeleteFolder(r.Context(), r.PathValue("uid"), expected, p.UID); err != nil {
		writeError(w, "sharing", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"uid": r.PathValue("uid")})
}

// handleUpdateFolder 更新(PUT 全量替换)。写族管理角色门(naslo-t80)
// 先于 If-Match 门。If-Match 是调用方读到的 entityVersion,与 DELETE 同
// 一门(缺席/非整数 428,面零接触);全量体严格解码;其余判断(存在性/
// 墓碑/重叠/撞名/CAS)全在域,typed 拒绝逐字透传,成功应答更新后的投影
// (entityVersion 前进,可作下一轮门)。
func (s *SharingService) handleUpdateFolder(w http.ResponseWriter, r *http.Request, _ SessionPrincipal) {
	expected, err := strconv.ParseInt(r.Header.Get("If-Match"), 10, 64)
	if err != nil {
		writeError(w, "sharing", errs.E(errs.CodePreconditionRequired,
			"sharing: update requires an If-Match entity version (read the folder first)",
			"field", "If-Match"))
		return
	}
	var in SharingFolderUpdate
	if !decodeJSON(w, r, "sharing", &in, MaxSharingFolderBodyBytes) {
		return
	}
	view, err := s.surface.UpdateFolder(r.Context(), r.PathValue("uid"), expected, in)
	if err != nil {
		writeError(w, "sharing", err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

type sharingBindingsResponse struct {
	FolderUID string               `json:"folderUid"`
	Bindings  []SharingBindingView `json:"bindings"`
}

func (s *SharingService) handleListBindings(w http.ResponseWriter, r *http.Request, _ SessionPrincipal) {
	bindings, err := s.surface.ListBindings(r.Context(), r.PathValue("uid"))
	if err != nil {
		writeError(w, "sharing", err)
		return
	}
	if bindings == nil {
		bindings = []SharingBindingView{}
	}
	writeJSON(w, http.StatusOK, sharingBindingsResponse{
		FolderUID: r.PathValue("uid"),
		Bindings:  bindings,
	})
}

type sharingBindingCreatedResponse struct {
	Binding  SharingBindingView       `json:"binding"`
	Warnings []SharingConflictWarning `json:"warnings"`
	// NestedExportWarnings 是 NFS 嵌套导出提示集(naslo-uwy6);仅在装配
	// 注入了提示计算缝时呈现(空集是 [];缝缺席 = 本装配没有 NFS 渲染
	// 面,字段如实省略,omitted ≠ 评估过为空)。指针形态承载「计算过的
	// 空集」与「未计算」的区分:空切片经 *[] 渲染成 []。
	NestedExportWarnings *[]SharingNestedExportWarning `json:"nestedExportWarnings,omitempty"`
}

// handleCreateBinding 挂协议 binding。写族管理角色门(naslo-t80)先于
// 形状门。成功应答随行该 folder 当前的权限语义冲突告警集(域
// CreateBinding 契约)与 NFS 嵌套导出提示集(naslo-uwy6;§5.2「嵌套导
// 出须提示权限范围和文件系统边界风险」——提示不阻塞写入);空集是 []
// 不是 null。
func (s *SharingService) handleCreateBinding(w http.ResponseWriter, r *http.Request, _ SessionPrincipal) {
	var in SharingBindingCreate
	if !decodeJSON(w, r, "sharing", &in, MaxSharingBindingBodyBytes) {
		return
	}
	binding, warnings, err := s.surface.CreateBinding(r.Context(), r.PathValue("uid"), in)
	if err != nil {
		writeError(w, "sharing", err)
		return
	}
	if warnings == nil {
		warnings = []SharingConflictWarning{}
	}
	resp := sharingBindingCreatedResponse{
		Binding:  binding,
		Warnings: warnings,
	}
	// 嵌套导出提示(naslo-uwy6):create 成功后计算当前导出集的父子对,
	// 随行呈现;计算失败 typed 留痕、字段如实缺席(创建事实已成立,提示
	// 是派生数据的呈现面,不因它推翻应答)。
	if s.nestedExportHints != nil {
		hints, herr := s.nestedExportHints(r.Context())
		switch {
		case herr != nil:
			log.Printf("api: sharing nested export hints unavailable after binding create (%s/%s): %v",
				r.PathValue("uid"), binding.UID, herr)
		default:
			if hints == nil {
				hints = []SharingNestedExportWarning{}
			}
			resp.NestedExportWarnings = &hints
		}
	}
	writeJSON(w, http.StatusCreated, resp)
}

type sharingConflictsResponse struct {
	FolderUID string                   `json:"folderUid"`
	Warnings  []SharingConflictWarning `json:"warnings"`
}

// handleBindingEnable/handleBindingDisable 是启停动词的传输形状
// (naslo-lzw):If-Match 是调用方读到的 entityVersion(缺席/非整数
// 428,面零接触);bindingUid 来自路径段,与 folder 的归属核对了传输
// 事实外的其余判断(存在性/CAS/幂等)全在域,typed 拒绝逐字透传。
// 成功应答启停后的库内实际行(200——幂等收敛也是常态结果,不是 201)。
func (s *SharingService) handleBindingEnable(w http.ResponseWriter, r *http.Request, _ SessionPrincipal) {
	s.handleBindingToggle(w, r, true)
}

func (s *SharingService) handleBindingDisable(w http.ResponseWriter, r *http.Request, _ SessionPrincipal) {
	s.handleBindingToggle(w, r, false)
}

func (s *SharingService) handleBindingToggle(w http.ResponseWriter, r *http.Request, enable bool) {
	expected, err := strconv.ParseInt(r.Header.Get("If-Match"), 10, 64)
	if err != nil {
		writeError(w, "sharing", errs.E(errs.CodePreconditionRequired,
			"sharing: the binding toggle requires an If-Match entity version (read the binding first)",
			"field", "If-Match"))
		return
	}
	folderUID, bindingUID := r.PathValue("uid"), r.PathValue("bindingUid")
	var view SharingBindingView
	if enable {
		view, err = s.surface.EnableBinding(r.Context(), folderUID, bindingUID, expected)
	} else {
		view, err = s.surface.DisableBinding(r.Context(), folderUID, bindingUID, expected)
	}
	if err != nil {
		writeError(w, "sharing", err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

// handleBindingDelete 是 binding 移除的传输形状(naslo-allv):写族管理
// 角色门先于 If-Match 门。If-Match 是调用方读到的 entityVersion(缺席/
// 非整数 428,面零接触);bindingUid 来自路径段,与 folder 的归属核对
// 了传输事实;其余判断(存在性/CAS/协议腿/处置评估)全在域与装配,
// typed 拒绝逐字透传。成功应答移除回执(drain 三态 + 最后一条 binding
// 场景的实例处置评估)。
func (s *SharingService) handleBindingDelete(w http.ResponseWriter, r *http.Request, _ SessionPrincipal) {
	expected, err := strconv.ParseInt(r.Header.Get("If-Match"), 10, 64)
	if err != nil {
		writeError(w, "sharing", errs.E(errs.CodePreconditionRequired,
			"sharing: the binding delete requires an If-Match entity version (read the binding first)",
			"field", "If-Match"))
		return
	}
	view, err := s.surface.DeleteBinding(r.Context(), r.PathValue("uid"), r.PathValue("bindingUid"), expected)
	if err != nil {
		writeError(w, "sharing", err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

// handleFolderConflicts 权限语义冲突告警查询(派生数据,域随时重算)。
// 未知 folder 与零冲突的区分在域(未知 folder typed NOT_FOUND 逐字透传;
// FolderConflicts 复用 listBindings 的 NOT_FOUND),本面不吞。
func (s *SharingService) handleFolderConflicts(w http.ResponseWriter, r *http.Request, _ SessionPrincipal) {
	warnings, err := s.surface.FolderConflicts(r.Context(), r.PathValue("uid"))
	if err != nil {
		writeError(w, "sharing", err)
		return
	}
	if warnings == nil {
		warnings = []SharingConflictWarning{}
	}
	writeJSON(w, http.StatusOK, sharingConflictsResponse{
		FolderUID: r.PathValue("uid"),
		Warnings:  warnings,
	})
}
