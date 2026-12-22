package sync

// selfschedule_test.go — 自调度钉测(naslo-beq;先例 protection/
// selfschedule_test.go 同形):单调 CAS 消费单次(并发恰一赢)、自调度
// 无手动泵、绝不 success-ack(消费与运行结果解耦,BLOCKED run 也终结
// 窗口)、占用拒绝不烧窗口、手动任务永不自排。
//
// naslo-oz49:循环测试经 loopClock 缝注入 manualLoopClock——poll 节律
// 由测试按轮虚拟推进,「多轮 poll 后不重火」的负向断言按已知轮数钉,
// 不再以固定 sleep 对 poll 间隔的墙钟比例作依据(慢机 CI 一轮 poll 远
// 超预算时的假红由此消除)。

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"naslo/internal/errs"
	"naslo/internal/schedule"
	"naslo/internal/sqlite"
)

// --- 虚拟轮驱动(naslo-oz49,loopClock 的测试实现) --------------------------
//
// manualLoopClock:newTimer 投递「一轮 poll 已完成、循环已进入等待」的
// armed 信号并交出该轮的放行把手。armed 在 pollOnce 返回之后投递
// (channel 交接钉死 happens-before):读到第 N 个信号 = 前 N 轮 poll 已
// 完成。投递非阻塞(观察者缺席即丢弃,绝不反压调度循环);fired 缓冲
// 1,放行永不阻塞。这同时是「人为放慢 poll」的极限形态:循环一步都
// 不多走,只有测试放行才前进——用例绿不依赖任何墙钟比例。

// manualLoopTimer 是一轮等待的放行把手(缓冲 1,fire 永不阻塞)。
type manualLoopTimer struct {
	fired chan time.Time
}

func (t *manualLoopTimer) C() <-chan time.Time { return t.fired }
func (t *manualLoopTimer) Stop()               {}

type manualLoopClock struct {
	armed chan *manualLoopTimer
	// held 是最近交给驱动器的等待把手(awaitPass 记录;fire 后清空):
	// driveRounds 结束在第 k 轮的等待上而不放行时,它是「循环停在等待」
	// 的唯一凭据(armed 信号已被 awaitPass 消费)。仅测试 goroutine
	// 触碰,无锁。
	held *manualLoopTimer
}

func newManualLoopClock() *manualLoopClock {
	return &manualLoopClock{armed: make(chan *manualLoopTimer, 64)}
}

func (c *manualLoopClock) newTimer(time.Duration) loopTimer {
	t := &manualLoopTimer{fired: make(chan time.Time, 1)}
	select {
	case c.armed <- t:
	default: // 观察者缺席:丢弃信号,绝不反压调度循环
	}
	return t
}

// fire 放行一轮等待(缓冲 1,永不阻塞)并清掉 held 凭据。
func (c *manualLoopClock) fire(timer *manualLoopTimer) {
	timer.fired <- time.Now()
	if c.held == timer {
		c.held = nil
	}
}

// awaitPass 等待下一轮 poll 完成(返回时该轮 pollOnce 已结束;兜底
// 超时只在循环失能时触发,是断言不是排序机制)。
func (c *manualLoopClock) awaitPass(t *testing.T) *manualLoopTimer {
	t.Helper()
	select {
	case timer := <-c.armed:
		c.held = timer
		return timer
	case <-time.After(10 * time.Second):
		t.Fatal("scheduler loop never finished a pass (virtual clock stalled)")
		return nil
	}
}

// ensureAdvancing 驱动器入口规整:若上一次驱动把循环停在等待上
// (held 尚未放行),先放行那一轮。驱动器调用因此可任意接续
// (driveRounds → stepUntil → driveRounds ...)。
func (c *manualLoopClock) ensureAdvancing() {
	if c.held != nil {
		c.fire(c.held)
	}
}

// driveRounds 确定性推进 k 轮 poll 并在第 k 轮完成后停下(循环停在
// 等待上,零在途 poll):「已知轮数内不重火」负向断言的尺子。
func (c *manualLoopClock) driveRounds(t *testing.T, k int) {
	t.Helper()
	c.ensureAdvancing()
	for i := 0; i < k; i++ {
		timer := c.awaitPass(t)
		if i < k-1 {
			c.fire(timer)
		}
	}
}

