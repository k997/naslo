package protection

// selfschedule_test.go — 票面验收腿一:schedule 自调度(无 manager 手动
// 泵)。真 operation runner + 真 SQLite + 假引擎:任务创建后由服务的
// 自调度循环独立发现到期 slot、准入运行、消费窗口;保留清理由同一
// 循环按决策自行提交。测试只 Start + 观察,绝不手动调用准入。
//
// naslo-oz49:循环测试经 Service 的 loopClock 缝注入 manualLoopClock
// ——poll 节律由测试按轮虚拟推进,「多轮 poll 后不重火」的负向断言按
// 已知轮数钉,不再以固定 sleep 对 poll 间隔的墙钟比例作依据(慢机 CI
// 一轮 poll 远超预算时的假红由此消除)。驱动器形状与 sync 域
// selfschedule_test.go 同形(两域同形裁决)。

import (
	"testing"
	"time"

	"naslo/internal/errs"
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

func TestSchedulerSelfScheduling(t *testing.T) {
	f := newFixture(t)
	ctx := f.t.Context()

	// dailyAtUtc 00:00: today's slot is always the most recent due one, so
	// the loop's first pass must admit it — no pump, no trigger. Retention
	// keepLast=1 with two pre-seeded points beyond the floor also arms the
	// GC leg of the same pass.
	task := f.createTask("selfdriven", `{"dailyAtUtc":"00:00"}`, `{"keepLast":1}`)
	base := time.Now().Add(-2 * time.Hour)
	seedA := f.seedPoint(task, task.UID+"@manual-seedA", "", base)
	seedB := f.seedPoint(task, task.UID+"@manual-seedB", "", base.Add(time.Minute))

	// 虚拟轮驱动(naslo-oz49):poll 节律交由测试按轮推进,等待时长与
	// 墙钟无关(PollInterval 配置对虚拟钟不生效,形状保留)。
	clock := newManualLoopClock()
	f.svc.clock = clock

	if err := f.svc.Start(ctx); err != nil {
		t.Fatalf("Start: %v", err)
	}

	// The slot run appears, lands, and consumes the window — by itself
	// (虚拟推进:每轮 poll 完成后观察一次;原 deadline 轮询的语义不变)。
	runKey := ""
	if !clock.stepUntil(t, 64, func() bool {
		got, err := GetTask(ctx, f.db, task.UID)
		if err != nil {
			t.Fatal(err)
		}
		if got.LastScheduledSlot != "" {
			runKey = RunKeyForSlot(task.UID, got.LastScheduledSlot)
			return true
		}
		return false
	}) {
		t.Fatal("the scheduler never admitted the due slot (self-scheduling broken)")
	}
	f.waitPointSucceeded(runKey)
	if engine := f.engine; engine.captureCount() != 1 {
		t.Fatalf("captures = %d, want 1", engine.captureCount())
	}

	// The window stays consumed: 10 more completed polls, nothing re-fires
	// (唯一 slot 补一次,绝不回放积压,绝不 success-ack 重跑;已知轮数
	// 即证据,原「150ms ≥10 polls at 15ms」的墙钟比例假设退役,naslo-oz49).
	clock.driveRounds(t, 10)
	if f.engine.captureCount() != 1 {
		t.Fatalf("slot re-fired: captures = %d, want 1", f.engine.captureCount())
	}

	// The GC leg also fired by itself: with keepLast=1 the floor is the
	// freshest point (the slot run landed last), so BOTH pre-seeded points
	// were candidates — collected without any manual submit (虚拟推进,
	// 原 deadline 轮询的语义不变).
	clock.stepUntil(t, 64, func() bool {
		points, err := PointsByTask(ctx, f.db, task.UID)
		if err != nil {
			t.Fatal(err)
		}
		removed := 0
		for _, p := range points {
			if p.State == PointStateRemoved {
				removed++
			}
		}
		return removed == 2
	})
	assertRemoved(t, f, seedA)
	assertRemoved(t, f, seedB)

	// The ledger end state: exactly the slot point stays (the floor), the
	// two collected seeds stay as REMOVED history (只增不删).
	points, err := PointsByTask(ctx, f.db, task.UID)
	if err != nil {
		t.Fatal(err)
	}
	active, removedCount := 0, 0
	for _, p := range points {
		switch p.State {
		case PointStateActive:
			active++
		case PointStateRemoved:
			removedCount++
		}
	}
	if active != 1 || removedCount != 2 {
		t.Fatalf("ledger end state: active=%d removed=%d (want 1 active, 2 removed)", active, removedCount)
	}

	f.svc.Stop() // clean stop: the loop exits before the runner teardown
}

func TestSchedulerManualTaskNeverSelfSchedules(t *testing.T) {
	f := newFixture(t)
	f.createTask("manualonly", `{}`, `{"keepLast":1}`)

	clock := newManualLoopClock()
	f.svc.clock = clock
	if err := f.svc.Start(f.t.Context()); err != nil {
		t.Fatalf("Start: %v", err)
	}
	// 确定性已知轮数(原「120ms ≥8 polls」的墙钟比例假设,naslo-oz49)。
	clock.driveRounds(t, 10)
	if f.engine.captureCount() != 0 {
		t.Fatalf("manual schedule self-fired: %d captures", f.engine.captureCount())
	}
	tasks, err := ListTasks(f.t.Context(), f.db)
	if err != nil || len(tasks) != 1 || tasks[0].LastScheduledSlot != "" {
		t.Fatalf("manual task was scheduled: %+v, %v", tasks, err)
	}
	f.svc.Stop()
}

func TestStartRequiresRegisteredRunner(t *testing.T) {
	f := newFixture(t)
	f2svc, err := NewService(f.db, newFakeEngine(), Config{PollInterval: time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	if err := f2svc.Start(f.t.Context()); !errs.Is(err, errs.CodeInternal) {
		t.Fatalf("Start without RegisterKinds = %v, want typed INTERNAL", err)
	}
}
