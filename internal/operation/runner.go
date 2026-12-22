package operation

// 进程内 runner:注册 handler(kind→func),提交持久化后立即触发执行
// (唤醒通道 + 兜底轮询,不依赖一次可能丢失的唤醒,architecture.md §9),
// 启动时全非终态清点(NX-0554:NonTerminalStates 三类都要覆盖,不许
// hand-picked 子集),取消经 ctx 协作传播,与 handler 终态的竞态由
// store 层的 CAS 收敛为"先落库的终态赢"。
//
// 生命周期:NewRunner → Register(所有 kind)→ Start(boot 清点 +
// claim loop)→ Submit/Confirm/Cancel → Stop(取消 loop、等在途 handler)。
// 并发:所有方法可并发调用;每在途操作一个 goroutine + cancel func,在途
// handler 数受 maxInflightHandlers 闸限(排队不认领,naslo-rabf),状态写
// 全部经单写入口串行化,无共享可变内存态。

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"runtime/debug"
	"sync"
	"time"

	"naslo/internal/errs"
	"naslo/internal/events"
	"naslo/internal/jsonx"
	"naslo/internal/sqlite"
)

// Handler executes one operation of a registered kind. It must observe ctx
// cancellation (the cancel channel: cooperative exit with ctx.Err()). The
// result is business facts the framework stores verbatim (valid JSON, nil
// = "null"); a non-nil error fails the operation with the error message.
type Handler func(ctx context.Context, op Operation) (json.RawMessage, error)

// Recovery declares what boot may do with a RUNNING row of this kind
// (architecture.md §9 恢复表:可以证明未派发或安全续做→按声明恢复;
// 无法确定→interrupted).
type Recovery int

const (
	// RecoveryUnknown: no recovery capability declared; a running row of
	// this kind is sealed interrupted (result unknown, keep occupancy).
	RecoveryUnknown Recovery = iota
	// RecoveryRerun: the handler is safe to re-run from params (idempotent
	// side effects).
	RecoveryRerun
	// RecoveryResume: the handler resumes from its own persisted evidence.
	RecoveryResume
)

type registryEntry struct {
	handler  Handler
	recovery Recovery
}

// Runner is the in-process operation executor. Create with NewRunner,
// Register every kind, then Start. All methods are safe for concurrent use.
type Runner struct {
	store *Store
	bus   *events.Bus

	mu      sync.Mutex
	entries map[string]registryEntry
	running bool
	runCtx  context.Context
	stop    context.CancelFunc
	wake    chan struct{}

	// slots is the dispatch gate (naslo-rabf, maxInflightHandlers): the claim
	// loop takes one slot BEFORE claiming and the handler's goroutine returns
	// it after its terminal lands, so a requeue flood stays queued instead of
	// stampeding into unbounded parallel handlers (§9 排队不认领).
	slots chan struct{}

	inflightMu sync.Mutex
	cancels    map[string]context.CancelFunc
	requested  map[string]bool // user cancel requested for a running operation

	// clock builds the claim loop's idle-wait timers (loopClock seam,
	// naslo-6typ). Tests swap it before Start; production keeps the
	// default real clock.
	clock loopClock

	// onFlightRelease 是回滚释放缝(naslo-6tbiy):回滚分支调用 cancel 后
	// 以 regID 回调——「回滚必释」的断言缝。生产装配为 nil(零开销);
	// 测试据此收集释放事实,替代对 cancelCtx 未导出 children 映射的反射
	// 读(该读与环的每次 claim 尝试的驱动级子 ctx 写在 -race 下无解)。
	onFlightRelease func(id string)

	wg sync.WaitGroup
}

// pollInterval is the fallback claim poll floor: the wake channel makes
// dispatch immediate, the poll guarantees liveness when a wake is lost (a
// buffer-full wake cannot drop a queued row on the floor).
const pollInterval = 100 * time.Millisecond

// maxPollInterval caps the idle claim poll backoff (naslo-6typ): every loop
// iteration is a BEGIN IMMEDIATE write transaction even when the queue is
// empty, so a flat poll hammers the single write connection ten times a
// second while idle, competing with real writers for the busy budget. The
// wake channel is the dispatch path; the poll only recovers a lost wake, so
// the idle wait grows from pollInterval up to this cap and any wake resets
// it to the floor — a lost wake now costs at most one cap of dispatch
// delay, never a missed row.
const maxPollInterval = time.Second

