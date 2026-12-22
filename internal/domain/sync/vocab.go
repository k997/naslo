package sync

// 词汇、任务规格与配额(fail-closed 词汇管理:schema/类型层存全词汇,
// 域内准入只放行已验证组合)。裁决出处:docs/architecture.md §8.2(方向、
// 删除传播、冲突语义)与 §9(最小充分状态词汇);旧仓考古对应
// docs/audit/nexora/reports/sync.md §3「fail-closed 词汇管理」。

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"naslo/internal/errs"
)

// 策略词汇(全词汇可见;放行组合由下方 mvpSpecRefusal 冻结)。
const (
	// 方向(§8.2:单向镜像与双向同步)。TWO_WAY 自 naslo-rd6.2 起转正:
	// 双向引擎(twoway.go)按 §8.2 七行真值表执行,放行组合见
	// mvpSpecRefusal(rd6.1 期的 discard 钉测已改写为放行钉测,无死词汇)。
	DirectionONE_WAY = "ONE_WAY"
	DirectionTWO_WAY = "TWO_WAY"

	// 冲突策略(§8.2 矩阵:「双方变化且内容不同→保留双方,记录冲突,
	// 不自动覆盖」)。FAIL 是单向冲突面与双向引擎共同的策略词;全局赢者
	// 词(SOURCE_WINS/DESTINATION_WINS)仍是关闭词汇——§8.2 禁止自动
	// 覆盖,逐冲突决议走 resolve.go 的决定词,不开全局赢者通道。
	ConflictFAIL = "FAIL"

	// 删除策略(§8.2:「一侧删除…按已明确启用的删除传播规则执行」)。
	// KEEP_REMOTE:删除不传播,幸存副本保留(单向与双向的默认)。
	// MIRROR:删除传播显式启用的声明词(naslo-dpt.6 起用于镜像含删除,
	// naslo-rd6.2 起用于双向)——它只声明 mandate,逐轮执行仍被作业级
	// 显式授权(sync_jobs.delete_authorized_at,v035)把守,未授权轮次
	// 候选按 KEEP_REMOTE 处置,绝不删除。
	DeleteKEEP_REMOTE = "KEEP_REMOTE"
	DeleteMIRROR      = "MIRROR"
)

// 单向镜像模式词汇(§8.2:「单向任务区分『仅更新』与『镜像含删除』」;
// naslo-dpt.6)。空串 = 旧 v1 冲突面 Profile(存量行 spec_json 无 mode
// 键读回即空串,零迁移);两个镜像模式都不走冲突面(单向无冲突语义,
// 差异预览替代——判定出处 §8.2 单向段 + 票 naslo-dpt.6 验收 4)。
const (
	// ModeMirrorUpdate:仅更新——源侧变化以 CREATE/UPDATE 传播,永不删
	// (目的端独有对象一律 KEEP_REMOTE)。
	ModeMirrorUpdate = "MIRROR_UPDATE"
	// ModeMirrorMirror:镜像含删除——目的端独有对象是删除候选,执行被
	// 作业级显式授权与逐轮冻结基线重验双重把守。
	ModeMirrorMirror = "MIRROR_MIRROR"
)

// MVPProfile 是 v1 放行引擎的 Profile 词(只出现在准入拒绝消息里,不落
// 库——更名无迁移面)。rd6.1 期为 "nas-local-one-way-v1" 只放行单向;
// naslo-rd6.2 双向转正后更名:单向(冲突面/镜像两模式)与双向同属一个
// 已验证 Profile。
const MVPProfile = "nas-sync-v1"

// DeletionBudget 是 v1 删除预算(§8.2:删除传播未启用 ⇒ deleteBudget=0)。
// 计划器结构性不产生删除;该常量是 run 在执行前断言的不变量。
const DeletionBudget = 0

// Run 状态词汇(§9 最小充分;§8.2 暂停词 BLOCKED/HISTORY_UNKNOWN)。
const (
	RunIdle           = "IDLE"
	RunScanning       = "SCANNING"
	RunPlanned        = "PLANNED"
	RunApplying       = "APPLYING"
	RunVerifying      = "VERIFYING"
	RunCompleted      = "COMPLETED"
	RunPartial        = "PARTIAL"
	RunConflicted     = "CONFLICTED"
	RunBlocked        = "BLOCKED"
	RunHistoryUnknown = "HISTORY_UNKNOWN"
)

