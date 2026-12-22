package protection

// service.go — Backup Task 的运行服务(naslo-lrj.2):受理(手动运行/
// GC 提交)、注册进 operation runner 的两个 Handler(备份运行、保留
// 清理)、以及自调度循环(日程到期准入,无 manager 手动泵)。
//
// 运行的生命周期归 Operation 框架(architecture.md §9:状态/进度/取消/
// 结果统一在 operations 表;本域只拥有执行与证据):
//
//   - KindBackupRun RecoveryResume:handler 从自己的持久证据(账本 +
//     引擎读回)恢复——重启后 runner 清点把 running 行重排,claim 后
//     handler 走 adopt/resume 决策树(N-0568):
//
//     	账本已有锚定点            → 运行早已完成,零重做,落成功;
//     	账本无行 + tag 读回唯一   → 引擎侧产物在 → adopt,零重做,
//     	                            只补控制面接纳(清单重推导+锚定);
//     	账本无行 + tag 读回缺席   → 同一确定性 runKey/tag → resume 重捕;
//     	tag 读回歧义/读回失败     → typed 拒绝,运行失败,不猜不挑。
//
//   - KindBackupGC RecoveryResume:决策集冻结在 params(ids + digest),
//     handler 执行前重验(params digest 自检 + 按当前账本重推导决策集对照
//     冻结 digest,漂移即拒;缺席子集直接证实),forget 恰好冻结集,
//     事后重列落账;StillPresent 绝不记已删除(§8.1)。引擎带
//     Pruner+RepoHealthChecker 能力时,forget 与账本结算之间跑 pack
//     回收阶段(naslo-8dct.21,prune.go:check-first prune,窗口选择保
//     账本零改动不变量与 Settle 收敛)。
//
//   - 引擎结局不可证明(ErrUncertain)→ handler 把运行封存 interrupted
//     (§9 第四行:结果不明保留占用,等重观察,永不盲重试);重观察的
//     收敛即决策树本身(Settle 重跑后 adopt 读回裁决)。
//
// 调度数学(operations.md §5 / audit sync.md"唯一 slot/补 1 次"):
// 自调度循环持界轮询(≤60s)盯到期 slot——最近一个到期 slot 未消费才
// 准入;准入 = runner.Submit(幂等键 = runKey,幂等重放先于占用围栏,
// 冲突域同任务串行),然后单调 CAS 消费窗口;循环绝不 success-ack。
// 手动任务({} 日程)永不自排,只由 SubmitRun 触发。

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"path/filepath"
	"sync"
	"time"

	"naslo/internal/errs"
	"naslo/internal/jsonx"
	"naslo/internal/operation"
	"naslo/internal/sqlite"
)

// Operation kinds (the runner registry keys) and the per-task conflict
// domain. Run and GC share the domain: one task runs at most one
// non-terminal operation at a time (单活动围栏,含 interrupted 保留占用).
const (
	KindBackupRun = "protection.backup.run"
	KindBackupGC  = "protection.backup.gc"
)

// BoundedRequeueWindow is the scheduler's requeue ceiling: after consuming
// a window the loop re-checks within this bound — 绝不 success-ack
// (operations.md §5). A configured poll above the bound is normalized down.
const BoundedRequeueWindow = 60 * time.Second

// DefaultPollInterval is the production bounded poll (≤ BoundedRequeueWindow).
const DefaultPollInterval = 30 * time.Second

// BackupDomain is the conflict domain of one backup task (hierarchical
// ancestor matching keeps every operation on one task mutually exclusive).
func BackupDomain(taskUID string) string { return "protection.backup." + taskUID }

// ReasonEngineRepoMismatch 是运行准入门的机器可读拒绝词(naslo-mjeb):
// 接线引擎服务的部署仓库与任务声明 Target 不一致——经本引擎运行会把
// 快照写进部署仓库而不是声明仓库。导入任务(外部发现把用户脚本仓库
// 路径写进 Target)保持可登记,但诚实不可运行。
const ReasonEngineRepoMismatch = "ENGINE_REPO_MISMATCH"

// gateTaskEngineRepo is the run admission's repository reconciliation
// (naslo-mjeb 裁决:部署级单仓库,引擎位置为事实源): a task whose
// declared Target disagrees with the engine's disclosed location would
// silently land every capture in the WRONG repository — a typed refusal at
// admission (manual and scheduled faces share admitRun) and again at the
// execution face (handleRun; the boot re-queue bypasses admission). 空串 =
// the engine does not disclose its location: there is no reconciliation
// fact to disagree with, the run face proceeds (the restore isolation gate
// carries its own fail-closed discipline for the undisclosed world; the
// production engine always discloses).
func (s *Service) gateTaskEngineRepo(task BackupTask) error {
	loc := s.engine.RepositoryLocation()
	if loc == "" {
		return nil
	}
	if task.Target != loc {
		return errs.E(errs.CodeDependencyBlocked,
			"the wired engine serves deployment repository "+loc+" while the task declares "+task.Target+
				"; running through this engine would land the snapshot in the wrong repository (导入任务保持登记、诚实不可运行)",
			"reason", ReasonEngineRepoMismatch, "engineRepository", loc, "declaredTarget", task.Target)
	}
	return nil
}

// runParams is the KindBackupRun params: the deterministic identity of one
// capture run. Tag is derived (PointUIDFor/TagFor) and re-checked on
// execute — params never carry a hand-picked engine name.
type runParams struct {
	TaskUID string `json:"taskUid"`
	RunKey  string `json:"runKey"`
	Slot    string `json:"slot,omitempty"`
	Tag     string `json:"tag"`
}

// runResult is the KindBackupRun result JSON (business facts live here,
// never rewritten into the state history).
type runResult struct {
	PointUID        string `json:"pointUid"`
	SnapshotID      string `json:"snapshotId"`
	ManifestDigest  string `json:"manifestDigest"`
	Adopted         bool   `json:"adopted,omitempty"`
	AlreadyAccepted bool   `json:"alreadyAccepted,omitempty"`
	SourceErrors    bool   `json:"sourceErrors,omitempty"`
	SourceErrorNote string `json:"sourceErrorNote,omitempty"`
	// Consistency 是本次捕获的一致性属性(naslo-dpt.8,§8.1):与恢复点
	// receipt 的 consistency 块同形同值;leg-one(账本已有锚定点)早退
	// 时不重写——账本行自身的 receipt 是既有记录。
	Consistency *CaptureConsistency `json:"consistency,omitempty"`
	// App 是官方应用组成的摘要(naslo-bshq;完整组成在账本行 receipt 的
	// app 块)。
	App *runAppResult `json:"app,omitempty"`
}

// runAppResult 是运行结果里的应用组成摘要(身份 + 版本匹配事实)。
type runAppResult struct {
	Kind            string `json:"kind"`
	ArtifactVersion string `json:"artifactVersion"`
}