// idlePollDelay returns the wait after an idle round: the first consecutive
// empty claim polls at pollInterval, each further empty round doubles the
// wait, capped at maxPollInterval. The count resets on every wake and on
// every successful claim, so dispatch that rides the wake channel is never
// delayed by the backoff rhythm.
func idlePollDelay(idleRounds int) time.Duration {
	return backoffDelay(idleRounds, pollInterval, maxPollInterval)
}

// backoffDelay is the shared backoff curve: the first round waits at the
// floor, each further consecutive round doubles, capped at maxWait.
func backoffDelay(rounds int, floor, maxWait time.Duration) time.Duration {
	d := floor
	for i := 1; i < rounds && d < maxWait; i++ {
		d *= 2
	}
	if d > maxWait {
		d = maxWait
	}
	return d
}

// maxClaimErrorPollInterval caps the claim-failure backoff for failures
// carrying the TERMINAL retry class (naslo-93be): mapWriteErr has already
// classified them deterministic (every SQLITE_IOERR_* → INTERNAL/TERMINAL,
// 纪律 6), so the loop only paces liveness — noticing storage recovery and
// staying responsive to shutdown — never a retry invite. Transient-shaped
// failures (busy, contention, poison rows) keep the idle cap.
const maxClaimErrorPollInterval = 30 * time.Second

// claimErrorDelay returns the wait after the n-th consecutive failed claim
// round: the same doubling shape as idlePollDelay from the floor, capped at
// maxPollInterval for transient-shaped failures and at
// maxClaimErrorPollInterval for TERMINAL-class ones.
func claimErrorDelay(failRounds int, terminal bool) time.Duration {
	maxWait := maxPollInterval
	if terminal {
		maxWait = maxClaimErrorPollInterval
	}
	return backoffDelay(failRounds, pollInterval, maxWait)
}

// claimErrTerminal reports whether a claim failure carries the TERMINAL
// retry class: mapWriteErr routes deterministic write-path faults (disk-level
// i/o) there, and "可能自愈" (busy) must not share one retry rhythm with
// "永不自愈" (dead disk) — the terminal curve alone would let a busy write
// pool starve dispatch for 30s at a time.
func claimErrTerminal(err error) bool {
	if err == nil {
		return false
	}
	var e *errs.Error
	if !errors.As(err, &e) {
		return false
	}
	return e.Code.RetryClass() == errs.Terminal
}

// loopTimer is the one timer face the claim loop waits on; loopClock builds
// them. This seam is the injectable-clock anchor for the idle-backoff pin
// test (naslo-6typ): the test drives virtual time through it, so the loop's
// only idle wait must flow through this interface, never a bare time.After.
// Production wires defaultLoopClock (time.NewTimer verbatim).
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

// maxInflightHandlers bounds how many claimed handlers this process executes
// at once (naslo-rabf). architecture.md §9: 不同目标可并行,批量工作控制并发
// 并让出公共持久化资源 — different targets still run in parallel, but a boot
// reconcile that requeues a flood of declared-recovery rows must not
// stampede every handler into unbounded parallelism on a NAS-class box.
const maxInflightHandlers = 4

// NewRunner builds a Runner over the opened control database. bus may be
// nil (events are best-effort hints, architecture.md §9).
func NewRunner(db *sqlite.DB, bus *events.Bus) *Runner {
	return &Runner{
		store:     NewStore(db),
		bus:       bus,
		entries:   make(map[string]registryEntry),
		wake:      make(chan struct{}, 1),
		slots:     make(chan struct{}, maxInflightHandlers),
		cancels:   make(map[string]context.CancelFunc),
		requested: make(map[string]bool),
		clock:     defaultLoopClock{},
	}
}