// stepUntil 虚拟推进到条件可观察:每轮 poll 完成后检查一次条件,无论
// 满足与否都放行该轮等待(退出时恒有一轮在途,后续驱动调用可接续)。
// 上限只是失能诊断兜底,不是排序机制——轮次与条件观察由 armed 交接
// 定序。
func (c *manualLoopClock) stepUntil(t *testing.T, maxRounds int, cond func() bool) bool {
	t.Helper()
	c.ensureAdvancing()
	for i := 0; i < maxRounds; i++ {
		timer := c.awaitPass(t)
		met := cond()
		c.fire(timer)
		if met {
			return true
		}
	}
	return false
}

// scriptedRuns 是 pollJob 的脚本化运行准入面(真 DB + 假运行:占用/终态/
// 基础设施三类结局逐一钉)。
type scriptedRuns struct {
	mu   sync.Mutex
	step int
	fns  []func() (RunResult, error)
}

func (p *scriptedRuns) RunSync(ctx context.Context, jobUID string) (RunResult, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	i := p.step
	p.step++
	if i < len(p.fns) {
		return p.fns[i]()
	}
	return RunResult{}, nil
}

func newScheduledJob(t *testing.T, f *engineFixture, uid string) JobRow {
	t.Helper()
	store := NewStore(f.db)
	job, err := store.CreateJob(context.Background(), uid, Spec{
		Source:         EndpointRef{StorageUID: "fs-src", Scope: "docs"},
		Destination:    EndpointRef{StorageUID: "fs-dst", Scope: "mirror"},
		Direction:      DirectionONE_WAY,
		ConflictPolicy: ConflictFAIL,
		DeletePolicy:   DeleteKEEP_REMOTE,
		FilterRevision: 1,
		Schedule:       Schedule{DailyAtUTC: "00:00"}, // today's slot is always due
	})
	if err != nil {
		t.Fatalf("create scheduled job: %v", err)
	}
	// CreateJob 的读回行已带完整规格与日程词;LastScheduledSlot 由消费
	// 事实单独装载(准入行尚未消费任何窗口)。
	return job
}

func storedSlot(t *testing.T, f *engineFixture, jobUID string) string {
	t.Helper()
	var slot string
	if err := f.db.Read(context.Background(), func(q sqlite.Querier) error {
		return q.QueryRowContext(context.Background(),
			`SELECT last_scheduled_slot FROM sync_jobs WHERE uid = ?`, jobUID).Scan(&slot)
	}); err != nil {
		t.Fatal(err)
	}
	return slot
}

// TestConsumeJobSlotIsMonotoneCAS pins the window consumption fact:同一
// slot 恰消费一次,旧 slot 永不回放,并发两 goroutine 恰一个赢。
func TestConsumeJobSlotIsMonotoneCAS(t *testing.T) {
	f := newEngineFixture(t)
	job := newScheduledJob(t, f, "job-cas")
	ctx := context.Background()

	consumed, err := consumeJobSlot(ctx, f.db, job.UID, "20261005")
	if err != nil || !consumed {
		t.Fatalf("first consume: %v, %v", consumed, err)
	}
	if consumed, err = consumeJobSlot(ctx, f.db, job.UID, "20261005"); err != nil || consumed {
		t.Fatalf("same slot re-consumed: %v, %v", consumed, err)
	}
	if consumed, err = consumeJobSlot(ctx, f.db, job.UID, "20261004"); err != nil || consumed {
		t.Fatalf("older slot consumed (backlog replay!): %v, %v", consumed, err)
	}
	if got := storedSlot(t, f, job.UID); got != "20261005" {
		t.Fatalf("last slot = %s", got)
	}

	// 并发消费:同一起点上恰有一个赢家(CAS 是唯一消费事实)。
	for iteration := 0; iteration < 25; iteration++ {
		next := time.Date(2026, 10, 6, 0, 0, 0, 0, time.UTC).AddDate(0, 0, iteration).Format(SlotLayout)
		var winners atomic.Int32
		var wg sync.WaitGroup
		for g := 0; g < 2; g++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				won, err := consumeJobSlot(ctx, f.db, job.UID, next)
				if err != nil {
					t.Errorf("concurrent consume %s: %v", next, err)
				}
				if won {
					winners.Add(1)
				}
			}()
		}
		wg.Wait()
		if winners.Load() != 1 {
			t.Fatalf("iteration %d: %d winners for slot %s, want exactly 1", iteration, winners.Load(), next)
		}
	}
}

