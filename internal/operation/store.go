package operation

// operations 单表持久化(迁移 v004):所有写走 sqlite 单写入口 Mutate,
// 状态迁移全部是 UPDATE ... WHERE id=? AND state=<期望> 的 CAS +
// RowsAffected 两段式(docs/lessons/persistence.md §3)。终态不可变做进
// SQL:每条迁移 CAS 钉死出发态,终态行没有可达的写路径——cancel 与
// handler 终态的竞态由此收敛为"先落库的终态赢,输家零行、绝不覆盖"。
// 幂等重放先于占用检查(architecture.md §9);同 key 同请求返回既有
// 操作,同 key 异请求 typed IDEMPOTENCY_KEY_REUSED。
//
// SQL 来源(naslo-3ny):本 store 的全部固定查询由 sqlc 生成
// (internal/sqlite/queries/operations.sql 是唯一手写 SQL 源,生成物在
// internal/sqlite/opdb/,漂移门 make gen-check)。手写 SQL/Scan 不再保留
// 生产副本;本文件保留的是:业务校验、行→domain 映射(mapRow,逐列显式)、
// CAS 行数两段式与 typed 错误语义。写面 opdb.New(tx) 直接吃 Mutate 回调的
// *sql.Tx;读面经 sqlite.ReadOnly 适配(查询转发、写拒绝),读池不可写
// 保证不回退。

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"naslo/internal/errs"
	"naslo/internal/jsonx"
	"naslo/internal/sqlite"
	"naslo/internal/sqlite/opdb"
)

// SubjectSystem is the subject word for system-submitted operations
// (schedule/boot/domain-self-driven paths): the submitter is not a session
// principal. Principal UIDs are minted by ids.NewUID with a type prefix
// (usr- and friends), so the literal never collides with a real subject
// (v064 migration contract).
const SubjectSystem = "SYSTEM"

// New describes one operation submission. Params is opaque business JSON
// the framework stores verbatim (canonicalized, never interpreted).
// IdempotencyKey is optional; empty means "no key" (stored NULL).
// Subject is required (naslo-gzhd): the submitting principal UID, or
// SubjectSystem for system-submitted rows. It rides the request hash — the
// same key submitted under a different subject is a different request
// (IDEMPOTENCY_KEY_REUSED), never a replay into another principal's row.
type New struct {
	Kind           string
	Target         string
	Domains        []string
	Params         json.RawMessage
	Danger         Danger // zero value = DangerNormal
	IdempotencyKey string
	Subject        string
}

// Operation is one operations row as persisted.
type Operation struct {
	ID             string
	Kind           string
	Target         string
	Domains        []string
	Params         json.RawMessage
	State          State
	Danger         Danger
	Confirm        ConfirmState
	ProgressDone   int64
	ProgressTotal  int64
	Result         json.RawMessage
	ErrorMessage   string
	IdempotencyKey string
	RequestHash    string
	Revision       int64
	// ClaimEpoch is the row's claim-cycle identity (naslo-ggxo): how many
	// times ClaimQueuedOperation has moved this row queued→running. Only the
	// claim migration advances it — every other migration and metadata write
	// (seal, requeue, confirm, progress) leaves it untouched — so all writes
	// of ONE claimed cycle share the epoch no matter how far revision moved,
	// and a recycled row's new cycle is always epoch+1. Captured inside the
	// claim transaction; the runner pins its terminal writes to it.
	ClaimEpoch int64
	CreatedAt  string
	UpdatedAt  string
	StartedAt  string
	FinishedAt string
	Subject    string
}

// FromGenerated transfers one generated opdb row into the domain shape for
// callers outside the package (the sync domain reads resolve operations by
// idempotency key through its own read pool). It is mapRow verbatim — the
// column-by-column mapping has exactly one definition.
func FromGenerated(r opdb.Operation) (Operation, error) { return mapRow(r) }

