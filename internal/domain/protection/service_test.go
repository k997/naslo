package protection

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"naslo/internal/errs"
	"naslo/internal/operation"
)

const testSlot = "20261005"

// slotRunKey is the deterministic runKey of the test slot.
func slotRunKey(task BackupTask) string { return RunKeyForSlot(task.UID, testSlot) }

func TestCreateTaskValidation(t *testing.T) {
	f := newFixture(t)
	ctx := f.t.Context()

	cases := []struct {
		why    string
		spec   TaskSpec
		throws errs.Code
	}{
		{"empty name", TaskSpec{Source: "/s", Target: "/t", ScheduleJSON: []byte(`{}`), RetentionJSON: []byte(`{}`)}, errs.CodeSchemaInvalid},
		{"relative source", TaskSpec{Name: "n", Source: "srv/data", Target: "/t", ScheduleJSON: []byte(`{}`), RetentionJSON: []byte(`{}`)}, errs.CodeSchemaInvalid},
		{"flag-shaped source", TaskSpec{Name: "n", Source: "-srv", Target: "/t", ScheduleJSON: []byte(`{}`), RetentionJSON: []byte(`{}`)}, errs.CodeSchemaInvalid},
		{"relative target", TaskSpec{Name: "n", Source: "/s", Target: "backup/repo", ScheduleJSON: []byte(`{}`), RetentionJSON: []byte(`{}`)}, errs.CodeSchemaInvalid},
		{"unexplainable schedule", TaskSpec{Name: "n", Source: "/s", Target: "/t", ScheduleJSON: []byte(`{"weekly":"mon"}`), RetentionJSON: []byte(`{}`)}, errs.CodeSchemaInvalid},
		{"negative keepLast", TaskSpec{Name: "n", Source: "/s", Target: "/t", ScheduleJSON: []byte(`{}`), RetentionJSON: []byte(`{"keepLast":-1}`)}, errs.CodeSchemaInvalid},
		{"s3 target with credential face", TaskSpec{Name: "n", Source: "/s", Target: "s3:http://key:secret@objects.test:9000/bkt", ScheduleJSON: []byte(`{}`), RetentionJSON: []byte(`{}`)}, errs.CodeSchemaInvalid},
		{"s3 target with query face", TaskSpec{Name: "n", Source: "/s", Target: "s3:objects.test:9000/bkt?x=1", ScheduleJSON: []byte(`{}`), RetentionJSON: []byte(`{}`)}, errs.CodeSchemaInvalid},
		{"s3 target empty body", TaskSpec{Name: "n", Source: "/s", Target: "s3:", ScheduleJSON: []byte(`{}`), RetentionJSON: []byte(`{}`)}, errs.CodeSchemaInvalid},
	}
	for _, c := range cases {
		if _, err := CreateTask(ctx, f.db, c.spec); !errs.Is(err, c.throws) {
			t.Errorf("%s: CreateTask error = %v, want code %s", c.why, err, c.throws)
		}
	}

	// Happy path: the row reads back with its vocabulary re-pinned.
	task, err := CreateTask(ctx, f.db, TaskSpec{
		Name: "nightly", Source: "/srv/data", Target: "sftp:bk@host:/srv/repo",
		ScheduleJSON: []byte(`{"dailyAtUtc":"03:00"}`), RetentionJSON: []byte(`{"keepLast":7}`),
	})
	if err != nil {
		t.Fatalf("CreateTask: %v", err)
	}
	if !taskUIDWellFormed(task.UID) || task.Revision != 1 || !task.Enabled {
		t.Fatalf("task read-back is wrong: %+v", task)
	}
	if task.Schedule.DailyAtUTC != "03:00" || task.Retention.KeepLast != 7 {
		t.Fatalf("vocabulary not re-pinned: %+v", task)
	}
	got, err := GetTask(ctx, f.db, task.UID)
	if err != nil || got.UID != task.UID {
		t.Fatalf("GetTask: %+v, %v", got, err)
	}
	if _, err := GetTask(ctx, f.db, "bkt-missing00000000000000"); !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("GetTask(missing) = %v, want NOT_FOUND", err)
	}
	tasks, err := ListTasks(ctx, f.db)
	if err != nil || len(tasks) != 1 {
		t.Fatalf("ListTasks: %d tasks, %v", len(tasks), err)
	}
}

// TestCreateTaskS3TargetVocabulary (naslo-dpt.5): the s3: object-storage
// target admits in BOTH canonical location forms, the row stores the
// LOCATION WORD only (never credential material) and reads back verbatim.
func TestCreateTaskS3TargetVocabulary(t *testing.T) {
	f := newFixture(t)
	ctx := f.t.Context()
	for _, target := range []string{
		"s3:http://objects.test:9000/naslo-bkt",
		"s3:objects.test/naslo-bkt/restic",
	} {
		task, err := CreateTask(ctx, f.db, TaskSpec{
			Name: "s3", Source: "/srv/data", Target: target,
			ScheduleJSON: []byte(`{}`), RetentionJSON: []byte(`{"keepLast":3}`),
		})
		if err != nil {
			t.Fatalf("CreateTask(%s): %v", target, err)
		}
		got, err := GetTask(ctx, f.db, task.UID)
		if err != nil || got.Target != target {
			t.Fatalf("s3 target read-back: %q, %v", got.Target, err)
		}
	}
}

