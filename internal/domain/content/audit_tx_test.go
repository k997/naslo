package content

import (
	"context"
	"database/sql"
	"encoding/json"
	"testing"

	"naslo/internal/domain/audit"
	"naslo/internal/sqlite"
)

func readContentAudit(t *testing.T, db *sqlite.DB, action, target string) (source, actor, result, raw string, count int) {
	t.Helper()
	err := db.Read(context.Background(), func(q sqlite.Querier) error {
		if err := q.QueryRowContext(context.Background(),
			`SELECT count(*) FROM audit_events WHERE action = ? AND target = ?`, action, target).Scan(&count); err != nil {
			return err
		}
		if count == 0 {
			return nil
		}
		var actorID sql.NullString
		if err := q.QueryRowContext(context.Background(),
			`SELECT source, actor_id, result, details_json FROM audit_events WHERE action = ? AND target = ? ORDER BY at DESC LIMIT 1`,
			action, target).Scan(&source, &actorID, &result, &raw); err != nil {
			return err
		}
		actor = actorID.String
		return nil
	})
	if err != nil {
		t.Fatalf("read content audit %s/%s: %v", action, target, err)
	}
	return source, actor, result, raw, count
}

// txAuditEmitter is the test injection of the audit emission seam
// (naslo-9v42): production behavior (vocabulary validation, same-tx insert)
// is byte-identical to the pre-seam path because it IS audit.AppendTx — the
// same function the assembly's domainAuditEmitter delegates to.
type txAuditEmitter struct{}

func (txAuditEmitter) AppendSearchAuditTx(ctx context.Context, tx *sql.Tx, ev SearchAuditEvent) error {
	return audit.AppendTx(ctx, tx, audit.Event{
		Source: audit.Source(ev.Source), ActorID: ev.ActorID, Action: audit.Action(ev.Action),
		Target: ev.Target, Result: audit.Result(ev.Result), Details: ev.Details,
	})
}

// TestSearchAuditVocabularyMatchesAuditDomain pins the content domain's
// audit literals verbatim to the audit domain's vocabulary (archtest rule
// (a): 域不 import audit,词汇漂移测试即红;apps/notify 范式).
func TestSearchAuditVocabularyMatchesAuditDomain(t *testing.T) {
	for _, tc := range []struct {
		literal string
		want    string
		name    string
	}{
		{auditActionSearchPolicySet, string(audit.ActionSearchPolicySet), "search.policy.set action"},
		{auditActionSearchReindex, string(audit.ActionSearchReindex), "search.reindex action"},
		{auditSourceAPI, string(audit.SourceAPI), "API source"},
		{auditSourceUnknown, string(audit.SourceUnknown), "UNKNOWN source"},
		{auditResultOK, string(audit.ResultOK), "OK result"},
		{auditResultFailed, string(audit.ResultFailed), "FAILED result"},
	} {
		if tc.literal != tc.want {
			t.Fatalf("%s literal = %q, audit domain has %q", tc.name, tc.literal, tc.want)
		}
	}
}

func TestSearchPolicyAuditActorAndSameTransactionRollback(t *testing.T) {
	svc, _, folderUID, _ := newFixture(t, Config{})
	db := svc.db.(*sqlite.DB)
	ctx := context.Background()
	if err := svc.EnableIndex(ctx, folderUID, "sp-1", "docs", "usr-search-admin"); err != nil {
		t.Fatal(err)
	}
	source, actor, result, raw, count := readContentAudit(t, db, string(audit.ActionSearchPolicySet), folderUID)
	if count != 1 || source != string(audit.SourceAPI) || actor != "usr-search-admin" || result != string(audit.ResultOK) {
		t.Fatalf("policy audit = count %d source %q actor %q result %q", count, source, actor, result)
	}
	var details map[string]string
	if err := json.Unmarshal([]byte(raw), &details); err != nil {
		t.Fatalf("decode policy details: %v", err)
	}
	if details["enabled_before"] != "false" || details["enabled_after"] != "true" {
		t.Fatalf("enable details = %#v", details)
	}

	if err := db.Mutate(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `CREATE TRIGGER fail_search_policy_audit BEFORE INSERT ON audit_events
			WHEN NEW.action = 'search.policy.set' BEGIN SELECT RAISE(ABORT, 'injected'); END`)
		return err
	}); err != nil {
		t.Fatalf("install audit failure trigger: %v", err)
	}
	if err := svc.DisableIndex(ctx, folderUID, "usr-search-admin"); err == nil {
		t.Fatal("disable must fail when its same-transaction audit insert fails")
	}
	policy, err := svc.policy(ctx, folderUID)
	if err != nil || !policy.found || !policy.enabled {
		t.Fatalf("policy after audit failure = %+v err=%v, want enabled row rolled back", policy, err)
	}
	_, _, _, _, count = readContentAudit(t, db, string(audit.ActionSearchPolicySet), folderUID)
	if count != 1 {
		t.Fatalf("policy audit count after rollback = %d, want only original event", count)
	}
}