// mapRow transfers one generated row into the domain shape, column by
// column (naslo-3ny acceptance: the mapping is explicit and reviewable).
// NULLable columns collapse to "" exactly as the former hand-written scan
// did (persistence.md §3: NULL is "not yet happened", never a silent
// value); JSON columns are parsed or carried as RawMessage; the state /
// danger / confirm words are cast to the domain types — the DDL CHECK in
// migration v004 guarantees only vocabulary words reach these casts.
func mapRow(r opdb.Operation) (Operation, error) {
	domains, err := parseDomains(r.ID, r.ConflictDomainsJson)
	if err != nil {
		return Operation{}, err
	}
	return Operation{
		ID:             r.ID,
		Kind:           r.Kind,
		Target:         r.Target,
		Domains:        domains,
		Params:         json.RawMessage(r.ParamsJson),
		State:          State(r.State),
		Danger:         Danger(r.Danger),
		Confirm:        ConfirmState(r.ConfirmState),
		ProgressDone:   r.ProgressDone,
		ProgressTotal:  r.ProgressTotal,
		Result:         json.RawMessage(r.ResultJson),
		ErrorMessage:   r.ErrorMessage.String,
		IdempotencyKey: r.IdempotencyKey.String,
		RequestHash:    r.RequestHash,
		Revision:       r.Revision,
		ClaimEpoch:     r.ClaimEpoch,
		CreatedAt:      r.CreatedAt,
		UpdatedAt:      r.UpdatedAt,
		StartedAt:      r.StartedAt.String,
		FinishedAt:     r.FinishedAt.String,
		Subject:        r.Subject,
	}, nil
}

// parseDomains decodes conflict_domains_json into the []string the
// hierarchical fence matcher consumes (matching itself is pure Go,
// domain.go; the DDL stores a JSON array and CHECKs its shape).
func parseDomains(rowID, raw string) ([]string, error) {
	if raw == "" {
		return nil, nil
	}
	var domains []string
	if err := json.Unmarshal([]byte(raw), &domains); err != nil {
		return nil, fmt.Errorf("operation %s: conflict_domains_json is not a string array: %w", rowID, err)
	}
	return domains, nil
}

// Store is the durable face of the operations table. All methods are safe
// for concurrent use; writes serialize through the sqlite write pool.
type Store struct {
	db *sqlite.DB
}

// ConfirmationHook records a domain-specific fact in the same database
// transaction as the PENDING→CONFIRMED CAS. It runs only for the request that
// wins that transition; replays receive the stored operation without invoking
// the hook.
type ConfirmationHook func(ctx context.Context, tx *sql.Tx, op Operation) error

// NewStore wraps an opened control database.
func NewStore(db *sqlite.DB) *Store { return &Store{db: db} }

// canonicalJSONText canonicalizes raw params JSON: decoded with json.Number
// and re-encoded via jsonx (semantically equal bodies hash equal — replay
// judgement never compares byte order or number word form: jsonx normalizes
// json.Number to one exact decimal, so 1e2 ≡ 100 and 1.0 ≡ 1.00 — naslo-g22d;
// lessons/operations.md §3).
func canonicalJSONText(raw json.RawMessage) (string, error) {
	if len(bytes.TrimSpace(raw)) == 0 {
		return "null", nil
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return "", errs.E(errs.CodeSchemaInvalid, "operation: params is not valid JSON")
	}
	b, err := jsonx.CanonicalJSON(v)
	if err != nil {
		return "", fmt.Errorf("operation: canonicalize params: %w", err)
	}
	return string(b), nil
}