// Register declares the handler and recovery policy for one kind. Duplicate
// registration is a programmer error and panics at wiring time.
func (r *Runner) Register(kind string, recovery Recovery, h Handler) {
	if h == nil {
		panic("operation: nil handler for kind " + kind)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, dup := r.entries[kind]; dup {
		panic("operation: duplicate handler registration for kind " + kind)
	}
	r.entries[kind] = registryEntry{handler: h, recovery: recovery}
}

func (r *Runner) lookup(kind string) (registryEntry, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	e, ok := r.entries[kind]
	return e, ok
}

// Start runs boot reconciliation (the full non-terminal sweep, NX-0554)
// and launches the claim loop. The loop's ctx is derived from ctx; Stop
// ends it.
func (r *Runner) Start(ctx context.Context) error {
	r.mu.Lock()
	if r.running {
		r.mu.Unlock()
		return errs.E(errs.CodeInternal, "operation: runner already started")
	}
	r.runCtx, r.stop = context.WithCancel(ctx)
	r.running = true
	r.mu.Unlock()

	if _, err := r.Reconcile(ctx); err != nil {
		r.Stop(context.Background())
		return err
	}
	r.wg.Add(1)
	go r.claimLoop()
	return nil
}

// Stop ends the claim loop and waits for in-flight handlers. Cooperative
// handlers observe r.runCtx cancellation and write their own terminal state
// (the terminal CAS runs on a detached ctx so shutdown cannot orphan a
// running row). The wait is bounded by ctx (naslo-b3d2): a handler that
// ignores the observe-ctx contract, or a terminal write queued behind a
// fenced backup window, must not wedge process shutdown. When ctx is done
// Stop honestly reports how many handlers are still in flight and returns
// with running cleared — it never fabricates completion for the open rows.
func (r *Runner) Stop(ctx context.Context) {
	r.mu.Lock()
	if !r.running {
		r.mu.Unlock()
		return
	}
	r.stop()
	r.mu.Unlock()

	waitDone := make(chan struct{})
	go func() {
		r.wg.Wait()
		close(waitDone)
	}()
	select {
	case <-waitDone:
	case <-ctx.Done():
		// Honest report only: the flight registry counts the claimed-but-
		// not-yet-terminal handlers this process still owes a row; their
		// goroutines keep running and the rows stay open for boot
		// reconcile to seal. Nothing here marks them done.
		r.inflightMu.Lock()
		n := len(r.cancels)
		r.inflightMu.Unlock()
		log.Printf("operation: Stop ctx done (%v) with %d handler(s) still in flight; their rows stay open (no completion fabricated)",
			ctx.Err(), n)
	}
	r.mu.Lock()
	r.running = false
	r.mu.Unlock()
}

// Submit persists a new operation (single-writer transaction: idempotency
// replay, occupancy fence, insert queued) and wakes the runner for
// immediate in-process dispatch.
func (r *Runner) Submit(ctx context.Context, n New) (Operation, error) {
	op, err := r.store.Create(ctx, n)
	if err != nil {
		return Operation{}, err
	}
	r.publish(op)
	r.wakeNow()
	return op, nil
}

// Confirm records the confirmation fact of a DANGEROUS operation and, in
// the same logical change, drives it toward execution: the store CAS flips
// PENDING→CONFIRMED (the only fact that makes the claim dispatch it), and
// this method wakes the claim loop — 批准路径与执行路径同一变更落地,
// no confirm-with-no-dispatcher wiring gap (NX-0501).
func (r *Runner) Confirm(ctx context.Context, id string) (Operation, error) {
	return r.ConfirmWith(ctx, id, nil)
}

// ConfirmWith runs a domain audit hook atomically with the first confirmation.
// A hook failure leaves the operation pending and prevents dispatch.
func (r *Runner) ConfirmWith(ctx context.Context, id string, hook ConfirmationHook) (Operation, error) {
	op, changed, err := r.store.ConfirmWith(ctx, id, hook)
	if err != nil {
		return Operation{}, err
	}
	// Terminal first: a closed operation refuses confirm (state.go). The
	// CAS may have recorded CONFIRMED (a PENDING row cancelled concurrently);
	// that fact is harmless — the operation itself stays closed.
	if op.State.Terminal() {
		return Operation{}, errs.E(errs.CodeDependencyBlocked,
			"operation "+id+" is terminal ("+string(op.State)+"); confirmation refused")
	}
	if !changed {
		switch op.Confirm {
		case ConfirmConfirmed:
			return op, nil // replay: already confirmed, idempotent
		case ConfirmNotRequired:
			return Operation{}, errs.E(errs.CodeSchemaInvalid,
				"operation "+id+" is NORMAL; confirmation does not apply")
		default:
			return op, nil
		}
	}
	r.publish(op)
	r.wakeNow()
	return op, nil
}

// Cancel requests cancellation of a non-terminal operation:
//   - queued/interrupted: CAS straight to cancelled (能当场完成的当场完成);
//   - running: signals the handler's ctx (cooperative exit). 取消是请求,
//     取消完成由 handler 退出时的终态 CAS 落定;若 handler 已先落终态,
//     那一条赢(先落库的终态赢)。
//
// Terminal operations refuse with DEPENDENCY_BLOCKED.
func (r *Runner) Cancel(ctx context.Context, id string) (Operation, error) {
	op, err := r.store.Get(ctx, id)
	if err != nil {
		return Operation{}, err
	}
	if op.State.Terminal() {
		return Operation{}, errs.E(errs.CodeDependencyBlocked,
			"operation "+id+" is terminal ("+string(op.State)+"); cancellation refused")
	}
	if op.State == StateRunning {
		if r.requestCancel(id) {
			return op, nil // cancellation is a request; terminal lands on handler exit
		}
		// Not in this process's flight (crash-leftover running row, or it
		// finished between the read and the lookup).
		latest, err := r.store.Get(ctx, id)
		if err != nil {
			return Operation{}, err
		}
		if latest.State == StateRunning {
			return Operation{}, errs.E(errs.CodeOperationUncertain,
				"operation "+id+" is running outside this process; cancellation outcome is unknown")
		}
		if latest.State.Terminal() {
			// The handler committed its terminal between our read and the
			// flight lookup: first terminal wins, cancel arrives late —
			// accepted as a no-op reporting the actual row. Never feed a
			// terminal state into CancelFrom (its guard is a programming-
			// error contract, not this race's answer).
			return latest, nil
		}
		op = latest
	}
	updated, won, err := r.store.CancelFrom(ctx, id, op.State, "cancelled by request")
	if err != nil {
		return Operation{}, err
	}
	if !won {
		// Lost the race against a concurrent transition. The first committed
		// terminal (or a re-queue) wins; report the actual row. One exception
		// (naslo-85uk): the racer was THIS process's claim (queued→running).
		// The claim registers its flight before the commit, so a running row
		// here is in-process and the cancellation must be delivered to that
		// flight, not dropped on a 409 — Replan clients re-derive and
		// resubmit, they do not blindly retry, so the request would be lost
		// and the operation would run to completion.
		latest, err2 := r.store.Get(ctx, id)
		if err2 != nil {
			return Operation{}, err2
		}
		if latest.State.Terminal() {
			return latest, nil
		}
		if latest.State == StateRunning && r.requestCancel(id) {
			return latest, nil // cancellation requested; terminal lands on handler exit
		}
		// naslo-x18j: requestCancel found no flight. execute's defer
		// unregisters a flight only AFTER its terminal commit, so an
		// in-process running row whose flight is gone has already landed
		// terminal between the re-read above and the signal — a fast
		// handler winning the race answers a late cancel, never a 409
		// whose message still claims "state running". Re-read once more:
		// terminal → report it (late cancel = accepted no-op). Still
		// running → no flight means nobody in this process owns the row
		// (crash leftover, another claimer) and the conflict answer
		// stands for the row it actually shows.
		latest, err3 := r.store.Get(ctx, id)
		if err3 != nil {
			return Operation{}, err3
		}
		if latest.State.Terminal() {
			return latest, nil
		}
		return Operation{}, errs.E(errs.CodeVersionConflict,
			"operation "+id+" moved concurrently (state "+string(latest.State)+"); retry cancel")
	}
	r.publish(updated)
	return updated, nil
}

func (r *Runner) requestCancel(id string) bool {
	r.inflightMu.Lock()
	defer r.inflightMu.Unlock()
	cancel, ok := r.cancels[id]
	if !ok {
		return false
	}
	r.requested[id] = true
	cancel()
	return true
}

// SetProgress records progress for a running operation, pinned to the claim
// cycle the handler was dispatched in (Operation.ClaimEpoch; naslo-t9rc). A
// refused write (won=false) means the row left that cycle — recycled or
// terminal — and is a logged no-op, never a handler failure.
func (r *Runner) SetProgress(ctx context.Context, id string, claimEpoch, done, total int64) error {
	won, err := r.store.SetProgress(ctx, id, claimEpoch, done, total)
	if err != nil {
		return err
	}
	if !won {
		log.Printf("operation: progress update on %s ignored (not running at claim epoch %d)", id, claimEpoch)
	}
	return nil
}

// Settle resolves an interrupted operation from re-observed evidence:
// succeeded/failed with a result, or re-queued — the re-queue re-runs the
// operation, so it is accepted only when the kind's registration declares a
// recovery capability (architecture.md §9 恢复表 "按该任务声明的恢复能力继续
// 原工作"); an unregistered kind or one declaring RecoveryUnknown refuses
// with typed UNSUPPORTED and keeps its interrupted occupancy (a result-
// unknown row is never re-executed on the caller's word alone, and an
// unregistered kind would only loop claim→interrupted). Only interrupted
// rows are settled; anything else is refused with a typed conflict
// (liveness: every state names who ends it).
func (r *Runner) Settle(ctx context.Context, id string, to State, result json.RawMessage, message string) (Operation, error) {
	switch to {
	case StateSucceeded, StateFailed, StateQueued:
	default:
		return Operation{}, errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("operation: settle target %q is not reachable from interrupted", to))
	}
	op, err := r.store.Get(ctx, id)
	if err != nil {
		return Operation{}, err
	}
	if op.State != StateInterrupted {
		return Operation{}, errs.E(errs.CodeDependencyBlocked,
			fmt.Sprintf("operation %s is %s; only interrupted operations settle", id, op.State))
	}
	if to == StateQueued {
		entry, registered := r.lookup(op.Kind)
		if !registered || entry.recovery == RecoveryUnknown {
			return Operation{}, errs.E(errs.CodeUnsupported,
				fmt.Sprintf("operation %s: kind %q declares no recovery capability; settle to queued refused (settle succeeded/failed/cancelled instead)", id, op.Kind))
		}
	}
	var updated Operation
	var won bool
	if to == StateQueued {
		updated, won, err = r.store.RequeueFrom(ctx, id, StateInterrupted)
	} else {
		updated, won, err = r.store.SettleFromInterrupted(ctx, id, to, result, message)
	}
	if err != nil {
		return Operation{}, err
	}
	if !won {
		latest, err2 := r.store.Get(ctx, id)
		if err2 != nil {
			return Operation{}, err2
		}
		return Operation{}, errs.E(errs.CodeVersionConflict,
			"operation "+id+" moved concurrently (state "+string(latest.State)+"); settle refused")
	}
	r.publish(updated)
	if to == StateQueued {
		r.wakeNow()
	}
	return updated, nil
}

