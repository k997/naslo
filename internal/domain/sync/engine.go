package sync

// 单向 run 引擎(§8.2;旧仓 engine.go 骨架思想的 naslo rewrite:身份
// 探测先行、双侧完整枚举、逐 item prepared→durable→commit、verify 只查
// 接纳项、批间 checkpoint+yield,kernel 化外壳全部剥离)。
//
// 每 run 流程:建 run 行 → 验证双侧端点身份(失联是输入,在状态机推进
// 之前判定)→ 判定基线头有效性(失效 fail closed 到 HISTORY_UNKNOWN,
// 停止删除传播要求重新确认)→ 完整枚举两棵树(不完整是 BLOCKED,绝不
// 是判断依据)→ 按 §8.2 矩阵计划 → 逐 item 三段式 apply(意图→durable→
// 基线)→ verify(只查接纳项)→ 终态。计划分形(naslo-dpt.6):legacy
// Profile 走冲突面矩阵(plan,结构性不产生删除,KEEP_REMOTE 保留,
// deleteBudget=0;FAIL 策略下冲突只记录不覆盖);镜像模式(MIRROR_UPDATE
// / MIRROR_MIRROR)走 mirror.go 的镜像矩阵——无 CONFLICT 分支(单向无
// 冲突语义,差异预览替代),删除只在已授权 MIRROR_MIRROR 轮次进计划并
// 逐项对当轮冻结基线重验。只有 COMPLETED run 推进基线头(终态与头同一
// 事务,不可分裂)。

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"sync"
	"time"

	"naslo/internal/errs"
	"naslo/internal/ids"
	"naslo/internal/operation"
	"naslo/internal/sqlite"
	"naslo/internal/sqlite/opdb"
)

// EngineDeps 携带注入的协作方。Transport 为 nil 时引擎拒绝运行
// (fail closed:未接线的适配器不是空树)。
type EngineDeps struct {
	DB        DB
	Transport SyncTransport
	// History 为 nil 时默认控制库 store(dbHistory)。
	History HistorySource
	// NewID 铸造不透明标识(run uid、冲突 uid);nil 用 ids.NewUID。
	NewID func(prefix string) string

	// §5 配额旋钮:测试可收缩,生产保持文档默认值——数字是 §8.2 的
	// 策略,不是配置面。
	TrackedItemLimit int
	MaxBatchItems    int
	// ApplyYieldWindow 是 NX-0537 批间写面让路窗口(DefaultApplyYieldWindow)。
	ApplyYieldWindow time.Duration
	// RunBudget 是单轮 pass 的整体时间预算(naslo-tu32;DefaultRunBudget):
	// 到点按协作取消结算,worker slot 至多被占用一个预算期。测试收缩用,
	// 生产保持文档默认值。
	RunBudget time.Duration
}

// Engine 为已准入任务执行 ONE_WAY 同步 pass。
type Engine struct {
	db        DB
	transport SyncTransport
	// deleter 是删除传播的可选端口(naslo-dpt.6):transport 实现了
	// SyncDeleter 才非 nil。nil 时授权动作 typed 拒绝、删除轮次 BLOCKED
	// ——绝不静默降级为「保留继续跑」。
	deleter SyncDeleter
	history HistorySource
	newID   func(prefix string) string
	// worker 是进程级全局单 worker slot(每 Job 单 run、全局 1 worker):
	// 每进程同时至多一个写 pass。引擎在装配里是进程单例,这个 channel
	// 就是全局上限。run 与 Rebaseline 共享同一 slot。
	worker chan struct{}

	trackedItemLimit int
	maxBatchItems    int
	applyYield       time.Duration
	runBudget        time.Duration

	// mu 保护 runner 注册(RegisterKinds 幂等;SubmitRun 读注册表)。
	mu     sync.Mutex
	runner *operation.Runner
}

// NewEngine 构建引擎。
func NewEngine(deps EngineDeps) *Engine {
	history := deps.History
	if history == nil && deps.DB != nil {
		history = dbHistory{db: deps.DB}
	}
	newID := deps.NewID
	if newID == nil {
		newID = ids.NewUID
	}
	var deleter SyncDeleter
	if d, ok := deps.Transport.(SyncDeleter); ok {
		deleter = d
	}
	limits := normalizeQuotas(deps.TrackedItemLimit, deps.MaxBatchItems, deps.ApplyYieldWindow, deps.RunBudget)
	return &Engine{
		db: deps.DB, transport: deps.Transport, deleter: deleter, history: history, newID: newID,
		worker: make(chan struct{}, 1),

		trackedItemLimit: limits.trackedItems,
		maxBatchItems:    limits.batchItems,
		applyYield:       limits.yieldWindow,
		runBudget:        limits.runBudget,
	}
}

// tryWorker 非阻塞抢占全局 worker slot;返回的 release 必须在 pass 结束
// 时调用。ok=false = 另一个写 pass 持有 slot(上游 OPERATION_IN_PROGRESS)。
func (e *Engine) tryWorker() (release func(), ok bool) {
	select {
	case e.worker <- struct{}{}:
		return func() { <-e.worker }, true
	default:
		return nil, false
	}
}

// RunResult 是一轮 pass 的结果。
type RunResult struct {
	RunUID string
	State  string
	// BlockedReason 携带 BLOCKED/HISTORY_UNKNOWN run 的 typed 原因词。
	BlockedReason string
	Coverage      RunCoverage
	// BaselineHead 是 COMPLETED run 提交的基线头。
	BaselineHead string
	// ReadmissionCause 是 HISTORY_UNKNOWN run 保留的重新准入原因
	// (失联 BLOCKED 刻意不携带:基础设施故障不是历史判定)。
	ReadmissionCause string
}

// plannedItem 是一条 §8.2 矩阵决策。
type plannedItem struct {
	Rel     string // 双侧 scope 下的相对路径(v1 1:1 映射)
	PathKey string // 基线账本键(源 scope + rel)
	Action  string // CREATE | UPDATE | KEEP | CONFLICT | KEPT_REMOTE
	// 源端事实。
	SrcVersion string
	SrcDigest  string
	// SrcSize/DestSize 是扫描钉扎的双侧字节尺寸(naslo-hyrb 写面闸的
	// 声明量来源:写目标侧按复制源尺寸判增长——正向取源尺寸,反向取
	// 目的端尺寸)。
	SrcSize int64
	// 目的端事实。
	DestVersion string
	DestDigest  string
	DestSize    int64
	// ExpectedDestV 是 UPDATE 的条件替换期望 token(写前重验对侧 fence)。
	ExpectedDestV  string
	BaselineExists bool
	BaseState      string
	// RefreshBaseline 钉 §8.2 行3 的 KEEP 变体:双侧独立离开基线但内容
	// 摘要相等(完整扫描双侧都产出了可证摘要)——无传输,apply 阶段双侧
	// 重验通过后基线刷新到当前对。摘要缺席时推不出内容一致,计划器落
	// CONFLICT fail closed,绝不携带本标记。
	RefreshBaseline bool
	// Conflict 是随安全处置一起记录的冲突分类词(§8.2 矩阵逐项;今天
	// KEPT_REMOTE 可携带 DELETED_VS_MODIFIED:源缺失且目的端独立移动,
	// 处置仍是保留,但冲突事实被报告而不是无声 keep)。双向计划器
	// (planTwoWay)同样预置它:BOTH_CHANGED_INDEPENDENTLY(行4)与
	// DELETED_VS_MODIFIED(行6)——apply 的 CONFLICT 臂优先消费预置词,
	// 空时才按 legacy 形状推导。
	Conflict string
	// WriteSide 是方向性 item 的写/删目标侧(naslo-rd6.2 双向:
	// SideSource/SideDestination;"" = legacy/镜像 item,写面与删除目标
	// 恒为目的端)。行2 反向传播写源端、行5 双向删除作用于幸存副本侧。
	WriteSide string
	// ExpectedSrcV 是反向传播(写源端)的条件替换围栏(基线源版本)——
	// 「写前重验对侧」的源端形状,与 ExpectedDestV 对偶。
	ExpectedSrcV string
}

