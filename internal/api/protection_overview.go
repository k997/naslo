package api

// protection_overview.go — 数据保护四分区聚合 HTTP 传输(naslo-dpt.3,
// architecture.md §8.1「数据保护产品入口四分区 Snapshot/Backup/Sync/
// Version History;Shared Folder 上展示保护状态」)。四分区的可用性裁决
// 与缺席词的全部语义在 internal/domain/protection(overview.go):聚合
// 是读投影,各分区缺席如实(typed reason 逐字),本面只是这些域面的传
// 输投影,不复制任何语义。
//
// 端点(读域签名后定,裁决依据随端点):
//
//	GET /api/v1/protection/overview
//	    全域问法:四分区各答其门(snapshot 引擎缺席 = 诚实禁用态;
//	    backup 任务列表+最近活动;sync jobs 读面;version history =
//	    dpt.2 sources 门)。
//	GET /api/v1/protection/overview?spaceUid=&path=
//	    folder 问法(Shared Folder 详情的保护状态块):同一应答形状,
//	    backup/sync 只携带与该 folder 关联的任务(关联语义=锚下段边界
//	    重叠 / 端点空间+scope 覆盖,域内 delete_guard 既有判定),version
//	    history 的 backup 腿按 folder 路径答。两参数必须同在或同缺
//	    (单边 = typed SCHEMA_INVALID,寻址不完整不猜)。
//
// 寻址解析与锚裁决在装配:spaceUid/path 是客户端既有事实(sharing
// folder 行的逐字字段),装配把它们解析成域 FolderScope(绑定挂载根
// 锚);解析不到锚 = typed NOT_FOUND(folder 的保护状态无法在不存在的
// 挂载事实上评估,拒绝评估而不是答「无保护」)。域侧语法校验单点在域
// (typed 422 逐字透传)。
//
// 依赖方向(snapshot.go/versions.go 同款,archtest 规则 (b)/(e)):
// api 不 import internal/domain/protection(test-only 例外);域事实经
// ProtectionOverviewSurface 消费者小接口进入,视图是本文件的投影类型
// (装配逐字段搬运;缺席词逐字)。typed 拒绝逐字透传。
//
// 面内纪律(versions.go 同款):会话门 SessionCookieName+
// SessionResolver;纯读,无请求体,无幂等键(没有可重放的结局);
// 错误一律 errs 信封;CSRF 由装配层 CSRFMiddleware 包裹本 mux;读写
// 管道是本面私有副本(独立命名 overview*)。

import (
	"context"
	"net/http"
	"time"

	"naslo/internal/errs"
)

// 问法词汇(wire 词;应答回显客户端所问)。
const (
	// OverviewScopeGlobal 全域问法(无 folder 寻址)。
	OverviewScopeGlobal = "global"
	// OverviewScopeFolder folder 问法(spaceUid+path 寻址)。
	OverviewScopeFolder = "folder"
)

// ProtectionPartitionView 是一个分区可用性裁决的投影(域 PartitionStatus
// 逐字段镜像):available=false 时 reason 逐字携带缺席词(不伪造可用,
// 不把缺席折叠成「一切正常」)。
type ProtectionPartitionView struct {
	Partition string `json:"partition"`
	Available bool   `json:"available"`
	Reason    string `json:"reason,omitempty"`
}

// BackupTaskFactView 是一条备份任务总览事实的投影(域 BackupTaskFact 逐
// 字段镜像)。lastActivity 是该任务最新接受点的捕获时刻,空串 = 从未运行
// (事实缺席省略,绝不造零值冒充)。
type BackupTaskFactView struct {
	UID          string `json:"uid"`
	Name         string `json:"name"`
	Source       string `json:"source"`
	Enabled      bool   `json:"enabled"`
	LastActivity string `json:"lastActivity,omitempty"`
}

// SyncJobFactView 是一条同步任务总览事实的投影(域 SyncJobFact 逐字段
// 镜像;sync 读面的寻址子集,装配从 sync 域投影)。scope 为空 = 空间根;
// activeRunState 缺席 = 无在途 run(省略);deleteAuthorized 是镜像删除
// 传播的作业级授权事实(false 恒在场——删除传播是否已授权是 folder 保
// 护状态的用户有权看到的事实)。
type SyncJobFactView struct {
	UID              string `json:"uid"`
	Direction        string `json:"direction"`
	Mode             string `json:"mode,omitempty"`
	SourceSpaceUID   string `json:"sourceSpaceUid"`
	SourceScope      string `json:"sourceScope,omitempty"`
	DestSpaceUID     string `json:"destSpaceUid"`
	DestScope        string `json:"destScope,omitempty"`
	ActiveRunState   string `json:"activeRunState,omitempty"`
	OpenConflicts    int    `json:"openConflicts"`
	DeleteAuthorized bool   `json:"deleteAuthorized"`
}

// BackupOverviewView 是 backup 分区应答的投影:任务集全域全列、folder
// 问法只携带关联任务(缺席词说明哪个集合为空——缺席是裁决不是藏匿)。
type BackupOverviewView struct {
	Status       ProtectionPartitionView `json:"status"`
	LastActivity string                  `json:"lastActivity,omitempty"`
	Tasks        []BackupTaskFactView    `json:"tasks"`
}

