package operation

// shutdown_test.go — naslo-b3d2 钉测:Stop 的有界等待与终态写的固定预算。
//
//   - TestStopBoundedWaitReportsInFlightHandlers(腿 a):不遵守观察 ctx 契约的
//     handler 不得楔死进程关机——Stop(ctx) 在 ctx 到期时按时返回,如实 log
//     仍在途的 handler 数,running=false 照常,不伪造任何终态。修前:Stop
//     全程不用 ctx,wg.Wait() 无界,本测试挂死(红:go test -timeout 30s 的
//     panic 超时 dump)。
//   - TestTerminalWriteBudgetBoundedUnderFenceWindow(腿 b):合作退出的 handler
//     经 detached ctx 落 interrupted 终态;BackupFenced 的围栏窗口整个拷贝期
//     独占唯一写连接,终态写在 database/sql 池上排队(busy_timeout 只管
//     SQLite 层锁,不管池等待)。修前 detached ctx 无 deadline:写无限排队,
//     Stop 的等待永不排空——挂死(红:短 -timeout 取证)。修后:写预算到期
//     → typed 失败(context deadline exceeded),行如实留在 running,Stop
//     按时返回。

import (
	"context"
	"database/sql"
	"encoding/json"
	"log"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestStopBoundedWaitReportsInFlightHandlers pins leg (a): a handler that
// ignores the observe-ctx contract must not wedge process shutdown. Stop
// returns when its ctx is done, reports how many handlers are still in
// flight, and fabricates no terminal state — the row honestly stays running.
func TestStopBoundedWaitReportsInFlightHandlers(t *testing.T) {
	ctx := context.Background()
	r, _, _ := newTestRunner(t)
	started := make(chan struct{})
	stuck := make(chan struct{}) // never closed: this handler ignores ctx
	r.Register("stuck", RecoveryRerun, func(ctx context.Context, op Operation) (json.RawMessage, error) {
		close(started)
		<-stuck
		return okResult(), nil
	})
	if err := r.Start(ctx); err != nil {
		t.Fatalf("start: %v", err)
	}
	op, err := r.Submit(ctx, New{Kind: "stuck", Target: "poolB3d2a", Subject: "usr-op-test"})
	if err != nil {
		t.Fatalf("submit: %v", err)
	}
	<-started
	waitForState(t, r, op.ID, StateRunning)

	lb := &lockedBuffer{}
	log.SetOutput(lb)
	defer log.SetOutput(os.Stderr)

	// Pre-fix: Stop ignores stopCtx entirely (unbounded wg.Wait) and never
	// returns — the red was taken with `go test -timeout 30s`.
	stopCtx, cancel := context.WithTimeout(ctx, 150*time.Millisecond)
	defer cancel()
	r.Stop(stopCtx)

	// Honest report: exactly the one stuck handler is still in flight.
	if out := lb.String(); !strings.Contains(out, "1 handler") {
		t.Fatalf("Stop log = %q, want the in-flight handler count report", out)
	}
	// No fabricated completion: the row stays running (its handler never
	// observed anything and never wrote a terminal).
	if got, err := r.Get(ctx, op.ID); err != nil || got.State != StateRunning {
		t.Fatalf("row after bounded Stop = %+v (err %v), want still running", got, err)
	}
	// Stop completed: the runner is no longer running (idempotent re-Stop
	// returns immediately instead of waiting again).
	r.Stop(context.Background())
}

// TestTerminalWriteBudgetBoundedUnderFenceWindow pins leg (b): the detached
// terminal write carries a fixed budget, so a terminal write queued behind a
// fenced backup window fails in bounded time instead of blocking forever.
// The row honestly stays running (never a fabricated terminal), the failure
// is logged typed, and Stop with an unbounded ctx still returns.
func TestTerminalWriteBudgetBoundedUnderFenceWindow(t *testing.T) {
	oldBudget := detachedWriteBudget
	detachedWriteBudget = 200 * time.Millisecond
	t.Cleanup(func() { detachedWriteBudget = oldBudget })

	ctx := context.Background()
	r, _, db := newTestRunner(t)
	started := make(chan struct{})
	r.Register("fenced", RecoveryRerun, func(ctx context.Context, op Operation) (json.RawMessage, error) {
		close(started)
		<-ctx.Done() // cooperative: exits on runner shutdown, lands interrupted
		return nil, ctx.Err()
	})
	if err := r.Start(ctx); err != nil {
		t.Fatalf("start: %v", err)
	}
	op, err := r.Submit(ctx, New{Kind: "fenced", Target: "poolB3d2b", Subject: "usr-op-test"})
	if err != nil {
		t.Fatalf("submit: %v", err)
	}
	<-started
	waitForState(t, r, op.ID, StateRunning)

	// The fence: a fenced backup whose fixation transaction stays open until
	// released — the ONLY write connection is checked out for the whole
	// window, so the runner's terminal write can only queue on the pool.
	fenceOpen := make(chan struct{})
	release := make(chan struct{})
	fenceDone := make(chan error, 1)
	go func() {
		fenceDone <- db.BackupFenced(ctx, filepath.Join(t.TempDir(), "snap.db"),
			func(tx *sql.Tx) error {
				close(fenceOpen)
				<-release
				return nil
			})
	}()
	<-fenceOpen

	lb := &lockedBuffer{}
	log.SetOutput(lb)
	defer log.SetOutput(os.Stderr)

	// Pre-fix: the detached terminal write has no deadline, queues behind the
	// fence forever, and Stop (unbounded ctx) never drains — hang (the red
	// was taken with a short `go test -timeout`).
	r.Stop(ctx)

	// Bounded, typed failure: the terminal write reports the expired budget.
	out := lb.String()
	if !strings.Contains(out, "terminal write for "+op.ID) {
		t.Fatalf("Stop log = %q, want the terminal-write failure for %s", out, op.ID)
	}
	if !strings.Contains(out, "context deadline exceeded") {
		t.Fatalf("terminal write failure = %q, want the typed deadline expiry", out)
	}
	// Honest state: the interrupted terminal never landed — the row stays
	// running for boot reconcile to seal, never a fabricated terminal.
	if got, err := r.Get(ctx, op.ID); err != nil || got.State != StateRunning {
		t.Fatalf("row after budget-expired write = %+v (err %v), want still running", got, err)
	}

	// Fence teardown: the window closes and the backup completes normally.
	close(release)
	select {
	case err := <-fenceDone:
		if err != nil {
			t.Fatalf("fenced backup after release: %v", err)
		}
	case <-time.After(8 * time.Second):
		t.Fatal("fenced backup did not finish after release")
	}
}
