package api

// sync.go — 同步任务/冲突决议 HTTP 面(naslo-4lo,architecture.md §8.2):
// 任务的 OPEN 冲突呈现(决议视图)、选集 Plan 决议命令、任务创建(MVP
// 准入守卫在域,本面只投影)。冲突的唯一合法解除路径在域
// (internal/domain/sync/resolve.go 三层契约);本面只是它的传输投影,
// 不复制任何决议语义。
//
// 端点裁决(票面建议 ?jobUid=&state= 与 /conflicts/{uid}/resolve;读域
// 面后修正,依据如下):
//
//	GET  /api/v1/sync/jobs/{jobUid}/conflicts
//	    任务的 OPEN 冲突呈现。域 ListConflicts 是 job-scoped 且只列
//	    OPEN——RESOLVED/superseded 行是账本历史,域决议面刻意不投影
//	    (closeSuperseded 的幽灵行诚实性),本面因此没有 state 过滤
//	    参数;jobUid 走路径段(catalog.go {id} 同型)。域面对未知 job
//	    不断言存在性(无 job getter 导出),空集如实答 200。
//	POST /api/v1/sync/jobs/{jobUid}/conflicts/resolve
//	    执行选集 Plan。域命令是 job-scoped 的多选集 Plan(ResolveInput;
//	    「同一 Plan 内同路径至多决定一次」在域约束);单冲突路由
//	    ({uid}/resolve)会发明域从未有过的逐冲突语义,不采。
//	POST /api/v1/sync/jobs
//	    创建任务。MVP Profile 准入(ONE_WAY/FAIL/KEEP_REMOTE、合法
//	    scope、同 storage scope 重叠)全部在域 CreateJob typed 拒绝,
//	    本面零复制。uid 由服务端铸造(域签名的空 uid 路径),请求体
//	    没有 uid 字段。
//	GET  /api/v1/sync/jobs?limit=&cursor=
//	    任务列表(naslo-0t4.5.2,mobile-scope.md §2.2 B3「域查询+路由,
//	    由实现票定稿」)。域查询面是 Store.ListJobs(只读;本文件头此前的
//	    「域导出面没有任务列表,不发明」裁决随该域面落地而解除——工程
//	    纪律 10 的两边都成立:域面缺席时不发明,域面落地后只投影)。
//	    分页 keyset on (created_at,uid),cursor = "<createdAt>|<uid>",
//	    operations.go 同款裁决(定宽时间字典序==时间序,uid 同刻决胜;
//	    任务行是纯本地事实,可伪造 cursor 至多把读窗挪到别处);limit/
//	    cursor 形状在本面 schema 边界判定,词汇与页大小校验单点在域
//	    (notify/operations 同纪律)。行按主体可见空间过滤(naslo-awqh,
//	    裁决见文件尾「读面主体过滤」段):任务双侧空间可见才可见,无授权
//	    主体拿到诚实空页;状态投影(activeRunState/
//	    openConflicts)以域现有表为源,不造字段。
//	GET  /api/v1/sync/jobs/{jobUid}/preview
//	    单向镜像差异预览(naslo-dpt.6,只读面):将发生 UPDATE/CREATE/
//	    DELETE 的差异清单,DELETE 逐项标注「已授权才删」。镜像模式的
//	    授权呈现面——legacy Profile 的呈现面是冲突决议视图,两者互斥
//	    (单向无冲突语义 ⇔ 镜像无冲突面,同一判定的两面);legacy 作业
//	    与残缺扫描 typed 拒绝逐字透传。
//	POST /api/v1/sync/jobs/{jobUid}/authorize-deletion
//	    删除传播显式授权(naslo-dpt.6)。授权是显式动作,不是创建
//	    MIRROR_MIRROR 任务的隐含默认;域内 CAS 落账天然幂等(重复授权
//	    重放原授权戳),无需幂等键头(单调事实不需要第二套账本机器);
//	    词汇/能力准入 typed 透传。确认体至多携带一个计数回执字段
//	    deletionsExpected(naslo-kwppx):预览被截断且有计划删除时必填,
//	    服务端与预览投影核对,缺失/不符 typed 拒绝(见
//	    SyncAuthorizeDeletionInput);空体与 {} 照常接受(现有授权流
//	    不变)。
//
// 幂等(本票核心,旧仓 TestResolveIdempotencyBindsBody 的对应物):
// resolve 必带 Idempotency-Key 头。裁决链:域内不自建幂等账本
// (internal/domain/sync/resolve.go 包注释「复用 internal/operation,
// 装配接线,HTTP 面是后续票」——本票即那张 HTTP 面);账本语义是
// operation.Store.Create 的既有钉测(同 key + 语义同请求 → 重放已录
// 操作;同 key + 异请求 → typed IDEMPOTENCY_KEY_REUSED),请求 hash
// 绑定请求体的裁决在 docs/audit/nexora/reports/sync.md:91(「请求
// hash 绑定方法+路径+排序 query+body hash」)与 operations.md:95
// (「同 key 不同请求体=409 KEY_REUSED」);传递先例是 files.Submit /
// trash.SubmitPurge 的 (principal, idempotencyKey) 双参形状。本面的
// 职责:头必填(缺席 428 PRECONDITION_REQUIRED——upload commit 的
// If-Match 必填先例)、形状预算(≤200 字节:账本唯一键列值的传输
// 预算,非语义判断)、逐字转发(principal + key + Plan);绑定判断
// 在装配的账本实现(operation 之上)里,重放已录结局与 409
// IDEMPOTENCY_KEY_REUSED 都以同一 200/typed 信封呈现,客户端无法也
// 无需区分首次执行与重放。
//
// 依赖方向(catalog.go/bundle.go 同款,archtest 规则 (b)/(e)):api 是
// 公共设施,不 import internal/domain/sync;域事实经 SyncSurface 消费
// 者小接口进入,视图是本文件的投影类型(DTO 的 wire 标签与域 json
// 标签逐字一致,装配投影是逐字段搬运);typed 拒绝逐字透传。
//
// 面内纪律(identity-security.md §4):会话门复用 SessionCookieName +
// SessionResolver(notify.go 同型);JSON 严格解码(unknown field/
// 重复键=422);请求体预算:任务 16 KiB(小定形,bundle 源档)、决议
// Plan 64 KiB(通用档——Plan 可能携带大量选集);错误一律 errs 信封;
// CSRF 由装配层既有 CSRFMiddleware 包裹本 mux(POST 是 unsafe 方法,
// notify.go 同姿势,不在此重复)。
//
// 角色门(naslo-7pn,2026-10-07 裁决,architecture.md §8.2):任务写面
// 四动词 admin-only——POST jobs(创建=把 admin 登记端点的密封远端凭据
// 投入按日程自动运行的传输配置,§8.2「远端凭据属于该任务」;端点登记簿
// 已是 admin 门,naslo-t80)、conflicts/resolve(决议 Plan 是 job-scoped
// 选集,可一次覆盖任务全域全部 OPEN 冲突,域无逐路径文件权限重核 seam
// ——任务行无归属列(v016 部署级事实),会话门放行=任意登录主体决定其
// 无文件权限路径上的数据胜负,与 §6.2 逐对象判权相悖)、authorize-deletion
// (删除传播的显式授权=对任务双侧内容的破坏性删除授权)、rebaseline
// (HISTORY_UNKNOWN 后重新武装删除传播的唯一回路,授权半边与
// authorize-deletion 同权威)。四动词过注入的 TaskAuthorize(certs.go
// 同款:构造期 nil 拒绝,会话门→角色门→形状门)。
//
// 读面主体过滤(naslo-awqh,2026-10-29 审查轮 R2):任务/冲突/预览/runs
// 读面在会话门之上携带主体(principal 传入装配面),任务行按主体可见
// 空间过滤——冲突 PathKey 与预览清单携带任务双侧空间的文件路径,任务
// 行本身携带 StorageUID/策略,是 Files(search 逐候选 authz)与 backup
// (AuthorizeTaskRead 逐任务过滤)已落实的按主体读授权在 sync 面的对应
// 物。授权原语是 Storage 有效授权集(EffectiveStorageRW,trash 过滤同
// 款):任务 source 与 destination 空间都可见才可见;列表整行剔除、
// 单读与未知任务同一 typed NOT_FOUND(反枚举);admin 全可见(求值原语
// 的 admin 腿)。端点列表/能力查询提 admin 门(naslo-5exs,见
// sync_endpoints.go)。

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"naslo/internal/errs"
	"naslo/internal/jsonx"
)

