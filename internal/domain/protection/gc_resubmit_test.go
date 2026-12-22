package protection

// gc_resubmit_test.go — GC 显式重提交面(naslo-scbx.1)的验收钉测。裁决
// 语境(naslo-scbx DESIGN):同幂等键同请求的 FAILED Operation 是终态,
// 自动调度永续重放它(naslo-scbx 取证钉测,本票不改);用户显式重提交
// 创建关联原失败 Operation 的新尝试,使用独立(auto 键空间之外)且自身
// 可幂等重放的尝试身份;执行前重新验证候选健康/存在性/KeepLast;确认后
// 候选集或摘要变化 → 拒绝过期确认要求重新确认;确定性条件不满足 → typed
// 直接拒绝,绝不自动重试。

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"naslo/internal/errs"
	"naslo/internal/jsonx"
	"naslo/internal/operation"
)

// resubmitScene seeds the standard three-point world (keepLast 1: p1/p2
// eligible, p3 the floor) and lands the fully-resisted failed GC.
type resubmitScene struct {
	f      *fixture
	task   BackupTask
	p1     RecoveryPoint
	p2     RecoveryPoint
	floor  RecoveryPoint
	failed operation.Operation
}

func newResubmitScene(t *testing.T) *resubmitScene {
	f := newFixture(t)
	task := f.createTask("nightly", `{}`, `{"keepLast":1}`)
	base := time.Date(2026, 10, 1, 12, 0, 0, 0, time.UTC)
	s := &resubmitScene{
		f:     f,
		task:  task,
		p1:    f.seedPoint(task, task.UID+"@m1", "", base),
		p2:    f.seedPoint(task, task.UID+"@m2", "", base.Add(time.Hour)),
		floor: f.seedPoint(task, task.UID+"@m3", "", base.Add(2*time.Hour)),
	}
	// Every target resists the forget: the whole set lands failed, the
	// ledger keeps every row, the candidate set cannot drift on its own.
	s.f.engine.removeStill = []string{s.p1.SnapshotID, s.p2.SnapshotID}
	s.failed = s.f.waitTerminal(s.f.mustSubmitGC(task).ID)
	if s.failed.State != operation.StateFailed {
		t.Fatalf("fully-resisted GC landed %s, want failed", s.failed.State)
	}
	// The resistance was transient: the repository forgets normally now.
	s.f.engine.mu.Lock()
	s.f.engine.removeStill = nil
	s.f.engine.mu.Unlock()
	return s
}

