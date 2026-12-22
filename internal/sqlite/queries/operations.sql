-- naslo-3ny: sqlc query surface for the operations table (first store
-- switched to sqlc). This file is the ONLY hand-written SQL source for the
-- operation store's fixed queries; internal/operation maps the generated
-- rows into the domain shape and keeps no second production copy.
--
-- Gates (all automated):
--   - ASCII-only: internal/sqlite/queries_gate_test.go (sqlc v1.31.1
--     silently truncates generated SQL consts on multibyte input, proven by
--     pilot naslo-xkn; comments here are ASCII by design).
--   - Schema export + generated-code drift: make gen-check.
--   - The non-terminal IN-list literals below are pinned to the Go state
--     machine by internal/operation's generated-query gate (NX-0554: the
--     enumeration must cover every non-terminal class, never a hand-picked
--     subset).
--
-- Semantics kept from the hand-written predecessor (docs/lessons/persistence.md
-- section 3): every state-changing UPDATE is a CAS pinning the origin state,
-- so terminal rows have no reachable write path; :execrows returns
-- RowsAffected and the Go side keeps the two-stage discipline (0 rows =
-- lost race / refused, never success). 'null' literals and progress zeros
-- reproduce exactly the INSERT shape of operation.Store.Create.
--
-- Defect to remember when migrating the next store (found in naslo-3ny):
-- never mix sqlc.arg/sqlc.narg placeholders with anonymous "?" in ONE
-- statement. sqlc rewrites named args to ?N and SQLite numbers anonymous ?
-- as largest-seen+1 at parse time, so the anonymous ones shift/share
-- indices ("missing argument with index 8" at runtime, args silently bound
-- to wrong slots). WriteOperationTerminalCas below is all-named for exactly
-- this reason.

-- name: GetOperationByID :one
SELECT id, kind, target, conflict_domains_json, params_json, state, danger,
       confirm_state, progress_done, progress_total, result_json, error_message,
       idempotency_key, request_hash, revision, created_at, updated_at,
       started_at, finished_at, subject, claim_epoch
FROM operations
WHERE id = ?;

-- name: GetOperationByIdempotencyKey :one
SELECT id, kind, target, conflict_domains_json, params_json, state, danger,
       confirm_state, progress_done, progress_total, result_json, error_message,
       idempotency_key, request_hash, revision, created_at, updated_at,
       started_at, finished_at, subject, claim_epoch
FROM operations
WHERE idempotency_key = ?;

-- name: InsertOperation :execrows
INSERT INTO operations (
    id, kind, target, conflict_domains_json, params_json, state, danger, confirm_state,
    progress_done, progress_total, result_json, idempotency_key, request_hash, revision,
    created_at, updated_at, started_at, subject)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, 0, 0, 'null', ?, ?, 1, ?, ?, ?, ?);

-- name: ListOperationFences :many
SELECT id, target, conflict_domains_json
FROM operations
WHERE state IN ('queued', 'running', 'interrupted');

-- name: ListNonTerminalOperations :many
SELECT id, kind, target, conflict_domains_json, params_json, state, danger,
       confirm_state, progress_done, progress_total, result_json, error_message,
       idempotency_key, request_hash, revision, created_at, updated_at,
       started_at, finished_at, subject, claim_epoch
FROM operations
WHERE state IN ('queued', 'running', 'interrupted')
ORDER BY created_at, id;

-- name: ListOperationBlockerIDs :many
SELECT id FROM operations
WHERE state IN ('queued', 'running', 'interrupted') AND kind = ? AND target = ?
ORDER BY created_at, id;

-- name: PickClaimCandidateID :one
SELECT id FROM operations
WHERE state = 'queued' AND confirm_state IN ('NOT_REQUIRED', 'CONFIRMED')
ORDER BY created_at, id
LIMIT 1;

-- The claim is the ONLY writer of claim_epoch (naslo-ggxo): every queued to
-- running migration mints a new claim cycle, so terminal writers can pin the
-- cycle they own and lose by construction on a recycled row. All other
-- migrations and metadata writes (seal, requeue, confirm, progress) leave
-- claim_epoch untouched: same-cycle revision bumps must never break the pin.
-- name: ClaimQueuedOperation :execrows
UPDATE operations
SET state = 'running', started_at = ?, updated_at = ?, revision = revision + 1,
    claim_epoch = claim_epoch + 1
WHERE id = ? AND state = 'queued';

-- name: WriteOperationTerminalCas :execrows
UPDATE operations
SET state = sqlc.arg('to_state'),
    result_json = COALESCE(sqlc.narg('result_json'), result_json),
    error_message = COALESCE(sqlc.narg('error_message'), error_message),
    finished_at = sqlc.arg('finished_at'), updated_at = sqlc.arg('updated_at'),
    revision = revision + 1
WHERE id = sqlc.arg('id') AND state = sqlc.arg('from_state');

-- name: RequeueOperationCas :execrows
UPDATE operations
SET state = 'queued', started_at = NULL, finished_at = NULL, error_message = NULL,
    updated_at = ?, revision = revision + 1
WHERE id = ? AND state = ?;

-- name: InterruptOperationCas :execrows
UPDATE operations
SET state = 'interrupted', error_message = ?, updated_at = ?, revision = revision + 1
WHERE id = ? AND state = ?;

-- The terminal-state pin (naslo-zbkg): confirming a cancelled/succeeded/
-- failed row must match ZERO rows. Pinning only confirm_state='PENDING'
-- let a cancelled PENDING row flip to CONFIRMED with a revision bump, a
-- reachable write path onto a terminal row, contradicting the CAS contract
-- above ("terminal rows have no reachable write path").
-- name: ConfirmOperation :execrows
UPDATE operations
SET confirm_state = 'CONFIRMED', revision = revision + 1, updated_at = ?
WHERE id = ? AND confirm_state = 'PENDING'
  AND state NOT IN ('succeeded', 'failed', 'cancelled');

-- name: SetOperationProgress :execrows
UPDATE operations
SET progress_done = ?, progress_total = ?, revision = revision + 1, updated_at = ?
WHERE id = ? AND state = 'running' AND claim_epoch = ?;

-- name: ListOperationPage :many
SELECT id, kind, target, conflict_domains_json, params_json, state, danger,
       confirm_state, progress_done, progress_total, result_json, error_message,
       idempotency_key, request_hash, revision, created_at, updated_at,
       started_at, finished_at, subject, claim_epoch
FROM operations
WHERE (sqlc.arg('kind') = '' OR kind = sqlc.arg('kind'))
  AND (sqlc.arg('state') = '' OR state = sqlc.arg('state'))
  AND (sqlc.arg('subject') = '' OR subject = sqlc.arg('subject'))
  AND (sqlc.arg('after_created_at') = '' OR created_at < sqlc.arg('after_created_at')
       OR (created_at = sqlc.arg('after_created_at') AND id < sqlc.arg('after_id')))
ORDER BY created_at DESC, id DESC
LIMIT sqlc.arg('page_limit');