// Get loads one operation by id.
func (r *Runner) Get(ctx context.Context, id string) (Operation, error) {
	return r.store.Get(ctx, id)
}

// ListNonTerminal returns every non-terminal operation (boot/audit surface).
func (r *Runner) ListNonTerminal(ctx context.Context) ([]Operation, error) {
	return r.store.ListNonTerminal(ctx)
}

// ReconcileReport counts the boot sweep's dispositions.
type ReconcileReport struct {
	KeptQueued      int // queued of a registered kind: re-dispatched by the loop
	RequeuedRunning int // running of a declared-safe kind: → queued (NX-0554)
	Interrupted     int // queued unregistered / running undeclared: → interrupted
	KeptInterrupted int // interrupted: 保留占用,等待显式结算
}

// Reconcile is the boot full non-terminal sweep (NX-0554): it enumerates
// every row in every NonTerminalStates() class — a hand-picked subset is
// the wedge that keeps a target occupied across restarts.
//
//	queued  + registered kind      → stays queued (未派发,重排: loop dispatches)
//	queued  + unregistered kind    → interrupted (永不能执行,结果不明封存)
//	running + recovery declared    → queued (按声明恢复重排)
//	running + no declaration       → interrupted (无法确定是否产生效果)
//	interrupted                    → kept (保留占用,等观察/用户结算)
func (r *Runner) Reconcile(ctx context.Context) (ReconcileReport, error) {
	var report ReconcileReport
	ops, err := r.store.ListNonTerminal(ctx)
	if err != nil {
		return report, err
	}
	for _, op := range ops {
		entry, registered := r.lookup(op.Kind)
		switch op.State {
		case StateQueued:
			if !registered {
				updated, won, err := r.store.InterruptFrom(ctx, op.ID, StateQueued,
					fmt.Sprintf("kind %q has no registered handler; it can never execute", op.Kind))
				if err != nil {
					return report, err
				}
				if won {
					report.Interrupted++
					r.publish(updated)
				}
			}
			// registered: stays queued, the claim loop re-dispatches it
		case StateRunning:
			if registered && entry.recovery != RecoveryUnknown {
				updated, won, err := r.store.RequeueFrom(ctx, op.ID, StateRunning)
				if err != nil {
					return report, err
				}
				if won {
					report.RequeuedRunning++
					r.publish(updated)
				}
			} else {
				updated, won, err := r.store.InterruptFrom(ctx, op.ID, StateRunning,
					fmt.Sprintf("process died mid-execution of kind %q; no recovery capability declared, result unknown", op.Kind))
				if err != nil {
					return report, err
				}
				if won {
					report.Interrupted++
					r.publish(updated)
				}
			}
		case StateInterrupted:
			report.KeptInterrupted++
		}
	}
	return report, nil
}

