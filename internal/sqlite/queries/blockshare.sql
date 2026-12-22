-- Blockshare record store queries (naslo-5rqx): one row per target record
-- (destroyed tombstones included). The LUN/ACL sets travel as canonical JSON
-- arrays, so one verb snapshot is one single-row write with a single
-- RowsAffected verdict. The name UNIQUE carries the "backend names are never
-- reused" promise at the schema layer (tombstone rows keep occupying the
-- name); a violating upsert is classified by sqlite.MapUnique on the domain
-- side.

-- name: UpsertBlockshareTarget :execrows
INSERT INTO blockshare_targets (
    id, name, state, luns_json, acls_json, created_at, updated_at
)
VALUES (
    sqlc.arg('id'), sqlc.arg('name'), sqlc.arg('state'),
    sqlc.arg('luns_json'), sqlc.arg('acls_json'),
    sqlc.arg('created_at'), sqlc.arg('updated_at')
)
ON CONFLICT (id) DO UPDATE SET
    state = excluded.state,
    luns_json = excluded.luns_json,
    acls_json = excluded.acls_json,
    updated_at = excluded.updated_at;

-- name: ListBlockshareTargets :many
SELECT id, name, state, luns_json, acls_json, created_at, updated_at
FROM blockshare_targets
ORDER BY created_at, id;