// TestGCResubmitCreatesLinkedOperationAndReplaysRequest (验收①): the
// explicit resubmit creates a NEW DANGEROUS operation linked to the failed
// one (params carry the link and the frozen decided set); the duplicate of
// the SAME request replays that same new operation; confirmation is bound
// to the submitting principal and drives the frozen set to execution.
func TestGCResubmitCreatesLinkedOperationAndReplaysRequest(t *testing.T) {
	s := newResubmitScene(t)
	f := s.f
	ctx := f.t.Context()

	sub, err := f.svc.ResubmitGC(ctx, "alice", s.task.UID, s.failed.ID)
	if err != nil {
		t.Fatalf("ResubmitGC: %v", err)
	}
	if sub.ID == s.failed.ID {
		t.Fatal("explicit resubmit replayed the failed operation; want a NEW linked attempt")
	}
	if sub.Kind != KindBackupGCResubmit {
		t.Fatalf("resubmit kind = %s, want %s", sub.Kind, KindBackupGCResubmit)
	}
	if sub.State != operation.StateQueued || sub.Danger != operation.DangerDangerous || sub.Confirm != operation.ConfirmPending {
		t.Fatalf("resubmit parked wrong: state=%s danger=%s confirm=%s, want queued/DANGEROUS/PENDING",
			sub.State, sub.Danger, sub.Confirm)
	}
	var p gcResubmitParams
	if err := jsonx.DecodeStrict(sub.Params, &p); err != nil {
		t.Fatalf("resubmit params are not a resubmit plan: %v", err)
	}
	if p.TaskUID != s.task.UID || p.ResubmitOf != s.failed.ID || p.Submitter != "alice" {
		t.Fatalf("resubmit params binding wrong: %+v", p)
	}
	digest, err := DecidedSetDigest([]string{s.p1.SnapshotID, s.p2.SnapshotID})
	if err != nil {
		t.Fatal(err)
	}
	if p.SetDigest != digest || strings.Join(p.IDs, ",") != strings.Join(sortedCopy([]string{s.p1.SnapshotID, s.p2.SnapshotID}), ",") {
		t.Fatalf("resubmit froze the wrong decided set: %+v", p)
	}
	if got := f.engine.removals(); len(got) != 0 {
		t.Fatalf("unconfirmed resubmit reached the engine: %v", got)
	}

	// The duplicate of the same request is the SAME new operation (幂等重放).
	again, err := f.svc.ResubmitGC(ctx, "alice", s.task.UID, s.failed.ID)
	if err != nil {
		t.Fatalf("duplicate ResubmitGC: %v", err)
	}
	if again.ID != sub.ID {
		t.Fatalf("duplicate request created %s, want the replay of %s", again.ID, sub.ID)
	}

	// Confirmation is bound to the submitting principal (naslo-3ytn 纪律).
	if _, err := f.svc.ConfirmGCResubmit(ctx, "bob", sub.ID); !errs.Is(err, errs.CodePermissionDenied) {
		t.Fatalf("confirm by another principal = %v, want PERMISSION_DENIED", err)
	}
	if op, gerr := f.runner.Get(ctx, sub.ID); gerr != nil || op.Confirm != operation.ConfirmPending {
		t.Fatalf("refused confirm moved the confirm state: %+v, %v", op.Confirm, gerr)
	}

	// The right principal records the confirmation and drives execution.
	if _, err := f.svc.ConfirmGCResubmit(ctx, "alice", sub.ID); err != nil {
		t.Fatalf("ConfirmGCResubmit: %v", err)
	}
	done := f.waitTerminal(sub.ID)
	if done.State != operation.StateSucceeded {
		t.Fatalf("resubmitted GC landed %s (%s)", done.State, done.ErrorMessage)
	}
	assertRemoved(t, f, s.p1)
	assertRemoved(t, f, s.p2)
	assertActive(t, f, s.floor)
	var res gcResult
	if err := json.Unmarshal(done.Result, &res); err != nil {
		t.Fatalf("result is not a gc result: %v", err)
	}
	if len(res.Removed) != 2 {
		t.Fatalf("removed = %v, want exactly the frozen set", res.Removed)
	}
}

