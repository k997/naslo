package api

// externaldiscovery.go — 外部备份发现/导入 HTTP 传输(naslo-qipo 装配票;
// 判定与裁决全部在 internal/domain/protection external_discovery.go 的
// naslo-dpt.9 判定表,本面零复制语义,只做传输投影):
//
//	GET /api/v1/protection/external/discoveries
//	    扫描端点:全部已接线通道的现场重推导(纯读,零持久化、零 spawn)
//	    + 通道状态行投影。通道降级词(BINARY_ABSENT/PARSER_UNPINNED/
//	    NO_FILES/TRUNCATED/SCAN_FAILED)与行内判定词(importable/
//	    importVerdict)如实上屏,不静默降级;发现面未接线 = typed
//	    EXTERNAL_UNSUPPORTED(409)+ details.reason=
//	    EXTERNAL_DISCOVERY_NOT_WIRED 逐字透传(fail-closed,不 fail-open
//	    ——absence is expressed by NOT calling EnableExternalDiscovery,
//	    域面回答 typed 禁用态)。发现行不是登记行:不进 externalrepo 账本
//	    (dpt.9 裁决——未验证的发现混进登记簿就是伪造验证)。
//	POST /api/v1/protection/external/discoveries/{discoveryUid}/import
//	    导入端点:域 ImportDiscoveredBackup 现场重推导 + 重判定,只把
//	    IMPORTABLE 行写成一行 Backup Task(域 CreateTask 受理门,导入=手
//	    动任务零执行:绝不运行用户脚本、绝不创建 operation、日程恒手动/
//	    保留恒关闭)。不可导入行 typed 拒(EXTERNAL_UNSUPPORTED 409,
//	    details.reason=判定 reason 词逐字透传);发现行现场漂移/寻址过期
//	    = NOT_FOUND 404(域不猜旧 UID)。
//
// 角色门(naslo-t80 家族,externalrepo.go 同构):扫描盘点的是宿主管理
// 事实(系统 crontab、系统 unit、管理员脚本路径——identity host-users
// 裁决同款:宿主枚举是管理事实),导入向备份任务账本写入生产任务;两端
// 点过会话门 + 注入的管理角色门。构造期 nil 门拒绝(fail-open 禁止,
// externalrepo.go ExternalRepoAuthorizer 同裁决)。
//
// 无幂等键:导入=一行任务受理,无凭据密封、无 operation 提交,失败重试
// 重新执行(sync job create 同族;可重放结局账本只属于密封/建操作族)。
// 重复导入同一 UID 会得到第二个任务(uid 服务端铸造)——导入不是登记簿
// 写入,发现行纯读不因导入改变。
//
// 依赖方向(externalrepo.go 同款,archtest 规则 (e)):api 不 import
// internal/domain/protection;域事实经 ExternalBackupDiscoverySurface 消费者
// 小接口进入,视图是本文件的投影类型(装配逐字段搬运;域 wire 标签逐字
// 镜像)。typed 拒绝逐字透传。
//
// 面内纪律(externalrepo.go 同款):会话门 SessionCookieName+
// SessionResolver;JSON 严格解码;错误一律 errs 信封;CSRF 由装配层
// CSRFMiddleware 包裹本 mux;读写管道是本面私有副本(独立命名
// discovery*,不与并行改动中的既有文件共享非导出符号)。

import (
	"context"
	"net/http"
	"time"

	"naslo/internal/errs"
)

// MaxExternalDiscoveryImportBodyBytes 是导入请求体预算(单词小定形:
// name 一字段;任务名词汇 1–256 字节的受理门在域)。
const MaxExternalDiscoveryImportBodyBytes = 4 << 10