// TestRunResumeCapture is the fresh-slot leg: no artifact, no ledger row →
// resume captures with the deterministic tag; the point lands anchored.
func TestRunResumeCapture(t *testing.T) {
	f := newFixture(t)
	task := f.createTask("nightly", `{}`, `{"keepLast":2}`)
	runKey := slotRunKey(task)
	op := f.admitRunFor(task, runKey, testSlot)
	done := f.waitTerminal(op.ID)

	if done.State != operation.StateSucceeded {
		t.Fatalf("operation state = %s (%s), want succeeded", done.State, done.ErrorMessage)
	}
	if f.engine.captureCount() != 1 {
		t.Fatalf("captures = %d, want 1", f.engine.captureCount())
	}
	point := f.requirePoint(runKey)
	if point.State != PointStateActive || point.Accessibility != PointAccessibilityPresent ||
		point.Integrity != PointIntegrityHealthy || point.Verification != PointVerificationManifest {
		t.Fatalf("point axes wrong: %+v", point)
	}
	if point.Tag != TagFor(PointUIDFor(runKey)) || len(point.SnapshotID) != 64 {
		t.Fatalf("point identity wrong: %+v", point)
	}
	if point.Slot != testSlot || point.TaskUID != task.UID {
		t.Fatalf("point binding wrong: %+v", point)
	}
	var result runResult
	if err := json.Unmarshal(done.Result, &result); err != nil {
		t.Fatalf("result is not a run result: %v", err)
	}
	if result.SnapshotID != point.SnapshotID || result.Adopted || result.AlreadyAccepted {
		t.Fatalf("result wrong: %+v", result)
	}
	// The anchored digest must survive re-derivation (§8.1 验收锚定).
	if err := f.engine.VerifyAnchored(context.Background(), point.Tag, point.SnapshotID, point.ManifestDigest); err != nil {
		t.Fatalf("anchored digest does not re-derive: %v", err)
	}
}

// TestRunAdoptArtifactPresent is the adopt leg: the engine artifact is
// already there (crash between capture and acceptance), the ledger has no
// row → adopt, zero recapture, control-plane admission only.
func TestRunAdoptArtifactPresent(t *testing.T) {
	f := newFixture(t)
	task := f.createTask("nightly", `{}`, `{}`)
	runKey := slotRunKey(task)
	tag := TagFor(PointUIDFor(runKey))
	f.engine.seedArtifact(tag, strings.Repeat("ab", 32))

	op := f.admitRunFor(task, runKey, testSlot)
	done := f.waitTerminal(op.ID)

	if done.State != operation.StateSucceeded {
		t.Fatalf("adopt run landed %s (%s), want succeeded", done.State, done.ErrorMessage)
	}
	if f.engine.captureCount() != 0 {
		t.Fatalf("adopt re-captured (%d attempts), want zero redo", f.engine.captureCount())
	}
	point := f.requirePoint(runKey)
	if point.SnapshotID != strings.Repeat("ab", 32) {
		t.Fatalf("adopted point bound the wrong snapshot: %s", point.SnapshotID)
	}
	var result runResult
	_ = json.Unmarshal(done.Result, &result)
	if !result.Adopted {
		t.Fatalf("result does not record adoption: %+v", result)
	}
}

// TestRunAlreadyAcceptedNoRedo is leg one: the ledger row exists (crash
// between acceptance commit and the operation terminal) — the re-run lands
// success without touching the engine.
func TestRunAlreadyAcceptedNoRedo(t *testing.T) {
	f := newFixture(t)
	task := f.createTask("nightly", `{}`, `{}`)
	runKey := slotRunKey(task)
	f.seedPoint(task, runKey, testSlot, time.Now())

	// A second process re-admits the same slot: same params, fresh
	// idempotency key (the original operation row is presumed lost in the
	// crash window) — the store creates a real second operation.
	params, _ := json.Marshal(runParams{TaskUID: task.UID, RunKey: runKey, Slot: testSlot, Tag: TagFor(PointUIDFor(runKey))})
	op, err := f.runner.Submit(context.Background(), operation.New{
		Kind: KindBackupRun, Target: task.UID, Domains: []string{BackupDomain(task.UID)},
		Params: params, IdempotencyKey: "test-replay:" + runKey,
		Subject: "usr-op-test"})
	if err != nil {
		t.Fatalf("resubmit: %v", err)
	}
	done := f.waitTerminal(op.ID)
	if done.State != operation.StateSucceeded {
		t.Fatalf("already-accepted run landed %s (%s)", done.State, done.ErrorMessage)
	}
	if f.engine.captureCount() != 0 {
		t.Fatalf("leg one re-captured: %d attempts", f.engine.captureCount())
	}
	var result runResult
	_ = json.Unmarshal(done.Result, &result)
	if !result.AlreadyAccepted {
		t.Fatalf("result does not record alreadyAccepted: %+v", result)
	}
}

// TestRunAmbiguousReadbackRefused: two snapshots carry the tag — the
// read-back is ambiguous, the run fails, nothing is picked.
func TestRunAmbiguousReadbackRefused(t *testing.T) {
	f := newFixture(t)
	task := f.createTask("nightly", `{}`, `{}`)
	runKey := slotRunKey(task)
	tag := TagFor(PointUIDFor(runKey))
	f.engine.seedArtifact(tag, strings.Repeat("01", 32))
	f.engine.seedArtifact(tag, strings.Repeat("02", 32))

	op := f.waitTerminal(f.admitRunFor(task, runKey, testSlot).ID)
	if op.State != operation.StateFailed {
		t.Fatalf("ambiguous read-back landed %s, want failed", op.State)
	}
	f.requireNoPoint(runKey)
	if f.engine.captureCount() != 0 {
		t.Fatal("ambiguous read-back triggered a capture")
	}
}

// TestRunCaptureFailureConsumesAttempt: a typed capture failure fails the
// run, leaves the ledger untouched; the consumed slot is not retried (the
// next slot is a new decision — 补一次,不无限重试).
func TestRunCaptureFailureConsumesAttempt(t *testing.T) {
	f := newFixture(t)
	task := f.createTask("nightly", `{}`, `{}`)
	runKey := slotRunKey(task)
	f.engine.captureErr = errs.E(errs.CodeDependencyBlocked, "fake: repository unreachable")

	op := f.waitTerminal(f.admitRunFor(task, runKey, testSlot).ID)
	if op.State != operation.StateFailed {
		t.Fatalf("capture failure landed %s, want failed", op.State)
	}
	f.requireNoPoint(runKey)
}

