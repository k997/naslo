package protection

// verify_test.go — 验证两级钉测(naslo-lrj.3):
//
//   - 不继承(级):CONTENT_METADATA PASSED 的证据永远答不了
//     RESTORE_DRILL 的查询,drill 照真跑(引擎抽取日志证明);
//   - 不继承(点):证据按 point_uid 精确落账,另一点查询为空;
//   - drill 读回失配 = 具体内容证据 → integrity DAMAGED;drill PASSED
//     = 可恢复性证明 → DAMAGED 愈合;机制失败(引擎错/不确定结局)
//     不落证据、不动 integrity(机制失败不升级)。

import (
	"errors"
	"testing"

	"naslo/internal/errs"
	"naslo/internal/operation"
)

// mustVerify admits and completes one verification, returning the row.
func mustVerify(f *fixture, pointUID, level string) operation.Operation {
	f.t.Helper()
	op, err := f.svc.SubmitVerify(f.t.Context(), "usr-gzhd-restore", pointUID, level)
	if err != nil {
		f.t.Fatalf("SubmitVerify %s: %v", level, err)
	}
	return f.waitTerminal(op.ID)
}

func requireIntegrity(f *fixture, point RecoveryPoint, want string) {
	f.t.Helper()
	row, found, err := PointByUID(f.t.Context(), f.db, point.UID)
	if err != nil || !found {
		f.t.Fatalf("point re-read: found=%v err=%v", found, err)
	}
	if row.Integrity != want {
		f.t.Fatalf("integrity = %s, want %s", row.Integrity, want)
	}
}

// TestVerifyTwoLevelsNotInherited: the metadata level's PASSED is never
// the drill level's evidence — the query face answers per exact level and
// the drill actually runs its own extraction.
func TestVerifyTwoLevelsNotInherited(t *testing.T) {
	f := newFixture(t)
	task := f.createTask("verify", `{}`, `{}`)
	point := f.seedRestorablePoint(task, task.UID+"@manual-v1")

	done := mustVerify(f, point.UID, VerifyLevelContentMetadata)
	if done.State != operation.StateSucceeded {
		t.Fatalf("CONTENT_METADATA landed %s (%s)", done.State, done.ErrorMessage)
	}
	if ev, found, err := LatestVerifyEvidence(f.t.Context(), f.db, point.UID, VerifyLevelContentMetadata); err != nil || !found || ev.Outcome != VerifyOutcomePassed {
		t.Fatalf("metadata evidence: found=%v outcome=%s err=%v", found, ev.Outcome, err)
	}
	// 级不继承, query face: the drill query does not read the metadata row.
	if _, found, err := LatestVerifyEvidence(f.t.Context(), f.db, point.UID, VerifyLevelRestoreDrill); err != nil || found {
		t.Fatalf("RESTORE_DRILL query answered from CONTENT_METADATA evidence: found=%v err=%v", found, err)
	}
	// 级不继承, execution face: the drill is not short-circuited — it
	// really walks the restore seam.
	if calls := f.engine.drillCalls(); len(calls) != 0 {
		t.Fatalf("drill ran without a drill submission: %v", calls)
	}
	done = mustVerify(f, point.UID, VerifyLevelRestoreDrill)
	if done.State != operation.StateSucceeded {
		t.Fatalf("RESTORE_DRILL landed %s (%s)", done.State, done.ErrorMessage)
	}
	if calls := f.engine.drillCalls(); len(calls) != 1 {
		t.Fatalf("drill extraction calls = %d, want exactly 1", len(calls))
	}
	if ev, found, err := LatestVerifyEvidence(f.t.Context(), f.db, point.UID, VerifyLevelRestoreDrill); err != nil || !found || ev.Outcome != VerifyOutcomePassed {
		t.Fatalf("drill evidence: found=%v outcome=%s err=%v", found, ev.Outcome, err)
	}
	requireIntegrity(f, point, PointIntegrityHealthy)
}

// TestVerifyEvidenceDoesNotCrossPoints: one point's PASSED is its own.
func TestVerifyEvidenceDoesNotCrossPoints(t *testing.T) {
	f := newFixture(t)
	task := f.createTask("verify", `{}`, `{}`)
	p1 := f.seedRestorablePoint(task, task.UID+"@manual-v1")
	p2 := f.seedRestorablePoint(task, task.UID+"@manual-v2")

	if done := mustVerify(f, p1.UID, VerifyLevelContentMetadata); done.State != operation.StateSucceeded {
		t.Fatalf("verify p1 landed %s", done.State)
	}
	if _, found, err := LatestVerifyEvidence(f.t.Context(), f.db, p2.UID, VerifyLevelContentMetadata); err != nil || found {
		t.Fatalf("p2 answered from p1's evidence: found=%v err=%v", found, err)
	}
}

