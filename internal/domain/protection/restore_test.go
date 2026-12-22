package protection

// restore_test.go — 恢复面的钉测(naslo-lrj.3,票面验收逐条):
//
//   - digest 重读攻击 fixture(NX-0307):manifest 在受理与执行之间被
//     篡改(假引擎注入两份 manifest)→ 执行面复核拒绝,目标零触碰;
//   - 中断 resume 跳过已发布 item:gate 驻停引擎抽取 → Stop 封存
//     interrupted(已发布 2 item)→ Settle 重排 → 已发布跳过(引擎
//     抽取日志证明不重抽)、未发布重做;
//   - 隔离默认+冲突 FAIL;untrusted 选集再准入;NAMES_CONTENTS_ONLY;
//     恢复前展示(来源/目标/覆盖范围/依赖)。
//
// handler 级 typed 断言直接驱动 handleRestore(绕过 runner,错误码不
// 经过 message 投影);runner 级断言走 Submit + 终态轮询。

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"naslo/internal/errs"
	"naslo/internal/operation"
)

// restoreTestPlan builds the consistent plan params for one point/target
// via the production admission face (the same derivation SubmitRestore
// freezes).
func restoreTestPlan(f *fixture, point RecoveryPoint, place RestorePlacement, include []string) (RestorePlan, AnchoredManifest) {
	f.t.Helper()
	plan, _, manifest, err := f.svc.BuildRestorePlan(f.t.Context(), point.UID, place, include)
	if err != nil {
		f.t.Fatalf("BuildRestorePlan: %v", err)
	}
	return plan, manifest
}

// callRestore drives the handler directly (typed error assertions).
func callRestore(f *fixture, plan RestorePlan) (json.RawMessage, error) {
	f.t.Helper()
	params, err := json.Marshal(plan)
	if err != nil {
		f.t.Fatal(err)
	}
	return f.svc.handleRestore(f.t.Context(), operation.Operation{ID: "op-restore-direct", Params: params})
}

// submitRestoreAndWait admits through the runner and waits for a terminal.
func submitRestoreAndWait(f *fixture, point RecoveryPoint, place RestorePlacement, include []string) (RestorePreview, operation.Operation) {
	f.t.Helper()
	preview, op, err := f.svc.SubmitRestore(f.t.Context(), "usr-gzhd-restore", point.UID, place, include)
	if err != nil {
		f.t.Fatalf("SubmitRestore: %v", err)
	}
	return preview, f.waitTerminal(op.ID)
}

// TestRestoreDigestRereadAttackRefused is the NX-0307 fixture: the fake
// engine injects TWO manifests for the same (tag,id). The window between
// the admission read-back and the execution read-back is exactly where the
// swap lands — the execution face re-derives from ITS OWN read-back,
// compares against the ledger anchor, and refuses BEFORE touching the
// target. The admission face refuses the same drift when the swap lands
// before it.
func TestRestoreDigestRereadAttackRefused(t *testing.T) {
	f := newFixture(t)
	task := f.createTask("restore", `{}`, `{}`)
	point := f.seedRestorablePoint(task, task.UID+"@manual-r1")
	place := f.targetPlacement("target")
	target := place.Abs
	if err := os.MkdirAll(target, 0o755); err != nil {
		t.Fatal(err)
	}

	evil := []ManifestItem{
		{RelativePath: "a.txt", Type: "file", Size: 999},
		{RelativePath: "evil.txt", Type: "file", Size: 4},
	}

	// The window, phase 1: the ADMISSION read-back anchors M1 (the plan is
	// frozen against it).
	plan, _ := restoreTestPlan(f, point, place, nil)

	// Phase 2: the swap window — a self-consistent second manifest
	// (per-item facts internally coherent: exactly the NX-0307 attack
	// shape per-item self-checks cannot catch).
	f.engine.swapManifest(point.Tag, point.SnapshotID, evil)

	// The EXECUTION face re-reads and refuses before any target write.
	_, done := submitRestoreAndWaitForPlan(f, plan)
	if done.State != operation.StateFailed {
		t.Fatalf("swap-window restore landed %s, want failed", done.State)
	}
	if !strings.Contains(done.ErrorMessage, "not provably the anchored point") &&
		!strings.Contains(done.ErrorMessage, "recovery point read-back is not provably the anchored point") &&
		!strings.Contains(done.ErrorMessage, "frozen coverage no longer matches") {
		t.Fatalf("swap-window refusal message wrong: %s", done.ErrorMessage)
	}
	assertNoTargetEffect(f, plan, target)
}

// submitRestoreAndWaitForPlan admits through the runner with a plan whose
// facts were frozen earlier (the params ARE the plan; the idempotency key
// is fresh) and waits for a terminal.
func submitRestoreAndWaitForPlan(f *fixture, plan RestorePlan) (RestorePreview, operation.Operation) {
	f.t.Helper()
	runner := f.svc.registeredRunner()
	params, err := json.Marshal(plan)
	if err != nil {
		f.t.Fatal(err)
	}
	op, err := runner.Submit(f.t.Context(), operation.New{
		Kind:    KindRestoreRun,
		Target:  plan.PointUID,
		Domains: []string{RestoreDomain(plan.PointUID)},
		Params:  params,
		Subject: "usr-op-test"})
	if err != nil {
		f.t.Fatalf("Submit(frozen plan): %v", err)
	}
	return RestorePreview{PlanKey: plan.PlanKey}, f.waitTerminal(op.ID)
}

