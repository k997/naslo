package sync

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"naslo/internal/domain/audit"
	"naslo/internal/errs"
	"naslo/internal/jsonx"
	"naslo/internal/operation"
	"naslo/internal/sqlite"
	"naslo/internal/sqlite/opdb"
)

func TestSyncAuditActionsPinnedToAuditVocabulary(t *testing.T) {
	pairs := map[string]audit.Action{
		auditActionSyncEndpointRegister: audit.ActionSyncEndpointRegister,
		auditActionSyncEndpointRemove:   audit.ActionSyncEndpointRemove,
		auditActionSyncJobCreate:        audit.ActionSyncJobCreate,
		auditActionSyncConflictResolve:  audit.ActionSyncConflictResolve,
		auditActionSyncDeletionAuth:     audit.ActionSyncDeletionAuthorize,
		auditActionSyncBaselineConfirm:  audit.ActionSyncBaselineConfirm,
		auditActionSyncJobPause:         audit.ActionSyncJobPause,
		auditActionSyncJobResume:        audit.ActionSyncJobResume,
	}
	for local, canonical := range pairs {
		if local != string(canonical) {
			t.Errorf("sync audit action %q drifted from audit vocabulary %q", local, canonical)
		}
	}
}

// TestSyncAuditDetailKeysMatchAuditDomain 把本域私有 per-action details 白
// 名单(与公共键副本)钉到 audit 域导出的单一事实源:逐 action 键集全等,
// 任一侧单方面扩键/缩键即红(naslo-5s1l)。
func TestSyncAuditDetailKeysMatchAuditDomain(t *testing.T) {
	for action, keys := range syncAuditDetails {
		want, scoped := audit.ManagementDetailKeys(audit.Action(action))
		if !scoped {
			t.Fatalf("sync audits %q, but the audit domain has no §12 entry for it", action)
		}
		for key := range keys {
			if _, ok := want[key]; !ok {
				t.Errorf("sync action %s allows key %q outside the audit domain §12 allowlist", action, key)
			}
		}
		for key := range want {
			if !keys[key] {
				t.Errorf("sync action %s is missing §12 allowlist key %q pinned by the audit domain", action, key)
			}
		}
	}
	public := audit.PublicManagementDetailKeys()
	for key := range syncAuditPublicDetails {
		if _, ok := public[key]; !ok {
			t.Errorf("sync public detail key %q is outside the audit domain public set", key)
		}
	}
	for key := range public {
		if !syncAuditPublicDetails[key] {
			t.Errorf("sync public detail key set is missing audit domain public key %q", key)
		}
	}
}

func readSyncAudit(t *testing.T, f *engineFixture, action, target string) (source, actor, result, details string) {
	t.Helper()
	err := f.db.Read(context.Background(), func(q sqlite.Querier) error {
		var actorValue sql.NullString
		err := q.QueryRowContext(context.Background(),
			`SELECT source, actor_id, result, details_json FROM audit_events WHERE action = ? AND target = ?`,
			action, target).Scan(&source, &actorValue, &result, &details)
		actor = actorValue.String
		return err
	})
	if err != nil {
		t.Fatalf("read sync audit %s/%s: %v", action, target, err)
	}
	return source, actor, result, details
}

// readSyncAuditByPhase reads the single event of (action, target, phase).
// The conflict-resolution operation writes exactly one event per phase.
func readSyncAuditByPhase(t *testing.T, f *engineFixture, action, target, phase string) (source, actor, result, details string) {
	t.Helper()
	err := f.db.Read(context.Background(), func(q sqlite.Querier) error {
		var actorValue sql.NullString
		err := q.QueryRowContext(context.Background(),
			`SELECT source, actor_id, result, details_json FROM audit_events
			 WHERE action = ? AND target = ? AND json_extract(details_json, '$.phase') = ?`,
			action, target, phase).Scan(&source, &actorValue, &result, &details)
		actor = actorValue.String
		return err
	})
	if err != nil {
		t.Fatalf("read sync audit %s/%s phase=%s: %v", action, target, phase, err)
	}
	return source, actor, result, details
}

func countSyncAudit(t *testing.T, f *engineFixture, action, target string) int {
	t.Helper()
	var count int
	if err := f.db.Read(context.Background(), func(q sqlite.Querier) error {
		return q.QueryRowContext(context.Background(),
			`SELECT count(*) FROM audit_events WHERE action = ? AND target = ?`, action, target).Scan(&count)
	}); err != nil {
		t.Fatalf("count sync audit %s/%s: %v", action, target, err)
	}
	return count
}