// 传输面常量。
const (
	// MaxSyncJobBodyBytes:任务创建请求体预算(端点 ref/策略/代次的小
	// 定形;bundle 源档)。
	MaxSyncJobBodyBytes = 16 << 10
	// MaxSyncResolveBodyBytes:决议 Plan 请求体预算(通用 64 KiB 档,
	// files.go/upload.go 约定;选集数量不设第二套上限,域的
	// 同路径一次约束是权威)。
	MaxSyncResolveBodyBytes = 64 << 10
	// HeaderIdempotencyKey 是决议提交的幂等键头。
	HeaderIdempotencyKey = "Idempotency-Key"
	// MaxIdempotencyKeyBytes 是幂等键的传输预算:键按 (principal, key)
	// 唯一落账本列,超长值在 schema 边界拒绝,不惊动账本。
	MaxIdempotencyKeyBytes = 200
	// MaxSyncAuthorizeBodyBytes 是授权确认命令体的传输预算:一个至多携带
	// 一个计数回执字段的 JSON 文档的形状预算,不是语义判断(超形状的体
	// 在解码处 422;MaxSyncRebaselineBodyBytes 同档)。
	MaxSyncAuthorizeBodyBytes = 512
)

// SyncConflictView 是一条 OPEN 冲突的投影(域 ConflictView 的逐字段
// 镜像,wire 标签逐字一致)。Source/Dest 携带决议钉扎的双方事实
// (version/digest):决议请求体的钉扎「逐字来自这个视图」。空
// source.version 钉「源缺失」(删除侧冲突)。
type SyncConflictView struct {
	UID       string            `json:"uid"`
	RunUID    string            `json:"runUid,omitempty"`
	PathKey   string            `json:"pathKey"`
	State     string            `json:"state"`
	Reason    string            `json:"reason,omitempty"`
	Policy    string            `json:"policy,omitempty"`
	Source    map[string]string `json:"source"`
	Dest      map[string]string `json:"dest"`
	Detail    map[string]string `json:"detail,omitempty"`
	CreatedAt string            `json:"createdAt"`
}

