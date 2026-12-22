package system

// maintenance.go — 维护/自检/升级的日程宿主(naslo-uty.9,architecture.md
// §10「内部日程用于……维护、自检和更新,只触发明确领域任务;执行、观察
// 和恢复继续归各领域」「同一任务同一日程槽至多提交一次,上轮仍运行或
// 未决时不得重叠执行」)。
//
// 与 sync(beq)/protection(lrj.2)宿主同族语义:有界轮询发现到期 slot、
// 运行后消费窗口(单调 CAS,绝不 success-ack)、错过最多补 1 次。本宿主
// 的两个领域特有裁决:
//
//   - 执行归领域:宿主经 handlers 注册表把到期任务交给「明确领域任务」
//     入口(按 kind 注册,装配注入);v1 无注册 handler 的到期任务诚实
//     NO_HANDLER——消费窗口并记日志(确定性配置失败不重试,与「未注册
//     渠道记录诚实 EXPIRED」「确定性校验失败直接报告」同族;窗口消费
//     防止每轮空转)。
//   - 资源错峰:任务可声明 resource_key(同一资源,如同一存储池);同
//     资源同轮至多派发一个,按登记顺序轮转(§10 资源错峰;v1 消费方是
//     uty.8 自检与后续维护任务)。
//
// 重叠禁止(§10「上轮仍运行或未决时不得重叠执行」)由运行中守卫兑现:
// 同一任务在 handler 返回前绝不二次派发;被守卫让开的窗口保持未消费,
// 下一有界轮询重试(占用不烧窗口,与 sync 占用围栏 busy 不消费同形)。

import (
	"context"
	"database/sql"
	"fmt"
	"log"
	"strings"
	"sync"
	"time"
	"unicode"

	"naslo/internal/errs"
	"naslo/internal/ids"
	"naslo/internal/jsonx"
	"naslo/internal/sqlite"
	"naslo/internal/sqlite/opdb"
)

// 三类任务的封闭词汇(DDL v027 与 Go 双侧钉死;§10 点名的三类)。
const (
	KindMaintenance = "MAINTENANCE"
	KindSelftest    = "SELFTEST"
	KindUpdate      = "UPDATE"
)

// validKind 是 kind 词汇的单点判定(注册与读回复验共用)。
func validKind(k string) bool {
	switch k {
	case KindMaintenance, KindSelftest, KindUpdate:
		return true
	}
	return false
}

// 任务字段上界(与 v027 DDL 分工:DDL 钉长度兜底,语义校验单点在此)。
const (
	maxTaskNameLen        = 128
	maxTaskResourceKeyLen = 128
)

// Task 是一条已登记的日程任务。
type Task struct {
	// ID 是对外寻址的铸 uid("mt-" 前缀)。
	ID string
	// Kind 是三类词汇之一(KindMaintenance/KindSelftest/KindUpdate)。
	Kind string
	// Name 是用户可读任务名。
	Name string
	// Schedule 是可执行日程词汇(零值 = 手动,永不自排)。
	Schedule Schedule
	// ResourceKey 是资源错峰分组键('' = 不参与错峰)。
	ResourceKey string
	// LastScheduledSlot 是最近已消费的调度窗口('' = 从未消费)。
	LastScheduledSlot string
	// CreatedAt/UpdatedAt 是定宽时间事实(由服务端时钟落)。
	CreatedAt time.Time
	UpdatedAt time.Time
}

// TaskHandler 是领域任务入口的最小形状:宿主把到期任务交给自己 kind
// 注册的 handler;返回 state 标签(进宿主日志,执行语义归领域)与 error。
// 错误语义(§10「可证明未派发的暂时忙碌可在后续检查重试」):
//   - typed OPERATION_IN_PROGRESS = 占用(上轮未决/资源在途):窗口
//     保持未消费,下一轮重试;
//   - 其他 error = 基础设施故障:同样不消费,记日志,轮照常跑;
//   - nil = 已派发完成:消费窗口(结果如何由领域自己观察/恢复,
//     宿主绝不 success-ack)。
type TaskHandler func(ctx context.Context, task Task) (string, error)