// requestHashOf is the semantic request signature of a submission:
// sha256 over the canonical JSON of {kind, target, danger, domains, params,
// subject}. Danger rides in the signature(2026-10-05 审查裁决):同键同参但
// NORMAL/DANGEROUS 不同的两次提交不是重放——危险位是被授权语义的
// 一部分,重放不得替调用方"升级"或"降级"它。Subject 同理(naslo-gzhd):
// 同键同参但提交主体不同的两次提交不是重放——重放答案不得把一个
// 主体的行交给另一个主体。
func requestHashOf(kind, target string, danger Danger, domains []string, paramsCanonical, subject string) (string, error) {
	d := domains
	if d == nil {
		d = []string{}
	}
	b, err := jsonx.CanonicalJSON(struct {
		Kind    string          `json:"kind"`
		Target  string          `json:"target"`
		Danger  Danger          `json:"danger"`
		Domains []string        `json:"domains"`
		Params  json.RawMessage `json:"params"`
		Subject string          `json:"subject"`
	}{kind, target, danger, d, json.RawMessage(paramsCanonical), subject})
	if err != nil {
		return "", fmt.Errorf("operation: canonicalize request: %w", err)
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:]), nil
}

// Create submits a new operation. It enforces, in one write transaction:
// (1) idempotency replay (same key + semantically-equal request returns
// the existing operation; same key + different request is
// IDEMPOTENCY_KEY_REUSED); (2) the occupancy fence — a non-terminal
// operation holding the same target or an intersecting conflict domain
// makes the creation fail with typed OPERATION_IN_PROGRESS naming the
// blocker (never silent queueing, lessons/operations.md §3); (3) the
// insert: queued, progress zeroed, result 'null', DANGEROUS parked with
// confirm_state PENDING.
//
// The transaction core is the composable seam (tx.go): PrepareNew before
// the transaction, LookupByIdempotencyKeyTx + findConflict + InsertTx(queued)
// inside it — domains that must land creation and a phase audit in THEIR
// own transaction compose the same primitives, never a second copy.
func (s *Store) Create(ctx context.Context, n New) (Operation, error) {
	p, err := PrepareNew(n)
	if err != nil {
		return Operation{}, err
	}

	var out Operation
	err = s.db.Mutate(ctx, func(tx *sql.Tx) error {
		// Idempotency replay precedes the occupancy fence (§9).
		if existing, ok, err := LookupByIdempotencyKeyTx(ctx, tx, p.IdempotencyKey); err != nil {
			return err
		} else if ok {
			if existing.RequestHash != p.RequestHash {
				return errs.E(errs.CodeIdempotencyKeyReused,
					fmt.Sprintf("idempotency key %q was already used for a different operation request",
						p.IdempotencyKey),
					"operation", existing.ID)
			}
			out = existing
			return nil
		}

		blocker, err := findConflict(ctx, tx, p.Target, p.Domains)
		if err != nil {
			return err
		}
		if blocker != "" {
			return errs.E(errs.CodeOperationInProgress,
				fmt.Sprintf("target %q is already held by a non-terminal operation", p.Target),
				"operation", blocker)
		}

		op, err := InsertTx(ctx, tx, p, StateQueued)
		if err != nil {
			return sqlite.MapUnique(err,
				fmt.Sprintf("idempotency key %q already has an operation", p.IdempotencyKey))
		}
		out = op
		return nil
	})
	if err != nil {
		return Operation{}, err
	}
	return out, nil
}

// findConflict returns the id of a non-terminal operation that holds the
// target (equality fence) or intersects the domains (hierarchical fence).
// interrupted counts as a holder: the query's IN-list is every
// NonTerminalStates() word (gated by gengates_test.go, NX-0554).
func findConflict(ctx context.Context, tx *sql.Tx, target string, domains []string) (string, error) {
	rows, err := opdb.New(tx).ListOperationFences(ctx)
	if err != nil {
		return "", fmt.Errorf("operation: scan active operations: %w", err)
	}
	for _, r := range rows {
		if r.Target == target {
			return r.ID, nil
		}
		existing, err := parseDomains(r.ID, r.ConflictDomainsJson)
		if err != nil {
			return "", err
		}
		if domainsIntersect(domains, existing) {
			return r.ID, nil
		}
	}
	return "", nil
}

// Get loads one operation by id.
func (s *Store) Get(ctx context.Context, id string) (Operation, error) {
	var out Operation
	err := s.db.Read(ctx, func(q sqlite.Querier) error {
		row, err := opdb.New(sqlite.ReadOnly{Querier: q}).GetOperationByID(ctx, id)
		if err != nil {
			return err
		}
		out, err = mapRow(row)
		return err
	})
	if errors.Is(err, sql.ErrNoRows) {
		return Operation{}, errs.E(errs.CodeNotFound, "operation "+id+" not found")
	}
	if err != nil {
		return Operation{}, err
	}
	return out, nil
}