// TestGCResubmitTypedRefusals (验收⑤): deterministic conditions refuse at
// the door — typed, before any operation is created or engine touched.
func TestGCResubmitTypedRefusals(t *testing.T) {
	t.Run("empty submitter and unknown original", func(t *testing.T) {
		s := newResubmitScene(t)
		if _, err := s.f.svc.ResubmitGC(s.f.t.Context(), "", s.task.UID, s.failed.ID); !errs.Is(err, errs.CodeSchemaInvalid) {
			t.Fatalf("empty submitter = %v, want SCHEMA_INVALID", err)
		}
		if _, err := s.f.svc.ResubmitGC(s.f.t.Context(), "alice", s.task.UID, "op-missing0000000000000"); !errs.Is(err, errs.CodeNotFound) {
			t.Fatalf("unknown original = %v, want NOT_FOUND", err)
		}
	})

	t.Run("original kind is not a GC operation", func(t *testing.T) {
		s := newResubmitScene(t)
		runOp, err := s.f.svc.SubmitRun(s.f.t.Context(), "usr-gzhd-manual", s.task.UID)
		if err != nil {
			t.Fatalf("SubmitRun: %v", err)
		}
		done := s.f.waitTerminal(runOp.ID)
		if _, err := s.f.svc.ResubmitGC(s.f.t.Context(), "alice", s.task.UID, done.ID); !errs.Is(err, errs.CodeSchemaInvalid) {
			t.Fatalf("resubmit of a %s op = %v, want SCHEMA_INVALID", done.Kind, err)
		}
	})

	t.Run("original is not FAILED", func(t *testing.T) {
		s := newResubmitScene(t)
		// An interrupted GC is non-terminal: its recovery is the Settle
		// re-observation, never a resubmit. A fourth point re-arms the auto
		// axis with a new digest (the failed op replays verbatim otherwise).
		s.f.engine.mu.Lock()
		s.f.engine.removeErr = fmt.Errorf("fake forget killed: %w", ErrUncertain)
		s.f.engine.mu.Unlock()
		s.f.seedPoint(s.task, s.task.UID+"@m4", "", time.Date(2026, 10, 1, 12, 0, 0, 0, time.UTC).Add(3*time.Hour))
		interrupted := s.f.mustSubmitGC(s.task)
		if interrupted.ID == s.failed.ID {
			t.Fatal("grown set replayed the old failed op; want a fresh operation")
		}
		s.f.waitInterrupted(interrupted.ID)
		if _, err := s.f.svc.ResubmitGC(s.f.t.Context(), "alice", s.task.UID, interrupted.ID); !errs.Is(err, errs.CodePreconditionRequired) {
			t.Fatalf("resubmit of an interrupted GC = %v, want PRECONDITION_REQUIRED", err)
		}
		s.f.engine.mu.Lock()
		s.f.engine.removeErr = nil
		s.f.engine.mu.Unlock()

		// A succeeded GC has nothing left to retry either.
		other := s.f.createTask("healthy", `{}`, `{"keepLast":1}`)
		base := time.Date(2026, 10, 1, 12, 0, 0, 0, time.UTC)
		s.f.seedPoint(other, other.UID+"@m1", "", base)
		s.f.seedPoint(other, other.UID+"@m2", "", base.Add(time.Hour))
		s.f.seedPoint(other, other.UID+"@m3", "", base.Add(2*time.Hour))
		succeeded := s.f.waitTerminal(s.f.mustSubmitGC(other).ID)
		if succeeded.State != operation.StateSucceeded {
			t.Fatalf("healthy GC landed %s (%s)", succeeded.State, succeeded.ErrorMessage)
		}
		if _, err := s.f.svc.ResubmitGC(s.f.t.Context(), "alice", other.UID, succeeded.ID); !errs.Is(err, errs.CodePreconditionRequired) {
			t.Fatalf("resubmit of a succeeded GC = %v, want PRECONDITION_REQUIRED", err)
		}
	})

	t.Run("original belongs to another task", func(t *testing.T) {
		s := newResubmitScene(t)
		other := s.f.createTask("other", `{}`, `{"keepLast":1}`)
		if _, err := s.f.svc.ResubmitGC(s.f.t.Context(), "alice", other.UID, s.failed.ID); !errs.Is(err, errs.CodeSchemaInvalid) {
			t.Fatalf("cross-task resubmit = %v, want SCHEMA_INVALID", err)
		}
	})

	t.Run("retention disabled since the failure", func(t *testing.T) {
		s := newResubmitScene(t)
		if err := setRetentionJSON(s.f, s.task.UID, `{}`); err != nil {
			t.Fatal(err)
		}
		if _, err := s.f.svc.ResubmitGC(s.f.t.Context(), "alice", s.task.UID, s.failed.ID); !errs.Is(err, errs.CodePreconditionRequired) {
			t.Fatalf("resubmit without a policy = %v, want PRECONDITION_REQUIRED", err)
		}
	})

	t.Run("no eligible candidates remain", func(t *testing.T) {
		// Both candidates turned damaged: the health re-observation at the
		// door leaves nothing to decide (受损点不充数也不清理).
		s := newResubmitScene(t)
		if _, err := MarkIntegrity(s.f.t.Context(), s.f.db, s.task.UID, s.p1.SnapshotID, PointIntegrityDamaged); err != nil {
			t.Fatal(err)
		}
		if _, err := MarkIntegrity(s.f.t.Context(), s.f.db, s.task.UID, s.p2.SnapshotID, PointIntegrityDamaged); err != nil {
			t.Fatal(err)
		}
		if _, err := s.f.svc.ResubmitGC(s.f.t.Context(), "alice", s.task.UID, s.failed.ID); !errs.Is(err, errs.CodePreconditionRequired) {
			t.Fatalf("resubmit with only damaged candidates = %v, want PRECONDITION_REQUIRED", err)
		}
	})
}