// TestVerifyDrillMismatchIsConcreteEvidence: a staged read-back mismatch
// (missing item) is concrete content evidence — FAILED evidence row and
// the integrity axis moves to DAMAGED (NX-0476 producer face).
func TestVerifyDrillMismatchIsConcreteEvidence(t *testing.T) {
	f := newFixture(t)
	task := f.createTask("verify", `{}`, `{}`)
	point := f.seedRestorablePoint(task, task.UID+"@manual-v1")
	f.engine.mu.Lock()
	f.engine.dropStaged = map[string]bool{"sub/b.txt": true}
	f.engine.mu.Unlock()

	done := mustVerify(f, point.UID, VerifyLevelRestoreDrill)
	if done.State != operation.StateSucceeded {
		// The drill COMPLETED and concluded FAILED — the operation carries
		// the conclusion, it is not a mechanism crash.
		t.Fatalf("drill with mismatch landed %s (%s)", done.State, done.ErrorMessage)
	}
	ev, found, err := LatestVerifyEvidence(f.t.Context(), f.db, point.UID, VerifyLevelRestoreDrill)
	if err != nil || !found || ev.Outcome != VerifyOutcomeFailed {
		t.Fatalf("drill failure evidence: found=%v outcome=%s err=%v", found, ev.Outcome, err)
	}
	requireIntegrity(f, point, PointIntegrityDamaged)
}

// TestVerifyDrillPassHealsDamaged: the verify flow owns the disposition of
// damaged points — a passed drill is a recoverability proof and heals the
// axis; a damaged point is admissible to verify ON PURPOSE.
func TestVerifyDrillPassHealsDamaged(t *testing.T) {
	f := newFixture(t)
	task := f.createTask("verify", `{}`, `{}`)
	point := f.seedRestorablePoint(task, task.UID+"@manual-v1")
	if _, err := MarkIntegrity(f.t.Context(), f.db, task.UID, point.SnapshotID, PointIntegrityDamaged); err != nil {
		t.Fatal(err)
	}
	// DAMAGED restores are refused (restoreEligible) — the disposition is
	// the verify flow's.
	if _, _, _, err := f.svc.BuildRestorePlan(f.t.Context(), point.UID, f.placement("target"), nil); !errs.Is(err, errs.CodeDependencyBlocked) {
		t.Fatalf("restore of a DAMAGED point = %v, want DEPENDENCY_BLOCKED", err)
	}
	done := mustVerify(f, point.UID, VerifyLevelRestoreDrill)
	if done.State != operation.StateSucceeded {
		t.Fatalf("drill on a damaged point landed %s (%s)", done.State, done.ErrorMessage)
	}
	requireIntegrity(f, point, PointIntegrityHealthy)
}

// TestVerifyMechanismFailureDoesNotUpgrade: an engine that cannot serve
// the read-back is a mechanism failure — the operation fails, NO evidence
// row lands, the integrity axis stays untouched (机制失败不升级).
func TestVerifyMechanismFailureDoesNotUpgrade(t *testing.T) {
	f := newFixture(t)
	task := f.createTask("verify", `{}`, `{}`)
	point := f.seedRestorablePoint(task, task.UID+"@manual-v1")

	f.engine.mu.Lock()
	f.engine.verifyErr = errors.New("fake: engine spawn failed")
	f.engine.mu.Unlock()
	done := mustVerify(f, point.UID, VerifyLevelContentMetadata)
	if done.State != operation.StateFailed {
		t.Fatalf("mechanism failure landed %s, want failed", done.State)
	}
	if _, found, err := LatestVerifyEvidence(f.t.Context(), f.db, point.UID, VerifyLevelContentMetadata); err != nil || found {
		t.Fatalf("evidence row landed for a mechanism failure: found=%v err=%v", found, err)
	}
	requireIntegrity(f, point, PointIntegrityHealthy)

	// Same discipline on the drill face; an UNPROVABLE extraction seals
	// interrupted (三态:结果不明保留占用), still without evidence.
	f.engine.mu.Lock()
	f.engine.verifyErr = nil
	f.engine.extractErr = errors.Join(ErrUncertain, errors.New("fake: killed mid-extraction"))
	f.engine.mu.Unlock()
	op, err := f.svc.SubmitVerify(f.t.Context(), "usr-gzhd-restore", point.UID, VerifyLevelRestoreDrill)
	if err != nil {
		t.Fatal(err)
	}
	f.waitInterrupted(op.ID)
	if _, found, err := LatestVerifyEvidence(f.t.Context(), f.db, point.UID, VerifyLevelRestoreDrill); err != nil || found {
		t.Fatalf("drill evidence row landed for an unprovable extraction: found=%v err=%v", found, err)
	}
	requireIntegrity(f, point, PointIntegrityHealthy)
}

// TestVerifySubmitGates: level vocabulary and point existence; progress of
// the admission gates.
func TestVerifySubmitGates(t *testing.T) {
	f := newFixture(t)
	task := f.createTask("verify", `{}`, `{}`)
	point := f.seedRestorablePoint(task, task.UID+"@manual-v1")

	if _, err := f.svc.SubmitVerify(f.t.Context(), "usr-gzhd-restore", point.UID, "FULL_SCAN"); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("unknown level = %v, want SCHEMA_INVALID", err)
	}
	if _, err := f.svc.SubmitVerify(f.t.Context(), "usr-gzhd-restore", "bpt-000000000000000000000000", VerifyLevelContentMetadata); !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("unknown point = %v, want NOT_FOUND", err)
	}
}
