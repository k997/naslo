package notify

// audit_tx.go keeps subscription-rule management events (§12
// notify.rule.add/remove) in the rule write transaction. The notify domain
// deliberately does not import the audit domain (archtest (a): domain 包互
// 不 import);the action literals are pinned to the audit vocabulary by
// audit_tx_test.go. Same-transaction shape and read-back follow the
// apps/audit_tx.go 范式(naslo-i7ou.4):审计失败回滚规则写入,已提交的
// 事件行与库内事实逐字一致。

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"fmt"
	"sort"
	"strings"
	"time"

	"naslo/internal/errs"
	"naslo/internal/ids"
	"naslo/internal/jsonx"
	"naslo/internal/sqlite"
	"naslo/internal/sqlite/opdb"
)

// AuditContext carries the authenticated caller from an API surface into
// the rule write transaction. Empty values are reserved for direct internal
// callers whose source is genuinely unknown.
type AuditContext struct {
	Source  string
	ActorID string
}

// AuditSourceAPI marks events whose caller is an authenticated API
// principal (notification-rules 管理面的唯一生产写面).
const AuditSourceAPI = "API"

const (
	auditSourceUnknown   = "UNKNOWN"
	auditResultOK        = "OK"
	auditResultDenied    = "DENIED"
	auditResultFailed    = "FAILED"
	auditResultUncertain = "UNCERTAIN"

	auditActionNotifyRuleAdd    = "notify.rule.add"
	auditActionNotifyRuleRemove = "notify.rule.remove"
)

// notifyAuditDetailKeys 是两个 action 的专属 details 白名单(§12):
// recipient_id 站内主体 UID、channel 本地渠道引用、filter_digest 过滤
// 条件安全摘要。规则 name 是自由文本,不在任何键里。
var notifyAuditDetailKeys = map[string]map[string]bool{
	auditActionNotifyRuleAdd:    {"recipient_id": true, "channel": true, "filter_digest": true},
	auditActionNotifyRuleRemove: {"recipient_id": true, "channel": true, "filter_digest": true},
}

var notifyAuditPublicDetailKeys = map[string]bool{
	"phase": true, "reason": true, "intent_id": true, "operation_id": true,
	"initiator_id": true, "confirmed_by": true,
}

func notifyAuditCaller(contexts []AuditContext) AuditContext {
	if len(contexts) == 0 {
		return AuditContext{Source: auditSourceUnknown}
	}
	caller := contexts[0]
	if caller.Source == "" {
		caller.Source = auditSourceUnknown
	}
	return caller
}

// notifyFilterDigest hashes only the validated filter axes (§12: severity、
// category、已验证对象引用范围). Each vocabulary axis is deduplicated and
// sorted so the digest depends on the subscribed set, not its registration
// order;the rule name is free text and never enters the projection, nor do
// notification bodies (规则没有正文,摘要是纯过滤器事实).
func notifyFilterDigest(selector Selector) (string, error) {
	facts := struct {
		Severities    []string `json:"severities,omitempty"`
		Kinds         []string `json:"kinds,omitempty"`
		SubjectPrefix string   `json:"subject_prefix,omitempty"`
	}{
		Severities:    sortedUnique(selector.Severities),
		Kinds:         sortedUnique(selector.Kinds),
		SubjectPrefix: selector.SubjectPrefix,
	}
	canonical, err := jsonx.CanonicalJSON(facts)
	if err != nil {
		return "", fmt.Errorf("notify: encode rule filter digest: %w", err)
	}
	sum := sha256.Sum256(canonical)
	return hex.EncodeToString(sum[:]), nil
}

// sortedUnique 去重并升序(§12:集合去重并排序);输入词元来自固定词汇
// 表,输出顺序确定 → 摘要稳定。
func sortedUnique(words []string) []string {
	if len(words) == 0 {
		return nil
	}
	seen := make(map[string]bool, len(words))
	out := make([]string, 0, len(words))
	for _, w := range words {
		if seen[w] {
			continue
		}
		seen[w] = true
		out = append(out, w)
	}
	sort.Strings(out)
	return out
}

