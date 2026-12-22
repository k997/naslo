//go:build linux

package files

// trash_purge_test.go — 清空 = 独立确认 Operation(naslo-d9x.6 裁决 4)。
//
// 验收「清空不删计划外对象」的钉测:确认时冻结决策集 digest;执行时重导
// 当前集合——确认后、执行前有新对象进回收站(或任何决定条目在确认后离开)
// → TRASH_DRIFT typed 拒绝,一个都不删。逐条删除前的 ACTIVE→RETIRING CAS
// 是与 restore 的串行点;中断的清空沿 purge_uid 续做已决定条目。

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"naslo/internal/domain/audit"
	"naslo/internal/errs"
	"naslo/internal/operation"
	"naslo/internal/sqlite"
)

// runHandler invokes the purge handler the way the runner would (same op id
// and params, straight against the queued row), returning the typed error
// without the runner's terminal translation — the drift refusal must be
// assertable verbatim.
func (f *trashFixture) runHandler(op operation.Operation) (*PurgeResult, error) {
	f.t.Helper()
	live, err := f.runner.Get(f.t.Context(), op.ID)
	if err != nil {
		f.t.Fatalf("runner get %s: %v", op.ID, err)
	}
	raw, err := f.svc.handlePurge(f.t.Context(), live)
	if err != nil {
		return nil, err
	}
	var res PurgeResult
	if err := json.Unmarshal(raw, &res); err != nil {
		f.t.Fatalf("purge result decode: %v", err)
	}
	return &res, nil
}

