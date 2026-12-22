package sync

// 受理面(域内准入):创建同步任务行。这是引擎的唯一任务入口——HTTP 面
// 尚未立项,装配层(当前是测试;将来是 cmd 接线)经此创建任务。
//
// 准入即 fail-closed 词汇管理的落点:MVP Profile 只放行 ONE_WAY + FAIL +
// KEEP_REMOTE;naslo-beq 起日程词(Schedule,{} 或 {"dailyAtUtc":"HH:MM"})
// 一并受检——解释不了的日程词与未验证策略同面 typed 拒绝(UNSUPPORTED),
// 「存了不能执行的词汇」的 S2 通道在入口关闭。词汇在类型层全量可见,入口
// 只开已验证组合。任务行是纯本地
// 事实(两侧都须是本机已导入空间的 storage scope);scope 重叠(同
// storage 上相等或祖先关系)在准入处 typed 拒绝——源即目标的任务没有
// 意义,交给引擎会在每个 item 上产出假冲突。

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	"naslo/internal/errs"
	"naslo/internal/ids"
	"naslo/internal/jsonx"
	"naslo/internal/sqlite"
	"naslo/internal/sqlite/opdb"
)

// Store 是 sync_jobs 的受理面。方法并发安全(写全部经单写入口串行)。
type Store struct {
	db DB
}

// NewStore 包装一个已打开的控制库。
func NewStore(db DB) *Store { return &Store{db: db} }

// CreateJob 校验并创建一个同步任务。非 MVP 组合、非法 scope、同 storage
// scope 重叠分别 typed 拒绝;返回创建后的任务行。uid 为空时自动铸造。
func (s *Store) CreateJob(ctx context.Context, uid string, spec Spec, audit ...AuditContext) (JobRow, error) {
	if uid == "" {
		uid = ids.NewUID("syncjob-")
	}
	if refusal := mvpSpecRefusal(spec); refusal != "" {
		return JobRow{}, errs.E(errs.CodeUnsupported,
			"sync profile is not admitted in "+MVPProfile+": "+refusal)
	}
	var err error
	if spec.Source.Scope, err = CanonicalScope(spec.Source.Scope); err != nil {
		return JobRow{}, err
	}
	if spec.Destination.Scope, err = CanonicalScope(spec.Destination.Scope); err != nil {
		return JobRow{}, err
	}
	if spec.Source.StorageUID == spec.Destination.StorageUID &&
		scopesOverlap(spec.Source.Scope, spec.Destination.Scope) {
		return JobRow{}, errs.E(errs.CodeDependencyBlocked,
			"source and destination scopes overlap on the same storage",
			"source", spec.Source.Scope, "destination", spec.Destination.Scope)
	}
	scheduleJSON, err := jsonx.CanonicalJSON(spec.Schedule)
	if err != nil {
		return JobRow{}, fmt.Errorf("sync: canonicalize job schedule for audit: %w", err)
	}
	err = s.db.Mutate(ctx, func(tx *sql.Tx) error {
		if err := insertJobTx(tx, JobRow{UID: uid}, spec, time.Now().UTC()); err != nil {
			return err
		}
		return appendSyncAuditTx(ctx, tx, syncAuditContext(audit), auditActionSyncJobCreate, uid, auditResultOK,
			map[string]string{
				"source_ref":      spec.Source.StorageUID,
				"target_ref":      spec.Destination.StorageUID,
				"direction":       string(spec.Direction),
				"mode":            string(spec.Mode),
				"delete_policy":   string(spec.DeletePolicy),
				"schedule":        string(scheduleJSON),
				"filter_revision": fmt.Sprintf("%d", spec.FilterRevision),
			})
	})
	if err != nil {
		return JobRow{}, sqlite.MapUnique(err, "sync job "+uid+" already exists")
	}
	var out JobRow
	err = s.db.Read(ctx, func(q sqlite.Querier) error {
		out, err = getJobTx(ctx, q, uid)
		return err
	})
	return out, err
}

// AuditContext carries the authenticated caller and the request source into
// sync's database write. Empty context is reserved for internal callers whose
// origin is genuinely unknown; management HTTP adapters supply API + principal.
type AuditContext struct {
	Source      string
	ActorID     string
	OperationID string
}