func failSyncAuditAction(t *testing.T, f *engineFixture, action string) {
	t.Helper()
	if err := f.db.Mutate(context.Background(), func(tx *sql.Tx) error {
		_, err := tx.Exec(fmt.Sprintf(`CREATE TRIGGER fail_sync_audit BEFORE INSERT ON audit_events
			WHEN NEW.action = '%s' BEGIN SELECT RAISE(ABORT, 'injected sync audit failure'); END`, action))
		return err
	}); err != nil {
		t.Fatalf("install audit failure trigger: %v", err)
	}
}

// failSyncAuditPhase fails only one phase of an action's audit inserts
// (json_extract on details_json.phase): the authorized intent can commit
// while the completed phase is made to fail, and vice versa.
func failSyncAuditPhase(t *testing.T, f *engineFixture, action, phase string) {
	t.Helper()
	if err := f.db.Mutate(context.Background(), func(tx *sql.Tx) error {
		_, err := tx.Exec(fmt.Sprintf(`CREATE TRIGGER fail_sync_audit_phase BEFORE INSERT ON audit_events
			WHEN NEW.action = '%s' AND json_extract(NEW.details_json, '$.phase') = '%s'
			BEGIN SELECT RAISE(ABORT, 'injected sync audit phase failure'); END`, action, phase))
		return err
	}); err != nil {
		t.Fatalf("install audit phase failure trigger: %v", err)
	}
}

// resolveOperationRows lists every conflict-resolution operation of a job
// (terminal and non-terminal alike — intent-failure assertions must prove
// that not even a row exists).
func resolveOperationRows(t *testing.T, f *engineFixture, jobUID string) []operation.Operation {
	t.Helper()
	var out []operation.Operation
	err := f.db.Read(context.Background(), func(q sqlite.Querier) error {
		rows, err := q.QueryContext(context.Background(),
			`SELECT id, kind, target, conflict_domains_json, params_json, state, danger,
			        confirm_state, progress_done, progress_total, result_json, error_message,
			        idempotency_key, request_hash, revision, created_at, updated_at,
			        started_at, finished_at
			   FROM operations WHERE kind = ? AND target = ? ORDER BY created_at, id`,
			resolveOperationKind, jobUID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var row opdb.Operation
			dests := []any{&row.ID, &row.Kind, &row.Target, &row.ConflictDomainsJson, &row.ParamsJson,
				&row.State, &row.Danger, &row.ConfirmState, &row.ProgressDone, &row.ProgressTotal,
				&row.ResultJson, &row.ErrorMessage, &row.IdempotencyKey, &row.RequestHash,
				&row.Revision, &row.CreatedAt, &row.UpdatedAt, &row.StartedAt, &row.FinishedAt}
			if err := rows.Scan(dests...); err != nil {
				return err
			}
			op, err := operation.FromGenerated(row)
			if err != nil {
				return err
			}
			out = append(out, op)
		}
		return rows.Err()
	})
	if err != nil {
		t.Fatalf("list resolve operations of %s: %v", jobUID, err)
	}
	return out
}

// resolveOperationRow reads the single conflict-resolution operation of a
// job (the fenced kind holds at most one non-terminal row per job, and the
// tests use distinct jobs per scenario).
func resolveOperationRow(t *testing.T, f *engineFixture, jobUID string) operation.Operation {
	t.Helper()
	ops := resolveOperationRows(t, f, jobUID)
	if len(ops) == 0 {
		t.Fatalf("no resolve operation row for %s", jobUID)
	}
	return ops[len(ops)-1]
}

// sealResolveInterrupted seals the job's non-terminal resolve operation
// interrupted — what the public boot sweep does to a running row whose kind
// has no recovery declaration after a process death (the cross-restart
// unknown-result window this ticket's recovery must close).
func sealResolveInterrupted(t *testing.T, f *engineFixture, jobUID, note string) {
	t.Helper()
	op := resolveOperationRow(t, f, jobUID)
	if op.State != operation.StateRunning {
		t.Fatalf("seal: operation %s is %s, want running", op.ID, op.State)
	}
	if err := f.db.Mutate(context.Background(), func(tx *sql.Tx) error {
		n, err := opdb.New(tx).InterruptOperationCas(context.Background(), opdb.InterruptOperationCasParams{
			ErrorMessage: sql.NullString{String: note, Valid: true},
			UpdatedAt:    jsonx.FormatTime(nowUTC()), ID: op.ID, State: string(operation.StateRunning),
		})
		if err != nil {
			return err
		}
		if n != 1 {
			return errs.E(errs.CodeVersionConflict, "test seal lost the CAS")
		}
		return nil
	}); err != nil {
		t.Fatalf("seal interrupted: %v", err)
	}
}