// TestRunSourceErrorsDualFact: exit-3 — the receipt is valid AND the source
// errors travel; the operation succeeds with the fact in the result (业务
// 结果细节放 result 列,不改写状态历史).
func TestRunSourceErrorsDualFact(t *testing.T) {
	f := newFixture(t)
	task := f.createTask("nightly", `{}`, `{}`)
	runKey := slotRunKey(task)
	f.engine.captureFacts = CaptureFacts{FilesNew: 3, TotalBytesProcessed: 42, SourceErrors: true}

	op := f.waitTerminal(f.admitRunFor(task, runKey, testSlot).ID)
	if op.State != operation.StateSucceeded {
		t.Fatalf("dual-fact capture landed %s (%s), want succeeded", op.State, op.ErrorMessage)
	}
	point := f.requirePoint(runKey)
	// naslo-dpt.8: the receipt is the composite document — the capture
	// facts ride the "capture" block, the consistency attributes the
	// "consistency" block. The dual fact stays a capture fact.
	var body receiptBody
	if err := json.Unmarshal([]byte(point.ReceiptJSON), &body); err != nil {
		t.Fatalf("receipt json: %v", err)
	}
	if !body.Capture.SourceErrors {
		t.Fatal("ledger receipt does not record the source-error fact")
	}
	if body.Consistency.Source == "" {
		t.Fatalf("ledger receipt carries no consistency document: %s", point.ReceiptJSON)
	}
	var result runResult
	_ = json.Unmarshal(op.Result, &result)
	if !result.SourceErrors || result.SourceErrorNote == "" {
		t.Fatalf("result does not carry the dual fact: %+v", result)
	}
}

// TestRunUncertainInterruptedThenAdoptAdopts is the full UNCERTAIN→
// 重观察→adopt convergence: an unprovable capture outcome seals the run
// interrupted (never a fabricated terminal); when re-observation shows the
// artifact DID land, the settled re-run adopts it with zero recapture.
func TestRunUncertainInterruptedThenAdoptAdopts(t *testing.T) {
	f := newFixture(t)
	task := f.createTask("nightly", `{}`, `{}`)
	runKey := slotRunKey(task)
	tag := TagFor(PointUIDFor(runKey))
	f.engine.captureErr = fmt.Errorf("fake engine died mid-run: %w", ErrUncertain)

	opID := f.admitRunFor(task, runKey, testSlot).ID
	f.waitInterrupted(opID)
	f.requireNoPoint(runKey)

	// The engine actually completed before dying: the artifact is there.
	f.engine.mu.Lock()
	f.engine.captureErr = nil
	f.engine.mu.Unlock()
	f.engine.seedArtifact(tag, strings.Repeat("cd", 32))

	if _, err := f.runner.Settle(context.Background(), opID, operation.StateQueued, nil, "re-observed: engine state knowable now"); err != nil {
		t.Fatalf("Settle: %v", err)
	}
	done := f.waitTerminal(opID)
	if done.State != operation.StateSucceeded {
		t.Fatalf("post-settle adopt landed %s (%s)", done.State, done.ErrorMessage)
	}
	if f.engine.captureCount() != 1 { // only the original uncertain attempt
		t.Fatalf("adopt re-captured: %d attempts", f.engine.captureCount())
	}
	point := f.requirePoint(runKey)
	if point.SnapshotID != strings.Repeat("cd", 32) {
		t.Fatalf("adopt bound the wrong snapshot: %s", point.SnapshotID)
	}
}

// TestSubmitRunFenceAndDisabled: 单活动围栏 (OPERATION_IN_PROGRESS) and
// the disabled-task refusal.
func TestSubmitRunFenceAndDisabled(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	task := f.createTask("nightly", `{}`, `{}`)

	f.engine.mu.Lock()
	f.engine.captureBlock = make(chan struct{})
	f.engine.mu.Unlock()
	op1, err := f.svc.SubmitRun(ctx, "usr-gzhd-manual", task.UID)
	if err != nil {
		t.Fatalf("first SubmitRun: %v", err)
	}
	_, err = f.svc.SubmitRun(ctx, "usr-gzhd-manual", task.UID)
	if !errs.Is(err, errs.CodeOperationInProgress) {
		t.Fatalf("second SubmitRun = %v, want OPERATION_IN_PROGRESS", err)
	}
	close(f.captureBlockSafe())
	if done := f.waitTerminal(op1.ID); done.State != operation.StateSucceeded {
		t.Fatalf("blocked run landed %s (%s)", done.State, done.ErrorMessage)
	}

	// Disabled task: white-box flip (no update API in this ticket's scope —
	// the column exists for the API/assembly tickets).
	f2 := newFixture(t)
	task2 := f2.createTask("nightly", `{}`, `{}`)
	if err := f2.setTaskEnabled(task2.UID, false); err != nil {
		t.Fatal(err)
	}
	if _, err := f2.svc.SubmitRun(f2.t.Context(), "usr-gzhd-manual", task2.UID); !errs.Is(err, errs.CodeDependencyBlocked) {
		t.Fatalf("disabled SubmitRun = %v, want DEPENDENCY_BLOCKED", err)
	}
}

// captureBlockSafe gives the test a handle on the engine's block channel.
func (f *fixture) captureBlockSafe() chan struct{} {
	f.engine.mu.Lock()
	defer f.engine.mu.Unlock()
	return f.engine.captureBlock
}