// RunSync 对任务执行一轮同步 pass。引擎自带的持久事实(run 行、item
// 账本、基线头)使崩溃后下一轮按证据继续;幂等重放与占用围栏由装配层
// 经 internal/operation 的账本提供(见包注释),引擎不自建第二套。
func (e *Engine) RunSync(ctx context.Context, jobUID string) (RunResult, error) {
	if e.transport == nil {
		return RunResult{}, errInternal("no sync transport wired; the engine refuses to run (fail closed)")
	}
	if e.db == nil {
		return RunResult{}, errInternal("no sync database wired; the engine refuses to run (fail closed)")
	}

	// --- 全局 worker:每进程至多一个写 pass --------------------------------
	releaseWorker, ok := e.tryWorker()
	if !ok {
		return RunResult{}, errs.E(errs.CodeOperationInProgress,
			"another sync pass holds the global worker; retry when it finishes")
	}
	defer releaseWorker()

	// --- 单轮 pass 整体预算(naslo-tu32 第二道)----------------------------
	// 会话级看门狗(provider 面)把每个 transport 调用钉在有界时间内,但
	// 一轮 pass 含不限量的逐 item 会话;预算 ctx 到点后,apply/verify 的
	// item 检查点与取消归因面按协作取消结算(BLOCKED + PASS_CANCELED),
	// 已提交进度持久。worker slot 至多被本轮占用一个预算期——defer
	// releaseWorker 因此必然在有限时间内执行。
	ctx, cancelBudget := context.WithTimeout(ctx, e.runBudget)
	defer cancelBudget()

	// --- 事务 1:任务装载 + 单 run 卫兵 + run 行 ----------------------------
	runUID := "run-" + e.newID("syncrun-")
	var job JobRow
	var refused string // 非空 = run 在创建时被拒(未验证 Profile),原因词
	if err := e.db.Mutate(ctx, func(tx *sql.Tx) error {
		var err error
		job, err = getJobTx(ctx, tx, jobUID)
		if err != nil {
			return err
		}
		// NX-0501:单 run 卫兵兼任恢复门,先于一切其他判定。超租约的行可
		// 证明无主(本调用持有全局 worker slot,且每个 pass 全程持有),
		// 在同一事务里归档孤儿 BLOCKED 并接纳新 run;新鲜行(或输掉的
		// CAS 竞争)保持 busy 应答。
		if uid, state, updated, err := activeRunTx(ctx, tx, jobUID); err != nil {
			return err
		} else if uid != "" {
			if err := tryArchiveStaleRunTx(tx, uid, state, updated, nowUTC()); err != nil {
				return err
			}
		}
		// 运行守卫(与准入同源):MVP 组合之外一律 BLOCKED,任何端点都
		// 不被触碰——不存在「存量任务漂移进未验证 profile」的通道。守卫
		// 在恢复门之后:有活动 run 的漂移存量先过卫兵,绝不绕开它插入
		// 第二行。
		if refusal := mvpSpecRefusal(job.spec()); refusal != "" {
			refused = refusal
			return insertRunTx(tx, RunRow{UID: runUID, JobUID: job.UID, State: RunBlocked,
				Coverage:  RunCoverage{DeletionBudgetLeft: DeletionBudget},
				CreatedAt: nowUTC()})
		}
		return insertRunTx(tx, RunRow{
			UID: runUID, JobUID: jobUID, State: RunIdle,
			Coverage:  RunCoverage{DeletionBudgetLeft: DeletionBudget},
			CreatedAt: nowUTC(),
		})
	}); err != nil {
		return RunResult{}, err
	}
	if refused != "" {
		return RunResult{RunUID: runUID, State: RunBlocked, BlockedReason: refused}, nil
	}

	return e.drive(ctx, job, runUID)
}

// spec 把 JobRow 还原成 Spec 形状(准入守卫读组合词;naslo-beq 起日程词
// 一并受检——解释不了的日程词是漂移进未验证词汇的存量,运行守卫 BLOCKED,
// 绝不被调度器或运行路径静默解释)。
func (j JobRow) spec() Spec {
	return Spec{
		Source: j.Source, Destination: j.Destination,
		Direction: j.Direction, Mode: j.Mode,
		ConflictPolicy: j.ConflictPolicy,
		DeletePolicy:   j.DeletePolicy, FilterRevision: j.FilterRevision,
		Schedule: j.Schedule,
	}
}