// Item 基线状态(§9:执行与证据留在自己领域;ITEM_PREPARED 是唯一在途值)。
const (
	ItemPrepared   = "ITEM_PREPARED"
	ItemSynced     = "SYNCED"
	ItemConflict   = "CONFLICTED"
	ItemFailed     = "FAILED"
	ItemKeptRemote = "KEPT_REMOTE"
)

// Head 有效性词汇。
const (
	HeadValid          = "VALID"
	HeadHistoryUnknown = "HISTORY_UNKNOWN"
)

// run 终态集:一个 run 永不离开的状态。
var terminalRunStates = map[string]bool{
	RunCompleted: true, RunPartial: true, RunConflicted: true,
	RunBlocked: true, RunHistoryUnknown: true,
}

// runTransitions 是合法迁移表(readable statement;写路径全部经 CAS,
// 本表是恢复归档的合法性依据:BLOCKED 必须能从每个非终态到达)。
var runTransitions = map[string][]string{
	RunIdle:      {RunScanning, RunBlocked},
	RunScanning:  {RunPlanned, RunBlocked, RunHistoryUnknown},
	RunPlanned:   {RunApplying, RunBlocked},
	RunApplying:  {RunVerifying, RunBlocked},
	RunVerifying: {RunCompleted, RunPartial, RunConflicted, RunBlocked},
}

// 逐 item 动作词汇。DELETE 由 naslo-dpt.6 进入词表,但只有已授权的
// MIRROR_MIRROR 计划器能产生它(mirror.go planMirror 的结构性守卫 + run
// 执行前 armed 断言双面把守);legacy/MIRROR_UPDATE 计划器结构性不能
// 产生删除(DeletionBudget=0,KEEP_REMOTE)。
const (
	ActionCreate     = "CREATE"
	ActionUpdate     = "UPDATE"
	ActionKeep       = "KEEP"
	ActionConflict   = "CONFLICT"
	ActionKeptRemote = "KEPT_REMOTE"
	ActionDelete     = "DELETE"
)

// 冲突分类词(§8.2 矩阵逐项落码; beside 安全处置记录事实)。
const (
	// ConflictHistoryMissing:首次同名目标 / 基线丢失 → 不自动覆盖。
	ConflictHistoryMissing = "HISTORY_MISSING"
	// ConflictPreparedUnresolved:在途 ITEM_PREPARED 未核清 → 恢复路径的
	// fail-closed 冲突(§9:无法确定是否产生效果 → 保留必要占用)。
	ConflictPreparedUnresolved = "ITEM_PREPARED_UNRESOLVED"
	// ConflictDestChanged:双方变化且内容不同 → 保留双方,记录冲突。
	ConflictDestChanged = "DESTINATION_CHANGED_INDEPENDENTLY"
	// ConflictBothChanged(naslo-rd6.2):双向矩阵行4——双方独立变化且
	// 内容不同 → 保留双方,记录冲突,不自动覆盖(§8.2 行4 逐字;与单向
	// ConflictDestChanged 措辞区分:双向两侧都是变化方,没有「另一侧」)。
	ConflictBothChanged = "BOTH_CHANGED_INDEPENDENTLY"
	// ConflictDeletedVsModified:一侧删除,另一侧已修改 → 保留修改内容。
	ConflictDeletedVsModified = "DELETED_VS_MODIFIED"
	// ConflictDestRaced:扫描与写入窗口之间目的端被并发改动(§8.2:源或
	// 目标在传输期间变化则保留双方并报告冲突)。
	ConflictDestRaced = "DESTINATION_RACED"
	// ReasonDigestMismatch:发布内容与钉扎窗口摘要不一致的记账词
	// (非状态词;item 仍落 FAILED/保持旧态)。
	ReasonDigestMismatch = "DIGEST_MISMATCH"
)