// assertNoTargetEffect is the 发布前目标零触碰 assertion set: no engine
// extraction, no staging, no publish rows, no bytes at the target.
func assertNoTargetEffect(f *fixture, plan RestorePlan, target string) {
	f.t.Helper()
	if calls := f.engine.restoreCalls(); len(calls) != 0 {
		f.t.Fatalf("engine extracted during a refused run: %v", calls)
	}
	entries, err := os.ReadDir(target)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return // the target was never created: zero touch, by definition
		}
		f.t.Fatal(err)
	}
	if len(entries) != 0 {
		f.t.Fatalf("target touched by the refused run: %d entries", len(entries))
	}
	rows, err := PublishedItems(f.t.Context(), f.db, plan.PlanKey)
	if err != nil {
		f.t.Fatal(err)
	}
	if len(rows) != 0 {
		f.t.Fatalf("published rows landed for a refused plan: %d", len(rows))
	}
}

// TestRestoreDigestDriftBeforeAnyTargetWrite drives the handler directly
// for the typed code of the same gate, and pins that a swap landing BEFORE
// admission refuses at the admission face.
func TestRestoreDigestDriftBeforeAnyTargetWrite(t *testing.T) {
	f := newFixture(t)
	task := f.createTask("restore", `{}`, `{}`)
	point := f.seedRestorablePoint(task, task.UID+"@manual-r1")
	place := f.targetPlacement("target")
	target := place.Abs

	// (a) admission face: swap before the plan is built.
	f.engine.swapManifest(point.Tag, point.SnapshotID, []ManifestItem{
		{RelativePath: "a.txt", Type: "file", Size: 999},
	})
	if _, _, _, err := f.svc.BuildRestorePlan(f.t.Context(), point.UID, place, nil); !errs.Is(err, errs.CodeObservationStale) {
		t.Fatalf("admission over a swapped manifest = %v, want OBSERVATION_STALE", err)
	}
	if calls := f.engine.restoreCalls(); len(calls) != 0 {
		t.Fatalf("engine extracted during refused admission: %v", calls)
	}

	// (b) execution face: the frozen plan survives admission, the swap
	// lands in the window, execution refuses typed.
	fresh := f.seedRestorablePoint(task, task.UID+"@manual-r2")
	plan, _ := restoreTestPlan(f, fresh, place, nil)
	f.engine.swapManifest(fresh.Tag, fresh.SnapshotID, []ManifestItem{
		{RelativePath: "a.txt", Type: "file", Size: 999},
		{RelativePath: "evil.txt", Type: "file", Size: 4},
	})
	_, err := callRestore(f, plan)
	if !errs.Is(err, errs.CodeObservationStale) {
		t.Fatalf("swap-window execution = %v, want OBSERVATION_STALE", err)
	}
	assertNoTargetEffect(f, plan, target)
}

// TestRestoreIsolationAndConflictFail pins 恢复默认隔离 + 冲突 FAIL only:
// foreign content at a decided path FAILs the run before any engine call,
// the foreign bytes stay intact, and the isolated-target shape gates
// refuse the live source and the repository as targets.
func TestRestoreIsolationAndConflictFail(t *testing.T) {
	f := newFixture(t)
	task := f.createTask("restore", `{}`, `{}`)
	point := f.seedRestorablePoint(task, task.UID+"@manual-r1")
	place := f.targetPlacement("target")
	target := place.Abs
	if err := os.MkdirAll(target, 0o755); err != nil {
		t.Fatal(err)
	}
	foreign := filepath.Join(target, "a.txt")
	if err := os.WriteFile(foreign, []byte("FOREIGN"), 0o600); err != nil {
		t.Fatal(err)
	}

	_, done := submitRestoreAndWait(f, point, place, nil)
	if done.State != operation.StateFailed {
		t.Fatalf("conflicting restore landed %s, want failed", done.State)
	}
	if !strings.Contains(done.ErrorMessage, "never overwrites") {
		t.Fatalf("conflict refusal message wrong: %s", done.ErrorMessage)
	}
	if calls := f.engine.restoreCalls(); len(calls) != 0 {
		t.Fatalf("engine extracted before/despite the conflict gate: %v", calls)
	}
	b, err := os.ReadFile(foreign)
	if err != nil || string(b) != "FOREIGN" {
		t.Fatalf("foreign bytes disturbed: %q err=%v", b, err)
	}

	// Isolation shape gates: the live source, anything under it, the
	// repository and anything under it are refused targets. The placements
	// carry a syntactically valid rel — the abs-isolation gate is what must
	// fire (a client never hands mismatched (rel, abs); the wiring derives
	// abs from (rootId, rel)).
	for _, bad := range []string{
		task.Source,
		task.Source + "/nested",
		task.Target,
		task.Target + "/nested",
	} {
		place := RestorePlacement{RootID: fixtureRootID, Rel: "shape", Abs: bad}
		if _, err := f.svc.PreviewRestore(f.t.Context(), point.UID, place, nil); !errs.Is(err, errs.CodeSchemaInvalid) {
			t.Fatalf("PreviewRestore target %q = %v, want SCHEMA_INVALID", bad, err)
		}
	}
	// Placement grammar gates: relative display path, filesystem root,
	// missing root anchor, traversal rel.
	for _, bad := range []RestorePlacement{
		{RootID: fixtureRootID, Rel: "shape", Abs: "relative/path"},
		{RootID: fixtureRootID, Rel: "shape", Abs: "/"},
		{RootID: "", Rel: "shape", Abs: "/tmp/somewhere"},
		{RootID: fixtureRootID, Rel: "../outside", Abs: "/tmp/somewhere"},
	} {
		if _, err := f.svc.PreviewRestore(f.t.Context(), point.UID, bad, nil); !errs.Is(err, errs.CodeSchemaInvalid) {
			t.Fatalf("PreviewRestore placement %+v = %v, want SCHEMA_INVALID", bad, err)
		}
	}
}

