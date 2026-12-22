//go:build linux

package files

import (
	"context"
	"database/sql"
	"encoding/json"
	"testing"

	"naslo/internal/domain/audit"
	"naslo/internal/sqlite"
)

// txAuditEmitter is the test injection of the audit emission seam
// (naslo-9v42): production behavior (vocabulary validation, same-tx insert)
// is byte-identical to the pre-seam path because it IS audit.AppendTx — the
// same function the assembly's domainAuditEmitter delegates to.
type txAuditEmitter struct{}

func (txAuditEmitter) AppendTrashAuditTx(ctx context.Context, tx *sql.Tx, ev TrashAuditEvent) error {
	return audit.AppendTx(ctx, tx, audit.Event{
		Source: audit.Source(ev.Source), ActorID: ev.ActorID, Action: audit.Action(ev.Action),
		Target: ev.Target, Result: audit.Result(ev.Result), Details: ev.Details,
	})
}

// TestTrashAuditVocabularyMatchesAuditDomain pins the files domain's audit
// literals verbatim to the audit domain's vocabulary (archtest rule (a):
// 域不 import audit,词汇漂移测试即红;apps/notify 范式).
func TestTrashAuditVocabularyMatchesAuditDomain(t *testing.T) {
	for _, tc := range []struct {
		literal string
		want    string
		name    string
	}{
		{auditActionTrashPolicySet, string(audit.ActionTrashPolicySet), "trash.policy.set action"},
		{auditActionTrashPurge, string(audit.ActionTrashPurge), "trash.purge action"},
		{auditSourceAPI, string(audit.SourceAPI), "API source"},
		{auditSourceScheduler, string(audit.SourceScheduler), "SCHEDULER source"},
		{auditSourceUnknown, string(audit.SourceUnknown), "UNKNOWN source"},
		{auditResultOK, string(audit.ResultOK), "OK result"},
		{auditResultFailed, string(audit.ResultFailed), "FAILED result"},
		{auditResultUncertain, string(audit.ResultUncertain), "UNCERTAIN result"},
	} {
		if tc.literal != tc.want {
			t.Fatalf("%s literal = %q, audit domain has %q", tc.name, tc.literal, tc.want)
		}
	}
}

func TestTrashPolicyAuditActorDetailsAndSameTransactionRollback(t *testing.T) {
	f := newTrashFixture(t, Config{})
	ctx := f.t.Context()
	if err := f.svc.EnableTrash(ctx, "folder-a", testRootID, "docs", "usr-trash-admin"); err != nil {
		t.Fatal(err)
	}
	var source, actor, result, raw string
	if err := f.db.Read(ctx, func(q sqlite.Querier) error {
		var actorID sql.NullString
		if err := q.QueryRowContext(ctx, `SELECT source, actor_id, result, details_json FROM audit_events
			WHERE action = ? AND target = ?`, string(audit.ActionTrashPolicySet), "folder-a").Scan(&source, &actorID, &result, &raw); err != nil {
			return err
		}
		actor = actorID.String
		return nil
	}); err != nil {
		t.Fatalf("read enable audit: %v", err)
	}
	var details map[string]string
	if err := json.Unmarshal([]byte(raw), &details); err != nil {
		t.Fatal(err)
	}
	if source != string(audit.SourceAPI) || actor != "usr-trash-admin" || result != string(audit.ResultOK) ||
		details["enabled_before"] != "false" || details["enabled_after"] != "true" {
		t.Fatalf("enable audit = source %q actor %q result %q details %#v", source, actor, result, details)
	}
	entry := f.trash("folder-a", "docs/kept.txt", "preserved-entry")

	if err := f.db.Mutate(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `CREATE TRIGGER fail_trash_policy_audit BEFORE INSERT ON audit_events
			WHEN NEW.action = 'trash.policy.set' BEGIN SELECT RAISE(ABORT, 'injected'); END`)
		return err
	}); err != nil {
		t.Fatalf("install audit failure trigger: %v", err)
	}
	if err := f.svc.DisableTrash(ctx, "folder-a", "usr-trash-admin"); err == nil {
		t.Fatal("disable must fail when its same-transaction audit insert fails")
	}
	_, _, enabled, found, err := f.svc.trash.TrashPolicy(ctx, "folder-a")
	if err != nil || !found || !enabled {
		t.Fatalf("trash policy after audit failure = enabled %v found %v err=%v, want rollback to enabled", enabled, found, err)
	}
	if row := f.row(entry.UID); row.State != TrashActive || !f.slotObjectExists(entry) {
		t.Fatalf("policy audit rollback disturbed entry: state=%s objectExists=%v", row.State, f.slotObjectExists(entry))
	}

	if err := f.db.Mutate(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `DROP TRIGGER fail_trash_policy_audit`)
		return err
	}); err != nil {
		t.Fatalf("drop audit failure trigger: %v", err)
	}
	if err := f.svc.DisableTrash(ctx, "folder-a", "usr-trash-admin"); err != nil {
		t.Fatal(err)
	}
	if err := f.db.Read(ctx, func(q sqlite.Querier) error {
		return q.QueryRowContext(ctx, `SELECT source, actor_id, result, details_json FROM audit_events
			WHERE action = ? AND target = ? ORDER BY at DESC LIMIT 1`, string(audit.ActionTrashPolicySet), "folder-a").Scan(&source, &actor, &result, &raw)
	}); err != nil {
		t.Fatalf("read disable audit: %v", err)
	}
	if err := json.Unmarshal([]byte(raw), &details); err != nil {
		t.Fatal(err)
	}
	if actor != "usr-trash-admin" || details["enabled_before"] != "true" || details["enabled_after"] != "false" || details["entries_preserved"] != "true" {
		t.Fatalf("disable audit = actor %q details %#v", actor, details)
	}
	if row := f.row(entry.UID); row.State != TrashActive || !f.slotObjectExists(entry) {
		t.Fatalf("disabling trash removed existing entry: state=%s objectExists=%v", row.State, f.slotObjectExists(entry))
	}
}