// 镜像删除跳过原因词(naslo-dpt.6:删除传播执行前对当轮冻结基线逐项
// 重验,漂移=跳过+如实入账,不盲删;三态纪律与 Nexora 教训 6——基线
// 漂移是「事实不再成立」,既不执行也不算成功)。词入 FailedItems 投影。
const (
	// ReasonDeleteBaselineDrift:冻结事实不再成立——目的端版本离开计划
	// 钉扎(或对象已消失/条件删除围栏输给并发改动)。该对象本轮保留,
	// 下一轮从新鲜扫描重新判定。
	ReasonDeleteBaselineDrift = "DELETE_BASELINE_DRIFT"
	// ReasonDeleteSourceReappeared:源端在扫描与删除之间重新出现该路径
	// ——「源已删除」的前提失效,镜像mandate对该对象解除(探针读成功即
	// 漂移;resolve.go verifySelectionPins 的源缺失钉同姿势)。
	ReasonDeleteSourceReappeared = "DELETE_SOURCE_REAPPEARED"
	// ReasonDeleteVerifyFailed:条件删除已返回 durable,但缺席复核未证
	// ——效果不明如实入账(绝不把 ACK 当证据,写后必观察)。
	ReasonDeleteVerifyFailed = "DELETE_VERIFY_FAILED"
)

// BLOCKED/HISTORY_UNKNOWN 原因词(run 报告面;typed 词先于判断)。
const (
	BlockedEndpointUnavailable    = "ENDPOINT_UNAVAILABLE"
	BlockedSourceUnstable         = "SOURCE_UNSTABLE"
	BlockedDestUnavailable        = "DESTINATION_UNAVAILABLE"
	BlockedPartialScan            = "PARTIAL_SCAN"
	BlockedTrackedItemsExceeded   = "TRACKED_ITEMS_EXCEEDED"
	BlockedDeletionBudgetExceeded = "DELETION_BUDGET_EXCEEDED"
	// BlockedDeletionUnsupported(naslo-dpt.6):已授权 MIRROR_MIRROR 的
	// 轮次计划出了删除,但装配的 transport 未实现 SyncDeleter——能力不
	// 完整就拒绝执行(工程纪律 7),绝不静默降级为「保留继续跑」。
	BlockedDeletionUnsupported = "DELETION_UNSUPPORTED"
)

// FilterSpec 是 include/exclude 过滤(scope 前缀语义;属于源端枚举,
// 变更必须 bump filterRevision——过滤代次变化使旧基线失效)。
type FilterSpec struct {
	Include []string `json:"include,omitempty"`
	Exclude []string `json:"exclude,omitempty"`
}

// EndpointRef 是一个同步端点:本机已导入空间的 Storage scope(scope 为
// 规范相对路径,"" = 空间根)。远端端点 ref 属于后续传输适配票,V1 词汇
// 未放行——准入只认本机 storage。
type EndpointRef struct {
	StorageUID string      `json:"storageUid"`
	Scope      string      `json:"scope,omitempty"`
	Filters    *FilterSpec `json:"filters,omitempty"`
}

// Spec 是一个同步任务的规格(§8.2:端点引用、方向及规则)。每个模式的
// 已验证组合由 mvpSpecRefusal 冻结,组合之外 typed 拒绝(UNSUPPORTED)
// ——词汇在类型层可见,入口紧闭。
type Spec struct {
	Source      EndpointRef `json:"source"`
	Destination EndpointRef `json:"destination"`
	Direction   string      `json:"direction"`
	// Mode 选择单向镜像模式(§8.2「仅更新」vs「镜像含删除」):"" =
	// 旧 v1 冲突面 Profile(存量行零迁移);MIRROR_UPDATE/MIRROR_MIRROR
	// 是镜像模式(无冲突面,差异预览替代)。naslo-dpt.6。
	Mode string `json:"mode,omitempty"`
	// ConflictPolicy / DeletePolicy 的可放行组合随 Mode 冻结(见常量注释
	// 与 mvpSpecRefusal):legacy=FAIL/KEEP_REMOTE;镜像模式无冲突面
	// (ConflictPolicy 空——存一个镜像计划器不解释的词是 S2 通道),
	// DeletePolicy = KEEP_REMOTE(MIRROR_UPDATE)/ MIRROR(MIRROR_MIRROR)。
	ConflictPolicy string `json:"conflictPolicy"`
	DeletePolicy   string `json:"deletePolicy"`
	// FilterRevision 标识基线建立时的过滤语义;源过滤变更必须 bump
	// (过滤代次变化使旧基线 HISTORY_UNKNOWN)。
	FilterRevision int64 `json:"filterRevision"`
	// Schedule 是日程词汇(naslo-beq「S2 slot 制」):{}(手动,永不自排)
	// 或 {"dailyAtUtc":"HH:MM"}。只存能解释的词——准入(mvpSpecRefusal)
	// 拒绝解释不了的词,S2 教训「存了但不解释→每次 reconcile 都 run」在
	// 入口关闭。词形数学见 schedule.go。
	Schedule Schedule `json:"schedule"`
}