// TestRestoreSelectionUntrustedReadmission pins 选集 untrusted 再准入:
// (a) admission refuses selections outside the anchored coverage;
// (b) a fully self-consistent FORGED plan (chains and planKey intact)
// whose selection names a path the anchored manifest does not carry is
// refused at execution — never silently narrowed, never widened.
func TestRestoreSelectionUntrustedReadmission(t *testing.T) {
	f := newFixture(t)
	task := f.createTask("restore", `{}`, `{}`)
	point := f.seedRestorablePoint(task, task.UID+"@manual-r1")
	place := f.targetPlacement("target")

	// (a) admission face.
	if _, _, _, err := f.svc.BuildRestorePlan(f.t.Context(), point.UID, place, []string{"phantom.txt"}); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("phantom selection at admission = %v, want SCHEMA_INVALID", err)
	}

	// (b) forged-but-self-consistent params at execution.
	plan, manifest := restoreTestPlan(f, point, place, nil)
	forged := plan
	forged.Include = []string{"phantom.txt"}
	key, err := PlanKeyFor(forged.PointUID, forged.Target, forged.Include)
	if err != nil {
		t.Fatal(err)
	}
	forged.PlanKey = key // the attacker fixes the planKey chain too
	_ = manifest
	_, err = callRestore(f, forged)
	if !errs.Is(err, errs.CodeObservationStale) {
		t.Fatalf("forged selection at execution = %v, want OBSERVATION_STALE", err)
	}
	if calls := f.engine.restoreCalls(); len(calls) != 0 {
		t.Fatalf("engine extracted for a stale selection: %v", calls)
	}
}

// TestRestoreNarrowedSelectionPublishesExactlyTheSelection: a legitimate
// selection publishes exactly its items — the ledger and the target agree.
func TestRestoreNarrowedSelectionPublishesExactlyTheSelection(t *testing.T) {
	f := newFixture(t)
	task := f.createTask("restore", `{}`, `{}`)
	point := f.seedRestorablePoint(task, task.UID+"@manual-r1")
	place := f.targetPlacement("target")
	target := place.Abs

	_, done := submitRestoreAndWait(f, point, place, []string{"sub/b.txt", "sub/b.txt"})
	if done.State != operation.StateSucceeded {
		t.Fatalf("narrowed restore landed %s (%s)", done.State, done.ErrorMessage)
	}
	var result restoreResult
	if err := json.Unmarshal(done.Result, &result); err != nil {
		t.Fatal(err)
	}
	if result.Total != 1 || result.Published != 1 || result.SkippedResume != 0 {
		t.Fatalf("narrowed result wrong: %+v", result)
	}
	rows, err := PublishedItems(f.t.Context(), f.db, result.PlanKey)
	if err != nil || len(rows) != 1 || rows[0].RelPath != "sub/b.txt" {
		t.Fatalf("narrowed ledger wrong: %v %v", rows, err)
	}
	if _, err := os.Lstat(filepath.Join(target, "sub", "b.txt")); err != nil {
		t.Fatalf("selected item not at target: %v", err)
	}
	if _, err := os.Lstat(filepath.Join(target, "a.txt")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("unselected item landed at target: %v", err)
	}
}