// SyncConflictSelection 是选集 Plan 里的一条决议(域 ConflictSelection
// 的逐字段镜像):冲突 UID + 决定 + 按冲突视图逐字钉住的双侧事实。
type SyncConflictSelection struct {
	ConflictUID string `json:"conflictUid"`
	Decision    string `json:"decision"`
	// SourceVersion 为空钉「源对象缺失」;非空摘要把钉扎加强到内容级。
	SourceVersion string `json:"sourceVersion"`
	SourceDigest  string `json:"sourceDigest,omitempty"`
	// DestVersion:KEEP_REMOTE/KEEP_BOTH 必须携带(域词汇层校验)。
	DestVersion string `json:"destinationVersion"`
	DestDigest  string `json:"destinationDigest,omitempty"`
}

// SyncResolveInput 是决议命令体(域 ResolveInput 的镜像):用户选出的
// OPEN 冲突子集,各带一个决定。词汇校验(KEEP_REMOTE/KEEP_BOTH/
// MANUAL 之外一律 422 并点名)单点在域,本面零复制。
type SyncResolveInput struct {
	Selections []SyncConflictSelection `json:"selections"`
}

// SyncResolvedConflict 是报告里一条决议的结局(域 ResolvedConflict 的
// 镜像)。Outcome:RESOLVED|PENDING(MANUAL)|FAILED(逐 item 诚实拒绝,
// Detail 带原因)。
type SyncResolvedConflict struct {
	ConflictUID    string `json:"conflictUid"`
	PathKey        string `json:"pathKey"`
	Decision       string `json:"decision"`
	Outcome        string `json:"outcome"`
	ConflictObject string `json:"conflictObject,omitempty"`
	Detail         string `json:"detail,omitempty"`
}

// SyncResolveResult 报告已应用的选集 Plan(基线只更新成功项)。
type SyncResolveResult struct {
	JobUID  string                 `json:"jobUid"`
	Applied []SyncResolvedConflict `json:"applied"`
}

// SyncFilterSpec 是 include/exclude 过滤的投影(域 FilterSpec 的镜像)。
type SyncFilterSpec struct {
	Include []string `json:"include,omitempty"`
	Exclude []string `json:"exclude,omitempty"`
}

// SyncEndpointRef 是一个同步端点的投影(域 EndpointRef 的镜像):本机
// 已导入空间的 storage scope。远端 ref 属 V1 未放行词汇,准入在域。
type SyncEndpointRef struct {
	StorageUID string          `json:"storageUid"`
	Scope      string          `json:"scope,omitempty"`
	Filters    *SyncFilterSpec `json:"filters,omitempty"`
}

// SyncJobSpec 是任务创建请求体(域 Spec 的镜像)。mode 选择单向镜像
// 模式(naslo-dpt.6:MIRROR_UPDATE 仅更新 / MIRROR_MIRROR 镜像含删除;
// 空 = 旧 v1 冲突面 Profile,存量客户端零改动)。各模式的可放行组合
// (方向/冲突/删除策略词)由域准入裁决,本面不复制词汇知识。
type SyncJobSpec struct {
	Source         SyncEndpointRef `json:"source"`
	Destination    SyncEndpointRef `json:"destination"`
	Direction      string          `json:"direction"`
	Mode           string          `json:"mode,omitempty"`
	ConflictPolicy string          `json:"conflictPolicy"`
	DeletePolicy   string          `json:"deletePolicy"`
	FilterRevision int64           `json:"filterRevision"`
}

// SyncJobView 是已受理任务的投影(域 JobRow 无 wire 标签,本类型定义
// wire 形状;装配逐字段投影)。
type SyncJobView struct {
	UID            string          `json:"uid"`
	Source         SyncEndpointRef `json:"source"`
	Destination    SyncEndpointRef `json:"destination"`
	Direction      string          `json:"direction"`
	Mode           string          `json:"mode,omitempty"`
	ConflictPolicy string          `json:"conflictPolicy"`
	DeletePolicy   string          `json:"deletePolicy"`
	FilterRevision int64           `json:"filterRevision"`
}