// JobRow 是一行 sync_jobs(已通过准入的任务)。
type JobRow struct {
	UID            string
	Source         EndpointRef
	Destination    EndpointRef
	Direction      string
	Mode           string
	ConflictPolicy string
	DeletePolicy   string
	FilterRevision int64
	// Schedule 是准入钉住的日程词;LastScheduledSlot 是调度窗口的消费
	// 事实('' = 从未消费;单调 CAS 维护,v021 列)。两者都由 scheduler
	// 读,运行守卫只消费 Schedule 的可解释性。
	Schedule          Schedule
	LastScheduledSlot string
	// DeleteAuthorizedAt 是镜像删除传播的作业级授权事实(v035 列;
	// 零值 = 未授权——删除候选按 KEEP_REMOTE 处置,绝不执行)。授权是
	// 显式动作(AuthorizeMirrorDeletion),不是创建模式词的隐含默认;
	// 单调事实,v1 不提供撤销(撤销后的首轮比较自会重新呈现差异)。
	DeleteAuthorizedAt time.Time
	// Paused 是调度暂停位(v076 列;naslo-y6b1):true = 自调度循环不再
	// 触发该任务(停止未来自动触发),手动 Run Now 仍可用,在途 run 不被
	// 强制中断。暂停改的是调度门,不是任务能力——基线/端点引用/删除传播
	// 授权原样保留。
	Paused bool
}

// DeletionAuthorized 报告作业的镜像删除传播授权是否成立(零值/不可解析
// 时间戳都按未授权处理——fail closed:损坏的授权证据绝不是授权,
// store.go parseTimeOrZero)。只有 MIRROR_MIRROR 作业可能有授权事实。
func (j JobRow) DeletionAuthorized() bool { return !j.DeleteAuthorizedAt.IsZero() }