// TestRestoreResumeSkipsPublishedItems is the 断点续做 pin on the PER-ITEM
// extraction path (the batch path carries its own resume pin:
// TestRestoreBatchResumeCoversOnlyRemaining): the publish loop parks
// inside the engine extraction of the third item; Stop seals the operation
// interrupted with two items published; the re-observation path (Settle →
// queued on a fresh runner over the same evidence) resumes: published
// items are skipped (the engine log proves they are NOT re-extracted),
// unpublished items are redone, the operation lands succeeded with
// per-item progress complete.
func TestRestoreResumeSkipsPublishedItems(t *testing.T) {
	f := newPerItemFixture(t)
	task := f.createTask("restore", `{}`, `{}`)
	point := f.seedRestorablePoint(task, task.UID+"@manual-r1")
	place := f.targetPlacement("target")
	target := place.Abs

	gate := f.engine.setRestoreGate("/fake/source/sub/b.txt")
	_, op, err := f.svc.SubmitRestore(f.t.Context(), "usr-gzhd-restore", point.UID, place, nil)
	if err != nil {
		t.Fatalf("SubmitRestore: %v", err)
	}
	plan, _, _, err := f.svc.BuildRestorePlan(f.t.Context(), point.UID, place, nil)
	if err != nil {
		t.Fatal(err)
	}
	// Publishes run in manifest order: a.txt, sub — then the gate parks
	// the third extraction. The ledger names the stop point: two rows.
	waitFor(t, 5*time.Second, func() bool {
		rows, err := PublishedItems(f.t.Context(), f.db, plan.PlanKey)
		return err == nil && len(rows) >= 2
	})

	// Stop mid-flight: the handler observes the runner shutdown and the
	// runner seals interrupted (result unknown, occupancy kept).
	f.runner.Stop(context.Background())
	stopped, err := f.runner.Get(f.t.Context(), op.ID)
	if err != nil {
		t.Fatal(err)
	}
	if stopped.State != operation.StateInterrupted {
		t.Fatalf("stopped restore landed %s, want interrupted", stopped.State)
	}
	if calls := f.engine.restoreCalls(); len(calls) != 2 {
		t.Fatalf("run 1 extraction log = %v, want exactly the two pre-gate items", calls)
	}

	// Re-observation resumes the interrupted operation: a fresh runner and
	// service over the SAME database and engine, Settle → queued.
	ctx2, cancel2 := context.WithCancel(context.Background())
	defer cancel2()
	svc2, err := NewService(f.db, perItemEngine{f.engine}, Config{PollInterval: 15 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	if err := svc2.EnableRestoreRoots(fakeRestoreRoots{fixtureRootID: f.rootDir}); err != nil {
		t.Fatal(err)
	}
	runner2 := operation.NewRunner(f.db, nil)
	if err := svc2.RegisterKinds(runner2); err != nil {
		t.Fatal(err)
	}
	if err := runner2.Start(ctx2); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { runner2.Stop(context.Background()) })

	if _, err := runner2.Settle(f.t.Context(), op.ID, operation.StateQueued, nil, "resumed after re-observation"); err != nil {
		t.Fatalf("Settle: %v", err)
	}
	close(gate) // release the parked extraction path

	resumed := waitUntilTerminal(t, runner2, op.ID)
	if resumed.State != operation.StateSucceeded {
		t.Fatalf("resumed restore landed %s (%s)", resumed.State, resumed.ErrorMessage)
	}

	// The engine log IS the skip proof: four extractions total, each item
	// exactly once — the two published before the interrupt were never
	// re-extracted, only the unpublished were redone.
	calls := f.engine.restoreCalls()
	want := []string{"/fake/source/a.txt", "/fake/source/sub", "/fake/source/sub/b.txt", "/fake/source/sub/empty"}
	if len(calls) != len(want) {
		t.Fatalf("extraction log = %v, want %v (published items must not re-extract)", calls, want)
	}
	for i := range want {
		if calls[i] != want[i] {
			t.Fatalf("extraction log[%d] = %s, want %s", i, calls[i], want[i])
		}
	}

	// The ledger and the target agree; progress is complete.
	rows, err := PublishedItems(f.t.Context(), f.db, plan.PlanKey)
	if err != nil || len(rows) != 4 {
		t.Fatalf("published ledger after resume = %d rows err=%v, want 4", len(rows), err)
	}
	var result restoreResult
	if err := json.Unmarshal(resumed.Result, &result); err != nil {
		t.Fatal(err)
	}
	if result.Total != 4 || result.Published != 2 || result.SkippedResume != 2 {
		t.Fatalf("resume result wrong: %+v", result)
	}
	if resumed.ProgressTotal != 4 || resumed.ProgressDone != 4 {
		t.Fatalf("per-item progress incomplete: %d/%d", resumed.ProgressDone, resumed.ProgressTotal)
	}
	b, err := os.ReadFile(filepath.Join(target, "a.txt"))
	if err != nil || len(b) != 6 {
		t.Fatalf("published a.txt wrong: %d bytes err=%v", len(b), err)
	}
	if fi, err := os.Lstat(filepath.Join(target, "sub", "empty")); err != nil || !fi.IsDir() {
		t.Fatalf("empty dir item not published: %v", err)
	}
	if _, err := os.Lstat(filepath.Join(target, stagingDirName(plan.PlanKey))); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("staging scratch left behind: %v", err)
	}
}

// waitUntilTerminal polls an operation on an explicit runner (the resume
// test's second runner owns the row after Settle).
func waitUntilTerminal(t *testing.T, runner *operation.Runner, opID string) operation.Operation {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		op, err := runner.Get(context.Background(), opID)
		if err != nil {
			t.Fatalf("runner.Get: %v", err)
		}
		if op.State.Terminal() {
			return op
		}
		time.Sleep(2 * time.Millisecond)
	}
	op, _ := runner.Get(context.Background(), opID)
	t.Fatalf("operation %s never reached a terminal state (state=%s)", opID, op.State)
	return op
}

// waitFor polls until cond holds or the deadline passes (fail, never spin).
func waitFor(t *testing.T, within time.Duration, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(within)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(2 * time.Millisecond)
	}
	t.Fatal("condition never held within the deadline")
}

// fakeRestoreIncludes renders the extraction log the fake engine produces
// for the default coverage (root+"/"+rel, manifest order).
func fakeRestoreIncludes(rels ...string) []string {
	out := make([]string, 0, len(rels))
	for _, rel := range rels {
		out = append(out, "/fake/source/"+rel)
	}
	return out
}

// requireExtractionLog asserts the engine's extraction log equals want
// exactly (order included) — the resume/skip proofs read it.
func requireExtractionLog(t *testing.T, f *fixture, want []string) {
	t.Helper()
	calls := f.engine.restoreCalls()
	if len(calls) != len(want) {
		t.Fatalf("extraction log = %v, want %v", calls, want)
	}
	for i := range want {
		if calls[i] != want[i] {
			t.Fatalf("extraction log[%d] = %s, want %s", i, calls[i], want[i])
		}
	}
}