// FindByIdempotencyKey loads the durable operation bound to key. An empty
// key never binds; absent rows return ok=false. This read-side seam lets a
// transport surface reconnect to an accepted operation before it re-runs
// plan derivation, whose observations may have changed after execution.
func (s *Store) FindByIdempotencyKey(ctx context.Context, key string) (Operation, bool, error) {
	if key == "" {
		return Operation{}, false, nil
	}
	var out Operation
	err := s.db.Read(ctx, func(q sqlite.Querier) error {
		row, err := opdb.New(sqlite.ReadOnly{Querier: q}).GetOperationByIdempotencyKey(ctx,
			sql.NullString{String: key, Valid: true})
		if err != nil {
			return err
		}
		out, err = mapRow(row)
		return err
	})
	if errors.Is(err, sql.ErrNoRows) {
		return Operation{}, false, nil
	}
	if err != nil {
		return Operation{}, false, fmt.Errorf("operation: lookup idempotency key: %w", err)
	}
	return out, true, nil
}

// ListNonTerminal returns every operation in a non-terminal state — the
// enumeration boot reconciliation walks (NX-0554: all three classes; the
// IN-list lives in the generated query and is gated against
// NonTerminalStates() by gengates_test.go).
func (s *Store) ListNonTerminal(ctx context.Context) ([]Operation, error) {
	var out []Operation
	err := s.db.Read(ctx, func(q sqlite.Querier) error {
		rows, err := opdb.New(sqlite.ReadOnly{Querier: q}).ListNonTerminalOperations(ctx)
		if err != nil {
			return fmt.Errorf("operation: list non-terminal: %w", err)
		}
		for _, r := range rows {
			op, err := mapRow(r)
			if err != nil {
				return err
			}
			out = append(out, op)
		}
		return nil
	})
	return out, err
}

// claimNext CAS-claims the oldest dispatchable queued operation (state
// 'queued' AND confirm_state NOT_REQUIRED/CONFIRMED — a DANGEROUS
// operation parked PENDING is refused dispatch until Confirm). RowsAffected
// two-stage: 0 rows means another claimer won, not an error.
//
// register (nil = none) is invoked inside the claim transaction, after the
// queued→running CAS committed in-tx and before the transaction commits:
// the runner uses it to record the flight's cancel entry BEFORE the row
// becomes visible to readers as 'running'. A caller-side map write after
// claimNext returns cannot close this window — the commit is the visibility
// point, and under scheduling pressure the gap between commit and map write
// let a concurrent Cancel see a running row with no registered flight
// (spurious OPERATION_UNCERTAIN). On rollback (error, or the CAS lost) the
// callback's effect must be undone by the caller: the row never became
// running, so a stale flight entry would intercept queued-path cancels.
func (s *Store) claimNext(ctx context.Context, register func(id string)) (Operation, bool, error) {
	var out Operation
	var claimed bool
	now := jsonx.FormatTime(time.Now())
	err := s.db.Mutate(ctx, func(tx *sql.Tx) error {
		q := opdb.New(tx)
		id, err := q.PickClaimCandidateID(ctx)
		if errors.Is(err, sql.ErrNoRows) {
			return nil // queue empty
		}
		if err != nil {
			return fmt.Errorf("operation: pick claim candidate: %w", err)
		}
		n, err := q.ClaimQueuedOperation(ctx, opdb.ClaimQueuedOperationParams{
			StartedAt: sql.NullString{String: now, Valid: true},
			UpdatedAt: now,
			ID:        id,
		})
		if err != nil {
			return fmt.Errorf("operation: claim %s: %w", id, err)
		}
		if n != 1 {
			return nil // lost the claim race
		}
		if register != nil {
			register(id)
		}
		row, err := q.GetOperationByID(ctx, id)
		if err != nil {
			return err
		}
		out, err = mapRow(row)
		if err != nil {
			return err
		}
		claimed = true
		return nil
	})
	return out, claimed, err
}