// mvpSpecRefusal 检查任务规格是否属于放行的 MVP 组合;空串 = 放行,
// 非空 = typed UNSUPPORTED 的原因词。已验证组合之外的一切在准入处关闭:
// 不存在「存量任务漂移进未验证 profile」的通道。naslo-beq 起日程词一并
// 受检:解释不了的日程词与未验证方向/策略同面拒绝(S2 教训——存了不能
// 执行的词等于埋一个必然误读的字段;运行守卫与准入同源,坏词的存量行
// 得到 BLOCKED run 而不是被调度器静默解释)。
//
// naslo-dpt.6 起按 Mode 分组合:legacy("")保持 rd6.1 v1 冻结组合
// (ONE_WAY/FAIL/KEEP_REMOTE);镜像模式无冲突面(ConflictPolicy 必须为
// 空——镜像计划器不解释任何冲突策略词,存非空词即 S2 通道),删除策略
// 按「仅更新」/「镜像含删除」分词(KEEP_REMOTE/MIRROR)。naslo-rd6.2 起
// Direction=TWO_WAY 转正(冲突面 FAIL——§8.2 行4/行6「保留双方/保留修改
// 内容,记录冲突,不自动覆盖」,双向没有自动赢者;删除策略 KEEP_REMOTE
// 默认关闭传播 / MIRROR 显式启用,执行仍被作业级授权把守)。模式词本身
// 随 spec_json 存储(v016 的 json_valid CHECK 容纳,无需 schema 扩词表
// ——词汇准入是域内逻辑,不是 schema 收窄;裁决写在 v035 文件头)。
func mvpSpecRefusal(spec Spec) string {
	switch spec.Mode {
	case "":
		if spec.Direction == DirectionTWO_WAY {
			switch {
			case spec.ConflictPolicy != ConflictFAIL:
				return "conflictPolicy " + spec.ConflictPolicy + " is not admitted for " + DirectionTWO_WAY
			case spec.DeletePolicy != DeleteKEEP_REMOTE && spec.DeletePolicy != DeleteMIRROR:
				return "deletePolicy " + spec.DeletePolicy + " is not admitted for " + DirectionTWO_WAY
			}
		} else {
			switch {
			case spec.Direction != DirectionONE_WAY:
				return "direction " + spec.Direction + " is not admitted in " + MVPProfile
			case spec.ConflictPolicy != ConflictFAIL:
				return "conflictPolicy " + spec.ConflictPolicy + " is not admitted in " + MVPProfile
			case spec.DeletePolicy != DeleteKEEP_REMOTE:
				return "deletePolicy " + spec.DeletePolicy + " is not admitted in " + MVPProfile
			}
		}
	case ModeMirrorUpdate, ModeMirrorMirror:
		wantDelete := DeleteKEEP_REMOTE
		if spec.Mode == ModeMirrorMirror {
			wantDelete = DeleteMIRROR
		}
		switch {
		case spec.Direction != DirectionONE_WAY:
			return "direction " + spec.Direction + " is not admitted for " + spec.Mode
		case spec.ConflictPolicy != "":
			// 镜像模式无冲突面(§8.2 单向段;票 naslo-dpt.6 验收 4):
			// 传输期竞态一律围栏拒绝+如实入账,不存在可选择的冲突策略。
			return "mirror modes have no conflict face; conflictPolicy must be empty"
		case spec.DeletePolicy != wantDelete:
			return "deletePolicy " + spec.DeletePolicy + " is not admitted for " + spec.Mode
		}
	default:
		return "mode " + spec.Mode + " is not admitted in " + MVPProfile
	}
	switch {
	case spec.FilterRevision < 1:
		return "filterRevision must be >= 1"
	case spec.Source.StorageUID == "" || spec.Destination.StorageUID == "":
		return "both endpoints must name a storage"
	case filterSet(spec.Destination.Filters):
		// 引擎与 Rebaseline 只解释 Source.Filters(同步方向上的比较范围);
		// Destination.Filters 无任何解释者——存了不解释的词是 S2 通道
		// (2026-10-05 审查裁决:准入关闭,放行之日须有真实解释者)。
		return "destination filters are not admitted in " + MVPProfile + " (only source filters are interpreted)"
	}
	if err := spec.Schedule.Validate(); err != nil {
		var e *errs.Error
		if errors.As(err, &e) {
			return "schedule is outside the executable vocabulary: " + e.Message
		}
		return "schedule is outside the executable vocabulary"
	}
	return ""
}