// TestRestoreBatchSingleSpawnPin is the naslo-267 spawn-count pin, both
// sides of the coexistence: an engine carrying the batch verb restores N
// decided items with exactly ONE extraction spawn (N spawns → 1) whose
// per-include log is the whole decided set in manifest order; an engine
// without the verb keeps the legacy per-item shape — N spawns, zero batch
// calls. The publish ledger and the target bytes are identical discipline
// on both paths.
func TestRestoreBatchSingleSpawnPin(t *testing.T) {
	want := fakeRestoreIncludes("a.txt", "sub", "sub/b.txt", "sub/empty")

	// (a) batch path: one spawn for the whole decided set.
	f := newFixture(t)
	task := f.createTask("restore-batch", `{}`, `{}`)
	point := f.seedRestorablePoint(task, task.UID+"@manual-r1")
	place := f.targetPlacement("target")
	target := place.Abs
	preview, done := submitRestoreAndWait(f, point, place, nil)
	if done.State != operation.StateSucceeded {
		t.Fatalf("batch restore landed %s (%s)", done.State, done.ErrorMessage)
	}
	if spawns := f.engine.batchSpawns(); spawns != 1 {
		t.Fatalf("batch spawns = %d, want 1 (N spawns → 1)", spawns)
	}
	requireExtractionLog(t, f, want)
	rows, err := PublishedItems(f.t.Context(), f.db, preview.PlanKey)
	if err != nil || len(rows) != 4 {
		t.Fatalf("batch ledger = %d rows err=%v, want 4", len(rows), err)
	}
	b, err := os.ReadFile(filepath.Join(target, "a.txt"))
	if err != nil || len(b) != 6 {
		t.Fatalf("published a.txt wrong: %d bytes err=%v", len(b), err)
	}

	// (b) per-item path (no batch verb): N spawns, same final facts.
	fp := newPerItemFixture(t)
	taskp := fp.createTask("restore-peritem", `{}`, `{}`)
	pointp := fp.seedRestorablePoint(taskp, taskp.UID+"@manual-r1")
	placep := fp.targetPlacement("target")
	_, donep := submitRestoreAndWait(fp, pointp, placep, nil)
	if donep.State != operation.StateSucceeded {
		t.Fatalf("per-item restore landed %s (%s)", donep.State, donep.ErrorMessage)
	}
	if spawns := fp.engine.batchSpawns(); spawns != 0 {
		t.Fatalf("per-item path made %d batch spawns, want 0", spawns)
	}
	requireExtractionLog(t, fp, want) // N per-item extractions, same order
}

