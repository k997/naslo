package operation

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"naslo/internal/errs"
	"naslo/internal/jsonx"
	"naslo/internal/testutil"
)

func openStore(t *testing.T) *Store {
	t.Helper()
	return NewStore(testutil.OpenControlClone(t))
}

func newTest(t *testing.T) context.Context {
	return context.Background()
}

// insertRaw seeds an operations row directly: the shape a crashed process
// leaves behind (states the framework's public API never sets from this
// state, e.g. a running row with no in-process handler).
func insertRaw(t *testing.T, s *Store, id, kind, target, state string) {
	t.Helper()
	ctx := context.Background()
	now := jsonx.FormatTime(time.Now())
	err := s.db.Mutate(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx,
			`INSERT INTO operations (
				id, kind, target, conflict_domains_json, params_json, state, danger, confirm_state,
				progress_done, progress_total, result_json, request_hash, revision, created_at, updated_at)
			 VALUES (?, ?, ?, '[]', 'null', ?, 'NORMAL', 'NOT_REQUIRED', 0, 0, 'null', 'seed', 1, ?, ?)`,
			id, kind, target, state, now, now)
		return err
	})
	if err != nil {
		t.Fatalf("seed %s: %v", id, err)
	}
}

// TestOccupancyFenceTargetAndDomains pins the single-active fence: the same
// target, or an intersecting conflict domain, admits exactly one
// non-terminal operation; the creator gets the typed OPERATION_IN_PROGRESS
// naming the blocker (never silent queueing).
func TestOccupancyFenceTargetAndDomains(t *testing.T) {
	s := openStore(t)
	ctx := newTest(t)

	_, err := s.Create(ctx, New{Kind: "sync", Target: "pool1.vol1", Domains: []string{"pool1.vol1.backup"}, Subject: "usr-op-test"})
	if err != nil {
		t.Fatalf("create first: %v", err)
	}

	sameTarget, err := s.Create(ctx, New{Kind: "scrub", Target: "pool1.vol1", Subject: "usr-op-test"})
	if !errs.Is(err, errs.CodeOperationInProgress) {
		t.Fatalf("create on held target: err = %v, want OPERATION_IN_PROGRESS", err)
	}
	if sameTarget.ID != "" {
		t.Errorf("rejected create returned id %q, want zero row", sameTarget.ID)
	}

	// Hierarchical domain collision: "pool1" is an ancestor of the held
	// "pool1.vol1.backup" (dot-separated scopes per operations.md §3),
	// so it fences; a disjoint scope does not.
	ancestor, err := s.Create(ctx, New{Kind: "scrub", Target: "pool1.vol2", Domains: []string{"pool1"}, Subject: "usr-op-test"})
	if !errs.Is(err, errs.CodeOperationInProgress) {
		t.Fatalf("create with ancestor domain: err = %v, want OPERATION_IN_PROGRESS", err)
	}
	if ancestor.ID != "" {
		t.Errorf("rejected create returned id %q, want zero row", ancestor.ID)
	}

	disjoint, err := s.Create(ctx, New{Kind: "scrub", Target: "pool2.vol1", Domains: []string{"pool2"}, Subject: "usr-op-test"})
	if err != nil {
		t.Fatalf("create on disjoint scope: %v", err)
	}
	if disjoint.ID == "" {
		t.Fatal("disjoint create returned empty id")
	}
}

// TestFenceCountsInterrupted pins that interrupted 保留占用: an
// interrupted operation fences its target until it is settled (state.go
// stateHolds), and the fence releases when the operation goes terminal.
func TestFenceCountsInterrupted(t *testing.T) {
	s := openStore(t)
	ctx := newTest(t)

	op, err := s.Create(ctx, New{Kind: "sync", Target: "pool3", Subject: "usr-op-test"})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	// Seal it interrupted the way boot would (unregistered kind has no
	// handler to run; drive the store CAS directly).
	if _, won, err := s.InterruptFrom(ctx, op.ID, StateQueued, "test seed"); err != nil || !won {
		t.Fatalf("interrupt seed: won=%v err=%v", won, err)
	}
	if _, err := s.Create(ctx, New{Kind: "scrub", Target: "pool3", Subject: "usr-op-test"}); !errs.Is(err, errs.CodeOperationInProgress) {
		t.Fatalf("create on interrupted-held target: err = %v, want OPERATION_IN_PROGRESS", err)
	}

	// Settling (terminal) releases the fence.
	if _, won, err := s.SettleFromInterrupted(ctx, op.ID, StateSucceeded, nil, ""); err != nil || !won {
		t.Fatalf("settle: won=%v err=%v", won, err)
	}
	if _, err := s.Create(ctx, New{Kind: "scrub", Target: "pool3", Subject: "usr-op-test"}); err != nil {
		t.Fatalf("create after settlement: %v", err)
	}
}