// ExternalBackupDiscoveryView 是一条发现行的投影(域
// ExternalBackupDiscovery 逐字段镜像;Line 是逐字原文,NAS 不读取、不
// 解释行内引用的凭据文件/变量——那是原文的一部分)。State 是
// PARSED/OPAQUE 二词;ImportVerdict 是判定 reason 词(Importable=true
// 时恒为 DISCOVERY_IMPORTABLE;词表见域判定表,本面不解释)。
type ExternalBackupDiscoveryView struct {
	UID           string   `json:"uid"`
	Channel       string   `json:"channel"`
	Origin        string   `json:"origin"`
	Line          string   `json:"line"`
	Engine        string   `json:"engine,omitempty"`
	SubCommand    string   `json:"subCommand,omitempty"`
	State         string   `json:"state"`
	Sources       []string `json:"sources,omitempty"`
	Target        string   `json:"target,omitempty"`
	ScheduleWord  string   `json:"scheduleWord,omitempty"`
	Importable    bool     `json:"importable"`
	ImportVerdict string   `json:"importVerdict"`
	ObservedAt    string   `json:"observedAt"`
}

// ExternalDiscoveryChannelView 是一条通道盘点行的投影(域
// DiscoveryChannelStatus 逐字段镜像):Reason 是通道自身的可用性事实词
// (AVAILABLE/BINARY_ABSENT/NO_FILES/PARSER_UNPINNED/SCAN_FAILED/
// TRUNCATED 闭词汇,降级如实),LinesSeen/RowsEmitted/Unrecognized 是
// 盘点计数——视图声明自己没展示什么:未识别行只计数不投影(域裁决)。
type ExternalDiscoveryChannelView struct {
	Channel      string `json:"channel"`
	Available    bool   `json:"available"`
	Reason       string `json:"reason"`
	Detail       string `json:"detail,omitempty"`
	LinesSeen    int    `json:"linesSeen"`
	RowsEmitted  int    `json:"rowsEmitted"`
	Unrecognized int    `json:"unrecognized"`
}

// ExternalDiscoveriesView 是扫描应答:发现行 + 每通道一条盘点行。零行
// 是寻常答案(盘点缺席不是错误);空集恒 [] 不落 null。
type ExternalDiscoveriesView struct {
	Discoveries []ExternalBackupDiscoveryView  `json:"discoveries"`
	Channels    []ExternalDiscoveryChannelView `json:"channels"`
}

// ExternalDiscoveryImportRequest 是导入请求体:任务名唯一字段;源/目标/
// 日程/保留全部取自发现行现场(域重推导),客户端零携带——导入不发明
// 第二条准入路径。
type ExternalDiscoveryImportRequest struct {
	Name string `json:"name"`
}

// ExternalBackupDiscoverySurface 是外部备份发现/导入传输面的消费者侧小接口
// (装配在 internal/domain/protection 之上实现;typed 拒绝逐字透传)。
type ExternalBackupDiscoverySurface interface {
	// ScanExternalBackups 全通道现场扫描(发现行 + 通道盘点行)。
	ScanExternalBackups(ctx context.Context) (ExternalDiscoveriesView, error)
	// ImportDiscoveredBackup 把一条 IMPORTABLE 发现行写成 Backup Task。
	ImportDiscoveredBackup(ctx context.Context, uid, name string) (BackupTaskView, error)
}

// ExternalBackupDiscoveryAuthorizer 是发现/导入面的管理授权门(naslo-t80 家
// 族:宿主备份设施盘点与任务账本写入是备份基础设施管理,admin-only;
// 注入 RBAC 事实,返回 typed 拒绝逐字透传)。nil 构造参数是装配错误
// ——没有角色门的宿主设施盘点面不允许存在(fail-open 禁止,
// externalrepo.go ExternalRepoAuthorizer 同裁决)。
type ExternalBackupDiscoveryAuthorizer func(principal SessionPrincipal) error

// ExternalBackupDiscoveryDeps 是装配注入面。Surface、Sessions 与 Authorize
// 必填(构造期 fail-closed:没有会话门或角色门的发现面不允许存在)。
type ExternalBackupDiscoveryDeps struct {
	Surface   ExternalBackupDiscoverySurface
	Sessions  SessionResolver
	Authorize ExternalBackupDiscoveryAuthorizer
	Now       func() time.Time // nil → time.Now
}

