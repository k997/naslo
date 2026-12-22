package protection

// captureview_test.go — Backup 一致性读视图的钉测(naslo-dpt.8):视图腿
// (捕获源=快照读视图 + 释放不泄漏 + 一致性属性落账)、活路径回退的每道
// 门(词逐字)、能力组合门(无释放能力不制造临时快照)、结局不明的释放
// 对账两臂、采纳腿与早退腿的一致性事实。真后端(btrfs 空间上的全链)
// 由 tests/vm 场景钉,本文件全部走假引擎/假解析器(域词汇与门序的钉)。

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"naslo/internal/errs"
	"naslo/internal/operation"
	"naslo/internal/testutil"
)

// createOnlySnapEngine hides the release extension behind the same inner
// fake: the capability-incomplete combination (discipline 7) as a fixture.
type createOnlySnapEngine struct{ inner *fakeSnapshotEngine }

func (e createOnlySnapEngine) ProbeSnapshotSupport(ctx context.Context, s string) (SnapshotSupport, error) {
	return e.inner.ProbeSnapshotSupport(ctx, s)
}
func (e createOnlySnapEngine) ListSnapshots(ctx context.Context, s string) ([]SnapshotEntry, error) {
	return e.inner.ListSnapshots(ctx, s)
}
func (e createOnlySnapEngine) CreateSnapshot(ctx context.Context, s string) (SnapshotEntry, error) {
	return e.inner.CreateSnapshot(ctx, s)
}
func (e createOnlySnapEngine) SnapshotEntries(ctx context.Context, space, name, rel string) ([]ManifestItem, error) {
	return e.inner.SnapshotEntries(ctx, space, name, rel)
}
func (e createOnlySnapEngine) OpenSnapshotFile(ctx context.Context, space, name, rel string) (io.ReadCloser, int64, error) {
	return e.inner.OpenSnapshotFile(ctx, space, name, rel)
}

// fakeViewResolver resolves one prefix onto one space and joins view paths
// under one root — the assembly adapter's vocabulary, fake-shaped.
type fakeViewResolver struct {
	prefix      string
	space       string
	root        string
	spaceErr    error // ViewSpace read failure scripting (mechanism, never folded)
	viewPathErr error // ViewPath failure scripting (view created, path unresolvable)
}

func (r fakeViewResolver) ViewSpace(_ context.Context, source string) (string, bool, error) {
	if r.spaceErr != nil {
		return "", false, r.spaceErr
	}
	if strings.HasPrefix(source, r.prefix) {
		return r.space, true, nil
	}
	return "", false, nil
}

func (r fakeViewResolver) ViewPath(_ context.Context, _ string, snapshotName string) (string, error) {
	if r.viewPathErr != nil {
		return "", r.viewPathErr
	}
	if strings.ContainsAny(snapshotName, "/\\") || snapshotName == "." || snapshotName == ".." {
		return "", errs.E(errs.CodeSchemaInvalid, "fake: snapshot name must be a single path segment", "name", snapshotName)
	}
	return filepath.Join(r.root, "snapshot", snapshotName), nil
}