// TestConsumeSlotIsMonotoneCAS pins the window consumption fact.
func TestConsumeSlotIsMonotoneCAS(t *testing.T) {
	f := newFixture(t)
	task := f.createTask("nightly", `{"dailyAtUtc":"03:00"}`, `{}`)
	ctx := f.t.Context()

	consumed, err := consumeSlot(ctx, f.db, task.UID, "20261005")
	if err != nil || !consumed {
		t.Fatalf("first consume: %v, %v", consumed, err)
	}
	if consumed, err = consumeSlot(ctx, f.db, task.UID, "20261005"); err != nil || consumed {
		t.Fatalf("same slot re-consumed: %v, %v", consumed, err)
	}
	if consumed, err = consumeSlot(ctx, f.db, task.UID, "20261004"); err != nil || consumed {
		t.Fatalf("older slot consumed (backlog replay!): %v, %v", consumed, err)
	}
	got, _ := GetTask(ctx, f.db, task.UID)
	if got.LastScheduledSlot != "20261005" {
		t.Fatalf("last slot = %s", got.LastScheduledSlot)
	}
}

// --- retention GC ---------------------------------------------------------

// TestGCRemovesExactlyTheDecidedSet: full flow — decision freezes the set,
// the handler removes exactly it, the ledger records proven removal.
func TestGCRemovesExactlyTheDecidedSet(t *testing.T) {
	f := newFixture(t)
	task := f.createTask("nightly", `{}`, `{"keepLast":2}`)
	base := time.Date(2026, 10, 1, 12, 0, 0, 0, time.UTC)
	p1 := f.seedPoint(task, task.UID+"@manual-seed1", "", base)
	p2 := f.seedPoint(task, task.UID+"@manual-seed2", "", base.Add(time.Hour))
	p3 := f.seedPoint(task, task.UID+"@manual-seed3", "", base.Add(2*time.Hour))

	op := f.waitTerminal(f.mustSubmitGC(task).ID)
	if op.State != operation.StateSucceeded {
		t.Fatalf("GC landed %s (%s)", op.State, op.ErrorMessage)
	}
	if got := f.engine.removals(); len(got) != 1 || got[0] != p1.SnapshotID {
		t.Fatalf("engine removed %v, want [%s]", got, p1.SnapshotID)
	}
	assertRemoved(t, f, p1)
	assertActive(t, f, p2)
	assertActive(t, f, p3)
	var result gcResult
	if err := json.Unmarshal(op.Result, &result); err != nil {
		t.Fatal(err)
	}
	if len(result.Removed) != 1 || result.Removed[0] != p1.SnapshotID {
		t.Fatalf("GC result = %+v", result)
	}
}

// TestGCDigestDriftRefused: params that fail their own deletion anchor are
// not a plan — drift refuses the whole run (漂移即拒,§3).
func TestGCDigestDriftRefused(t *testing.T) {
	f := newFixture(t)
	task := f.createTask("nightly", `{}`, `{"keepLast":1}`)
	base := time.Date(2026, 10, 1, 12, 0, 0, 0, time.UTC)
	f.seedPoint(task, task.UID+"@m1", "", base)
	p2 := f.seedPoint(task, task.UID+"@m2", "", base.Add(time.Hour))

	params, _ := json.Marshal(gcParams{TaskUID: task.UID, IDs: []string{p2.SnapshotID}, SetDigest: strings.Repeat("0", 64)})
	op, err := f.runner.Submit(f.t.Context(), operation.New{
		Kind: KindBackupGC, Target: task.UID, Domains: []string{BackupDomain(task.UID)},
		Params: params, IdempotencyKey: "test-gc-drift",
		Subject: "usr-op-test"})
	if err != nil {
		t.Fatal(err)
	}
	done := f.waitTerminal(op.ID)
	if done.State != operation.StateFailed {
		t.Fatalf("drifted GC landed %s, want failed", done.State)
	}
	if !strings.Contains(done.ErrorMessage, "drift") {
		t.Fatalf("drift refusal message: %s", done.ErrorMessage)
	}
	if got := f.engine.removals(); len(got) != 0 {
		t.Fatalf("drifted plan removed %v", got)
	}
	assertActive(t, f, p2)
}

// TestGCUncertainInterruptedConverges: the removal outcome cannot be proven
// → interrupted (保留占用,账本零改动); after re-observation settles the run
// back to queued, the resumed pass shrinks to the still-present subset and
// converges without ever widening the frozen set.
func TestGCUncertainInterruptedConverges(t *testing.T) {
	f := newFixture(t)
	task := f.createTask("nightly", `{}`, `{"keepLast":1}`)
	base := time.Date(2026, 10, 1, 12, 0, 0, 0, time.UTC)
	p1 := f.seedPoint(task, task.UID+"@m1", "", base)
	p2 := f.seedPoint(task, task.UID+"@m2", "", base.Add(time.Hour))
	p3 := f.seedPoint(task, task.UID+"@m3", "", base.Add(2*time.Hour)) // the floor

	f.engine.removeErr = fmt.Errorf("fake forget killed: %w", ErrUncertain)
	gc := f.mustSubmitGC(task)
	opID := gc.ID
	f.waitInterrupted(opID)
	// 账本零改动: an unproven removal never rewrites the ledger.
	assertActive(t, f, p1)
	assertActive(t, f, p2)
	assertActive(t, f, p3)

	f.engine.mu.Lock()
	f.engine.removeErr = nil
	f.engine.mu.Unlock()

	if _, err := f.runner.Settle(context.Background(), opID, operation.StateQueued, nil, "re-observed: repository knowable now"); err != nil {
		t.Fatalf("Settle: %v", err)
	}
	done := f.waitTerminal(opID)
	if done.State != operation.StateSucceeded {
		t.Fatalf("resumed GC landed %s (%s)", done.State, done.ErrorMessage)
	}
	assertRemoved(t, f, p1)
	assertRemoved(t, f, p2)
	assertActive(t, f, p3)
}