func decodeSyncAuditDetails(t *testing.T, raw string) map[string]string {
	t.Helper()
	var details map[string]string
	if err := json.Unmarshal([]byte(raw), &details); err != nil {
		t.Fatalf("decode sync audit details %q: %v", raw, err)
	}
	return details
}

func TestSyncEndpointAuditUsesPublicFactsOnly(t *testing.T) {
	f := newEngineFixture(t)
	store := NewEndpointStore(f.db)
	sealer := newCountingSealer([]byte("endpoint-secret-canary"))
	ctx := AuditContext{Source: AuditSourceAPI, ActorID: "usr-sync-admin"}
	rec, err := store.CreateEndpoint(context.Background(), sealer, endpointTestSpec(), ctx)
	if err != nil {
		t.Fatalf("create endpoint: %v", err)
	}
	source, actor, result, raw := readSyncAudit(t, f, auditActionSyncEndpointRegister, rec.UID)
	if source != AuditSourceAPI || actor != ctx.ActorID || result != auditResultOK {
		t.Fatalf("register audit source/actor/result = %q/%q/%q", source, actor, result)
	}
	details := decodeSyncAuditDetails(t, raw)
	if details["endpoint_kind"] != "SFTP" || details["host"] != "nas-b.local" || details["port"] != "22" || details["host_fingerprint"] != rec.HostKeyFingerprint {
		t.Fatalf("register details = %#v", details)
	}
	if strings.Contains(raw, "endpoint-secret-canary") || strings.Contains(raw, rec.CredentialRef) || strings.Contains(raw, "ops") {
		t.Fatalf("register audit leaked credential, sealed ref, or username: %s", raw)
	}
	if err := store.DeleteEndpoint(context.Background(), rec.UID, ctx); err != nil {
		t.Fatalf("delete endpoint: %v", err)
	}
	source, actor, result, raw = readSyncAudit(t, f, auditActionSyncEndpointRemove, rec.UID)
	if source != AuditSourceAPI || actor != ctx.ActorID || result != auditResultOK {
		t.Fatalf("remove audit source/actor/result = %q/%q/%q", source, actor, result)
	}
	details = decodeSyncAuditDetails(t, raw)
	if details["host"] != "nas-b.local" || details["host_fingerprint"] != rec.HostKeyFingerprint || strings.Contains(raw, rec.CredentialRef) {
		t.Fatalf("remove audit did not retain only verified public facts: %s", raw)
	}
}

func TestSyncEndpointAuditFailureRollsBackRegistration(t *testing.T) {
	f := newEngineFixture(t)
	store := NewEndpointStore(f.db)
	failSyncAuditAction(t, f, auditActionSyncEndpointRegister)
	if _, err := store.CreateEndpoint(context.Background(), newCountingSealer([]byte("endpoint-secret")), endpointTestSpec(),
		AuditContext{Source: AuditSourceAPI, ActorID: "usr-sync-admin"}); err == nil {
		t.Fatal("endpoint registration must fail when its audit insert fails")
	}
	rows, err := store.ListEndpoints(context.Background())
	if err != nil || len(rows) != 0 {
		t.Fatalf("endpoint rows after failed audit = %d err=%v; registration must roll back", len(rows), err)
	}
	// naslo-waux6:失败登记必须回收已铸的密封信封(行与信封同生共死,
	// DeleteEndpoint 腿对称)——修前信封以不可寻址的 ref 残留 secret_blobs,
	// 凭据材料超出目的存续期且无回收面。
	var envelopes int
	if err := f.db.Read(context.Background(), func(q sqlite.Querier) error {
		return q.QueryRowContext(context.Background(),
			`SELECT count(*) FROM secret_blobs WHERE purpose = ?`, PurposeSFTPCredential).Scan(&envelopes)
	}); err != nil {
		t.Fatalf("count sealed envelopes: %v", err)
	}
	if envelopes != 0 {
		t.Fatalf("orphaned sealed envelope after failed registration = %d, want 0 (naslo-waux6)", envelopes)
	}
}