func (r *Runner) claimLoop() {
	defer r.wg.Done()
	// idle counts consecutive empty claims and paces the fallback poll
	// (naslo-6typ): every loop iteration is a BEGIN IMMEDIATE write
	// transaction, so an idle loop must not hold the floor rate forever. A
	// wake or a successful claim resets it — dispatch immediacy rides the
	// wake channel, never the backoff curve.
	idle := 0
	// fails counts consecutive FAILED claims (naslo-93be): the error path
	// rides the same backoff shape as the idle path instead of a flat 100ms
	// retry — a deterministic write-path failure must not hold the single
	// write connection at 10Hz. A healthy round (claim or empty poll) or a
	// wake resets the streak.
	fails := 0
	for {
		// Dispatch gate (naslo-rabf): hold a slot before claiming, 排队不认领 —
		// a row this process cannot execute yet honestly stays queued (a
		// claimed-but-waiting row would lie running, and a crash mid-wait
		// would seal never-started handlers interrupted as result-unknown).
		// §9: 不同目标可并行,批量工作控制并发 — cross-target parallelism up
		// to maxInflightHandlers, never more.
		select {
		case r.slots <- struct{}{}:
		case <-r.runCtx.Done():
			return
		}
		// Register the flight INSIDE the claim transaction, before the
		// queued→running commit (store.claimNext register hook): a cancel
		// that races the commit can never observe a running row with no
		// registered flight. A map write after claimNext returns cannot
		// close that window — the commit is the row's visibility point, and
		// scheduling pressure can stretch the commit→write gap arbitrarily
		// (that gap made in-process running rows look "running outside
		// this process" → OPERATION_UNCERTAIN, and the resulting test
		// abort path leaked an uncancelled handler goroutine).
		var regID string
		var runCtx context.Context
		var cancel context.CancelFunc
		op, claimed, err := r.store.claimNext(r.runCtx, func(id string) {
			regID = id
			runCtx, cancel = context.WithCancel(r.runCtx)
			r.inflightMu.Lock()
			r.cancels[id] = cancel
			r.inflightMu.Unlock()
		})
		if regID != "" && (err != nil || !claimed) {
			// The claim transaction rolled back: the row never became
			// running, so drop the flight entry (a stale entry would
			// intercept queued-path cancels) and release the ctx — an
			// uncancelled WithCancel child stays pinned on r.runCtx
			// until Stop, one leaked node per rolled-back claim
			// (claim_rollback_test.go pins the release).
			if cancel != nil {
				cancel()
			}
			r.inflightMu.Lock()
			delete(r.cancels, regID)
			r.inflightMu.Unlock()
			if r.onFlightRelease != nil {
				r.onFlightRelease(regID)
			}
		}
		if err != nil {
			r.releaseSlot()
			if r.runCtx.Err() != nil {
				return // stopping
			}
			// Claim-failure backoff (naslo-93be): log, then wait through the
			// clock seam with the doubling curve — floor for the first
			// failure, capped at maxPollInterval for transient-shaped faults
			// (busy, contention) and at the longer maxClaimErrorPollInterval
			// for TERMINAL-class ones (mapWriteErr's deterministic
			// SQLITE_IOERR_* family), which also say so in the log (纪律 6:
			// deterministic failures are never retried at the floor rate).
			// A wake breaks the wait and resets the streak: dispatch
			// immediacy rides the wake channel, never the backoff curve.
			fails++
			if terminal := claimErrTerminal(err); terminal {
				log.Printf("operation: claim failed (deterministic class; backing off capped at %s): %v",
					maxClaimErrorPollInterval, err)
			} else {
				log.Printf("operation: claim failed: %v", err)
			}
			t := r.clock.newTimer(claimErrorDelay(fails, claimErrTerminal(err)))
			select {
			case <-r.runCtx.Done():
				t.Stop()
				return
			case <-r.wake:
				t.Stop()
				fails = 0 // wake resets the rhythm to the floor
			case <-t.C():
			}
			continue
		}
		fails = 0 // the round was healthy: the next failure starts from the floor
		if !claimed {
			r.releaseSlot()
			idle++
			// Idle wait through the clock seam (naslo-6typ): every arm is
			// one completed empty-claim write transaction; the wait grows
			// with the idle streak up to maxPollInterval. The wake arm of
			// this select is the dispatch path — it fires at once and
			// resets idle below, so a queued row never waits out the
			// backoff that a lost wake would need.
			t := r.clock.newTimer(idlePollDelay(idle))
			select {
			case <-r.runCtx.Done():
				t.Stop()
				return
			case <-r.wake:
				t.Stop()
				idle = 0 // wake resets the rhythm to the floor
			case <-t.C():
			}
			continue
		}
		idle = 0      // a claim landed: the next idle stretch starts from the floor
		r.publish(op) // queued→running is a committed state change
		r.wg.Add(1)
		go r.execute(op, runCtx, cancel) // owns the slot; releases it in its defer
	}
}