// drive 在 run 行存在(IDLE)之后执行本轮。
func (e *Engine) drive(ctx context.Context, job JobRow, runUID string) (RunResult, error) {
	src := SelectorOf(job.Source)
	dst := SelectorOf(job.Destination)

	// --- 能力预检(naslo-dpt.7,§8.2「没有可靠枚举/条件写等必要能力的
	// 端点明确限制相应模式」):模式禁用矩阵在身份探测之前执行——能力
	// 裁决是模式可运行性的第一道判定(非破坏、廉价),且必须在任何其他
	// 探测之前落词,否则确定性「不支持」会被后续探测的无差别失败词掩盖
	// (真实竖切钉出的顺序缺陷)。探针三态:ErrCapabilityUnsupported 是
	// 确定性「端点类不支持」裁决;其余探针错误是瞬态不可达,没有能力
	// 裁决(探针失败 ≠ 能力缺失)。未实现 CapabilityProber 的 transport
	// (本地适配器,端口契约结构性含全部能力)跳过本面。
	if prober, ok := e.transport.(CapabilityProber); ok {
		word, perr := capabilityPreflight(ctx, prober, job, src, dst)
		if perr != nil {
			return RunResult{}, perr
		}
		if word != "" {
			// pass ctx 已死时的探针失败是取消,不是端点事实:按取消结算,
			// 绝不冒充 ENDPOINT_UNAVAILABLE(naslo-tu32:无证据不归因)。
			if cerr := ctx.Err(); cerr != nil {
				return e.canceledExit(runUID, RunIdle, emptyCoverage(), cerr)
			}
			return e.blockObservationRun(runUID, word)
		}
	}

	// --- 身份探测先行(NX-0380):失联从 IDLE 干净 BLOCKED -----------------
	// 探测先于 IDLE→SCANNING 观察迁移。不可用/超时因此把 run 终结在
	// IDLE:不进入枚举、不产生判断、不冒充基础设施故障(§8.2:端点失联
	// …暂停该轮,不把缺失当删除)。确定性「不支持」裁决若从身份探测
	// 浮出(端点类缺席时 Identity 与探针同样失败),由 probeVerdictWord
	// 如实落词——transient 失败词绝不吞掉能力裁决。
	srcID, err := e.transport.Identity(ctx, src)
	if err != nil {
		if cerr := ctx.Err(); cerr != nil {
			return e.canceledExit(runUID, RunIdle, emptyCoverage(), cerr)
		}
		return e.blockObservationRun(runUID, probeVerdictWord(err))
	}
	dstID, err := e.transport.Identity(ctx, dst)
	if err != nil {
		if cerr := ctx.Err(); cerr != nil {
			return e.canceledExit(runUID, RunIdle, emptyCoverage(), cerr)
		}
		return e.blockObservationRun(runUID, probeVerdictWord(err))
	}
	if err := e.db.Mutate(ctx, func(tx *sql.Tx) error {
		return setRunStateTx(tx, runUID, RunIdle, RunScanning, func(r *RunRow) {
			r.SourceIdentity = srcID.IdentityDigest
			r.DestinationIdentity = dstID.IdentityDigest
		})
	}); err != nil {
		return RunResult{}, err
	}

	// --- 基线头有效性(HISTORY_UNKNOWN fail closed)------------------------
	head, hasHead, err := e.history.LatestHead(ctx, job.UID)
	if err != nil {
		return RunResult{}, err
	}
	if hasHead {
		cause := readmissionCauseOf(head, srcID, dstID, job.FilterRevision, nowUTC())
		if cause == ReadmissionCauseHistoryWindow {
			// 超龄不进 fail-closed 硬路径(2026-10-05 审查裁决):基线的内容
			// 事实不随年龄失效,§8.2 的基线失效清单是身份重建/完整扫描失败/
			// 基线丢失——年龄不在其中;迁移纪律禁止旧经验扩大需求。超龄轮次
			// 与正常轮次同判(§8.2 矩阵照常裁决变化),本轮成功即刷新头、
			// 连续性自愈。删除传播(naslo-dpt.6 已启用)的龄窗门槛在镜像
			// 计划器处生效(ReasonDeleteHistoryStale),不走头作废路径。
		} else if cause != ReadmissionCauseNone {
			// 旧基线在观察到的身份/当前过滤代次/其自身有效性下不可信
			// (§8.2:端点身份重建、完整扫描失败或基线丢失时停止删除传播,
			// 要求重新确认基线):拒绝增量 pass,把旧头标记不可用并记录无
			// 基线状态。枚举根本不发生,任何判断都不产生;显式 Rebaseline
			// 是唯一回路。重新准入原因跟着 run 行落库,终态词保持冻结的
			// HISTORY_UNKNOWN。
			err := e.db.Mutate(ctx, func(tx *sql.Tx) error {
				if err := e.history.MarkHeadUnknownTx(tx, job.UID, head.Head, nowUTC()); err != nil {
					return err
				}
				return e.history.RecordHeadTx(tx, HeadRecord{
					JobUID: job.UID,
					Head:   newHeadDigest(job.UID, srcID, dstID, job.FilterRevision, "unbaselined"),
					EndpointIncarnations: []EndpointIncarnation{
						{StorageUID: srcID.StorageUID, Incarnation: srcID.Incarnation, IdentityDigest: srcID.IdentityDigest},
						{StorageUID: dstID.StorageUID, Incarnation: dstID.Incarnation, IdentityDigest: dstID.IdentityDigest},
					},
					FilterRevision: job.FilterRevision,
					Validity:       HeadHistoryUnknown,
					RecordedAt:     nowUTC(),
				})
			})
			if err != nil {
				return RunResult{}, err
			}
			if err := e.db.Mutate(ctx, func(tx *sql.Tx) error {
				return setRunStateTx(tx, runUID, RunScanning, RunHistoryUnknown, func(r *RunRow) {
					r.Coverage.ReadmissionCause = string(cause)
				})
			}); err != nil {
				return RunResult{}, err
			}
			return RunResult{RunUID: runUID, State: RunHistoryUnknown,
				BlockedReason: RunHistoryUnknown, ReadmissionCause: string(cause)}, nil
		}
	}

	// --- 完整枚举两棵树(不完整或失联 = BLOCKED,绝不判断)------------------
	srcScan, err := e.transport.Scan(ctx, src)
	if err != nil {
		// 取消/预算到点不是「源不稳」:按取消结算(naslo-tu32,同上归因纪律)。
		if cerr := ctx.Err(); cerr != nil {
			return e.canceledExit(runUID, RunScanning, emptyCoverage(), cerr)
		}
		return e.blockRun(runUID, BlockedSourceUnstable)
	}
	dstScan, err := e.transport.Scan(ctx, dst)
	if err != nil {
		if cerr := ctx.Err(); cerr != nil {
			return e.canceledExit(runUID, RunScanning, emptyCoverage(), cerr)
		}
		return e.blockRun(runUID, BlockedDestUnavailable)
	}
	if !srcScan.Complete || !dstScan.Complete {
		// 不完整枚举永远不是 keep/删除判断的依据(§8.2 矩阵末行)。
		return e.blockRun(runUID, BlockedPartialScan)
	}

	// --- 计划(§8.2 矩阵 vs 基线账本)---------------------------------------
	var baseline map[string]ItemRow
	if err := e.db.Read(ctx, func(q sqlite.Querier) error {
		var perr error
		baseline, perr = listItemsTx(ctx, q, job.UID)
		return perr
	}); err != nil {
		return RunResult{}, err
	}
	// 计划分形(票 naslo-dpt.6 验收 4):legacy Profile 走冲突面矩阵
	// (plan);镜像模式走镜像矩阵(planMirror,无 CONFLICT 分支,差异
	// 预览替代冲突呈现);双向走七行真值表(planTwoWay,naslo-rd6.2)。
	// 删除传播只在 mandate 声明且作业级授权成立的轮次打开(MIRROR_MIRROR
	// 模式,或 DeleteMIRROR 的双向作业);未授权轮次候选按 KEEP_REMOTE
	// 处置并计入 DeletionsPendingAuthorization(删除绝不执行,验收 2)。
	deletionPropagation := job.DeletionAuthorized() && deletionMandateOf(job)
	// 删除连续性门槛(naslo-pah④):已建立的头必须在 historyMaxAge 内可证
	// 「连续观察到当下」;无头(从未基线化的首轮)不设限——dpt.6 已裁决
	// 首轮存量删除合法(扫描版本钉扎+执行前逐项重验)。超龄轮的删除候选
	// 保留+入账,本轮成功刷新头,下一轮自愈。
	deletionContinuity := deletionContinuityOf(hasHead, head.RecordedAt, nowUTC())
	var plan []plannedItem
	var coverage RunCoverage
	switch {
	case job.Direction == DirectionTWO_WAY:
		// 双向七行真值表(naslo-rd6.2;运行守卫已拒绝 TWO_WAY+镜像模式
		// 的组合,本分支只见 Mode=="" 的双向作业)。
		plan, coverage = e.planTwoWay(job, srcScan, dstScan, baseline, srcID, dstID,
			deletionPropagation, deletionContinuity)
	case job.Mode == "":
		plan, coverage = e.plan(job, srcScan, dstScan, baseline, srcID, dstID)
	default:
		plan, coverage = e.planMirror(job, srcScan, dstScan, baseline, srcID, dstID, deletionPropagation, deletionContinuity)
	}

	// §5 tracking 上限:超限在计划进存在之前 BLOCKED,绝不静默截断。
	if err := checkTrackedItemLimit(len(plan), len(baseline), e.trackedItemLimit); err != nil {
		return e.blockRun(runUID, BlockedTrackedItemsExceeded)
	}
	// 删除预算不变量(§8.2:删除传播未启用 ⇒ deleteBudget=0)。计划器
	// 结构性守卫之外的第二道断言:非传播轮次计划出删除 = 不变量被破坏,
	// run 在执行任何动作前拒绝;已授权轮次的候选要求删除能力在场——
	// 能力不完整就拒绝执行(纪律 7),绝不静默降级为保留继续跑。
	switch {
	case coverage.DeletionsPlanned > DeletionBudget && !deletionPropagation:
		return e.blockRun(runUID, BlockedDeletionBudgetExceeded)
	case coverage.DeletionsPlanned > 0 && e.deleter == nil:
		return e.blockRun(runUID, BlockedDeletionUnsupported)
	}

	if err := e.db.Mutate(ctx, func(tx *sql.Tx) error {
		return setRunStateTx(tx, runUID, RunScanning, RunPlanned, func(r *RunRow) {
			r.ScanID = srcScan.ScanID + "," + dstScan.ScanID
			r.Coverage = coverage
		})
	}); err != nil {
		return RunResult{}, err
	}

	// --- apply(§5 批处理)---------------------------------------------------
	// 状态迁移是结算形写(naslo-zovy4):不许被已取消的 pass ctx 打死——
	// 否则取消恰落在前一检查点与这行之间时 run 滞留非终态,Job 被 30 分钟
	// 崩溃租约锁死(naslo-f6up 宣称已消灭的形状);迁移落地后下一检查点
	// 照常走 canceledExit。
	if err := e.db.Mutate(context.WithoutCancel(ctx), func(tx *sql.Tx) error {
		return setRunStateTx(tx, runUID, RunPlanned, RunApplying, nil)
	}); err != nil {
		return RunResult{}, err
	}
	// acceptedItems 记录 apply 本轮真正提交的每条 pathKey 的内容 pin
	// (读窗口 digest——实际拷贝的字节):verify 只复检这些(w205:apply
	// 已 FAIL/CONFLICT 的 item 由账本保留既有结论,缺的持久副本不得被
	// 第二次计数)。
	acceptedItems := make(map[string]string, len(plan))
	for start := 0; start < len(plan); start += e.maxBatchItems {
		end := start + e.maxBatchItems
		if end > len(plan) {
			end = len(plan)
		}
		for _, item := range plan[start:end] {
			// 协作取消检查点(naslo-f6up):ctx 死在两个 item 之间——引擎
			// 已在安全停止点(§9:到达安全停止点才结算),run 行先落 BLOCKED
			// 再返回,绝不把终态写留给已取消 ctx(必然失败 ⇒ 滞留非终态,
			// 单 run 卫兵+30 分钟崩溃租约把任务与 Rebaseline 一并锁死)。
			if err := ctx.Err(); err != nil {
				return e.canceledExit(runUID, RunApplying, coverage, err)
			}
			accepted, copied, err := e.applyItem(ctx, job, runUID, src, dst, srcID, dstID, item, &coverage)
			if err != nil {
				return RunResult{}, err
			}
			if accepted {
				acceptedItems[item.PathKey] = copied
			}
		}
		// 批界 checkpoint:run 行携带累计 coverage,长 apply 留下持久进度。
		// 取消检查点与 item 界同面(naslo-f6up):结算写携带的累计 coverage
		// 是 checkpoint 所要持久化的超集,先结算后返回。
		if err := ctx.Err(); err != nil {
			return e.canceledExit(runUID, RunApplying, coverage, err)
		}
		if err := e.db.Mutate(context.WithoutCancel(ctx), func(tx *sql.Tx) error {
			return setRunCoverageTx(tx, runUID, coverage)
		}); err != nil {
			return RunResult{}, err
		}
		// NX-0537 批间写面让路:逐 item 账本事务单独看都短,背靠背发射却
		// 让共享单写面被持续占用——排队的控制面写因此超自己的预算。两个
		// 批之间写面空闲至少一个完整让路窗口,排队写得以进入。只调度:
		// 计数/预算/账本零重置;yield 窗里的 ctx 取消与其他检查点取消同面
		// (naslo-f6up:结算 BLOCKED 后返回),只有带后续批的批界才让路:
		// 末批在 verify 前不加死等。
		if end < len(plan) {
			if err := sleepContext(ctx, e.applyYield); err != nil {
				return e.canceledExit(runUID, RunApplying, coverage, err)
			}
		}
	}

	// --- verify(只复检 apply 接纳的 item,w205)-----------------------------
	// 同上(naslo-zovy4):结算形状态写不随请求取消失败。
	if err := e.db.Mutate(context.WithoutCancel(ctx), func(tx *sql.Tx) error {
		return setRunStateTx(tx, runUID, RunApplying, RunVerifying, nil)
	}); err != nil {
		return RunResult{}, err
	}
	for _, item := range plan {
		// verify 腿的协作取消检查点(naslo-f6up):与 apply 的 item 界同面
		// ——取消是安全停止点,结算 BLOCKED 后返回,绝不滞留 VERIFYING。
		if err := ctx.Err(); err != nil {
			return e.canceledExit(runUID, RunVerifying, coverage, err)
		}
		// verify 复检的端点 = item 的写/删目标侧(方向感知,naslo-rd6.2:
		// 双向反向传播与源端删除的目标在源端;legacy/镜像恒为目的端)。
		side := dst
		if item.WriteSide == SideSource {
			side = src
		}
		if item.Action == ActionDelete {
			// 删除的写后必观察(naslo-dpt.6):只复检已执行的删除——缺席
			// 即证实;durable ACK(DeleteConditional 返回)不是证据,对象
			// 仍在 = 效果不明,如实入账(绝不把 ACK 当成功)。跳过的删除
			// 没有副作用,不复检(w205 同纪律)。
			if _, executed := acceptedItems[item.PathKey]; !executed {
				continue
			}
			_, verr := e.transport.Verify(ctx, side, item.Rel)
			switch {
			case verr == nil:
				recordItemFailure(&coverage, item.PathKey, ReasonDeleteVerifyFailed)
			case errors.Is(verr, ErrDestinationMissing):
				// 缺席证实:删除效果确认。
			default:
				recordItemFailure(&coverage, item.PathKey, failureReasonOf(verr))
			}
			continue
		}
		if !isWriteAction(item.Action) {
			continue
		}
		copied, accepted := acceptedItems[item.PathKey]
		if !accepted {
			// §8.2:只有本轮成功 item 更新基线,冲突/失败保留旧项和独立
			// 问题。verify 只复检 apply 已接纳的 item(每 item 恰计一次)。
			continue
		}
		observed, verr := e.transport.Verify(ctx, side, item.Rel)
		if verr != nil && !errors.Is(verr, ErrDestinationMissing) {
			// 端点瞬态读失败(拨号/超时/未分类基础设施码)不是内容证据
			// (naslo-im2w):apply 已交出两级内容证明(write.Digest==
			// window.Digest 与 transport 发布后的 durable 事实),verify
			// 重读失败推不出「副本坏」——行保持 SYNCED,基线不被污染
			// (FAILED 是已结算态,baselineTrustworthy 拒绝它,下一轮
			// 计划器会把「双侧在场但行不可信」判 CONFLICT:一次瞬态故障
			// 变成 N 条假冲突)。只计 run 级失败(终态 PARTIAL),下一轮
			// verify 重新观察(纪律 6:瞬态与确定性失败分型;§9 三态:
			// 无法确定保留重观察入口)。
			recordItemFailure(&coverage, item.PathKey, failureReasonOf(verr))
			continue
		}
		if verr != nil || observed.Digest != copied {
			// 确定性内容事实:缺席(ErrDestinationMissing)或摘要不符
			// (在场但不是本轮拷贝的字节)——持久副本可证不再是已接纳
			// 内容,结算 FAILED,绝不是无声成功。pin 是本轮实际拷贝的
			// 内容(读窗口)。结算写错误上抛(RowsAffected 两段式,绝不
			// `_ =` 吞掉——naslo-im2w)。
			reason := ReasonDigestMismatch
			if verr != nil {
				reason = failureReasonOf(verr) // DESTINATION_MISSING:缺席是确定性内容事实
			}
			recordItemFailure(&coverage, item.PathKey, reason)
			if err := e.db.Mutate(ctx, func(tx *sql.Tx) error {
				return setItemStateTx(tx, job.UID, item.PathKey, ItemFailed, nowUTC())
			}); err != nil {
				return RunResult{}, err
			}
		}
	}

	// --- 终态(终态与基线头同一事务,不可分裂)-------------------------------
	terminal := RunCompleted
	switch {
	case coverage.Conflicts > 0:
		terminal = RunConflicted
	case coverage.Failures > 0:
		terminal = RunPartial
	}

	// 持久化终态;COMPLETED run 在同一事务里提交新基线头(conflicted/
	// partial 保持旧头——下一轮比较仍握有最后完全可信的基线;只有本轮
	// 成功 item 推进了自己的行)。终态事务整体用 detached ctx(naslo-f6up):
	// 到达这里的 run 已完成全部逐 item 工作,终态与基线头的同一事务(含
	// 事务内的结算集装载)不许被已取消的 pass ctx 打死(§9:到达安全停止
	// 点必须结算——与 canceledExit 的 BLOCKED 结算同一姿势)。
	termCtx := context.WithoutCancel(ctx)
	var headDigest string
	err = e.db.Mutate(termCtx, func(tx *sql.Tx) error {
		if terminal == RunCompleted {
			// 头摘要 run 后的可信基线集(SYNCED 与 KEPT_REMOTE 行):
			// 相同树复现相同头,任何已结算变化产生新头。
			settled, err := listSettledItemsTx(termCtx, tx, job.UID)
			if err != nil {
				return err
			}
			headDigest = newHeadDigest(job.UID, srcID, dstID, job.FilterRevision,
				baselineDigestOf(settled))
			if err := e.history.RecordHeadTx(tx, HeadRecord{
				JobUID: job.UID,
				Head:   headDigest,
				EndpointIncarnations: []EndpointIncarnation{
					{StorageUID: srcID.StorageUID, Incarnation: srcID.Incarnation, IdentityDigest: srcID.IdentityDigest},
					{StorageUID: dstID.StorageUID, Incarnation: dstID.Incarnation, IdentityDigest: dstID.IdentityDigest},
				},
				FilterRevision: job.FilterRevision,
				Validity:       HeadValid,
				RecordedAt:     nowUTC(),
			}); err != nil {
				return err
			}
		}
		return setRunStateTx(tx, runUID, RunVerifying, terminal, func(r *RunRow) {
			r.Coverage = coverage
			r.BaselineHead = headDigest
		})
	})
	if err != nil {
		return RunResult{}, err
	}
	return RunResult{RunUID: runUID, State: terminal, Coverage: coverage,
		BaselineHead: headDigest}, nil
}