// FinishFromRunningAtClaimEpoch writes a terminal state over a running
// operation, pinned to the WRITER'S claim cycle: `claimEpoch` is the row's
// claim_epoch captured when this process claimed the operation, and the CAS
// commits only while the row is still IN that cycle. The CAS is the
// cancel-vs-handler race arbiter: first committed terminal wins
// (RowsAffected==1), every later writer gets 0 rows and must not overwrite.
// result nil keeps the existing result_json; message "" keeps the existing
// error_message — cancellation never zeroes proven progress (architecture.md
// §9 已发生的部分不清零). A state-only CAS cannot tell cycles apart: a
// handler that seals its row interrupted (结果不明) and then returns still
// owes the runner one late terminal write — if re-observation settles the row
// back to queued and the claim loop re-dispatches it before that late write
// commits, the recycled row is `running` AGAIN and the dead cycle's terminal
// lands on the live cycle, refusing the real terminal and reporting the dead
// cycle's message (naslo-ggxo). The epoch pin makes the late write lose on
// the recycled row by construction: the re-claim is the ONLY claim_epoch
// writer, so a new cycle is always epoch+1. Pinning the epoch — not the
// revision — is what keeps same-cycle writers honest: progress reports,
// confirms and the seal itself all bump revision mid-cycle, and the previous
// revision-pinning draft refused those live cycles' real terminals
// (restore/external rows wedged running, naslo-ggxo regression, reproduced).
// Read + CAS inside ONE write transaction — single-writer SQLite makes the
// pair atomic (cancelAbandonInterrupted 同形).
func (s *Store) FinishFromRunningAtClaimEpoch(ctx context.Context, id string, claimEpoch int64, to State, result json.RawMessage, message string) (Operation, bool, error) {
	if !to.Terminal() {
		return Operation{}, false, fmt.Errorf("operation: %q is not a terminal state", to)
	}
	var out Operation
	var won bool
	err := s.db.Mutate(ctx, func(tx *sql.Tx) error {
		row, err := opdb.New(tx).GetOperationByID(ctx, id)
		if errors.Is(err, sql.ErrNoRows) {
			return errs.E(errs.CodeNotFound, "operation "+id+" not found")
		}
		if err != nil {
			return fmt.Errorf("operation: finish %s: %w", id, err)
		}
		if row.ClaimEpoch != claimEpoch {
			return nil // the claimed cycle no longer owns this row: refuse
		}
		out, won, err = FinishTx(ctx, tx, id, StateRunning, to, result, message)
		return err
	})
	return out, won, err
}

// CancelFrom CAS-cancels a queued/interrupted operation from its current
// (non-terminal) state: cancellation of what can complete on the spot
// completes on the spot — no CANCELLING intermediate (state.go). Rows
// affected 0 means the row moved concurrently; the caller re-reads.
//
// From interrupted the abandonment is composed, not replaced: the row's
// error_message is the result-unknown forensic note (boot reconciliation's
// "process died … result unknown" word shape), and the abandonment word is
// appended onto it in the same transaction as the CAS — the note is never
// overwritten in place (naslo-z8y2).
func (s *Store) CancelFrom(ctx context.Context, id string, from State, reason string) (Operation, bool, error) {
	if from.Terminal() {
		return Operation{}, false, fmt.Errorf("operation: terminal state %q cannot be cancelled from", from)
	}
	if from == StateInterrupted {
		return s.cancelAbandonInterrupted(ctx, id, reason)
	}
	return s.writeTerminal(ctx, id, from, StateCancelled, sql.NullString{}, nullText(reason), "cancel")
}