// releaseSlot returns one dispatch slot. The claim loop parked on the gate
// unblocks through plain channel semantics the moment capacity frees — no
// wake token here: a wake before the claim-failure backoff pause would turn
// the transient-error path into a busy spin against the write pool.
func (r *Runner) releaseSlot() {
	<-r.slots
}

// execute runs one claimed handler and lands the terminal state. The
// terminal decision order: a user cancel request (取消请求被 handler
// 观察到) wins over a late handler success; handler error → failed;
// otherwise succeeded. All three converge on the same CAS from running —
// the cancel-vs-completion race is decided by which UPDATE commits first.
func (r *Runner) execute(op Operation, ctx context.Context, cancel context.CancelFunc) {
	defer r.wg.Done()
	// The claim loop registered this flight synchronously with the
	// queued→running commit; unregister here, after the terminal write. The
	// dispatch slot returns last: the operation occupies it until its
	// terminal is committed, so a terminal write queued behind a fenced
	// window still counts against the gate (naslo-rabf).
	defer func() {
		r.inflightMu.Lock()
		delete(r.cancels, op.ID)
		delete(r.requested, op.ID)
		r.inflightMu.Unlock()
		cancel()
		r.releaseSlot()
	}()

	entry, ok := r.lookup(op.Kind)
	if !ok {
		// Kind unregistered between claim and dispatch: cannot run; seal
		// as interrupted (result unknown, keeps occupancy for settlement).
		// Same claimed-cycle epoch pin as land (naslo-ggxo).
		dctx, dcancel := r.detached()
		defer dcancel()
		updated, won, err := r.store.InterruptRunningAtClaimEpoch(dctx, op.ID, op.ClaimEpoch,
			fmt.Sprintf("kind %q has no registered handler; it can never execute", op.Kind))
		if err != nil {
			log.Printf("operation: interrupt %s: %v", op.ID, err)
			return
		}
		if won {
			r.publish(updated)
		}
		return
	}

	result, err, panicked, panicMsg := r.runHandler(op, entry, ctx)

	r.inflightMu.Lock()
	cancelRequested := r.requested[op.ID]
	r.inflightMu.Unlock()

	// Terminal decision. Order matters: a panicked handler seals
	// interrupted first (a panic mid-effect leaves the effect unproven —
	// same occupancy as any interrupted row, §9 恢复表「无法确定是否产生
	// 效果」); a handler released by runner shutdown is result-unknown →
	// interrupted, never a fabricated terminal — and this outranks a user
	// cancel request that landed in the same flight (naslo-f1zhx): the
	// handler cannot tell which signal cancelled its ctx, so its return is
	// not a safe-stop proof and §9 forbids releasing occupancy because of
	// 「取消请求、重启或超时」 combined; a user cancel request otherwise
	// wins over a late handler success (取消请求被 handler 观察到, the
	// handler returned at its own safe-stop point); handler error →
	// failed; anything else → succeeded. Every branch CASes from running,
	// so the first committed state wins (RowsAffected 二选一).
	switch {
	case panicked:
		r.land(op, StateInterrupted, nil, panicMsg)
	case ctx.Err() != nil && r.runCtx.Err() != nil:
		r.land(op, StateInterrupted, nil,
			"runner stopped while handler was in flight; effect cannot be proven, result unknown")
	case cancelRequested:
		// The handler may have run to completion and returned business
		// facts before the cancel request was observed at the last
		// instant: the state word changes, the facts do not (§9 已发生
		// 的部分保留在结果中) — a valid-JSON result lands with the
		// cancelled state, never fabricated, never dropped.
		if len(result) > 0 && !json.Valid(result) {
			result = nil
		}
		r.land(op, StateCancelled, result, "cancelled on request")
	case err != nil:
		r.land(op, StateFailed, nil, err.Error())
	default:
		if len(result) > 0 && !json.Valid(result) {
			r.land(op, StateFailed, nil, "handler returned invalid JSON result")
			return
		}
		r.land(op, StateSucceeded, result, "")
	}
}