func TestSyncJobAuditUsesStorageRefsAndCanonicalSchedule(t *testing.T) {
	f := newEngineFixture(t)
	row, err := NewStore(f.db).CreateJob(context.Background(), "job-audit-create", Spec{
		Source:      EndpointRef{StorageUID: "fs-src", Scope: "private/source"},
		Destination: EndpointRef{StorageUID: "fs-dst", Scope: "private/target"},
		Direction:   DirectionONE_WAY, ConflictPolicy: ConflictFAIL,
		DeletePolicy: DeleteKEEP_REMOTE, Schedule: Schedule{DailyAtUTC: "03:15"}, FilterRevision: 7,
	}, AuditContext{Source: AuditSourceAPI, ActorID: "usr-sync-admin"})
	if err != nil {
		t.Fatalf("create job: %v", err)
	}
	source, actor, result, raw := readSyncAudit(t, f, auditActionSyncJobCreate, row.UID)
	if source != AuditSourceAPI || actor != "usr-sync-admin" || result != auditResultOK {
		t.Fatalf("job audit source/actor/result = %q/%q/%q", source, actor, result)
	}
	details := decodeSyncAuditDetails(t, raw)
	if details["source_ref"] != "fs-src" || details["target_ref"] != "fs-dst" || details["direction"] != DirectionONE_WAY || details["delete_policy"] != DeleteKEEP_REMOTE || details["schedule"] != `{"dailyAtUtc":"03:15"}` || details["filter_revision"] != "7" {
		t.Fatalf("job audit details = %#v", details)
	}
	if strings.Contains(raw, "private/source") || strings.Contains(raw, "private/target") {
		t.Fatalf("job audit leaked endpoint paths: %s", raw)
	}
}

func TestSyncJobAuditFailureRollsBackCreation(t *testing.T) {
	f := newEngineFixture(t)
	failSyncAuditAction(t, f, auditActionSyncJobCreate)
	_, err := NewStore(f.db).CreateJob(context.Background(), "job-audit-fail", Spec{
		Source:      EndpointRef{StorageUID: "fs-src", Scope: "source"},
		Destination: EndpointRef{StorageUID: "fs-dst", Scope: "target"},
		Direction:   DirectionONE_WAY, ConflictPolicy: ConflictFAIL, DeletePolicy: DeleteKEEP_REMOTE,
	}, AuditContext{Source: AuditSourceAPI, ActorID: "usr-sync-admin"})
	if err == nil {
		t.Fatal("job creation must fail when its audit insert fails")
	}
	var row JobRow
	err = f.db.Read(context.Background(), func(q sqlite.Querier) error {
		var err error
		row, err = getJobTx(context.Background(), q, "job-audit-fail")
		return err
	})
	if !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("job after failed audit = %+v err=%v, want NOT_FOUND", row, err)
	}
}

func TestSyncDeletionAuthorizationAuditReadbackAndReplay(t *testing.T) {
	f := newEngineFixture(t)
	job := f.createMirrorJob("audit-auth", "source", "target", ModeMirrorMirror)
	caller := AuditContext{Source: AuditSourceAPI, ActorID: "usr-sync-admin"}
	first, err := f.eng.AuthorizeMirrorDeletion(context.Background(), job, caller)
	if err != nil {
		t.Fatalf("authorize: %v", err)
	}
	if first.AlreadyAuthorized || first.AuthorizedAt == "" {
		t.Fatalf("first authorization = %+v", first)
	}
	source, actor, result, raw := readSyncAudit(t, f, auditActionSyncDeletionAuth, job)
	if source != AuditSourceAPI || actor != caller.ActorID || result != auditResultOK {
		t.Fatalf("authorization audit source/actor/result = %q/%q/%q", source, actor, result)
	}
	details := decodeSyncAuditDetails(t, raw)
	if details["phase"] != "authorized" || details["mode"] != ModeMirrorMirror || details["delete_policy"] != DeleteMIRROR || details["source_identity"] != f.ft.src.Identity || details["target_identity"] != f.ft.dst.Identity || details["authorized_at"] != first.AuthorizedAt {
		t.Fatalf("authorization audit details = %#v", details)
	}
	second, err := f.eng.AuthorizeMirrorDeletion(context.Background(), job, caller)
	if err != nil || !second.AlreadyAuthorized || second.AuthorizedAt != first.AuthorizedAt {
		t.Fatalf("authorization replay = %+v err=%v", second, err)
	}
	if got := countSyncAudit(t, f, auditActionSyncDeletionAuth, job); got != 1 {
		t.Fatalf("authorization replay emitted %d events, want one", got)
	}
}