// gcParams is the KindBackupGC params: the FROZEN decided set (决策时
// digest 锚定删除集,§3). The handler re-verifies before executing.
type gcParams struct {
	TaskUID   string   `json:"taskUid"`
	IDs       []string `json:"ids"`
	SetDigest string   `json:"setDigest"`
}

// gcResult is the KindBackupGC result JSON.
type gcResult struct {
	Removed      []string `json:"removed,omitempty"`
	ProvenAbsent []string `json:"provenAbsent,omitempty"`
	StillPresent []string `json:"stillPresent,omitempty"`
	// Orphans 是本趟决策集里的未锚定快照(naslo-qyrd6):它们的快照 id
	// 已并入 Removed/ProvenAbsent(与账本候选同一条「删了什么」证据),
	// 这里带出「这些 id 来自登记面而不是账本」的归属事实,供运维/读面
	// 区分清理来源。
	Orphans []string `json:"orphans,omitempty"`
	// Prune is the post-forget pack-reclaim stage's block (naslo-8dct.21):
	// present only when the forget leg removed something, nothing was left
	// still-present, AND the engine carries the Pruner+RepoHealthChecker
	// capability (能力组合门;缺席 = forget-only,块不出现)。
	Prune *gcPruneResult `json:"prune,omitempty"`
}

// Service is the backup task service. All methods are safe for concurrent
// use; the scheduler loop is exclusive (Start/Stop).
type Service struct {
	db     *sqlite.DB
	engine Engine
	cfg    Config

	// snapshotEngine 是 Snapshot 产品面的可选引擎端口(naslo-dpt.1):
	// nil = 本装配没有任何快照后端,能力面如实全员禁用(诚实降级,
	// snapshot.go 文件头)。经 EnableSnapshots 在 RegisterKinds 之前接入。
	snapshotEngine SnapshotEngine

	// viewResolver 是备份一致性读视图的解析端口(naslo-dpt.8,§8.1
	// 「可用时先取快照获取稳定读取视图」):source→空间、空间→视图宿主
	// 路径的存储绑定知识属装配层,captureview.go 文件头。nil = 视图面
	// 显式关闭,全部运行走活路径腿(一致性属性如实记原因词)。经
	// EnableCaptureViews 在 RegisterKinds 之前接入。
	viewResolver CaptureViewResolver

	// appSource 是官方应用编排的端口(naslo-bshq,§8.1 官方应用句 +
	// immich.md §6.14):应用源任务的绑定解析(集成元数据/密封凭据引用/
	// 原始数据源)与停写/导出事实。nil = 本装配未接入应用编排面,应用
	// 任务运行 typed 拒绝(APP_SOURCE_NOT_WIRED 逐字;受理词法不受影响)。
	// 经 EnableAppSources 在 RegisterKinds 之前接入(appsource.go)。
	appSource AppSource

	// 外部仓库登记面端口(naslo-dpt.4):引擎开口、密封引用端口与登记簿。
	// 三者缺一不可(EnableExternalRepos 一次性整体接线,nil 是接线 bug);
	// 未接线装配的全部动词 typed EXTERNAL_UNSUPPORTED(诚实降级)。
	externalEngine  ExternalRepoEngine
	externalSecrets SecretSealer
	externalStore   ExternalRepoStore
	externalWired   bool

	// 外部备份发现面端口(naslo-dpt.9):发现通道集合。nil/空 = 装配未
	// 接线,发现/导入动词 typed EXTERNAL_UNSUPPORTED(诚实降级)。经
	// EnableExternalDiscovery 在 RegisterKinds 之前接入(external_discovery.go)。
	discoverySources []DiscoverySource
	discoveryWired   bool

	// restoreRoots 是恢复执行面的 Storage root 解析端口(naslo-o6gl):
	// rootId → 绑定宿主路径,执行面据此**重开并钉住** Storage root。nil =
	// 未接线,恢复执行 typed 拒绝(RESTORE_ROOTS_NOT_WIRED,fail-closed)。
	// 经 EnableRestoreRoots 在 RegisterKinds 之前接入(restore_placement.go)。
	restoreRoots RestoreRootResolver

	// drillScratch 是 RESTORE_DRILL 整树抽取的 scratch 根(naslo-ty9o,
	// verify.go):装配注入的数据面路径,抽取树绝不落 /tmp——SIGKILL 的
	// 遗留由 boot 清点按前缀+属主回收(SweepDrillScratch)。空 = 未接线,
	// drill typed 拒绝(DRILL_SCRATCH_NOT_WIRED,fail-closed:回落 /tmp 是
	// 被修掉的无界泄漏)。经 EnableDrillScratch 在 RegisterKinds 之前接入。
	drillScratch string

	mu      sync.Mutex
	runner  *operation.Runner
	cancel  context.CancelFunc
	done    chan struct{}
	started bool

	// clock 是调度循环的等待钟缝(naslo-oz49;operation runner 的
	// loopClock 同形先例,runner.go「the injectable-clock anchor」):
	// 循环的每次 idle 等待都经 clock.newTimer 构造,绝不裸 time.After。
	// 生产恒 defaultLoopClock(NewService 注入,零行为差);同包测试在
	// Start 前替换成虚拟钟,负向断言按已知轮数钉,不依赖 sleep 与
	// poll 的墙钟比例。
	clock loopClock
}

// loopTimer/loopClock/defaultLoopClock/realLoopTimer 是调度循环的唯一
// 等待面(internal/operation/runner.go 的同形局部副本;该缝在 runner
// 包未导出,域内自持一份,形状与先例逐字对齐)。
type loopTimer interface {
	C() <-chan time.Time
	Stop()
}

type loopClock interface {
	newTimer(d time.Duration) loopTimer
}

type defaultLoopClock struct{}

func (defaultLoopClock) newTimer(d time.Duration) loopTimer {
	return &realLoopTimer{t: time.NewTimer(d)}
}

type realLoopTimer struct {
	t *time.Timer
}

func (t *realLoopTimer) C() <-chan time.Time { return t.t.C }
func (t *realLoopTimer) Stop()               { t.t.Stop() }

// Config configures a Service.
type Config struct {
	// PollInterval is the scheduler's bounded poll; 0 or negative →
	// DefaultPollInterval, values above BoundedRequeueWindow are
	// normalized DOWN to the bound (有界 requeue 是上限纪律,不是建议).
	PollInterval time.Duration
}

// NewService builds the service over the control database and the engine
// port. The engine is required (fail-closed: no engine, no service —
// 装配在引擎缺席时拒绝构造,而不是运行时才发现).
func NewService(db *sqlite.DB, engine Engine, cfg Config) (*Service, error) {
	if db == nil {
		return nil, errs.E(errs.CodeInternal, "protection: control database is required")
	}
	if engine == nil {
		return nil, errs.E(errs.CodeInternal, "protection: backup engine is required (装配注入,无 fail-open 默认)")
	}
	poll := cfg.PollInterval
	if poll <= 0 {
		poll = DefaultPollInterval
	} else if poll > BoundedRequeueWindow {
		poll = BoundedRequeueWindow
	}
	return &Service{
		db:     db,
		engine: engine,
		cfg:    Config{PollInterval: poll},
		clock:  defaultLoopClock{},
	}, nil
}

