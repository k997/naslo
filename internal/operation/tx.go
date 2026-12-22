package operation

// tx.go — 可组合事务 seam(naslo-i7ou.10 裁决:领域把「Operation 持久
// 创建 + 冻结输入 + 阶段审计」落进自己的短事务时,共享调用方事务,禁止
// 「先 Store.Create(自开事务)再独立写 audit」的两段形状)。
//
// 拆分纪律:Create 的受理核(校验→规范化→请求哈希)与插入核(幂等接回
// →占用围栏→插入→读回)不复制第二份生产路径——Create 自身改由
// PrepareNew + LookupByIdempotencyKeyTx + findConflict + InsertTx 在自己的
// Mutate 里组合;领域(sync 冲突决议)按同一原语在自己的 Mutate 里组合,
// 差异只有两点:插入态(running = 领域同步驱动,queued = runner 认领)与
// 围栏形状(kind+target 精确围栏,vs Create 的 target+冲突域分层围栏)。
// 终态落账同理:FinishTx 是 writeTerminal 的调用方事务形态,同一 CAS。

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"naslo/internal/errs"
	"naslo/internal/ids"
	"naslo/internal/jsonx"
	"naslo/internal/sqlite/opdb"
)

// Prepared is a validated submission ready for insertion into a
// caller-owned transaction. PrepareNew produces it; InsertTx consumes it.
type Prepared struct {
	Kind            string
	Target          string
	Danger          Danger
	Domains         []string
	DomainsJSON     string
	ParamsCanonical string
	RequestHash     string
	// IdempotencyKey "" means "no key" (stored NULL), same as New.
	IdempotencyKey string
	// Subject is the submitting principal UID or SubjectSystem (naslo-gzhd);
	// validated non-empty by PrepareNew.
	Subject string
}

// PrepareNew is the acceptance prelude of Create (validation, canonical
// params, request hash, encoded domains) with no database access, so a
// domain can freeze the submission before its own authorization transaction
// opens. The zero Danger defaults to NORMAL exactly as Create does.
func PrepareNew(n New) (Prepared, error) {
	if n.Kind == "" || n.Target == "" {
		return Prepared{}, errs.E(errs.CodeSchemaInvalid, "operation: kind and target are required")
	}
	// 归属是必填事实(naslo-gzhd):提交点必须指名主体——会话提交带主体
	// UID,系统提交显式记 SubjectSystem。空主体零行落库(fail-closed,
	// 不默认 SYSTEM 冒充系统:错归属会让属主读不到自己的行)。
	if n.Subject == "" {
		return Prepared{}, errs.E(errs.CodeSchemaInvalid,
			"operation: subject is required (principal UID or SYSTEM)", "field", "subject")
	}
	switch n.Danger {
	case "":
		n.Danger = DangerNormal
	case DangerNormal, DangerDangerous:
	default:
		return Prepared{}, errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("operation: danger %q is not NORMAL or DANGEROUS", n.Danger))
	}
	paramsCanonical, err := canonicalJSONText(n.Params)
	if err != nil {
		return Prepared{}, err
	}
	domains := n.Domains
	for _, d := range domains {
		if d == "" {
			return Prepared{}, errs.E(errs.CodeSchemaInvalid,
				"operation: conflict domains must be non-empty strings")
		}
	}
	if domains == nil {
		domains = []string{}
	}
	domainsJSON, err := json.Marshal(domains)
	if err != nil {
		return Prepared{}, fmt.Errorf("operation: encode conflict domains: %w", err)
	}
	requestHash, err := requestHashOf(n.Kind, n.Target, n.Danger, domains, paramsCanonical, n.Subject)
	if err != nil {
		return Prepared{}, err
	}
	return Prepared{
		Kind:            n.Kind,
		Target:          n.Target,
		Danger:          n.Danger,
		Domains:         domains,
		DomainsJSON:     string(domainsJSON),
		ParamsCanonical: paramsCanonical,
		RequestHash:     requestHash,
		IdempotencyKey:  n.IdempotencyKey,
		Subject:         n.Subject,
	}, nil
}

// LookupByIdempotencyKeyTx returns the operation bound to key inside the
// caller's transaction (ok=false when the key is absent; an empty key never
// binds). The replay judgement (request-hash comparison) stays with the
// caller — it is the caller's request that must match.
func LookupByIdempotencyKeyTx(ctx context.Context, tx *sql.Tx, key string) (Operation, bool, error) {
	if key == "" {
		return Operation{}, false, nil
	}
	row, err := opdb.New(tx).GetOperationByIdempotencyKey(ctx,
		sql.NullString{String: key, Valid: true})
	if errors.Is(err, sql.ErrNoRows) {
		return Operation{}, false, nil
	}
	if err != nil {
		return Operation{}, false, fmt.Errorf("operation: lookup idempotency key: %w", err)
	}
	out, err := mapRow(row)
	if err != nil {
		return Operation{}, false, err
	}
	return out, true, nil
}