// TestRestoreBatchResumeCoversOnlyRemaining pins the batch-path resume
// contract (批内部分失败 → 已发布不重抽): a previous attempt left two
// decided items published (ledger rows via the production API + the same
// bytes at the target — exactly the world a mid-publish crash leaves);
// the re-run spawns ONCE and the spawn covers ONLY the remaining set (the
// engine log proves the published two were never re-extracted), the
// ledger completes, and the result reports the resume split.
func TestRestoreBatchResumeCoversOnlyRemaining(t *testing.T) {
	f := newFixture(t)
	task := f.createTask("restore-batch-resume", `{}`, `{}`)
	point := f.seedRestorablePoint(task, task.UID+"@manual-r1")
	place := f.targetPlacement("target")
	target := place.Abs
	if err := os.MkdirAll(target, 0o755); err != nil {
		t.Fatal(err)
	}
	plan, _, _, err := f.svc.BuildRestorePlan(f.t.Context(), point.UID, place, nil)
	if err != nil {
		t.Fatal(err)
	}

	// The crashed attempt's world: the first two decided items published.
	for _, it := range defaultRestoreItems()[:2] {
		p := filepath.Join(target, filepath.FromSlash(it.RelativePath))
		if it.Type == "dir" {
			if err := os.MkdirAll(p, 0o755); err != nil {
				t.Fatal(err)
			}
		} else {
			if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(p, bytes.Repeat([]byte("d"), int(it.Size)), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		if err := RecordPublishedItem(f.t.Context(), f.db, newRestoreItemFacts(plan.PlanKey, point.UID, it, time.Now())); err != nil {
			t.Fatal(err)
		}
	}

	_, done := submitRestoreAndWaitForPlan(f, plan)
	if done.State != operation.StateSucceeded {
		t.Fatalf("resumed batch restore landed %s (%s)", done.State, done.ErrorMessage)
	}

	// The ONE resume spawn carried ONLY the remaining set — the published
	// two were never re-extracted (已发布不重抽,以引擎日志为证).
	if spawns := f.engine.batchSpawns(); spawns != 1 {
		t.Fatalf("resume batch spawns = %d, want 1 (remaining set only)", spawns)
	}
	requireExtractionLog(t, f, fakeRestoreIncludes("sub/b.txt", "sub/empty"))

	rows, err := PublishedItems(f.t.Context(), f.db, plan.PlanKey)
	if err != nil || len(rows) != 4 {
		t.Fatalf("published ledger after resume = %d rows err=%v, want 4", len(rows), err)
	}
	var result restoreResult
	if err := json.Unmarshal(done.Result, &result); err != nil {
		t.Fatal(err)
	}
	if result.Total != 4 || result.Published != 2 || result.SkippedResume != 2 {
		t.Fatalf("resume result wrong: %+v", result)
	}
	assertFileContent(t, filepath.Join(target, "a.txt"), "dddddd")
	assertFileContent(t, filepath.Join(target, "sub", "b.txt"), "ddddd")
	if fi, err := os.Lstat(filepath.Join(target, "sub", "empty")); err != nil || !fi.IsDir() {
		t.Fatalf("remaining dir item not published: %v", err)
	}
	if _, err := os.Lstat(filepath.Join(target, stagingDirName(plan.PlanKey))); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("staging scratch left behind: %v", err)
	}
}

// TestRestoreBatchSealParksInsideEngineVerb keeps the mid-flight seal
// shape on the batch path: the gate parks INSIDE RestoreItems (发布侧
// 无钩子,密封点保留在引擎动词内) — the spawn materializes the first two
// includes, parks on the third; runner Stop seals the operation
// interrupted with NOTHING published yet (the publish loop only runs
// after the extraction returns); the resumed run re-spawns ONCE over the
// remaining set (nothing published → the whole decided set) and lands
// succeeded with the ledger complete.
func TestRestoreBatchSealParksInsideEngineVerb(t *testing.T) {
	f := newFixture(t)
	task := f.createTask("restore-batch-seal", `{}`, `{}`)
	point := f.seedRestorablePoint(task, task.UID+"@manual-r1")
	place := f.targetPlacement("target")
	target := place.Abs

	gate := f.engine.setRestoreGate("/fake/source/sub/b.txt")
	_, op, err := f.svc.SubmitRestore(f.t.Context(), "usr-gzhd-restore", point.UID, place, nil)
	if err != nil {
		t.Fatalf("SubmitRestore: %v", err)
	}
	plan, _, _, err := f.svc.BuildRestorePlan(f.t.Context(), point.UID, place, nil)
	if err != nil {
		t.Fatal(err)
	}
	// The batch verb materializes progressively: two includes logged, the
	// third parked inside the spawn.
	waitFor(t, 5*time.Second, func() bool {
		return len(f.engine.restoreCalls()) >= 2
	})

	// Stop mid-flight: the parked spawn observes the runner shutdown and
	// the runner seals interrupted (result unknown, occupancy kept).
	f.runner.Stop(context.Background())
	stopped, err := f.runner.Get(f.t.Context(), op.ID)
	if err != nil {
		t.Fatal(err)
	}
	if stopped.State != operation.StateInterrupted {
		t.Fatalf("stopped batch restore landed %s, want interrupted", stopped.State)
	}
	if spawns := f.engine.batchSpawns(); spawns != 1 {
		t.Fatalf("run 1 batch spawns = %d, want 1", spawns)
	}
	requireExtractionLog(t, f, fakeRestoreIncludes("a.txt", "sub"))
	rows, err := PublishedItems(f.t.Context(), f.db, plan.PlanKey)
	if err != nil || len(rows) != 0 {
		t.Fatalf("interrupted batch published %d rows err=%v, want 0 (publish starts after the extraction returns)", len(rows), err)
	}

	// Re-observation resumes the interrupted operation: a fresh runner and
	// service over the SAME database and engine, Settle → queued.
	ctx2, cancel2 := context.WithCancel(context.Background())
	defer cancel2()
	svc2, err := NewService(f.db, f.engine, Config{PollInterval: 15 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	if err := svc2.EnableRestoreRoots(fakeRestoreRoots{fixtureRootID: f.rootDir}); err != nil {
		t.Fatal(err)
	}
	runner2 := operation.NewRunner(f.db, nil)
	if err := svc2.RegisterKinds(runner2); err != nil {
		t.Fatal(err)
	}
	if err := runner2.Start(ctx2); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { runner2.Stop(context.Background()) })

	if _, err := runner2.Settle(f.t.Context(), op.ID, operation.StateQueued, nil, "resumed after re-observation"); err != nil {
		t.Fatalf("Settle: %v", err)
	}
	close(gate) // release the parked include inside the batch verb

	resumed := waitUntilTerminal(t, runner2, op.ID)
	if resumed.State != operation.StateSucceeded {
		t.Fatalf("resumed batch restore landed %s (%s)", resumed.State, resumed.ErrorMessage)
	}
	if spawns := f.engine.batchSpawns(); spawns != 2 {
		t.Fatalf("resume batch spawns = %d, want 2 (one per attempt)", spawns)
	}
	// Nothing was published by the interrupted attempt, so the remaining
	// set is the whole decided set: staging is disposable scratch, the
	// ledger is the resume truth.
	requireExtractionLog(t, f, fakeRestoreIncludes(
		"a.txt", "sub", "a.txt", "sub", "sub/b.txt", "sub/empty"))

	rows, err = PublishedItems(f.t.Context(), f.db, plan.PlanKey)
	if err != nil || len(rows) != 4 {
		t.Fatalf("published ledger after resume = %d rows err=%v, want 4", len(rows), err)
	}
	var result restoreResult
	if err := json.Unmarshal(resumed.Result, &result); err != nil {
		t.Fatal(err)
	}
	if result.Total != 4 || result.Published != 4 || result.SkippedResume != 0 {
		t.Fatalf("resume result wrong: %+v", result)
	}
	if resumed.ProgressTotal != 4 || resumed.ProgressDone != 4 {
		t.Fatalf("per-item progress incomplete: %d/%d", resumed.ProgressDone, resumed.ProgressTotal)
	}
	assertFileContent(t, filepath.Join(target, "a.txt"), "dddddd")
	if fi, err := os.Lstat(filepath.Join(target, "sub", "empty")); err != nil || !fi.IsDir() {
		t.Fatalf("empty dir item not published: %v", err)
	}
	if _, err := os.Lstat(filepath.Join(target, stagingDirName(plan.PlanKey))); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("staging scratch left behind: %v", err)
	}
}

// TestRestorePublishStripsPrivilegeBits:NAMES_CONTENTS_ONLY 红线——快照
// 携带的特权位(setuid/setgid/sticky)永不借恢复复活。staged inode 在
// 链接前被归一(发布路径与 staged 共享 inode,先归一再链接 = 最终路径
// 从出现起就没有特权窗口),基础 rwx 形状保留(2026-10-05 审查裁决)。
func TestRestorePublishStripsPrivilegeBits(t *testing.T) {
	f := newFixture(t)
	task := f.createTask("restore-suid", `{}`, `{}`)
	point := f.seedRestorablePoint(task, task.UID+"@manual-r1")
	// 快照里的 a.txt 携带 setuid+0755(如一台旧宿主上的 root 工具)。
	f.engine.stagePrivileged["a.txt"] = 0o4755
	f.engine.stagePrivileged["sub/b.txt"] = 0o7777
	place := f.targetPlacement("target")
	target := place.Abs

	_, done := submitRestoreAndWait(f, point, place, nil)
	if done.State != operation.StateSucceeded {
		t.Fatalf("restore landed %s (%s)", done.State, done.ErrorMessage)
	}
	for rel, want := range map[string]os.FileMode{
		"a.txt":     0o755, // setuid 剥离,rwx 形状保留
		"sub/b.txt": 0o777, // setuid/setgid/sticky 全剥
	} {
		fi, err := os.Lstat(filepath.Join(target, filepath.FromSlash(rel)))
		if err != nil {
			t.Fatalf("published %s missing: %v", rel, err)
		}
		if fi.Mode() != want {
			t.Fatalf("published %s mode = %o, want %o (privilege bits must not survive a restore)", rel, fi.Mode(), want)
		}
	}
}

// uncertainBatchEngine decorates the fake engine: the batch extraction verb
// answers with the domain's in-band uncertain shape (the same wrapping the
// real restic engine produces when the dump/restore child is killed:
// EXEC_KILLED → extractionUncertain → protection.ErrUncertain).
type uncertainBatchEngine struct{ Engine }

func (uncertainBatchEngine) RestoreItems(ctx context.Context, snapshotID, stagingDir string, includes []string) (RestoreFacts, error) {
	return RestoreFacts{}, fmt.Errorf("%w: fake: batch extraction child killed mid-spawn", ErrUncertain)
}

// TestRestoreUncertainExtractionSealsInterrupted pins the three-state seam
// the file header and extractOne/extractBatch both promise ("the caller
// seals interrupted"): an extraction whose outcome cannot be proven — the
// runner alive, no user cancel observed — must land interrupted with the
// point fence kept, never a deterministic FAILED whose product meaning is
// "safe to retry now" (§9 / 工程纪律 4; the runner folds a plain handler
// error into failed, so the handler must seal first).
func TestRestoreUncertainExtractionSealsInterrupted(t *testing.T) {
	f := newFixture(t)
	f.svc.engine = uncertainBatchEngine{f.engine}
	task := f.createTask("restore", `{}`, `{}`)
	point := f.seedRestorablePoint(task, task.UID+"@manual-r1")
	place := f.targetPlacement("target")

	preview, op, err := f.svc.SubmitRestore(f.t.Context(), "usr-gzhd-restore", point.UID, place, nil)
	if err != nil {
		t.Fatalf("SubmitRestore: %v", err)
	}
	_ = preview
	// interrupted is intentionally NON-terminal (§9 row four); poll for the
	// seal itself, not for a terminal word.
	var done operation.Operation
	waitFor(t, 5*time.Second, func() bool {
		done, err = f.runner.Get(f.t.Context(), op.ID)
		return err == nil && done.State == operation.StateInterrupted
	})
	if err != nil {
		t.Fatalf("runner.Get: %v", err)
	}
	if done.State != operation.StateInterrupted {
		t.Fatalf("uncertain extraction landed %s (%s); an unprovable outcome must seal interrupted with occupancy kept — FAILED's retry-now meaning is a lie here",
			done.State, done.ErrorMessage)
	}
}

// scriptedDumpStream models the REAL dump child's death law (naslo-mb1m):
// killOnAbandon = the child is still writing when the parser aborts — closing
// stdout gives it EPIPE and it dies signalled, which the nasd adapter renders
// as kill-family ErrUncertain (EXEC_KILLED → extractionUncertain); a child
// that already wrote everything and exited 0 answers Wait nil no matter what
// the consumer does with the pipe.
type scriptedDumpStream struct {
	reader        io.Reader
	killOnAbandon bool
	closed        bool
}

func (s *scriptedDumpStream) Read(p []byte) (int, error) { return s.reader.Read(p) }
func (s *scriptedDumpStream) Close() error               { s.closed = true; return nil }
func (s *scriptedDumpStream) Wait() error {
	if s.killOnAbandon && s.closed {
		return fmt.Errorf("%w: fake: dump child died on EPIPE after stdout close (the real adapter's EXEC_KILLED → extractionUncertain shape)", ErrUncertain)
	}
	return nil
}

// scriptedDumperEngine gives the fake engine the StreamDumper face: the
// service's dump extraction leg runs (one root spawn), anchored read-backs
// still come from the embedded fake engine.
type scriptedDumperEngine struct {
	Engine
	archive       []byte
	killOnAbandon bool
}

func (d scriptedDumperEngine) Dump(_ context.Context, _, _ string) (DumpStream, error) {
	return &scriptedDumpStream{reader: bytes.NewReader(d.archive), killOnAbandon: d.killOnAbandon}, nil
}

// dumpViolationArchives builds full-coverage root dumps for
// defaultRestoreItems (root "/fake/source"): a MID-STREAM violation (the
// child is still writing when the parser refuses) and a TAIL violation (the
// anchored entries are all present and the extra entry is the last thing
// before the terminator — the child has already exited 0 when the parser
// refuses). The SAME deterministic defect must land the SAME verdict from
// either stream position.
func dumpViolationArchives() (mid, tail []byte) {
	valid := []rawTarEntry{
		{name: "fake/source/a.txt", typ: '0', data: []byte("dddddd"), size: -1},
		{name: "fake/source/sub", typ: '5'},
		{name: "fake/source/sub/b.txt", typ: '0', data: []byte("eeeee"), size: -1},
		{name: "fake/source/sub/empty", typ: '5'},
	}
	extra := rawTarEntry{name: "fake/source/unanchored-extra", typ: '0', data: []byte("zz"), size: -1}
	midEntries := append([]rawTarEntry{valid[0], extra}, valid[1:]...)
	tailEntries := append(append([]rawTarEntry(nil), valid...), extra)
	return makeRawTar(midEntries...), makeRawTar(tailEntries...)
}

// waitRestoreVerdict polls until the restore run lands failed or interrupted
// (interrupted is intentionally NON-terminal — the poll must accept the buggy
// verdict quickly, not spin to the deadline against it).
func waitRestoreVerdict(f *fixture, opID string) operation.Operation {
	f.t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		op, err := f.runner.Get(f.t.Context(), opID)
		if err != nil {
			f.t.Fatalf("runner.Get: %v", err)
		}
		if op.State == operation.StateFailed || op.State == operation.StateInterrupted {
			return op
		}
		time.Sleep(2 * time.Millisecond)
	}
	op, _ := f.runner.Get(f.t.Context(), opID)
	f.t.Fatalf("restore %s never landed a verdict (state=%s)", opID, op.State)
	return op
}