// TestGCFloorDriftAfterInterruptRefusesFrozenSet (naslo-7k7x): the auto GC
// execution face must re-derive the retention decision from the CURRENT
// ledger before any forget. Freeze [A] under keepLast=1 (B the floor); the
// forget is killed (interrupted); during the re-observation window B is
// proven DAMAGED — A is now the newest provably-healthy point, i.e. the
// floor itself. The Settle→requeue re-drive must refuse the stale frozen
// set typed (VERSION_CONFLICT), never delete through the KeepLast floor
// (retention.go header invariant: 已删历史不可恢复).
func TestGCFloorDriftAfterInterruptRefusesFrozenSet(t *testing.T) {
	f := newFixture(t)
	task := f.createTask("nightly", `{}`, `{"keepLast":1}`)
	base := time.Date(2026, 10, 1, 12, 0, 0, 0, time.UTC)
	a := f.seedPoint(task, task.UID+"@m1", "", base)                // older: the frozen candidate
	b := f.seedPoint(task, task.UID+"@m2", "", base.Add(time.Hour)) // newer: the floor

	// The forget outcome is unprovable → the op seals interrupted holding
	// the frozen decided set [a] (结果不明保留占用,等重观察).
	f.engine.mu.Lock()
	f.engine.removeErr = fmt.Errorf("fake forget killed: %w", ErrUncertain)
	f.engine.mu.Unlock()
	op := f.mustSubmitGC(task)
	f.waitInterrupted(op.ID)

	// World drift inside the re-observation window: the verification face
	// proves the floor point DAMAGED. A damaged point neither fills the
	// floor nor becomes a candidate — the frozen candidate [a] is now the
	// newest provably-healthy recovery point of this task.
	if _, err := MarkIntegrity(f.t.Context(), f.db, task.UID, b.SnapshotID, PointIntegrityDamaged); err != nil {
		t.Fatal(err)
	}

	// Re-observation settles the interrupted op back to queued: the handler
	// re-runs under the SAME frozen params (the mechanism, not a new plan).
	f.engine.mu.Lock()
	f.engine.removeErr = nil
	f.engine.mu.Unlock()
	if _, err := f.runner.Settle(context.Background(), op.ID, operation.StateQueued, nil, "re-observed: repository knowable now"); err != nil {
		t.Fatalf("Settle: %v", err)
	}
	done := f.waitTerminal(op.ID)
	if done.State != operation.StateFailed {
		t.Fatalf("floor-drift requeue landed %s, want failed (the frozen set is stale)", done.State)
	}
	if !strings.Contains(done.ErrorMessage, "RESOURCE_VERSION_CONFLICT") {
		t.Fatalf("floor-drift refusal is not typed VERSION_CONFLICT: %s", done.ErrorMessage)
	}
	if got := f.engine.removals(); len(got) != 0 {
		t.Fatalf("stale frozen set reached the engine: %v", got)
	}
	// The would-be floor point survives untouched; DAMAGED stays a fact on
	// its own row, never a deletion license for another.
	assertActive(t, f, a)
	assertActive(t, f, b)
}

// TestGCNoDriftRequeueExecutesFrozenSet is the positive control of the
// execution-time re-derivation gate: same interrupted→Settle→requeue
// mechanism with NO world drift — the re-derived decision still digests to
// the frozen set and the forget proceeds exactly as approved.
func TestGCNoDriftRequeueExecutesFrozenSet(t *testing.T) {
	f := newFixture(t)
	task := f.createTask("nightly", `{}`, `{"keepLast":1}`)
	base := time.Date(2026, 10, 1, 12, 0, 0, 0, time.UTC)
	a := f.seedPoint(task, task.UID+"@m1", "", base)
	b := f.seedPoint(task, task.UID+"@m2", "", base.Add(time.Hour)) // the floor

	f.engine.mu.Lock()
	f.engine.removeErr = fmt.Errorf("fake forget killed: %w", ErrUncertain)
	f.engine.mu.Unlock()
	op := f.mustSubmitGC(task)
	f.waitInterrupted(op.ID)

	// No drift: only the unprovable outcome is re-observed as knowable.
	f.engine.mu.Lock()
	f.engine.removeErr = nil
	f.engine.mu.Unlock()
	if _, err := f.runner.Settle(context.Background(), op.ID, operation.StateQueued, nil, "re-observed: repository knowable now"); err != nil {
		t.Fatalf("Settle: %v", err)
	}
	done := f.waitTerminal(op.ID)
	if done.State != operation.StateSucceeded {
		t.Fatalf("no-drift requeue landed %s (%s), want succeeded", done.State, done.ErrorMessage)
	}
	if got := f.engine.removals(); len(got) != 1 || got[0] != a.SnapshotID {
		t.Fatalf("engine removed %v, want exactly the frozen set [%s]", got, a.SnapshotID)
	}
	assertRemoved(t, f, a)
	assertActive(t, f, b)
}

// TestGCStillPresentNeverRecordedRemoved (§8.1: 失败或取消不能把仍存在的
// 历史记录为已删除): a partial forget fails the operation and the
// still-present row stays ACTIVE/PRESENT.
func TestGCStillPresentNeverRecordedRemoved(t *testing.T) {
	f := newFixture(t)
	task := f.createTask("nightly", `{}`, `{"keepLast":1}`)
	base := time.Date(2026, 10, 1, 12, 0, 0, 0, time.UTC)
	p1 := f.seedPoint(task, task.UID+"@m1", "", base)
	p2 := f.seedPoint(task, task.UID+"@m2", "", base.Add(time.Hour))
	p3 := f.seedPoint(task, task.UID+"@m3", "", base.Add(2*time.Hour)) // the floor

	f.engine.removeStill = []string{p1.SnapshotID} // p1 resists the removal
	op := f.waitTerminal(f.mustSubmitGC(task).ID)
	if op.State != operation.StateFailed {
		t.Fatalf("partial GC landed %s, want failed", op.State)
	}
	if !strings.Contains(op.ErrorMessage, p1.SnapshotID) {
		t.Fatalf("failure message does not name the still-present id: %s", op.ErrorMessage)
	}
	assertActive(t, f, p1)
	assertRemoved(t, f, p2)
	assertActive(t, f, p3)
}