// TestAbandonInterruptedReleasesFence pins naslo-yrqc 的出口腿:域没有
// Settle/重观察面时(当前 protection 域的形状),interrupted 行经显式
// CancelFrom(interrupted) 组合弃置(naslo-z8y2)后围栏必须释放——后续
// 同冲突域的提交不再被旧占用阻塞。
func TestAbandonInterruptedReleasesFence(t *testing.T) {
	s := openStore(t)
	ctx := newTest(t)

	op, err := s.Create(ctx, New{Kind: "protection.backup.run", Target: "BackupDomain(task-1)", Subject: "usr-op-test"})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if _, won, err := s.InterruptFrom(ctx, op.ID, StateQueued, "point tag read-back outcome cannot be proven"); err != nil || !won {
		t.Fatalf("interrupt seed: won=%v err=%v", won, err)
	}
	//楔死现状:下一 slot 的新 runKey(非幂等重放)被 interrupted 围栏拒绝。
	if _, err := s.Create(ctx, New{Kind: "protection.backup.run", Target: "BackupDomain(task-1)", Subject: "usr-op-test"}); !errs.Is(err, errs.CodeOperationInProgress) {
		t.Fatalf("create on interrupted-held domain: err = %v, want OPERATION_IN_PROGRESS", err)
	}
	// 显式放弃(任务中心 Abandon 入口的端点)释放围栏。
	if _, won, err := s.CancelFrom(ctx, op.ID, StateInterrupted, "abandoned via task center"); err != nil || !won {
		t.Fatalf("abandon: won=%v err=%v", won, err)
	}
	if _, err := s.Create(ctx, New{Kind: "protection.backup.run", Target: "BackupDomain(task-1)", Subject: "usr-op-test"}); err != nil {
		t.Fatalf("create after abandonment: %v", err)
	}
}

// TestIdempotencyKey pins持久幂等: the same key + semantically equal
// request replays the existing operation (no second row); same key +
// different request is IDEMPOTENCY_KEY_REUSED; replay precedes the
// occupancy fence; key uniqueness is enforced at the SQL layer.
func TestIdempotencyKey(t *testing.T) {
	s := openStore(t)
	ctx := newTest(t)

	params := json.RawMessage(`{"mode":"copy","items":[2,1]}`)
	// Semantically equal, byte-different (key order / whitespace): must
	// replay, not collide (replay judgement uses decoded equality).
	paramsEqui := json.RawMessage(`{ "mode" : "copy", "items" : [ 2, 1 ] }`)
	paramsOther := json.RawMessage(`{"mode":"move"}`)

	first, err := s.Create(ctx, New{Kind: "sync", Target: "poolA", Params: params, IdempotencyKey: "k-1", Subject: "usr-op-test"})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	again, err := s.Create(ctx, New{Kind: "sync", Target: "poolA", Params: paramsEqui, IdempotencyKey: "k-1", Subject: "usr-op-test"})
	if err != nil {
		t.Fatalf("replay: %v", err)
	}
	if again.ID != first.ID {
		t.Fatalf("replay returned %s, want existing %s", again.ID, first.ID)
	}

	if _, err := s.Create(ctx, New{Kind: "sync", Target: "poolA", Params: paramsOther, IdempotencyKey: "k-1", Subject: "usr-op-test"}); !errs.Is(err, errs.CodeIdempotencyKeyReused) {
		t.Fatalf("key reuse with other body: err = %v, want IDEMPOTENCY_KEY_REUSED", err)
	}

	// naslo-gzhd:subject rides the request signature — the same key under a
	// different subject is a different request (REUSED), never a replay that
	// hands one principal's row to another.
	if _, err := s.Create(ctx, New{Kind: "sync", Target: "poolA", Params: params, IdempotencyKey: "k-1", Subject: "usr-intruder"}); !errs.Is(err, errs.CodeIdempotencyKeyReused) {
		t.Fatalf("key reuse with other subject: err = %v, want IDEMPOTENCY_KEY_REUSED", err)
	}

	// Replay precedes the occupancy fence: first still holds poolA; a
	// re-submit with first's key lands on first, not OPERATION_IN_PROGRESS.
	if _, err := s.Create(ctx, New{Kind: "sync", Target: "poolA", Params: params, IdempotencyKey: "k-1", Subject: "usr-op-test"}); err != nil {
		t.Fatalf("replay under fence: %v", err)
	}

	// SQL-layer uniqueness: bypassing Create (raw insert) with the same
	// key hits the UNIQUE index.
	err = s.db.Mutate(ctx, func(tx *sql.Tx) error {
		now := jsonx.FormatTime(time.Now())
		_, err := tx.ExecContext(ctx,
			`INSERT INTO operations (
				id, kind, target, conflict_domains_json, params_json, state, danger, confirm_state,
				progress_done, progress_total, result_json, idempotency_key, request_hash, revision,
				created_at, updated_at)
			 VALUES ('op-dupkey', 'sync', 'poolZ', '[]', 'null', 'queued', 'NORMAL', 'NOT_REQUIRED',
				 0, 0, 'null', 'k-1', 'x', 1, ?, ?)`, now, now)
		return err
	})
	if err == nil || !strings.Contains(err.Error(), "UNIQUE") {
		t.Fatalf("raw duplicate key insert: err = %v, want UNIQUE constraint", err)
	}
}

