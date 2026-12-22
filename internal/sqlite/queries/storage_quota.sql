-- name: StorageGetActiveSharedFolderSpace :one
SELECT space_id
FROM shared_folders
WHERE id = sqlc.arg('folder_uid') AND status = 'Active';

-- name: StorageCountActiveUserPrincipal :one
SELECT count(*)
FROM principals
WHERE id = sqlc.arg('principal_uid') AND type = 'USER' AND state = 'ACTIVE';

-- name: StorageInsertQuotaLimit :execrows
INSERT INTO quota_limits (id, layer, subject_uid, scope_uid, limit_bytes,
                          entity_version, created_at, updated_at)
VALUES (sqlc.arg('id'), sqlc.arg('layer'), sqlc.arg('subject_uid'), sqlc.arg('scope_uid'),
        sqlc.arg('limit_bytes'), 1, sqlc.arg('created_at'), sqlc.arg('updated_at'));

-- name: StorageUpdateQuotaLimitCAS :execrows
UPDATE quota_limits
SET limit_bytes = sqlc.arg('limit_bytes'),
    entity_version = entity_version + 1,
    updated_at = sqlc.arg('updated_at')
WHERE layer = sqlc.arg('layer')
  AND subject_uid = sqlc.arg('subject_uid')
  AND scope_uid = sqlc.arg('scope_uid')
  AND entity_version = sqlc.arg('expected_version');

-- name: StorageGetQuotaLimit :one
SELECT id AS uid, layer, subject_uid, scope_uid, limit_bytes,
       entity_version, created_at, updated_at
FROM quota_limits
WHERE layer = sqlc.arg('layer')
  AND subject_uid = sqlc.arg('subject_uid')
  AND scope_uid = sqlc.arg('scope_uid');

-- name: StorageListQuotasWithUsage :many
SELECT l.id AS uid, l.layer, l.subject_uid, l.scope_uid, l.limit_bytes,
       l.entity_version, l.created_at, l.updated_at,
       u.usage_bytes, u.observed_at
FROM quota_limits l
LEFT JOIN quota_usage u
  ON u.layer = l.layer AND u.subject_uid = l.subject_uid AND u.scope_uid = l.scope_uid
WHERE l.layer = sqlc.arg('layer') AND l.scope_uid = sqlc.arg('scope_uid')
ORDER BY l.subject_uid, l.id;

-- name: StorageDeleteQuotaLimitCAS :execrows
DELETE FROM quota_limits
WHERE layer = sqlc.arg('layer')
  AND subject_uid = sqlc.arg('subject_uid')
  AND scope_uid = sqlc.arg('scope_uid')
  AND entity_version = sqlc.arg('expected_version');

-- name: StorageDeleteQuotaUsage :execrows
DELETE FROM quota_usage
WHERE layer = sqlc.arg('layer')
  AND subject_uid = sqlc.arg('subject_uid')
  AND scope_uid = sqlc.arg('scope_uid');

-- name: StorageGetQuotaUsage :one
SELECT usage_bytes, observed_at, updated_at
FROM quota_usage
WHERE layer = sqlc.arg('layer')
  AND subject_uid = sqlc.arg('subject_uid')
  AND scope_uid = sqlc.arg('scope_uid');

-- name: StorageUpsertQuotaUsage :execrows
INSERT INTO quota_usage (layer, subject_uid, scope_uid, usage_bytes, observed_at, updated_at)
VALUES (sqlc.arg('layer'), sqlc.arg('subject_uid'), sqlc.arg('scope_uid'),
        sqlc.arg('usage_bytes'), sqlc.arg('observed_at'), sqlc.arg('updated_at'))
ON CONFLICT (layer, subject_uid, scope_uid) DO UPDATE SET
    usage_bytes = excluded.usage_bytes,
    observed_at = excluded.observed_at,
    updated_at = excluded.updated_at;

-- Walker du-observation vocabulary = SHARED_FOLDER only (naslo-ii0m):
-- USER-layer usage anchors on the NAS write-face ledger booked by the
-- settlement legs, never on a du walk; SPACE is backend-native semantics
-- and stays outside this walker's vocabulary.
-- name: StorageListFolderWalkQuotas :many
SELECT id AS uid, layer, subject_uid, scope_uid, limit_bytes,
       entity_version, created_at, updated_at
FROM quota_limits
WHERE layer = 'SHARED_FOLDER'
ORDER BY subject_uid, scope_uid;

-- name: StorageGetSharedFolderUsageFacts :one
SELECT space_id, path, status
FROM shared_folders
WHERE id = sqlc.arg('folder_uid');