// SyncJobSummary 是列表里一行任务的投影(域 JobSummary 的逐字段镜像,
// naslo-0t4.5.2)。日程词拍平:DailyAtUTC 空串 = 手动任务(永不自排,
// 省略);LastScheduledSlot 是 8 位 UTC 日期 slot 词(” = 从未消费,
// 省略——域 v021 词形原样,不换算时区/格式)。ActiveRunState 是 §9 在途
// 词汇(” = 没有在途 run,省略);OpenConflicts 是 OPEN 冲突行数(0 =
// 没有未决冲突,恒在场)。CreatedAt/UpdatedAt 是存储定宽原值(续页锚
// 逐字一致)。
type SyncJobSummary struct {
	UID            string          `json:"uid"`
	Source         SyncEndpointRef `json:"source"`
	Destination    SyncEndpointRef `json:"destination"`
	Direction      string          `json:"direction"`
	Mode           string          `json:"mode,omitempty"`
	ConflictPolicy string          `json:"conflictPolicy"`
	DeletePolicy   string          `json:"deletePolicy"`
	FilterRevision int64           `json:"filterRevision"`
	DailyAtUTC     string          `json:"dailyAtUtc,omitempty"`
	// DeleteAuthorized 是镜像删除传播的作业级授权事实(naslo-dpt.6,
	// false = 未授权,恒在场);DeleteAuthorizedAt 是授权戳定宽原值
	// (空 = 未授权,省略)。
	DeleteAuthorized   bool   `json:"deleteAuthorized"`
	DeleteAuthorizedAt string `json:"deleteAuthorizedAt,omitempty"`
	// LastScheduledSlot/ActiveRunState 空串 = 事实缺席(未消费/无在途
	// run),省略,绝不造零值冒充(uty.6 同纪律)。
	LastScheduledSlot string `json:"lastScheduledSlot,omitempty"`
	ActiveRunState    string `json:"activeRunState,omitempty"`
	OpenConflicts     int    `json:"openConflicts"`
	// Paused 是调度暂停位(naslo-y6b1,恒在场):true = 自动调度已暂停,
	// 手动运行仍可用。UI 据此区分「可运行/调度已暂停」,不把暂停当成
	// 任务停用。
	Paused    bool   `json:"paused"`
	CreatedAt string `json:"createdAt"`
	UpdatedAt string `json:"updatedAt"`
}

// SyncJobListQuery 是列表查询参数的传输侧形状(域 JobListQuery 的镜像;
// 页大小与锚词形校验单点在域)。AfterCreatedAt/AfterUID 是 keyset 锚
// (只返回 (created_at,uid) 严格更旧的行;二者同空 = 从最新起)。
type SyncJobListQuery struct {
	Limit          int
	AfterCreatedAt string
	AfterUID       string
}

// SyncPreviewItem 是差异预览里的一条投影:将发生 CREATE/UPDATE/DELETE
// 的路径(域 SyncPreviewItem 的镜像)。
type SyncPreviewItem struct {
	PathKey string `json:"pathKey"`
	Action  string `json:"action"`
	// RequiresAuthorization:DELETE 专属——作业未授权时为 true,预览里
	// 如实标注「已授权才删」(§8.2;域词逐字)。
	RequiresAuthorization bool `json:"requiresAuthorization,omitempty"`
}

// SyncPreview 是一轮镜像差异的只读投影(域 SyncPreview 的镜像):将要
// UPDATE/CREATE/DELETE 的差异清单,镜像模式的授权呈现面。DELETE 只在
// MIRROR_MIRROR 出现;MIRROR_UPDATE 恒 0。Items 有界投影(计数权威)。
type SyncPreview struct {
	JobUID           string            `json:"jobUid"`
	Mode             string            `json:"mode"`
	DeleteAuthorized bool              `json:"deleteAuthorized"`
	BaselineState    string            `json:"baselineState"`
	Complete         bool              `json:"complete"`
	SourceItems      int               `json:"sourceItems"`
	DestItems        int               `json:"destItems"`
	Creates          int               `json:"creates"`
	Updates          int               `json:"updates"`
	Keeps            int               `json:"keeps"`
	KeptRemote       int               `json:"keptRemote"`
	Deletions        int               `json:"deletions"`
	Items            []SyncPreviewItem `json:"items"`
	ItemsTruncated   bool              `json:"itemsTruncated,omitempty"`
}

// SyncAuthorizeDeletionResult 是显式删除传播授权的结果(域
// MirrorDeletionAuthorization 的镜像)。AlreadyAuthorized=true 是幂等
// 重放(重复授权接回原授权戳,绝不二次改写)。
type SyncAuthorizeDeletionResult struct {
	JobUID            string `json:"jobUid"`
	AuthorizedAt      string `json:"authorizedAt"`
	AlreadyAuthorized bool   `json:"alreadyAuthorized"`
}

// SyncAuthorizeDeletionInput 是删除传播授权确认的请求体(naslo-kwppx):
// 至多一个计数回执字段。差异预览被截断(ItemsTruncated)且计划删除
// Deletions>0 时,DeletionsExpected 必填——显式回传服务端预览下发的
// 删除总数(呈现面只有 100 条样本,回执证明操作员确认的是全量量级);
// 未截断时字段可选,空体/无体/{} 照常接受(现有授权流不变;空体 =
// 无字段命令,media/photos 解码先例)。
//
// 服务端核对的事实源是预览投影本身(域面裁决「差异预览是投影,不是
// 状态轴」,无历史快照可查):确认时刻经同一 PreviewSync 投影重新物化
// 的 DeletionsPlanned(planMirror 对一对冻结扫描的投影,与操作员看到
// 的 evidence 同一条计算路径)。回执与当前投影不符 = 操作员确认的观察
// 已过期,typed 拒绝强制重新预览;回执计数永不进入执行面——执行范围
// 仍由每轮冻结基线重验把守(mirror.go),这里只核决策证据的量级。
//
// 码形(现有码表最贴切者):
//   - 截断+有删除而字段缺失 → SCHEMA_INVALID(422):给定服务端预览
//     状态,请求形状缺必带字段(本面 limit/cursor 的 "field" 细节同款);
//   - 字段在场但 ≠ 当前投影 → OBSERVATION_STALE(409,RETRY_READ):
//     §12「未知观察」——拒绝基于过期观察行动,恢复路径即重预览
//     (refresh)后重新确认(retry),决策锚语义的直接词形。
type SyncAuthorizeDeletionInput struct {
	DeletionsExpected *int `json:"deletionsExpected,omitempty"`
}

