package operation

import (
	"context"
	"encoding/json"
	"fmt"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"naslo/internal/errs"
	"naslo/internal/events"
	"naslo/internal/sqlite"
	"naslo/internal/testutil"
)

func newTestRunner(t *testing.T) (*Runner, *events.Bus, *sqlite.DB) {
	t.Helper()
	db := testutil.OpenControlClone(t)
	bus := events.NewBus(events.BusOptions{})
	return NewRunner(db, bus), bus, db
}

func waitForState(t *testing.T, r *Runner, id string, want State) Operation {
	t.Helper()
	deadline := time.Now().Add(8 * time.Second)
	for {
		op, err := r.Get(context.Background(), id)
		if err != nil {
			t.Fatalf("get %s: %v", id, err)
		}
		if op.State == want {
			return op
		}
		if time.Now().After(deadline) {
			t.Fatalf("operation %s: state %s, want %s (timeout)", id, op.State, want)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func waitForTerminal(t *testing.T, r *Runner, id string) Operation {
	t.Helper()
	deadline := time.Now().Add(8 * time.Second)
	for {
		op, err := r.Get(context.Background(), id)
		if err != nil {
			t.Fatalf("get %s: %v", id, err)
		}
		if op.State.Terminal() {
			return op
		}
		if time.Now().After(deadline) {
			t.Fatalf("operation %s: state %s, want terminal (timeout)", id, op.State)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func okResult() json.RawMessage { return json.RawMessage(`{"ok":true}`) }

// ---------------------------------------------------------------------------
// NX-0554 — boot must enumerate ALL non-terminal classes.
// ---------------------------------------------------------------------------

// TestNX0554_BootFullNonTerminalReconcile pins the boot 全非终态清点:
// every NonTerminalStates() class is swept — queued un-dispatched re-queues,
// running re-queues per the kind's recovery declaration, running without a
// declaration (and queued kinds no handler can run) seal as interrupted, and
// interrupted rows are kept pending settlement. A hand-picked subset (the
// old-repo PREPARED-class wedge: a state invisible to the boot pass keeps
// the target fenced across restarts forever) is exactly what this prevents.
func TestNX0554_BootFullNonTerminalReconcile(t *testing.T) {
	ctx := context.Background()
	r, _, db := newTestRunner(t)
	s := NewStore(db)

	// Meta-pin: the vocabulary itself has all three non-terminal classes,
	// and every class gets a seed row below.
	if got := NonTerminalStates(); len(got) != 3 {
		t.Fatalf("NonTerminalStates() = %v, want queued/running/interrupted", got)
	}

	var executed sync.Map
	var runs atomic.Int64
	r.Register("copy", RecoveryRerun, func(ctx context.Context, op Operation) (json.RawMessage, error) {
		runs.Add(1)
		executed.Store(op.ID, true)
		return okResult(), nil
	})

	// Seed the five crash-leftover shapes: queued+registered, running+
	// registered, queued+unregistered, running+unregistered, interrupted.
	seed := func(id, kind, state string) {
		t.Helper()
		insertRaw(t, s, id, kind, "pool-"+id, state)
	}
	seed("op-q-registered", "copy", "queued")
	seed("op-r-registered", "copy", "running")
	seed("op-q-ghost", "ghost", "queued")
	seed("op-r-ghost", "ghost", "running")
	seed("op-int", "copy", "interrupted")

	report, err := r.Reconcile(ctx)
	if err != nil {
		t.Fatalf("reconcile: %v", err)
	}
	if report.RequeuedRunning != 1 || report.Interrupted != 2 || report.KeptInterrupted != 1 {
		t.Fatalf("reconcile report = %+v, want 1 requeued running / 2 interrupted / 1 kept", report)
	}

	// Seeded non-terminal states were visible to the sweep: the two ghost
	// kinds (unregistered) are sealed; the running "copy" row is back in
	// the queue.
	for id, want := range map[string]State{
		"op-q-registered": StateQueued,
		"op-r-registered": StateQueued,
		"op-q-ghost":      StateInterrupted,
		"op-r-ghost":      StateInterrupted,
		"op-int":          StateInterrupted,
	} {
		op, err := r.Get(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		if op.State != want {
			t.Fatalf("after reconcile %s: state %s, want %s", id, op.State, want)
		}
	}
	intOp, err := r.Get(ctx, "op-int")
	if err != nil {
		t.Fatal(err)
	}
	if intOp.ErrorMessage != "" {
		t.Errorf("kept interrupted %s gained note %q, want untouched", intOp.ID, intOp.ErrorMessage)
	}

	if err := r.Start(ctx); err != nil {
		t.Fatalf("start: %v", err)
	}
	defer r.Stop(ctx)

	// The re-queued rows (queued and running→queued) execute: "重排" means
	// the runner dispatches them, not just the state word.
	for _, id := range []string{"op-q-registered", "op-r-registered"} {
		op := waitForState(t, r, id, StateSucceeded)
		if _, seen := executed.Load(id); !seen {
			t.Fatalf("operation %s reached succeeded without running its handler", id)
		}
		if string(op.Result) != `{"ok":true}` {
			t.Errorf("operation %s result = %s, want {\"ok\":true}", id, op.Result)
		}
	}
	if n := runs.Load(); n != 2 {
		t.Fatalf("handler ran %d times, want exactly the 2 recoverable rows", n)
	}

	// The unregistered kind and the interrupted row stay sealed (they hold
	// their target fences: see TestFenceCountsInterrupted).
	for _, id := range []string{"op-q-ghost", "op-r-ghost", "op-int"} {
		op, err := r.Get(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		if op.State != StateInterrupted {
			t.Fatalf("%s: state %s, want interrupted (kept for settlement)", id, op.State)
		}
	}
	if op, _ := r.Get(ctx, "op-r-ghost"); !strings.Contains(op.ErrorMessage, "no recovery capability declared") {
		t.Errorf("op-r-ghost note = %q, want the recovery-undeclared reason", op.ErrorMessage)
	}
	if op, _ := r.Get(ctx, "op-q-ghost"); !strings.Contains(op.ErrorMessage, "no registered handler") {
		t.Errorf("op-q-ghost note = %q, want the unregistered-kind reason", op.ErrorMessage)
	}
}

// ---------------------------------------------------------------------------
// NX-0501 — the confirm wiring gap: approval must reach execution.
// ---------------------------------------------------------------------------

// TestNX0501_ConfirmWiringGapPinsDispatch pins the 接线断层 discipline
// (old-repo storage_wake/w404: "确认了却 PENDING 永久"): a DANGEROUS
// operation parks at queued+PENDING and the claim path REFUSES to dispatch
// it; Confirm records the fact AND drives the runner to claim it — the
// approval path and the execution path land as one change. The test asserts
// both sides: no dispatch before confirm, dispatch after confirm.
func TestNX0501_ConfirmWiringGapPinsDispatch(t *testing.T) {
	ctx := context.Background()
	r, _, _ := newTestRunner(t)

	var runs atomic.Int64
	r.Register("purge", RecoveryRerun, func(ctx context.Context, op Operation) (json.RawMessage, error) {
		runs.Add(1)
		return json.RawMessage(`{"purged":true}`), nil
	})
	// The loop's clock is swapped before Start so every claim wait arms the
	// steppable clock (naslo-6typ seam): one arm event = one COMPLETED claim
	// attempt, which is how the refusal below is proven to have happened
	// rather than merely not-yet.
	clk := newFakeLoopClock()
	r.clock = clk
	if err := r.Start(ctx); err != nil {
		t.Fatalf("start: %v", err)
	}
	defer r.Stop(ctx)

	op, err := r.Submit(ctx, New{Kind: "purge", Target: "poolP", Danger: DangerDangerous, Subject: "usr-op-test"})
	if err != nil {
		t.Fatalf("submit: %v", err)
	}
	if op.State != StateQueued {
		t.Fatalf("submitted state %s, want queued", op.State)
	}
	if op.Confirm != ConfirmPending {
		t.Fatalf("submitted confirm_state %s, want PENDING", op.Confirm)
	}

	// Claim refuses dispatch — proven as the predicate's behavior, never as
	// "hadn't been scheduled yet" (naslo-ugp2; the 350ms sleep this replaces
	// saw only 2-3 idle beats inside its window, so a lost dispatch could
	// pass vacuously). Two deterministic proofs, zero timing windows:
	//
	// (a) The REAL claim loop provably completed a claim attempt after the
	// submission: the fake clock's arm event fires exactly when the loop
	// parks after one completed claim transaction (the naslo-6typ
	// receive-then-fire protocol). The first arm may predate the submission
	// commit (loop-vs-Submit race), so it is fired and the SECOND arm
	// observed: that attempt started strictly after Submit returned, saw the
	// committed queued+PENDING row, and refused it.
	waitClaimParked(t, clk) // round 1 (may predate the submission)
	clk.fireLast()
	waitClaimParked(t, clk) // round 2: post-submission, refused the PENDING row

	// (b) The refusal is the candidate predicate itself: one synchronous
	// claim through the exact transaction the loop runs must skip the
	// queued+PENDING row (PickClaimCandidateID: confirm_state IN
	// ('NOT_REQUIRED','CONFIRMED')).
	if _, claimed, err := r.store.claimNext(ctx, nil); err != nil {
		t.Fatalf("synchronous claim on queued+PENDING: %v", err)
	} else if claimed {
		t.Fatalf("claim dispatched a queued+PENDING row (candidate predicate lost the confirm pin)")
	}
	if n := runs.Load(); n != 0 {
		t.Fatalf("handler ran %d times while unconfirmed, want 0 (claim must refuse PENDING)", n)
	}
	if got, err := r.Get(ctx, op.ID); err != nil {
		t.Fatal(err)
	} else if got.State != StateQueued || got.Confirm != ConfirmPending {
		t.Fatalf("unconfirmed row: state %s confirm %s, want queued/PENDING", got.State, got.Confirm)
	}

	// Confirm + dispatch is one wiring: after Confirm returns, the runner
	// claims the row (this is the assertion the pre-fix code failed).
	confirmed, err := r.Confirm(ctx, op.ID)
	if err != nil {
		t.Fatalf("confirm: %v", err)
	}
	if confirmed.Confirm != ConfirmConfirmed {
		t.Fatalf("confirm_state after Confirm = %s, want CONFIRMED", confirmed.Confirm)
	}
	final := waitForState(t, r, op.ID, StateSucceeded)
	if n := runs.Load(); n != 1 {
		t.Fatalf("handler ran %d times, want exactly 1", n)
	}
	if string(final.Result) != `{"purged":true}` {
		t.Errorf("result = %s, want {\"purged\":true}", final.Result)
	}

}

// TestConfirmRefusals pins the edges: NORMAL operations refuse confirm
// (no approval is owed), terminal operations refuse confirm (terminal
// refuses cancel and confirm).
func TestConfirmRefusals(t *testing.T) {
	ctx := context.Background()
	r, _, _ := newTestRunner(t) // not started: rows stay queued

	normal, err := r.Submit(ctx, New{Kind: "sync", Target: "poolN", Subject: "usr-op-test"})
	if err != nil {
		t.Fatalf("submit: %v", err)
	}
	if _, err := r.Confirm(ctx, normal.ID); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("confirm NORMAL: err = %v, want SCHEMA_INVALID", err)
	}
	if _, err := r.Cancel(ctx, normal.ID); err != nil {
		t.Fatalf("cancel: %v", err)
	}
	if _, err := r.Confirm(ctx, normal.ID); !errs.Is(err, errs.CodeDependencyBlocked) {
		t.Fatalf("confirm terminal: err = %v, want DEPENDENCY_BLOCKED", err)
	}

	// Confirm is idempotent: a second call on an already-confirmed (still
	// queued, runner not started) operation replays the existing fact.
	dangerous, err := r.Submit(ctx, New{Kind: "sync", Target: "poolD", Danger: DangerDangerous, Subject: "usr-op-test"})
	if err != nil {
		t.Fatalf("submit dangerous: %v", err)
	}
	if _, err := r.Confirm(ctx, dangerous.ID); err != nil {
		t.Fatalf("first confirm: %v", err)
	}
	again, err := r.Confirm(ctx, dangerous.ID)
	if err != nil {
		t.Fatalf("replay confirm: %v", err)
	}
	if again.Confirm != ConfirmConfirmed {
		t.Fatalf("replay confirm_state = %s, want CONFIRMED", again.Confirm)
	}
}

// ---------------------------------------------------------------------------
// NX-0589 — a submitted operation lands a typed terminal, never a
// fabricated pending record.
// ---------------------------------------------------------------------------

// TestNX0589_SynchronousCompletionLandsTerminal pins the old-repo ruling
// ("已提交任务恒记 PENDING = 伪造未执行"): a submitted operation whose
// handler completes synchronously leaves the non-terminal world — it
// reaches succeeded with its result recorded, and the ledger retains no
// pending phantom row for it.
func TestNX0589_SynchronousCompletionLandsTerminal(t *testing.T) {
	ctx := context.Background()
	r, _, _ := newTestRunner(t)
	r.Register("mkdir", RecoveryRerun, func(ctx context.Context, op Operation) (json.RawMessage, error) {
		return json.RawMessage(`{"path":"/tank/album"}`), nil
	})
	if err := r.Start(ctx); err != nil {
		t.Fatalf("start: %v", err)
	}
	defer r.Stop(ctx)

	submitted, err := r.Submit(ctx, New{Kind: "mkdir", Target: "pool1/album", Subject: "usr-op-test"})
	if err != nil {
		t.Fatalf("submit: %v", err)
	}
	if submitted.State != StateQueued {
		t.Fatalf("submitted state %s, want queued", submitted.State)
	}

	// In-process dispatch fires from the submission; the record leaves
	// queued promptly and lands the typed terminal with its result.
	final := waitForState(t, r, submitted.ID, StateSucceeded)
	if string(final.Result) != `{"path":"/tank/album"}` {
		t.Errorf("result = %s, want the handler's business fact", final.Result)
	}
	if final.FinishedAt == "" {
		t.Error("finished_at is empty on a succeeded operation")
	}

	// No phantom remains: the framework's non-terminal view is empty.
	left, err := r.ListNonTerminal(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(left) != 0 {
		t.Fatalf("non-terminal ledger after completion = %+v, want empty", left)
	}
}

// ---------------------------------------------------------------------------
// Cancel closed loop.
// ---------------------------------------------------------------------------

// TestCancelRunningCooperative pins 取消经 ctx 传播: a running handler
// observes cancellation, exits with ctx.Err(), and the row lands cancelled
// with the reason — while the partial result already recorded is kept
// (已发生的部分不清零).
func TestCancelRunningCooperative(t *testing.T) {
	ctx := context.Background()
	r, _, _ := newTestRunner(t)
	gate := make(chan struct{})
	r.Register("copy", RecoveryRerun, func(ctx context.Context, op Operation) (json.RawMessage, error) {
		// Prove partial progress: recorded mid-flight, never zeroed by cancel.
		if err := r.SetProgress(ctx, op.ID, op.ClaimEpoch, 7, 10); err != nil {
			t.Errorf("progress: %v", err)
		}
		close(gate)
		<-ctx.Done()
		return nil, ctx.Err()
	})
	if err := r.Start(ctx); err != nil {
		t.Fatalf("start: %v", err)
	}
	defer r.Stop(ctx)

	op, err := r.Submit(ctx, New{Kind: "copy", Target: "poolC", Subject: "usr-op-test"})
	if err != nil {
		t.Fatalf("submit: %v", err)
	}
	<-gate // handler is inside the run
	waitForState(t, r, op.ID, StateRunning)

	if _, err := r.Cancel(ctx, op.ID); err != nil {
		t.Fatalf("cancel: %v", err)
	}
	final := waitForState(t, r, op.ID, StateCancelled)
	if final.ErrorMessage != "cancelled on request" {
		t.Errorf("cancel note = %q, want \"cancelled on request\"", final.ErrorMessage)
	}
	if final.FinishedAt == "" {
		t.Error("finished_at is empty on a cancelled operation")
	}
	// Progress (what was proven) survives the cancel; result stays unset.
	if final.ProgressDone != 7 || final.ProgressTotal != 10 {
		t.Errorf("progress after cancel = %d/%d, want 7/10 preserved", final.ProgressDone, final.ProgressTotal)
	}
	if string(final.Result) != "null" {
		t.Errorf("result after cancel = %s, want null preserved", final.Result)
	}
}

// TestCancelRaceFirstTerminalWins pins the 必胜 race: cancel and the
// handler's terminal write collide on the same CAS slot from 'running';
// exactly one UPDATE can commit first (RowsAffected 二选一). Every
// iteration must end in exactly one stable terminal state from the legal
// pair, the handler runs exactly once, and once terminal, the row is
// immutable (late cancel refused; state never flips). Stable under -race.
func TestCancelRaceFirstTerminalWins(t *testing.T) {
	ctx := context.Background()
	r, _, _ := newTestRunner(t)
	var mu sync.Mutex
	gates := make(map[string]chan struct{})
	var runs atomic.Int64
	r.Register("race", RecoveryRerun, func(ctx context.Context, op Operation) (json.RawMessage, error) {
		runs.Add(1)
		mu.Lock()
		g := gates[op.Target]
		mu.Unlock()
		// Gate release AND ctx cancellation both release the handler: a
		// blocking `<-g` with no ctx case is uncancelable, so any test
		// abort (t.Fatalf) between "running" and "gate closed" leaves a
		// handler goroutine parked forever and defer's r.Stop hangs on
		// wg.Wait for the full go-test timeout.
		select {
		case <-g: // the test releases the handler...
		case <-ctx.Done(): // ...runner shutdown releases it too
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err() // ...while cancel races in
		default:
			return okResult(), nil
		}
	})
	if err := r.Start(ctx); err != nil {
		t.Fatalf("start: %v", err)
	}
	defer r.Stop(ctx)

	const iterations = 24
	for i := 0; i < iterations; i++ {
		target := fmt.Sprintf("poolR-%d", i)
		// Register the gate BEFORE Submit. Submit wakes the claim loop,
		// which spawns the handler goroutine; if the gate were registered
		// after Submit, the handler could read the map first, get a nil
		// channel, and block on `<-g` forever under load (Stop then hangs
		// on wg.Wait for the full go-test timeout). Keyed by target — known
		// before Submit; the handler goroutine cannot exist before the row
		// is inserted, so this write happens-before every handler read.
		gate := make(chan struct{})
		mu.Lock()
		gates[target] = gate
		mu.Unlock()
		op, err := r.Submit(ctx, New{Kind: "race", Target: target, Subject: "usr-op-test"})
		if err != nil {
			t.Fatalf("iter %d submit: %v", i, err)
		}
		waitForState(t, r, op.ID, StateRunning)

		var wg sync.WaitGroup
		wg.Add(2)
		var cancelErr error
		go func() {
			defer wg.Done()
			_, cancelErr = r.Cancel(ctx, op.ID)
		}()
		go func() {
			defer wg.Done()
			close(gate)
		}()
		wg.Wait()

		final := waitForTerminal(t, r, op.ID)
		if final.State != StateCancelled && final.State != StateSucceeded {
			t.Fatalf("iter %d: final state %s, want cancelled|succeeded", i, final.State)
		}
		// The race arbiter: Cancel's ctx signal and the handler's terminal
		// CAS collide on the single running→terminal slot. Cancel is
		// accepted while the row is running; DEPENDENCY_BLOCKED is the
		// legal answer when the handler's terminal committed first — and
		// then the state must be succeeded. No third outcome is admissible.
		if cancelErr != nil {
			if !errs.Is(cancelErr, errs.CodeDependencyBlocked) {
				t.Fatalf("iter %d: Cancel() = %v, want accepted or DEPENDENCY_BLOCKED", i, cancelErr)
			}
			if final.State != StateSucceeded {
				t.Fatalf("iter %d: cancel refused as terminal, state %s, want succeeded", i, final.State)
			}
		}
		// Terminal is immutable: cancel now refuses, state never flips.
		if _, err := r.Cancel(ctx, op.ID); !errs.Is(err, errs.CodeDependencyBlocked) {
			t.Fatalf("iter %d: cancel on terminal = %v, want DEPENDENCY_BLOCKED", i, err)
		}
		second, err := r.Get(ctx, op.ID)
		if err != nil {
			t.Fatal(err)
		}
		if second.State != final.State {
			t.Fatalf("iter %d: state flipped %s → %s after terminal", i, final.State, second.State)
		}
	}
	if n := runs.Load(); n != iterations {
		t.Fatalf("handler ran %d times, want exactly %d (one per submission)", n, iterations)
	}
}

// TestCancelQueuedCompletesOnTheSpot pins 能当场完成的当场完成: a queued
// operation (no runner started → nobody claims it) cancels straight to
// cancelled, no intermediate state.
func TestCancelQueuedCompletesOnTheSpot(t *testing.T) {
	ctx := context.Background()
	r, _, _ := newTestRunner(t) // not started
	op, err := r.Submit(ctx, New{Kind: "sync", Target: "poolQ", Subject: "usr-op-test"})
	if err != nil {
		t.Fatalf("submit: %v", err)
	}
	if op.State != StateQueued {
		t.Fatalf("state %s, want queued", op.State)
	}
	cancelled, err := r.Cancel(ctx, op.ID)
	if err != nil {
		t.Fatalf("cancel: %v", err)
	}
	if cancelled.State != StateCancelled {
		t.Fatalf("cancel result %s, want cancelled", cancelled.State)
	}
}

// TestCancelUnknownOperation pins the typed NOT_FOUND on cancel.
func TestCancelUnknownOperation(t *testing.T) {
	ctx := context.Background()
	r, _, _ := newTestRunner(t)
	if _, err := r.Cancel(ctx, "op-missing"); !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("cancel missing: err = %v, want NOT_FOUND", err)
	}
}

// waitForGoroutineWithFrames polls process goroutine stacks until ONE
// goroutine carries ALL the wanted frame substrings. It is the deterministic
// handshake for racing interleavings: once the Cancel goroutine provably
// shows the Mutate frame, its initial Get has already returned (program
// order inside Cancel), so a commit released after the handshake lands
// strictly between that read and the CAS — the sandwich is forced, no
// scheduling luck involved (naslo-85uk).
func waitForGoroutineWithFrames(t *testing.T, want ...string) {
	t.Helper()
	deadline := time.Now().Add(8 * time.Second)
	buf := make([]byte, 32<<10)
	for {
		n := runtime.Stack(buf, true)
		for n == len(buf) { // truncated dump: grow and retry
			buf = make([]byte, 2*len(buf))
			n = runtime.Stack(buf, true)
		}
		for _, block := range strings.Split(string(buf[:n]), "\n\ngoroutine ") {
			all := true
			for _, w := range want {
				if !strings.Contains(block, w) {
					all = false
					break
				}
			}
			if all {
				return
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("no goroutine carries frames %v; stacks:\n%s", want, buf[:n])
		}
		time.Sleep(2 * time.Millisecond)
	}
}

// TestCancelDuringClaimWindowRequestsFlight (naslo-85uk) pins the cancel-vs-
// claim race outcome: Cancel reads a queued row, the claim commits
// underneath it, and the lost CAS must not answer a bare
// RESOURCE_VERSION_CONFLICT — under Replan semantics clients re-derive and
// resubmit rather than blindly retry, so a 409 here drops the cancellation
// while the operation runs to completion. The branch must re-read the row,
// find it running in THIS process, and request the flight cancellation
// instead (the claim registers its flight inside the claim transaction,
// before the queued→running commit, so the flight is provably registered).
//
// Deterministic timing (zero sleeps racing schedules): the test drives the
// claim through claimNext's register hook exactly like the claim loop — the
// claim transaction parks with the flight registered and the only write
// connection held, so the row still reads queued. Cancel runs, reads
// queued, and parks acquiring the write connection for its CAS; the stack
// handshake proves the read returned, and only then does the test release
// the commit. The parked CAS can only execute after the commit:
// Get(queued) < commit < CAS(lost), forced.
func TestCancelDuringClaimWindowRequestsFlight(t *testing.T) {
	ctx := context.Background()
	r, _, _ := newTestRunner(t) // never started: the test IS the claimer
	r.Register("claimrace", RecoveryRerun, func(ctx context.Context, op Operation) (json.RawMessage, error) {
		return okResult(), nil
	})
	op, err := r.Submit(ctx, New{Kind: "claimrace", Target: "pool85uk", Subject: "usr-op-test"})
	if err != nil {
		t.Fatalf("submit: %v", err)
	}

	flightCtx, flightCancel := context.WithCancel(context.Background())
	defer flightCancel()
	registered := make(chan struct{})
	release := make(chan struct{})
	claimResult := make(chan bool, 1)
	go func() {
		_, claimed, err := r.store.claimNext(ctx, func(id string) {
			// The claim loop's registration shape verbatim: the flight
			// exists before the queued→running commit becomes visible.
			r.inflightMu.Lock()
			r.cancels[id] = flightCancel
			r.inflightMu.Unlock()
			close(registered)
			<-release // park the claim transaction: the row still reads queued
		})
		if err != nil {
			t.Errorf("claimNext: %v", err)
		}
		claimResult <- claimed
	}()
	<-registered

	cancelDone := make(chan error, 1)
	var cancelOp Operation
	go func() {
		var err error
		cancelOp, err = r.Cancel(ctx, op.ID)
		cancelDone <- err
	}()
	waitForGoroutineWithFrames(t, "operation.(*Runner).Cancel(", "sqlite.(*DB).Mutate(")

	// Release the commit: the row becomes running with the flight already
	// registered, and the parked CAS can now only lose.
	close(release)

	select {
	case err := <-cancelDone:
		if err != nil {
			t.Fatalf("Cancel in the claim window: err = %v, want the cancellation requested on the running row (not a 409)", err)
		}
	case <-time.After(8 * time.Second):
		t.Fatal("Cancel did not return after the claim committed")
	}
	if cancelOp.State != StateRunning {
		t.Fatalf("Cancel returned state %s, want running (cancellation requested)", cancelOp.State)
	}
	if flightCtx.Err() == nil {
		t.Fatal("the running flight was not cancelled: requestCancel never reached the registered flight")
	}
	select {
	case claimed := <-claimResult:
		if !claimed {
			t.Fatal("claimNext lost its own committed claim")
		}
	case <-time.After(8 * time.Second):
		t.Fatal("claimNext did not return after release")
	}

	// Test-seam cleanup: the manually registered flight would otherwise stay
	// in the registry (no runner loop exists to unregister it).
	r.inflightMu.Lock()
	delete(r.cancels, op.ID)
	r.inflightMu.Unlock()
}

// TestCancelLostCASAfterFlightGoneReportsTerminal (naslo-x18j) pins the
// residual window behind the 85uk branch: Cancel loses the CAS to this
// process's claim, re-reads the row running, and by the time the signal is
// attempted the flight is already unregistered — execute's defer removes the
// flight only AFTER the terminal commit, so an in-process running row whose
// flight is gone has already landed terminal between the re-read and the
// signal. The branch must re-read once more and report that terminal row
// (a late cancel is an accepted no-op), never a bare
// RESOURCE_VERSION_CONFLICT whose message still claims "state running" —
// that is exactly the「本进程 running 行却答 VERSION_CONFLICT」answer the
// ticket forbids.
//
// Deterministic sequencing (zero sleeps racing schedules): the claim parks
// inside claimNext's register hook with the only write connection held, so
// the row still reads queued; the stack handshake proves Cancel's initial
// Get returned and its CAS is parked on Mutate; releasing the commit forces
// Get(queued) < commit < CAS(lost). The barrier for the decision point is
// inflightMu itself: the test holds the mutex, so Cancel's requestCancel
// blocks on Lock — the stack handshake proves Cancel sits exactly between
// the running re-read and the signal attempt. The test then plays the
// production shape of execute's defer (terminal lands first, flight
// unregisters after) and unlocks.
func TestCancelLostCASAfterFlightGoneReportsTerminal(t *testing.T) {
	ctx := context.Background()
	r, _, _ := newTestRunner(t) // never started: the test IS the claimer
	r.Register("claimrace", RecoveryRerun, func(ctx context.Context, op Operation) (json.RawMessage, error) {
		return okResult(), nil
	})
	op, err := r.Submit(ctx, New{Kind: "claimrace", Target: "poolx18j", Subject: "usr-op-test"})
	if err != nil {
		t.Fatalf("submit: %v", err)
	}

	flightCtx, flightCancel := context.WithCancel(context.Background())
	defer flightCancel()
	registered := make(chan struct{})
	release := make(chan struct{})
	claimResult := make(chan bool, 1)
	go func() {
		_, claimed, err := r.store.claimNext(ctx, func(id string) {
			// The claim loop's registration shape verbatim: the flight
			// exists before the queued→running commit becomes visible.
			r.inflightMu.Lock()
			r.cancels[id] = flightCancel
			r.inflightMu.Unlock()
			close(registered)
			<-release // park the claim transaction: the row still reads queued
		})
		if err != nil {
			t.Errorf("claimNext: %v", err)
		}
		claimResult <- claimed
	}()
	<-registered

	// Hold the flight registry mutex BEFORE starting Cancel: its
	// requestCancel will block on this lock at the decision point, giving
	// the test a deterministic window to land the terminal and unregister
	// the flight (the production micro-race's end state).
	r.inflightMu.Lock()

	cancelDone := make(chan error, 1)
	var cancelOp Operation
	go func() {
		var err error
		cancelOp, err = r.Cancel(ctx, op.ID)
		cancelDone <- err
	}()
	waitForGoroutineWithFrames(t, "operation.(*Runner).Cancel(", "sqlite.(*DB).Mutate(")

	// Release the claim commit: the row becomes running with the flight
	// registered, and the parked CAS can only lose.
	close(release)

	// Cancel lost the CAS, re-read running, and is now parked in
	// requestCancel on the mutex this test holds — the exact decision point.
	waitForGoroutineWithFrames(t,
		"operation.(*Runner).Cancel(",
		"operation.(*Runner).requestCancel(",
		"sync.(*Mutex).Lock(")

	// The production shape of execute's defer: the terminal commits first,
	// the flight unregisters after it. Both before the signal is attempted.
	// The mutex is still held, so both effects land while Cancel stays
	// parked on the lock — when it finally reads the registry the flight is
	// gone and the row is terminal, exactly the production micro-race's end
	// state. (FinishFromRunningAtClaimEpoch takes no flight-registry lock:
	// db.Mutate cannot re-enter inflightMu, no ordering cycle.) The epoch
	// comes off the running row itself — the test is this cycle's claimer.
	running, err := r.store.Get(ctx, op.ID)
	if err != nil {
		t.Fatalf("read the running row: %v", err)
	}
	if _, won, err := r.store.FinishFromRunningAtClaimEpoch(ctx, op.ID, running.ClaimEpoch,
		StateSucceeded, okResult(), ""); err != nil || !won {
		t.Fatalf("land the flight's terminal: won=%v err=%v", won, err)
	}
	delete(r.cancels, op.ID) // under the held inflightMu
	r.inflightMu.Unlock()

	select {
	case err := <-cancelDone:
		if err != nil {
			t.Fatalf("Cancel with the flight's terminal already landed: err = %v, want the terminal row reported as a late no-op (not a RESOURCE_VERSION_CONFLICT on an in-process running row)", err)
		}
	case <-time.After(8 * time.Second):
		t.Fatal("Cancel did not return after the mutex was released")
	}
	if cancelOp.State != StateSucceeded {
		t.Fatalf("Cancel returned state %s, want succeeded (the flight's terminal reported, not a stale running row)", cancelOp.State)
	}
	// The signal never reached the flight (it was gone before the attempt);
	// the ctx must still be live — deferred flightCancel cleans it up.
	if flightCtx.Err() != nil {
		t.Fatal("flight ctx was cancelled although the flight was already unregistered")
	}
	select {
	case claimed := <-claimResult:
		if !claimed {
			t.Fatal("claimNext lost its own committed claim")
		}
	case <-time.After(8 * time.Second):
		t.Fatal("claimNext did not return after release")
	}
}

// ---------------------------------------------------------------------------
// Lifecycle, events, validation.
// ---------------------------------------------------------------------------

// TestSubmitValidation pins typed admission on the framework's front door.
func TestSubmitValidation(t *testing.T) {
	ctx := context.Background()
	r, _, _ := newTestRunner(t)
	cases := []struct {
		name string
		in   New
	}{
		{"missing kind", New{Target: "t", Subject: "usr-op-test"}},
		{"missing subject", New{Kind: "k", Target: "t"}},
		{"missing target", New{Kind: "k", Subject: "usr-op-test"}},
		{"invalid params JSON", New{Kind: "k", Target: "t", Params: json.RawMessage("{"), Subject: "usr-op-test"}},
		{"empty domain entry", New{Kind: "k", Target: "t", Domains: []string{""}, Subject: "usr-op-test"}},
		{"bad danger", New{Kind: "k", Target: "t", Danger: Danger("NOPE"), Subject: "usr-op-test"}},
	}
	for _, c := range cases {
		if _, err := r.Submit(ctx, c.in); !errs.Is(err, errs.CodeSchemaInvalid) {
			t.Errorf("%s: err = %v, want SCHEMA_INVALID", c.name, err)
		}
	}
}

// TestStartStopClean pins 启动/停止干净: Stop returns once in-flight
// handlers have cooperatively exited; the interrupted handler's operation
// lands interrupted (result unproven — never a fabricated success), with
// no leaked goroutines blocking Stop.
func TestStartStopClean(t *testing.T) {
	ctx := context.Background()
	r, _, _ := newTestRunner(t)
	started := make(chan struct{})
	r.Register("long", RecoveryRerun, func(ctx context.Context, op Operation) (json.RawMessage, error) {
		close(started)
		<-ctx.Done()
		return nil, ctx.Err()
	})
	if err := r.Start(ctx); err != nil {
		t.Fatalf("start: %v", err)
	}
	op, err := r.Submit(ctx, New{Kind: "long", Target: "poolS", Subject: "usr-op-test"})
	if err != nil {
		t.Fatalf("submit: %v", err)
	}
	<-started
	waitForState(t, r, op.ID, StateRunning)

	stopDone := make(chan struct{})
	go func() { r.Stop(context.Background()); close(stopDone) }()
	select {
	case <-stopDone:
	case <-time.After(8 * time.Second):
		t.Fatal("Stop did not return within 8s (goroutine leak?)")
	}

	final := waitForState(t, r, op.ID, StateInterrupted)
	if !strings.Contains(final.ErrorMessage, "runner stopped") {
		t.Errorf("stop note = %q, want the runner-stopped reason", final.ErrorMessage)
	}
}

// TestSettleInterrupted pins the interrupted exit doors: 重新观察结算
// (→ succeeded/failed) and re-queue by declared recovery (→ queued).
func TestSettleInterrupted(t *testing.T) {
	ctx := context.Background()
	r, _, db := newTestRunner(t)
	s := NewStore(db)
	// Re-queue settle re-runs the operation, so it rides the kind's declared
	// recovery capability (naslo-ufgr): "sync" declares RecoveryResume and
	// may re-queue; the refusal shapes live in
	// TestSettleQueuedRequiresDeclaredRecovery.
	r.Register("sync", RecoveryResume, func(ctx context.Context, op Operation) (json.RawMessage, error) {
		return okResult(), nil
	})

	op, err := s.Create(ctx, New{Kind: "sync", Target: "poolSettle", Subject: "usr-op-test"})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if _, won, err := s.InterruptFrom(ctx, op.ID, StateQueued, "boot: kind unregistered"); err != nil || !won {
		t.Fatalf("interrupt: won=%v err=%v", won, err)
	}

	// Only interrupted settles; queued/running/terminal refuse.
	if _, err := r.Settle(ctx, op.ID, StateSucceeded, nil, ""); err != nil {
		// first settle: interrupted → succeeded
		t.Fatalf("settle: %v", err)
	}
	if _, err := r.Settle(ctx, op.ID, StateFailed, nil, "late evidence"); !errs.Is(err, errs.CodeDependencyBlocked) {
		t.Fatalf("settle terminal: err = %v, want DEPENDENCY_BLOCKED", err)
	}

	// Second interrupted row: settle by re-queueing.
	op2, err := s.Create(ctx, New{Kind: "sync", Target: "poolSettle2", Subject: "usr-op-test"})
	if err != nil {
		t.Fatalf("create 2: %v", err)
	}
	if _, won, err := s.InterruptFrom(ctx, op2.ID, StateQueued, "boot"); err != nil || !won {
		t.Fatalf("interrupt 2: won=%v err=%v", won, err)
	}
	requeued, err := r.Settle(ctx, op2.ID, StateQueued, nil, "")
	if err != nil {
		t.Fatalf("re-queue settle: %v", err)
	}
	if requeued.State != StateQueued {
		t.Fatalf("settled state %s, want queued", requeued.State)
	}
}

// TestSettleQueuedRequiresDeclaredRecovery pins the Settle→queued capability
// gate (naslo-ufgr): a re-queue settle re-runs the operation, and architecture
// §9 only allows that along a kind's declared recovery capability (恢复表:
// "可以证明未派发或安全续做→按该任务声明的恢复能力继续原工作，不扩大范围").
// A kind whose registration declares RecoveryUnknown — or that is not
// registered at all — refuses the re-queue settle with typed UNSUPPORTED and
// keeps its interrupted occupancy; it waits for a real settlement, never a
// blind re-run of unknown side effects. Declared kinds still re-queue.
func TestSettleQueuedRequiresDeclaredRecovery(t *testing.T) {
	ctx := context.Background()
	r, _, db := newTestRunner(t)
	s := NewStore(db)
	r.Register("risky", RecoveryUnknown, func(ctx context.Context, op Operation) (json.RawMessage, error) {
		return okResult(), nil
	})
	r.Register("declared", RecoveryResume, func(ctx context.Context, op Operation) (json.RawMessage, error) {
		return okResult(), nil
	})

	newInterrupted := func(kind, target string) string {
		t.Helper()
		op, err := s.Create(ctx, New{Kind: kind, Target: target, Subject: "usr-op-test"})
		if err != nil {
			t.Fatalf("create %s: %v", target, err)
		}
		if _, won, err := s.InterruptFrom(ctx, op.ID, StateQueued, "boot seal"); err != nil || !won {
			t.Fatalf("interrupt %s: won=%v err=%v", op.ID, won, err)
		}
		return op.ID
	}
	keptInterrupted := func(id string) {
		t.Helper()
		op, err := r.Get(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		if op.State != StateInterrupted {
			t.Fatalf("refused settle left %s in %s, want interrupted (occupancy kept)", id, op.State)
		}
	}

	// Registered kind, no recovery declaration: the interrupted row's outcome
	// is unknown and the kind author declined to prove a re-run safe.
	unknown := newInterrupted("risky", "poolUfgrRisky")
	if _, err := r.Settle(ctx, unknown, StateQueued, nil, ""); !errs.Is(err, errs.CodeUnsupported) {
		t.Fatalf("settle RecoveryUnknown kind to queued: err = %v, want UNSUPPORTED", err)
	}
	keptInterrupted(unknown)

	// Unregistered kind: a re-queue would loop claim→"no registered
	// handler"→interrupted, fabricating a fresh started_at each pass.
	ghost := newInterrupted("ghost", "poolUfgrGhost")
	if _, err := r.Settle(ctx, ghost, StateQueued, nil, ""); !errs.Is(err, errs.CodeUnsupported) {
		t.Fatalf("settle unregistered kind to queued: err = %v, want UNSUPPORTED", err)
	}
	keptInterrupted(ghost)

	// Positive control: a declared kind re-queues (the archive recovery
	// path's contract stays open). The runner is not started, so the row
	// simply sits queued — settlement is the fact under test, not dispatch.
	declared := newInterrupted("declared", "poolUfgrDeclared")
	requeued, err := r.Settle(ctx, declared, StateQueued, nil, "")
	if err != nil {
		t.Fatalf("settle declared kind to queued: %v", err)
	}
	if requeued.State != StateQueued {
		t.Fatalf("declared-kind settle state %s, want queued", requeued.State)
	}
}

// TestEventsPublishedOnStateChanges pins the event surface: every committed
// state change publishes the single-line JSON EventPayload on TopicOperation.
func TestEventsPublishedOnStateChanges(t *testing.T) {
	ctx := context.Background()
	r, bus, _ := newTestRunner(t)
	sub, err := bus.Subscribe(events.SubOptions{Topics: []events.Topic{TopicOperation}})
	if err != nil {
		t.Fatalf("subscribe: %v", err)
	}
	defer sub.Close()

	r.Register("echo", RecoveryRerun, func(ctx context.Context, op Operation) (json.RawMessage, error) {
		return okResult(), nil
	})
	if err := r.Start(ctx); err != nil {
		t.Fatalf("start: %v", err)
	}
	defer r.Stop(ctx)

	op, err := r.Submit(ctx, New{Kind: "echo", Target: "poolE", Subject: "usr-op-test"})
	if err != nil {
		t.Fatalf("submit: %v", err)
	}
	waitForState(t, r, op.ID, StateSucceeded)

	seen := map[State]bool{}
	deadline := time.After(3 * time.Second)
	for len(seen) < 3 {
		select {
		case d, ok := <-sub.Deliveries():
			if !ok {
				t.Fatal("subscription closed before all state-change events arrived")
			}
			if d.Kind != events.DeliveryEvent {
				t.Fatalf("terminal resync delivery: %s", d.Reason)
			}
			var payload EventPayload
			if err := json.Unmarshal(d.Event.Data, &payload); err != nil {
				t.Fatalf("event payload %q: %v", d.Event.Data, err)
			}
			if payload.ID != op.ID {
				t.Fatalf("event for %s, want %s", payload.ID, op.ID)
			}
			if payload.Kind != "echo" || payload.Target != "poolE" {
				t.Errorf("payload kind/target = %s/%s", payload.Kind, payload.Target)
			}
			seen[payload.State] = true
		case <-deadline:
			t.Fatalf("events seen: %v, want queued/running/succeeded", seen)
		}
	}
	for _, s := range []State{StateQueued, StateRunning, StateSucceeded} {
		if !seen[s] {
			t.Errorf("no event carried state %s", s)
		}
	}
}

// TestProgressRequiresRunning pins that progress rides the running CAS: a
// handler on a non-running row cannot update it.
func TestProgressRequiresRunning(t *testing.T) {
	ctx := context.Background()
	_, _, db := newTestRunner(t)
	s := NewStore(db)
	op, err := s.Create(ctx, New{Kind: "sync", Target: "poolP2", Subject: "usr-op-test"})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if won, err := s.SetProgress(ctx, op.ID, op.ClaimEpoch, 1, 2); err != nil || won {
		t.Fatalf("progress on queued: won=%v err=%v, want (false, nil)", won, err)
	}
}

// TestClaimLoopBoundedInFlight pins the dispatch gate (naslo-rabf): the claim
// loop holds one dispatch slot per in-flight handler and never claims beyond
// maxInflightHandlers, so a boot-reconcile requeue flood across many targets
// cannot stampede every handler into parallel execution (architecture.md §9
// "批量工作控制并发并让出公共持久化资源"; the per-target fence only
// serializes same-target work). The gate sits BEFORE the claim (排队不认领):
// a row this process cannot execute yet honestly stays queued — a claimed-
// but-waiting row would lie running, and a crash would seal rows interrupted
// as result-unknown even though their handlers never started.
//
// The observation is deterministic: exactly maxInflightHandlers starts are
// received (blocking), the claim loop is then provably parked on the gate —
// so while every handler stays blocked no further start can EVER arrive; the
// bounded negative wait only certifies the red shape (the unbounded
// dispatcher starts the 5th handler within microseconds — claims are
// back-to-back, no backoff), it is not a race mask. Releasing one handler
// yields exactly one further start.
func TestClaimLoopBoundedInFlight(t *testing.T) {
	ctx := context.Background()
	r, _, _ := newTestRunner(t)

	const total = maxInflightHandlers + 2
	release := make([]chan struct{}, total)
	for i := range release {
		release[i] = make(chan struct{})
	}
	started := make(chan string, total)
	r.Register("gated", RecoveryRerun, func(ctx context.Context, op Operation) (json.RawMessage, error) {
		started <- op.Target
		idx, err := strconv.Atoi(op.Target[1:])
		if err != nil {
			t.Errorf("target %q: %v", op.Target, err)
			return nil, err
		}
		<-release[idx]
		return okResult(), nil
	})

	ids := make(map[string]string, total) // target → operation id
	// letGo is the only closer: the failure paths (t.Fatalf) must unblock the
	// parked handlers or the deferred Stop would wait on them forever (a red
	// must fail, not hang). The deferred stop is bounded for the same reason.
	released := map[int]bool{}
	letGo := func(i int) {
		if !released[i] {
			released[i] = true
			close(release[i])
		}
	}
	if err := r.Start(ctx); err != nil {
		t.Fatalf("start: %v", err)
	}
	defer func() {
		for i := range release {
			letGo(i)
		}
		stopCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		r.Stop(stopCtx)
	}()
	for i := 0; i < total; i++ {
		target := fmt.Sprintf("g%d", i)
		op, err := r.Submit(ctx, New{Kind: "gated", Target: target, Subject: "usr-op-test"})
		if err != nil {
			t.Fatalf("submit %s: %v", target, err)
		}
		ids[target] = op.ID
	}

	// Exactly the gate many handlers start while every one of them blocks.
	blocked := make([]string, 0, maxInflightHandlers)
	for i := 0; i < maxInflightHandlers; i++ {
		blocked = append(blocked, <-started)
	}
	// The loop is parked on the gate: no further start can arrive at all.
	select {
	case target := <-started:
		t.Fatalf("dispatch claimed beyond the in-flight gate: %s started with %d handlers blocked", target, maxInflightHandlers)
	case <-time.After(500 * time.Millisecond):
	}
	for i := maxInflightHandlers; i < total; i++ {
		op, err := r.Get(ctx, ids[fmt.Sprintf("g%d", i)])
		if err != nil {
			t.Fatal(err)
		}
		if op.State != StateQueued {
			t.Fatalf("gated-out operation g%d: state %s, want queued (排队不认领)", i, op.State)
		}
	}

	// One release frees exactly one slot: one further start, nothing else.
	releasedIdx, err := strconv.Atoi(blocked[0][1:])
	if err != nil {
		t.Fatalf("target %q: %v", blocked[0], err)
	}
	letGo(releasedIdx)
	first := ids[blocked[0]]
	waitForTerminal(t, r, first)
	oneMore := <-started
	if oneMore == blocked[0] || oneMore == blocked[1] || oneMore == blocked[2] || oneMore == blocked[3] {
		t.Fatalf("re-dispatched already-started target %s", oneMore)
	}
	select {
	case target := <-started:
		t.Fatalf("one release started two handlers: %s also started", target)
	case <-time.After(500 * time.Millisecond):
	}

	// Everything still reaches its terminal once the handlers are allowed out.
	for i := range release {
		letGo(i)
	}
	for _, id := range ids {
		waitForTerminal(t, r, id)
	}
}

// ---------------------------------------------------------------------------
// naslo-ggxo — the late terminal write is pinned to its claimed cycle.
// ---------------------------------------------------------------------------

// TestLandRefusesStaleCycleTerminalAfterRecycle pins the stale-cycle
// refusal of the runner's late terminal write (naslo-ggxo): a handler that
// seals its own row interrupted (结果不明, the sealInterrupted shape) still
// owes the runner one late terminal write after it returns. If re-observation
// settles the row back to queued and the claim loop re-dispatches it before
// that late write commits, the recycled row is `running` AGAIN — a
// state-only CAS cannot tell the cycles apart, so the dead cycle's terminal
// landed on the live one and refused its real terminal (the naslo-ggxo red:
// "no-drift requeue landed failed (fake forget killed …)"). Both land writes
// pin the CLAIM EPOCH captured inside the claim transaction (v068): the
// re-claim is the only claim_epoch writer, so the new cycle is always
// epoch+1 and the stale cycle loses by construction — while seal and
// requeue (revision writers both, +2 of the +3 accounting below) leave the
// epoch untouched. The sequence below is the exact store-level shape of
// interrupted→Settle(queued)→claim, driven synchronously — no goroutines,
// no timing assumptions.
func TestLandRefusesStaleCycleTerminalAfterRecycle(t *testing.T) {
	ctx := context.Background()
	_, _, db := newTestRunner(t)
	r := NewRunner(db, nil)
	s := NewStore(db)
	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	if err := r.Start(runCtx); err != nil {
		t.Fatalf("start: %v", err)
	}
	r.Stop(context.Background()) // loop parked for good; land writes on a detached ctx

	// Cycle 1: claim, then the handler seals result-unknown mid-cycle.
	op, err := s.Create(ctx, New{Kind: "sync", Target: "poolggxo", Subject: "usr-op-test"})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	c1, claimed, err := s.claimNext(ctx, nil)
	if err != nil || !claimed {
		t.Fatalf("claim cycle 1: claimed=%v err=%v", claimed, err)
	}
	if c1.ClaimEpoch != 1 {
		t.Fatalf("first claim epoch = %d, want 1", c1.ClaimEpoch)
	}
	if _, won, err := s.InterruptFrom(ctx, op.ID, StateRunning,
		"retention removal outcome cannot be proven; the decided set stays frozen for re-observation"); err != nil || !won {
		t.Fatalf("seal interrupted: won=%v err=%v", won, err)
	}

	// Re-observation settles the row back to queued; the loop re-dispatches.
	if _, won, err := s.RequeueFrom(ctx, op.ID, StateInterrupted); err != nil || !won {
		t.Fatalf("settle requeue: won=%v err=%v", won, err)
	}
	c2, claimed, err := s.claimNext(ctx, nil)
	if err != nil || !claimed {
		t.Fatalf("claim cycle 2: claimed=%v err=%v", claimed, err)
	}
	if c2.Revision != c1.Revision+3 {
		t.Fatalf("revision accounting broken: cycle 1 = %d, cycle 2 = %d, want +3 (seal, requeue, re-claim each bump)",
			c1.Revision, c2.Revision)
	}
	if c2.ClaimEpoch != c1.ClaimEpoch+1 {
		t.Fatalf("epoch accounting broken: cycle 1 = %d, cycle 2 = %d, want +1 (only the re-claim advances the epoch; seal and requeue must not)",
			c1.ClaimEpoch, c2.ClaimEpoch)
	}

	// The dead cycle's late write must lose on the recycled row, for BOTH
	// land branches. Refusal leaves the row untouched: still cycle 2's
	// running, revision and error note unchanged.
	r.land(c1, StateFailed, nil, "fake forget killed: outcome unproven")
	after := waitForState(t, r, op.ID, StateRunning)
	if after.Revision != c2.Revision {
		t.Fatalf("stale failed write moved the recycled row: revision %d, want %d", after.Revision, c2.Revision)
	}
	if after.ErrorMessage != "" {
		t.Fatalf("stale failed write polluted the live cycle: %q", after.ErrorMessage)
	}
	r.land(c1, StateInterrupted, nil, "runner stopped while handler was in flight; effect cannot be proven, result unknown")
	after = waitForState(t, r, op.ID, StateRunning)
	if after.Revision != c2.Revision {
		t.Fatalf("stale interrupted write moved the recycled row: revision %d, want %d", after.Revision, c2.Revision)
	}

	// The live cycle's real terminal still lands, exactly once.
	r.land(c2, StateSucceeded, okResult(), "")
	done := waitForState(t, r, op.ID, StateSucceeded)
	if string(done.Result) != `{"ok":true}` {
		t.Fatalf("live cycle terminal result = %s, want {\"ok\":true}", done.Result)
	}

	// The everyday stale shape (the one every interrupted-GC test relies
	// on) stays refused too: the handler seals interrupted mid-cycle, its
	// late write loses to its own seal — first committed state wins.
	op2, err := s.Create(ctx, New{Kind: "sync", Target: "poolggxo2", Subject: "usr-op-test"})
	if err != nil {
		t.Fatalf("create 2: %v", err)
	}
	c3, claimed, err := s.claimNext(ctx, nil)
	if err != nil || !claimed {
		t.Fatalf("claim 3: claimed=%v err=%v", claimed, err)
	}
	sealNote := "retention removal outcome cannot be proven; the decided set stays frozen for re-observation"
	if _, won, err := s.InterruptFrom(ctx, op2.ID, StateRunning, sealNote); err != nil || !won {
		t.Fatalf("seal 2: won=%v err=%v", won, err)
	}
	r.land(c3, StateFailed, nil, "late write of the sealed cycle")
	sealed := waitForState(t, r, op2.ID, StateInterrupted)
	if sealed.ErrorMessage != sealNote {
		t.Fatalf("sealed row's forensic note overwritten by the late write: %q", sealed.ErrorMessage)
	}
}

// TestLandPinSurvivesSameCycleRevisionBumps pins the half of the naslo-ggxo
// design the stale-cycle test cannot see: same-cycle revision bumps must
// NEVER break the land pin. The first draft pinned the bare revision, and
// the restore/external handlers' mid-execution SetProgress (a same-cycle
// revision writer) made every real terminal lose the CAS ("terminal
// succeeded refused, row already moved") and wedged rows running forever —
// deterministic red, reproduced before this pin moved to the claim epoch.
// Claimed-cycle identity rides claim_epoch (v068): only the claim advances
// it, so progress and confirm — the two remaining same-cycle revision
// writers (operations.sql SetOperationProgress / ConfirmOperation) — leave
// the pin intact. Store-level, synchronous, both land branches exercised.
func TestLandPinSurvivesSameCycleRevisionBumps(t *testing.T) {
	ctx := context.Background()
	_, _, db := newTestRunner(t)
	r := NewRunner(db, nil)
	s := NewStore(db)
	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	if err := r.Start(runCtx); err != nil {
		t.Fatalf("start: %v", err)
	}
	r.Stop(context.Background()) // loop parked for good; land writes on a detached ctx

	// Progress leg (the reproduced regression): claim, report progress
	// mid-cycle (revision bumps), then the terminal must still land.
	op, err := s.Create(ctx, New{Kind: "sync", Target: "poolggxo3", Subject: "usr-op-test"})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	c1, claimed, err := s.claimNext(ctx, nil)
	if err != nil || !claimed {
		t.Fatalf("claim: claimed=%v err=%v", claimed, err)
	}
	if won, err := s.SetProgress(ctx, op.ID, c1.ClaimEpoch, 3, 7); err != nil || !won {
		t.Fatalf("set progress: won=%v err=%v", won, err)
	}
	mid, err := s.Get(ctx, op.ID)
	if err != nil {
		t.Fatalf("read mid-cycle row: %v", err)
	}
	if mid.Revision != c1.Revision+1 || mid.ClaimEpoch != c1.ClaimEpoch {
		t.Fatalf("mid-cycle accounting drifted: revision %d→%d, epoch %d→%d (progress bumps revision, never the epoch)",
			c1.Revision, mid.Revision, c1.ClaimEpoch, mid.ClaimEpoch)
	}
	r.land(c1, StateSucceeded, okResult(), "")
	done := waitForState(t, r, op.ID, StateSucceeded)
	if string(done.Result) != `{"ok":true}` {
		t.Fatalf("same-cycle terminal after progress = %s, want {\"ok\":true}", done.Result)
	}

	// Confirm leg: the DANGEROUS flow's confirm is the other same-cycle
	// revision writer. Confirm must not advance the epoch, and a terminal
	// pinned at claim still lands after it.
	op2, err := s.Create(ctx, New{Kind: "sync", Target: "poolggxo4", Subject: "usr-op-test", Danger: DangerDangerous})
	if err != nil {
		t.Fatalf("create dangerous: %v", err)
	}
	before, err := s.Get(ctx, op2.ID)
	if err != nil {
		t.Fatalf("read pending row: %v", err)
	}
	if before.ClaimEpoch != 0 || before.Confirm != ConfirmPending {
		t.Fatalf("pending row starts epoch=%d confirm=%s, want 0/PENDING", before.ClaimEpoch, before.Confirm)
	}
	if _, changed, err := s.Confirm(ctx, op2.ID); err != nil || !changed {
		t.Fatalf("confirm: changed=%v err=%v", changed, err)
	}
	afterConfirm, err := s.Get(ctx, op2.ID)
	if err != nil {
		t.Fatalf("read confirmed row: %v", err)
	}
	if afterConfirm.ClaimEpoch != 0 || afterConfirm.Confirm != ConfirmConfirmed {
		t.Fatalf("confirm moved epoch to %d / confirm to %s, want 0/CONFIRMED (only the claim advances the epoch)",
			afterConfirm.ClaimEpoch, afterConfirm.Confirm)
	}
	c2, claimed, err := s.claimNext(ctx, nil)
	if err != nil || !claimed {
		t.Fatalf("claim confirmed: claimed=%v err=%v", claimed, err)
	}
	r.land(c2, StateFailed, nil, "handler failed after a same-cycle confirm")
	failed := waitForState(t, r, op2.ID, StateFailed)
	if failed.ErrorMessage != "handler failed after a same-cycle confirm" {
		t.Fatalf("same-cycle terminal after confirm refused: %q", failed.ErrorMessage)
	}
}

// ---------------------------------------------------------------------------
// naslo-t9rc — progress is pinned to the claim cycle too.
// ---------------------------------------------------------------------------

// TestProgressRefusesStaleCycleAfterRecycle pins the progress half of the
// claim-epoch pin (naslo-t9rc): a stale-cycle handler's late SetProgress must
// lose on a recycled row. The terminal writers already pin the epoch
// (naslo-ggxo, TestLandRefusesStaleCycleTerminalAfterRecycle above), but the
// progress CAS pinned only state='running': after the seal→settle(queued)→
// re-claim recycle the row is running AGAIN in epoch+1, a state-only CAS
// cannot tell the cycles apart, and the dead cycle's late progress landed on
// the live cycle — progress display pollution (terminals were pinned, so
// correctness held; the presentation lied). Deterministic store-level
// sequence, the exact recycle shape of the ggxo test above.
func TestProgressRefusesStaleCycleAfterRecycle(t *testing.T) {
	ctx := context.Background()
	_, _, db := newTestRunner(t)
	r := NewRunner(db, nil)
	s := NewStore(db)
	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	if err := r.Start(runCtx); err != nil {
		t.Fatalf("start: %v", err)
	}
	r.Stop(context.Background()) // loop parked for good; store writes are synchronous here

	op, err := s.Create(ctx, New{Kind: "sync", Target: "poolt9rc", Subject: "usr-op-test"})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	c1, claimed, err := s.claimNext(ctx, nil)
	if err != nil || !claimed {
		t.Fatalf("claim cycle 1: claimed=%v err=%v", claimed, err)
	}
	// Cycle 1's handler proves some progress mid-flight, then seals its row
	// result-unknown (the sealInterrupted shape).
	if won, err := s.SetProgress(ctx, op.ID, c1.ClaimEpoch, 1, 4); err != nil || !won {
		t.Fatalf("cycle 1 progress: won=%v err=%v", won, err)
	}
	if _, won, err := s.InterruptFrom(ctx, op.ID, StateRunning,
		"restore outcome cannot be proven; the decided set stays frozen for re-observation"); err != nil || !won {
		t.Fatalf("seal interrupted: won=%v err=%v", won, err)
	}

	// Re-observation settles the row back to queued; the loop re-dispatches.
	if _, won, err := s.RequeueFrom(ctx, op.ID, StateInterrupted); err != nil || !won {
		t.Fatalf("settle requeue: won=%v err=%v", won, err)
	}
	c2, claimed, err := s.claimNext(ctx, nil)
	if err != nil || !claimed {
		t.Fatalf("claim cycle 2: claimed=%v err=%v", claimed, err)
	}
	if c2.ClaimEpoch != c1.ClaimEpoch+1 {
		t.Fatalf("epoch accounting broken: cycle 1 = %d, cycle 2 = %d, want +1", c1.ClaimEpoch, c2.ClaimEpoch)
	}

	// The dead cycle's late progress write must lose on the recycled row:
	// refused (won=false) and the live cycle's row untouched — progress,
	// totals and revision exactly as the claim left them.
	if won, err := s.SetProgress(ctx, op.ID, c1.ClaimEpoch, 3, 4); err != nil || won {
		t.Fatalf("stale cycle progress: won=%v err=%v, want (false, nil)", won, err)
	}
	after, err := s.Get(ctx, op.ID)
	if err != nil {
		t.Fatalf("read recycled row: %v", err)
	}
	if after.ProgressDone != 1 || after.ProgressTotal != 4 || after.Revision != c2.Revision {
		t.Fatalf("stale progress polluted the recycled row: done=%d total=%d revision=%d, want 1/4/%d (cycle 2's claim revision)",
			after.ProgressDone, after.ProgressTotal, after.Revision, c2.Revision)
	}

	// The live cycle's progress still lands (same-cycle writer stays honest),
	// and its terminal lands on top — the pin must not wedge the live cycle
	// (the naslo-ggxo revision-pinning regression, not repeated here).
	if won, err := s.SetProgress(ctx, op.ID, c2.ClaimEpoch, 2, 4); err != nil || !won {
		t.Fatalf("live cycle progress: won=%v err=%v", won, err)
	}
	r.land(c2, StateSucceeded, okResult(), "")
	done := waitForState(t, r, op.ID, StateSucceeded)
	if done.ProgressDone != 2 || done.ProgressTotal != 4 {
		t.Fatalf("live cycle progress after terminal = %d/%d, want 2/4", done.ProgressDone, done.ProgressTotal)
	}
	if string(done.Result) != `{"ok":true}` {
		t.Fatalf("live cycle terminal result = %s, want {\"ok\":true}", done.Result)
	}
}

// TestHandlerPanicSealsInterruptedAndRunnerSurvives 钉 panic 遏制
// (naslo-zgmrq):单域 handler 的 bug(nil 解引用/断言)不得沿派发
// goroutine 击穿整个控制面——修前 execute 无 recover,panic=进程死、
// 全部在途 handler 与 SSE 陪葬、行悬挂 running 直到重启。修后:panic 的
// 行按 §9 恢复表「无法确定是否产生效果」封 interrupted(占用保留),
// runner 存活,同 runner 的其他操作照常推进。
func TestHandlerPanicSealsInterruptedAndRunnerSurvives(t *testing.T) {
	ctx := context.Background()
	r, _, _ := newTestRunner(t)
	r.Register("panicky", RecoveryRerun, func(context.Context, Operation) (json.RawMessage, error) {
		panic("test: deliberate handler bug")
	})
	r.Register("healthy", RecoveryRerun, func(context.Context, Operation) (json.RawMessage, error) {
		return okResult(), nil
	})
	if err := r.Start(ctx); err != nil {
		t.Fatalf("start: %v", err)
	}
	defer r.Stop(ctx)

	op, err := r.Submit(ctx, New{Kind: "panicky", Target: "panic-target", Subject: "usr-op-test"})
	if err != nil {
		t.Fatalf("submit: %v", err)
	}
	final := waitForState(t, r, op.ID, StateInterrupted)
	if final.ErrorMessage == "" || !strings.Contains(final.ErrorMessage, "panicked") {
		t.Fatalf("interrupted message = %q, want the panic fact", final.ErrorMessage)
	}
	// runner 存活:同 runner 的后续操作照常推进到终态。
	next, err := r.Submit(ctx, New{Kind: "healthy", Target: "after-panic", Subject: "usr-op-test"})
	if err != nil {
		t.Fatalf("submit after panic: %v", err)
	}
	done := waitForState(t, r, next.ID, StateSucceeded)
	if string(done.Result) != `{"ok":true}` {
		t.Fatalf("post-panic result = %s", done.Result)
	}
}

// TestCancelObservationKeepsCompletedHandlerResult 钉取消与完成的竞态
// 裁决(naslo-e7000):handler 完整跑完并返回业务事实、只在返回前一刻
// 输给取消请求时,状态词换 cancelled,结果不丢(§9「已发生的部分保留
// 在结果中」)——修前 cancelRequested 分支 result 恒传 nil,FinishTx
// COALESCE 下 result_json 停留 'null',副作用全发生而台账无记载。
func TestCancelObservationKeepsCompletedHandlerResult(t *testing.T) {
	ctx := context.Background()
	r, _, _ := newTestRunner(t)
	release := make(chan struct{})
	r.Register("late", RecoveryRerun, func(hctx context.Context, op Operation) (json.RawMessage, error) {
		// 完成(handler 已停止观察取消)才返回事实:无论 gate 先放行还是
		// ctx 先取消,业务事实都已完整——模拟「最后一刻输给取消请求的
		// 已完成 handler」。
		select {
		case <-release:
		case <-hctx.Done():
		}
		return json.RawMessage(`{"facts":"completed-before-cancel-observed"}`), nil
	})
	if err := r.Start(ctx); err != nil {
		t.Fatalf("start: %v", err)
	}
	defer r.Stop(ctx)

	op, err := r.Submit(ctx, New{Kind: "late", Target: "late-target", Subject: "usr-op-test"})
	if err != nil {
		t.Fatalf("submit: %v", err)
	}
	waitForState(t, r, op.ID, StateRunning)
	if _, err := r.Cancel(ctx, op.ID); err != nil {
		t.Fatalf("cancel: %v", err)
	}
	close(release) // 取消已记账;handler 此刻完整返回业务结果。
	final := waitForState(t, r, op.ID, StateCancelled)
	if string(final.Result) != `{"facts":"completed-before-cancel-observed"}` {
		t.Fatalf("cancelled result = %s, want the completed handler facts preserved", final.Result)
	}
}