// TestPollJobConsumesOnlyTerminalOutcomes:占用/基础设施拒绝保持窗口未
// 消费(下一个有界轮询重试);任意终态(含 BLOCKED)消费窗口——消费与
// 运行结果解耦,绝不 success-ack。
func TestPollJobConsumesOnlyTerminalOutcomes(t *testing.T) {
	f := newEngineFixture(t)
	job := newScheduledJob(t, f, "job-decouple")
	ctx := context.Background()

	runs := &scriptedRuns{}
	s, err := NewScheduler(f.db, runs, SchedulerConfig{PollInterval: time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}

	// 占用围栏应答(OPERATION_IN_PROGRESS):不消费,窗口留给重试。
	runs.fns = append(runs.fns, func() (RunResult, error) {
		return RunResult{}, errs.E(errs.CodeOperationInProgress, "another pass holds the worker")
	})
	if err := s.pollJob(ctx, job); err != nil {
		t.Fatalf("busy pollJob: %v", err)
	}
	if got := storedSlot(t, f, job.UID); got != "" {
		t.Fatalf("busy answer consumed the window: last slot = %s", got)
	}

	// 基础设施错误:同样不消费,原样上抛(循环记日志后继续)。
	sentinel := errors.New("control db outage")
	runs.fns = append(runs.fns, func() (RunResult, error) {
		return RunResult{}, sentinel
	})
	if err := s.pollJob(ctx, job); !errors.Is(err, sentinel) {
		t.Fatalf("infra pollJob = %v, want the sentinel surfaced", err)
	}
	if got := storedSlot(t, f, job.UID); got != "" {
		t.Fatalf("failed run consumed the window: last slot = %s", got)
	}

	// BLOCKED 终态:结果(不是成功)——窗口消费,绝不重放(绝不
	// success-ack 的对偶面:消费不以 SUCCESS 为前提)。
	runs.fns = append(runs.fns, func() (RunResult, error) {
		return RunResult{RunUID: "run-blocked", State: RunBlocked, BlockedReason: BlockedEndpointUnavailable}, nil
	})
	if err := s.pollJob(ctx, job); err != nil {
		t.Fatalf("blocked pollJob: %v", err)
	}
	// naslo-f7d6r:同款去墙钟——非空且词形合法即「窗口已消费」(pollJob
	// 用的就是当前时刻求 slot,断言重读墙钟只会引入 00:00 UTC 边界假红)。
	if got := storedSlot(t, f, job.UID); got == "" || !schedule.SlotIsWellFormed(got) {
		t.Fatalf("blocked run did not consume the window: last slot = %q", got)
	}
	// 下一轮 pass(真实循环会重载任务行):同一 slot 已消费,绝不再准入。
	reloaded, err := s.scheduledJobs(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, j := range reloaded {
		if j.UID == job.UID {
			job = j
		}
	}
	if err := s.pollJob(ctx, job); err != nil {
		t.Fatalf("post-consume pollJob: %v", err)
	}
	runs.mu.Lock()
	calls := runs.step
	runs.mu.Unlock()
	if calls != 3 {
		t.Fatalf("consumed slot re-admitted a run: %d RunSync calls, want 3", calls)
	}
}

// TestSchedulerSelfScheduling:任务创建后由循环独立发现到期 slot、准入
// 运行、消费窗口;测试只 Start + 观察,绝不手动调用准入。真引擎 + 真
// SQLite + 假 transport。
func TestSchedulerSelfScheduling(t *testing.T) {
	f := newEngineFixture(t)
	f.ft.src.put("a.txt", "alpha")
	job := newScheduledJob(t, f, "job-selfdriven")

	s, err := NewScheduler(f.db, f.eng, SchedulerConfig{PollInterval: 2 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	// 虚拟轮驱动(naslo-oz49):poll 节律交由测试按轮推进,等待时长与
	// 墙钟无关(PollInterval 配置对虚拟钟不生效,形状保留)。
	clock := newManualLoopClock()
	s.clock = clock
	// 就绪信号 = 调度器自己的「消费已提交」事件(测试缝):run 行的终态
	// 先于 consume 事务提交,轮询终态再读 last_scheduled_slot 会在调度
	// goroutine 提交消费之前读到空值(naslo-7s3 flaky 根因)。channel
	// 交接让「观察消费事实」结构性地发生在「消费事务提交」之后。
	consumedSlot := make(chan string, 1)
	s.onSlotConsumed = func(jobUID, slot string, consumed bool) {
		if jobUID == job.UID && consumed {
			select {
			case consumedSlot <- slot:
			default:
			}
		}
	}
	if err := s.Start(context.Background()); err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer s.Stop()

	// slot run 出现、落地、消费窗口——自行完成;测试按虚拟轮推进并在
	// 每轮完成后观察消费信号,不靠轮询抢跑、不靠墙钟排序。
	var gotSlot string
	if !clock.stepUntil(t, 64, func() bool {
		select {
		case gotSlot = <-consumedSlot:
			return true
		default:
			return false
		}
	}) {
		t.Fatal("the scheduler never admitted the due slot (self-scheduling broken)")
	}
	// naslo-f7d6r:断言自洽而非重读墙钟——调度器准入与断言两次取钟跨
	// 00:00 UTC 边界时 SlotOfTime 会前进一天,原形状以毫秒级窗口概率
	// 假红。改为:消费的 slot 与行内持久化的 slot 一致 + 词形合法(准入
	// 的「是当日 slot」语义由就绪信号源——调度器自己的消费事件——背书)。
	if !schedule.SlotIsWellFormed(gotSlot) {
		t.Fatalf("consumed slot %q is not a well-formed slot word", gotSlot)
	}
	if got := storedSlot(t, f, job.UID); got != gotSlot {
		t.Fatalf("stored slot = %s, want the consumed %s (persistence self-consistency)", got, gotSlot)
	}
	if runs := f.runsOfJob(job.UID); len(runs) != 1 || !terminalRunStates[runs[0].State] {
		t.Fatalf("scheduler self-fired %+v, want exactly 1 terminal run", runs)
	}
	if writes := f.writesTotal(); writes != 1 {
		t.Fatalf("writes = %d, want 1", writes)
	}

	// 窗口保持消费:确定性再推进 20 轮 poll 后零重火(唯一 slot 补一次,
	// 绝不回放积压,绝不 success-ack 重跑;已知轮数即证据,不靠
	// sleep ≥ k 轮 poll 的墙钟比例)。
	clock.driveRounds(t, 20)
	if runs := f.runsOfJob(job.UID); len(runs) != 1 {
		t.Fatalf("slot re-fired: %d runs, want 1", len(runs))
	}
}

// TestSchedulerManualJobNeverSelfSchedules:{} 日程永不自排,只留给显式
// 运行入口。
func TestSchedulerManualJobNeverSelfSchedules(t *testing.T) {
	f := newEngineFixture(t)
	store := NewStore(f.db)
	job, err := store.CreateJob(context.Background(), "job-manual", Spec{
		Source:         EndpointRef{StorageUID: "fs-src", Scope: "docs"},
		Destination:    EndpointRef{StorageUID: "fs-dst", Scope: "mirror"},
		Direction:      DirectionONE_WAY,
		ConflictPolicy: ConflictFAIL,
		DeletePolicy:   DeleteKEEP_REMOTE,
		FilterRevision: 1,
	})
	if err != nil {
		t.Fatal(err)
	}

	s, err := NewScheduler(f.db, f.eng, SchedulerConfig{PollInterval: time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	clock := newManualLoopClock()
	s.clock = clock
	if err := s.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	defer s.Stop()
	// 确定性已知轮数(原「40ms ≥ 多轮 1ms poll」的墙钟比例假设,naslo-oz49)。
	clock.driveRounds(t, 20)
	if runs := f.runsOfJob(job.UID); len(runs) != 0 {
		t.Fatalf("manual job self-fired: %d runs", len(runs))
	}
	if got := storedSlot(t, f, job.UID); got != "" {
		t.Fatalf("manual job consumed a window: %s", got)
	}
}

// TestSchedulerSkipsUnadmittedCombo:运行守卫与准入同源——漂移进未验证
// 词汇的存量行(坏日程词)绝不被调度器静默解释,也绝不阻塞其他任务。
func TestSchedulerSkipsUnadmittedCombo(t *testing.T) {
	f := newEngineFixture(t)
	store := NewStore(f.db)
	job, err := store.CreateJob(context.Background(), "job-healthy", Spec{
		Source:         EndpointRef{StorageUID: "fs-src", Scope: "docs"},
		Destination:    EndpointRef{StorageUID: "fs-dst", Scope: "mirror"},
		Direction:      DirectionONE_WAY,
		ConflictPolicy: ConflictFAIL,
		DeletePolicy:   DeleteKEEP_REMOTE,
		FilterRevision: 1,
		Schedule:       Schedule{DailyAtUTC: "00:00"},
	})
	if err != nil {
		t.Fatal(err)
	}
	// 模拟漂移存量:绕过准入直改 spec_json 的日程词(坏词)。
	if err := f.db.Mutate(context.Background(), func(tx sqlTx) error {
		_, err := tx.Exec(`UPDATE sync_jobs SET spec_json = json_set(spec_json,
			'$.schedule.dailyAtUtc', '25:00') WHERE uid = ?`, job.UID)
		return err
	}); err != nil {
		t.Fatal(err)
	}

	s, err := NewScheduler(f.db, f.eng, SchedulerConfig{PollInterval: time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	clock := newManualLoopClock()
	s.clock = clock
	if err := s.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	defer s.Stop()
	// 确定性已知轮数(原 40ms 定长 sleep,naslo-oz49)。
	clock.driveRounds(t, 20)
	if runs := f.runsOfJob(job.UID); len(runs) != 0 {
		t.Fatalf("unadmitted combo self-fired: %d runs", len(runs))
	}
	if got := storedSlot(t, f, job.UID); got != "" {
		t.Fatalf("unadmitted combo consumed a window: %s", got)
	}

	// 引擎运行守卫同面:该任务的 run 被 BLOCKED,不是被静默解释。
	res, err := f.eng.RunSync(context.Background(), job.UID)
	if err != nil {
		t.Fatal(err)
	}
	if res.State != RunBlocked {
		t.Fatalf("run guard state = %s, want BLOCKED", res.State)
	}
}

// TestSchedulerRequiresWiring:缺件的调度器在构造期拒绝(无 fail-open)。
func TestSchedulerRequiresWiring(t *testing.T) {
	f := newEngineFixture(t)
	if _, err := NewScheduler(nil, f.eng, SchedulerConfig{}); !errs.Is(err, errs.CodeInternal) {
		t.Fatalf("NewScheduler(nil db) = %v, want typed INTERNAL", err)
	}
	if _, err := NewScheduler(f.db, nil, SchedulerConfig{}); !errs.Is(err, errs.CodeInternal) {
		t.Fatalf("NewScheduler(nil runs) = %v, want typed INTERNAL", err)
	}
	// 轮询间隔超过有界 requeue 上限被归一下压。
	s, err := NewScheduler(f.db, f.eng, SchedulerConfig{PollInterval: time.Hour})
	if err != nil {
		t.Fatal(err)
	}
	if s.poll != BoundedRequeueWindow {
		t.Fatalf("poll = %s, want clamped to %s", s.poll, BoundedRequeueWindow)
	}
}