// RegisterKinds registers the backup kinds on the operation runner
// with RecoveryResume (handlers resume from their own persisted evidence —
// the §9 row "可以证明未派发或安全续做 → 按声明的恢复能力继续原工作").
// naslo-lrj.3 adds the restore/verify kinds (restore_service.go/verify.go):
// restore is RecoveryResume (per-item publish ledger by planKey), verify is
// RecoveryRerun (world-read-only; params re-run is the declared recovery).
func (s *Service) RegisterKinds(r *operation.Runner) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.runner != nil {
		if s.runner == r {
			return nil // idempotent re-registration of the same runner
		}
		return errs.E(errs.CodeInternal, "protection: service is already registered on another runner")
	}
	r.Register(KindBackupRun, operation.RecoveryResume, s.handleRun)
	r.Register(KindBackupGC, operation.RecoveryResume, s.handleGC)
	// GC 显式重提交(naslo-scbx.1)同姿势 RecoveryResume:handler 从冻结
	// params + 现场重读自证(账本决策集重推导 + link 重验),中断续跑按
	// 同一决策树收敛,绝不放宽确认过的范围。
	r.Register(KindBackupGCResubmit, operation.RecoveryResume, s.handleGCResubmit)
	// retention 关闭形态的受控孤儿回收入口(naslo-vmbh1):RecoveryResume
	// 同姿势——handler 从冻结 params + 现场重读自证(账本权威重推导 +
	// 引擎重列),中断续跑按同一决策树收敛,绝不放宽确认过的范围。
	r.Register(KindBackupOrphanReclaim, operation.RecoveryResume, s.handleOrphanReclaim)
	r.Register(KindRestoreRun, operation.RecoveryResume, s.handleRestore)
	r.Register(KindVerifyRun, operation.RecoveryRerun, s.handleVerify)
	// Snapshot 恢复(naslo-dpt.1)声明 RecoveryUnknown:逐 item 发布没有
	// 账本面(后端原生历史语义,无 restore_items 可接回),中途被杀的
	// 恢复无法证明走到哪——boot 封存 interrupted、保留占用,重进必须
	// re-plan + re-confirm(§9:无法确定 → interrupted)。
	r.Register(KindSnapshotRestore, operation.RecoveryUnknown, s.handleSnapshotRestore)
	// 外部仓库恢复(naslo-dpt.4)同姿势 RecoveryUnknown:恢复目标没有
	// 逐 item 账本,被杀的恢复无法证明走到哪;boot 封存 interrupted,
	// 重进必须 re-plan(冻结计划不跨运行继承)。
	r.Register(KindExternalRestore, operation.RecoveryUnknown, s.handleExternalRestore)
	s.runner = r
	return nil
}

func (s *Service) registeredRunner() *operation.Runner {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.runner
}

// Start launches the self-scheduling loop. The runner must be registered
// first (admission submits operations; a scheduler without a runner is a
// wiring gap, refused at start — NX-0501 的接缝前移). Before the loop, the
// boot 清点 settles every OPEN view lease (naslo-vk0m): the leftover temp
// views of runs that died between creation and release are released and
// proven absent here — the recovery entry no re-queued run would reach
// (interrupted rows keep occupancy, settle-write stragglers).
func (s *Service) Start(ctx context.Context) error {
	s.mu.Lock()
	if s.started {
		s.mu.Unlock()
		return errs.E(errs.CodeInternal, "protection: scheduler already started")
	}
	if s.runner == nil {
		s.mu.Unlock()
		return errs.E(errs.CodeInternal, "protection: RegisterKinds must precede Start")
	}
	loopCtx, cancel := context.WithCancel(ctx)
	s.cancel = cancel
	s.done = make(chan struct{})
	s.started = true
	s.mu.Unlock()

	// Boot sweep (fail-closed on mechanism failure: a control plane that
	// cannot read its own recovery evidence must not start manufacturing
	// more views; individual outcomes are recorded facts and never fail).
	if _, err := s.RecoverResidualViewLeases(loopCtx); err != nil {
		s.mu.Lock()
		s.started = false
		s.cancel = nil
		s.done = nil
		s.mu.Unlock()
		cancel()
		return err
	}
	go s.loop(loopCtx)
	return nil
}

// Stop ends the scheduler loop and waits for it. In-flight operations are
// the runner's lifecycle, not the loop's.
func (s *Service) Stop() {
	s.mu.Lock()
	if !s.started {
		s.mu.Unlock()
		return
	}
	cancel, done := s.cancel, s.done
	s.started = false
	s.mu.Unlock()
	cancel()
	<-done
}

// loop is the self-scheduling goroutine: a bounded poll that keeps
// watching the next slot forever — 绝不 success-ack (operations.md §5:
// 已消费窗口持有界 requeue 盯下一 slot;the poll bound IS the requeue).
// idle 等待的唯一入口是 clock.newTimer(naslo-oz49 缝,见 Service.clock
// 注释),不裸 time.After。
func (s *Service) loop(ctx context.Context) {
	defer close(s.done)
	for {
		s.pollOnce(ctx)
		timer := s.clock.newTimer(s.cfg.PollInterval)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C():
		}
	}
}

// pollOnce is one scheduling pass: every enabled task's most recent due
// slot is admitted at most once; retention candidates are decided and
// submitted. One task's failure never blocks the others (logged, not
// fatal — the loop must stay alive over any single task's bad day).
func (s *Service) pollOnce(ctx context.Context) {
	tasks, err := EnabledTasks(ctx, s.db)
	if err != nil {
		log.Printf("protection: scheduler pass skipped: %v", err)
		return
	}
	for _, task := range tasks {
		if err := s.pollTask(ctx, task); err != nil {
			log.Printf("protection: task %s scheduling pass: %v", task.UID, err)
		}
	}
}

func (s *Service) pollTask(ctx context.Context, task BackupTask) error {
	if !task.Schedule.Manual() {
		slot, due := task.Schedule.LatestDueSlot(time.Now())
		if due && task.LastScheduledSlot < slot {
			op, err := s.admitSlotRun(ctx, task, slot)
			if err != nil {
				return fmt.Errorf("admit slot %s: %w", slot, err)
			}
			consumed, err := consumeSlot(ctx, s.db, task.UID, slot)
			if err != nil {
				return fmt.Errorf("consume slot %s: %w", slot, err)
			}
			log.Printf("protection: task %s slot %s admitted (operation %s, consumed=%v)",
				task.UID, slot, op.ID, consumed)
		}
	}
	if task.Retention.Enabled() {
		if _, err := s.SubmitGC(ctx, task.UID); err != nil {
			switch {
			case errs.Is(err, errs.CodePreconditionRequired):
				// nothing to collect — the ordinary every-tick answer
			case errs.Is(err, errs.CodeOperationInProgress):
				// a run/GC already holds the task — the fence is the answer
			default:
				return fmt.Errorf("retention pass: %w", err)
			}
		}
	}
	return nil
}