// SyncSurface 是 sync 传输面的消费者侧小接口(装配在
// internal/domain/sync 之上实现;typed 拒绝逐字透传)。
//
// ResolveConflicts 的幂等账本契约(装配实现必须满足;operation.Store
// .Create 的既有语义,files.Submit/trash.SubmitPurge 的传递形状):
//   - 首次提交(账本未见该 key)→ 执行 Plan,结局记在 (principal, key) 下;
//   - 同 (principal, key) + 语义同请求(Plan 的 canonical JSON 同)
//     → 重放:返回已录结局,不再执行(重复不扩影响);
//   - 同 (principal, key) + 语义异请求 → typed IDEMPOTENCY_KEY_REUSED
//     (409),什么都不执行。
//
// PreviewSync 是只读投影面(不建 run 行、不写任何表);
// AuthorizeDeletion 是显式授权命令(域内 CAS 落账,天然幂等——已授权
// 作业重放原授权戳,无需幂等键头)。
type SyncSurface interface {
	// ListConflicts 是任务的 OPEN 冲突呈现。principal 是会话主体 UID
	// (naslo-awqh):装配面先按主体可见空间判任务可见性,不可见任务与
	// 未知任务同一 typed NOT_FOUND(反枚举),路径材料零泄露。
	ListConflicts(ctx context.Context, principal, jobUID string) ([]SyncConflictView, error)
	ResolveConflicts(ctx context.Context, principal, jobUID, idempotencyKey string, in SyncResolveInput) (SyncResolveResult, error)
	CreateJob(ctx context.Context, principal string, in SyncJobSpec) (SyncJobView, error)
	// ListJobs 是任务列表读面(naslo-0t4.5.2):新→旧((created_at,uid)
	// 降序)返回至多 limit 行;hasMore=true 表示还有更旧的行(续页锚 =
	// 本页最后一行的 (CreatedAt,UID));limit/锚词形越界 → typed
	// SCHEMA_INVALID(校验单点在域)。principal 是会话主体 UID
	// (naslo-awqh):任务行按主体可见空间过滤(双侧空间都可见才可见),
	// 无授权主体拿到诚实空页——页大小契约对可见集成立(过滤在域查询内
	// 推进锚,不先取页后剔)。
	ListJobs(ctx context.Context, principal string, q SyncJobListQuery) (jobs []SyncJobSummary, hasMore bool, err error)
	// PreviewSync 是单向镜像差异预览(naslo-dpt.6):将发生
	// UPDATE/CREATE/DELETE 的差异清单。legacy Profile 的作业 typed
	// UNSUPPORTED(其呈现面是冲突决议视图);残缺扫描 typed 拒绝。
	// principal 是会话主体 UID(naslo-awqh):不可见任务 typed NOT_FOUND
	// 先于域(与 ListConflicts 同一判定)。
	PreviewSync(ctx context.Context, principal, jobUID string) (SyncPreview, error)
	// AuthorizeDeletion 是镜像删除传播的显式授权动作(naslo-dpt.6):
	// 只有 MIRROR_MIRROR 作业可授权(typed UNSUPPORTED);transport 缺
	// 删除能力 typed 拒绝;已授权作业幂等重放原授权戳。
	AuthorizeDeletion(ctx context.Context, principal, jobUID string) (SyncAuthorizeDeletionResult, error)
	// RunJob 受理一次手动运行(naslo-y6b1):与自动调度共用同一引擎与单
	// run 卫兵(在途第二个 typed OPERATION_IN_PROGRESS);幂等键按
	// (principal,key) 绑定(丢失响应的重试接回同一 Operation)。
	RunJob(ctx context.Context, principal, jobUID, idempotencyKey string) (SyncRunAccepted, error)
	// PauseJob/ResumeJob 是调度门的两个方向:暂停停未来自动触发(在途
	// run 不中断、手动运行仍可用),恢复只重开调度门。并发双写第二个
	// typed 冲突(域 CAS);审计与 CAS 同一事务。
	PauseJob(ctx context.Context, principal, jobUID string) (SyncJobSummary, error)
	ResumeJob(ctx context.Context, principal, jobUID string) (SyncJobSummary, error)
	// ListRuns/GetRun 是 run 历史读面(域 sync_runs 投影;纯读)。
	// principal 是会话主体 UID(naslo-awqh):run 行经其 JobUID 归因任务
	// 可见性——不可见任务的 run 历史与未知 uid 同一 typed NOT_FOUND。
	ListRuns(ctx context.Context, principal, jobUID string, limit int) ([]SyncRunView, error)
	GetRun(ctx context.Context, principal, runUID string) (SyncRunView, error)
}

// SyncTaskAuthorizer 是任务写面(创建/决议/删除传播授权/基线重确认)
// 的管理授权门(naslo-7pn 裁决:创建把 admin 登记端点的密封远端凭据投入
// 自动运行,决议决定任务全域数据胜负而无逐主体 seam,删除传播授权与基线
// 重确认是破坏性删除的授权半边——§8.2 基础设施管理,admin-only)。装配
// 接 RBAC 事实,返回 typed 拒绝逐字透传。nil 构造参数是装配错误——没有
// 角色门的任务写面不允许存在(fail-open 禁止,certs.go 同裁决)。
type SyncTaskAuthorizer func(principal SessionPrincipal) error