// listSettledItemsTx 装载可信基线行(SYNCED + KEPT_REMOTE)——基线头
// 所代表的全集。
func listSettledItemsTx(ctx context.Context, q sqlite.Querier, jobUID string) (map[string]ItemRow, error) {
	all, err := listItemsTx(ctx, q, jobUID)
	if err != nil {
		return nil, err
	}
	out := map[string]ItemRow{}
	for k, row := range all {
		if row.State == ItemSynced || row.State == ItemKeptRemote {
			out[k] = row
		}
	}
	return out, nil
}

// plan 按 §8.2 矩阵对照基线账本计划(返回按 pathKey 排序的确定性 apply
// 顺序;计划器结构性不能产生删除动作)。
func (e *Engine) plan(job JobRow, srcScan, dstScan TreeScan, baseline map[string]ItemRow,
	srcID, dstID EndpointIdentity,
) ([]plannedItem, RunCoverage) {
	srcIndex := map[string]FileEntry{}
	for _, entry := range srcScan.Entries {
		srcIndex[entry.Rel] = entry
	}
	dstIndex := map[string]FileEntry{}
	for _, entry := range dstScan.Entries {
		dstIndex[entry.Rel] = entry
	}

	var plan []plannedItem
	coverage := RunCoverage{
		SourceItems:        len(srcScan.Entries),
		DestItems:          len(dstScan.Entries),
		Complete:           true,
		DeletionsPlanned:   0,
		DeletionsExecuted:  0,
		DeletionBudgetLeft: DeletionBudget,
	}

	for rel, srcEntry := range srcIndex {
		if !filterMatch(job.Source.Filters, rel) {
			continue // 比较范围之外:不产生任何判定
		}
		item := plannedItem{
			Rel:        rel,
			PathKey:    PathKey(job.Source, rel),
			SrcVersion: srcEntry.Version,
			SrcDigest:  srcEntry.Digest,
			SrcSize:    srcEntry.Size,
		}
		dstEntry, inDst := dstIndex[rel]
		base, hasBase := baseline[item.PathKey]
		if inDst {
			item.DestVersion = dstEntry.Version
			item.DestDigest = dstEntry.Digest
			item.DestSize = dstEntry.Size
		}
		item.BaselineExists = hasBase
		if hasBase {
			item.BaseState = base.State
		}

		switch {
		case !inDst:
			// 源存在,目的端可证缺失(完整扫描):原子 no-replace 创建
			// (「仅一侧变化,另一侧仍为基线」的创建形状)。
			item.Action = ActionCreate
		case !hasBase || !baselineTrustworthy(base, srcID, dstID):
			// 首次同名目标 / 基线丢失 / 目的端版本不可证:CONFLICT——
			// 绝不自动覆盖(未核清 ITEM_PREPARED 也不是可信基线)。
			item.Action = ActionConflict
		case base.SourceVersion == srcEntry.Version && base.DestinationVersion == dstEntry.Version:
			// 双方都等于上次可信传输:保持(「双方未变」)。
			item.Action = ActionKeep
		case base.SourceVersion != srcEntry.Version && base.DestinationVersion == dstEntry.Version:
			// 源移动,目的端仍在可信基线:条件替换 UPDATE(「传播变更,
			// 写前重验对侧」——fence 钉基线版本)。
			item.Action = ActionUpdate
			item.ExpectedDestV = base.DestinationVersion
		case base.SourceVersion != srcEntry.Version && base.DestinationVersion != dstEntry.Version &&
			srcEntry.Digest != "" && srcEntry.Digest == dstEntry.Digest:
			// §8.2 行3:「双方变化但内容一致——更新基线,无需重复传输」。
			// 双侧 version token 都离开了可信基线,但完整扫描产出的两侧
			// 内容摘要相等:内容已一致,重复传输是浪费;KEEP+基线刷新到
			// 当前对,下一轮比较把它当任何引擎提交行一样判。任一侧枚举期
			// 产不出摘要("")时内容一致推不出证明 → 落 default CONFLICT
			// fail closed(NX-0425 边界不放松);仅目的端单侧变化(源仍在
			// 基线)也不入本分支——外部目的端写按「保留双方,记录冲突」
			// 处置,是行4 词汇不是行3。
			item.Action = ActionKeep
			item.RefreshBaseline = true
		default:
			// 目的端独立变化(含源未变):CONFLICT;FAIL 绝不反写源
			// (「保留双方,记录冲突,不自动覆盖」)。
			item.Action = ActionConflict
		}
		plan = append(plan, item)
	}

	// 目的端侧遍历:源已没有的对象。
	for rel, dstEntry := range dstIndex {
		if _, inSrc := srcIndex[rel]; inSrc {
			continue
		}
		if !filterMatch(job.Source.Filters, rel) {
			continue // 比较范围之外:不产生任何判定
		}
		pathKey := PathKey(job.Source, rel)
		base, hasBase := baseline[pathKey]
		if !hasBase || !baselineTrustworthy(base, srcID, dstID) {
			// 无可证基线的目的端独有对象:基线丢失 → CONFLICT(§8.2
			// 矩阵末行),绝不是删除候选。
			plan = append(plan, plannedItem{
				Rel: rel, PathKey: pathKey, Action: ActionConflict,
				DestVersion: dstEntry.Version, DestDigest: dstEntry.Digest,
			})
			continue
		}
		// 完整观察下的源缺失;KEEP_REMOTE 保留目的端副本并报告——计划器
		// 不产生 delete(删除传播未启用,deleteBudget=0)。
		kept := plannedItem{
			Rel: rel, PathKey: pathKey, Action: ActionKeptRemote,
			DestVersion: dstEntry.Version, DestDigest: dstEntry.Digest,
			BaselineExists: true, BaseState: base.State,
		}
		if dstEntry.Version != base.DestinationVersion {
			// 「一侧删除,另一侧已修改」:处置仍是 KEEP_REMOTE——源缺失
			// 绝不是删除证据,副本保留——但冲突事实被记录而不是无声
			// keep。
			kept.Conflict = ConflictDeletedVsModified
		}
		plan = append(plan, kept)
	}

	sort.Slice(plan, func(i, j int) bool { return plan[i].PathKey < plan[j].PathKey })
	return plan, coverage
}