// cancelAbandonInterrupted is the interrupted→cancelled leg of CancelFrom.
// It reads the row's existing forensic note inside the CAS transaction,
// composes the abandonment word onto it, and lands the terminal through the
// same FinishTx CAS every other terminal write uses. The CAS still pins the
// interrupted origin state: a row that moved between the read and the write
// matches 0 rows and reports won=false — never an overwrite.
func (s *Store) cancelAbandonInterrupted(ctx context.Context, id string, reason string) (Operation, bool, error) {
	var out Operation
	var won bool
	err := s.db.Mutate(ctx, func(tx *sql.Tx) error {
		row, err := opdb.New(tx).GetOperationByID(ctx, id)
		if errors.Is(err, sql.ErrNoRows) {
			return errs.E(errs.CodeNotFound, "operation "+id+" not found")
		}
		if err != nil {
			return fmt.Errorf("operation: cancel %s: %w", id, err)
		}
		op, err := mapRow(row)
		if err != nil {
			return err
		}
		out, won, err = FinishTx(ctx, tx, id, StateInterrupted, StateCancelled, nil,
			abandonInterruptedNote(op.ErrorMessage, reason))
		return err
	})
	return out, won, err
}

// abandonInterruptedNote composes the cancelled error_message of an
// interrupted row: the abandonment word, the result-unknown marker (once
// abandoned, the interrupted window's outcome stays unknown forever — the
// UNCERTAIN word form rides the row), and the original forensic note
// verbatim (naslo-z8y2: 放弃决策与结果未知取证同列,后者不被抹去).
func abandonInterruptedNote(note, reason string) string {
	composed := "abandoned while interrupted; outcome of the interrupted window remains unknown"
	if reason != "" {
		composed = reason + "; " + composed
	}
	if note != "" {
		composed += "; earlier: " + note
	}
	return composed
}

// SettleFromInterrupted CAS-settles an interrupted operation to
// succeeded/failed from re-observation evidence (the interrupted exit).
func (s *Store) SettleFromInterrupted(ctx context.Context, id string, to State, result json.RawMessage, message string) (Operation, bool, error) {
	if to != StateSucceeded && to != StateFailed {
		return Operation{}, false, fmt.Errorf("operation: settle target %q is not a settlement state", to)
	}
	resultNS, err := validJSONOrNull(result)
	if err != nil {
		return Operation{}, false, err
	}
	return s.writeTerminal(ctx, id, StateInterrupted, to, resultNS, nullText(message), "settle")
}

// validJSONOrNull converts a result payload into the generated query's
// nullable TEXT parameter: empty/nil means "keep the existing result_json"
// (the SQL COALESCEs), non-empty must be valid JSON.
func validJSONOrNull(result json.RawMessage) (sql.NullString, error) {
	if len(result) == 0 {
		return sql.NullString{}, nil
	}
	if !json.Valid(result) {
		return sql.NullString{}, fmt.Errorf("operation: result is not valid JSON")
	}
	return sql.NullString{String: string(result), Valid: true}, nil
}

// nullText converts an optional note into the generated query's nullable
// TEXT parameter: "" means "keep the existing error_message" (COALESCE),
// anything else is written verbatim.
func nullText(message string) sql.NullString {
	return sql.NullString{String: message, Valid: message != ""}
}

// writeTerminal is the shared terminal CAS: UPDATE ... SET state=<to> ...
// WHERE id=? AND state=<from>, RowsAffected two-stage. The WHERE clause
// pins the origin state, so terminal rows are immutable by construction —
// "终态不可变做进 SQL" (persistence.md §3). The composed form (FinishTx,
// tx.go) lets a domain land the terminal inside its own settlement
// transaction; this wrapper owns the standalone transaction shape.
func (s *Store) writeTerminal(ctx context.Context, id string, from, to State, resultNS, messageNS sql.NullString, opName string) (Operation, bool, error) {
	if !legalTransition(from, to) {
		return Operation{}, false, fmt.Errorf("operation: %s %s→%s is not a legal transition", opName, from, to)
	}
	var result json.RawMessage
	if resultNS.Valid {
		result = json.RawMessage(resultNS.String)
	}
	var out Operation
	var won bool
	err := s.db.Mutate(ctx, func(tx *sql.Tx) error {
		var err error
		out, won, err = FinishTx(ctx, tx, id, from, to, result, messageNS.String)
		return err
	})
	return out, won, err
}