// waitOp polls one operation to a terminal state.
func (f *trashFixture) waitOp(id string) operation.Operation {
	f.t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		op, err := f.runner.Get(f.t.Context(), id)
		if err != nil {
			f.t.Fatalf("runner get %s: %v", id, err)
		}
		if op.State.Terminal() {
			return op
		}
		if time.Now().After(deadline) {
			f.t.Fatalf("operation %s did not settle: %s", id, op.State)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func (f *trashFixture) waitInterruptedOp(id string) operation.Operation {
	f.t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		op, err := f.runner.Get(f.t.Context(), id)
		if err != nil {
			f.t.Fatalf("runner get %s: %v", id, err)
		}
		if op.State == operation.StateInterrupted {
			return op
		}
		if op.State.Terminal() {
			f.t.Fatalf("operation %s settled terminal %s (%s), want interrupted", id, op.State, op.ErrorMessage)
		}
		if time.Now().After(deadline) {
			f.t.Fatalf("operation %s did not become interrupted: %s", id, op.State)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// slotObjectExists reports whether an entry's quarantined object is on disk.
func (f *trashFixture) slotObjectExists(rec TrashRecord) bool {
	_, err := os.Stat(filepath.Join(f.slotPath(rec.SlotName), trashSlotObject))
	return err == nil
}

// claimRoundProbe 是确认门「未执行」断言的确定性屏障(naslo-8fft1):被测
// 语义是「不确认永不派发」,时窗实现(sleep N ms 后仍 queued)在满载下
// 可整体错过 claim 轮次而假绿。屏障机制:向同一 runner 提交一发 NORMAL
// probe 操作并等它终态——probe 的终态证明至少一个完整 claim 轮次已发生
// (取件 → queued→running CAS → 终态落账);取件 SQL 按 created_at 严格
// 先老后新,probe(pending 行之后创建)能被取走,唯一的解释是更老的
// PENDING 行被 confirm_state 过滤器排除在可派发集之外。若确认门回归
// (PENDING 可派发),更老的行必然先被取走——屏障之后「行仍 queued/
// PENDING」即红。前提(pending.CreatedAt 严格早于 probe)显式断言:
// 定宽纳秒布局下字典序即时序,退化为同刻即按前置失败红,不静默弱化。
func (f *trashFixture) claimRoundProbe(pending operation.Operation) operation.Operation {
	f.t.Helper()
	const probeKind = "files.claim-probe"
	f.runner.Register(probeKind, operation.RecoveryRerun,
		func(context.Context, operation.Operation) (json.RawMessage, error) { return nil, nil })
	probe, err := f.runner.Submit(f.t.Context(), operation.New{
		Kind: probeKind, Target: "files/claim-probe/" + pending.ID, Subject: "claim-probe",
	})
	if err != nil {
		f.t.Fatalf("submit claim probe: %v", err)
	}
	if pending.CreatedAt >= probe.CreatedAt {
		f.t.Fatalf("pending op created_at %q not strictly before probe %q — claim-order precondition degenerated", pending.CreatedAt, probe.CreatedAt)
	}
	done := f.waitOp(probe.ID)
	if done.State != operation.StateSucceeded {
		f.t.Fatalf("claim probe = %s (%s), want succeeded (a completed claim round)", done.State, done.ErrorMessage)
	}
	return probe
}

// TestPurgeDriftRefusalDeletesNothing is the acceptance pin: 清空确认后、
// 执行前有新对象进回收站 → drift 拒,逐字 typed,计划内对象一个都不删。
func TestPurgeDriftRefusalDeletesNothing(t *testing.T) {
	f := newTrashFixture(t, Config{Roots: mapRootResolver{testRootID: t.TempDir()}}).withRunner()
	f.enable("folder-a")
	a := f.trash("folder-a", "work/a.bin", "planned-a")
	b := f.trash("folder-a", "work/b.bin", "planned-b")

	op, err := f.svc.SubmitPurge(f.t.Context(), "alice", "")
	if err != nil {
		t.Fatal(err)
	}
	if op.State != operation.StateQueued || op.Confirm != operation.ConfirmPending {
		t.Fatalf("purge op = %s/%s, want queued/PENDING (DANGEROUS parks until confirm)", op.State, op.Confirm)
	}

	// The unplanned entry enters the trash AFTER the confirmation froze the
	// decision set.
	c := f.trash("folder-a", "work/c.bin", "unplanned-c")

	if _, err := f.runHandler(op); !errs.Is(err, CodeTrashDrift) {
		t.Fatalf("purge err = %v, want TRASH_DRIFT (verbatim typed refusal)", err)
	}
	// The refusal left EVERY object in place: nothing decided, nothing deleted.
	for _, rec := range []TrashRecord{a, b, c} {
		if row := f.row(rec.UID); row.State != TrashActive {
			t.Fatalf("entry %s = %s after drift refusal, want ACTIVE", rec.UID, row.State)
		}
		if !f.slotObjectExists(rec) {
			t.Fatalf("object %s was deleted by a drifted purge", rec.UID)
		}
	}
}

// TestPurgeRunsOnlyAfterConfirm wires the DANGEROUS lifecycle end-to-end:
// queued (PENDING) is never dispatched; Confirm drives it to execution and
// the handler deletes exactly the frozen set.
func TestPurgeRunsOnlyAfterConfirm(t *testing.T) {
	f := newTrashFixture(t, Config{Roots: mapRootResolver{testRootID: t.TempDir()}}).withRunner()
	f.enable("folder-a")
	a := f.trash("folder-a", "work/a.txt", "bye-a")
	b := f.trash("folder-a", "work/b.txt", "bye-b")

	op, err := f.svc.SubmitPurge(f.t.Context(), "alice", "")
	if err != nil {
		t.Fatal(err)
	}
	// Unconfirmed: never dispatched — 以 claim 轮次证据作证(naslo-8fft1),
	// 不再是 50ms 时窗(满载下轮次晚于时窗曾让确认门回归假绿)。
	f.claimRoundProbe(op)
	queued, err := f.runner.Get(f.t.Context(), op.ID)
	if err != nil {
		t.Fatal(err)
	}
	if queued.State != operation.StateQueued || queued.Confirm != operation.ConfirmPending {
		t.Fatalf("unconfirmed purge = %s/%s after a completed claim round, want queued/PENDING (DANGEROUS parks until confirm)", queued.State, queued.Confirm)
	}
	if !f.slotObjectExists(a) {
		t.Fatal("an unconfirmed purge deleted quarantined content")
	}

	confirmed, err := f.svc.ConfirmPurge(f.t.Context(), "usr-purger", op.ID)
	if err != nil {
		t.Fatal(err)
	}
	if confirmed.Confirm != operation.ConfirmConfirmed {
		t.Fatalf("confirm state = %s, want CONFIRMED", confirmed.Confirm)
	}
	done := f.waitOp(op.ID)
	if done.State != operation.StateSucceeded {
		t.Fatalf("confirmed purge = %s (%s), want succeeded", done.State, done.ErrorMessage)
	}
	assertPurgeAuditPhases(t, f, op.ID, "usr-purger", 1, 1, 2)
	for _, rec := range []TrashRecord{a, b} {
		if row := f.row(rec.UID); row.State != TrashPurged {
			t.Fatalf("entry %s = %s, want PURGED", rec.UID, row.State)
		}
		if _, err := os.Stat(f.slotPath(rec.SlotName)); !os.IsNotExist(err) {
			t.Fatalf("slot of %s survived the purge: %v", rec.UID, err)
		}
	}
}

func TestPurgeConfirmationReplayDoesNotDuplicateAuthorizedAudit(t *testing.T) {
	f := newTrashFixture(t, Config{Roots: mapRootResolver{testRootID: t.TempDir()}})
	f.runner = operation.NewRunner(f.db, nil)
	if err := f.svc.RegisterKinds(f.runner); err != nil {
		t.Fatal(err)
	}
	f.enable("folder-a")
	entry := f.trash("folder-a", "work/frozen-entry-secret-path.txt", "entry-body")
	op, err := f.svc.SubmitPurge(f.t.Context(), "alice", "")
	if err != nil {
		t.Fatal(err)
	}
	first, err := f.svc.ConfirmPurge(f.t.Context(), "usr-purger", op.ID)
	if err != nil || first.Confirm != operation.ConfirmConfirmed {
		t.Fatalf("first confirm = %+v err=%v", first, err)
	}
	second, err := f.svc.ConfirmPurge(f.t.Context(), "usr-purger", op.ID)
	if err != nil || second.Confirm != operation.ConfirmConfirmed {
		t.Fatalf("replayed confirm = %+v err=%v", second, err)
	}
	assertPurgeAuditPhases(t, f, op.ID, "usr-purger", 1, 0, 0)
	row := f.row(entry.UID)
	if row.State != TrashActive || !f.slotObjectExists(entry) {
		t.Fatalf("confirmation without runner start changed trash: state=%s objectExists=%v", row.State, f.slotObjectExists(entry))
	}
}

func TestPurgeAuthorizationAuditFailureKeepsOperationPending(t *testing.T) {
	f := newTrashFixture(t, Config{Roots: mapRootResolver{testRootID: t.TempDir()}})
	f.runner = operation.NewRunner(f.db, nil)
	if err := f.svc.RegisterKinds(f.runner); err != nil {
		t.Fatal(err)
	}
	f.enable("folder-a")
	f.trash("folder-a", "work/confirmed-only-after-audit.txt", "entry-body")
	op, err := f.svc.SubmitPurge(f.t.Context(), "alice", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := f.db.Mutate(f.t.Context(), func(tx *sql.Tx) error {
		_, err := tx.ExecContext(f.t.Context(), `CREATE TRIGGER fail_trash_purge_authorized_audit BEFORE INSERT ON audit_events
			WHEN NEW.action = 'trash.purge' AND json_extract(NEW.details_json, '$.phase') = 'authorized'
			BEGIN SELECT RAISE(ABORT, 'injected authorization audit failure'); END`)
		return err
	}); err != nil {
		t.Fatalf("install authorization audit failure trigger: %v", err)
	}
	if _, err := f.svc.ConfirmPurge(f.t.Context(), "usr-purger", op.ID); err == nil {
		t.Fatal("confirmation must fail when its same-transaction authorization audit fails")
	}
	current, err := f.runner.Get(f.t.Context(), op.ID)
	if err != nil || current.Confirm != operation.ConfirmPending || current.State != operation.StateQueued {
		t.Fatalf("operation after failed authorization audit = %+v err=%v, want queued/PENDING", current, err)
	}
	assertPurgeAuditPhases(t, f, op.ID, "usr-purger", 0, 0, 0)
}

func TestPurgeCompletionAuditFailureKeepsObservedDeletionSucceeded(t *testing.T) {
	f := newTrashFixture(t, Config{Roots: mapRootResolver{testRootID: t.TempDir()}}).withRunner()
	f.enable("folder-a")
	entry := f.trash("folder-a", "work/a.txt", "purge-completion-audit-failure")
	op, err := f.svc.SubmitPurge(f.t.Context(), "alice", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := f.db.Mutate(f.t.Context(), func(tx *sql.Tx) error {
		_, err := tx.ExecContext(f.t.Context(), `CREATE TRIGGER fail_trash_purge_completed_audit BEFORE INSERT ON audit_events
			WHEN NEW.action = 'trash.purge' AND json_extract(NEW.details_json, '$.phase') = 'completed'
			BEGIN SELECT RAISE(ABORT, 'injected completion audit failure'); END`)
		return err
	}); err != nil {
		t.Fatalf("install completion audit failure trigger: %v", err)
	}
	if _, err := f.svc.ConfirmPurge(f.t.Context(), "usr-purger", op.ID); err != nil {
		t.Fatalf("confirm purge: %v", err)
	}
	done := f.waitOp(op.ID)
	if done.State != operation.StateSucceeded {
		t.Fatalf("purge state = %s (%s), want SUCCEEDED despite audit failure", done.State, done.ErrorMessage)
	}
	var result PurgeResult
	if err := json.Unmarshal(done.Result, &result); err != nil {
		t.Fatalf("decode operation result %s: %v", done.Result, err)
	}
	if result.Purged != 1 || result.AuditWarning != "audit_event_not_committed" {
		t.Fatalf("purge result = %+v, want actual deletion plus audit warning", result)
	}
	if row := f.row(entry.UID); row.State != TrashPurged || f.slotObjectExists(entry) {
		t.Fatalf("entry state=%s objectExists=%v, want PURGED and absent", row.State, f.slotObjectExists(entry))
	}
	assertPurgeAuditPhases(t, f, op.ID, "usr-purger", 1, 0, 0)
}

func assertPurgeAuditPhases(t *testing.T, f *trashFixture, operationID, confirmer string, authorized, completed, purgedCount int) {
	t.Helper()
	counts := map[string]int{}
	var authorizedActor, authorizedDetails, completedDetails string
	err := f.db.Read(context.Background(), func(q sqlite.Querier) error {
		rows, err := q.QueryContext(context.Background(),
			`SELECT json_extract(details_json, '$.phase'), actor_id, details_json FROM audit_events WHERE action = ? AND target = ?`,
			string(audit.ActionTrashPurge), operationID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var phase string
			var actor sql.NullString
			var raw string
			if err := rows.Scan(&phase, &actor, &raw); err != nil {
				return err
			}
			counts[phase]++
			if phase == "authorized" {
				authorizedActor, authorizedDetails = actor.String, raw
			}
			if phase == "completed" {
				completedDetails = raw
			}
		}
		return rows.Err()
	})
	if err != nil {
		t.Fatalf("read purge audit rows: %v", err)
	}
	if counts["authorized"] != authorized || counts["completed"] != completed {
		t.Fatalf("purge audit phases = %#v, want authorized=%d completed=%d", counts, authorized, completed)
	}
	if authorized == 1 {
		if authorizedActor != confirmer || !strings.Contains(authorizedDetails, `"confirmed_by":"`+confirmer+`"`) ||
			!strings.Contains(authorizedDetails, `"phase":"authorized"`) {
			t.Fatalf("authorized audit actor/details = %q %s", authorizedActor, authorizedDetails)
		}
		if strings.Contains(authorizedDetails, "frozen-entry-secret-path") {
			t.Fatalf("authorized audit leaked origin path in details: %s", authorizedDetails)
		}
	}
	if completed == 1 {
		if !strings.Contains(completedDetails, `"phase":"completed"`) ||
			!strings.Contains(completedDetails, `"confirmed_by":"`+confirmer+`"`) ||
			!strings.Contains(completedDetails, `"purged_count":"`+strconv.Itoa(purgedCount)+`"`) {
			t.Fatalf("completed audit details = %s", completedDetails)
		}
		if strings.Contains(completedDetails, "frozen-entry-secret-path") {
			t.Fatalf("completed audit leaked origin path in details: %s", completedDetails)
		}
	}
}

// TestPurgeDeletesExactlyTheFrozenSet: the decision set is the ACTIVE set at
// confirm; an unsettled PREPARED intent and an orphan slot are 计划外对象 —
// never decided, never deleted (验收第二条的第二臂).
func TestPurgeDeletesExactlyTheFrozenSet(t *testing.T) {
	f := newTrashFixture(t, Config{Roots: mapRootResolver{testRootID: t.TempDir()}}).withRunner()
	f.enable("folder-a")
	a := f.trash("folder-a", "work/a.txt", "planned-a")
	b := f.trash("folder-a", "work/b.txt", "planned-b")

	// An unsettled intent (never moved, kept unsettled) — outside the scope.
	f.writeRel("work/intent.txt", "unsettled-source")
	intentID := f.identity("work/intent.txt")
	intent, intentSlot := f.writeIntent("folder-a", "work/intent.txt", intentID)
	// An orphan slot with no ledger row — outside the scope.
	orphan := filepath.Join(f.slotPath("slot-orphan-purge"), trashSlotObject)
	if err := os.MkdirAll(orphan, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(orphan, "blob"), []byte("no-intent"), 0o600); err != nil {
		t.Fatal(err)
	}

	op, err := f.svc.SubmitPurge(f.t.Context(), "alice", "")
	if err != nil {
		t.Fatal(err)
	}
	res, err := f.runHandler(op)
	if err != nil {
		t.Fatalf("purge: %v", err)
	}
	if res.Purged != 2 || res.Total != 2 || len(res.Skipped) != 0 {
		t.Fatalf("purge result = %+v, want exactly the two planned entries", res)
	}
	for _, rec := range []TrashRecord{a, b} {
		if row := f.row(rec.UID); row.State != TrashPurged {
			t.Fatalf("entry %s = %s, want PURGED", rec.UID, row.State)
		}
		if _, err := os.Stat(f.slotPath(rec.SlotName)); !os.IsNotExist(err) {
			t.Fatalf("planned slot %s survived: %v", rec.SlotName, err)
		}
	}
	// The unplanned survive untouched.
	if row := f.row(intent.UID); row.State != TrashPrepared {
		t.Fatalf("unsettled intent = %s after purge, want PREPARED (未核清的隔离物只报告保留)", row.State)
	}
	if got := f.readRel("work/intent.txt"); got != "unsettled-source" {
		t.Fatalf("unsettled intent's source disturbed: %q", got)
	}
	if _, err := os.Stat(intentSlot); err != nil {
		t.Fatalf("unsettled slot disturbed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(orphan, "blob")); err != nil {
		t.Fatalf("orphan slot disturbed: %v", err)
	}
}

// TestPurgeResumeCompletesDecidedRetiringRows: an interrupted purge left a
// decided RETIRING row; the re-entered handler (RecoveryResume) continues
// THE SAME decision — the row is finished under the same purge uid.
func TestPurgeResumeCompletesDecidedRetiringRows(t *testing.T) {
	f := newTrashFixture(t, Config{Roots: mapRootResolver{testRootID: t.TempDir()}}).withRunner()
	f.enable("folder-a")
	a := f.trash("folder-a", "work/a.txt", "resume-a")
	b := f.trash("folder-a", "work/b.txt", "resume-b")

	op, err := f.svc.SubmitPurge(f.t.Context(), "alice", "")
	if err != nil {
		t.Fatal(err)
	}
	// Simulate the crash between the RETIRING decision and the deletion of
	// the first entry (the decision is durable, the deletion is not).
	won, err := f.svc.trash.TrashCAS(f.t.Context(), a.UID, []string{TrashActive}, TrashRetiring, op.ID, "", "")
	if err != nil || !won {
		t.Fatalf("decide CAS: won=%v err=%v", won, err)
	}

	res, err := f.runHandler(op)
	if err != nil {
		t.Fatalf("resumed purge: %v", err)
	}
	if res.Purged != 2 {
		t.Fatalf("resumed purge result = %+v, want both entries settled", res)
	}
	if row := f.row(a.UID); row.State != TrashPurged || row.PurgeUID != op.ID {
		t.Fatalf("decided row = %s/%s, want PURGED under op %s", row.State, row.PurgeUID, op.ID)
	}
	if row := f.row(b.UID); row.State != TrashPurged {
		t.Fatalf("undecided row = %s, want PURGED", row.State)
	}
	if f.slotObjectExists(b) {
		t.Fatal("the resumed purge left quarantined content behind")
	}
}

// TestPurgeRestoreWinsAgainstUndecidedOnly: a restore refuses the DECIDED
// (RETIRING) row — the ACTIVE→RETIRING CAS is the serial point.
func TestPurgeRestoreWinsAgainstUndecidedOnly(t *testing.T) {
	f := newTrashFixture(t, Config{Roots: mapRootResolver{testRootID: t.TempDir()}}).withRunner()
	f.enable("folder-a")
	rec := f.trash("folder-a", "work/x.txt", "serial-point")

	op, err := f.svc.SubmitPurge(f.t.Context(), "alice", "")
	if err != nil {
		t.Fatal(err)
	}
	won, err := f.svc.trash.TrashCAS(f.t.Context(), rec.UID, []string{TrashActive}, TrashRetiring, op.ID, "", "")
	if err != nil || !won {
		t.Fatalf("decide CAS: won=%v err=%v", won, err)
	}
	// Restore against the decided row: typed refusal.
	_, err = f.svc.RestoreTrash(f.t.Context(), "alice", rec.UID)
	if !errs.Is(err, CodeTrashNotActive) {
		t.Fatalf("restore vs RETIRING err = %v, want TRASH_NOT_ACTIVE", err)
	}
}

// TestPurgeSkipsForeignSlotObject: a slot holding SOMEONE's object is never
// deleted (计划外对象不删); the decided row stays RETIRING with a typed
// annotation and the skip is reported in the result.
func TestPurgeSkipsForeignSlotObject(t *testing.T) {
	f := newTrashFixture(t, Config{Roots: mapRootResolver{testRootID: t.TempDir()}}).withRunner()
	f.enable("folder-a")
	rec := f.trash("folder-a", "work/a.txt", "mine")

	// Someone swaps the quarantined object for a FOREIGN one — a different
	// inode (rewriting content in place would keep the pinned inode, which
	// the domain's identity granularity deliberately does not pin).
	if err := os.Remove(filepath.Join(f.slotPath(rec.SlotName), trashSlotObject)); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(f.slotPath(rec.SlotName), trashSlotObject), []byte("theirs"), 0o600); err != nil {
		t.Fatal(err)
	}

	op, err := f.svc.SubmitPurge(f.t.Context(), "alice", "")
	if err != nil {
		t.Fatal(err)
	}
	res, err := f.runHandler(op)
	if err != nil {
		t.Fatalf("purge: %v", err)
	}
	if res.Purged != 0 || len(res.Uncertain) != 1 || res.Uncertain[0].UID != rec.UID {
		t.Fatalf("purge result = %+v, want one skip for %s", res, rec.UID)
	}
	if res.Uncertain[0].Code != CodeCommitUncertain {
		t.Fatalf("uncertain code = %s, want %s", res.Uncertain[0].Code, CodeCommitUncertain)
	}
	row := f.row(rec.UID)
	if row.State != TrashRetiring {
		t.Fatalf("row state = %s, want RETIRING (decided, kept for human settlement)", row.State)
	}
	if got, err := os.ReadFile(filepath.Join(f.slotPath(rec.SlotName), trashSlotObject)); err != nil || string(got) != "theirs" {
		t.Fatalf("foreign object deleted by the purge: %q %v", got, err)
	}
}

func TestPurgeMultiEntryUnlinkInterruptsAndResumesSameOperation(t *testing.T) {
	f := newTrashFixture(t, Config{Roots: mapRootResolver{testRootID: t.TempDir()}}).withRunner()
	f.enable("folder-a")
	a := f.trash("folder-a", "work/a.txt", "first")
	b := f.trash("folder-a", "work/b.txt", "second")
	second := a
	if second.UID < b.UID {
		second = b
	}
	op, err := f.svc.SubmitPurge(f.t.Context(), "alice", "")
	if err != nil {
		t.Fatal(err)
	}
	failed := false
	f.svc.purgeTreeRemover = func(root *Root, rel string, budget *int) error {
		if !strings.Contains(rel, second.SlotName) || failed {
			return removeTreeAnchored(root, rel, budget)
		}
		failed = true
		if err := removeTreeAnchored(root, rel, budget); err != nil {
			return err
		}
		return errors.New("injected failure after planned entry unlink")
	}
	if _, err := f.svc.ConfirmPurge(f.t.Context(), "usr-purger", op.ID); err != nil {
		t.Fatalf("confirm purge: %v", err)
	}
	interrupted := f.waitInterruptedOp(op.ID)
	f.runner.Stop(context.WithoutCancel(f.t.Context()))
	if interrupted.ErrorMessage == "" {
		t.Fatal("interrupted purge has no durable explanation")
	}
	row := f.row(second.UID)
	if row.State != TrashRetiring || row.PurgeUID != op.ID || row.ErrorCode != CodeCommitUncertain {
		t.Fatalf("partial-delete ledger = %s/%s %s, want UNCERTAIN RETIRING under %s", row.State, row.PurgeUID, row.ErrorCode, op.ID)
	}
	entry := filepath.Join(f.slotPath(second.SlotName), trashSlotObject)
	if _, err := os.Lstat(entry); !os.IsNotExist(err) {
		t.Fatalf("second entry still exists after controlled unlink: %v", err)
	}
	first := a
	if first.UID == second.UID {
		first = b
	}
	if firstRow := f.row(first.UID); firstRow.State != TrashPurged || firstRow.PurgeUID != op.ID {
		t.Fatalf("earlier frozen entry = %s/%s, want PURGED under same operation", firstRow.State, firstRow.PurgeUID)
	}
	slotInfo, err := os.Stat(f.slotPath(second.SlotName))
	if err != nil || !identityOf(slotInfo).SameObject(FileIdentity{Dev: second.ObjectIdentity.Dev, Ino: second.SlotIno}) {
		t.Fatalf("empty retry slot identity = %v, %v; want pinned slot inode %d", slotInfo, err, second.SlotIno)
	}
	if string(interrupted.Params) != string(op.Params) {
		t.Fatal("interrupted operation changed its frozen decision set")
	}
	assertPurgeAuditPhases(t, f, op.ID, "usr-purger", 1, 0, 0)

	f.svc.purgeTreeRemover = nil
	if _, err := f.runner.Settle(f.t.Context(), op.ID, operation.StateQueued, nil, ""); err != nil {
		t.Fatalf("requeue interrupted purge: %v", err)
	}
	if err := f.runner.Start(f.t.Context()); err != nil {
		t.Fatalf("restart runner for purge resume: %v", err)
	}
	done := f.waitOp(op.ID)
	if done.State != operation.StateSucceeded {
		t.Fatalf("resumed purge = %s (%s), want succeeded", done.State, done.ErrorMessage)
	}
	row = f.row(second.UID)
	if row.State != TrashPurged || row.PurgeUID != op.ID {
		t.Fatalf("resumed ledger = %s/%s, want PURGED under same operation", row.State, row.PurgeUID)
	}
	if _, err := os.Lstat(entry); !os.IsNotExist(err) {
		t.Fatalf("resumed purge left entry: %v", err)
	}
	if string(done.Params) != string(op.Params) {
		t.Fatal("resumed operation changed its frozen decision set")
	}
	assertPurgeAuditPhases(t, f, op.ID, "usr-purger", 1, 1, 2)
}

func TestPurgeSlotRemovalUncertaintyResumesSameOperation(t *testing.T) {
	f := newTrashFixture(t, Config{Roots: mapRootResolver{testRootID: t.TempDir()}}).withRunner()
	f.enable("folder-a")
	rec := f.trash("folder-a", "work/a.txt", "slot-removal-uncertain")
	op, err := f.svc.SubmitPurge(f.t.Context(), "alice", "")
	if err != nil {
		t.Fatal(err)
	}
	f.svc.purgeSlotRemover = func(root *Root, slot string) error {
		if err := f.svc.removeSlotDirChecked(root, slot); err != nil {
			return err
		}
		return errors.New("injected slot directory durability error")
	}
	if _, err := f.svc.ConfirmPurge(f.t.Context(), "usr-purger", op.ID); err != nil {
		t.Fatalf("confirm purge: %v", err)
	}
	f.waitInterruptedOp(op.ID)
	f.runner.Stop(context.WithoutCancel(f.t.Context()))
	row := f.row(rec.UID)
	if row.State != TrashRetiring || row.PurgeUID != op.ID || row.ErrorCode != CodeCommitUncertain {
		t.Fatalf("slot-removal ledger = %s/%s %s, want uncertain RETIRING under same op", row.State, row.PurgeUID, row.ErrorCode)
	}
	assertPurgeAuditPhases(t, f, op.ID, "usr-purger", 1, 0, 0)
	f.svc.purgeSlotRemover = nil
	if _, err := f.runner.Settle(f.t.Context(), op.ID, operation.StateQueued, nil, ""); err != nil {
		t.Fatalf("requeue interrupted purge: %v", err)
	}
	if err := f.runner.Start(f.t.Context()); err != nil {
		t.Fatalf("restart runner for purge resume: %v", err)
	}
	if done := f.waitOp(op.ID); done.State != operation.StateSucceeded {
		t.Fatalf("resumed purge = %s (%s), want succeeded", done.State, done.ErrorMessage)
	}
	if row = f.row(rec.UID); row.State != TrashPurged || row.PurgeUID != op.ID {
		t.Fatalf("resumed slot ledger = %s/%s, want PURGED under same operation", row.State, row.PurgeUID)
	}
	assertPurgeAuditPhases(t, f, op.ID, "usr-purger", 1, 1, 1)
}

func TestPurgeTrashCASUncertaintyResumesFromObservedEmptySlot(t *testing.T) {
	f := newTrashFixture(t, Config{Roots: mapRootResolver{testRootID: t.TempDir()}}).withRunner()
	f.enable("folder-a")
	rec := f.trash("folder-a", "work/a.txt", "trash-cas-uncertain")
	op, err := f.svc.SubmitPurge(f.t.Context(), "alice", "")
	if err != nil {
		t.Fatal(err)
	}
	var injected bool
	f.svc.purgeTrashCAS = func(ctx context.Context, uid string, from []string, to, purgeUID, code, reason string) (bool, error) {
		if to == TrashPurged && !injected {
			injected = true
			return false, errors.New("injected purge settlement write error")
		}
		return f.svc.trash.TrashCAS(ctx, uid, from, to, purgeUID, code, reason)
	}
	if _, err := f.svc.ConfirmPurge(f.t.Context(), "usr-purger", op.ID); err != nil {
		t.Fatalf("confirm purge: %v", err)
	}
	f.waitInterruptedOp(op.ID)
	f.runner.Stop(context.WithoutCancel(f.t.Context()))
	row := f.row(rec.UID)
	if row.State != TrashRetiring || row.PurgeUID != op.ID || row.ErrorCode != CodeCommitUncertain {
		t.Fatalf("settlement ledger = %s/%s %s, want uncertain RETIRING under same op", row.State, row.PurgeUID, row.ErrorCode)
	}
	if f.slotObjectExists(rec) {
		t.Fatal("TrashCAS uncertainty test should have observed object removal before ledger failure")
	}
	assertPurgeAuditPhases(t, f, op.ID, "usr-purger", 1, 0, 0)
	f.svc.purgeTrashCAS = nil
	if _, err := f.runner.Settle(f.t.Context(), op.ID, operation.StateQueued, nil, ""); err != nil {
		t.Fatalf("requeue interrupted purge: %v", err)
	}
	if err := f.runner.Start(f.t.Context()); err != nil {
		t.Fatalf("restart runner for purge resume: %v", err)
	}
	if done := f.waitOp(op.ID); done.State != operation.StateSucceeded {
		t.Fatalf("resumed purge = %s (%s), want succeeded", done.State, done.ErrorMessage)
	}
	if row = f.row(rec.UID); row.State != TrashPurged || row.PurgeUID != op.ID {
		t.Fatalf("resumed settlement ledger = %s/%s, want PURGED under same operation", row.State, row.PurgeUID)
	}
	assertPurgeAuditPhases(t, f, op.ID, "usr-purger", 1, 1, 1)
}

// TestPurgeAuthorizationDeniedSkips: the current-authorization port refuses
// the delete — nothing is decided, entries stay ACTIVE with the refusal on
// record (执行按当前授权重验,OP-015). The submission runs through the clean
// companion; the handler under test carries the refusing authorizer.
func TestPurgeAuthorizationDeniedSkips(t *testing.T) {
	f := newTrashFixture(t, Config{Roots: mapRootResolver{testRootID: t.TempDir()}, Authorizer: refusingAuthorizer{}}).withRunner()
	f.enable("folder-a")

	f.writeRel("work/a.txt", "denied")
	rec, err := f.svcClean.SubmitTrash(f.t.Context(), TrashRequest{RootID: testRootID, Principal: "alice", FolderUID: "folder-a", Path: "work/a.txt"})
	if err != nil {
		t.Fatal(err)
	}

	op, err := f.svc.SubmitPurge(f.t.Context(), "alice", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.runHandler(op); err != nil {
		t.Fatalf("purge: %v", err)
	}
	row := f.row(rec.UID)
	if row.State != TrashActive || row.ErrorCode != CodePermissionDenied {
		t.Fatalf("denied entry = %s/%s, want ACTIVE + PERMISSION_DENIED", row.State, row.ErrorCode)
	}
	if !f.slotObjectExists(rec) {
		t.Fatal("an unauthorized purge deleted quarantined content")
	}
}

// TestPurgeEmptyTrashRefusedAtAcceptance: the D-13 零步骤守卫 for the purge
// kind — an empty trash never books a queued operation.
func TestPurgeEmptyTrashRefusedAtAcceptance(t *testing.T) {
	f := newTrashFixture(t, Config{Roots: mapRootResolver{testRootID: t.TempDir()}}).withRunner()
	f.enable("folder-a")
	if _, err := f.svc.SubmitPurge(f.t.Context(), "alice", ""); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("empty-trash purge err = %v, want SCHEMA_INVALID", err)
	}
}

// TestPurgeUnconfirmedArrivalDriftsTheScope: a second arm of the acceptance
// pin executed through the real runner — the arrival after confirm is still
// in the trash when the handler re-derives the scope, so the run refuses and
// the arrival survives (reported by nothing: nothing was deleted).
func TestPurgeUnconfirmedArrivalDriftsTheScope(t *testing.T) {
	f := newTrashFixture(t, Config{Roots: mapRootResolver{testRootID: t.TempDir()}}).withRunner()
	f.enable("folder-a")
	f.trash("folder-a", "work/a.txt", "frozen")

	op, err := f.svc.SubmitPurge(f.t.Context(), "alice", "")
	if err != nil {
		t.Fatal(err)
	}
	arrived := f.trash("folder-a", "work/late.txt", "arrived-mid-flight")

	if _, err := f.runHandler(op); !errs.Is(err, CodeTrashDrift) {
		t.Fatalf("purge after arrival err = %v, want TRASH_DRIFT", err)
	}
	if row := f.row(arrived.UID); row.State != TrashActive {
		t.Fatalf("mid-flight arrival = %s, want ACTIVE", row.State)
	}
	if !f.slotObjectExists(arrived) {
		t.Fatal("mid-flight arrival deleted")
	}
}

// TestPurgeRestoreEffectRaceSettlesRestored 钉 naslo-ii812 的效果竞交错:
// restore 在 purge 的 decide CAS 之前入口读到 ACTIVE 行(合法启动),完成
// 物理 move + slot 清扫后、其账本 CAS 之前,decide CAS 把行置 RETIRING——
// purgeDelete 观察到「槽对象缺席 + slot 空」。修复前该交错把行结算成
// PURGED、res.Purged 计数,冒充删除了一个在 origin 存活且已恢复的对象;
// 修复后 purgeDelete 探测 origin 的钉定身份(move 保 inode),结算
// RESTORED + skip,restore 随后的 CAS 失败臂读到 RESTORED 行(200 应答
// 诚实)。
func TestPurgeRestoreEffectRaceSettlesRestored(t *testing.T) {
	f := newTrashFixture(t, Config{Roots: mapRootResolver{testRootID: t.TempDir()}}).withRunner()
	f.enable("folder-a")
	rec := f.trash("folder-a", "work/x.txt", "effect-race")
	originPath := filepath.Join(f.root, "work/x.txt")
	slotGone := func() bool { return !f.slotObjectExists(rec) }

	op, err := f.svc.SubmitPurge(f.t.Context(), "alice", "")
	if err != nil {
		t.Fatal(err)
	}

	// 复刻 restore 的物理效果窗(RestoreTrash 的同款原语,行仍 ACTIVE):
	// 对象经 anchored move 回 origin、slot 目录清扫——账本腿尚未落。
	root, release, err := openStorageRoot(f.t.Context(), f.svc.cfg.Roots, rec.RootID)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := root.moveAnchoredFor(trashEntryRel(rec.SlotName, rec.ObjectName), rec.OriginRel, rec.UID+"-r", rec.ObjectIdentity); err != nil {
		release()
		t.Fatalf("replicate the restore move: %v", err)
	}
	if err := f.svc.removeSlotDirChecked(root, rec.SlotName); err != nil {
		release()
		t.Fatalf("replicate the restore slot cleanup: %v", err)
	}
	release()
	if !slotGone() {
		t.Fatal("setup: the slot object should be gone after the replicated restore move")
	}
	if _, err := os.Stat(originPath); err != nil {
		t.Fatalf("setup: the object should be back at its origin: %v", err)
	}

	// decide CAS 在 restore 账本腿之前落地(串行点只覆盖启动读)。
	won, err := f.svc.trash.TrashCAS(f.t.Context(), rec.UID, []string{TrashActive}, TrashRetiring, op.ID, "", "")
	if err != nil || !won {
		t.Fatalf("decide CAS: won=%v err=%v", won, err)
	}

	res, err := f.runHandler(op)
	if err != nil {
		t.Fatalf("purge: %v", err)
	}
	if res.Purged != 0 {
		t.Fatalf("purged = %d, want 0 (the object survives at its origin)", res.Purged)
	}
	if len(res.Skipped) != 1 || res.Skipped[0].UID != rec.UID {
		t.Fatalf("skips = %+v, want one skip for %s", res.Skipped, rec.UID)
	}
	if res.Skipped[0].Code != CodeTrashNotActive {
		t.Fatalf("skip code = %s, want %s", res.Skipped[0].Code, CodeTrashNotActive)
	}
	row := f.row(rec.UID)
	if row.State != TrashRestored {
		t.Fatalf("row state = %s, want RESTORED (the physical fact)", row.State)
	}
	if body, err := os.ReadFile(originPath); err != nil || string(body) != "effect-race" {
		t.Fatalf("origin object damaged: %q %v", body, err)
	}
	if !slotGone() {
		t.Fatal("the trash slot should stay empty after the settled restore")
	}
}

// TestPurgeRefusesRenameSwapBetweenProbeAndRemoval: the identity check at
// the probe (rootLstat + SameObject) and the tree removal are separate
// observations; a stand-in swapped in BETWEEN them must be refused by the
// removal's own identity leg (naslo-1rv0n) — the stand-in tree survives,
// the row stays RETIRING, and nothing is reported PURGED. The swap rides
// the purgeTreeRemover seam: it lands after the probe passed but before
// the production attested removal runs.
func TestPurgeRefusesRenameSwapBetweenProbeAndRemoval(t *testing.T) {
	f := newTrashFixture(t, Config{Roots: mapRootResolver{testRootID: t.TempDir()}}).withRunner()
	f.enable("folder-a")
	rec := f.trash("folder-a", "work/a.txt", "mine")

	// The swap lands in the pre-remove seam: production's own removal (its
	// identity leg included) runs after it — no seam replaces the effect.
	f.svc.purgePreRemove = func() {
		if err := os.Remove(filepath.Join(f.slotPath(rec.SlotName), trashSlotObject)); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(f.slotPath(rec.SlotName), trashSlotObject), []byte("stand-in"), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	op, err := f.svc.SubmitPurge(f.t.Context(), "alice", "")
	if err != nil {
		t.Fatal(err)
	}
	res, err := f.runHandler(op)
	if err != nil {
		t.Fatalf("purge: %v", err)
	}
	if res.Purged != 0 || len(res.Uncertain) != 1 || res.Uncertain[0].UID != rec.UID {
		t.Fatalf("purge result = %+v, want one uncertain skip for %s", res, rec.UID)
	}
	row := f.row(rec.UID)
	if row.State != TrashRetiring {
		t.Fatalf("row state = %s, want RETIRING (stand-in kept for human settlement)", row.State)
	}
	got, err := os.ReadFile(filepath.Join(f.slotPath(rec.SlotName), trashSlotObject))
	if err != nil || string(got) != "stand-in" {
		t.Fatalf("the swapped-in stand-in was deleted by the purge: %q %v", got, err)
	}
}