// baselineTrustworthy 报告一条基线行在当前端点身份下是否可用(身份漂移
// 使 item 基线先于头判定失效)且是已结算行(在途 ITEM_PREPARED 意图与
// FAILED/CONFLICTED 结局都不是证据——§9:无法确定是否产生效果不自动猜)。
func baselineTrustworthy(base ItemRow, srcID, dstID EndpointIdentity) bool {
	if base.State != ItemSynced && base.State != ItemKeptRemote {
		return false
	}
	return (base.SourceIdentity == "" || base.SourceIdentity == srcID.IdentityDigest) &&
		(base.DestinationIdentity == "" || base.DestinationIdentity == dstID.IdentityDigest)
}

// applyItem 执行一条计划 item(三段式):ITEM_PREPARED 意图 → durable
// transport 写 → 基线提交。冲突记录 sync_conflicts 行且绝不写;KEPT_REMOTE
// 只记账。accepted 报告该 item 的基线本轮已提交(Created/Updated),
// copiedDigest 是 verify 复检的内容 pin(读窗口 digest——实际拷贝的字节);
// 已结算 FAILED/CONFLICT 的 item 保留账本结论,绝不被第二次计数(w205)。
func (e *Engine) applyItem(ctx context.Context, job JobRow, runUID string,
	src, dst EndpointSelector, srcID, dstID EndpointIdentity,
	item plannedItem, coverage *RunCoverage,
) (accepted bool, copiedDigest string, err error) {
	switch item.Action {
	case ActionKeep:
		if item.RefreshBaseline {
			return e.applyKeepEqualBaseline(ctx, job, runUID, src, dst, srcID, dstID, item, coverage)
		}
		coverage.Kept++
		return false, "", nil

	case ActionKeptRemote:
		coverage.KeptRemote++
		if item.Conflict != "" {
			// 保留处置 + 记录冲突事实(「一侧删除,另一侧已修改」)。
			coverage.Conflicts++
			return false, "", e.recordConflict(ctx, job, runUID, item, item.Conflict, ItemKeptRemote)
		}
		if item.BaselineExists {
			// legacy 计划器的 KEPT_REMOTE 恒有基线行;镜像计划器的保留项
			// 可能无行(首次运行/外部新增)——无行的保留项不触碰账本(保持
			// 行缺席的原样),有行时 setItemStateTx 两段式拒绝 0 行(naslo-w389)。
			return false, "", e.db.Mutate(ctx, func(tx *sql.Tx) error {
				return setItemStateTx(tx, job.UID, item.PathKey, ItemKeptRemote, nowUTC())
			})
		}
		return false, "", nil

	case ActionDelete:
		// 镜像删除(naslo-dpt.6)与双向行5 删除(naslo-rd6.2;只有 mandate
		// 声明且已授权的轮次能到达——计划器与 armed 断言双面守卫)。逐项
		// 冻结重验在 applyDeleteItem 内;跳过返回 accepted=false,verify
		// 阶段不复检。方向感知:双向删除作用于幸存副本所在侧
		// (item.WriteSide),重现探针读对侧;legacy/镜像恒删目的端。
		probe, target := src, dst
		if item.WriteSide == SideSource {
			probe, target = dst, src
		}
		executed, err := e.applyDeleteItem(ctx, job, runUID, probe, target, item, coverage)
		return executed, "", err

	case ActionConflict:
		coverage.Conflicts++
		// 双向计划器预置分类词(行4 BOTH_CHANGED_INDEPENDENTLY);legacy
		// 形状按账本事实推导(无行/在途/目的端独立变化)。
		reason := item.Conflict
		if reason == "" {
			reason = conflictReason(item)
		}
		return false, "", e.recordConflict(ctx, job, runUID, item, reason, ItemConflict)
	}

	// CREATE / UPDATE:准备 → 写 → 提交(三段式)。
	// 写面配额闸(naslo-hyrb):受理腿判定先于意图行(ITEM_PREPARED)与
	// durable 写——拒绝不留在途意图(在途意图会被下一轮 fail-closed 成
	// CONFLICT,配额拒绝是确定性失败,不该升级成冲突),也先于读窗口。
	// 声明量 = 扫描钉扎的复制源尺寸(写目标侧按源尺寸判增长);方向感知:
	// 双向反向传播(WriteSide=SideSource)写源端,复制源是目的端。拒绝按
	// 逐 item 确定性失败入账(reason = typed 码)——与 SOURCE_UNSTABLE 同
	// 面:run 继续,终态 PARTIAL,自愈只来自限额或用量变化。无基线行的
	// 首轮 CREATE 拒绝不触碰账本(KEPT_REMOTE 无行同款;有行结算 FAILED)。
	writeTarget, requestedBytes := dst, item.SrcSize
	if item.WriteSide == SideSource {
		writeTarget, requestedBytes = src, item.DestSize
	}
	if err := quotaEvaluate(ctx, writeTarget, item.Rel, requestedBytes); err != nil {
		recordItemFailure(coverage, item.PathKey, failureReasonOf(err))
		if !item.BaselineExists {
			return false, "", nil
		}
		if errs.Is(err, errs.CodeObservationStale) {
			// OBSERVATION_STALE 是「证据失效」,不是对行的判决(naslo-
			// 0qsbp,im2w 同款分类:读不到证据 ≠ 证据不存在):闸先于
			// 意图行与 durable 写拒绝,世界零变化,旧基线仍真——行保持
			// 原状态,仅 run 级 PARTIAL 计数,下一轮带新鲜证据重判。对照:
			// 确定性超限(STORAGE_QUOTA_EXCEEDED)仍按逐 item 确定性失败
			// 结算 FAILED(TestApplyQuotaRefusedUpdateSettlesExistingRow 钉)。
			return false, "", nil
		}
		return false, "", e.db.Mutate(ctx, func(tx *sql.Tx) error {
			return setItemStateTx(tx, job.UID, item.PathKey, ItemFailed, nowUTC())
		})
	}
	if item.WriteSide == SideSource {
		// 双向反向传播(naslo-rd6.2:行2 反向与单侧在场的反向 CREATE):
		// 复制源是目的端,写面是源端;三段式与围栏语义见 twoway.go。
		return e.applyTwoWayReverse(ctx, job, runUID, src, dst, srcID, dstID, item, coverage)
	}
	// 复制源读窗口先行(naslo-0qsbp):读失败发生在一切账本与端点效果
	// 之前——世界零变化,旧基线仍真。任何 Read 失败(拨号/看门狗击杀的
	// DEPENDENCY_BLOCKED 纯瞬态、以及任何 transport typed 词)都不是对行
	// 的内容证据(im2w 同款分类:读不到证据 ≠ 证据不存在)——行保持
	// 原状态,仅计 run 级失败(终态 PARTIAL),下一轮从新鲜扫描重新
	// 观察。意图行因此后置到读窗口成功之后:它把行版本列推进到「将要
	// 传输」的形状,一次纯读失败不得留下在途意图(ITEM_PREPARED 会被
	// 下一轮 fail-closed 成 CONFLICT——一次瞬态拨号故障变成假冲突)。
	window, err := e.transport.Read(ctx, src, item.Rel)
	if err != nil {
		recordItemFailure(coverage, item.PathKey, failureReasonOf(err))
		return false, "", nil
	}
	// abandon 协议(NX-0471):从这里起本 pass 拥有窗口。下面每条退出
	// 路径——SOURCE_UNSTABLE 拒绝(未消费的窗口)、被拒/输竞的写(fail
	// closed 面从不触碰字节)、digest 不符、提交——都经这个确定性
	// abandon 离开。整窗耗尽的窗口已在 EOF 自关闭;abandon 幂等,消费与
	// 放弃的窗口共享同一条退出纪律,没有一个被留给进程退出不会跑的
	// finalizer。
	defer abandonWindow(window)

	// 第一段:意图行先行——「写成功但基线没记上」的崩溃窗口由此无害化
	// (naslo-0qsbp:意图行在读窗口成功之后落账——它声明的是即将发生的
	// durable 写并把行版本列推进到「将要传输」的形状,只应在真正持有
	// 稳定窗口时写;读失败的世界零变化,不产生在途意图)。
	if err := e.db.Mutate(ctx, func(tx *sql.Tx) error {
		return upsertItemPreparedTx(tx, job.UID, item.PathKey, e.newID("syncact-"),
			srcID.IdentityDigest, item.SrcVersion, dstID.IdentityDigest,
			item.SrcDigest, nowUTC())
	}); err != nil {
		return false, "", err
	}
	// 稳定窗口重验只比较扫描实际产出的 pin。枚举期产不出内容摘要的
	// transport 按契约留空 SrcDigest("" = 只能经 Read/Verify 证明)——
	// 在这里强求会让每个 CREATE/UPDATE 在真实数据面上失败。身份 pin 加
	// Read 自身的稳定性证明承担扫描→复制连续性;扫描钉了 digest 时内容
	// 级连续性同样成立。已登记边界(NX-0425):无枚举摘要时,同 version
	// token 的原地内容改写对本比较不可见——version token 是对象身份,
	// 不是内容。
	if (item.SrcDigest != "" && window.Digest != item.SrcDigest) ||
		(window.Version != "" && item.SrcVersion != "" && window.Version != item.SrcVersion) {
		// 源在扫描与复制之间移动(SOURCE_UNSTABLE):本 item 本轮失败;
		// 下一轮重新计划(重试安全:确定性失败不盲重试,瞬态由下一轮
		// 重新观察)。
		recordItemFailure(coverage, item.PathKey, string(CodeSourceUnstable))
		return false, "", e.db.Mutate(ctx, func(tx *sql.Tx) error {
			return setItemStateTx(tx, job.UID, item.PathKey, ItemFailed, nowUTC())
		})
	}

	// 第二段:durable 写(no-replace / 条件替换带 expectedVersion fence)。
	var write DestWriteResult
	switch item.Action {
	case ActionCreate:
		write, err = e.transport.WriteNoReplace(ctx, dst, item.Rel, window)
		if errors.Is(err, ErrDestinationOccupied) {
			// 目的地在扫描与写之间出现:绝不替换(§8.2:源或目标在传输
			// 期间变化则保留双方并报告冲突)。
			return false, "", e.settleRacedItem(ctx, job, runUID, item, coverage)
		}
	case ActionUpdate:
		write, err = e.transport.WriteConditionalReplace(ctx, dst, item.Rel, item.ExpectedDestV, window)
		if errors.Is(err, ErrDestinationChanged) {
			// 围栏输给并发目的端写:绝不覆盖(同一 §8.2 行)。
			return false, "", e.settleRacedItem(ctx, job, runUID, item, coverage)
		}
	default:
		return false, "", errInternal("unexpected planned action " + item.Action)
	}
	if err != nil {
		recordItemFailure(coverage, item.PathKey, failureReasonOf(err))
		return false, "", e.db.Mutate(ctx, func(tx *sql.Tx) error {
			return setItemStateTx(tx, job.UID, item.PathKey, ItemFailed, nowUTC())
		})
	}
	// 持久写必须产出钉扎窗口的字节:transport 为发布对象报告的 digest 与
	// 实际拷贝的内容(读窗口)比对。扫描钉了 digest 时窗口相等已在上面
	// 证明,这一步是同一检查;产不出时它是「逐字节复制确实发生」的唯一
	// 内容级证明。
	if write.Digest != window.Digest {
		// 在这里、且只在这里结算——verify 只复检接纳项(w205),现在
		// 记账使账本与报告同时精确。
		recordItemFailure(coverage, item.PathKey, ReasonDigestMismatch)
		return false, "", e.db.Mutate(ctx, func(tx *sql.Tx) error {
			return setItemStateTx(tx, job.UID, item.PathKey, ItemFailed, nowUTC())
		})
	}

	// 第三段:目的端 durable → 基线提交(记录实际目的 version + 传输
	// digest)。目的端已持久但基线写失败:item 停留 ITEM_PREPARED——
	// 不可信账本,下一轮 fail-closed CONFLICT 交显式决议,绝不自动重写。
	if err := e.db.Mutate(ctx, func(tx *sql.Tx) error {
		return commitItemTx(tx, job.UID, item.PathKey, write.Version, write.Digest, runUID, nowUTC())
	}); err != nil {
		return false, "", err
	}
	if item.Action == ActionCreate {
		coverage.Created++
	} else {
		coverage.Updated++
	}
	return true, window.Digest, nil
}