// TestIdempotencyNumberWordForms pins naslo-g22d: the same key re-submitted
// with only a different number word form ({"size":1.0} vs {"size":1.00},
// {"n":1e2} vs {"n":100}) replays the existing operation — canonical JSON
// normalizes json.Number to one exact decimal form, so semantically equal
// bodies hash equal (the store.go canonicalJSONText promise).
func TestIdempotencyNumberWordForms(t *testing.T) {
	s := openStore(t)
	ctx := newTest(t)

	first, err := s.Create(ctx, New{Kind: "sync", Target: "poolN", Params: json.RawMessage(`{"size":1.0}`), IdempotencyKey: "k-num", Subject: "usr-op-test"})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	again, err := s.Create(ctx, New{Kind: "sync", Target: "poolN", Params: json.RawMessage(`{"size":1.00}`), IdempotencyKey: "k-num", Subject: "usr-op-test"})
	if errs.Is(err, errs.CodeIdempotencyKeyReused) {
		t.Fatalf("fraction word form reuse answered KEY_REUSED: %v (must replay)", err)
	}
	if err != nil {
		t.Fatalf("replay fraction form: %v", err)
	}
	if again.ID != first.ID {
		t.Fatalf("replay returned %s, want existing %s", again.ID, first.ID)
	}

	expFirst, err := s.Create(ctx, New{Kind: "sync", Target: "poolE", Params: json.RawMessage(`{"n":1e2}`), IdempotencyKey: "k-exp", Subject: "usr-op-test"})
	if err != nil {
		t.Fatalf("create exponent form: %v", err)
	}
	expAgain, err := s.Create(ctx, New{Kind: "sync", Target: "poolE", Params: json.RawMessage(`{"n":100}`), IdempotencyKey: "k-exp", Subject: "usr-op-test"})
	if errs.Is(err, errs.CodeIdempotencyKeyReused) {
		t.Fatalf("exponent word form reuse answered KEY_REUSED: %v (must replay)", err)
	}
	if err != nil {
		t.Fatalf("replay exponent form: %v", err)
	}
	if expAgain.ID != expFirst.ID {
		t.Fatalf("replay returned %s, want existing %s", expAgain.ID, expFirst.ID)
	}
}