// SubmitRun admits one MANUAL run of a task (schedule {} tasks only ever
// run this way; scheduled tasks may be triggered manually too). The fence
// is the operation store's occupancy check: a second overlapping run is
// typed OPERATION_IN_PROGRESS, never silently queued. The submitter is the
// triggering principal (ResubmitGC 同形状;行落 subject=submitter,
// naslo-gzhd 属主鉴别)。
func (s *Service) SubmitRun(ctx context.Context, submitter, taskUID string) (operation.Operation, error) {
	runner := s.registeredRunner()
	if runner == nil {
		return operation.Operation{}, errs.E(errs.CodeInternal, "protection: service is not registered on an operation runner")
	}
	if submitter == "" {
		return operation.Operation{}, errs.E(errs.CodeSchemaInvalid,
			"manual run requires a submitting principal", "field", "submitter")
	}
	task, err := GetTask(ctx, s.db, taskUID)
	if err != nil {
		return operation.Operation{}, err
	}
	if !task.Enabled {
		return operation.Operation{}, errs.E(errs.CodeDependencyBlocked,
			"backup task is disabled; runs are refused", "uid", task.UID)
	}
	return s.admitRun(ctx, runner, task, NewManualRunKey(task.UID), "", submitter)
}

// admitSlotRun admits the deterministic run of one scheduled slot. The
// submitter is the system (schedule-driven, no session principal) — the row
// lands subject=SYSTEM, visible on the admin leg only (naslo-gzhd).
func (s *Service) admitSlotRun(ctx context.Context, task BackupTask, slot string) (operation.Operation, error) {
	runner := s.registeredRunner()
	if runner == nil {
		return operation.Operation{}, errs.E(errs.CodeInternal, "protection: service is not registered on an operation runner")
	}
	return s.admitRun(ctx, runner, task, RunKeyForSlot(task.UID, slot), slot, operation.SubjectSystem)
}

// admitRun submits one run: idempotency key = runKey (同一 slot 重放收敛
// 到同一 operation;跨进程/跨重启幂等),conflict domain = the task
// (run/GC 互斥由 store 的占用围栏承担). naslo-mjeb:受理以引擎披露位置
// 对账 task.Target(手动 SubmitRun 与调度 admitSlotRun 共用本口),错配
// typed 拒绝——绝不把快照静默落进部署仓库。
func (s *Service) admitRun(ctx context.Context, runner *operation.Runner, task BackupTask, runKey, slot, subject string) (operation.Operation, error) {
	if err := s.gateTaskEngineRepo(task); err != nil {
		return operation.Operation{}, err
	}
	tag := TagFor(PointUIDFor(runKey))
	params, err := json.Marshal(runParams{TaskUID: task.UID, RunKey: runKey, Slot: slot, Tag: tag})
	if err != nil {
		return operation.Operation{}, fmt.Errorf("protection: encode run params: %w", err)
	}
	op, err := runner.Submit(ctx, operation.New{
		Kind:           KindBackupRun,
		Target:         task.UID,
		Domains:        []string{BackupDomain(task.UID)},
		Params:         params,
		IdempotencyKey: "protection:backup:" + runKey,
		Subject:        subject,
	})
	if err != nil {
		return operation.Operation{}, err
	}
	return op, nil
}

// SubmitGC decides and submits one retention cleanup: the decided set
// (exact snapshot ids + digest anchor) is frozen into the params BEFORE
// any engine touch (先确定具体恢复点集合). Zero candidates is a typed
// refusal — the scheduler treats it as the ordinary no-op answer.
func (s *Service) SubmitGC(ctx context.Context, taskUID string) (operation.Operation, error) {
	runner := s.registeredRunner()
	if runner == nil {
		return operation.Operation{}, errs.E(errs.CodeInternal, "protection: service is not registered on an operation runner")
	}
	task, err := GetTask(ctx, s.db, taskUID)
	if err != nil {
		return operation.Operation{}, err
	}
	if !task.Retention.Enabled() {
		return operation.Operation{}, errs.E(errs.CodePreconditionRequired,
			"backup task has no retention policy; GC is disabled", "uid", task.UID)
	}
	points, err := PointsByTask(ctx, s.db, task.UID)
	if err != nil {
		return operation.Operation{}, err
	}
	candidates := DecideGCCandidates(points, task.Retention.KeepLast)
	// naslo-qyrd6:未锚定引擎快照(登记面 OPEN 且账本无行)并入决策集——
	// 它们不是恢复点、不占地板,却真实占仓库空间;不并入则永不进 forget
	// 决策(仓库空间无界泄漏)。账本已有的快照 id 由决策函数剔除(结算
	// 残留的 OPEN 行不得变成删除候选)。
	orphans, err := OrphanSnapshotsByTask(ctx, s.db, task.UID, OrphanSnapshotOpen)
	if err != nil {
		return operation.Operation{}, err
	}
	orphanCandidates := DecideOrphanCandidates(points, orphans)
	if len(candidates) == 0 && len(orphanCandidates) == 0 {
		return operation.Operation{}, errs.E(errs.CodePreconditionRequired,
			"retention has no eligible candidates (受损点不充数也不清理;地板未超出;无未锚定孤儿快照)",
			"uid", task.UID)
	}
	ids := make([]string, 0, len(candidates)+len(orphanCandidates))
	for _, p := range candidates {
		ids = append(ids, p.SnapshotID)
	}
	for _, o := range orphanCandidates {
		ids = append(ids, o.SnapshotID)
	}
	digest, err := DecidedSetDigest(ids)
	if err != nil {
		return operation.Operation{}, err
	}
	params, err := json.Marshal(gcParams{TaskUID: task.UID, IDs: sortedCopy(ids), SetDigest: digest})
	if err != nil {
		return operation.Operation{}, fmt.Errorf("protection: encode gc params: %w", err)
	}
	op, err := runner.Submit(ctx, operation.New{
		Kind:           KindBackupGC,
		Target:         task.UID,
		Domains:        []string{BackupDomain(task.UID)},
		Params:         params,
		IdempotencyKey: "protection:gc:" + task.UID + ":" + digest[:16],
		// SubmitGC 是调度器提交(retention pass),无会话主体:subject
		// 记 SYSTEM(用户显式重试走 ResubmitGC,携带 submitter)。
		Subject: operation.SubjectSystem,
	})
	if err != nil {
		return operation.Operation{}, err
	}
	return op, nil
}