// TestGCFailedSameSetResubmitReplaysTerminal (naslo-scbx 收敛边界,显式钉死):
// a GC whose ENTIRE decided set resists the forget lands failed with the
// ledger unchanged; the next scheduler tick re-derives the SAME candidate
// set (the scheduled leg has no accessibility refresh) and resubmits — and
// the idempotency replay returns the terminal-failed operation verbatim.
// The handler does NOT re-run.
//
// This is pinned as the CURRENT convergence boundary, not endorsed as the
// final answer: the ticket's primary fix leg (rerun forget on resubmit)
// would retry a possibly-deterministic failure every poll tick with no
// escalation — the NX-0424 anti-pattern (docs/lessons/failures.md) — and
// bounded retry needs a backoff/escalation decision nobody has made yet.
// The un-pin conditions are set change (new point below re-arms a new set)
// and ledger mutations (MarkMissing/MarkIntegrity); a set change creates a
// new key and re-runs, which this test also pins. Retry policy stays with
// the main-session adjudication of naslo-scbx.
func TestGCFailedSameSetResubmitReplaysTerminal(t *testing.T) {
	f := newFixture(t)
	task := f.createTask("nightly", `{}`, `{"keepLast":1}`)
	base := time.Date(2026, 10, 1, 12, 0, 0, 0, time.UTC)
	p1 := f.seedPoint(task, task.UID+"@m1", "", base)
	p2 := f.seedPoint(task, task.UID+"@m2", "", base.Add(time.Hour))
	p3 := f.seedPoint(task, task.UID+"@m3", "", base.Add(2*time.Hour)) // the floor

	// Every target resists: Removed is empty, StillPresent is the whole set,
	// the ledger keeps all rows ACTIVE — the candidate set cannot change.
	f.engine.removeStill = []string{p1.SnapshotID, p2.SnapshotID}
	op1 := f.waitTerminal(f.mustSubmitGC(task).ID)
	if op1.State != operation.StateFailed {
		t.Fatalf("fully-resisted GC landed %s, want failed", op1.State)
	}
	assertActive(t, f, p1)
	assertActive(t, f, p2)
	assertActive(t, f, p3)
	if got := f.engine.removals(); len(got) != 0 {
		t.Fatalf("resisted GC recorded engine removals %v", got)
	}

	// The resistance was transient: the repository forgets normally now.
	// No new point, no accessibility change — the decided set is identical.
	// The resubmit replays the failed operation; no engine call happens.
	f.engine.mu.Lock()
	f.engine.removeStill = nil
	f.engine.mu.Unlock()

	op2 := f.mustSubmitGC(task)
	if op2.ID != op1.ID {
		t.Fatalf("same-set resubmit created a new operation %s (replayed %s)", op2.ID, op1.ID)
	}
	if op2.State != operation.StateFailed {
		t.Fatalf("replayed operation state = %s, want the recorded failed", op2.State)
	}
	if got := f.engine.removals(); len(got) != 0 {
		t.Fatalf("replayed terminal re-ran the engine: removals %v", got)
	}
	assertActive(t, f, p1)
	assertActive(t, f, p2)

	// The boundary is the DECIDED SET, not the task: a fourth point shifts
	// the floor, the decided set grows to {p1,p2,p3}, the digest (and with
	// it the idempotency key) changes, and the cleanup re-runs for real.
	f.seedPoint(task, task.UID+"@m4", "", base.Add(3*time.Hour))
	op3 := f.waitTerminal(f.mustSubmitGC(task).ID)
	if op3.State != operation.StateSucceeded {
		t.Fatalf("set-changed GC landed %s (%s)", op3.State, op3.ErrorMessage)
	}
	if got := f.engine.removals(); len(got) != 3 {
		t.Fatalf("set-changed GC removed %v, want the grown set", got)
	}
	assertRemoved(t, f, p1)
	assertRemoved(t, f, p2)
	assertRemoved(t, f, p3)
	assertActive(t, f, f.requirePoint(task.UID+"@m4"))
}

// TestGCProvenAbsentSubset: the pre-execution re-verification observes one
// decided id already gone (external mutation) — it is recorded removed
// without an engine call, and the forget shrinks to the present subset.
func TestGCProvenAbsentSubset(t *testing.T) {
	f := newFixture(t)
	task := f.createTask("nightly", `{}`, `{"keepLast":1}`)
	base := time.Date(2026, 10, 1, 12, 0, 0, 0, time.UTC)
	p1 := f.seedPoint(task, task.UID+"@m1", "", base)
	p2 := f.seedPoint(task, task.UID+"@m2", "", base.Add(time.Hour))
	p3 := f.seedPoint(task, task.UID+"@m3", "", base.Add(2*time.Hour)) // the floor

	f.engine.presentDrop = map[string]bool{p1.SnapshotID: true}
	op := f.waitTerminal(f.mustSubmitGC(task).ID)
	if op.State != operation.StateSucceeded {
		t.Fatalf("GC landed %s (%s)", op.State, op.ErrorMessage)
	}
	if got := f.engine.removals(); len(got) != 1 || got[0] != p2.SnapshotID {
		t.Fatalf("engine removed %v, want only [%s]", got, p2.SnapshotID)
	}
	assertRemoved(t, f, p1)
	assertRemoved(t, f, p2)
	assertActive(t, f, p3)
	var result gcResult
	_ = json.Unmarshal(op.Result, &result)
	if len(result.ProvenAbsent) != 1 || result.ProvenAbsent[0] != p1.SnapshotID {
		t.Fatalf("provenAbsent not reported: %+v", result)
	}
}