// SyncOverviewView 是 sync 分区应答的投影。
type SyncOverviewView struct {
	Status ProtectionPartitionView `json:"status"`
	Jobs   []SyncJobFactView       `json:"jobs"`
}

// VersionsOverviewView 是 version history 分区应答的投影:逐来源诚实状
// 态(dpt.2 sources 门原样;复用 VersionSourceView,wire 标签零漂移)。
type VersionsOverviewView struct {
	Status  ProtectionPartitionView `json:"status"`
	Sources []VersionSourceView     `json:"sources"`
}

// ProtectionOverviewView 是四分区聚合应答的投影。scope 回显问法
// (global/folder);folder 问法回显 spaceUid+path(path 是 canonical
// 化后的形状)。空集一律 [] 不是 null。
type ProtectionOverviewView struct {
	Scope    string                  `json:"scope"`
	SpaceUID string                  `json:"spaceUid,omitempty"`
	Path     string                  `json:"path,omitempty"`
	Snapshot ProtectionPartitionView `json:"snapshot"`
	Backup   BackupOverviewView      `json:"backup"`
	Sync     SyncOverviewView        `json:"sync"`
	Versions VersionsOverviewView    `json:"versionHistory"`
}

// ProtectionOverviewSurface 是聚合传输面的消费者侧小接口(装配在
// internal/domain/protection 之上实现;typed 拒绝逐字透传)。spaceUid
// 与 path 同空 = 全域问法,同非空 = folder 问法(装配负责寻址解析与
// 锚裁决;单边寻址 typed SCHEMA_INVALID)。principal 是逐主体授权半环
// (naslo-6u7jx):backup 任务按 AuthorizeTaskRead 同链逐行过滤、sync
// 任务按主体可见集过滤、folder 问法先过空间读授权——聚合面与
// /backup/tasks、/sync/jobs 读面同事实同权(zcpo/38fbb8d 已确立的
// 敏感级判定,overview 面不再漏网)。
type ProtectionOverviewSurface interface {
	ProtectionOverview(ctx context.Context, principal, spaceUid, path string) (ProtectionOverviewView, error)
}

// ProtectionOverviewDeps 是装配注入面。Surface 与 Sessions 必填(构造期
// fail-closed:没有会话门的保护状态面不允许存在)。
type ProtectionOverviewDeps struct {
	Surface  ProtectionOverviewSurface
	Sessions SessionResolver
	Now      func() time.Time // nil → time.Now
}

// ProtectionOverviewService 服务 /api/v1/protection/overview。
type ProtectionOverviewService struct {
	surface  ProtectionOverviewSurface
	sessions SessionResolver
	now      func() time.Time
}

// NewProtectionOverviewService 接线聚合面。
func NewProtectionOverviewService(deps ProtectionOverviewDeps) (*ProtectionOverviewService, error) {
	if deps.Surface == nil {
		return nil, errs.E(errs.CodeInternal, "api: protection overview requires a surface")
	}
	if deps.Sessions == nil {
		return nil, errs.E(errs.CodeInternal, "api: protection overview requires a session resolver")
	}
	now := deps.Now
	if now == nil {
		now = time.Now
	}
	return &ProtectionOverviewService{surface: deps.Surface, sessions: deps.Sessions, now: now}, nil
}

// Handler 构建本面路由。方法+路径模式让未注册方法一律 405。
func (s *ProtectionOverviewService) Handler() http.Handler {
	mux := http.NewServeMux()
	g := newSessionGate(s.sessions, s.now, "overview")
	mux.Handle("GET /api/v1/protection/overview", g.session(s.handleOverview))
	return mux
}

// handleOverview 四分区聚合:两寻址参数逐字转发(单边寻址的形状裁决
// 单点在装配/域);纯读,无请求体。
func (s *ProtectionOverviewService) handleOverview(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	spaceUid := r.URL.Query().Get("spaceUid")
	path := r.URL.Query().Get("path")
	view, err := s.surface.ProtectionOverview(r.Context(), principal.UID, spaceUid, path)
	if err != nil {
		writeError(w, "overview", err)
		return
	}
	view.Backup.Tasks = normalizeOverviewTasks(view.Backup.Tasks)
	view.Sync.Jobs = normalizeOverviewJobs(view.Sync.Jobs)
	view.Versions.Sources = normalizeVersionSources(view.Versions.Sources)
	writeJSON(w, http.StatusOK, view)
}

// normalizeOverviewTasks/... 空集 [] 化(notify/trash 同纪律;域投影零
// 改字的边界内正规化)。
func normalizeOverviewTasks(v []BackupTaskFactView) []BackupTaskFactView {
	if v == nil {
		return []BackupTaskFactView{}
	}
	return v
}

func normalizeOverviewJobs(v []SyncJobFactView) []SyncJobFactView {
	if v == nil {
		return []SyncJobFactView{}
	}
	return v
}
