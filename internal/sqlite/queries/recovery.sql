-- Fixed local Naslo-schema queries for recovery inventory, promotion, cleanup,
-- and resource projections. PRAGMA integrity/FK diagnostics and sqlite_master
-- runtime schema discovery remain direct because their result schema is SQLite
-- metadata, including databases with no current Naslo schema.

-- name: CountRecoveryActiveSessions :one
SELECT count(*) FROM sessions WHERE state = 'ACTIVE';

-- name: RevokeRecoveryActiveSessions :execrows
UPDATE sessions SET state = 'REVOKED' WHERE state = 'ACTIVE';

-- name: CountRecoveryPrincipals :one
SELECT count(*) FROM principals;

-- name: CountRecoveryAppliedMountRecords :one
SELECT count(*) FROM mount_records WHERE state = 'APPLIED';

-- name: ListRecoveryMountClaims :many
SELECT id, device, mount_point, state
FROM mount_records
ORDER BY created_at, id;

-- name: ListRecoveryStorageSpaces :many
SELECT id, name FROM storage_spaces ORDER BY id;

-- name: ListRecoveryActiveSharedFolders :many
SELECT id, name FROM shared_folders WHERE status = 'Active' ORDER BY id;

-- name: ListRecoveryActiveApps :many
SELECT id, name FROM apps WHERE status = 'Active' ORDER BY id;

-- name: ListRecoveryBackupTasks :many
SELECT uid, name FROM backup_tasks ORDER BY uid;

-- name: CountRecoveryPushDevices :one
SELECT count(*) FROM push_devices;

-- name: DeleteRecoveryPushDevices :execrows
DELETE FROM push_devices;
