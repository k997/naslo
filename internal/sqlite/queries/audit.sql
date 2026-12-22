-- Audit queries (naslo-ix90). Fixed statements for the audit store live here.
-- Optional filters use static predicates so sqlc owns the complete query.

-- name: InsertAuditEvent :execrows
INSERT INTO audit_events (
    id, at, source, actor_id, action, result, target, details_json, created_at
)
VALUES (
    sqlc.arg('id'), sqlc.arg('at'), sqlc.arg('source'), sqlc.narg('actor_id'),
    sqlc.arg('action'), sqlc.arg('result'), sqlc.arg('target'),
    sqlc.arg('details_json'), sqlc.arg('created_at')
);

-- name: ListAuditEvents :many
SELECT id, at, source, COALESCE(actor_id, '') AS actor_id, action, target,
       result, details_json, created_at
FROM audit_events
WHERE (sqlc.arg('from_at') = '' OR at >= sqlc.arg('from_at'))
  AND (sqlc.arg('to_at') = '' OR at <= sqlc.arg('to_at'))
  AND (sqlc.arg('action') = '' OR action = sqlc.arg('action'))
  AND (sqlc.arg('source') = '' OR source = sqlc.arg('source'))
  AND (sqlc.arg('result') = '' OR result = sqlc.arg('result'))
  AND (sqlc.arg('after_at') = '' OR at > sqlc.arg('after_at')
       OR (at = sqlc.arg('after_at') AND id > sqlc.arg('after_id')))
ORDER BY at, id
LIMIT sqlc.arg('page_limit');