func TestSearchReindexAuditUsesOneStableFolderScopeEvent(t *testing.T) {
	rootA, rootB := t.TempDir(), t.TempDir()
	db := openControlDB(t)
	svc, err := NewService(db, mapRoots{"folder-a": rootA, "folder-b": rootB}, &funcAuthorizer{deny: map[string]bool{}}, txAuditEmitter{}, Config{})
	if err != nil {
		t.Fatal(err)
	}
	for _, folder := range []string{"folder-b", "folder-a"} {
		if err := svc.EnableIndex(context.Background(), folder, "sp-1", ""); err != nil {
			t.Fatal(err)
		}
	}
	writeFile(t, rootA, "secret-name.txt", "searchable body")
	writeFile(t, rootB, "other.txt", "another searchable body")

	report, err := svc.Reindex(context.Background(), "", "usr-search-admin")
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Folders) != 2 || report.AuditWarning != "" {
		t.Fatalf("reindex report = %+v", report)
	}
	source, actor, result, raw, count := readContentAudit(t, db, string(audit.ActionSearchReindex), "search:enabled_folders")
	if count != 1 || source != string(audit.SourceAPI) || actor != "usr-search-admin" || result != string(audit.ResultOK) {
		t.Fatalf("reindex audit = count %d source %q actor %q result %q", count, source, actor, result)
	}
	var details map[string]string
	if err := json.Unmarshal([]byte(raw), &details); err != nil {
		t.Fatalf("decode reindex details: %v", err)
	}
	wantDigest, err := contentReindexScopeDigest([]string{"folder-a", "folder-b"})
	if err != nil {
		t.Fatal(err)
	}
	if details["scope_digest"] != wantDigest || details["folder_count"] != "2" || details["phase"] != "completed" {
		t.Fatalf("reindex details = %#v", details)
	}
	_, _, _, _, fileEvents := readContentAudit(t, db, string(audit.ActionSearchReindex), "secret-name.txt")
	if fileEvents != 0 {
		t.Fatalf("per-file reindex audit rows = %d, want 0", fileEvents)
	}
}

func TestSearchReindexAuditFailureIsReportedWithoutFailingObservedIndex(t *testing.T) {
	svc, _, folderUID, root := newFixture(t, Config{})
	db := svc.db.(*sqlite.DB)
	if err := svc.EnableIndex(context.Background(), folderUID, "sp-1", ""); err != nil {
		t.Fatal(err)
	}
	writeFile(t, root, "a.txt", "indexed despite audit failure")
	if err := db.Mutate(context.Background(), func(tx *sql.Tx) error {
		_, err := tx.ExecContext(context.Background(), `CREATE TRIGGER fail_search_reindex_audit BEFORE INSERT ON audit_events
			WHEN NEW.action = 'search.reindex' BEGIN SELECT RAISE(ABORT, 'injected'); END`)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	report, err := svc.Reindex(context.Background(), folderUID, "usr-search-admin")
	if err != nil || report.AuditWarning != "audit_event_not_committed" || len(report.Folders) != 1 || report.Folders[0].Indexed != 1 {
		t.Fatalf("reindex after audit failure = %+v err=%v; index work must remain truthfully reported", report, err)
	}
}