// RequeueFrom CAS re-queues a running/interrupted operation (boot recovery
// of a declared-safe kind; interrupted re-run by recovery declaration).
// The new cycle starts clean: started/finished cleared, error note cleared.
func (s *Store) RequeueFrom(ctx context.Context, id string, from State) (Operation, bool, error) {
	if !legalTransition(from, StateQueued) {
		return Operation{}, false, fmt.Errorf("operation: requeue %s→queued is not a legal transition", from)
	}
	now := jsonx.FormatTime(time.Now())
	var out Operation
	var won bool
	err := s.db.Mutate(ctx, func(tx *sql.Tx) error {
		q := opdb.New(tx)
		n, err := q.RequeueOperationCas(ctx, opdb.RequeueOperationCasParams{
			UpdatedAt: now,
			ID:        id,
			State:     string(from),
		})
		if err != nil {
			return fmt.Errorf("operation: requeue %s: %w", id, err)
		}
		if n != 1 {
			return nil
		}
		row, err := q.GetOperationByID(ctx, id)
		if err != nil {
			return err
		}
		out, err = mapRow(row)
		if err != nil {
			return err
		}
		won = true
		return nil
	})
	return out, won, err
}

// InterruptFrom CAS-seals a queued/running operation as interrupted (boot:
// unregistered kind can never execute; running without a recovery
// declaration is result-unknown). interrupted keeps its occupancy.
func (s *Store) InterruptFrom(ctx context.Context, id string, from State, note string) (Operation, bool, error) {
	if !legalTransition(from, StateInterrupted) {
		return Operation{}, false, fmt.Errorf("operation: interrupt %s is not a legal transition", from)
	}
	now := jsonx.FormatTime(time.Now())
	var out Operation
	var won bool
	err := s.db.Mutate(ctx, func(tx *sql.Tx) error {
		q := opdb.New(tx)
		n, err := q.InterruptOperationCas(ctx, opdb.InterruptOperationCasParams{
			ErrorMessage: sql.NullString{String: note, Valid: true},
			UpdatedAt:    now,
			ID:           id,
			State:        string(from),
		})
		if err != nil {
			return fmt.Errorf("operation: interrupt %s: %w", id, err)
		}
		if n != 1 {
			return nil
		}
		row, err := q.GetOperationByID(ctx, id)
		if err != nil {
			return err
		}
		out, err = mapRow(row)
		if err != nil {
			return err
		}
		won = true
		return nil
	})
	return out, won, err
}

// InterruptRunningAtClaimEpoch is InterruptFrom(running) pinned to the
// writer's claim cycle: the CAS commits only while the row's claim_epoch is
// still `claimEpoch` (the stale-cycle refusal of
// FinishFromRunningAtClaimEpoch, naslo-ggxo). The runner's shutdown seal and
// the unregistered-kind seal write with the epoch captured at claim time, so
// neither can land on a row that re-observation recycled into a newer cycle
// while the write was in flight — while same-cycle revision bumps (progress,
// confirm) never break the pin.
func (s *Store) InterruptRunningAtClaimEpoch(ctx context.Context, id string, claimEpoch int64, note string) (Operation, bool, error) {
	var out Operation
	var won bool
	err := s.db.Mutate(ctx, func(tx *sql.Tx) error {
		q := opdb.New(tx)
		row, err := q.GetOperationByID(ctx, id)
		if errors.Is(err, sql.ErrNoRows) {
			return errs.E(errs.CodeNotFound, "operation "+id+" not found")
		}
		if err != nil {
			return fmt.Errorf("operation: interrupt %s: %w", id, err)
		}
		if row.ClaimEpoch != claimEpoch {
			return nil // the claimed cycle no longer owns this row: refuse
		}
		n, err := q.InterruptOperationCas(ctx, opdb.InterruptOperationCasParams{
			ErrorMessage: sql.NullString{String: note, Valid: true},
			UpdatedAt:    jsonx.FormatTime(time.Now()),
			ID:           id,
			State:        string(StateRunning),
		})
		if err != nil {
			return fmt.Errorf("operation: interrupt %s: %w", id, err)
		}
		if n != 1 {
			return nil
		}
		fresh, err := q.GetOperationByID(ctx, id)
		if err != nil {
			return err
		}
		out, err = mapRow(fresh)
		if err != nil {
			return err
		}
		won = true
		return nil
	})
	return out, won, err
}