// SyncDeps 是装配注入面。Surface、Sessions 与 TaskAuthorize 必填(构造期
// fail-closed:没有会话门或任务角色门的同步面不允许存在)。Rebaseline 可
// 选(nil = 重接纳路由缺席,sync_rebaseline.go:诚实缺席,没有实现的面不
// 冒充 503)。Endpoints 可选(nil = 端点管理面路由缺席,sync_endpoints.go
// 同款;生产装配恒注入);EndpointAuthorize 在 Endpoints 注入时必填(端点
// 登记簿的管理角色门,naslo-t80——登记携 SFTP 凭据,admin-only)。
type SyncDeps struct {
	Surface           SyncSurface
	Rebaseline        SyncRebaselineSurface
	Endpoints         SyncEndpointsSurface
	EndpointAuthorize SyncEndpointAuthorizer // Endpoints 注入时必填
	TaskAuthorize     SyncTaskAuthorizer
	Sessions          SessionResolver
	Now               func() time.Time // nil → time.Now
}

// SyncService 服务 /api/v1/sync。
type SyncService struct {
	surface           SyncSurface
	rebaseline        SyncRebaselineSurface
	endpoints         SyncEndpointsSurface
	endpointAuthorize SyncEndpointAuthorizer
	taskAuthorize     SyncTaskAuthorizer
	sessions          SessionResolver
	now               func() time.Time
}

// NewSyncService 接线同步面。
func NewSyncService(deps SyncDeps) (*SyncService, error) {
	if deps.Surface == nil {
		return nil, errs.E(errs.CodeInternal, "api: sync requires a surface")
	}
	if deps.Sessions == nil {
		return nil, errs.E(errs.CodeInternal, "api: sync requires a session resolver")
	}
	if deps.TaskAuthorize == nil {
		return nil, errs.E(errs.CodeInternal, "api: sync tasks require an authorizer")
	}
	if deps.Endpoints != nil && deps.EndpointAuthorize == nil {
		return nil, errs.E(errs.CodeInternal, "api: sync endpoints require an authorizer")
	}
	now := deps.Now
	if now == nil {
		now = time.Now
	}
	return &SyncService{surface: deps.Surface, rebaseline: deps.Rebaseline,
		endpoints: deps.Endpoints, endpointAuthorize: deps.EndpointAuthorize,
		taskAuthorize: deps.TaskAuthorize,
		sessions:      deps.Sessions, now: now}, nil
}

// Handler 构建本面路由。方法+路径模式让未注册方法一律 405。
func (s *SyncService) Handler() http.Handler {
	mux := http.NewServeMux()
	g := newSessionGate(s.sessions, s.now, "sync")
	mux.Handle("GET /api/v1/sync/jobs", g.session(s.handleListJobs))
	mux.Handle("GET /api/v1/sync/jobs/{jobUid}/conflicts", g.session(s.handleListConflicts))
	mux.Handle("POST /api/v1/sync/jobs/{jobUid}/conflicts/resolve", g.admin(principalAdmin(s.taskAuthorize), s.handleResolve))
	mux.Handle("POST /api/v1/sync/jobs", g.admin(principalAdmin(s.taskAuthorize), s.handleCreateJob))
	// 镜像面(naslo-dpt.6):差异预览(只读)+ 删除传播显式授权。
	mux.Handle("GET /api/v1/sync/jobs/{jobUid}/preview", g.session(s.handlePreview))
	mux.Handle("POST /api/v1/sync/jobs/{jobUid}/authorize-deletion", g.admin(principalAdmin(s.taskAuthorize), s.handleAuthorizeDeletion))
	if s.rebaseline != nil {
		mux.Handle("POST /api/v1/sync/jobs/{jobUid}/rebaseline", g.admin(principalAdmin(s.taskAuthorize), s.handleRebaseline))
	}
	// 任务手动控制面(naslo-y6b1;sync_control.go):Run Now(与调度共用
	// 引擎)+ 调度暂停/恢复(admin)+ run 历史读面(会话门)。
	s.registerSyncControlRoutes(mux, g)
	// 端点管理面(naslo-v6y;sync_endpoints.go):登记簿 CRUD + 能力三态
	// 查询。读面同 admin 门(naslo-5exs:登记簿行是内网拓扑事实,与登记
	// 同敏感级)。Endpoints 缺席 = 路由缺席(诚实缺席,rebaseline 同款)。
	if s.endpoints != nil {
		mux.Handle("GET /api/v1/sync/endpoints", g.admin(principalAdmin(s.endpointAuthorize), s.handleListEndpoints))
		mux.Handle("POST /api/v1/sync/endpoints", g.admin(principalAdmin(s.endpointAuthorize), s.handleRegisterEndpoint))
		mux.Handle("DELETE /api/v1/sync/endpoints/{uid}", g.admin(principalAdmin(s.endpointAuthorize), s.handleDeleteEndpoint))
		mux.Handle("GET /api/v1/sync/endpoints/{uid}/capabilities", g.admin(principalAdmin(s.endpointAuthorize), s.handleEndpointCapabilities))
	}
	return mux
}

