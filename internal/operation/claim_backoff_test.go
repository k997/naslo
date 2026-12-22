package operation

// naslo-6typ 确定性钉测:claimLoop 空闲写事务的节奏。
//
// claimNext 每次循环迭代都是一个 BEGIN IMMEDIATE 写事务,队列空也一样,
// 所以空闲等待节奏就是空闲写事务速率。旧实现固定 100ms 轮询,空闲时每秒
// 10 次抢唯一写连接与真写者竞争 busy 预算。本测试把 loop 时钟换成可步进
// 的 fake:每收到一次 arm 事件,即证明 loop 完成了一次 claim 尝试(一次空
// 闲写事务)并带着该次等待时长停进了 select;由测试显式开火放行。全程虚
// 拟时间推进 10s,零真实睡眠。

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"naslo/internal/errs"
)

// fakeLoopTimer is one loop-wait timer the test can fire explicitly. The
// fire channel is buffered(1): a fire landing before the loop reaches its
// select is retained, never lost, and never blocks the test.
type fakeLoopTimer struct {
	c    chan time.Time
	once sync.Once
}

func (t *fakeLoopTimer) C() <-chan time.Time { return t.c }
func (t *fakeLoopTimer) Stop()               {} // abandoned waits (wake/ctx paths) hold no resources
func (t *fakeLoopTimer) fire() {
	t.once.Do(func() { t.c <- time.Time{} })
}

// fakeLoopClock is the steppable claim-loop clock. Every newTimer announces
// its delay on armed (buffered 1, drop on full): under the test's strict
// receive-then-fire protocol each announce corresponds to exactly one
// completed claim attempt — the loop cannot finish a second claim without
// the test firing the parked timer or sending a wake, both test-driven.
type fakeLoopClock struct {
	armed chan time.Duration
	mu    sync.Mutex
	last  *fakeLoopTimer
}

func newFakeLoopClock() *fakeLoopClock {
	return &fakeLoopClock{armed: make(chan time.Duration, 1)}
}

func (c *fakeLoopClock) newTimer(d time.Duration) loopTimer {
	t := &fakeLoopTimer{c: make(chan time.Time, 1)}
	c.mu.Lock()
	c.last = t
	c.mu.Unlock()
	select {
	case c.armed <- d:
	default:
	}
	return t
}

// fireLast fires the most recently armed timer. The read shares newTimer's
// mutex: claimLoop 调 newTimer 写 last 与测试 goroutine 读 last 是真实的
// 并发对(-race 实证),receive-then-fire 协议只保证时序(last 在 arm 事件
// 之后才被读),不提供内存可见性——锁是可见性的来源,不是可有可无的
// 装饰。
func (c *fakeLoopClock) fireLast() {
	c.mu.Lock()
	t := c.last
	c.mu.Unlock()
	t.fire()
}

// waitClaimParked waits for one completed idle claim attempt (one idle
// write transaction) and returns the delay the loop parked with.
func waitClaimParked(t *testing.T, clk *fakeLoopClock) time.Duration {
	t.Helper()
	select {
	case d := <-clk.armed:
		return d
	case <-time.After(8 * time.Second):
		t.Fatal("claim loop did not park on the fake clock (no arm event)")
		return 0
	}
}