// applyKeepEqualBaseline 结算 §8.2 行3 的 KEEP(双方变化但内容一致——
// 更新基线,无需重复传输)。基线只记证据不记呈现(resolve.go
// applyKeepRemote 的 Rebaseline 先例):提交前双侧 Verify 重验扫描钉扎,
// 任一侧离开扫描事实就不把陈旧相等写成可信基线——源漂移是本 item 的
// 诚实失败(下一轮重新计划),目的端漂移是冲突事实(绝不覆盖,绝不
// 反写源);双侧都仍在扫描事实上,才把当前对刷新为 SYNCED。无端点写、
// 无读窗口(Verify 是观察面),accepted 恒 false——verify 只复检写 item。
func (e *Engine) applyKeepEqualBaseline(ctx context.Context, job JobRow, runUID string,
	src, dst EndpointSelector, srcID, dstID EndpointIdentity,
	item plannedItem, coverage *RunCoverage,
) (bool, string, error) {
	srcObs, err := e.transport.Verify(ctx, src, item.Rel)
	switch {
	case err != nil:
		recordItemFailure(coverage, item.PathKey, failureReasonOf(err))
		return false, "", e.db.Mutate(ctx, func(tx *sql.Tx) error {
			return setItemStateTx(tx, job.UID, item.PathKey, ItemFailed, nowUTC())
		})
	case srcObs.Version != item.SrcVersion ||
		(item.SrcDigest != "" && srcObs.Digest != item.SrcDigest):
		// 扫描与结算之间源端移动:本 item 本轮失败;下一轮重新计划
		// (SOURCE_UNSTABLE 族,重试安全:瞬态由下一轮重新观察)。
		recordItemFailure(coverage, item.PathKey, string(CodeSourceUnstable))
		return false, "", e.db.Mutate(ctx, func(tx *sql.Tx) error {
			return setItemStateTx(tx, job.UID, item.PathKey, ItemFailed, nowUTC())
		})
	}
	dstObs, err := e.transport.Verify(ctx, dst, item.Rel)
	switch {
	case err != nil && errors.Is(err, ErrDestinationMissing):
		// 目的端在扫描与结算之间消失:并发目的端变化,绝不把陈旧相等
		// 写成基线(§8.2:源或目标变化则保留双方并报告冲突)。
		return false, "", e.settleRacedItem(ctx, job, runUID, item, coverage)
	case err != nil:
		recordItemFailure(coverage, item.PathKey, failureReasonOf(err))
		return false, "", e.db.Mutate(ctx, func(tx *sql.Tx) error {
			return setItemStateTx(tx, job.UID, item.PathKey, ItemFailed, nowUTC())
		})
	case dstObs.Version != item.DestVersion ||
		(item.DestDigest != "" && dstObs.Digest != item.DestDigest):
		return false, "", e.settleRacedItem(ctx, job, runUID, item, coverage)
	}
	if err := e.db.Mutate(ctx, func(tx *sql.Tx) error {
		return refreshKeptEqualItemTx(tx, ItemRow{
			JobUID: job.UID, PathKey: item.PathKey,
			SourceIdentity:      srcID.IdentityDigest,
			SourceVersion:       item.SrcVersion,
			DestinationIdentity: dstID.IdentityDigest,
			DestinationVersion:  item.DestVersion,
			LastTransferredHash: item.SrcDigest,
		}, runUID, nowUTC())
	}); err != nil {
		return false, "", err
	}
	coverage.Kept++
	return false, "", nil
}

