-- Fixed principal deletion guard and user disposition queries.

-- name: ListPrincipalActiveSessionTokenHashes :many
SELECT token_hash
FROM sessions
WHERE principal_uid = sqlc.arg('principal_uid') AND state = 'ACTIVE'
ORDER BY token_hash;

-- name: ListPrincipalMemberships :many
SELECT group_id AS group_key, created_at
FROM group_members
WHERE member_id = sqlc.arg('principal_uid')
ORDER BY group_id;

-- name: ListPrincipalGroupMembers :many
SELECT member_id AS member_key, created_at
FROM group_members
WHERE group_id = sqlc.arg('principal_uid')
ORDER BY member_id;

-- name: ListPrincipalStorageGrants :many
SELECT space_id AS space_key, updated_at
FROM storage_grants
WHERE subject = sqlc.arg('principal_uid')
ORDER BY space_id;

-- name: ListPrincipalActiveUploads :many
SELECT uid AS upload_key, state AS status
FROM upload_sessions
WHERE principal = sqlc.arg('principal_uid')
  AND state IN ('PENDING', 'ACTIVE', 'COMMIT_UNCERTAIN')
ORDER BY uid;

-- name: GetPrincipalQuotaAccount :one
SELECT capacity_bytes, used_bytes, reserved_bytes, updated_at
FROM upload_quota_accounts
WHERE principal = sqlc.arg('principal_uid');

-- name: ListPrincipalLiveTrashItems :many
SELECT uid AS trash_key, state AS status
FROM file_trash_items
WHERE principal = sqlc.arg('principal_uid')
  AND state IN ('PREPARED', 'ACTIVE', 'RETIRING')
ORDER BY uid;

-- name: ListPrincipalInFlightOperations :many
SELECT batch_uid AS batch_key, seq, op_kind AS kind, state AS status
FROM file_op_items
WHERE principal = sqlc.arg('principal_uid')
  AND state IN ('PENDING', 'STAGED', 'DEST_DURABLE', 'DELETE_PENDING')
ORDER BY batch_uid, seq;

-- name: ListPrincipalPushDevices :many
SELECT id AS device_key, label, updated_at
FROM push_devices
WHERE principal = sqlc.arg('principal_uid')
ORDER BY id;

-- name: ListImmichSessionBindingsForPrincipal :many
SELECT session_id AS primary_value, app_instance_uid AS secondary_value
FROM immich_session_bindings
WHERE principal_uid = sqlc.arg('principal_uid')
ORDER BY session_id;

-- name: ListImmichUserMappingsForPrincipal :many
SELECT app_instance_uid AS primary_value, backend_user_id AS secondary_value
FROM immich_user_mappings
WHERE principal_uid = sqlc.arg('principal_uid')
ORDER BY app_instance_uid;

-- name: ListJellyfinSessionBindingsForPrincipal :many
SELECT session_id AS primary_value, app_instance_uid AS secondary_value
FROM jellyfin_session_bindings
WHERE principal_uid = sqlc.arg('principal_uid')
ORDER BY session_id;

-- name: ListJellyfinUserMappingsForPrincipal :many
SELECT app_instance_uid AS primary_value, backend_user_id AS secondary_value
FROM jellyfin_user_mappings
WHERE principal_uid = sqlc.arg('principal_uid')
ORDER BY app_instance_uid;

-- name: ListPrincipalStorageGrantTransferConflicts :many
SELECT g1.space_id AS space_key
FROM storage_grants AS g1
JOIN storage_grants AS g2 ON g1.space_id = g2.space_id
WHERE g1.subject = sqlc.arg('source_uid')
  AND g2.subject = sqlc.arg('target_uid')
ORDER BY g1.space_id;

-- name: TransferPrincipalQuotaAccount :execrows
UPDATE upload_quota_accounts
SET principal = sqlc.arg('target_uid'), updated_at = sqlc.arg('updated_at')
WHERE principal = sqlc.arg('source_uid');

-- name: TransferPrincipalActiveUploads :execrows
UPDATE upload_sessions
SET principal = sqlc.arg('target_uid')
WHERE principal = sqlc.arg('source_uid')
  AND state IN ('PENDING', 'ACTIVE', 'COMMIT_UNCERTAIN');

-- name: TransferPrincipalPushDevices :execrows
UPDATE push_devices
SET principal = sqlc.arg('target_uid'), updated_at = sqlc.arg('updated_at')
WHERE principal = sqlc.arg('source_uid');

-- name: TransferPrincipalStorageGrants :execrows
UPDATE storage_grants
SET subject = sqlc.arg('target_uid'), updated_at = sqlc.arg('updated_at')
WHERE subject = sqlc.arg('source_uid');

-- name: DeletePrincipalActiveUploads :execrows
DELETE FROM upload_sessions
WHERE principal = sqlc.arg('principal_uid')
  AND state IN ('PENDING', 'ACTIVE', 'COMMIT_UNCERTAIN');

-- name: DeletePrincipalQuotaAccount :execrows
DELETE FROM upload_quota_accounts
WHERE principal = sqlc.arg('principal_uid');

-- name: DeletePrincipalPushDevices :execrows
DELETE FROM push_devices
WHERE principal = sqlc.arg('principal_uid');

-- name: DeletePrincipalStorageGrants :execrows
DELETE FROM storage_grants
WHERE subject = sqlc.arg('principal_uid');

-- name: DeleteImmichSessionBindingsForPrincipal :execrows
DELETE FROM immich_session_bindings
WHERE principal_uid = sqlc.arg('principal_uid');

-- name: DeleteImmichUserMappingsForPrincipal :execrows
DELETE FROM immich_user_mappings
WHERE principal_uid = sqlc.arg('principal_uid');

-- name: DeleteJellyfinSessionBindingsForPrincipal :execrows
DELETE FROM jellyfin_session_bindings
WHERE principal_uid = sqlc.arg('principal_uid');

-- name: DeleteJellyfinUserMappingsForPrincipal :execrows
DELETE FROM jellyfin_user_mappings
WHERE principal_uid = sqlc.arg('principal_uid');