// handleRun is the KindBackupRun handler: the adopt/resume decision tree.
// The decision material is exactly two sources — the external read-back
// (tag re-list) and the local ledger (N-0568); no process memory.
func (s *Service) handleRun(ctx context.Context, op operation.Operation) (json.RawMessage, error) {
	var p runParams
	if err := jsonx.DecodeStrict(op.Params, &p); err != nil {
		return nil, errs.E(errs.CodeSchemaInvalid, "protection: run params are not a backup run plan", "cause", err.Error())
	}
	// The tag is derived from the runKey, never trusted from params: a
	// params doc whose tag disagrees with its runKey is a forged plan.
	if p.Tag != TagFor(PointUIDFor(p.RunKey)) {
		return nil, errs.E(errs.CodeSchemaInvalid,
			"run params tag does not match the runKey derivation; refusing the plan")
	}
	// naslo-vk0m: 运行续跑的残留视图回收。本 op 前一世可能死在视图创建
	// 与释放之间(SIGKILL 不走进程内释放腿);它的 OPEN 视图租约是机器
	// 可读的重观察证据——先回收再触碰世界,续跑新铸视图前旧视图已结算。
	// 只有机制(DB)失败上抛(fail-closed);回收结局是落行事实。
	if err := s.recoverRunViewLeases(ctx, op.ID); err != nil {
		return nil, err
	}
	task, err := GetTask(ctx, s.db, p.TaskUID)
	if err != nil {
		return nil, err
	}
	if !task.Enabled {
		return nil, errs.E(errs.CodeDependencyBlocked, "backup task is disabled; run refused", "uid", task.UID)
	}
	// naslo-mjeb 执行期对账:boot 重排/直提的 operation 不经 admitRun,
	// 引擎位置与 task.Target 的错配在这里同样 typed 拒绝(先于账本早退与
	// 一切引擎触碰——错配任务在本引擎上诚实不可运行)。
	if err := s.gateTaskEngineRepo(task); err != nil {
		return nil, err
	}

	// Leg 1 — the ledger already holds an anchored point for this run: the
	// capture provably completed once (crash between acceptance and the
	// operation terminal). Zero redo.
	point, found, err := PointByRunKey(ctx, s.db, p.RunKey)
	if err != nil {
		return nil, err
	}
	if found {
		if point.Verification != PointVerificationManifest {
			// Structurally unreachable today (rows are inserted anchored);
			// a re-capture over an existing row would mint a SECOND tagged
			// snapshot — refused, never widened.
			return nil, errs.E(errs.CodeVersionConflict,
				"ledger row for this run exists unanchored; re-observation required, not re-capture",
				"runKey", p.RunKey)
		}
		return marshalResult(runResult{
			PointUID:        point.UID,
			SnapshotID:      point.SnapshotID,
			ManifestDigest:  point.ManifestDigest,
			AlreadyAccepted: true,
		})
	}

	// 应用源任务的编排面(naslo-bshq,appsource.go):端口缺席的诚实
	// 拒绝在采纳裁决之前——端口缺席时组合无法成立,与引擎侧有无产物
	// 无关;leg-one(账本已有锚定点)早退不受影响(零重做只读账本)。
	kind, appUID, isApp, err := AppSourceOf(task)
	if err != nil {
		return nil, err
	}
	var port AppSource
	if isApp {
		port = s.appSourceOf()
		if port == nil {
			return nil, errs.E(errs.CodeDependencyBlocked,
				"official-app backup task cannot run: this assembly wires no app source orchestration port (APP_SOURCE_NOT_WIRED)",
				"reason", ReasonAppSourceNotWired, "kind", kind, "appUid", appUID)
		}
	}

	// Leg 2 — external read-back: is the engine artifact already there?
	id, found, err := s.engine.FindByTag(ctx, p.Tag)
	if err != nil {
		if errors.Is(err, ErrUncertain) {
			return nil, s.sealInterrupted(ctx, op.ID, "point tag read-back outcome cannot be proven: "+err.Error())
		}
		return nil, fmt.Errorf("protection: point tag read-back: %w", err)
	}
	facts := CaptureFacts{}
	adopted := false
	// consistency 是本次运行的一致性属性(dpt.8):采纳腿如实记
	// ADOPTED(一致性属性不在本轮重证,manifest root 是既有来源证据);
	// 捕获腿由视图获取决定 SNAPSHOT_VIEW 或 LIVE_FILE(reason 逐字)。
	consistency := CaptureConsistency{}
	var view *CaptureView
	// 应用组成(naslo-bshq):应用任务的捕获腿先经编排事实(§6.14 顺序),
	// 组合文档在捕获之后组装(末步「记录版本、映射和 external dependency」)。
	var appBinding *AppSourceBinding
	var appArtifact *AppBackupArtifact
	var appComp *AppComposition
	if found {
		if isApp {
			// 采纳腿对应用任务诚实拒绝(appsource.go 文件头):引擎侧
			// 产物在场但账本无行时,「应用导出先于原始数据捕获」的顺序
			// 不可证明——伪造顺序就是伪造恢复点。新 runKey 的干净重跑
			// 是收敛路径(完整重新编排)。
			return nil, errs.E(errs.CodeDependencyBlocked,
				"an engine artifact already carries this run's tag but the ledger holds no row; an app-source run cannot adopt because the §6.14 composition order cannot be proven (APP_COMPOSITION_ORDER_UNPROVABLE) — re-run with a fresh run key",
				"reason", ReasonAppAdoptOrderUnprovable, "kind", kind, "appUid", appUID)
		}
		// 引擎侧产物在 → adopt: 零重做,只补控制面接纳 (leg 3 below).
		adopted = true
		consistency = CaptureConsistency{Source: ConsistencySourceAdopted}
	} else {
		captureSource := task.Source
		if isApp {
			// §6.14 顺序第一腿:应用停写/导出(事实面)先于视图获取与
			// 原始数据捕获——顺序错了不成恢复点。绑定解析 + 导出 +
			// 版本匹配门全部在存储触碰之前(先证伪组合,再动原始数据)。
			binding, err := port.DescribeAppSource(ctx, kind, appUID)
			if err != nil {
				return nil, fmt.Errorf("protection: app source binding: %w", err)
			}
			if binding.Kind != kind || binding.AppUID != appUID {
				return nil, errs.E(errs.CodeInternal,
					"app source binding identity disagrees with the task's source word; refusing the run",
					"kind", binding.Kind, "appUid", binding.AppUID)
			}
			if !filepath.IsAbs(binding.RawDataSource) {
				return nil, errs.E(errs.CodeSchemaInvalid,
					"app source binding does not resolve the raw data to one absolute capture root",
					"rawDataSource", binding.RawDataSource)
			}
			artifact, err := port.ExportAppBackup(ctx, kind, appUID)
			if err != nil {
				if errors.Is(err, ErrUncertain) {
					return nil, s.sealInterrupted(ctx, op.ID, "app backup export outcome cannot be proven: "+err.Error())
				}
				return nil, fmt.Errorf("protection: app backup export: %w", err)
			}
			// 版本信息相互匹配(§8.1;校验语义 appsource.go):不匹配是
			// 确定性失败——导出在前、组合不成,重跑收敛。
			if err := matchAppVersions(artifact.Version, binding.BackendVersion); err != nil {
				return nil, err
			}
			appBinding, appArtifact = &binding, &artifact
			captureSource = binding.RawDataSource
		}
		// 产物缺席 → resume: same deterministic runKey, same tag.
		// 视图获取(naslo-dpt.8):先取快照一致性读视图,能力组合不齐备
		// 或空间不支持时回退活路径(词表逐字,captureview.go 门序)。
		// naslo-vk0m:创建成功的视图名先落 OPEN 租约(acquire 内),此后
		// 进程死亡也有 boot 清点/续跑回收入口。
		var viewErr error
		view, consistency, viewErr = s.acquireCaptureView(ctx, op.ID, p.RunKey, captureSource)
		if viewErr != nil {
			if errors.Is(viewErr, ErrUncertain) {
				return nil, s.sealInterrupted(ctx, op.ID, "capture view acquisition outcome cannot be proven: "+viewErr.Error())
			}
			return nil, viewErr
		}
		if view != nil {
			captureSource = view.Path // 快照读视图为源(§8.1 稳定读取视图)
		}
		captureErr := error(nil)
		facts, captureErr = s.engine.Capture(ctx, captureSource, p.Tag)
		if captureErr != nil && !errors.Is(captureErr, ErrSourceErrors) {
			if errors.Is(captureErr, ErrUncertain) {
				err := s.sealInterrupted(ctx, op.ID, "capture outcome cannot be proven: "+captureErr.Error())
				s.releaseCaptureView(ctx, op.ID, view) // 创建之后的每个退出路径都过释放腿(不泄漏)
				return nil, err
			}
			s.releaseCaptureView(ctx, op.ID, view)
			return nil, captureErr
		}
		if facts.SnapshotID == "" {
			// No snapshot fact is invented — an id-less receipt is a failed
			// capture (no-false-completion).
			err := errs.E(errs.CodeDependencyBlocked,
				"capture produced no snapshot id; the capture is unproven", "runKey", p.RunKey)
			s.releaseCaptureView(ctx, op.ID, view)
			return nil, err
		}
		id = facts.SnapshotID
		// naslo-qyrd6:快照 id 已证实,立即登记「已落地、尚无账本行」的
		// 事实(orphans.go)。这是事前证据而不是失败后的补写——此后任何
		// 失败腿(app 组合、接纳读回、receipt、落账)以及 SIGKILL 都留下
		// 一行 OPEN,保留清理的决策集与运维读面可以按行提出清理候选。
		// 登记写失败不翻转本次运行(账本路径仍是权威;下方接纳失败腿会
		// 再试一次并如实点名快照 id),只记日志。
		s.registerOrphanSnapshot(ctx, task.UID, p.RunKey, p.Slot, p.Tag, id)
		if view != nil {
			// 捕获已返回(含双事实):视图使命完成,立即释放——released
			// 与残注如实随行(释放失败不翻转捕获事实,恢复点照常锚定)。
			consistency.Released, consistency.Note = s.releaseCaptureView(ctx, op.ID, view)
		}
		if isApp {
			// §6.14 顺序末腿:记录版本、映射和 external dependency——
			// external 依赖的既有保护状态在原始数据捕获之后观察(组合
			// 时刻的账本读回),版本门已在导出后过(mismatch 不触存储)。
			// 这两条错误路径不得再释放视图(naslo-6loh):释放腿已在捕获
			// 返回后立即结算(上方 if view != nil),视图对已证实缺席;
			// 二次 ReleaseSnapshot 是对引擎的多余调用,并把干净释放的世界
			// 谎报成残留。创建之后、释放之前的退出路径才过释放腿。
			external, err := s.externalProtectionStates(ctx, appBinding.External)
			if err != nil {
				return nil, fmt.Errorf("protection: app external protection states: %w", err)
			}
			appComp, err = composeAppComposition(*appBinding, *appArtifact, external)
			if err != nil {
				return nil, fmt.Errorf("protection: app composition: %w", err)
			}
		}
	}

	// Leg 3 — acceptance: tag 重读唯一 + 清单重推导,digest 锚定落账.
	// The FIRST derivation is the anchor event (an adopted run never saw
	// the original receipt; the fresh derivation anchors it now).
	//
	// naslo-qyrd6:接纳之前先确认「已落地、尚无账本行」的登记事实在案
	// (orphans.go;正常路径在上方捕获腿已登记,这里只对登记写失败的那一次
	// 重试一次)。登记行是清理决策与运维读面的机器可读孤儿事实;接纳失败
	// 腿的错误的 SnapshotID 仍逐字携带定位信息。
	if _, oerr := OpenOrphanSnapshot(ctx, s.db, task.UID, p.RunKey, p.Slot, p.Tag, id); oerr != nil {
		log.Printf("protection: orphan snapshot registration for run %s snapshot %s: %v (the ledger path stays authoritative)", p.RunKey, id, oerr)
	}
	rb, err := s.engine.AcceptCapture(ctx, p.Tag, id)
	if err != nil {
		// 捕获已成功(快照带 point tag 落仓库)而接纳失败:该快照是
		// 无账本行的孤儿(naslo-qyrd6)——登记行(OPEN)是清理候选的登记面,
		// 错误如实点名 SnapshotID 供操作员定位。
		return nil, fmt.Errorf("protection: capture acceptance read-back failed after engine snapshot %s landed (the snapshot is orphaned without a ledger row; the orphan registration stays OPEN for retention cleanup): %w", id, err)
	}
	// receipt 是复合文档:捕获回执事实(引擎逐字)+ 一致性属性(来源与
	// 一致性随恢复点落账,§8.1;dpt.8)+ 应用组成(naslo-bshq,应用任务
	// 专属;路径任务 app 块缺席)。
	receipt, err := composeReceipt(facts, consistency, appComp)
	if err != nil {
		return nil, err
	}
	point, err = RecordAccepted(ctx, s.db, AcceptedPoint{
		TaskUID:        task.UID,
		RunKey:         p.RunKey,
		Slot:           p.Slot,
		SnapshotID:     id,
		ManifestRoot:   rb.Root,
		ManifestDigest: rb.ManifestDigest,
		ReceiptJSON:    string(receipt),
		CapturedAt:     time.Now(),
	})
	if errs.Is(err, errs.CodeAlreadyExists) {
		// The accept race's loser: the winner landed the same runKey.
		// Convergence is only sound if it is provably the same point.
		var gerr error
		point, found, gerr = PointByRunKey(ctx, s.db, p.RunKey)
		if gerr != nil {
			return nil, gerr
		}
		if !found || point.SnapshotID != id {
			return nil, errs.E(errs.CodeVersionConflict,
				"another acceptance landed this run key under a different snapshot; refusing to pick",
				"runKey", p.RunKey)
		}
	} else if err != nil {
		// 接纳读回成功而落账失败:同 naslo-qyrd6 的孤儿形状——快照已在
		// 仓库、账本无行;登记行(上方 OPEN)是清理候选的登记面,错误
		// 如实点名 SnapshotID(手动重试/回收的入口事实)。
		return nil, fmt.Errorf("protection: recording the accepted point failed after engine snapshot %s was verified (the snapshot is orphaned without a ledger row; the orphan registration stays OPEN for retention cleanup): %w", id, err)
	}
	// 账本行已落:登记结算为 ANCHORED(快照不再是孤儿)。结算失败只记
	// 日志——账本行已锚定,残留 OPEN 行不会成为删除候选(清理决策减去
	// 账本快照 id),下一次观察收敛。
	s.settleAnchoredOrphan(ctx, task.UID, p.RunKey, id)

	result := runResult{
		PointUID:       point.UID,
		SnapshotID:     point.SnapshotID,
		ManifestDigest: point.ManifestDigest,
		Adopted:        adopted,
		Consistency:    &consistency,
	}
	if appComp != nil {
		result.App = &runAppResult{Kind: appComp.Kind, ArtifactVersion: appComp.ArtifactVersion}
	}
	if facts.SourceErrors {
		// 双事实:快照真实有效 + 部分源不可读——result 携带明细,状态不改写
		// (业务结果细节放 result 列,operations.md §1);账本 receipt_json
		// 同时记录 SourceErrors。
		result.SourceErrors = true
		result.SourceErrorNote = "some source data was unreadable during capture (engine exit 3)"
	}
	return marshalResult(result)
}

