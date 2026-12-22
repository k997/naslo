package operation

import (
	"context"
	"database/sql"
	"errors"
	"testing"

	"naslo/internal/sqlite"
)

// TestConfirmRefusesTerminalRow (naslo-zbkg) pins 终态不可变 in the confirm
// lane: a cancelled PENDING row must not be writable CONFIRMED. Pre-fix the
// ConfirmOperation CAS pinned only confirm_state='PENDING' (not the state),
// so the cancelled row gained confirm_state=CONFIRMED plus a revision bump —
// an audit-surface "cancelled-but-CONFIRMED" row against the store contract
// "terminal rows have no reachable write path".
func TestConfirmRefusesTerminalRow(t *testing.T) {
	store := openStore(t)
	ctx := context.Background()
	op, err := store.Create(ctx, New{
		Kind: "dangerous.cancelled", Target: "target-zbkg", Danger: DangerDangerous,
		Subject: "usr-op-test",
	})
	if err != nil {
		t.Fatal(err)
	}
	if op.Confirm != ConfirmPending {
		t.Fatalf("created confirm = %q, want PENDING", op.Confirm)
	}
	cancelled, won, err := store.CancelFrom(ctx, op.ID, StateQueued, "cancelled by request")
	if err != nil || !won {
		t.Fatalf("cancel: won=%v err=%v", won, err)
	}
	if cancelled.State != StateCancelled || cancelled.Revision != op.Revision+1 {
		t.Fatalf("cancelled row = %s rev %d, want cancelled rev %d", cancelled.State, cancelled.Revision, op.Revision+1)
	}

	// Confirm on the terminal row: a zero-change refusal, never a write.
	confirmed, changed, err := store.ConfirmWith(ctx, op.ID, nil)
	if err != nil {
		t.Fatalf("confirm terminal: %v", err)
	}
	if changed {
		t.Fatal("Confirm wrote a cancelled row: changed=true (terminal rows must have no reachable write path)")
	}
	if confirmed.Confirm != ConfirmPending {
		t.Fatalf("confirm_state after refused Confirm = %q, want PENDING", confirmed.Confirm)
	}
	if confirmed.State != StateCancelled {
		t.Fatalf("state after refused Confirm = %q, want cancelled", confirmed.State)
	}
	if confirmed.Revision != cancelled.Revision {
		t.Fatalf("revision after refused Confirm = %d, want unchanged %d", confirmed.Revision, cancelled.Revision)
	}
}

func TestConfirmWithHookRollsBackAndRunsOnlyForWinningCAS(t *testing.T) {
	store := openStore(t)
	ctx := context.Background()
	op, err := store.Create(ctx, New{
		Kind: "dangerous.test", Target: "target-1", Danger: DangerDangerous,
		Subject: "usr-op-test",
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := store.db.Mutate(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `CREATE TABLE confirm_hook_count (n INTEGER NOT NULL)`)
		return err
	}); err != nil {
		t.Fatal(err)
	}

	boom := errors.New("audit insert failed")
	_, changed, err := store.ConfirmWith(ctx, op.ID, func(context.Context, *sql.Tx, Operation) error {
		return boom
	})
	if !errors.Is(err, boom) || changed {
		t.Fatalf("failed confirmation hook = changed %v err %v, want a rolled back transition", changed, err)
	}
	current, err := store.Get(ctx, op.ID)
	if err != nil || current.Confirm != ConfirmPending {
		t.Fatalf("operation after hook failure = %+v err=%v, want PENDING rollback", current, err)
	}

	calls := 0
	hook := func(ctx context.Context, tx *sql.Tx, _ Operation) error {
		calls++
		_, err := tx.ExecContext(ctx, `INSERT INTO confirm_hook_count(n) VALUES (1)`)
		return err
	}
	first, changed, err := store.ConfirmWith(ctx, op.ID, hook)
	if err != nil || !changed || first.Confirm != ConfirmConfirmed {
		t.Fatalf("first confirmed operation = %+v changed=%v err=%v", first, changed, err)
	}
	second, changed, err := store.ConfirmWith(ctx, op.ID, hook)
	if err != nil || changed || second.Confirm != ConfirmConfirmed {
		t.Fatalf("replayed confirmation = %+v changed=%v err=%v", second, changed, err)
	}
	var count int
	if err := store.db.Read(ctx, func(q sqlite.Querier) error {
		return q.QueryRowContext(ctx, `SELECT count(*) FROM confirm_hook_count`).Scan(&count)
	}); err != nil {
		t.Fatal(err)
	}
	if calls != 1 || count != 1 {
		t.Fatalf("confirmation hook calls/rows = %d/%d, want exactly 1/1", calls, count)
	}
}