func TestSyncDeletionAuthorizationAuditFailureRollsBackGrant(t *testing.T) {
	f := newEngineFixture(t)
	job := f.createMirrorJob("audit-auth-fail", "source", "target", ModeMirrorMirror)
	failSyncAuditAction(t, f, auditActionSyncDeletionAuth)
	if _, err := f.eng.AuthorizeMirrorDeletion(context.Background(), job, AuditContext{Source: AuditSourceAPI, ActorID: "usr-sync-admin"}); err == nil {
		t.Fatal("authorization must fail when its audit insert fails")
	}
	var got JobRow
	err := f.db.Read(context.Background(), func(q sqlite.Querier) error {
		var err error
		got, err = getJobTx(context.Background(), q, job)
		return err
	})
	if err != nil || got.DeletionAuthorized() {
		t.Fatalf("job after failed audit = authorized=%v err=%v; grant must roll back", got.DeletionAuthorized(), err)
	}
	if countSyncAudit(t, f, auditActionSyncDeletionAuth, job) != 0 {
		t.Fatal("failed authorization audit unexpectedly persisted")
	}
}

func TestSyncConflictAuditUsesSettledOutcomesAndDeduplicates(t *testing.T) {
	f := newEngineFixture(t)
	job, views := conflictedFiles(t, f, "a.txt", "b.txt")
	first := viewByPath(t, views, "mirror/a.txt")
	second := viewByPath(t, views, "mirror/b.txt")
	selections := []ConflictSelection{
		selection(first, ResolutionKeepRemote),
		selection(second, ResolutionManual),
	}
	// 有键提交:naslo-i7ou.10 —— (principal, key) 绑定进持久 Operation,
	// 两阶段聚合审计(authorized + completed)各一条,actor/source 真实
	// 传递,计数来自真实逐项结算,无逐文件审计。
	submit := ResolveSubmit{Principal: "usr-sync-admin", IdempotencyKey: "audit-replay"}
	caller := AuditContext{Source: AuditSourceAPI, ActorID: submit.Principal}
	result, err := f.eng.ResolveConflicts(context.Background(), job, ResolveInput{Selections: selections}, submit, caller)
	if err != nil || len(result.Applied) != 2 {
		t.Fatalf("resolve = %+v err=%v", result, err)
	}

	op := resolveOperationRow(t, f, job)
	if op.Kind != resolveOperationKind || op.Target != job || op.State != operation.StateSucceeded {
		t.Fatalf("operation = %+v, want a succeeded %s row on %s", op, resolveOperationKind, job)
	}
	var frozen resolveRequest
	if err := json.Unmarshal([]byte(op.Params), &frozen); err != nil || frozen.Version != resolveRequestVersion ||
		frozen.JobUID != job || len(frozen.Selections) != 2 {
		t.Fatalf("frozen params = %s (err=%v), want the complete frozen request", op.Params, err)
	}
	if got, want := frozen.Selections[0], selections[0]; got != want {
		t.Fatalf("frozen selection = %+v, want the pinned %+v", got, want)
	}
	if op.IdempotencyKey == "" || op.RequestHash == "" {
		t.Fatalf("idempotency identity missing: key=%q hash=%q", op.IdempotencyKey, op.RequestHash)
	}

	source, actor, outcome, raw := readSyncAuditByPhase(t, f, auditActionSyncConflictResolve, job, "authorized")
	if source != AuditSourceAPI || actor != submit.Principal || outcome != auditResultOK {
		t.Fatalf("authorized audit source/actor/result = %q/%q/%q", source, actor, outcome)
	}
	details := decodeSyncAuditDetails(t, raw)
	if details["phase"] != "authorized" || details["selection_count"] != "2" ||
		details["decision_summary"] != "KEEP_REMOTE=1,MANUAL=1" || details["operation_id"] != op.ID {
		t.Fatalf("authorized audit details = %#v (op %s)", details, op.ID)
	}
	if _, ok := details["resolved_count"]; ok {
		t.Fatalf("authorized audit must not carry completion counts: %#v", details)
	}
	if strings.Contains(raw, first.PathKey) || strings.Contains(raw, first.Source["digest"]) {
		t.Fatalf("authorized audit leaked path or content digest: %s", raw)
	}

	source, actor, outcome, raw = readSyncAuditByPhase(t, f, auditActionSyncConflictResolve, job, "completed")
	if source != AuditSourceAPI || actor != submit.Principal || outcome != auditResultOK {
		t.Fatalf("completed audit source/actor/result = %q/%q/%q", source, actor, outcome)
	}
	details = decodeSyncAuditDetails(t, raw)
	if details["phase"] != "completed" || details["selection_count"] != "2" ||
		details["decision_summary"] != "KEEP_REMOTE=1,MANUAL=1" || details["resolved_count"] != "1" ||
		details["pending_count"] != "1" || details["failed_count"] != "0" || details["operation_id"] != op.ID {
		t.Fatalf("completed audit details = %#v (op %s)", details, op.ID)
	}
	if strings.Contains(raw, first.PathKey) || strings.Contains(raw, first.Source["digest"]) || strings.Contains(raw, first.Dest["digest"]) {
		t.Fatalf("completed audit leaked path or content digest: %s", raw)
	}
	if got := countSyncAudit(t, f, auditActionSyncConflictResolve, job); got != 2 {
		t.Fatalf("audit events = %d, want exactly the two aggregate phases (无逐文件审计)", got)
	}

	// 同 key 同请求重放:接回原 Operation,重放已录结局,不重复审计,
	// 零新效果。
	writes := f.writesTotal()
	again, err := f.eng.ResolveConflicts(context.Background(), job, ResolveInput{Selections: selections}, submit)
	if err != nil || len(again.Applied) != 2 || again.Applied[0].Outcome != result.Applied[0].Outcome {
		t.Fatalf("replay = %+v err=%v, want the recorded %+v", again, err, result)
	}
	if f.writesTotal() != writes {
		t.Fatal("a replay must not expand effects")
	}
	if got := countSyncAudit(t, f, auditActionSyncConflictResolve, job); got != 2 {
		t.Fatalf("replay emitted new events (%d), want the original two", got)
	}
}