// handleGC is the KindBackupGC handler: re-verify the frozen decided set,
// remove exactly it, land the observed facts. 中断续同集: a resumed pass
// re-derives presence first, so an interrupted run converges without ever
// widening the approved scope (re-plan never widen). The removal core also
// re-derives the retention decision from the current ledger and refuses the
// frozen set on drift (naslo-7k7x: 过期冻结集不得击穿 KeepLast 地板).
func (s *Service) handleGC(ctx context.Context, op operation.Operation) (json.RawMessage, error) {
	var p gcParams
	if err := jsonx.DecodeStrict(op.Params, &p); err != nil {
		return nil, errs.E(errs.CodeSchemaInvalid, "protection: gc params are not a decided set", "cause", err.Error())
	}
	// 决策集 digest 重推导: the frozen set is self-certifying. A params
	// doc that fails its own anchor is not a plan — refuse (漂移即拒).
	digest, err := DecidedSetDigest(p.IDs)
	if err != nil {
		return nil, err
	}
	if digest != p.SetDigest {
		return nil, errs.E(errs.CodeVersionConflict,
			"decided-set digest drift: params do not match their own deletion anchor; refusing",
			"taskUid", p.TaskUID)
	}
	if len(p.IDs) == 0 {
		return nil, errs.E(errs.CodeSchemaInvalid, "decided set is empty; GC refuses an empty plan")
	}

	// 执行前重验 + 恰好冻结集删除 + 重列落账: the shared removal core
	// (与显式重提交执行面同一处事实,naslo-scbx.1). The freeze-time decision
	// is re-derived inside the core before any engine touch (naslo-7k7x).
	removed, provenAbsent, stillPresent, orphansReclaimed, pruneRes, err := s.runDecidedRemoval(ctx, op.ID, p.TaskUID, p.IDs, p.SetDigest)
	if err != nil {
		return nil, err
	}
	return landGCResult(p.TaskUID, removed, provenAbsent, stillPresent, orphansReclaimed, pruneRes)
}