// TestGCDamagedPointIntegration is acceptance leg three end-to-end: a
// damaged point neither counts toward the floor nor becomes a deletion
// candidate — after the healthy older point is collected, the damaged one
// stays in the ledger and the repository.
func TestGCDamagedPointIntegration(t *testing.T) {
	f := newFixture(t)
	task := f.createTask("nightly", `{}`, `{"keepLast":1}`)
	base := time.Date(2026, 10, 1, 12, 0, 0, 0, time.UTC)
	older := f.seedPoint(task, task.UID+"@m1", "", base)
	damaged := f.seedPoint(task, task.UID+"@m2", "", base.Add(time.Hour))
	if _, err := MarkIntegrity(f.t.Context(), f.db, task.UID, damaged.SnapshotID, PointIntegrityDamaged); err != nil {
		t.Fatal(err)
	}

	if _, err := f.svc.SubmitGC(f.t.Context(), task.UID); !errs.Is(err, errs.CodePreconditionRequired) {
		t.Fatalf("SubmitGC with only a damaged point beyond the floor = %v, want PRECONDITION_REQUIRED (不充数也不清理)", err)
	}
	assertActive(t, f, damaged)
	assertActive(t, f, older)

	// A healthy third point appears: the older healthy one is now the only
	// candidate; the damaged one still rides along untouched.
	p3 := f.seedPoint(task, task.UID+"@m3", "", base.Add(2*time.Hour))
	op := f.waitTerminal(f.mustSubmitGC(task).ID)
	if op.State != operation.StateSucceeded {
		t.Fatalf("GC landed %s (%s)", op.State, op.ErrorMessage)
	}
	assertRemoved(t, f, older)
	assertActive(t, f, damaged)
	assertActive(t, f, p3)
}

// TestGCTypedRefusals pins the no-candidates and no-policy answers.
// TestGCRelistObservesExternalMissing(naslo-ovlk 红→绿钉):账本有、仓库
// 重列无的点(用户在 Naslo 外 forget/仓库受损)在 GC 执行前重验的重列
// 结果上顺手落 accessibility 轴——外部消失记 MISSING 而不记 REMOVED
// (REMOVED 是「我们按确认范围清理」的决定事实),MISSING 点不再充
// KeepLast 地板。修前:重列结果只服务冻结集,地板点外部消失后账本
// 永远 PRESENT,幻影点持续充地板,「保 N 份」静默缩水。
func TestGCRelistObservesExternalMissing(t *testing.T) {
	f := newFixture(t)
	task := f.createTask("ovlk", `{}`, `{"keepLast":1}`)
	base := time.Date(2026, 10, 1, 12, 0, 0, 0, time.UTC)
	p1 := f.seedPoint(task, task.UID+"@m1", "", base)
	p2 := f.seedPoint(task, task.UID+"@m2", "", base.Add(time.Hour))
	p3 := f.seedPoint(task, task.UID+"@m3", "", base.Add(2*time.Hour)) // the floor

	// 地板点被外部删除:重列缺席,账本未动(presentDrop 只影响引擎面)。
	f.engine.mu.Lock()
	f.engine.presentDrop = map[string]bool{p3.SnapshotID: true}
	f.engine.mu.Unlock()

	op := f.waitTerminal(f.mustSubmitGC(task).ID)
	if op.State != operation.StateSucceeded {
		t.Fatalf("GC landed %s (%s)", op.State, op.ErrorMessage)
	}
	// 冻结决策照旧执行:p1/p2 是候选(冻结时账本仍三行 PRESENT)。
	assertRemoved(t, f, p1)
	assertRemoved(t, f, p2)
	// 外部消失的地板点:ACTIVE + MISSING——绝不 REMOVED(观察事实,不是
	// 我们的清理决定)。
	got := f.requirePoint(p3.RunKey)
	if got.State != PointStateActive || got.Accessibility != PointAccessibilityMissing {
		t.Fatalf("externally vanished floor point axes = %s/%s, want ACTIVE/MISSING", got.State, got.Accessibility)
	}
	// 幂等:同一观察重复落零行(MarkMissing 的 PRESENT→MISSING CAS)。
	changed, err := MarkMissing(f.t.Context(), f.db, task.UID, p3.SnapshotID)
	if err != nil || changed {
		t.Fatalf("repeat MarkMissing changed=%v err=%v, want idempotent no-op", changed, err)
	}
	// MISSING 不充地板:账本只剩一个 MISSING 点时无候选。
	if _, err := f.svc.SubmitGC(f.t.Context(), task.UID); !errs.Is(err, errs.CodePreconditionRequired) {
		t.Fatalf("SubmitGC over a missing-only floor = %v, want PRECONDITION_REQUIRED", err)
	}
}

func TestGCTypedRefusals(t *testing.T) {
	f := newFixture(t)
	task := f.createTask("nightly", `{}`, `{}`) // retention disabled
	if _, err := f.svc.SubmitGC(f.t.Context(), task.UID); !errs.Is(err, errs.CodePreconditionRequired) {
		t.Fatalf("GC without policy = %v, want PRECONDITION_REQUIRED", err)
	}
	task2 := f.createTask("floored", `{}`, `{"keepLast":3}`)
	if _, err := f.svc.SubmitGC(f.t.Context(), task2.UID); !errs.Is(err, errs.CodePreconditionRequired) {
		t.Fatalf("GC below floor = %v, want PRECONDITION_REQUIRED", err)
	}
	// An interrupted GC holds the fence. First: re-submitting the SAME
	// decided set replays the same operation (幂等重放先于占用检查,§9) —
	// the scheduler's every-tick resubmit converges, never duplicates.
	// Then: a genuinely NEW decision (a fifth point shifts the decided set)
	// is fenced — re-plan waits for the holder to settle (never widen).
	base := time.Date(2026, 10, 1, 12, 0, 0, 0, time.UTC)
	f.seedPoint(task2, task2.UID+"@m1", "", base)
	f.seedPoint(task2, task2.UID+"@m2", "", base.Add(time.Hour))
	f.seedPoint(task2, task2.UID+"@m3", "", base.Add(2*time.Hour))
	f.seedPoint(task2, task2.UID+"@m4", "", base.Add(3*time.Hour))
	f.engine.removeErr = fmt.Errorf("fake forget killed: %w", ErrUncertain)
	op1 := f.mustSubmitGC(task2)
	f.waitInterrupted(op1.ID)
	replay, err := f.svc.SubmitGC(f.t.Context(), task2.UID)
	if err != nil {
		t.Fatalf("same-set resubmit = %v, want idempotent replay", err)
	}
	if replay.ID != op1.ID {
		t.Fatalf("same decided set created a second operation %s (holder %s)", replay.ID, op1.ID)
	}
	f.seedPoint(task2, task2.UID+"@m5", "", base.Add(4*time.Hour))
	if _, err := f.svc.SubmitGC(f.t.Context(), task2.UID); !errs.Is(err, errs.CodeOperationInProgress) {
		t.Fatalf("new-decision SubmitGC over an interrupted holder = %v, want OPERATION_IN_PROGRESS", err)
	}
	// The ledger never moved while the holder is interrupted.
	points, err := PointsByTask(f.t.Context(), f.db, task2.UID)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range points {
		if p.State != PointStateActive {
			t.Fatalf("point %s moved under an interrupted holder: %s", p.RunKey, p.State)
		}
	}
}

