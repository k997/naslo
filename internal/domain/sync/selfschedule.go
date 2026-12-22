package sync

// selfschedule.go — Sync Job 的自调度循环(naslo-beq「S2 slot 制」):
// 有界轮询发现到期 slot、准入运行、单调 CAS 消费窗口。无 manager 手动泵;
// protection 域 lrj.2 先例(internal/domain/protection/service.go)同形,
// 驱动对象换成引擎入口 RunSync。
//
// 与先例的一个刻意差异——「准入/消费」次序:protection 准入是
// operation.Runner.Submit(幂等键=runKey,重放收敛到同一 operation),
// 所以先 Submit 后 CAS,崩溃窗口由幂等账本兜住。sync 域的运行入口是
// 同步的 Engine.RunSync(幂等重放与占用围栏由装配层经 internal/operation
// 提供,域内不自建第二套账本;单 run 卫兵+30min 崩溃租约是引擎自己的
// 占用围栏,NX-0501)。因此这里的次序是:
//
//	 RunSync 返回结果(任意终态,含 BLOCKED/PARTIAL/CONFLICTED)
//	     → CAS 消费窗口;消费与运行结果解耦:BLOCKED run 也消费窗口,
//	       绝不重放,绝不以 SUCCESS 为消费前提(绝不 success-ack)。
//	 RunSync 被占用围栏 typed 拒绝(OPERATION_IN_PROGRESS)或基础设施
//	     错误 → 窗口保持未消费,下一个有界轮询重试(与 protection 的
//	     busy 不消费同形;窗口绝不因占用被烧掉)。
//
// 崩溃窗口的诚实降级:run 终结与消费之间崩溃 → 重启后同 slot 至多再跑
// 一轮;引擎以证据为准(基线已结算 → 全 KEEP),多跑的是一轮零写入的
// 核对 pass,不是重复传输,更不是 S2 的「每次 reconcile 都 run」——重放
// 被单调 CAS 结构性封顶。
//
// 循环本身绝不 success-ack:消费一个窗口后循环继续持有界轮询盯下一个
// slot(审计 sync.md 故障 4:消费后 success-ack 会让调度退化成反熵扫描
// 的副产物)。单任务失败只记日志,绝不拖死整轮(循环要在任何单个任务的
// 坏日子里活着)。

import (
	"context"
	"log"
	"sync"
	"time"

	"naslo/internal/errs"
	"naslo/internal/jsonx"
	"naslo/internal/sqlite"
	"naslo/internal/sqlite/opdb"
)

// BoundedRequeueWindow is the scheduler's requeue ceiling: after consuming
// a window the loop re-checks within this bound — 绝不 success-ack。配置
// 超过上限的轮询间隔被归一下压(有界 requeue 是上限纪律,不是建议)。
const BoundedRequeueWindow = 60 * time.Second

// DefaultSchedulerPoll is the production bounded poll (≤ BoundedRequeueWindow).
const DefaultSchedulerPoll = 30 * time.Second

// RunPort 是调度循环的运行准入面:引擎入口 RunSync 的最小形状。
// *Engine 天然满足;装配层将来把 operation handler 包在引擎外时,注入
// 包过账本的实现即可,循环词汇不变。
type RunPort interface {
	RunSync(ctx context.Context, jobUID string) (RunResult, error)
}

// loopTimer/loopClock 是调度循环唯一的等待面(operation runner 的
// loopClock 同形先例,runner.go「the injectable-clock anchor」):循环的
// 每次 idle 等待都经 newTimer 构造,绝不裸 time.After——测试经它注入
// 虚拟轮推进(「已知轮数内不重火」的确定性负向断言,naslo-oz49),生产
// 恒默认真钟,零行为差。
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

// Scheduler 是 sync job 的自调度循环。Start/Stop 独占;其余方法并发安全。
type Scheduler struct {
	db   DB
	runs RunPort
	poll time.Duration

	// clock 是循环的等待钟缝(naslo-oz49):生产恒 defaultLoopClock
	// (NewScheduler 注入,零行为差);同包测试在 Start 前替换成虚拟钟,
	// 负向断言按已知轮数钉,不依赖 sleep 与 poll 的墙钟比例。
	clock loopClock

	mu      sync.Mutex
	cancel  context.CancelFunc
	done    chan struct{}
	started bool

	// onSlotConsumed 是测试缝(naslo-7s3):在 consume 事务提交之后、
	// 调度 goroutine 上回调,携带 job UID、消费的 slot 与 CAS 结果。
	// 测试用它等待「窗口已消费」这一真实就绪信号——run 行的终态先于
	// 消费提交,轮询终态去读 last_scheduled_slot 必与调度 goroutine 的
	// 消费事务竞争。必须在 Start 前赋值;生产路径恒为 nil。
	onSlotConsumed func(jobUID, slot string, consumed bool)
}