// runDecidedRemoval is the shared GC removal core (scheduled handleGC and
// the explicit resubmit face, naslo-scbx.1; naslo-7k7x sinks the
// execution-time decision gate here): BEFORE any engine touch, the CURRENT
// ledger decision (candidate health × ledger presence × KeepLast) is
// re-derived and must still digest to the frozen set — the freeze-time read
// proves nothing at execution time (NX-0307), and a drifted world may have
// moved a frozen candidate inside the keep floor (a newer point proven
// DAMAGED/MISSING during the interrupted→re-observation window); executing
// would delete what is now among the newest provably-healthy recovery
// points, so drift is a typed refusal, never a widened plan. Both faces
// (auto GC and explicit resubmit) pass through this ONE gate — the decision
// math lives in exactly one place. Past the gate, the repository's
// present-id set is the authority for what can still be forgotten — absent
// ids are PROVEN absent by the same read-back and land REMOVED without an
// engine call ("删了什么"以重列为准;失败或取消不能把仍存在的历史记录为已删除).
// An unproven engine outcome seals the operation interrupted (结果不明
// 保留占用,等重观察) and reports ErrUncertain.
//
// pack 回收阶段(naslo-8dct.21)住在引擎 forget 与 MarkRemoved 之间:
// 本趟真有东西离开仓库(receipt.Removed 或 provenAbsent 非空)且零抵抗
// (stillPresent 空)且引擎带能力时,forget 之后、账本结算之前跑
// check-first prune。窗口选择见 prune.go 文件头(账本零改动不变量 +
// Settle 收敛路径);prune 的结果块随返回值上交,失败/不可证明上抛为
// 本操作失败/interrupted——账本行未动,重进经同一核心收敛。
func (s *Service) runDecidedRemoval(ctx context.Context, opID, taskUID string, ids []string, frozenDigest string) (removed, provenAbsent, stillPresent, orphansReclaimed []string, pruneRes *gcPruneResult, err error) {
	// 执行前重推导门(naslo-7k7x): re-derive the decided set from the ledger
	// as it stands NOW and compare against the frozen deletion anchor.
	task, err := GetTask(ctx, s.db, taskUID)
	if err != nil {
		return nil, nil, nil, nil, nil, err
	}
	points, err := PointsByTask(ctx, s.db, taskUID)
	if err != nil {
		return nil, nil, nil, nil, nil, err
	}
	// 执行前重推导:账本决策 + 未锚定孤儿快照(naslo-qyrd6)合成同一个
	// 冻结集。孤儿行的加入让「冻结集自证」覆盖两类事实:账本候选与
	// 无账本行的已落地快照;账本已有的快照 id 由 DecideOrphanCandidates
	// 剔除(结算残留的 OPEN 行不得进删除集)。
	orphans, err := OrphanSnapshotsByTask(ctx, s.db, taskUID, OrphanSnapshotOpen)
	if err != nil {
		return nil, nil, nil, nil, nil, err
	}
	current := DecideGCCandidates(points, task.Retention.KeepLast)
	currentOrphans := DecideOrphanCandidates(points, orphans)
	currentIDs := make([]string, 0, len(current)+len(currentOrphans))
	for _, c := range current {
		currentIDs = append(currentIDs, c.SnapshotID)
	}
	for _, o := range currentOrphans {
		currentIDs = append(currentIDs, o.SnapshotID)
	}
	currentDigest, err := DecidedSetDigest(currentIDs)
	if err != nil {
		return nil, nil, nil, nil, nil, err
	}
	if currentDigest != frozenDigest {
		return nil, nil, nil, nil, nil, errs.E(errs.CodeVersionConflict,
			"decided set drifted since the freeze (candidate health, ledger presence or the keep floor changed); "+
				"refusing the stale plan — re-plan and re-confirm (explicit resubmit) or let the scheduler decide fresh (auto GC), never widen",
			"taskUid", taskUID)
	}
	present, err := s.engine.PresentSnapshots(ctx)
	if err != nil {
		return nil, nil, nil, nil, nil, fmt.Errorf("protection: pre-execution re-verification: %w", err)
	}
	var targets []string
	for _, id := range ids {
		if present[id] {
			targets = append(targets, id)
		} else {
			provenAbsent = append(provenAbsent, id)
		}
	}

	// 重列观察落 accessibility 轴(naslo-ovlk):账本 ACTIVE+PRESENT、仓库
	// 重列缺席、又不在冻结删除集内的点,是外部消失(用户在 Naslo 外
	// forget/仓库受损)——记 MISSING 而不记 REMOVED(REMOVED 是「我们按
	// 确认范围清理」的决定事实;冻结集成员的缺席由 provenAbsent →
	// MarkRemoved 结算)。轴写入走 MarkMissing 的 CAS(PRESENT→MISSING),
	// 重复观察零行变更;MISSING 点此后不充 KeepLast 地板
	// (DecideGCCandidates 只数 PRESENT),幻影点不再顶替好点。观察是已
	// 发生的独立事实,先于本趟 forget 结算落账——后续引擎失败不回收
	// 已证观察(轴上每个词对应一次真实观察)。
	decided := make(map[string]bool, len(ids))
	for _, id := range ids {
		decided[id] = true
	}
	for _, p := range points {
		if p.State != PointStateActive || p.Accessibility != PointAccessibilityPresent || decided[p.SnapshotID] {
			continue
		}
		if present[p.SnapshotID] {
			continue
		}
		if _, err := MarkMissing(ctx, s.db, taskUID, p.SnapshotID); err != nil {
			return nil, nil, nil, nil, nil, err
		}
	}

	removed = append(removed, provenAbsent...)
	if len(targets) > 0 {
		receipt, err := s.engine.Remove(ctx, targets)
		if err != nil {
			if errors.Is(err, ErrUncertain) {
				if serr := s.sealInterrupted(ctx, opID,
					"retention removal outcome cannot be proven; the decided set stays frozen for re-observation: "+err.Error()); serr != nil {
					return nil, nil, nil, nil, nil, serr
				}
				return nil, nil, nil, nil, nil, err
			}
			return nil, nil, nil, nil, nil, err
		}
		removed = append(removed, receipt.Removed...)
		stillPresent = receipt.StillPresent
	}
	// pack 回收阶段(naslo-8dct.21):forget 已执行/已证实缺席、零抵抗、
	// 引擎带能力 → 账本结算前跑 check-first prune。失败/不可证明上抛,
	// MarkRemoved 未发生(窗口选择见 prune.go 文件头)。
	if len(removed) > 0 && len(stillPresent) == 0 {
		if _, _, capable := s.pruneCapable(); capable {
			pruneRes, err = s.runPruneStage(ctx, opID)
			if err != nil {
				return nil, nil, nil, nil, nil, err
			}
		}
	}
	if _, err := MarkRemoved(ctx, s.db, taskUID, removed); err != nil {
		return nil, nil, nil, nil, nil, err
	}
	// 未锚定孤儿快照的结算(naslo-qyrd6):本趟证实移除的 settle
	// RECLAIMED,引擎重列已证缺席的 settle PROVEN_ABSENT。结算写失败只
	// 记日志——引擎事实已观察,行保持 OPEN 是下一趟的幂等重观察入口
	// (对已缺席的快照再 forget 收敛到同一答案)。只有进过本趟冻结集的
	// OPEN 行会被结算:未入集的孤儿行(例如冻结之后账本已锚定)保持原状。
	removedSet := make(map[string]bool, len(removed))
	for _, id := range removed {
		removedSet[id] = true
	}
	for _, o := range currentOrphans {
		var state string
		switch {
		case removedSet[o.SnapshotID]:
			state = OrphanSnapshotReclaimed
		case !present[o.SnapshotID]:
			// 冻结集成员但引擎重列已证缺席(provenAbsent 通道)。
			state = OrphanSnapshotProvenAbsent
		default:
			// 仍在仓库(stillPresent 抵抗):保持 OPEN,下一趟重观察。
			continue
		}
		orphansReclaimed = append(orphansReclaimed, o.SnapshotID)
		if _, serr := SettleOrphanSnapshot(ctx, s.db, o.UID, state,
			"settled by retention cleanup"); serr != nil {
			log.Printf("protection: orphan snapshot %s settle %s: %v (the row stays OPEN for re-observation)", o.UID, state, serr)
		}
	}
	return removed, provenAbsent, stillPresent, orphansReclaimed, pruneRes, nil
}