type syncConflictsResponse struct {
	JobUID    string             `json:"jobUid"`
	Conflicts []SyncConflictView `json:"conflicts"`
}

type syncJobsListResponse struct {
	Jobs       []SyncJobSummary `json:"jobs"`
	NextCursor string           `json:"nextCursor,omitempty"`
	Complete   bool             `json:"complete"`
}

// handleListJobs 回任务列表页(naslo-0t4.5.2)。顺序即语义:会话门 →
// limit/cursor 形状(数值解析与锚形状在本面 schema 边界,422;页大小与
// 锚词形校验单点在域)→ 域查询面(携带主体,naslo-awqh:任务行按主体
// 可见空间过滤,页大小契约对可见集成立)。空页是 [] 不是 null;穷尽页
// 不带游标(complete 钉边界,operations/notify 同纪律:Complete 页带
// cursor 是契约 bug)。只读:本 handler 零写路径。
func (s *SyncService) handleListJobs(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	params := r.URL.Query()
	q := SyncJobListQuery{}
	if raw := params.Get("limit"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil {
			writeError(w, "sync", errs.E(errs.CodeSchemaInvalid,
				"sync: limit must be an integer", "field", "limit"))
			return
		}
		q.Limit = n
	}
	if raw := params.Get("cursor"); raw != "" {
		createdAt, uid, ok := strings.Cut(raw, "|")
		if !ok || createdAt == "" || uid == "" || strings.Contains(uid, "|") {
			writeError(w, "sync", errs.E(errs.CodeSchemaInvalid,
				"sync: cursor must be a sync job continuation anchor", "field", "cursor"))
			return
		}
		if _, err := jsonx.ParseTime(createdAt); err != nil {
			writeError(w, "sync", errs.E(errs.CodeSchemaInvalid,
				"sync: cursor must be a sync job continuation anchor", "field", "cursor"))
			return
		}
		q.AfterCreatedAt, q.AfterUID = createdAt, uid
	}
	jobs, hasMore, err := s.surface.ListJobs(r.Context(), principal.UID, q)
	if err != nil {
		writeError(w, "sync", err)
		return
	}
	if jobs == nil {
		jobs = []SyncJobSummary{}
	}
	out := syncJobsListResponse{
		Jobs:     jobs,
		Complete: !hasMore,
	}
	// 续页锚 = 本页最后一行的 (createdAt, uid);穷尽页不带游标。
	if hasMore && len(jobs) > 0 {
		out.NextCursor = jobs[len(jobs)-1].CreatedAt + "|" + jobs[len(jobs)-1].UID
	}
	writeJSON(w, http.StatusOK, out)
}

// handleListConflicts 回任务的 OPEN 冲突呈现(决议视图)。空集是 []
// 不是 null;主体可见性判定在装配面先于域(naslo-awqh):不可见任务与
// 未知任务同一 typed NOT_FOUND,可见任务的零冲突仍是诚实空答。
func (s *SyncService) handleListConflicts(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	jobUID := r.PathValue("jobUid")
	conflicts, err := s.surface.ListConflicts(r.Context(), principal.UID, jobUID)
	if err != nil {
		writeError(w, "sync", err)
		return
	}
	if conflicts == nil {
		conflicts = []SyncConflictView{}
	}
	writeJSON(w, http.StatusOK, syncConflictsResponse{JobUID: jobUID, Conflicts: conflicts})
}

// handleResolve 执行选集 Plan。顺序即语义:任务管理角色门(naslo-7pn:
// 决议决定任务全域数据胜负,admin-only)→ 幂等键形状(必填 428、预算
// 422)→ Plan 严格解码 → 账本面(principal+key+Plan 逐字交给装配的账本
// 实现)。重放已录结局与首次执行同一 200 信封。
func (s *SyncService) handleResolve(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	key := r.Header.Get(HeaderIdempotencyKey)
	if key == "" {
		writeError(w, "sync", errs.E(errs.CodePreconditionRequired,
			"sync: resolve requires an Idempotency-Key header",
			"field", HeaderIdempotencyKey))
		return
	}
	if len(key) > MaxIdempotencyKeyBytes {
		writeError(w, "sync", errs.E(errs.CodeSchemaInvalid,
			"sync: Idempotency-Key must be at most 200 bytes",
			"field", HeaderIdempotencyKey, "limitBytes", strconv.Itoa(MaxIdempotencyKeyBytes)))
		return
	}
	var in SyncResolveInput
	if !decodeJSON(w, r, "sync", &in, MaxSyncResolveBodyBytes) {
		return
	}
	res, err := s.surface.ResolveConflicts(r.Context(), principal.UID, r.PathValue("jobUid"), key, in)
	if err != nil {
		writeError(w, "sync", err)
		return
	}
	if res.Applied == nil {
		res.Applied = []SyncResolvedConflict{}
	}
	writeJSON(w, http.StatusOK, res)
}

// handleCreateJob 受理任务创建。任务管理角色门先于形状门(naslo-7pn:
// 创建把 admin 登记端点的密封远端凭据投入自动运行,admin-only)。MVP
// 准入(非 MVP 组合/非法 scope/同 storage 重叠)全部在域 typed 拒绝,
// 本面零复制;uid 服务端铸造。
func (s *SyncService) handleCreateJob(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	var in SyncJobSpec
	if !decodeJSON(w, r, "sync", &in, MaxSyncJobBodyBytes) {
		return
	}
	view, err := s.surface.CreateJob(r.Context(), principal.UID, in)
	if err != nil {
		writeError(w, "sync", err)
		return
	}
	writeJSON(w, http.StatusCreated, view)
}