// settleRacedItem 结算一次传输期竞态(§8.2:源或目标在传输期间变化则保留
// 双方并报告冲突;两个围栏都拒绝过,什么都没写,目的端竞态版本原地保留,
// 源绝不反写)。呈现面按 Profile 分形(naslo-dpt.6 互补判定):legacy
// Profile 报告为冲突事实(sync_conflicts OPEN 行 + ItemConflict,进显式
// 决议面);镜像模式无冲突面——同一事实落 coverage 失败投影
// (DESTINATION_RACED)+ item FAILED,下一轮从新鲜扫描重新判定。
func (e *Engine) settleRacedItem(ctx context.Context, job JobRow, runUID string,
	item plannedItem, coverage *RunCoverage,
) error {
	if job.Mode == "" {
		coverage.Conflicts++
		return e.recordConflict(ctx, job, runUID, item, ConflictDestRaced, ItemConflict)
	}
	recordItemFailure(coverage, item.PathKey, ConflictDestRaced)
	return e.db.Mutate(ctx, func(tx *sql.Tx) error {
		return setItemStateTx(tx, job.UID, item.PathKey, ItemFailed, nowUTC())
	})
}

// recordConflict 记录一条未决冲突(FAIL 策略:item 不写;源绝不反写)。
// ledgerState 是冲突旁边 item 的记账结局:普通拒判为 ItemConflict;
// DELETED_VS_MODIFIED 为 ItemKeptRemote(保留副本即处置,冲突行是事实)。
func (e *Engine) recordConflict(ctx context.Context, job JobRow, runUID string,
	item plannedItem, reason, ledgerState string,
) error {
	return e.db.Mutate(ctx, func(tx *sql.Tx) error {
		queries := opdb.New(tx)
		openRows, err := queries.ListOpenSyncConflictsForPath(ctx, opdb.ListOpenSyncConflictsForPathParams{
			JobUid: job.UID, PathKey: item.PathKey, State: conflictStateOpen,
		})
		if err != nil {
			return err
		}
		var unchangedUID string
		for _, row := range openRows {
			unchanged, err := conflictObservationMatches(row, item)
			if err != nil {
				return err
			}
			if unchanged {
				unchangedUID = row.Uid
				break
			}
		}
		stamp := nowUTC()
		if unchangedUID != "" {
			// Repeated scans of the same source/destination observation are one
			// unresolved fact. Keep its original run and creation time. Only
			// collapse rows that describe this exact observation; sibling rows
			// for other observations remain OPEN instead of being attached to a
			// potentially stale anchor.
			if len(openRows) > 1 {
				if err := supersedeMatchingConflictsTx(tx, openRows, item, unchangedUID, stamp); err != nil {
					return err
				}
			}
			if item.BaselineExists {
				return setItemStateTx(tx, job.UID, item.PathKey, ledgerState, stamp)
			}
			return nil
		}

		detail := map[string]string{
			"policy":             job.ConflictPolicy,
			"reason":             reason,
			"sourceVersion":      item.SrcVersion,
			"destinationVersion": item.DestVersion,
		}
		if ledgerState == ItemKeptRemote {
			detail["disposition"] = "KEEP_REMOTE"
		}
		uid := "cfl-" + e.newID("synccfl-")
		if err := insertConflictTx(tx, ConflictRow{
			UID: uid, JobUID: job.UID, RunUID: runUID,
			PathKey:      item.PathKey,
			SourceDigest: item.SrcDigest, DestDigest: item.DestDigest,
			Detail: detail,
			State:  conflictStateOpen, CreatedAt: stamp,
		}); err != nil {
			return err
		}
		if len(openRows) > 0 {
			// The observed pair moved since earlier open reports. Retain those
			// rows as audit history but point them at the current conflict.
			if err := supersedeOpenConflictsTx(tx, job.UID, item.PathKey, uid, stamp); err != nil {
				return err
			}
		}
		if item.BaselineExists {
			return setItemStateTx(tx, job.UID, item.PathKey, ledgerState, stamp)
		}
		return nil
	})
}