const (
	AuditSourceAPI     = "API"
	auditSourceUnknown = "UNKNOWN"
	auditResultOK      = "OK"

	auditActionSyncEndpointRegister = "sync.endpoint.register"
	auditActionSyncEndpointRemove   = "sync.endpoint.remove"
	auditActionSyncJobCreate        = "sync.job.create"
	auditActionSyncConflictResolve  = "sync.conflict.resolve"
	auditActionSyncDeletionAuth     = "sync.deletion.authorize"
	auditActionSyncBaselineConfirm  = "sync.baseline.confirm"
	auditActionSyncJobPause         = "sync.job.pause"
	auditActionSyncJobResume        = "sync.job.resume"
)

var syncAuditDetails = map[string]map[string]bool{
	auditActionSyncEndpointRegister: {"endpoint_kind": true, "host": true, "port": true, "host_fingerprint": true},
	auditActionSyncEndpointRemove:   {"endpoint_kind": true, "host": true, "port": true, "host_fingerprint": true},
	auditActionSyncJobCreate:        {"source_ref": true, "target_ref": true, "direction": true, "mode": true, "delete_policy": true, "schedule": true, "filter_revision": true},
	auditActionSyncConflictResolve:  {"selection_digest": true, "selection_count": true, "decision_summary": true, "resolved_count": true, "pending_count": true, "failed_count": true, "abandoned_count": true},
	auditActionSyncDeletionAuth:     {"mode": true, "delete_policy": true, "source_identity": true, "target_identity": true, "authorized_at": true},
	// naslo-pyhq4:分歧披露(divergent_count 是权威数字,divergent_sample 是
	// 有界 JSON 样本)让操作员在重确认时预知「下一轮源覆盖接纳内容」的去向。
	auditActionSyncBaselineConfirm: {"source_identity": true, "target_identity": true, "baseline_ref": true, "filter_revision": true, "deletion_eligible": true, "divergent_count": true, "divergent_sample": true},
	auditActionSyncJobPause:        {"schedule": true, "paused_before": true, "paused_after": true},
	auditActionSyncJobResume:       {"schedule": true, "paused_before": true, "paused_after": true},
}

var syncAuditPublicDetails = map[string]bool{
	"phase": true, "reason": true, "intent_id": true, "operation_id": true,
	"initiator_id": true, "confirmed_by": true,
}

// syncAuditContext uses UNKNOWN only when a direct internal caller has no
// authenticated request context. Product routes always pass their principal.
func syncAuditContext(contexts []AuditContext) AuditContext {
	if len(contexts) == 0 {
		return AuditContext{Source: auditSourceUnknown}
	}
	return contexts[0]
}