// TestRestoreDumpMidStreamViolationFailsDeterministically — naslo-mb1m 红测
// (服务级):同一确定性缺陷(「该恢复点 dump 与锚定清单不符」)在流中途
// 出现时,解析已给出 typed 结论,而我们自己 Close stdout 造成的 EPIPE
// 死亡(kill 类 waitErr)只是放弃抽取的产物——修前它被并入错误链命中
// errors.Is(ErrUncertain),把 FAILED 升级成 interrupted(结算类别取决于
// 流位置非确定,纪律 6)。修复后:终态 FAILED 且 message 携带 typed 解析
// 词,发布面零效果。
func TestRestoreDumpMidStreamViolationFailsDeterministically(t *testing.T) {
	mid, _ := dumpViolationArchives()
	f := newFixture(t)
	task := f.createTask("restore", `{}`, `{}`)
	point := f.seedRestorablePoint(task, task.UID+"@manual-r1")
	f.svc.engine = scriptedDumperEngine{Engine: f.engine, archive: mid, killOnAbandon: true}
	place := f.targetPlacement("target")

	preview, op, err := f.svc.SubmitRestore(f.t.Context(), "usr-gzhd-restore", point.UID, place, nil)
	if err != nil {
		t.Fatalf("SubmitRestore: %v", err)
	}
	done := waitRestoreVerdict(f, op.ID)
	if done.State != operation.StateFailed {
		t.Fatalf("mid-stream dump violation landed %s (%s); the parser's typed conclusion is deterministic evidence — the EPIPE death our own abort induced must not promote it to interrupted",
			done.State, done.ErrorMessage)
	}
	if !strings.Contains(done.ErrorMessage, "outside the anchored manifest") {
		t.Fatalf("failed message lost the typed parse word: %s", done.ErrorMessage)
	}
	if strings.Contains(done.ErrorMessage, "restore extraction outcome cannot be proven") {
		t.Fatalf("a deterministic violation must not carry the interrupted seal vocabulary: %s", done.ErrorMessage)
	}
	rows, err := PublishedItems(f.t.Context(), f.db, preview.PlanKey)
	if err != nil || len(rows) != 0 {
		t.Fatalf("a failed extraction must publish nothing: %v %v", rows, err)
	}
}