// AddTask 登记一条日程任务:词汇校验单点在此,uid/时间服务端铸造。
// 形状违规 typed SCHEMA_INVALID,不落半行。
func AddTask(ctx context.Context, db ControlDB, now time.Time, kind, name string, schedule Schedule, resourceKey string) (Task, error) {
	if !validKind(kind) {
		return Task{}, errs.E(errs.CodeSchemaInvalid,
			"maintenance task kind must be MAINTENANCE, SELFTEST, or UPDATE", "kind", kind)
	}
	if strings.TrimSpace(name) == "" {
		return Task{}, errs.E(errs.CodeSchemaInvalid, "maintenance task name is required")
	}
	if len(name) > maxTaskNameLen {
		return Task{}, errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("maintenance task name exceeds %d characters", maxTaskNameLen), "name", name)
	}
	if strings.ContainsFunc(name, unicode.IsControl) {
		return Task{}, errs.E(errs.CodeSchemaInvalid, "maintenance task name contains control characters")
	}
	if len(resourceKey) > maxTaskResourceKeyLen {
		return Task{}, errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("maintenance task resource key exceeds %d characters", maxTaskResourceKeyLen))
	}
	if strings.ContainsFunc(resourceKey, unicode.IsControl) {
		return Task{}, errs.E(errs.CodeSchemaInvalid, "maintenance task resource key contains control characters")
	}
	if err := schedule.Validate(); err != nil {
		return Task{}, err
	}
	id := ids.NewUID("mt-")
	ts := now.UTC()
	scheduleJSON, err := jsonx.CanonicalJSON(schedule)
	if err != nil {
		return Task{}, fmt.Errorf("system: encode maintenance schedule: %w", err)
	}
	err = db.Mutate(ctx, func(tx *sql.Tx) error {
		n, err := opdb.New(tx).InsertMaintenanceTask(ctx, opdb.InsertMaintenanceTaskParams{
			ID: id, Kind: kind, Name: name, ScheduleJson: string(scheduleJSON), ResourceKey: resourceKey,
			CreatedAt: jsonx.FormatTime(ts), UpdatedAt: jsonx.FormatTime(ts),
		})
		if err != nil {
			return err
		}
		// RowsAffected 两段式(纪律 2):n!=1 的落库不是成功。
		if n != 1 {
			return errs.E(errs.CodeInternal,
				fmt.Sprintf("system: maintenance task insert affected %d rows, want 1", n))
		}
		return nil
	})
	if err != nil {
		return Task{}, fmt.Errorf("system: add maintenance task: %w", err)
	}
	return Task{
		ID: id, Kind: kind, Name: name, Schedule: schedule,
		ResourceKey: resourceKey, LastScheduledSlot: "",
		CreatedAt: ts, UpdatedAt: ts,
	}, nil
}

// UnregisterTask 注销一条日程任务(删除登记;已派发的执行归领域,
// 不随注销回滚)。未知 id typed NOT_FOUND。
func UnregisterTask(ctx context.Context, db ControlDB, id string) error {
	return db.Mutate(ctx, func(tx *sql.Tx) error {
		n, err := opdb.New(tx).DeleteMaintenanceTask(ctx, id)
		if err != nil {
			return fmt.Errorf("system: unregister maintenance task: %w", err)
		}
		if n != 1 {
			return errs.E(errs.CodeNotFound, "system: maintenance task not found", "id", id)
		}
		return nil
	})
}