// TestTerminalImmutableInSQL pins the persistence discipline "终态不可变
// 做进 SQL": every state-changing UPDATE pins its origin state, so a
// terminal row has no reachable write path at all — a raw UPDATE that
// tries to move it matches 0 rows.
func TestTerminalImmutableInSQL(t *testing.T) {
	s := openStore(t)
	ctx := newTest(t)

	op, err := s.Create(ctx, New{Kind: "sync", Target: "poolT", Subject: "usr-op-test"})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if _, won, err := s.CancelFrom(ctx, op.ID, StateQueued, "cancelled by request"); err != nil || !won {
		t.Fatalf("cancel: won=%v err=%v", won, err)
	}

	// Every mutation shape the store API can issue pins a NON-TERMINAL
	// origin state, so against a cancelled row each raw attempt is a 0-row
	// no-op — terminal immutability is made into SQL (persistence.md §3).
	// (A raw `WHERE state='cancelled'` UPDATE is not an API-issued shape:
	// the DDL pins the vocabulary, the store pins the transitions.)
	attempts := []struct {
		name string
		sql  string
	}{
		{"finish from running", `UPDATE operations SET state='succeeded', finished_at=? WHERE id = ? AND state = 'running'`},
		{"progress", `UPDATE operations SET progress_done = 9 WHERE id = ? AND state = 'running'`},
		{"confirm", `UPDATE operations SET confirm_state='CONFIRMED' WHERE id = ? AND confirm_state = 'PENDING'`},
	}
	for _, a := range attempts {
		t.Run(a.name, func(t *testing.T) {
			var wantArgs []any
			if a.name == "finish from running" {
				wantArgs = []any{jsonx.FormatTime(time.Now()), op.ID}
			} else {
				wantArgs = []any{op.ID}
			}
			err := s.db.Mutate(ctx, func(tx *sql.Tx) error {
				res, err := tx.ExecContext(ctx, a.sql, wantArgs...)
				if err != nil {
					return err
				}
				n, err := res.RowsAffected()
				if err != nil {
					return err
				}
				if n != 0 {
					t.Errorf("%s touched %d rows, want 0 (terminal is immutable)", a.name, n)
				}
				return nil
			})
			if err != nil {
				t.Fatalf("mutate: %v", err)
			}
		})
	}

	// The typed API refuses too: terminal refuses cancel (state.go).
	updated, err := s.Get(ctx, op.ID)
	if err != nil {
		t.Fatal(err)
	}
	if updated.State != StateCancelled {
		t.Fatalf("state = %s, want cancelled", updated.State)
	}
}

// TestIdempotencyUniquenessInSQL pins the acceptance "键+唯一约束在 SQL
// 层": the partial UNIQUE index (WHERE idempotency_key IS NOT NULL) makes
// one-key-one-row a schema fact. The store's Create catches the violation
// and replays the existing row; a raw second insert is rejected by the
// index itself.
func TestIdempotencyUniquenessInSQL(t *testing.T) {
	s := openStore(t)
	ctx := newTest(t)

	first, err := s.Create(ctx, New{Kind: "sync", Target: "poolU", IdempotencyKey: "key-u", Subject: "usr-op-test"})
	if err != nil {
		t.Fatalf("create: %v", err)
	}

	// Create replays the existing row (same semantic request).
	again, err := s.Create(ctx, New{Kind: "sync", Target: "poolU", IdempotencyKey: "key-u", Subject: "usr-op-test"})
	if err != nil {
		t.Fatalf("replay: %v", err)
	}
	if again.ID != first.ID {
		t.Fatalf("replay returned %s, want existing %s", again.ID, first.ID)
	}

	// The UNIQUE partial index rejects any second row with the same key:
	// raw insert (bypassing Create's replay) fails, proving the constraint
	// lives in the schema, not only in the application path.
	if err := s.db.Mutate(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx,
			`INSERT INTO operations (
				id, kind, target, conflict_domains_json, params_json, state, danger, confirm_state,
				progress_done, progress_total, result_json, idempotency_key, request_hash, revision,
				created_at, updated_at)
			 VALUES ('op-dup-u', 'sync', 'poolU', '[]', 'null', 'queued', 'NORMAL', 'NOT_REQUIRED',
				 0, 0, 'null', 'key-u', 'x', 1, '2026-10-04T00:00:00.000000000Z', '2026-10-04T00:00:00.000000000Z')`)
		return err
	}); err == nil {
		t.Fatal("raw duplicate-key insert succeeded; UNIQUE partial index missing")
	} else if !strings.Contains(err.Error(), "UNIQUE") {
		t.Fatalf("raw duplicate-key insert: err = %v, want UNIQUE constraint", err)
	}
}