// TestRestoreDumpTailViolationFailsDeterministically — 现状钉住(naslo-mb1m
// 验收 2):同一违规发生在流尾(子进程已 exit 0,Wait nil)时一直就是
// FAILED;修复后两处流位置结算一致。
func TestRestoreDumpTailViolationFailsDeterministically(t *testing.T) {
	_, tail := dumpViolationArchives()
	f := newFixture(t)
	task := f.createTask("restore", `{}`, `{}`)
	point := f.seedRestorablePoint(task, task.UID+"@manual-r1")
	f.svc.engine = scriptedDumperEngine{Engine: f.engine, archive: tail, killOnAbandon: false}
	place := f.targetPlacement("target")

	_, op, err := f.svc.SubmitRestore(f.t.Context(), "usr-gzhd-restore", point.UID, place, nil)
	if err != nil {
		t.Fatalf("SubmitRestore: %v", err)
	}
	done := waitRestoreVerdict(f, op.ID)
	if done.State != operation.StateFailed {
		t.Fatalf("tail dump violation landed %s (%s), want failed (pinned behavior)", done.State, done.ErrorMessage)
	}
	if !strings.Contains(done.ErrorMessage, "outside the anchored manifest") {
		t.Fatalf("failed message lost the typed parse word: %s", done.ErrorMessage)
	}
}