// TestGCResubmitReverifiesSetBeforeExecution (验收②③): the execution face
// re-derives the decided set from the CURRENT ledger (health × presence ×
// KeepLast) and refuses the stale confirmation on any drift — re-plan and
// re-confirm, never widen. A fresh explicit request then converges on the
// re-derived set (the user is the retry escalation; no auto attempt).
func TestGCResubmitReverifiesSetBeforeExecution(t *testing.T) {
	t.Run("candidate health drifted after confirmation", func(t *testing.T) {
		s := newResubmitScene(t)
		f := s.f
		sub, err := f.svc.ResubmitGC(f.t.Context(), "alice", s.task.UID, s.failed.ID)
		if err != nil {
			t.Fatalf("ResubmitGC: %v", err)
		}
		if _, err := MarkIntegrity(f.t.Context(), f.db, s.task.UID, s.p2.SnapshotID, PointIntegrityDamaged); err != nil {
			t.Fatal(err)
		}
		if _, err := f.svc.ConfirmGCResubmit(f.t.Context(), "alice", sub.ID); err != nil {
			t.Fatalf("ConfirmGCResubmit: %v", err)
		}
		done := f.waitTerminal(sub.ID)
		if done.State != operation.StateFailed {
			t.Fatalf("drifted-set resubmit landed %s, want failed", done.State)
		}
		if !strings.Contains(done.ErrorMessage, "re-plan and re-confirm") {
			t.Fatalf("drift refusal does not name the recovery path: %s", done.ErrorMessage)
		}
		if got := f.engine.removals(); len(got) != 0 {
			t.Fatalf("drifted confirmation reached the engine: %v", got)
		}
		assertActive(t, f, s.p1)
		assertActive(t, f, s.p2)

		// Convergence: a NEW explicit request re-derives the current set
		// (the damaged p2 drops out) and re-arms a fresh attempt.
		sub2, err := f.svc.ResubmitGC(f.t.Context(), "alice", s.task.UID, s.failed.ID)
		if err != nil {
			t.Fatalf("re-request after drift refusal: %v", err)
		}
		if sub2.ID == sub.ID {
			t.Fatal("re-request replayed the drift-failed attempt; want a fresh re-derived attempt")
		}
		var p gcResubmitParams
		if err := jsonx.DecodeStrict(sub2.Params, &p); err != nil {
			t.Fatal(err)
		}
		if strings.Join(p.IDs, ",") != s.p1.SnapshotID {
			t.Fatalf("re-derived set = %v, want [%s]", p.IDs, s.p1.SnapshotID)
		}
		if _, err := f.svc.ConfirmGCResubmit(f.t.Context(), "alice", sub2.ID); err != nil {
			t.Fatalf("ConfirmGCResubmit: %v", err)
		}
		done2 := f.waitTerminal(sub2.ID)
		if done2.State != operation.StateSucceeded {
			t.Fatalf("re-derived resubmit landed %s (%s)", done2.State, done2.ErrorMessage)
		}
		assertRemoved(t, f, s.p1)
		assertActive(t, f, s.p2) // 受损点不清理
		assertActive(t, f, s.floor)
	})

	t.Run("keep floor moved after confirmation", func(t *testing.T) {
		s := newResubmitScene(t)
		f := s.f
		sub, err := f.svc.ResubmitGC(f.t.Context(), "alice", s.task.UID, s.failed.ID)
		if err != nil {
			t.Fatalf("ResubmitGC: %v", err)
		}
		if err := setRetentionJSON(f, s.task.UID, `{"keepLast":2}`); err != nil {
			t.Fatal(err)
		}
		if _, err := f.svc.ConfirmGCResubmit(f.t.Context(), "alice", sub.ID); err != nil {
			t.Fatalf("ConfirmGCResubmit: %v", err)
		}
		done := f.waitTerminal(sub.ID)
		if done.State != operation.StateFailed {
			t.Fatalf("keep-floor drift landed %s, want failed", done.State)
		}
		if !strings.Contains(done.ErrorMessage, "re-plan and re-confirm") {
			t.Fatalf("drift refusal does not name the recovery path: %s", done.ErrorMessage)
		}
		if got := f.engine.removals(); len(got) != 0 {
			t.Fatalf("drifted confirmation reached the engine: %v", got)
		}
		assertActive(t, f, s.p1)
		assertActive(t, f, s.p2)
	})
}