// TestSyncConflictIntentAuditFailureBlocksDispatch:naslo-i7ou.10 —— 授权
// (intent)聚合审计与 Operation 创建同一短事务;审计插入失败回滚全部:
// 无 Operation 行、无任何端点派发,冲突保持 OPEN。
func TestSyncConflictIntentAuditFailureBlocksDispatch(t *testing.T) {
	f := newEngineFixture(t)
	job, views := conflictedFiles(t, f, "audit-intent-failure.txt")
	view := viewByPath(t, views, "mirror/audit-intent-failure.txt")
	failSyncAuditAction(t, f, auditActionSyncConflictResolve)
	writes := f.writesTotal()
	_, err := f.eng.ResolveConflicts(context.Background(), job,
		ResolveInput{Selections: []ConflictSelection{selection(view, ResolutionKeepRemote)}},
		ResolveSubmit{Principal: "usr-sync-admin", IdempotencyKey: "intent-failure"})
	if err == nil {
		t.Fatal("resolve must fail when its authorized (intent) audit insert fails")
	}
	if f.writesTotal() != writes {
		t.Fatal("a failed intent audit must prevent endpoint dispatch entirely")
	}
	if state, _ := conflictState(t, f, job, view.UID); state != conflictStateOpen {
		t.Fatalf("intent-failed resolution settled the conflict: %s", state)
	}
	if _, _, open := f.itemCounts(job); open != 1 {
		t.Fatalf("item ledger moved under a failed intent audit: open=%d", open)
	}
	if ops := resolveOperationRows(t, f, job); len(ops) != 0 {
		t.Fatalf("failed intent audit left %d operation rows; creation must roll back with the audit", len(ops))
	}
}