func conflictObservationMatches(row opdb.ListOpenSyncConflictsForPathRow, item plannedItem) (bool, error) {
	var detail map[string]string
	if err := json.Unmarshal([]byte(row.DetailJson), &detail); err != nil {
		return false, errs.E(errs.CodeDependencyBlocked,
			"sync: existing open conflict detail cannot be observed", "conflictUid", row.Uid)
	}
	return row.SourceDigest == item.SrcDigest && row.DestinationDigest == item.DestDigest &&
		detail["sourceVersion"] == item.SrcVersion && detail["destinationVersion"] == item.DestVersion, nil
}

// emptyCoverage 是观察阶段取消结算携带的覆盖形状(与 blockRun/
// blockObservationRun 的结算写同形:只带删除预算复位)。
func emptyCoverage() RunCoverage {
	return RunCoverage{DeletionBudgetLeft: DeletionBudget}
}

// canceledExit 是协作取消检查点的结算退出(naslo-f6up):apply/verify 的
// item 检查点、批界与批间让路窗检测到 pass ctx 死亡时,引擎已到安全停止
// 点(§9:到达安全停止点才结算)——先用 detached ctx(blockRun 同款姿势)
// 把 run 行 CAS 落 BLOCKED 并携带恢复原因,再返回 ctx 错误。取消是本进程
// 观察到的协作事实,不是进程崩溃:把终态写留给已取消 ctx 必然失败,run
// 行滞留非终态,单 run 卫兵与 Rebaseline 前核清会把它锁到 30 分钟崩溃
// 租约超时。结算写自身失败时上抛结算错误(两段式:绝不把「结算失败」
// 吞回 ctx 错误)。
func (e *Engine) canceledExit(runUID, fromState string, coverage RunCoverage, ctxErr error) (RunResult, error) {
	if err := e.db.Mutate(context.Background(), func(tx *sql.Tx) error {
		return setRunStateTx(tx, runUID, fromState, RunBlocked, func(r *RunRow) {
			r.Coverage = coverage
			r.Coverage.RecoveryCause = RecoveryCauseCanceled
		})
	}); err != nil {
		return RunResult{}, err
	}
	return RunResult{}, ctxErr
}

// blockRun 把 run 移入 BLOCKED 并携带 §8.2 原因词(原因即决定:PARTIAL_SCAN
// 不是基础设施故障)。BLOCKED run 不报告删除。
func (e *Engine) blockRun(runUID, reason string) (RunResult, error) {
	if err := e.db.Mutate(context.Background(), func(tx *sql.Tx) error {
		return setRunStateTx(tx, runUID, RunScanning, RunBlocked, func(r *RunRow) {
			r.Coverage.DeletionBudgetLeft = DeletionBudget
		})
	}); err != nil {
		return RunResult{}, err
	}
	return RunResult{RunUID: runUID, State: RunBlocked, BlockedReason: reason}, nil
}

// blockObservationRun 是身份探测失联的 BLOCKED 面:run 在 IDLE→SCANNING
// 观察迁移之前失败,状态机的 BLOCKED 从 IDLE 可达——失联当场判定,run
// 不进入枚举(NX-0380:外部依赖的可达性探测要在状态机推进之前;失联是
// 输入,不是状态机错误)。
func (e *Engine) blockObservationRun(runUID, reason string) (RunResult, error) {
	if err := e.db.Mutate(context.Background(), func(tx *sql.Tx) error {
		return setRunStateTx(tx, runUID, RunIdle, RunBlocked, func(r *RunRow) {
			r.Coverage.DeletionBudgetLeft = DeletionBudget
		})
	}); err != nil {
		return RunResult{}, err
	}
	return RunResult{RunUID: runUID, State: RunBlocked, BlockedReason: reason}, nil
}

// conflictReason 为 sync_conflicts 的 detail 分类冲突(§8.2 矩阵逐项)。
func conflictReason(item plannedItem) string {
	switch {
	case !item.BaselineExists:
		return ConflictHistoryMissing
	case item.BaseState == ItemPrepared:
		return ConflictPreparedUnresolved
	default:
		return ConflictDestChanged
	}
}

// baselineDigestOf 按 pathKey 顺序链结逐 item 基线行——相同基线哈希相同,
// 头标识精确的可信集合。
func baselineDigestOf(baseline map[string]ItemRow) string {
	keys := make([]string, 0, len(baseline))
	for k := range baseline {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	h := sha256.New()
	for _, k := range keys {
		row := baseline[k]
		fmt.Fprintf(h, "%s\x1f%s\x1f%s\x1f%s\x1f%s\n", k, row.SourceVersion,
			row.DestinationVersion, row.LastTransferredHash, row.LastSuccessRun)
	}
	return hex.EncodeToString(h.Sum(nil))
}

// sleepContext 等待 d;pass context 在等待中死亡时以 ctx 错误提前返回
// ——与其他 mid-apply 基础设施故障同面(NX-0501 恢复路径原样适用)。
func sleepContext(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return nil
	}
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}