// RunCoverage 是一轮 run 的诚实报告(计数是权威;失败投影有界截断,
// 计数永不截断)。字段语义见各注释;零值即「未观察到任何事实」。
type RunCoverage struct {
	ScanIDs     []string `json:"scanIds,omitempty"`
	Complete    bool     `json:"complete"`
	SourceItems int      `json:"sourceItems"`
	DestItems   int      `json:"destinationItems"`
	Created     int      `json:"created"`
	Updated     int      `json:"updated"`
	Kept        int      `json:"kept"`
	Conflicts   int      `json:"conflicts"`
	Failures    int      `json:"failures"`
	// KeptRemote:源缺失而保留的目的端副本数(§8.2:「一侧删除,另一侧
	// 未变」在本 Profile 的处置=保留;不叫备份保留)。
	KeptRemote int `json:"keptRemote"`
	// 删除面。legacy/MIRROR_UPDATE Profile 恒 0(计划器结构性不产生删除;
	// 非零=Profile 不变量被破坏,run 在执行任何动作前拒绝)。
	// MIRROR_MIRROR 已授权轮次:Planned=本轮删除候选数,Executed+Skipped
	// == Planned 守恒(逐项要么执行要么被冻结基线重验跳过,绝不静默蒸发)。
	DeletionsPlanned   int `json:"deletionsPlanned"`
	DeletionsExecuted  int `json:"deletionsExecuted"`
	DeletionBudgetLeft int `json:"deletionBudgetLeft"`
	// DeletionsSkipped(naslo-dpt.6):删除执行面里被冻结基线重验跳过的
	// 候选数(计划钉扎漂移/源端复现——跳过+如实入账,不盲删;逐项原因
	// 在 FailedItems 投影,DELETE_* 原因词)。与 Executed 对 Planned
	// 守恒:Executed+Skipped == Planned。计划期已判漂移的候选不进执行
	// 面,不计入本词(保留事实在 KeptRemote 与失败投影)。
	DeletionsSkipped int `json:"deletionsSkipped,omitempty"`
	// DeletionsPendingAuthorization(naslo-dpt.6):MIRROR_MIRROR 未授权
	// 轮次里「已授权才删」的候选数(本轮按 KEEP_REMOTE 处置保留;预览
	// 面如实列出同一集合)。
	DeletionsPendingAuthorization int `json:"deletionsPendingAuthorization,omitempty"`
	// DeletionsDeferred(naslo-pah④;naslo-0jac8① 扩展为同一词族的两种
	// 延后形状):已授权轮次里被策略门槛延后的删除候选数——头超龄(或记录
	// 时刻不可证)时删除不执行;或计划期目的端已离开可信基线(「一侧删除,
	// 另一侧已修改」的保护面)时本轮保留。两种形状都按 KEEP_REMOTE 处置
	// 保留(计入 KeptRemote)。刻意不计 Failures:这是策略性延后而非失败,
	// 轮次保持可完成——本轮成功刷新头,下一轮连续性/新鲜扫描自愈后删除
	// 恢复资格;若计失败落 PARTIAL,头不刷新,「源有删除挂起」的超龄或
	// 漂移任务会死锁在延后上(镜像模式无冲突面,没有决议回路可走)。
	DeletionsDeferred int `json:"deletionsDeferred,omitempty"`
	// FailedItems 是逐 item 失败投影(有界):MaxReportedItemFailures 条
	// 之外只记截断标志。Failures 计数永不截断。
	FailedItems          []FailedItem `json:"failedItems,omitempty"`
	FailedItemsTruncated bool         `json:"failedItemsTruncated,omitempty"`
	// ReadmissionCause:HISTORY_UNKNOWN run 保留的重新准入原因词
	// (§8.2:要求重新确认基线——原因跟着事实走)。失联(BLOCKED)
	// 刻意不携带:基础设施故障绝不是历史判定。
	ReadmissionCause string `json:"readmissionCause,omitempty"`
	// RecoveryCause:run 未到达自己终态词时的恢复记账词——租约超时归档
	// STALE_RUN(recovery.go),协作取消检查点结算 PASS_CANCELED(naslo-
	// f6up,canceledExit)。设置它的 run 都没有到达自己的终态词。
	RecoveryCause string `json:"recoveryCause,omitempty"`
}

// FailedItem 是一条 item 级失败投影:账本键 + typed 原因词。
type FailedItem struct {
	PathKey string `json:"pathKey"`
	Reason  string `json:"reason"`
}

// MaxReportedItemFailures 有界失败投影上限;计数不截断。
const MaxReportedItemFailures = 100

// recordItemFailure 结算一条 FAILED item:权威计数恰加一次(w205:
// 每 item 恰计一次,verify 不复算),投影到上限为止。
func recordItemFailure(coverage *RunCoverage, pathKey, reason string) {
	coverage.Failures++
	if len(coverage.FailedItems) >= MaxReportedItemFailures {
		coverage.FailedItemsTruncated = true
		return
	}
	coverage.FailedItems = append(coverage.FailedItems, FailedItem{PathKey: pathKey, Reason: reason})
}

// failureReasonOf 把 transport 失败渲染成 typed 词:errs.Error 带稳定
// 词汇,未分类的基础设施故障报 INTERNAL,不为调用点发明新词。
func failureReasonOf(err error) string {
	var e *errs.Error
	if errors.As(err, &e) {
		return string(e.Code)
	}
	return string(errs.CodeInternal)
}