// ExternalBackupDiscoveryService 服务 /api/v1/protection/external/discoveries
// 的外部备份发现/导入面。
type ExternalBackupDiscoveryService struct {
	surface   ExternalBackupDiscoverySurface
	sessions  SessionResolver
	authorize ExternalBackupDiscoveryAuthorizer
	now       func() time.Time
}

// NewExternalBackupDiscoveryService 接线外部备份发现/导入产品面。
func NewExternalBackupDiscoveryService(deps ExternalBackupDiscoveryDeps) (*ExternalBackupDiscoveryService, error) {
	if deps.Surface == nil {
		return nil, errs.E(errs.CodeInternal, "api: external discovery requires a surface")
	}
	if deps.Sessions == nil {
		return nil, errs.E(errs.CodeInternal, "api: external discovery requires a session resolver")
	}
	if deps.Authorize == nil {
		return nil, errs.E(errs.CodeInternal, "api: external discovery requires an authorizer")
	}
	now := deps.Now
	if now == nil {
		now = time.Now
	}
	return &ExternalBackupDiscoveryService{surface: deps.Surface, sessions: deps.Sessions, authorize: deps.Authorize, now: now}, nil
}

// Handler 构建本面路由。方法+路径模式让未注册方法一律 405。
func (s *ExternalBackupDiscoveryService) Handler() http.Handler {
	mux := http.NewServeMux()
	g := newSessionGate(s.sessions, s.now, "external discovery")
	mux.Handle("GET /api/v1/protection/external/discoveries", g.admin(principalAdmin(s.authorize), s.handleScanDiscoveries))
	mux.Handle("POST /api/v1/protection/external/discoveries/{discoveryUid}/import", g.admin(principalAdmin(s.authorize), s.handleImportDiscovery))
	return mux
}

// handleScanDiscoveries 扫描端点:全通道现场盘点(纯读)。未接线 =
// typed 409 逐字透传(EXTERNAL_DISCOVERY_NOT_WIRED);全部通道零产出
// 是 200 的寻常答案,状态行如实。
func (s *ExternalBackupDiscoveryService) handleScanDiscoveries(w http.ResponseWriter, r *http.Request, _ SessionPrincipal) {
	view, err := s.surface.ScanExternalBackups(r.Context())
	if err != nil {
		writeError(w, "external discovery", err)
		return
	}
	writeJSON(w, http.StatusOK, normalizeDiscoveries(view))
}

// handleImportDiscovery 导入端点(201 + 任务投影)。顺序即语义:管理
// 角色门 → 请求严格解码 → 域导入(现场重推导 + 判定表,typed 拒绝逐字
// 透传)。零执行裁决在域,本面零确认词——导入本身不运行任何发现的东西。
func (s *ExternalBackupDiscoveryService) handleImportDiscovery(w http.ResponseWriter, r *http.Request, _ SessionPrincipal) {
	var in ExternalDiscoveryImportRequest
	if !decodeJSON(w, r, "external discovery", &in, MaxExternalDiscoveryImportBodyBytes) {
		return
	}
	task, err := s.surface.ImportDiscoveredBackup(r.Context(), r.PathValue("discoveryUid"), in.Name)
	if err != nil {
		writeError(w, "external discovery", err)
		return
	}
	writeJSON(w, http.StatusCreated, task)
}

// normalizeDiscoveries 把空发现/盘点集正规化为 [](展示列表,空集是
// [] 不是 null——域投影零改字的边界内正规化)。
func normalizeDiscoveries(v ExternalDiscoveriesView) ExternalDiscoveriesView {
	if v.Discoveries == nil {
		v.Discoveries = []ExternalBackupDiscoveryView{}
	}
	if v.Channels == nil {
		v.Channels = []ExternalDiscoveryChannelView{}
	}
	return v
}
