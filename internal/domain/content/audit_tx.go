package content

// audit_tx.go keeps the search management audit facts (§12
// search.policy.set / search.reindex) inside the business write transaction.
// The content domain does not import the audit domain (archtest rule (a)):
// AuditEmitter is the consumer-side seam — the domain declares the facts it
// emits, cmd/nasd injects the audit-domain writer (naslo-9v42). The
// action/source/result literals below are pinned verbatim to the audit
// vocabulary by audit_tx_test.go.

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"fmt"
	"strconv"

	"naslo/internal/jsonx"
	"naslo/internal/sqlite/opdb"
)

// SearchAuditEvent is one audit fact the content domain emits. The string
// fields carry audit-domain vocabulary spellings; the injected emitter
// validates them against the audit vocabulary and writes the row inside the
// caller's transaction — same-transaction shape: an audit refusal rolls the
// business write back.
type SearchAuditEvent struct {
	Source  string
	ActorID string
	Action  string
	Target  string
	Result  string
	Details map[string]string
}

// AuditEmitter is the audit emission seam (architecture.md §2: 域不 import
// 其他域;声明小接口由 cmd/nasd 注入). The audit domain's same-transaction
// writer is injected at assembly; the vocabulary this domain emits is pinned
// to the audit domain by audit_tx_test.go.
type AuditEmitter interface {
	// AppendSearchAuditTx appends one search audit event inside the caller's
	// transaction: audit failure = business rollback.
	AppendSearchAuditTx(ctx context.Context, tx *sql.Tx, ev SearchAuditEvent) error
}

// Audit vocabulary spellings this domain emits (逐字钉死在 audit_tx_test.go
// 对 audit 域的常量上).
const (
	auditActionSearchPolicySet = "search.policy.set"
	auditActionSearchReindex   = "search.reindex"

	auditSourceAPI     = "API"
	auditSourceUnknown = "UNKNOWN"

	auditResultOK     = "OK"
	auditResultFailed = "FAILED"
)

type contentAuditCaller struct {
	source string
	actor  string
}

func contentAuditContext(actor []string) (contentAuditCaller, error) {
	if len(actor) > 1 {
		return contentAuditCaller{}, fmt.Errorf("content: audit accepts one authenticated actor")
	}
	caller := contentAuditCaller{source: auditSourceUnknown}
	if len(actor) == 1 && actor[0] != "" {
		caller.source = auditSourceAPI
		caller.actor = actor[0]
	}
	return caller, nil
}

func contentPolicyEnabledTx(ctx context.Context, tx *sql.Tx, folderUID string) (bool, error) {
	row, err := opdb.New(tx).GetContentIndexPolicy(ctx, folderUID)
	if err == sql.ErrNoRows {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("content: observe prior policy %s: %w", folderUID, err)
	}
	return row.Enabled == 1, nil
}

func contentReindexScopeDigest(folderUIDs []string) (string, error) {
	canonical, err := jsonx.CanonicalJSON(folderUIDs)
	if err != nil {
		return "", fmt.Errorf("content: encode reindex audit scope: %w", err)
	}
	sum := sha256.Sum256(canonical)
	return hex.EncodeToString(sum[:]), nil
}

func contentReindexAuditDetails(folderUIDs []string, report PassReport) (string, map[string]string, error) {
	digest, err := contentReindexScopeDigest(folderUIDs)
	if err != nil {
		return "", nil, err
	}
	details := map[string]string{
		"phase":        "completed",
		"scope_digest": digest,
		"folder_count": strconv.Itoa(len(folderUIDs)),
	}
	for _, folder := range report.Folders {
		if folder.Error != "" {
			details["reason"] = "folder_pass_failed"
			return auditResultFailed, details, nil
		}
		if folder.WindowExhausted {
			details["reason"] = "reindex_window_exhausted"
			return auditResultFailed, details, nil
		}
	}
	return auditResultOK, details, nil
}