// TestSyncConflictSettlementFailureKeepsOperationRecoverable:naslo-i7ou.10
// —— completed 审计与逐项结算、Operation 终态同一事务;该事务失败回滚
// 全部:已发布(已观察)的远端效果保持原样、绝不伪装成效果失败,冲突仍
// OPEN,item 未入基线,Operation 停在非终态(可恢复);同 key 重试接回原
// Operation,恢复观察证明冲突对象已在——零二次发布——并收口为终态。
func TestSyncConflictSettlementFailureKeepsOperationRecoverable(t *testing.T) {
	f := newEngineFixture(t)
	job, views := conflictedFiles(t, f, "audit-settle-failure.txt")
	view := viewByPath(t, views, "mirror/audit-settle-failure.txt")
	submit := ResolveSubmit{Principal: "usr-sync-admin", IdempotencyKey: "settle-failure"}
	failSyncAuditPhase(t, f, auditActionSyncConflictResolve, "completed")
	_, err := f.eng.ResolveConflicts(context.Background(), job,
		ResolveInput{Selections: []ConflictSelection{selection(view, ResolutionKeepBoth)}}, submit)
	if !errs.Is(err, errs.CodeInternal) || !strings.Contains(err.Error(), "settlement could not be committed") {
		t.Fatalf("resolve with a failing completed audit = %v, want an explicit settlement failure (not an effect failure)", err)
	}
	name := conflictObjectName("audit-settle-failure.txt", view.UID)
	if _, published := f.ft.dst.Files[name]; !published {
		t.Fatal("the published effect vanished with the settlement failure; effects stand")
	}
	if state, _ := conflictState(t, f, job, view.UID); state != conflictStateOpen {
		t.Fatalf("rolled-back settlement settled the conflict: %s", state)
	}
	op := resolveOperationRow(t, f, job)
	if op.State != operation.StateRunning {
		t.Fatalf("operation state after settlement failure = %s, want running (可恢复)", op.State)
	}
	if countSyncAudit(t, f, auditActionSyncConflictResolve, job) != 1 {
		t.Fatal("the completed audit unexpectedly persisted")
	}
	items, _, _ := f.itemCounts(job)
	if it := items["mirror/audit-settle-failure.txt"]; it.State == ItemSynced {
		t.Fatal("rolled-back settlement baselined the pair")
	}

	// 恢复:同一提交(同 key 同请求)接回原 Operation,恢复观察证明发布
	// 已在(零二次 no-replace),结算事务本番收口。
	f.db.Mutate(context.Background(), func(tx *sql.Tx) error {
		_, err := tx.Exec(`DROP TRIGGER fail_sync_audit_phase`)
		return err
	})
	publishes := f.ft.writesNoReplace
	res, err := f.eng.ResolveConflicts(context.Background(), job,
		ResolveInput{Selections: []ConflictSelection{selection(view, ResolutionKeepBoth)}}, submit)
	if err != nil || res.Applied[0].Outcome != OutcomeResolved {
		t.Fatalf("recovery resolve = %+v err=%v", res, err)
	}
	if f.ft.writesNoReplace != publishes {
		t.Fatal("recovery re-published a proven effect (能证明的既有目标效果不盲重做)")
	}
	if state, resolution := conflictState(t, f, job, view.UID); state != conflictStateResolved || resolution != ResolutionKeepBoth {
		t.Fatalf("recovered conflict = %s/%s", state, resolution)
	}
	op = resolveOperationRow(t, f, job)
	if op.State != operation.StateSucceeded {
		t.Fatalf("recovered operation state = %s, want succeeded", op.State)
	}
	if got := countSyncAudit(t, f, auditActionSyncConflictResolve, job); got != 2 {
		t.Fatalf("audit events after recovery = %d, want authorized+completed", got)
	}
}

func TestSyncBaselineConfirmationAuditReadsBackEligibility(t *testing.T) {
	f := newEngineFixture(t)
	f.ft.src.put("a.txt", "source")
	f.ft.dst.put("a.txt", "destination")
	job := f.createMirrorJob("audit-baseline", "source", "target", ModeMirrorMirror)
	f.authorize(job)
	result, err := f.eng.Rebaseline(context.Background(), job,
		AuditContext{Source: AuditSourceAPI, ActorID: "usr-sync-admin"})
	if err != nil {
		t.Fatalf("rebaseline: %v", err)
	}
	source, actor, outcome, raw := readSyncAudit(t, f, auditActionSyncBaselineConfirm, job)
	if source != AuditSourceAPI || actor != "usr-sync-admin" || outcome != auditResultOK {
		t.Fatalf("baseline audit source/actor/result = %q/%q/%q", source, actor, outcome)
	}
	details := decodeSyncAuditDetails(t, raw)
	if details["phase"] != "completed" || details["source_identity"] != f.ft.src.Identity || details["target_identity"] != f.ft.dst.Identity || details["baseline_ref"] != result.Head || details["filter_revision"] != "1" || details["deletion_eligible"] != "true" {
		t.Fatalf("baseline confirmation details = %#v", details)
	}
}