// TestGCResubmitForgedLinkRefused: a hand-crafted params doc whose link
// does not point at a FAILED GC operation is a forged lineage — the
// execution face re-checks the link from its own read and refuses before
// any engine touch.
func TestGCResubmitForgedLinkRefused(t *testing.T) {
	s := newResubmitScene(t)
	f := s.f
	ctx := f.t.Context()

	runOp, err := f.svc.SubmitRun(ctx, "usr-gzhd-manual", s.task.UID)
	if err != nil {
		t.Fatalf("SubmitRun: %v", err)
	}
	runDone := f.waitTerminal(runOp.ID)

	// The forged doc freezes the CURRENTLY decided set (the manual run's
	// point is the new floor, so the candidates are the three older
	// healthy points) so the only lie is the lineage: the link points at
	// a succeeded RUN operation, not a FAILED GC.
	ids := sortedCopy([]string{s.p1.SnapshotID, s.p2.SnapshotID, s.floor.SnapshotID})
	digest, err := DecidedSetDigest(ids)
	if err != nil {
		t.Fatal(err)
	}
	params, err := json.Marshal(gcResubmitParams{
		TaskUID: s.task.UID, IDs: ids, SetDigest: digest,
		ResubmitOf: runDone.ID, Submitter: "alice",
	})
	if err != nil {
		t.Fatal(err)
	}
	op, err := f.runner.Submit(ctx, operation.New{
		Kind:           KindBackupGCResubmit,
		Target:         s.task.UID,
		Domains:        []string{BackupDomain(s.task.UID)},
		Params:         params,
		Danger:         operation.DangerDangerous,
		IdempotencyKey: "test-forged-link:" + runDone.ID,
		Subject:        "usr-op-test"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.runner.Confirm(ctx, op.ID); err != nil {
		t.Fatalf("Confirm: %v", err)
	}
	done := f.waitTerminal(op.ID)
	if done.State != operation.StateFailed {
		t.Fatalf("forged-link resubmit landed %s, want failed", done.State)
	}
	if got := f.engine.removals(); len(got) != 0 {
		t.Fatalf("forged plan reached the engine: %v", got)
	}
	assertActive(t, f, s.p1)
	assertActive(t, f, s.p2)
}

// TestScheduledGCUnchangedByResubmitEntry (验收④): the explicit entry never
// moves the auto axis. While the resubmit parks, the scheduled SubmitGC is
// fenced (no auto attempt is minted); after the explicit attempt is
// cancelled, the scheduled SubmitGC still replays the ORIGINAL failed
// operation verbatim — the resubmit op never becomes the auto replay
// target, and no attempt counter is consulted.
func TestScheduledGCUnchangedByResubmitEntry(t *testing.T) {
	s := newResubmitScene(t)
	f := s.f
	ctx := f.t.Context()

	sub, err := f.svc.ResubmitGC(ctx, "alice", s.task.UID, s.failed.ID)
	if err != nil {
		t.Fatalf("ResubmitGC: %v", err)
	}
	// While the resubmit parks, the scheduled SubmitGC over the SAME set
	// still replays the ORIGINAL failed operation verbatim (幂等重放先于
	// 占用检查,§9) — the auto axis never adopts the resubmit and never
	// mints a new attempt (验收④).
	auto := f.mustSubmitGC(s.task)
	if auto.ID != s.failed.ID {
		t.Fatalf("scheduled SubmitGC created %s, want the replay of %s", auto.ID, s.failed.ID)
	}
	if auto.State != operation.StateFailed {
		t.Fatalf("auto replay state = %s, want the recorded failed", auto.State)
	}
	if got := f.engine.removals(); len(got) != 0 {
		t.Fatalf("auto replay re-ran the engine: %v", got)
	}

	if _, err := f.runner.Cancel(ctx, sub.ID); err != nil {
		t.Fatalf("Cancel: %v", err)
	}
	done := f.waitTerminal(sub.ID)
	if done.State != operation.StateCancelled {
		t.Fatalf("cancelled resubmit landed %s, want cancelled", done.State)
	}

	// The duplicate of the cancelled request replays it (terminal replay —
	// the request was answered; only a set change re-arms the identity).
	replay, err := f.svc.ResubmitGC(ctx, "alice", s.task.UID, s.failed.ID)
	if err != nil {
		t.Fatalf("ResubmitGC after cancel: %v", err)
	}
	if replay.ID != sub.ID || replay.State != operation.StateCancelled {
		t.Fatalf("re-request after cancel = %s/%s, want the cancelled replay %s",
			replay.ID, replay.State, sub.ID)
	}

	// The auto axis is untouched: same decided set → the ORIGINAL failed
	// operation replays verbatim; the engine is never re-run by it.
	op2 := f.mustSubmitGC(s.task)
	if op2.ID != s.failed.ID {
		t.Fatalf("scheduled resubmit created %s, want the replay of %s", op2.ID, s.failed.ID)
	}
	if op2.State != operation.StateFailed {
		t.Fatalf("replayed operation state = %s, want the recorded failed", op2.State)
	}
	if got := f.engine.removals(); len(got) != 0 {
		t.Fatalf("auto replay re-ran the engine: %v", got)
	}

	// A real set change re-arms BOTH axes independently: the auto axis gets
	// a new digest (and would run it), the explicit request mints a new
	// attempt linked to the same failed operation.
	p4 := f.seedPoint(s.task, s.task.UID+"@m4", "", time.Date(2026, 10, 1, 12, 0, 0, 0, time.UTC).Add(3*time.Hour))
	sub2, err := f.svc.ResubmitGC(ctx, "alice", s.task.UID, s.failed.ID)
	if err != nil {
		t.Fatalf("set-changed ResubmitGC: %v", err)
	}
	if sub2.ID == sub.ID {
		t.Fatal("set change kept the old resubmit identity; want a new attempt")
	}
	var p gcResubmitParams
	if err := jsonx.DecodeStrict(sub2.Params, &p); err != nil {
		t.Fatal(err)
	}
	want := sortedCopy([]string{s.p1.SnapshotID, s.p2.SnapshotID, s.floor.SnapshotID})
	if strings.Join(p.IDs, ",") != strings.Join(want, ",") {
		t.Fatalf("set-changed attempt froze %v, want %v", p.IDs, want)
	}
	assertActive(t, f, p4)
}

// setRetentionJSON flips the retention document (white-box test seam; no
// task update API ships in this ticket — the same posture as setTaskEnabled).
func setRetentionJSON(f *fixture, uid, retention string) error {
	return f.db.Mutate(context.Background(), func(tx *sql.Tx) error {
		res, err := tx.ExecContext(context.Background(),
			`UPDATE backup_tasks SET retention_json = ? WHERE uid = ?`, retention, uid)
		if err != nil {
			return err
		}
		n, err := res.RowsAffected()
		if err != nil {
			return err
		}
		if n != 1 {
			return errs.E(errs.CodeInternal, fmt.Sprintf("retention flip touched %d rows", n))
		}
		return nil
	})
}