// runHandler executes one handler with panic containment: a domain bug (nil
// deref, failed assertion) must not escalate through the dispatch goroutine
// into whole-process death — every neighbouring facility already contains
// panics (SSE writer, bus fan-out, support bundle); the runner is the one
// place a single domain's bug would take down the entire control plane, all
// in-flight handlers and every SSE stream with it. A panic seals the row
// interrupted (effect unproven, occupancy kept for settlement) while the
// runner keeps dispatching; the stack is logged — the only audit trail for a
// panic that never reaches a terminal state of its own.
func (r *Runner) runHandler(op Operation, entry registryEntry, ctx context.Context) (result []byte, err error, panicked bool, panicMsg string) {
	defer func() {
		if p := recover(); p != nil {
			panicked = true
			panicMsg = fmt.Sprintf("handler %q panicked: %v", op.Kind, p)
			log.Printf("operation: handler for %s panicked: %s\n%s", op.ID, panicMsg, debug.Stack())
		}
	}()
	result, err = entry.handler(ctx, op)
	return result, err, false, ""
}

// land writes the handler's outcome through the store CAS from running.
// interrupted is the one non-terminal outcome (boot/re-observation settles
// it). Both writes are pinned to the CLAIMED cycle's identity (op.ClaimEpoch,
// captured inside the claim transaction): a handler that seals its own row
// interrupted and returns still owes this late write — without the pin, a
// settle-to-queued that re-dispatches the row before the late write commits
// hands the dead cycle's terminal the recycled `running` state on a plate,
// refusing the live cycle's real terminal (naslo-ggxo). The pin is the epoch,
// not the revision: progress reports and confirms bump revision INSIDE one
// claimed cycle, and a revision pin refused those live cycles' real
// terminals (the first draft's regression — restore/external rows wedged
// running). Only the re-claim advances the epoch, so a stale cycle loses by
// construction while its own cycle's writers never do. The write ctx is
// detached from r.runCtx: a handler that finishes during Stop must still
// land its result (终态不可丢) — bounded by the fixed detachedWriteBudget.
func (r *Runner) land(op Operation, to State, result json.RawMessage, message string) {
	ctx, cancel := r.detached()
	defer cancel()
	var updated Operation
	var won bool
	var err error
	if to == StateInterrupted {
		updated, won, err = r.store.InterruptRunningAtClaimEpoch(ctx, op.ID, op.ClaimEpoch, message)
	} else {
		updated, won, err = r.store.FinishFromRunningAtClaimEpoch(ctx, op.ID, op.ClaimEpoch, to, result, message)
	}
	if err != nil {
		log.Printf("operation: terminal write for %s: %v", op.ID, err)
		return
	}
	if !won {
		log.Printf("operation %s: terminal %s refused, row already moved", op.ID, to)
		return
	}
	r.publish(updated)
}