// SchedulerConfig configures a Scheduler.
type SchedulerConfig struct {
	// PollInterval is the bounded poll; 0 or negative → DefaultSchedulerPoll,
	// values above BoundedRequeueWindow are normalized DOWN to the bound.
	PollInterval time.Duration
}

// NewScheduler builds the self-scheduling loop over the control database
// and the run admission port. Both are required(fail-closed:装配缺件的
// 调度器不是慢一点的调度器,是构造期拒绝的接线错误)。
func NewScheduler(db DB, runs RunPort, cfg SchedulerConfig) (*Scheduler, error) {
	if db == nil {
		return nil, errs.E(errs.CodeInternal, "sync: control database is required")
	}
	if runs == nil {
		return nil, errs.E(errs.CodeInternal, "sync: run admission port is required (装配注入,无 fail-open 默认)")
	}
	poll := cfg.PollInterval
	if poll <= 0 {
		poll = DefaultSchedulerPoll
	} else if poll > BoundedRequeueWindow {
		poll = BoundedRequeueWindow
	}
	return &Scheduler{db: db, runs: runs, poll: poll, clock: defaultLoopClock{}}, nil
}

// Start launches the loop(重复 Start 是接线错误,typed 拒绝)。
func (s *Scheduler) Start(ctx context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.started {
		return errs.E(errs.CodeInternal, "sync: scheduler already started")
	}
	loopCtx, cancel := context.WithCancel(ctx)
	s.cancel = cancel
	s.done = make(chan struct{})
	s.started = true
	go s.loop(loopCtx)
	return nil
}

// Stop ends the loop and waits for it. In-flight runs are the engine's
// lifecycle, not the loop's(停循环绝不中断运行中的 pass)。
func (s *Scheduler) Stop() {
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

// loop is the self-scheduling goroutine: a bounded poll that keeps watching
// the next slot forever — 绝不 success-ack。idle 等待的唯一入口是
// clock.newTimer(naslo-oz49 缝,见 loopTimer 注释),不裸 time.After。
func (s *Scheduler) loop(ctx context.Context) {
	defer close(s.done)
	for {
		s.pollOnce(ctx)
		timer := s.clock.newTimer(s.poll)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C():
		}
	}
}

// pollOnce is one scheduling pass: every job's most recent due slot is
// admitted at most once. One job's failure never blocks the others(logged,
// not fatal — the loop must stay alive over any single job's bad day).
func (s *Scheduler) pollOnce(ctx context.Context) {
	jobs, err := s.scheduledJobs(ctx)
	if err != nil {
		log.Printf("sync: scheduler pass skipped: %v", err)
		return
	}
	for _, job := range jobs {
		if err := s.pollJob(ctx, job); err != nil {
			log.Printf("sync: job %s scheduling pass: %v", job.UID, err)
		}
	}
}