// TestClaimLoopIdleBackoffPacesWriteTransactions pins the 空闲退隐
// (naslo-6typ): after consecutive empty claims the idle wait doubles from
// pollInterval up to maxPollInterval, so 10 idle seconds cost a handful of
// write transactions instead of the flat poll's ~100; a wake claims
// immediately and resets the rhythm to the floor (wake 到达必须立即重置
// 轮询节奏 — the dispatch guarantee rides the wake channel, never the
// backoff curve).
func TestClaimLoopIdleBackoffPacesWriteTransactions(t *testing.T) {
	ctx := context.Background()
	r, _, _ := newTestRunner(t)
	clk := newFakeLoopClock()
	r.clock = clk
	r.Register("idle", RecoveryRerun, func(ctx context.Context, op Operation) (json.RawMessage, error) {
		return okResult(), nil
	})
	if err := r.Start(ctx); err != nil {
		t.Fatalf("start: %v", err)
	}
	defer r.Stop(context.Background())

	// Drive 10s of virtual idle time: each (receive arm, fire) round
	// releases exactly one parked loop iteration = one empty-claim write tx.
	var delays []time.Duration
	elapsed := time.Duration(0)
	for elapsed < 10*time.Second {
		d := waitClaimParked(t, clk)
		delays = append(delays, d)
		clk.fireLast()
		elapsed += d
	}

	// (a) The backoff curve: first idle round polls at the floor, each
	// further round doubles, capped at maxPollInterval.
	want := []time.Duration{
		100 * time.Millisecond,
		200 * time.Millisecond,
		400 * time.Millisecond,
		800 * time.Millisecond,
		1 * time.Second, // 1600 capped
		1 * time.Second,
	}
	for i, w := range want {
		if delays[i] != w {
			t.Fatalf("idle round %d armed %v, want %v (full curve: %v)", i+1, delays[i], w, delays)
		}
	}

	// (b) The budget: 10 idle seconds cost a bounded number of BEGIN
	// IMMEDIATE write transactions. The flat 100ms poll this replaces costs
	// ~100; the capped doubling costs ~13.
	if len(delays) > 20 {
		t.Fatalf("idle claim write transactions in 10 virtual seconds = %d, want <= 20 (flat 100ms poll costs ~100)", len(delays))
	}

	// Drain the arm buffered by the last fire's re-arm (the claim it reports
	// happened at virtual time >10s, outside the counted window): the strict
	// receive-then-fire protocol requires the buffer empty before the wake
	// phase, or the drop-on-full announce would swallow the post-wake arm.
	if d := waitClaimParked(t, clk); d != maxPollInterval {
		t.Fatalf("pending re-arm after the window = %v, want the cap %v", d, maxPollInterval)
	}

	// (c) Wake immediacy + rhythm reset: the loop is parked on a capped 1s
	// timer; Submit wakes it and the operation must claim WITHOUT any timer
	// fire (a new arm event arriving proves the wake path ran, since only a
	// test fire or a wake can release the parked select). The next idle
	// round must report the floor again — the backoff count was reset.
	op, err := r.Submit(ctx, New{Kind: "idle", Target: "pool6typ", Subject: "usr-op-test"})
	if err != nil {
		t.Fatalf("submit: %v", err)
	}
	waitForTerminal(t, r, op.ID)
	if d := waitClaimParked(t, clk); d != pollInterval {
		t.Fatalf("first idle round after a wake armed %v, want the floor %v (wake must reset the backoff rhythm)", d, pollInterval)
	}
	clk.fireLast() // release the loop back to a clean parked state for Stop
}

// deletePoisonRow removes the poison row so the next claim round is healthy
// again (empty claim, not a failure): the fail streak's reset is observable
// only through a round that succeeds.
func deletePoisonRow(t *testing.T, r *Runner) {
	t.Helper()
	ctx := context.Background()
	err := r.store.db.Mutate(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `DELETE FROM operations WHERE id = 'op-poison-domains'`)
		return err
	})
	if err != nil {
		t.Fatalf("delete poison row: %v", err)
	}
}

// TestClaimLoopErrorBackoffPacesFailedClaims pins the 失败退避 (naslo-93be):
// a failing write path must not retry at the flat 100ms floor — the old error
// path's pause() polled the single write connection at 10Hz through every
// deterministic failure (poison row, disk IO), flooding the log and the busy
// budget. The failure wait reuses the idle backoff shape (naslo-6typ): floor
// → doubling → cap, all through the injectable clock seam; a healthy round
// resets the streak, so a claim path that works pays no backoff inheritance.
// The injected failure is the claim_rollback poison row (deterministic, in
// transaction): claimNext rolls back every round, the loop retries forever.
func TestClaimLoopErrorBackoffPacesFailedClaims(t *testing.T) {
	ctx := context.Background()
	r, _, _ := newTestRunner(t)
	clk := newFakeLoopClock()
	r.clock = clk
	r.Register("poisonkind", RecoveryRerun, func(ctx context.Context, op Operation) (json.RawMessage, error) {
		return okResult(), nil
	})
	if err := r.Start(ctx); err != nil {
		t.Fatalf("start: %v", err)
	}
	defer r.Stop(context.Background())

	// Positive evidence the error path runs: the claim-failure log line.
	lb := &lockedBuffer{}
	log.SetOutput(lb)
	defer log.SetOutput(os.Stderr)

	// Park the loop on its first IDLE arm BEFORE seeding the failure: the
	// first claim of a fresh runner races the insert (whoever commits first
	// decides round 1), so the poison row goes in only with the loop parked
	// and round 1 proven empty.
	if d := waitClaimParked(t, clk); d != pollInterval {
		t.Fatalf("pre-poison idle arm = %v, want the floor %v", d, pollInterval)
	}
	insertPoisonRow(t, r)
	clk.fireLast()
	want := []time.Duration{
		100 * time.Millisecond,
		200 * time.Millisecond,
		400 * time.Millisecond,
		800 * time.Millisecond,
		maxPollInterval, // 1600ms capped
	}
	for i, w := range want {
		if d := waitClaimParked(t, clk); d != w {
			t.Fatalf("error round %d armed %v, want %v (doubling from the floor, capped at %v)",
				i+1, d, w, maxPollInterval)
		}
		clk.fireLast()
	}
	if n := strings.Count(lb.String(), "claim failed"); n < len(want) {
		t.Fatalf("claim-failure log lines = %d, want >= %d (the error path must have run every round); log = %q",
			n, len(want), lb.String())
	}

	// The last asserted fire always buys one more error round (the poison
	// row is still in, and every round that sees it rolls back): receive
	// that re-arm BEFORE removing the poison row, so "parked on the capped
	// error timer" is an established fact, not a race. 满载翻红机制
	// (naslo-b7sb): without this receive, deletePoisonRow races the post-
	// fire claim — under load the claim lands first (another capped error
	// round), its 1s arm sits in the armed buffer, and the healthy round's
	// 200ms announce is then dropped (buffer full, drop-on-full); the test
	// read the stale 1s and failed exactly as the full-tree -race run did
	// ("first healthy round ... armed 1s, want 200ms"). Receive-then-act
	// makes the state transition deterministic on any machine.
	if d := waitClaimParked(t, clk); d != maxPollInterval {
		t.Fatalf("post-streak re-arm = %v, want the cap %v (the loop must be parked on the error timer before the poison row is removed)", d, maxPollInterval)
	}

	// The fail streak must not leak into healthy rounds, in BOTH directions.
	// Now parked on the capped error timer: remove the poison row and fire —
	// the next round is a healthy empty claim whose wait comes from the idle
	// streak alone (idle was 1 before the failures, so the floor-then-double
	// curve resumes at 200ms; a leak of the fail count into the idle wait
	// would arm the 1s cap). Then re-seed the failure: the next error round
	// must start a FRESH streak at the floor (100ms), not resume the dead
	// streak's cap — 正常 claim 路径不回退.
	deletePoisonRow(t, r)
	clk.fireLast()
	if d := waitClaimParked(t, clk); d != 200*time.Millisecond {
		t.Fatalf("first healthy round after the fail streak armed %v, want 200ms (the idle curve resumed from its own count, the fail streak contributed nothing)", d)
	}
	clk.fireLast() // round 8: empty again, parks idle — irrelevant to the streak under test
	waitClaimParked(t, clk)
	insertPoisonRow(t, r)
	clk.fireLast()
	if d := waitClaimParked(t, clk); d != pollInterval {
		t.Fatalf("first failure after a healthy round armed %v, want the floor %v (healthy rounds reset the fail streak)", d, pollInterval)
	}
	// The loop is parked on the fresh error timer; deferred Stop releases it
	// through the shutdown arm of the same select.
}