func TestSyncBaselineAuditFailureRollsBackReplacement(t *testing.T) {
	f := newEngineFixture(t)
	f.ft.src.put("a.txt", "source")
	f.ft.dst.put("a.txt", "destination")
	job := f.createMirrorJob("audit-baseline-fail", "source", "target", ModeMirrorMirror)
	before, _, _ := f.itemCounts(job)
	failSyncAuditAction(t, f, auditActionSyncBaselineConfirm)
	if _, err := f.eng.Rebaseline(context.Background(), job,
		AuditContext{Source: AuditSourceAPI, ActorID: "usr-sync-admin"}); err == nil {
		t.Fatal("rebaseline must fail when its audit insert fails")
	}
	after, _, _ := f.itemCounts(job)
	if len(after) != len(before) {
		t.Fatalf("baseline rows after failed audit: before=%d after=%d", len(before), len(after))
	}
	if _, exists := f.latestHead(job); exists {
		t.Fatal("failed baseline audit committed a new head")
	}
	if countSyncAudit(t, f, auditActionSyncBaselineConfirm, job) != 0 {
		t.Fatal("failed baseline audit unexpectedly persisted")
	}
}

// TestSyncConflictCompletedAuditKeepsAbandonedSelectionsOutOfPending:
// naslo-iqsv —— completed 审计的 pending 词义钉死为「MANUAL 已记录未发布」
// (TestSyncConflictAuditUsesSettledOutcomesAndDeduplicates 的 pending_count=1
// 形状)。selectionDrift 确定性放弃的选集从未处理:冲突保持 OPEN、无任何
// 决定记录——它们绝不折入 pending(否则审计读者以为有 N 条 MANUAL 决定
// 在册),未处理数携带独立计数词如实入账。
func TestSyncConflictCompletedAuditKeepsAbandonedSelectionsOutOfPending(t *testing.T) {
	f := newEngineFixture(t)
	job, views := conflictedFiles(t, f, "a.txt", "b.txt")
	first := viewByPath(t, views, "mirror/a.txt")
	second := viewByPath(t, views, "mirror/b.txt")
	selections := []ConflictSelection{
		selection(first, ResolutionKeepRemote),
		selection(second, ResolutionKeepRemote),
	}
	// 第二条选集在效果重验处观察失败 → selectionDrift 拒绝整个 Plan:
	// 两条选集都从未处理,冲突保持 OPEN、无任何决定记录。
	f.ft.verifyErr["b.txt"] = fmt.Errorf("injected destination observation failure")
	submit := ResolveSubmit{Principal: "usr-sync-admin", IdempotencyKey: "abandoned-audit"}
	_, err := f.eng.ResolveConflicts(context.Background(), job,
		ResolveInput{Selections: selections}, submit,
		AuditContext{Source: AuditSourceAPI, ActorID: submit.Principal})
	if !errs.Is(err, errs.CodeVersionConflict) {
		t.Fatalf("resolve = %v, want the typed selection-drift refusal", err)
	}
	for _, v := range views {
		if state, _ := conflictState(t, f, job, v.UID); state != conflictStateOpen {
			t.Fatalf("abandoned conflict %s settled: %s", v.UID, state)
		}
	}

	_, _, _, raw := readSyncAuditByPhase(t, f, auditActionSyncConflictResolve, job, "completed")
	details := decodeSyncAuditDetails(t, raw)
	if details["selection_count"] != "2" {
		t.Fatalf("completed audit selection_count = %q, want 2: %#v", details["selection_count"], details)
	}
	if got := details["pending_count"]; got != "0" {
		t.Fatalf("completed audit pending_count = %q, want 0 (abandoned selections were never decided, they are not recorded MANUAL decisions): %#v", got, details)
	}
	if got := details["abandoned_count"]; got != "2" {
		t.Fatalf("completed audit abandoned_count = %q, want 2 (unprocessed selections carry their own word): %#v", got, details)
	}
}