// handlePreview 回一轮镜像差异预览(naslo-dpt.6,只读面):将发生
// UPDATE/CREATE/DELETE 的差异清单,DELETE 逐项标注「已授权才删」。
// 预览零写路径(不建 run 行、不落任何状态);主体可见性判定在装配面
// 先于域(naslo-awqh,与冲突面同一判定);legacy Profile 与残缺扫描的
// typed 拒绝逐字透传。授权流程(预览→授权→运行)是产品语义,本面不
// 强制顺序——授权动作自身即同意事实。
func (s *SyncService) handlePreview(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	preview, err := s.surface.PreviewSync(r.Context(), principal.UID, r.PathValue("jobUid"))
	if err != nil {
		writeError(w, "sync", err)
		return
	}
	if preview.Items == nil {
		preview.Items = []SyncPreviewItem{}
	}
	writeJSON(w, http.StatusOK, preview)
}

// handleAuthorizeDeletion 执行删除传播的显式授权(naslo-dpt.6)。授权是
// 显式动作,不是创建 MIRROR_MIRROR 任务时的隐含默认;域内 CAS 落账,
// 重复授权幂等重放原授权戳(AlreadyAuthorized=true),因此本命令不需要
// 幂等键头(resolve 的账本键语义对单调事实是第二套机器)。词汇与能力
// 准入(非 MIRROR_MIRROR 作业、transport 缺删除能力)typed 透传。管理
// 角色门同任务写面(naslo-7pn:删除传播授权是破坏性删除的授权半边,
// admin-only)。
//
// 计数回执核对(naslo-kwppx):先取当前预览投影(与呈现面同一读路径,
// 主体可见性判定同款),截断+有删除时确认体必须携带匹配的
// deletionsExpected(词形与码形见 SyncAuthorizeDeletionInput)。投影
// 不可得(端点失联/残缺扫描/legacy 作业没有预览面)时回执条件无从
// 判定,授权按既有流继续——域面裁决「不要求先预览过:授权动作自身即
// 同意事实」在此站住;执行面另由每轮冻结基线重验与完整扫描 BLOCKED
// 把守,这里不发明第二道域面准入。
func (s *SyncService) handleAuthorizeDeletion(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	var in SyncAuthorizeDeletionInput
	if !decodeSyncAuthorizeBody(w, r, &in) {
		return
	}
	jobUID := r.PathValue("jobUid")
	preview, perr := s.surface.PreviewSync(r.Context(), principal.UID, jobUID)
	if perr == nil {
		if in.DeletionsExpected != nil && *in.DeletionsExpected != preview.Deletions {
			writeError(w, "sync", errs.E(errs.CodeObservationStale,
				"sync: the confirmed deletion count does not match the current diff preview; re-preview before authorizing",
				"field", "deletionsExpected",
				"expected", strconv.Itoa(preview.Deletions),
				"got", strconv.Itoa(*in.DeletionsExpected)))
			return
		}
		if preview.ItemsTruncated && preview.Deletions > 0 && in.DeletionsExpected == nil {
			writeError(w, "sync", errs.E(errs.CodeSchemaInvalid,
				"sync: the diff preview is truncated; the confirmation must carry the deletion count receipt",
				"field", "deletionsExpected", "deletions", strconv.Itoa(preview.Deletions)))
			return
		}
	}
	res, err := s.surface.AuthorizeDeletion(r.Context(), principal.UID, jobUID)
	if err != nil {
		writeError(w, "sync", err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

// decodeSyncAuthorizeBody 解授权确认命令体:空体 = 无字段命令(既有
// 授权流钉测与存量客户端的空 body 照常接受,naslo-kwppx「现有授权流
// 不变」;mediaDecode 空体先例),非空体走严格解码(unknown field/
// 重复键/尾随数据=422,decodeJSON 同纪律;预算 MaxSyncAuthorizeBodyBytes)。
func decodeSyncAuthorizeBody(w http.ResponseWriter, r *http.Request, v *SyncAuthorizeDeletionInput) bool {
	if ct := r.Header.Get("Content-Type"); ct != "" && !strings.HasPrefix(ct, "application/json") {
		writeError(w, "sync", errs.E(errs.CodeUnsupportedMediaType,
			"sync: request body must be application/json"))
		return false
	}
	raw, err := io.ReadAll(io.LimitReader(r.Body, MaxSyncAuthorizeBodyBytes+1))
	if err != nil {
		writeError(w, "sync", errs.E(errs.CodeMalformedBody, "sync: request body unreadable"))
		return false
	}
	if len(raw) > MaxSyncAuthorizeBodyBytes {
		writeError(w, "sync", errs.E(errs.CodePayloadTooLarge,
			"sync: request body exceeds the limit",
			"limitBytes", strconv.Itoa(MaxSyncAuthorizeBodyBytes)))
		return false
	}
	if len(bytes.TrimSpace(raw)) == 0 {
		return true
	}
	if err := jsonx.DecodeStrict(raw, v); err != nil {
		writeError(w, "sync", err)
		return false
	}
	return true
}