// appendSyncAuditTx writes an event in the business transaction and reads the
// inserted row back before allowing commit. Conflict operation IDs are stable
// over exact idempotency-key replays, including after process restart, so their
// completed event is inserted at most once.
func appendSyncAuditTx(ctx context.Context, tx *sql.Tx, caller AuditContext, action, target, result string, details map[string]string) error {
	if caller.Source == "" {
		caller.Source = auditSourceUnknown
	}
	if caller.OperationID != "" {
		if existing, ok := details["operation_id"]; ok && existing != caller.OperationID {
			return errs.E(errs.CodeSchemaInvalid, "sync: audit operation id differs from its caller context")
		}
		if _, ok := details["operation_id"]; !ok {
			details = cloneStringMap(details)
			details["operation_id"] = caller.OperationID
		}
	}
	if !syncAuditSourceAllowed(caller.Source) {
		return errs.E(errs.CodeSchemaInvalid, "sync: audit source is not in the audit vocabulary", "source", caller.Source)
	}
	if (caller.Source == "UNKNOWN" || caller.Source == "EXTERNAL") && caller.ActorID != "" {
		return errs.E(errs.CodeSchemaInvalid, "sync: unknown or external audit source cannot carry a NAS actor")
	}
	if caller.Source == AuditSourceAPI && caller.ActorID == "" {
		return errs.E(errs.CodeSchemaInvalid, "sync: API audit event requires the authenticated actor")
	}
	if len(caller.ActorID) > 128 || strings.ContainsAny(caller.ActorID, "\x00\r\n\t\x7f") {
		return errs.E(errs.CodeSchemaInvalid, "sync: invalid audit actor id")
	}
	if strings.TrimSpace(target) == "" || len(target) > 512 || strings.ContainsAny(target, "\x00\r\n\t\x7f") {
		return errs.E(errs.CodeSchemaInvalid, "sync: invalid audit target")
	}
	keys, ok := syncAuditDetails[action]
	if !ok {
		return errs.E(errs.CodeSchemaInvalid, "sync: audit action is not in the sync vocabulary", "action", action)
	}
	if result != "OK" && result != "DENIED" && result != "FAILED" && result != "UNCERTAIN" {
		return errs.E(errs.CodeSchemaInvalid, "sync: audit result is not in the audit vocabulary", "result", result)
	}
	if result != "OK" && strings.TrimSpace(details["reason"]) == "" {
		return errs.E(errs.CodeSchemaInvalid, "sync: non-OK audit event requires a typed reason")
	}
	if phase := details["phase"]; phase != "" && phase != "authorized" && phase != "completed" && phase != "preflight" {
		return errs.E(errs.CodeSchemaInvalid, "sync: invalid management audit phase", "phase", phase)
	}
	if len(details) > 16 {
		return errs.E(errs.CodeSchemaInvalid, "sync: audit details exceed the 16-key limit")
	}
	for key, value := range details {
		if !keys[key] && !syncAuditPublicDetails[key] {
			return errs.E(errs.CodeSchemaInvalid, "sync: audit detail key is not allowed for action", "key", key)
		}
		if len(key) == 0 || len(key) > 32 || len(value) > 512 || strings.ContainsAny(value, "\x00\r\n\t\x7f") {
			return errs.E(errs.CodeSchemaInvalid, "sync: invalid audit detail")
		}
		for i, char := range key {
			lower := char >= 'a' && char <= 'z'
			if (i == 0 && !lower) || (i > 0 && !lower && !(char >= '0' && char <= '9') && char != '_') {
				return errs.E(errs.CodeSchemaInvalid, "sync: audit detail key must be lowercase snake case", "key", key)
			}
		}
		for _, secret := range []string{"password", "passwd", "token", "secret", "credential", "authorization", "cookie", "apikey", "api_key", "otp", "totp", "seed", "private_key"} {
			if strings.Contains(key, secret) {
				return errs.E(errs.CodeSchemaInvalid, "sync: secret-shaped audit detail key is forbidden", "key", key)
			}
		}
	}
	if caller.OperationID != "" {
		var exists int
		err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM audit_events WHERE action = ? AND target = ? AND json_extract(details_json, '$.operation_id') = ?)`, action, target, caller.OperationID).Scan(&exists)
		if err != nil {
			return fmt.Errorf("sync: observe prior audit operation: %w", err)
		}
		if exists != 0 {
			return nil
		}
	}
	detailsJSON, err := jsonx.CanonicalJSON(details)
	if err != nil {
		return fmt.Errorf("sync: encode audit details: %w", err)
	}
	now := jsonx.FormatTime(time.Now().UTC())
	id := ids.NewUID("ae-")
	var actor sql.NullString
	if caller.ActorID != "" {
		actor = sql.NullString{String: caller.ActorID, Valid: true}
	}
	n, err := opdb.New(tx).InsertAuditEvent(ctx, opdb.InsertAuditEventParams{
		ID: id, At: now, Source: caller.Source, ActorID: actor,
		Action: action, Result: result, Target: target,
		DetailsJson: string(detailsJSON), CreatedAt: now,
	})
	if err != nil {
		return err
	}
	if n != 1 {
		return errs.E(errs.CodeInternal, fmt.Sprintf("sync: audit insert affected %d rows, want 1", n))
	}
	stored, err := opdb.New(sqlite.ReadOnly{Querier: tx}).GetStorageAuditEvent(ctx, id)
	if err != nil {
		return fmt.Errorf("sync: observe audit event: %w", err)
	}
	if stored.ID != id || stored.At != now || stored.Source != caller.Source || stored.Actor != caller.ActorID ||
		stored.Action != action || stored.Result != result || stored.Target != target ||
		stored.DetailsJson != string(detailsJSON) || stored.CreatedAt != now {
		return errs.E(errs.CodeInternal, "sync: audit event differs from its transactional readback", "id", id)
	}
	return nil
}

func syncAuditSourceAllowed(source string) bool {
	switch source {
	case "WEB", "API", "CLI", "SERVICE", "SYSTEM", "SCHEDULER", "EXTERNAL", "UNKNOWN":
		return true
	default:
		return false
	}
}

func cloneStringMap(src map[string]string) map[string]string {
	out := make(map[string]string, len(src)+1)
	for key, value := range src {
		out[key] = value
	}
	return out
}