// newViewFixture is the capture-view fixture: the enable calls precede
// RegisterKinds (the production wiring order this ticket's discipline pins).
func newViewFixture(t *testing.T, engine Engine, snapEngine SnapshotEngine, resolver CaptureViewResolver) *fixture {
	t.Helper()
	db := testutil.OpenControlClone(t)
	svc, err := NewService(db, engine, Config{PollInterval: time.Hour})
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	if err := svc.EnableSnapshots(snapEngine); err != nil {
		t.Fatalf("EnableSnapshots: %v", err)
	}
	if err := svc.EnableCaptureViews(resolver); err != nil {
		t.Fatalf("EnableCaptureViews: %v", err)
	}
	runner := operation.NewRunner(db, nil)
	if err := svc.RegisterKinds(runner); err != nil {
		t.Fatalf("RegisterKinds: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	if err := runner.Start(ctx); err != nil {
		cancel()
		t.Fatalf("runner.Start: %v", err)
	}
	f := &fixture{t: t, db: db, runner: runner, engine: engine.(*fakeEngine), svc: svc, cancel: cancel}
	t.Cleanup(func() {
		runner.Stop(context.Background())
		cancel()
		db.Close()
	})
	return f
}

// createTaskAt admits a task with an explicit source (the view legs address
// spaces by source prefix).
func (f *fixture) createTaskAt(source string) BackupTask {
	f.t.Helper()
	task, err := CreateTask(f.t.Context(), f.db, TaskSpec{
		Name: "viewed", Source: source, Target: "/backup/repo",
		ScheduleJSON: []byte(`{}`), RetentionJSON: []byte(`{}`),
	})
	if err != nil {
		f.t.Fatalf("CreateTask: %v", err)
	}
	return task
}

// admitManual admits one manual run with its captured runKey (the ledger's
// identity for the assertions below).
func (f *fixture) admitManual(task BackupTask) (operation.Operation, string) {
	f.t.Helper()
	runKey := NewManualRunKey(task.UID)
	op := f.admitRunFor(task, runKey, "")
	return op, runKey
}

// runManual admits and waits for one manual run.
func (f *fixture) runManual(task BackupTask) (operation.Operation, string) {
	f.t.Helper()
	op, runKey := f.admitManual(task)
	return f.waitTerminal(op.ID), runKey
}

// receiptBody is the composite receipt document shape (capture facts +
// consistency attributes; naslo-dpt.8).
type receiptBody struct {
	Capture     CaptureFacts       `json:"capture"`
	Consistency CaptureConsistency `json:"consistency"`
}

func requireConsistency(t *testing.T, op operation.Operation) CaptureConsistency {
	t.Helper()
	var result runResult
	if err := json.Unmarshal(op.Result, &result); err != nil {
		t.Fatalf("result is not a run result: %v", err)
	}
	if result.Consistency == nil {
		t.Fatalf("result carries no consistency document: %s", op.Result)
	}
	return *result.Consistency
}

// requireReceiptConsistency reads the ledger row of runKey as the composite
// receipt document.
func requireReceiptConsistency(t *testing.T, f *fixture, runKey string) receiptBody {
	t.Helper()
	point := f.requirePoint(runKey)
	var body receiptBody
	if err := json.Unmarshal([]byte(point.ReceiptJSON), &body); err != nil {
		t.Fatalf("receipt is not the composite document: %v (%s)", err, point.ReceiptJSON)
	}
	return body
}

// TestCaptureViewSnapshotViewLeg: the full SNAPSHOT_VIEW leg — the capture
// source IS the snapshot read view, the view is released after the capture
// (nothing left listed), and the consistency attributes land in BOTH the
// run result and the ledger receipt verbatim.
func TestCaptureViewSnapshotViewLeg(t *testing.T) {
	eng := newFakeEngine()
	snap := newFakeSnapshotEngine()
	resolver := fakeViewResolver{prefix: "/srv/data", space: "sp-view-1", root: "/mnt/viewroot"}
	f := newViewFixture(t, eng, snap, resolver)
	task := f.createTaskAt("/srv/data")

	done, runKey := f.runManual(task)
	if done.State != operation.StateSucceeded {
		t.Fatalf("view run landed %s (%s)", done.State, done.ErrorMessage)
	}
	srcLog := eng.captureSourceLog()
	if len(srcLog) != 1 || !strings.HasPrefix(srcLog[0], "/mnt/viewroot/snapshot/snap-") {
		t.Fatalf("capture source = %v, want the snapshot read view path", srcLog)
	}
	cons := requireConsistency(t, done)
	if cons.Source != ConsistencySourceSnapshotView || cons.SpaceUID != "sp-view-1" ||
		!cons.Released || cons.Reason != "" || cons.Note != "" {
		t.Fatalf("consistency = %+v, want released SNAPSHOT_VIEW without notes", cons)
	}
	if cons.Snapshot == "" || filepath.Base(srcLog[0]) != cons.Snapshot {
		t.Fatalf("view path %q and consistency snapshot %q disagree", srcLog[0], cons.Snapshot)
	}
	// The ledger receipt carries the same consistency document...
	got := requireReceiptConsistency(t, f, runKey)
	if got.Consistency != cons {
		t.Fatalf("receipt consistency %+v != result consistency %+v", got.Consistency, cons)
	}
	if got.Capture.SnapshotID != f.requirePoint(runKey).SnapshotID {
		t.Fatalf("receipt capture facts lost the snapshot id: %+v", got.Capture)
	}
	// ...and the view must be GONE from the engine (清理不泄漏: released and
	// proven absent by the post-release re-list).
	entries, err := snap.ListSnapshots(t.Context(), "sp-view-1")
	if err != nil || len(entries) != 0 {
		t.Fatalf("post-run snapshot list = %+v, %v (temp view leaked)", entries, err)
	}
	if len(snap.releaseLog) != 1 || snap.releaseLog[0] != cons.Snapshot {
		t.Fatalf("release log = %v, want exactly the view snapshot", snap.releaseLog)
	}
}

// TestCaptureViewFallbackLegs walks every live-path gate in order and pins
// the reason word verbatim + zero view manufacturing.
func TestCaptureViewFallbackLegs(t *testing.T) {
	cases := []struct {
		why    string
		build  func(t *testing.T) (*fakeEngine, SnapshotEngine, CaptureViewResolver)
		source string
		reason string
	}{
		{
			why: "resolver not wired",
			build: func(t *testing.T) (*fakeEngine, SnapshotEngine, CaptureViewResolver) {
				return newFakeEngine(), newFakeSnapshotEngine(), nil
			},
			source: "/srv/data",
			reason: ReasonCaptureViewNotWired,
		},
		{
			why: "snapshot engine not wired",
			build: func(t *testing.T) (*fakeEngine, SnapshotEngine, CaptureViewResolver) {
				return newFakeEngine(), nil, fakeViewResolver{prefix: "/srv/data"}
			},
			source: "/srv/data",
			reason: ReasonSnapshotNoEngine,
		},
		{
			why: "source off every bound space",
			build: func(t *testing.T) (*fakeEngine, SnapshotEngine, CaptureViewResolver) {
				return newFakeEngine(), newFakeSnapshotEngine(), fakeViewResolver{prefix: "/srv/data"}
			},
			source: "/etc/elsewhere",
			reason: ReasonCaptureSourceOffSpace,
		},
		{
			why: "probe unsupported (engine reason verbatim)",
			build: func(t *testing.T) (*fakeEngine, SnapshotEngine, CaptureViewResolver) {
				snap := newFakeSnapshotEngine()
				snap.support["sp-x"] = SnapshotSupport{Supported: false, Reason: "SPACE_NOT_BTRFS"}
				return newFakeEngine(), snap, fakeViewResolver{prefix: "/srv/data", space: "sp-x"}
			},
			source: "/srv/data",
			reason: "SPACE_NOT_BTRFS",
		},
		{
			why: "release capability absent (combination closed, zero creates)",
			build: func(t *testing.T) (*fakeEngine, SnapshotEngine, CaptureViewResolver) {
				return newFakeEngine(), createOnlySnapEngine{inner: newFakeSnapshotEngine()}, fakeViewResolver{prefix: "/srv/data", space: "sp-x"}
			},
			source: "/srv/data",
			reason: ReasonSnapshotViewReleaseUnavailable,
		},
	}
	for _, c := range cases {
		t.Run(c.why, func(t *testing.T) {
			eng, snap, resolver := c.build(t)
			f := newViewFixture(t, eng, snap, resolver)
			task := f.createTaskAt(c.source)

			done, runKey := f.runManual(task)
			if done.State != operation.StateSucceeded {
				t.Fatalf("%s: run landed %s (%s)", c.why, done.State, done.ErrorMessage)
			}
			if srcLog := eng.captureSourceLog(); len(srcLog) != 1 || srcLog[0] != c.source {
				t.Fatalf("%s: capture source = %v, want the live task source", c.why, srcLog)
			}
			cons := requireConsistency(t, done)
			if cons.Source != ConsistencySourceLiveFile || cons.Reason != c.reason {
				t.Fatalf("%s: consistency = %+v, want LIVE_FILE/%s", c.why, cons, c.reason)
			}
			if got := requireReceiptConsistency(t, f, runKey); got.Consistency != cons {
				t.Fatalf("%s: receipt consistency %+v != result %+v", c.why, got.Consistency, cons)
			}
			// No temp snapshot was ever manufactured on a live-path leg.
			if se, ok := snap.(*fakeSnapshotEngine); ok {
				if entries, err := se.ListSnapshots(t.Context(), "sp"); err != nil || len(entries) != 0 {
					t.Fatalf("%s: snapshots were created on a live-path leg: %+v, %v", c.why, entries, err)
				}
			}
		})
	}
}

// TestCaptureViewReleaseFailureLeavesResidualFact: a refused release does
// not flip the capture facts — the point lands anchored and the residual is
// carried verbatim in the consistency document (never a silent leak).
func TestCaptureViewReleaseFailureLeavesResidualFact(t *testing.T) {
	eng := newFakeEngine()
	snap := newFakeSnapshotEngine()
	snap.releaseStill["snap-001"] = true // the minted view resists
	resolver := fakeViewResolver{prefix: "/srv/data", space: "sp-view-1", root: "/mnt/viewroot"}
	f := newViewFixture(t, eng, snap, resolver)
	task := f.createTaskAt("/srv/data")

	done, runKey := f.runManual(task)
	if done.State != operation.StateSucceeded {
		t.Fatalf("run landed %s (%s) — release failure must not invalidate the point", done.State, done.ErrorMessage)
	}
	cons := requireConsistency(t, done)
	if cons.Source != ConsistencySourceSnapshotView || cons.Released {
		t.Fatalf("consistency = %+v, want unreleased SNAPSHOT_VIEW", cons)
	}
	// The refusal word rides the note; the name rides consistency.Snapshot.
	if !strings.Contains(cons.Note, "view release refused") || !strings.Contains(cons.Note, "resists the release") {
		t.Fatalf("residual note does not carry the refusal: %q", cons.Note)
	}
	if body := requireReceiptConsistency(t, f, runKey); body.Consistency.Note != cons.Note {
		t.Fatalf("receipt residual %+v != result %+v", body.Consistency, cons)
	}
	// The residual is REAL: the snapshot is still listed.
	entries, err := snap.ListSnapshots(t.Context(), "sp-view-1")
	if err != nil || len(entries) != 1 {
		t.Fatalf("residual snapshot must stay observable: %+v, %v", entries, err)
	}
}

// TestCaptureViewReleasedOnCaptureFailure: every exit path after the create
// passes the release leg — a failed capture leaves no temp snapshot behind.
func TestCaptureViewReleasedOnCaptureFailure(t *testing.T) {
	eng := newFakeEngine()
	eng.captureErr = errs.E(errs.CodeDependencyBlocked, "fake: repository unreachable")
	snap := newFakeSnapshotEngine()
	resolver := fakeViewResolver{prefix: "/srv/data", space: "sp-view-1", root: "/mnt/viewroot"}
	f := newViewFixture(t, eng, snap, resolver)
	task := f.createTaskAt("/srv/data")

	done, runKey := f.runManual(task)
	if done.State != operation.StateFailed {
		t.Fatalf("capture failure landed %s, want failed", done.State)
	}
	f.requireNoPoint(runKey)
	entries, err := snap.ListSnapshots(t.Context(), "sp-view-1")
	if err != nil || len(entries) != 0 {
		t.Fatalf("failed capture leaked the view snapshot: %+v, %v", entries, err)
	}
}

// TestCaptureViewUnprovenCreateReconciled: an unproven create is reconciled
// through the release leg — when the release proves the absence, the run
// fails DETERMINISTICALLY (the outcome is observed now: zero residual, no
// capture started, a re-run converges) instead of sealing interrupted.
func TestCaptureViewUnprovenCreateReconciled(t *testing.T) {
	eng := newFakeEngine()
	snap := newFakeSnapshotEngine()
	snap.uncertain = "snap-unproven-77"
	resolver := fakeViewResolver{prefix: "/srv/data", space: "sp-view-1", root: "/mnt/viewroot"}
	f := newViewFixture(t, eng, snap, resolver)
	task := f.createTaskAt("/srv/data")

	done, runKey := f.runManual(task)
	if done.State != operation.StateFailed {
		t.Fatalf("reconciled unproven create landed %s (%s), want failed", done.State, done.ErrorMessage)
	}
	if !strings.Contains(done.ErrorMessage, "released and its absence verified") {
		t.Fatalf("reconciliation fact missing from the terminal: %s", done.ErrorMessage)
	}
	if eng.captureCount() != 0 {
		t.Fatal("a capture ran on an unproven view")
	}
	f.requireNoPoint(runKey)
	if len(snap.releaseLog) != 1 || snap.releaseLog[0] != "snap-unproven-77" {
		t.Fatalf("reconciliation release log = %v", snap.releaseLog)
	}
}

// TestCaptureViewUnprovenCreateSealsInterrupted: unproven create AND
// unprovable release — the outcome is unknowable, the run seals interrupted
// with the residual name in the message (re-observation entry, no retry).
func TestCaptureViewUnprovenCreateSealsInterrupted(t *testing.T) {
	eng := newFakeEngine()
	snap := newFakeSnapshotEngine()
	snap.uncertain = "snap-unproven-77"
	snap.releaseErr = fmt.Errorf("fake release killed: %w", ErrUncertain)
	resolver := fakeViewResolver{prefix: "/srv/data", space: "sp-view-1", root: "/mnt/viewroot"}
	f := newViewFixture(t, eng, snap, resolver)
	task := f.createTaskAt("/srv/data")

	op, _ := f.admitManual(task)
	f.waitInterrupted(op.ID)
}

// TestCaptureViewAdoptedRecordsProvenance: the adopt leg records the
// ADOPTED word (this run did not re-prove the consistency; the manifest
// root is the existing source evidence) and never re-captures.
func TestCaptureViewAdoptedRecordsProvenance(t *testing.T) {
	eng := newFakeEngine()
	snap := newFakeSnapshotEngine()
	resolver := fakeViewResolver{prefix: "/srv/data", space: "sp-view-1", root: "/mnt/viewroot"}
	f := newViewFixture(t, eng, snap, resolver)
	task := f.createTaskAt("/srv/data")
	runKey := NewManualRunKey(task.UID)
	// A prior run's artifact is in the repository (crash before acceptance).
	f.engine.seedArtifact(TagFor(PointUIDFor(runKey)), strings.Repeat("ef", 32))

	op := f.admitRunFor(task, runKey, "")
	done := f.waitTerminal(op.ID)
	if done.State != operation.StateSucceeded {
		t.Fatalf("adopt run landed %s (%s)", done.State, done.ErrorMessage)
	}
	if eng.captureCount() != 0 {
		t.Fatal("adopt re-captured")
	}
	cons := requireConsistency(t, done)
	if cons.Source != ConsistencySourceAdopted {
		t.Fatalf("adopt consistency = %+v, want %s", cons, ConsistencySourceAdopted)
	}
	if body := requireReceiptConsistency(t, f, runKey); body.Consistency != cons {
		t.Fatalf("receipt consistency %+v != result %+v", body.Consistency, cons)
	}
	// No view was created for an adopted run.
	if entries, _ := snap.ListSnapshots(t.Context(), "sp-view-1"); len(entries) != 0 {
		t.Fatalf("adopt manufactured a view snapshot: %+v", entries)
	}
}

// TestCaptureViewAlreadyAcceptedEarlyReturnKeepsLedgerWord: the leg-one
// early return does not rewrite the recorded consistency — the ledger row's
// own receipt stays the record.
func TestCaptureViewAlreadyAcceptedEarlyReturnKeepsLedgerWord(t *testing.T) {
	eng := newFakeEngine()
	snap := newFakeSnapshotEngine()
	resolver := fakeViewResolver{prefix: "/srv/data", space: "sp-view-1", root: "/mnt/viewroot"}
	f := newViewFixture(t, eng, snap, resolver)
	task := f.createTaskAt("/srv/data")
	runKey := NewManualRunKey(task.UID)
	f.seedPoint(task, runKey, "", time.Now())

	op := f.admitRunFor(task, runKey, "")
	done := f.waitTerminal(op.ID)
	if done.State != operation.StateSucceeded {
		t.Fatalf("early return landed %s (%s)", done.State, done.ErrorMessage)
	}
	var result runResult
	if err := json.Unmarshal(done.Result, &result); err != nil {
		t.Fatal(err)
	}
	if !result.AlreadyAccepted || result.Consistency != nil {
		t.Fatalf("early return rewrote consistency: %+v", result)
	}
}

// TestCaptureViewMechanismFailuresNeverFoldToLive: a resolver read failure
// and a probe call failure are MECHANISM failures — typed refusals that fail
// the run, never folded into a live-path answer (诚实降级,拒绝 fail-open).
func TestCaptureViewMechanismFailuresNeverFoldToLive(t *testing.T) {
	t.Run("resolver read failure", func(t *testing.T) {
		eng := newFakeEngine()
		resolver := fakeViewResolver{prefix: "/srv/data", spaceErr: errs.E(errs.CodeInternal, "fake: bindings read failed")}
		f := newViewFixture(t, eng, newFakeSnapshotEngine(), resolver)
		task := f.createTaskAt("/srv/data")
		done, _ := f.runManual(task)
		if done.State != operation.StateFailed || !strings.Contains(done.ErrorMessage, "capture view space resolution") {
			t.Fatalf("resolver failure landed %s (%s), want a typed failure", done.State, done.ErrorMessage)
		}
		if eng.captureCount() != 0 {
			t.Fatal("a capture ran on an unresolvable view decision")
		}
	})
	t.Run("probe call failure", func(t *testing.T) {
		eng := newFakeEngine()
		snap := newFakeSnapshotEngine()
		snap.probeErr["sp-x"] = errs.E(errs.CodeInternal, "fake: backend unreachable")
		f := newViewFixture(t, eng, snap, fakeViewResolver{prefix: "/srv/data", space: "sp-x"})
		task := f.createTaskAt("/srv/data")
		done, _ := f.runManual(task)
		if done.State != operation.StateFailed || !strings.Contains(done.ErrorMessage, "capture view capability probe") {
			t.Fatalf("probe failure landed %s (%s), want a typed failure", done.State, done.ErrorMessage)
		}
	})
	t.Run("create typed refusal", func(t *testing.T) {
		eng := newFakeEngine()
		snap := newFakeSnapshotEngine()
		snap.createErr = errs.E(errs.CodeDependencyBlocked, "fake: space read-only")
		f := newViewFixture(t, eng, snap, fakeViewResolver{prefix: "/srv/data", space: "sp-x"})
		task := f.createTaskAt("/srv/data")
		done, _ := f.runManual(task)
		if done.State != operation.StateFailed || !strings.Contains(done.ErrorMessage, "capture view snapshot create") {
			t.Fatalf("create refusal landed %s (%s), want a typed failure", done.State, done.ErrorMessage)
		}
		if entries, _ := snap.ListSnapshots(t.Context(), "sp-x"); len(entries) != 0 {
			t.Fatalf("refused create left snapshots: %+v", entries)
		}
	})
	t.Run("view path unresolvable releases the created view", func(t *testing.T) {
		eng := newFakeEngine()
		snap := newFakeSnapshotEngine()
		resolver := fakeViewResolver{prefix: "/srv/data", space: "sp-x", root: "/mnt/r", viewPathErr: errs.E(errs.CodeNotFound, "fake: binding vanished")}
		f := newViewFixture(t, eng, snap, resolver)
		task := f.createTaskAt("/srv/data")
		done, _ := f.runManual(task)
		if done.State != operation.StateFailed || !strings.Contains(done.ErrorMessage, "capture view path resolution") {
			t.Fatalf("path failure landed %s (%s), want a typed failure", done.State, done.ErrorMessage)
		}
		if entries, _ := snap.ListSnapshots(t.Context(), "sp-x"); len(entries) != 0 {
			t.Fatalf("the created view was not released on the path failure: %+v", entries)
		}
	})
}

// TestEnableCaptureViewsWiringDiscipline: repeat wiring and post-registration
// wiring are assembly bugs, typed refusals; nil is the explicit-off word.
func TestEnableCaptureViewsWiringDiscipline(t *testing.T) {
	db := testutil.OpenControlClone(t)
	t.Cleanup(func() { db.Close() })
	svc, err := NewService(db, newFakeEngine(), Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.EnableCaptureViews(fakeViewResolver{}); err != nil {
		t.Fatalf("first wiring: %v", err)
	}
	if err := svc.EnableCaptureViews(NoCaptureViewResolver()); !errs.Is(err, errs.CodeInternal) {
		t.Fatalf("double wiring = %v, want INTERNAL", err)
	}
	runner := operation.NewRunner(db, nil)
	if err := svc.RegisterKinds(runner); err != nil {
		t.Fatal(err)
	}
	if err := svc.EnableCaptureViews(fakeViewResolver{}); !errs.Is(err, errs.CodeInternal) {
		t.Fatalf("post-registration wiring = %v, want INTERNAL", err)
	}
}

// TestCaptureViewConcurrentRunsIndependentViews: two tasks on one space run
// (different conflict domains) and each gets its own released view — the
// lifecycle carries no shared temp state.
func TestCaptureViewConcurrentRunsIndependentViews(t *testing.T) {
	eng := newFakeEngine()
	snap := newFakeSnapshotEngine()
	resolver := fakeViewResolver{prefix: "/srv/data", space: "sp-view-1", root: "/mnt/viewroot"}
	f := newViewFixture(t, eng, snap, resolver)
	t1 := f.createTaskAt("/srv/data")
	t2 := f.createTaskAt("/srv/data/sub")

	op1, key1 := f.admitManual(t1)
	op2, key2 := f.admitManual(t2)
	d1, d2 := f.waitTerminal(op1.ID), f.waitTerminal(op2.ID)
	if d1.State != operation.StateSucceeded || d2.State != operation.StateSucceeded {
		t.Fatalf("parallel view runs: %s (%s) / %s (%s)", d1.State, d1.ErrorMessage, d2.State, d2.ErrorMessage)
	}
	c1, c2 := requireConsistency(t, d1), requireConsistency(t, d2)
	if c1.Snapshot == "" || c2.Snapshot == "" || c1.Snapshot == c2.Snapshot {
		t.Fatalf("views collided: %s vs %s", c1.Snapshot, c2.Snapshot)
	}
	if !c1.Released || !c2.Released {
		t.Fatalf("views not released: %+v / %+v", c1, c2)
	}
	if entries, _ := snap.ListSnapshots(t.Context(), "sp-view-1"); len(entries) != 0 {
		t.Fatalf("temp views leaked: %+v", entries)
	}
	for _, p := range []string{key1, key2} {
		if body := requireReceiptConsistency(t, f, p); !body.Consistency.Released {
			t.Fatalf("receipt of %s lost the release fact: %+v", p, body.Consistency)
		}
	}
}
