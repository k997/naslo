package files

// audit_tx.go keeps the trash management audit facts (§12 trash.policy.set /
// trash.purge) inside the business write transaction. The files domain does
// not import the audit domain (archtest rule (a)): AuditEmitter is the
// consumer-side seam — the domain declares the facts it emits, cmd/nasd
// injects the audit-domain writer (naslo-9v42). The action/source/result
// literals below are pinned verbatim to the audit vocabulary by
// trash_audit_test.go.

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"fmt"
	"sort"

	"naslo/internal/jsonx"
)

// TrashAuditEvent is one audit fact the files domain emits. The string
// fields carry audit-domain vocabulary spellings; the injected emitter
// validates them against the audit vocabulary and writes the row inside the
// caller's transaction — same-transaction shape: an audit refusal rolls the
// business write back.
type TrashAuditEvent struct {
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
// to the audit domain by trash_audit_test.go.
type AuditEmitter interface {
	// AppendTrashAuditTx appends one trash audit event inside the caller's
	// transaction: audit failure = business rollback.
	AppendTrashAuditTx(ctx context.Context, tx *sql.Tx, ev TrashAuditEvent) error
}

// Audit vocabulary spellings this domain emits (逐字钉死在
// trash_audit_test.go 对 audit 域的常量上).
const (
	auditActionTrashPolicySet = "trash.policy.set"
	auditActionTrashPurge     = "trash.purge"

	auditSourceAPI       = "API"
	auditSourceScheduler = "SCHEDULER"
	auditSourceUnknown   = "UNKNOWN"

	auditResultOK        = "OK"
	auditResultFailed    = "FAILED"
	auditResultUncertain = "UNCERTAIN"
)

type trashAuditCaller struct {
	source string
	actor  string
}

func trashAuditContext(actor []string) (trashAuditCaller, error) {
	if len(actor) > 1 {
		return trashAuditCaller{}, fmt.Errorf("trash: audit accepts one authenticated actor")
	}
	caller := trashAuditCaller{source: auditSourceUnknown}
	if len(actor) == 1 && actor[0] != "" {
		caller.source = auditSourceAPI
		caller.actor = actor[0]
	}
	return caller, nil
}

// purgeAuditDigest hashes only stable entry UIDs. The execution digest also
// binds origin paths and inode facts, which must not be copied into audit
// details even as a digest.
func purgeAuditDigest(entries []purgeEntry) (string, error) {
	uids := make([]string, 0, len(entries))
	for _, entry := range entries {
		uids = append(uids, entry.UID)
	}
	sort.Strings(uids)
	canonical, err := jsonx.CanonicalJSON(uids)
	if err != nil {
		return "", fmt.Errorf("trash: encode purge audit set: %w", err)
	}
	sum := sha256.Sum256(canonical)
	return hex.EncodeToString(sum[:]), nil
}