// sealInterrupted lands the interrupted state for an operation whose engine
// outcome cannot be proven (§9 row four: 结果不明 → 保留占用,等重观察,
// 永不自动猜). The write ctx is detached: 终态不可丢. A nil return means
// the row is sealed (or moved first — either way it is no longer running).
func (s *Service) sealInterrupted(ctx context.Context, opID, message string) error {
	dctx := context.WithoutCancel(ctx)
	_, won, err := operation.NewStore(s.db).InterruptFrom(dctx, opID, operation.StateRunning, message)
	if err != nil {
		return err
	}
	if !won {
		return nil // moved concurrently: first terminal wins
	}
	return nil
}

// marshalResult encodes a handler result (plain data; marshal failure is a
// programmer bug in the result shape, not a world fact).
func marshalResult(v any) (json.RawMessage, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return nil, fmt.Errorf("protection: encode result: %w", err)
	}
	return b, nil
}

// boundedIDList renders at most 10 ids (失败投影有界:明细截断 + 标志,
// operations.md §4).
func boundedIDList(ids []string) string {
	const budget = 10
	out := "["
	for i, id := range ids {
		if i == budget {
			out += fmt.Sprintf(" …(+%d more)", len(ids)-budget)
			break
		}
		if i > 0 {
			out += " "
		}
		out += id
	}
	return out + "]"
}