// Confirm CAS-records the confirmation fact of a DANGEROUS operation:
// confirm_state PENDING→CONFIRMED, the same update bumps revision. It
// deliberately does not touch state: the operation leaves queued through
// the runner's claim, and Confirm is the trigger that makes the runner
// wake (the approval path and the execution path land as one change —
// NX-0501 接线断层 discipline lives in the Runner, not in a second
// state machine here).
func (s *Store) Confirm(ctx context.Context, id string) (Operation, bool, error) {
	return s.ConfirmWith(ctx, id, nil)
}

// ConfirmWith is Confirm plus an optional same-transaction hook for the
// first successful confirmation. A hook error rolls the confirmation CAS
// back, so the dangerous operation remains pending and undispatched.
func (s *Store) ConfirmWith(ctx context.Context, id string, hook ConfirmationHook) (Operation, bool, error) {
	now := jsonx.FormatTime(time.Now())
	var out Operation
	var changed bool
	err := s.db.Mutate(ctx, func(tx *sql.Tx) error {
		q := opdb.New(tx)
		n, err := q.ConfirmOperation(ctx, opdb.ConfirmOperationParams{
			UpdatedAt: now,
			ID:        id,
		})
		if err != nil {
			return fmt.Errorf("operation: confirm %s: %w", id, err)
		}
		changed = n == 1
		row, err := q.GetOperationByID(ctx, id)
		if errors.Is(err, sql.ErrNoRows) {
			return errs.E(errs.CodeNotFound, "operation "+id+" not found")
		}
		if err != nil {
			return err
		}
		out, err = mapRow(row)
		if err != nil {
			return err
		}
		if changed && hook != nil {
			if out.State.Terminal() || out.Confirm != ConfirmConfirmed {
				return errs.E(errs.CodeDependencyBlocked,
					"operation "+id+" cannot be confirmed in its observed state")
			}
			if err := hook(ctx, tx, out); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return Operation{}, false, err
	}
	return out, changed, err
}

// SetProgress records handler progress, CAS-gated to state='running' AND the
// writer's claim epoch (naslo-t9rc): progress belongs to the executing cycle,
// and terminal rows are immutable. The epoch pin is the same construction as
// FinishFromRunningAtClaimEpoch (naslo-ggxo): after seal→settle(queued)→
// re-claim the recycled row is running AGAIN in epoch+1, so a state-only CAS
// could not tell the cycles apart and the dead cycle's late progress landed
// on the live one. `claimEpoch` is the row's claim_epoch captured when this
// handler's cycle claimed the operation (Operation.ClaimEpoch).
func (s *Store) SetProgress(ctx context.Context, id string, claimEpoch, done, total int64) (bool, error) {
	if done < 0 || total < 0 {
		return false, errs.E(errs.CodeSchemaInvalid, "operation: progress counts must be non-negative")
	}
	now := jsonx.FormatTime(time.Now())
	var won bool
	err := s.db.Mutate(ctx, func(tx *sql.Tx) error {
		n, err := opdb.New(tx).SetOperationProgress(ctx, opdb.SetOperationProgressParams{
			ProgressDone:  done,
			ProgressTotal: total,
			UpdatedAt:     now,
			ID:            id,
			ClaimEpoch:    claimEpoch,
		})
		if err != nil {
			return fmt.Errorf("operation: progress %s: %w", id, err)
		}
		won = n == 1
		return nil
	})
	return won, err
}