// TestClaimErrorDelayTerminalCap pins the two error curves and their
// classification (naslo-93be, 纪律 6): transient-shaped failures (busy,
// contention, poison rows) cap at the idle cap, failures carrying the
// TERMINAL retry class — mapWriteErr routes every SQLITE_IOERR_* to
// INTERNAL/TERMINAL, deterministically — keep doubling up to the longer
// claim-error cap: they may self-heal only at the storage layer, so the loop
// paces liveness (recovery notice, shutdown responsiveness), never a retry
// invite at the contention cap.
func TestClaimErrorDelayTerminalCap(t *testing.T) {
	// Transient shape: floor, doubling, capped at maxPollInterval.
	for i, want := range []time.Duration{
		100 * time.Millisecond,
		200 * time.Millisecond,
		400 * time.Millisecond,
		800 * time.Millisecond,
		maxPollInterval,
		maxPollInterval,
	} {
		if got := claimErrorDelay(i+1, false); got != want {
			t.Fatalf("transient claimErrorDelay(%d) = %v, want %v", i+1, got, want)
		}
	}
	// Terminal shape: same doubling, the longer cap.
	for i, want := range []time.Duration{
		100 * time.Millisecond,
		200 * time.Millisecond,
		400 * time.Millisecond,
		800 * time.Millisecond,
		1600 * time.Millisecond,
		3200 * time.Millisecond,
		6400 * time.Millisecond,
		12800 * time.Millisecond,
		25600 * time.Millisecond,
		maxClaimErrorPollInterval, // 51200ms capped
		maxClaimErrorPollInterval,
	} {
		if got := claimErrorDelay(i+1, true); got != want {
			t.Fatalf("terminal claimErrorDelay(%d) = %v, want %v", i+1, got, want)
		}
	}

	// Classification: only TERMINAL retry-class errors are terminal — the
	// deterministic IO mapping (INTERNAL) says so; busy (SERVER_BUSY,
	// RETRY_READ) and untyped errors (poison rows) are not.
	ioErr := errs.E(errs.CodeInternal, "database i/o error: boom")
	if !claimErrTerminal(ioErr) {
		t.Fatal("INTERNAL/TERMINAL error classified non-terminal")
	}
	if !claimErrTerminal(fmt.Errorf("sqlite: write rolled back: %w", ioErr)) {
		t.Fatal("wrapped INTERNAL error classified non-terminal (errors.As must unwrap)")
	}
	if claimErrTerminal(errs.E(errs.CodeServerBusy, "database busy")) {
		t.Fatal("SERVER_BUSY/RETRY_READ error classified terminal")
	}
	if claimErrTerminal(fmt.Errorf("json: cannot unmarshal number into Go struct field")) {
		t.Fatal("untyped error classified terminal")
	}
	if claimErrTerminal(nil) {
		t.Fatal("nil error classified terminal")
	}
}