// detachedWriteBudget bounds the detached terminal write. It is the last-
// resort upper bound for landing a terminal state, NOT a mask for a stuck
// write: when it expires the write fails typed (context deadline exceeded),
// the row honestly stays running, and the next boot reconcile seals it
// interrupted. Without it a terminal write queued behind a fenced window
// (BackupFenced/RestoreSnapshot check out the only write connection for the
// whole copy, and busy_timeout governs SQLite-level lock waits, never
// database/sql pool waits) would block forever and cascade into Stop.
// 30s covers every legitimate terminal write (a single-row CAS on a local
// SQLite file) with orders of magnitude to spare.
var detachedWriteBudget = 30 * time.Second

// detached is the bookkeeping ctx: state finalization must survive runner
// shutdown, so it is the runner ctx with cancellation stripped — plus the
// fixed write budget above: the terminal write must not queue forever behind
// a fenced window that holds the only write connection (on expiry the write
// fails typed and the row stays open for boot reconcile; the budget is the
// last-resort cap, never a mask for a stuck write).
func (r *Runner) detached() (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.WithoutCancel(r.runCtx), detachedWriteBudget)
}

func (r *Runner) wakeNow() {
	select {
	case r.wake <- struct{}{}:
	default: // a wake is already queued: one signal covers any number of rows
	}
}

// publish sends the post-commit state-change hint to the event bus.
func (r *Runner) publish(op Operation) {
	if r.bus == nil {
		return
	}
	data, err := jsonx.CanonicalJSON(EventPayload{
		ID:            op.ID,
		Kind:          op.Kind,
		Target:        op.Target,
		State:         op.State,
		ProgressDone:  op.ProgressDone,
		ProgressTotal: op.ProgressTotal,
		Revision:      op.Revision,
	})
	if err != nil {
		log.Printf("operation: encode event for %s: %v", op.ID, err)
		return
	}
	r.bus.Publish(TopicOperation, EventNameChanged, data)
}