// ListTasks 回全部已登记任务,登记顺序(created_at, id);空表 = 空
// 切片。存储词汇在 Go 侧复验(读路径防线,与 v027 CHECK 双层):
// 不可解释的 kind/日程/消费事实让整轮读失败——登记行被直接写坏是
// 装配/存储事实破坏,绝不静默跳过一条坏行继续(v021 同族裁决:坏行
// 记日志跳过只适用于「一行之坏不拖死整轮」的装载,这里 kind/schedule
// 是任务的存在性本身,读不出正确语义就是存储破坏)。
func ListTasks(ctx context.Context, db ControlDB) ([]Task, error) {
	var out []Task
	err := db.Read(ctx, func(q sqlite.Querier) error {
		rows, err := opdb.New(sqlite.ReadOnly{Querier: q}).ListMaintenanceTasks(ctx)
		if err != nil {
			return fmt.Errorf("system: query maintenance tasks: %w", err)
		}
		for _, row := range rows {
			t := Task{
				ID: row.ID, Kind: row.Kind, Name: row.Name, ResourceKey: row.ResourceKey,
				LastScheduledSlot: row.LastScheduledSlot,
			}
			if !validKind(t.Kind) {
				return errs.E(errs.CodeSchemaInvalid,
					"system: stored maintenance task kind is outside the vocabulary", "id", t.ID, "kind", t.Kind)
			}
			if !slotIsWellFormed(t.LastScheduledSlot) {
				return errs.E(errs.CodeSchemaInvalid,
					"system: stored maintenance task slot is malformed", "id", t.ID)
			}
			schedule, err := ParseSchedule([]byte(row.ScheduleJson))
			if err != nil {
				return fmt.Errorf("system: parse stored schedule for %s: %w", t.ID, err)
			}
			t.Schedule = schedule
			if t.CreatedAt, err = jsonx.ParseTime(row.CreatedAt); err != nil {
				return fmt.Errorf("system: task %s created_at %q is not canonical: %w", t.ID, row.CreatedAt, err)
			}
			if t.UpdatedAt, err = jsonx.ParseTime(row.UpdatedAt); err != nil {
				return fmt.Errorf("system: task %s updated_at %q is not canonical: %w", t.ID, row.UpdatedAt, err)
			}
			out = append(out, t)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// BoundedRequeueWindow 是宿主的 requeue 上限(有界轮询是上限纪律,
// 与 sync 宿主同界:消费后继续有界轮询盯下一个 slot,绝不
// success-ack)。
const BoundedRequeueWindow = 60 * time.Second

// DefaultMaintenancePoll 是生产有界轮询(≤ BoundedRequeueWindow)。
const DefaultMaintenancePoll = 30 * time.Second

// MaintenanceSchedulerConfig 配置宿主循环。
type MaintenanceSchedulerConfig struct {
	// PollInterval 是有界轮询;0/负值 → DefaultMaintenancePoll,超过
	// BoundedRequeueWindow 被归一下压。
	PollInterval time.Duration
}

// MaintenanceScheduler 是三类任务的日程宿主循环。Start/Stop 独占;
// 其余方法并发安全。
type MaintenanceScheduler struct {
	db       ControlDB
	handlers map[string]TaskHandler
	poll     time.Duration
	clock    func() time.Time

	mu       sync.Mutex
	inflight map[string]bool
	cancel   context.CancelFunc
	done     chan struct{}
	started  bool

	// onSlotConsumed 是测试缝(sync 同型):消费事务提交后在调度
	// goroutine 回调,携带任务 id、消费的 slot 与 CAS 结果。测试用它
	// 等待「窗口已消费」这一真实就绪信号。必须在 Start 前赋值;生产恒 nil。
	onSlotConsumed func(id, slot string, consumed bool)
}

// NewMaintenanceScheduler 构造日程宿主。db 必填、handlers 必填
// (可为空注册表——v1 尚无领域消费方,到期任务诚实 NO_HANDLER;空
// map 与 nil 区分:传 nil 是缺接线,构造期拒绝)。clock nil → time.Now。
func NewMaintenanceScheduler(db ControlDB, handlers map[string]TaskHandler, cfg MaintenanceSchedulerConfig, clock func() time.Time) (*MaintenanceScheduler, error) {
	if db == nil {
		return nil, errs.E(errs.CodeInternal, "system: maintenance scheduler requires a control database")
	}
	if handlers == nil {
		return nil, errs.E(errs.CodeInternal, "system: maintenance scheduler requires a handler registry (empty map = no domain wired, honest; nil = missing wiring)")
	}
	for kind := range handlers {
		if !validKind(kind) {
			return nil, errs.E(errs.CodeSchemaInvalid,
				"system: handler registered for outside kind vocabulary", "kind", kind)
		}
	}
	poll := cfg.PollInterval
	if poll <= 0 {
		poll = DefaultMaintenancePoll
	} else if poll > BoundedRequeueWindow {
		poll = BoundedRequeueWindow
	}
	if clock == nil {
		clock = time.Now
	}
	cloned := make(map[string]TaskHandler, len(handlers))
	for k, h := range handlers {
		cloned[k] = h
	}
	return &MaintenanceScheduler{
		db: db, handlers: cloned, poll: poll, clock: clock,
		inflight: make(map[string]bool),
	}, nil
}

// Start 启动宿主循环(重复 Start 是接线错误,typed 拒绝)。
func (s *MaintenanceScheduler) Start(ctx context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.started {
		return errs.E(errs.CodeInternal, "system: maintenance scheduler already started")
	}
	loopCtx, cancel := context.WithCancel(ctx)
	s.cancel = cancel
	s.done = make(chan struct{})
	s.started = true
	go s.loop(loopCtx)
	return nil
}

// Stop 结束循环并等待。运行中的 handler 是任务领域的生命周期,
// 不是循环的——停循环绝不中断派发中的任务。
func (s *MaintenanceScheduler) Stop() {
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

// loop 是宿主 goroutine:有界轮询永远盯下一个 slot(绝不 success-ack)。
func (s *MaintenanceScheduler) loop(ctx context.Context) {
	defer close(s.done)
	for {
		if err := s.RunOnce(ctx, s.clock()); err != nil {
			log.Printf("system: maintenance pass skipped: %v", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(s.poll):
		}
	}
}

// RunOnce 直驱一轮:装载任务,逐任务做到期判定→错峰→重叠守卫→
// 派发→消费。单任务的基础设施失败只记日志,绝不拖死整轮(循环要在
// 任何单个任务的坏日子里活着)。now 由调用方给(测试注入时钟;
// 循环传 s.clock())。
func (s *MaintenanceScheduler) RunOnce(ctx context.Context, now time.Time) error {
	tasks, err := ListTasks(ctx, s.db)
	if err != nil {
		return err
	}
	staggered := make(map[string]bool)
	for _, t := range tasks {
		if err := s.dispatch(ctx, t, now, staggered); err != nil {
			log.Printf("system: maintenance task %s scheduling pass: %v", t.ID, err)
		}
	}
	return nil
}

// dispatch 对一条任务做完整一轮准入。返回 error 只用于「本任务这轮
// 没跑成」的记日志;绝不因单任务失败中断整轮。
func (s *MaintenanceScheduler) dispatch(ctx context.Context, t Task, now time.Time, staggered map[string]bool) error {
	if t.Schedule.Manual() {
		return nil // 手动任务永不自排
	}
	slot, due := t.Schedule.LatestDueSlot(now)
	if !due || !(t.LastScheduledSlot < slot) {
		return nil // 无到期窗口,或最近到期窗口已消费(单调:旧 slot 永不回放)
	}
	// 资源错峰:同非空键每轮至多派发一个(按登记顺序;ListTasks 的
	// created_at,id 序就是登记序)。被让开的一方窗口保持未消费,下一
	// 轮自然轮到它——错峰是轮间轮转,不是丢窗口。
	if t.ResourceKey != "" {
		if staggered[t.ResourceKey] {
			log.Printf("system: maintenance task %s deferred to next pass: resource %q already dispatched this pass",
				t.ID, t.ResourceKey)
			return nil
		}
		staggered[t.ResourceKey] = true
	}
	// 重叠禁止:上轮仍运行时本轮不派发(窗口保持未消费,下一轮重试)。
	s.mu.Lock()
	if s.inflight[t.ID] {
		s.mu.Unlock()
		log.Printf("system: maintenance task %s slot %s deferred: previous pass still running", t.ID, slot)
		return nil
	}
	s.inflight[t.ID] = true
	s.mu.Unlock()
	release := func() {
		s.mu.Lock()
		delete(s.inflight, t.ID)
		s.mu.Unlock()
	}

	handler, ok := s.handlers[t.Kind]
	if !ok {
		release()
		// 诚实 NO_HANDLER:确定性配置缺失,消费窗口 + 记日志,不每轮
		// 空转(与 sync 未注册渠道的 EXPIRED 同族——重试不会自愈的
		// 状态不烧轮询预算)。
		consumed, err := consumeMaintenanceSlot(ctx, s.db, t.ID, slot, now)
		if err != nil {
			return err
		}
		if s.onSlotConsumed != nil {
			s.onSlotConsumed(t.ID, slot, consumed)
		}
		log.Printf("system: maintenance task %s kind %s slot %s: no handler registered, window consumed (deterministic wiring gap)",
			t.ID, t.Kind, slot)
		return nil
	}
	state, err := handler(ctx, t)
	release()
	if err != nil {
		if errs.Is(err, errs.CodeOperationInProgress) {
			// 占用围栏的 ordinary 应答:窗口保持未消费,下一轮重试
			// (占用绝不烧窗口)。
			log.Printf("system: maintenance task %s slot %s deferred: in progress", t.ID, slot)
			return nil
		}
		// 基础设施故障:同样不消费,上抛给 RunOnce 记日志。
		return fmt.Errorf("system: maintenance task %s dispatch: %w", t.ID, err)
	}

	consumed, err := consumeMaintenanceSlot(ctx, s.db, t.ID, slot, now)
	if err != nil {
		return err
	}
	if s.onSlotConsumed != nil {
		s.onSlotConsumed(t.ID, slot, consumed)
	}
	// 消费与结果解耦(绝不 success-ack):state 标签进日志,执行/观察/
	// 恢复归领域;窗口消费=「这一窗已派发过」。updated_at 用本轮 now
	// (时钟由调用方注入,宿主从不偷读 wall clock)。
	log.Printf("system: maintenance task %s slot %s dispatched (%s), consumed=%v",
		t.ID, slot, state, consumed)
	return nil
}

// consumeMaintenanceSlot 记录调度窗口消费事实:单调 CAS(last < slot)。
// 布尔报告本次调用是否消费了窗口;false = 已消费/过期(重放或输掉的
// 准入竞争——正确结局,绝不折叠成无声,调用方记日志)。
func consumeMaintenanceSlot(ctx context.Context, db ControlDB, id, slot string, now time.Time) (bool, error) {
	consumed := false
	err := db.Mutate(ctx, func(tx *sql.Tx) error {
		n, err := opdb.New(tx).ConsumeMaintenanceSlotCAS(ctx, opdb.ConsumeMaintenanceSlotCASParams{
			Slot: slot, UpdatedAt: jsonx.FormatTime(now.UTC()), ID: id,
		})
		if err != nil {
			return err
		}
		if n > 1 {
			return errs.E(errs.CodeInternal,
				fmt.Sprintf("system: consume maintenance slot affected %d rows, want at most 1", n))
		}
		consumed = n == 1
		return nil
	})
	if err != nil {
		return false, err
	}
	return consumed, nil
}