// BlockerByKindAndTargetTx returns the id of the oldest non-terminal
// operation of kind holding target inside the caller's transaction
// (interrupted counts as a holder — occupancy outlives the unknown-result
// window, architecture.md §9). Empty string = no holder. This is the
// precise kind-scoped fence for domains that serialize a target through
// their own state; the generic Create fence (target + hierarchical domains)
// stays in Create.
func BlockerByKindAndTargetTx(ctx context.Context, tx *sql.Tx, kind, target string) (string, error) {
	ids, err := opdb.New(tx).ListOperationBlockerIDs(ctx, opdb.ListOperationBlockerIDsParams{
		Kind: kind, Target: target,
	})
	if err != nil {
		return "", fmt.Errorf("operation: scan blockers of %s/%s: %w", kind, target, err)
	}
	if len(ids) > 0 {
		return ids[0], nil
	}
	return "", nil
}

// InsertTx inserts a prepared operation into the caller's transaction and
// reads the row back before returning. state pins the inserted state:
// queued (runner-claimed; started_at NULL until the claim) or running (the
// domain drives execution synchronously after its authorization commits;
// started_at stamps the insert). Any other state is a programmer error.
// The confirm state follows the danger class exactly as Create always
// landed it: NORMAL → NOT_REQUIRED, DANGEROUS → PENDING (the DDL CHECK
// admits no third combination).
func InsertTx(ctx context.Context, tx *sql.Tx, p Prepared, state State) (Operation, error) {
	if state != StateQueued && state != StateRunning {
		return Operation{}, errs.E(errs.CodeInternal,
			fmt.Sprintf("operation: %q is not an insertable initial state", state))
	}
	confirm := ConfirmNotRequired
	if p.Danger == DangerDangerous {
		confirm = ConfirmPending
	}
	id := ids.NewUID("op-")
	now := jsonx.FormatTime(time.Now())
	var keyArg sql.NullString
	if p.IdempotencyKey != "" {
		keyArg = sql.NullString{String: p.IdempotencyKey, Valid: true}
	}
	var startedAt sql.NullString
	if state == StateRunning {
		startedAt = sql.NullString{String: now, Valid: true}
	}
	n, err := opdb.New(tx).InsertOperation(ctx, opdb.InsertOperationParams{
		ID:                  id,
		Kind:                p.Kind,
		Target:              p.Target,
		ConflictDomainsJson: p.DomainsJSON,
		ParamsJson:          p.ParamsCanonical,
		State:               string(state),
		Danger:              string(p.Danger),
		ConfirmState:        string(confirm),
		IdempotencyKey:      keyArg,
		RequestHash:         p.RequestHash,
		CreatedAt:           now,
		UpdatedAt:           now,
		StartedAt:           startedAt,
		Subject:             p.Subject,
	})
	if err != nil {
		return Operation{}, err
	}
	if n != 1 {
		return Operation{}, fmt.Errorf("operation: insert affected %d rows, want 1", n)
	}
	row, err := opdb.New(tx).GetOperationByID(ctx, id)
	if err != nil {
		return Operation{}, err
	}
	return mapRow(row)
}

// FinishTx is writeTerminal composed into a caller-owned transaction: one
// CAS from the pinned origin state to the terminal state, RowsAffected
// two-stage (won=false = the row moved concurrently, never an error), the
// settled row read back before returning. The caller owns the transaction
// boundary — the sync settlement lands business rows, the operation
// terminal and the phase audit in ONE commit.
func FinishTx(ctx context.Context, tx *sql.Tx, id string, from, to State, result json.RawMessage, message string) (Operation, bool, error) {
	if !to.Terminal() {
		return Operation{}, false, fmt.Errorf("operation: %q is not a terminal state", to)
	}
	if !legalTransition(from, to) {
		return Operation{}, false, fmt.Errorf("operation: finish %s→%s is not a legal transition", from, to)
	}
	resultNS, err := validJSONOrNull(result)
	if err != nil {
		return Operation{}, false, err
	}
	now := jsonx.FormatTime(time.Now())
	n, err := opdb.New(tx).WriteOperationTerminalCas(ctx, opdb.WriteOperationTerminalCasParams{
		ToState:      string(to),
		ResultJson:   resultNS,
		ErrorMessage: nullText(message),
		FinishedAt:   sql.NullString{String: now, Valid: true},
		UpdatedAt:    now,
		ID:           id,
		FromState:    string(from),
	})
	if err != nil {
		return Operation{}, false, fmt.Errorf("operation: finish %s: %w", id, err)
	}
	if n != 1 {
		return Operation{}, false, nil
	}
	row, err := opdb.New(tx).GetOperationByID(ctx, id)
	if err != nil {
		return Operation{}, false, err
	}
	out, err := mapRow(row)
	if err != nil {
		return Operation{}, false, err
	}
	return out, true, nil
}