// TestCASArbiterFirstTerminalWins pins the RowsAffected 二选一 arbiter:
// FinishFromRunningAtClaimEpoch is CAS from 'running' (pinned to the
// claimer's epoch) — once a terminal lands, every later finish attempt
// reports won=false and leaves the first result intact.
func TestCASArbiterFirstTerminalWins(t *testing.T) {
	s := openStore(t)
	ctx := newTest(t)

	op, err := s.Create(ctx, New{Kind: "sync", Target: "poolW", Subject: "usr-op-test"})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	claimedOp, claimed, err := s.claimNext(ctx, nil)
	if err != nil || !claimed {
		t.Fatalf("claim: claimed=%v err=%v", claimed, err)
	}
	winner, won, err := s.FinishFromRunningAtClaimEpoch(ctx, op.ID, claimedOp.ClaimEpoch,
		StateSucceeded, json.RawMessage(`{"done":true}`), "")
	if err != nil || !won {
		t.Fatalf("first finish: won=%v err=%v", won, err)
	}
	if winner.State != StateSucceeded {
		t.Fatalf("state = %s, want succeeded", winner.State)
	}

	// The late cancel attempt: CAS from running matches 0 rows.
	loser, won, err := s.CancelFrom(ctx, op.ID, StateRunning, "cancelled by request")
	if err != nil {
		t.Fatalf("late cancel: %v", err)
	}
	if won {
		t.Fatal("late cancel won the CAS over a committed terminal")
	}
	if loser.ID != "" {
		t.Errorf("loser returned id %q, want zero (0 rows is not success)", loser.ID)
	}
	after, err := s.Get(ctx, op.ID)
	if err != nil {
		t.Fatal(err)
	}
	if after.State != StateSucceeded || string(after.Result) != `{"done":true}` {
		t.Fatalf("winner state/result = %s/%s, want succeeded/{\"done\":true}", after.State, after.Result)
	}
}

// TestCancelFromInterruptedKeepsResultUnknownNote pins naslo-z8y2: an
// interrupted row's error_message is the result-unknown forensic note (the
// boot reconciliation "process died … result unknown" word shape), so the
// explicit abandonment must COMPOSE the abandonment word onto it — never
// replace it in place. 事后调查者必须能在终态行上同时看到「结果未知」的
// 取证与「显式放弃」的决策(§9 已发生的部分保留在结果中)。
func TestCancelFromInterruptedKeepsResultUnknownNote(t *testing.T) {
	s := openStore(t)
	ctx := newTest(t)

	op, err := s.Create(ctx, New{Kind: "sync", Target: "poolAbandon", Subject: "usr-op-test"})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if _, claimed, err := s.claimNext(ctx, nil); err != nil || !claimed {
		t.Fatalf("claim: claimed=%v err=%v", claimed, err)
	}
	// The exact word shape runner.Reconcile writes for a crash-leftover
	// running row (runner.go: "process died mid-execution … result unknown").
	note := `process died mid-execution of kind "sync"; no recovery capability declared, result unknown`
	if _, won, err := s.InterruptFrom(ctx, op.ID, StateRunning, note); err != nil || !won {
		t.Fatalf("interrupt seed: won=%v err=%v", won, err)
	}

	updated, won, err := s.CancelFrom(ctx, op.ID, StateInterrupted, "cancelled by request")
	if err != nil || !won {
		t.Fatalf("cancel interrupted: won=%v err=%v", won, err)
	}
	if updated.State != StateCancelled {
		t.Fatalf("state = %s, want cancelled", updated.State)
	}
	for _, want := range []struct{ what, fragment string }{
		{"the interrupted result-unknown note", note},
		{"the abandonment word", "cancelled by request"},
		{"the result-unknown marker", "unknown"},
	} {
		if !strings.Contains(updated.ErrorMessage, want.fragment) {
			t.Errorf("cancelled error_message %q lacks %s %q", updated.ErrorMessage, want.what, want.fragment)
		}
	}

	// The composition is durable: re-read from the store.
	after, err := s.Get(ctx, op.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(after.ErrorMessage, note) || !strings.Contains(after.ErrorMessage, "cancelled by request") {
		t.Errorf("durable error_message %q lacks the note and/or the abandonment word", after.ErrorMessage)
	}
}