// pollJob admits one job's most recent due slot at most once. Admission is
// run-then-consume(见文件头):只有运行拿到「结果」(任意终态)才消费
// 窗口;占用/基础设施拒绝保持窗口未消费,交给下一个有界轮询。
func (s *Scheduler) pollJob(ctx context.Context, job JobRow) error {
	// 运行守卫与准入同源(mvpSpecRefusal):未验证组合之外的存量行绝不
	// 自排——调度器不解释准入不认识的词(fail-closed,不静默放行)。
	if refusal := mvpSpecRefusal(job.spec()); refusal != "" {
		log.Printf("sync: job %s not scheduled: %s", job.UID, refusal)
		return nil
	}
	if job.Schedule.Manual() {
		return nil // 手动任务({} 日程)永不自排
	}
	// 存储的 slot 词形复验(v021 CHECK 之外的读路径防线):畸形消费事实
	// 绝不作数,也绝不反过来触发补跑。
	if !slotIsWellFormed(job.LastScheduledSlot) {
		log.Printf("sync: job %s not scheduled: stored last_scheduled_slot is malformed", job.UID)
		return nil
	}
	slot, due := job.Schedule.LatestDueSlot(time.Now())
	if !due || !(job.LastScheduledSlot < slot) {
		return nil // 无到期窗口,或最近到期窗口已消费(单调:旧 slot 永不回放)
	}

	res, err := s.runs.RunSync(ctx, job.UID)
	if err != nil {
		if errs.Is(err, errs.CodeOperationInProgress) {
			// 占用围栏的 ordinary 应答(上一窗口的 pass 仍在跑/全局单
			// worker 被持):窗口保持未消费,下一个有界轮询重试。
			log.Printf("sync: job %s slot %s deferred: another pass holds the job", job.UID, slot)
			return nil
		}
		return err // 基础设施故障:同样不消费,原样上抛给循环记日志
	}

	consumed, err := consumeJobSlot(ctx, s.db, job.UID, slot)
	if err != nil {
		return err
	}
	// 就绪信号在消费事务提交之后发出(测试缝,见字段注释):回调返回时
	// last_scheduled_slot 已是已提交事实,观察方不再与消费写竞争。
	if s.onSlotConsumed != nil {
		s.onSlotConsumed(job.UID, slot, consumed)
	}
	// 消费与运行结果解耦(绝不 success-ack 的另一面):BLOCKED/PARTIAL/
	// CONFLICTED 的 run 也是「这一窗已跑过」——窗口消费掉,绝不重放;
	// 下一个 slot 是下一次机会(§8.2:失联/冲突暂停该轮,下一轮重观察)。
	log.Printf("sync: job %s slot %s run %s (%s), consumed=%v",
		job.UID, slot, res.RunUID, res.State, consumed)
	return nil
}

// scheduledJobs 装载全部任务行(含日程词与消费事实;任务量面小,与
// protection 的 EnabledTasks 同形:装载后域内过滤)。
func (s *Scheduler) scheduledJobs(ctx context.Context) ([]JobRow, error) {
	var out []JobRow
	err := s.db.Read(ctx, func(q sqlite.Querier) error {
		rows, err := opdb.New(sqlite.ReadOnly{Querier: q}).ListScheduledSyncJobs(ctx)
		if err != nil {
			return err
		}
		for _, row := range rows {
			job, err := jobRowOf(row.Uid, row.SpecJson, row.FilterRevision)
			if err != nil {
				// 一行的 spec 坏了不拖死整轮;坏行记日志跳过(绝不猜测
				// 它的日程,也绝不因它漏掉其他任务的本轮窗口)。
				log.Printf("sync: scheduler skips unreadable job row %s: %v", row.Uid, err)
				continue
			}
			job.LastScheduledSlot = row.LastScheduledSlot
			out = append(out, job)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// consumeJobSlot records the schedule-window consumption fact: monotone CAS,
// last < slot only. The boolean reports whether THIS call consumed the
// window; false = already consumed or stale(重放或输掉的准入竞争——都是
// 正确结局,绝不是错误,也绝不无声折叠:调用方记日志)。
func consumeJobSlot(ctx context.Context, db DB, uid, slot string) (bool, error) {
	consumed := false
	err := db.Mutate(ctx, func(tx sqlTx) error {
		n, err := opdb.New(tx).ConsumeSyncJobSlotCAS(ctx, opdb.ConsumeSyncJobSlotCASParams{
			Slot: slot, UpdatedAt: jsonx.FormatTime(nowUTC()), Uid: uid,
		})
		if err != nil {
			return err
		}
		if n == 0 {
			// 窗口已消费或调用已过期:这是明确的竞争结果。
			return nil
		}
		if n != 1 {
			return errs.E(errs.CodeInternal, "sync: schedule slot CAS affected an unexpected row count", "job", uid, "affected", itoa(n))
		}
		stored, err := opdb.New(sqlite.ReadOnly{Querier: tx}).GetSyncJobScheduleSlot(ctx, uid)
		if err != nil {
			return err
		}
		if stored != slot {
			return errs.E(errs.CodeInternal, "sync: consumed schedule slot differs from its transactional readback", "job", uid)
		}
		consumed = true
		return nil
	})
	if err != nil {
		return false, err
	}
	return consumed, nil
}