// appendNotifyAuditTx inserts one management event and reads it back before
// the caller's transaction may commit. Audit failure therefore rolls back
// the rule write atomically; it cannot undo anything outside the database.
func appendNotifyAuditTx(ctx context.Context, tx *sql.Tx, caller AuditContext,
	action, target, result string, details map[string]string) error {
	if caller.Source == "" {
		caller.Source = auditSourceUnknown
	}
	if !notifyAuditSourceAllowed(caller.Source) {
		return errs.E(errs.CodeSchemaInvalid, "notify: audit source is outside the audit vocabulary", "source", caller.Source)
	}
	if (caller.Source == "UNKNOWN" || caller.Source == "EXTERNAL") && caller.ActorID != "" {
		return errs.E(errs.CodeSchemaInvalid, "notify: unknown or external audit source cannot carry an actor")
	}
	if caller.Source == AuditSourceAPI && caller.ActorID == "" {
		return errs.E(errs.CodeSchemaInvalid, "notify: API audit events require the authenticated actor")
	}
	if len(caller.ActorID) > 128 || strings.ContainsAny(caller.ActorID, "\x00\r\n\t\x7f") {
		return errs.E(errs.CodeSchemaInvalid, "notify: invalid audit actor id")
	}
	if strings.TrimSpace(target) == "" || len(target) > 512 || strings.ContainsAny(target, "\x00\r\n\t\x7f") {
		return errs.E(errs.CodeSchemaInvalid, "notify: invalid audit target")
	}
	allowed, ok := notifyAuditDetailKeys[action]
	if !ok {
		return errs.E(errs.CodeSchemaInvalid, "notify: audit action is outside the notify vocabulary", "action", action)
	}
	if result != auditResultOK && result != auditResultDenied && result != auditResultFailed && result != auditResultUncertain {
		return errs.E(errs.CodeSchemaInvalid, "notify: invalid audit result", "result", result)
	}
	// 拒绝/失败事件 typed reason 完整(§12):非 OK 必带结构化 reason,
	// 拒绝路径想发事件也必须回答"为什么"。
	if result != auditResultOK && strings.TrimSpace(details["reason"]) == "" {
		return errs.E(errs.CodeSchemaInvalid, "notify: non-OK audit event requires a typed reason")
	}
	if phase := details["phase"]; phase != "" && phase != "authorized" && phase != "completed" && phase != "preflight" {
		return errs.E(errs.CodeSchemaInvalid, "notify: invalid management audit phase", "phase", phase)
	}
	if len(details) > 16 {
		return errs.E(errs.CodeSchemaInvalid, "notify: audit details exceed the 16-key limit")
	}
	for key, value := range details {
		if !allowed[key] && !notifyAuditPublicDetailKeys[key] {
			return errs.E(errs.CodeSchemaInvalid, "notify: audit detail key is not allowed for this action", "key", key)
		}
		if key == "" || len(key) > 32 || len(value) > 512 || strings.ContainsAny(value, "\x00\r\n\t\x7f") {
			return errs.E(errs.CodeSchemaInvalid, "notify: invalid audit detail")
		}
		for i, r := range key {
			lower := r >= 'a' && r <= 'z'
			if (i == 0 && !lower) || (i > 0 && !lower && !(r >= '0' && r <= '9') && r != '_') {
				return errs.E(errs.CodeSchemaInvalid, "notify: audit detail keys must be lowercase snake case", "key", key)
			}
		}
		for _, secret := range []string{"password", "passwd", "token", "secret", "credential", "authorization", "cookie", "apikey", "api_key", "otp", "totp", "seed", "private_key"} {
			if strings.Contains(key, secret) {
				return errs.E(errs.CodeSchemaInvalid, "notify: secret-shaped audit detail key is forbidden", "key", key)
			}
		}
	}

	encoded, err := jsonx.CanonicalJSON(details)
	if err != nil {
		return fmt.Errorf("notify: encode audit details: %w", err)
	}
	now := jsonx.FormatTime(time.Now().UTC())
	var actor sql.NullString
	if caller.ActorID != "" {
		actor = sql.NullString{String: caller.ActorID, Valid: true}
	}
	id := ids.NewUID("ae-")
	n, err := opdb.New(tx).InsertAuditEvent(ctx, opdb.InsertAuditEventParams{
		ID: id, At: now, Source: caller.Source, ActorID: actor,
		Action: action, Result: result, Target: target,
		DetailsJson: string(encoded), CreatedAt: now,
	})
	if err != nil {
		return err
	}
	// RowsAffected 两段式(纪律 2):审计行是单行 INSERT,n!=1 不是成功。
	if n != 1 {
		return errs.E(errs.CodeInternal, fmt.Sprintf("notify: audit insert affected %d rows, want 1", n))
	}
	// 写后必观察(纪律 1):事务提交前重读事件行,与待写事实逐字比对。
	stored, err := opdb.New(sqlite.ReadOnly{Querier: tx}).GetStorageAuditEvent(ctx, id)
	if err != nil {
		return fmt.Errorf("notify: observe audit event %s: %w", id, err)
	}
	if stored.ID != id || stored.At != now || stored.Source != caller.Source || stored.Actor != caller.ActorID ||
		stored.Action != action || stored.Result != result || stored.Target != target ||
		stored.DetailsJson != string(encoded) || stored.CreatedAt != now {
		return errs.E(errs.CodeInternal, "notify: audit event differs from its transactional read-back", "id", id)
	}
	return nil
}

func notifyAuditSourceAllowed(source string) bool {
	switch source {
	case "WEB", "API", "CLI", "SERVICE", "SYSTEM", "SCHEDULER", "EXTERNAL", "UNKNOWN":
		return true
	default:
		return false
	}
}