// isWriteAction 报告动作的 apply 是否执行持久目的端写(verify 复检面)。
func isWriteAction(action string) bool {
	return action == ActionCreate || action == ActionUpdate
}

// ---------------------------------------------------------------------------
// scope/path 语义
// ---------------------------------------------------------------------------

const (
	maxScopeSegmentBytes = 255
	maxScopeSegments     = 256
	maxScopeBytes        = 4096
)

// CanonicalScope 规范化端点 scope:"" 保持 ""(空间根);否则按 '/' 分段,
// 折叠空段与 ".",拒绝 ".."、NUL 与超限。组件逐字节存储(V1 不做 NFC)。
func CanonicalScope(p string) (string, error) {
	if p == "" {
		return "", nil
	}
	segments := strings.Split(strings.Trim(p, "/"), "/")
	out := make([]string, 0, len(segments))
	for _, seg := range segments {
		switch seg {
		case "", ".":
			continue
		case "..":
			return "", errs.E(errs.CodeSchemaInvalid,
				`endpoint scope must not contain ".." segments`, "field", "scope")
		default:
			if strings.ContainsRune(seg, '\x00') {
				return "", errs.E(errs.CodeSchemaInvalid,
					"endpoint scope segment must not contain NUL", "field", "scope")
			}
			if len(seg) > maxScopeSegmentBytes {
				return "", errs.E(errs.CodeSchemaInvalid,
					"endpoint scope segment exceeds 255 bytes", "field", "scope")
			}
			out = append(out, seg)
		}
	}
	if len(out) > maxScopeSegments {
		return "", errs.E(errs.CodeSchemaInvalid,
			"endpoint scope exceeds 256 segments", "field", "scope")
	}
	joined := strings.Join(out, "/")
	if len(joined) > maxScopeBytes {
		return "", errs.E(errs.CodeSchemaInvalid,
			"endpoint scope exceeds 4096 bytes", "field", "scope")
	}
	return joined, nil
}

// CanonicalScopeOrEmpty 是已通过准入的 scope 的无错读取路径。
func CanonicalScopeOrEmpty(p string) string {
	s, err := CanonicalScope(p)
	if err != nil {
		return strings.Trim(p, "/")
	}
	return s
}

// scopesOverlap 报告两个已规范 scope 是否冲突:相等,或一个是另一个的
// 段边界祖先。空 scope 是空间根,与同 storage 的一切重叠。
func scopesOverlap(a, b string) bool {
	if a == b {
		return true
	}
	if a == "" || b == "" {
		return true // 根与任何子 scope 重叠
	}
	short, long := a, b
	if len(short) > len(long) {
		short, long = b, a
	}
	return strings.HasPrefix(long, short+"/")
}

// PathKey 是逐 item 基线账本键:源端 scope 与相对路径的规范组合
// (真实规范串,永不哈希——哈希/大小写碰撞时按原键精确比较)。
func PathKey(source EndpointRef, rel string) string {
	scope := CanonicalScopeOrEmpty(source.Scope)
	switch {
	case scope == "":
		return rel
	case rel == "":
		return scope
	default:
		return scope + "/" + rel
	}
}

// filterMatch 应用 include/exclude(scope 前缀语义):路径被至少一个
// include 覆盖(空 include = 全部)且不被任何 exclude 覆盖才算在范围内;
// 范围外路径不产生任何判定。
// filterSet 报告过滤词是否携带了任何实际词条(nil 或空壳 = 未设置)。
func filterSet(f *FilterSpec) bool {
	return f != nil && (len(f.Include) > 0 || len(f.Exclude) > 0)
}

func filterMatch(f *FilterSpec, rel string) bool {
	if f == nil {
		return true
	}
	if len(f.Include) > 0 {
		in := false
		for _, inc := range f.Include {
			if rel == inc || hasPathPrefix(rel, inc) {
				in = true
				break
			}
		}
		if !in {
			return false
		}
	}
	for _, exc := range f.Exclude {
		if rel == exc || hasPathPrefix(rel, exc) {
			return false
		}
	}
	return true
}