// TestMarkMissingRecordsExternalVanish: the accessibility axis records the
// observation; REMOVED stays a decision fact.
func TestMarkMissingRecordsExternalVanish(t *testing.T) {
	f := newFixture(t)
	task := f.createTask("nightly", `{}`, `{}`)
	p := f.seedPoint(task, task.UID+"@m1", "", time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC))

	changed, err := MarkMissing(f.t.Context(), f.db, task.UID, p.SnapshotID)
	if err != nil || !changed {
		t.Fatalf("MarkMissing: %v, %v", changed, err)
	}
	point := f.requirePoint(task.UID + "@m1")
	if point.Accessibility != PointAccessibilityMissing || point.State != PointStateActive {
		t.Fatalf("axes after external vanish: %+v", point)
	}
	// idempotent replay: the axis does not move twice
	if changed, err := MarkMissing(f.t.Context(), f.db, task.UID, p.SnapshotID); err != nil || changed {
		t.Fatalf("replay MarkMissing: %v, %v", changed, err)
	}
}

// TestRunParamsTagBindingForged: a params doc whose tag disagrees with its
// runKey derivation is a forged plan, refused before any engine touch.
func TestRunParamsTagBindingForged(t *testing.T) {
	f := newFixture(t)
	task := f.createTask("nightly", `{}`, `{}`)
	runKey := slotRunKey(task)
	params, _ := json.Marshal(runParams{TaskUID: task.UID, RunKey: runKey, Slot: testSlot, Tag: "naslo:point:forged"})
	op, err := f.runner.Submit(f.t.Context(), operation.New{
		Kind: KindBackupRun, Target: task.UID, Domains: []string{BackupDomain(task.UID)},
		Params: params, IdempotencyKey: "test-forged-tag",
		Subject: "usr-op-test"})
	if err != nil {
		t.Fatal(err)
	}
	done := f.waitTerminal(op.ID)
	if done.State != operation.StateFailed {
		t.Fatalf("forged plan landed %s, want failed", done.State)
	}
	if f.engine.captureCount() != 0 {
		t.Fatal("forged plan reached the engine")
	}
}

// TestIdempotentSlotAdmission: admitting the same slot twice converges on
// ONE operation (same idempotency key, same request → replay).
func TestIdempotentSlotAdmission(t *testing.T) {
	f := newFixture(t)
	task := f.createTask("nightly", `{"dailyAtUtc":"03:00"}`, `{}`)
	ctx := f.t.Context()
	runner := f.svc.registeredRunner()

	op1, err := f.svc.admitRun(ctx, runner, task, slotRunKey(task), testSlot, operation.SubjectSystem)
	if err != nil {
		t.Fatal(err)
	}
	f.waitTerminal(op1.ID)
	op2, err := f.svc.admitRun(ctx, runner, task, slotRunKey(task), testSlot, operation.SubjectSystem)
	if err != nil {
		t.Fatal(err)
	}
	if op1.ID != op2.ID {
		t.Fatalf("same slot admitted two operations: %s vs %s", op1.ID, op2.ID)
	}
	if f.engine.captureCount() != 1 {
		t.Fatalf("captures = %d, want 1", f.engine.captureCount())
	}
}

// --- helpers --------------------------------------------------------------

func (f *fixture) mustSubmitGC(task BackupTask) operation.Operation {
	f.t.Helper()
	op, err := f.svc.SubmitGC(f.t.Context(), task.UID)
	if err != nil {
		f.t.Fatalf("SubmitGC: %v", err)
	}
	return op
}

func requireState(t *testing.T, f *fixture, runKey, state, accessibility string) RecoveryPoint {
	t.Helper()
	p := f.requirePoint(runKey)
	if p.State != state || p.Accessibility != accessibility {
		t.Fatalf("point %s axes = %s/%s, want %s/%s", runKey, p.State, p.Accessibility, state, accessibility)
	}
	return p
}

func assertRemoved(t *testing.T, f *fixture, p RecoveryPoint) {
	t.Helper()
	requireState(t, f, p.RunKey, PointStateRemoved, PointAccessibilityMissing)
}

func assertActive(t *testing.T, f *fixture, p RecoveryPoint) {
	t.Helper()
	requireState(t, f, p.RunKey, PointStateActive, PointAccessibilityPresent)
}

// setTaskEnabled flips the enabled column (white-box test seam; no task
// update API ships in this ticket).
func (f *fixture) setTaskEnabled(uid string, enabled bool) error {
	v := 0
	if enabled {
		v = 1
	}
	return f.db.Mutate(f.t.Context(), func(tx *sql.Tx) error {
		res, err := tx.ExecContext(f.t.Context(), `UPDATE backup_tasks SET enabled = ? WHERE uid = ?`, v, uid)
		if err != nil {
			return err
		}
		n, err := res.RowsAffected()
		if err != nil {
			return err
		}
		if n != 1 {
			return errs.E(errs.CodeInternal, fmt.Sprintf("enabled flip touched %d rows", n))
		}
		return nil
	})
}