// hasPathPrefix 报告 rel 是否位于目录 prefix 内(段边界)。
func hasPathPrefix(rel, prefix string) bool {
	return len(rel) > len(prefix) && rel[:len(prefix)] == prefix && rel[len(prefix)] == '/'
}

// ---------------------------------------------------------------------------
// §5 配额(文档数字直接落码;字段仅供测试收缩,生产保持默认)
// ---------------------------------------------------------------------------

const (
	// DefaultTrackedItemLimit:每 Job tracked item 上限;超限 BLOCKED,
	// 绝不静默截断。
	DefaultTrackedItemLimit = 1_000_000
	// DefaultBatchItems:apply 批内存粒度(批次只限内存,不重置累计
	// 计数与预算)。
	DefaultBatchItems = 128
	// DefaultApplyYieldWindow:批间写面让路窗口(NX-0537)。长任务循环里
	// 每写事务即使再短,连续发射也会饿死共享写面;让路窗口 ≥ 被让者的
	// 预算,排队写才能在自己的预算内完成。只在「还有后续批」的批界让路:
	// 末批在 verify 前不加死等。
	DefaultApplyYieldWindow = 250 * time.Millisecond
	// DefaultRunBudget:单轮 pass(RunSync/Rebaseline)的整体时间预算
	// (naslo-tu32 第二道防线)。会话级看门狗把每个 transport 调用钉在
	// 有界时间内,但一轮 pass 含不限量的逐 item 会话——挂起远端上每个
	// item 各烧一次会话 idle 预算的聚合仍然无界;预算 ctx 到点后,
	// apply/verify 的 item 检查点与取消归因面按协作取消结算(BLOCKED +
	// PASS_CANCELED),已提交进度持久,下一窗口续跑;全局 worker slot
	// (一切写动词共享)因此至多被一轮 pass 占用一个预算期,调度循环
	// (单 goroutine 串行)不再被永久楔死。
	//
	// 取值:必须宽过「单个 transport 会话的合法最长时间」——一次 Scan
	// 是单会话(DefaultMaxScanEntries 逐文件 open/read/close,慢速链路上
	// 小时级),预算若短于它,该 pass 永远跨不过扫描阶段;6h 同时覆盖
	// 单个巨型文件在 WAN 速度下的整读整写。超出预算的健康 pass 被切块
	// 续跑(批间 checkpoint 持久进度),单会话本身超过 6h 的端点是已
	// 登记的容量边界。
	DefaultRunBudget = 6 * time.Hour
)

// quotas 携带归一后的引擎限额。
type quotas struct {
	trackedItems int
	batchItems   int
	yieldWindow  time.Duration
	runBudget    time.Duration
}

// normalizeQuotas 归一限额:0 = 文档默认值(生产安全:装配漏配也不会
// 重新引入写面饥饿);负值 = 显式零窗口(仅测试的红面对照用)。
func normalizeQuotas(tracked, batch int, yield, runBudget time.Duration) quotas {
	q := quotas{
		trackedItems: DefaultTrackedItemLimit,
		batchItems:   DefaultBatchItems,
		yieldWindow:  DefaultApplyYieldWindow,
		runBudget:    DefaultRunBudget,
	}
	if tracked > 0 {
		q.trackedItems = tracked
	}
	if batch > 0 {
		q.batchItems = batch
	}
	switch {
	case yield > 0:
		q.yieldWindow = yield
	case yield < 0:
		q.yieldWindow = 0
	}
	if runBudget > 0 {
		q.runBudget = runBudget
	}
	return q
}

// checkTrackedItemLimit 是 §5 tracking 上限:plan 或既有账本超限时 run
// 在产生任何判定前 BLOCKED(任务保持可恢复;绝不静默截断)。
func checkTrackedItemLimit(planItems, baselineItems, limit int) error {
	if planItems > limit || baselineItems > limit {
		return errs.E(errs.CodeInternal,
			"sync: tracked item footprint exceeds the documented cap",
			"planItems", fmt.Sprint(planItems),
			"baselineItems", fmt.Sprint(baselineItems),
			"limit", fmt.Sprint(limit))
	}
	return nil
}
