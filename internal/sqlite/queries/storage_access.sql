-- Fixed Storage Space, binding, grants, delete-guard, and audit queries over
-- the local Naslo schema.

-- name: InsertStorageSpace :execrows
INSERT INTO storage_spaces (
    id, name, management, availability, confirmed_revision, observed_revision,
    entity_version, created_at, updated_at
)
VALUES (
    sqlc.arg('id'), sqlc.arg('name'), sqlc.arg('management'), sqlc.arg('availability'),
    0, 0, 1, sqlc.arg('created_at'), sqlc.arg('updated_at')
);

-- name: GetStorageSpace :one
SELECT id AS uid, name, management, availability, confirmed_revision,
       observed_revision, entity_version, created_at, updated_at
FROM storage_spaces
WHERE id = sqlc.arg('id');

-- name: ListStorageSpaces :many
SELECT id AS uid, name, management, availability, confirmed_revision,
       observed_revision, entity_version, created_at, updated_at
FROM storage_spaces
ORDER BY name, id;

-- name: ObserveStorageSpaceCAS :execrows
UPDATE storage_spaces
SET observed_revision = sqlc.arg('observed_revision'),
    availability = sqlc.arg('availability'),
    entity_version = entity_version + 1,
    updated_at = sqlc.arg('updated_at')
WHERE id = sqlc.arg('id')
  AND entity_version = sqlc.arg('entity_version')
  AND observed_revision <= sqlc.arg('observed_revision');

-- name: ConfirmStorageSpaceBaselineCAS :execrows
UPDATE storage_spaces
SET confirmed_revision = observed_revision,
    entity_version = entity_version + 1,
    updated_at = sqlc.arg('updated_at')
WHERE id = sqlc.arg('id') AND entity_version = sqlc.arg('entity_version');

-- name: AdoptStorageSpaceCAS :execrows
UPDATE storage_spaces
SET management = sqlc.arg('management'),
    entity_version = entity_version + 1,
    updated_at = sqlc.arg('updated_at')
WHERE id = sqlc.arg('id')
  AND entity_version = sqlc.arg('entity_version')
  AND management = sqlc.arg('expected_management');

-- name: ReleaseStorageSpaceCAS :execrows
UPDATE storage_spaces
SET management = sqlc.arg('management'),
    entity_version = entity_version + 1,
    updated_at = sqlc.arg('updated_at')
WHERE id = sqlc.arg('id')
  AND entity_version = sqlc.arg('entity_version')
  AND management = sqlc.arg('expected_management');

-- name: InsertStorageSpaceBinding :execrows
INSERT INTO space_bindings (
    id, space_id, provider, fs_uuid, wwn, serial, path, created_at
)
VALUES (
    sqlc.arg('id'), sqlc.arg('space_id'), sqlc.arg('provider'), sqlc.arg('fs_uuid'),
    sqlc.arg('wwn'), sqlc.arg('serial'), sqlc.arg('path'), sqlc.arg('created_at')
);

-- name: DeleteStorageSpaceBinding :execrows
DELETE FROM space_bindings WHERE space_id = sqlc.arg('space_id');

-- name: GetStorageSpaceBinding :one
SELECT id AS uid, space_id AS space_uid, provider, fs_uuid, wwn, serial, path, created_at
FROM space_bindings
WHERE space_id = sqlc.arg('space_id');

-- name: ListStorageSpaceBindings :many
SELECT id AS uid, space_id AS space_uid, provider, fs_uuid, wwn, serial, path, created_at
FROM space_bindings
ORDER BY space_id, id;

-- name: GetStorageGrantPrincipalType :one
SELECT type FROM principals WHERE id = sqlc.arg('id');

-- name: GetStorageGrantBindingPath :one
SELECT path FROM space_bindings WHERE space_id = sqlc.arg('space_id');

-- name: UpsertStorageGrant :execrows
INSERT INTO storage_grants (space_id, subject, created_at, updated_at)
VALUES (sqlc.arg('space_id'), sqlc.arg('subject'), sqlc.arg('created_at'), sqlc.arg('updated_at'))
ON CONFLICT(space_id, subject) DO UPDATE
SET updated_at = excluded.updated_at;

-- name: DeleteStorageGrant :execrows
DELETE FROM storage_grants
WHERE space_id = sqlc.arg('space_id') AND subject = sqlc.arg('subject');

-- name: ListStorageGrants :many
SELECT space_id AS space_uid, subject, created_at, updated_at
FROM storage_grants
WHERE space_id = sqlc.arg('space_id')
ORDER BY subject;

-- name: ListInheritedStorageGrants :many
SELECT b.space_id AS space_uid, s.name AS space_name, b.path AS space_path, g.subject
FROM space_bindings b
JOIN storage_spaces s ON s.id = b.space_id
JOIN storage_grants g ON g.space_id = b.space_id
WHERE b.path <> '' AND b.space_id <> sqlc.arg('space_id');

-- name: GetStorageGrantAdminRole :one
SELECT role FROM principal_roles WHERE principal_id = sqlc.arg('principal_id');

-- name: ListStorageGrantGroupMemberships :many
SELECT group_id FROM group_members WHERE member_id = sqlc.arg('member_id');

-- name: ListAllStorageGrants :many
SELECT space_id AS space_uid, subject FROM storage_grants;

-- name: ListStorageBoundPaths :many
SELECT space_id AS space_uid, path
FROM space_bindings
WHERE path <> '';

-- name: GetStorageGrant :one
SELECT space_id AS space_uid, subject, created_at, updated_at
FROM storage_grants
WHERE space_id = sqlc.arg('space_id') AND subject = sqlc.arg('subject');

-- name: ListSpaceDeletionFolders :many
SELECT id, name
FROM shared_folders
WHERE space_id = sqlc.arg('space_id') AND status = 'Active'
ORDER BY id;

-- name: ListSpaceDeletionGrants :many
SELECT subject
FROM storage_grants
WHERE space_id = sqlc.arg('space_id')
ORDER BY subject;

-- name: ListSpaceDeletionSyncJobs :many
SELECT uid, source_storage, destination_storage
FROM sync_jobs
WHERE source_storage = sqlc.arg('space_uid')
   OR destination_storage = sqlc.arg('space_uid')
ORDER BY uid;

-- name: ListSpaceDeletionTrashPolicies :many
SELECT folder_uid
FROM file_trash_policies
WHERE space_uid = sqlc.arg('space_uid') AND enabled = 1
ORDER BY folder_uid;

-- name: ListSpaceDeletionContentPolicies :many
SELECT folder_uid
FROM content_index_policies
WHERE space_uid = sqlc.arg('space_uid') AND enabled = 1
ORDER BY folder_uid;

-- name: ListSpaceDeletionMigrations :many
SELECT id, phase, outcome
FROM space_migrations
WHERE space_uid = sqlc.arg('space_uid')
  AND outcome IN ('RUNNING', 'UNCERTAIN', 'COMMIT_UNCERTAIN')
ORDER BY id;

-- ListOpenSpaceMigrations feeds the destructive-gate reference leg
-- (naslo-pn43): every still-open migration row across all spaces, with the
-- target device key so the pure gate can match it against the destroyed
-- device closure. The partial unique index guarantees at most one open row
-- per space.
-- name: ListOpenSpaceMigrations :many
SELECT id, space_uid, phase, outcome, target_major_minor
FROM space_migrations
WHERE outcome IN ('RUNNING', 'UNCERTAIN', 'COMMIT_UNCERTAIN')
ORDER BY id;

-- name: CountSpaceDeletionBackupTasks :one
SELECT count(*) FROM backup_tasks;

-- name: ListSpaceDeletionBackupTasks :many
SELECT uid, name, source FROM backup_tasks ORDER BY uid;

-- name: DeleteStorageSpaceCAS :execrows
DELETE FROM storage_spaces
WHERE id = sqlc.arg('id') AND entity_version = sqlc.arg('entity_version');

-- name: DeleteStorageSpaceBindings :execrows
DELETE FROM space_bindings WHERE space_id = sqlc.arg('space_id');

-- name: DeleteStorageSpaceQuotaLimits :execrows
DELETE FROM quota_limits
WHERE layer = 'SPACE' AND subject_uid = sqlc.arg('subject_uid');

-- name: DeleteStorageSpaceQuotaUsage :execrows
DELETE FROM quota_usage
WHERE layer = 'SPACE' AND subject_uid = sqlc.arg('subject_uid');

-- name: CountRemainingStorageSpaceAttributes :one
SELECT
    (SELECT count(*) FROM space_bindings WHERE space_id = sqlc.arg('space_id'))
  + (SELECT count(*) FROM quota_limits WHERE layer = 'SPACE' AND subject_uid = sqlc.arg('space_id'))
  + (SELECT count(*) FROM quota_usage WHERE layer = 'SPACE' AND subject_uid = sqlc.arg('space_id'));

-- name: ListProviderStorageSpaceBindings :many
SELECT id AS uid, space_id AS space_uid
FROM space_bindings
WHERE provider = sqlc.arg('provider')
ORDER BY id;

-- name: GetStorageAuditEvent :one
SELECT id, at, source, COALESCE(actor_id, '') AS actor, action, result,
       target, details_json, created_at
FROM audit_events
WHERE id = sqlc.arg('id');

-- name: GetFolderStorageGrantFolder :one
SELECT id AS folder_uid, space_id AS space_uid, status FROM shared_folders WHERE id = sqlc.arg('folder_id');

-- name: UpsertFolderStorageGrant :execrows
INSERT INTO folder_storage_grants (folder_id, subject, access, created_at, updated_at)
VALUES (sqlc.arg('folder_id'), sqlc.arg('subject'), sqlc.arg('access'), sqlc.arg('created_at'), sqlc.arg('updated_at'))
ON CONFLICT(folder_id, subject) DO UPDATE
SET access = excluded.access, updated_at = excluded.updated_at;

-- name: DeleteFolderStorageGrant :execrows
DELETE FROM folder_storage_grants
WHERE folder_id = sqlc.arg('folder_id') AND subject = sqlc.arg('subject');

-- name: GetFolderStorageGrant :one
SELECT folder_id AS folder_uid, subject, access, created_at, updated_at
FROM folder_storage_grants
WHERE folder_id = sqlc.arg('folder_id') AND subject = sqlc.arg('subject');

-- name: ListFolderStorageGrants :many
SELECT folder_id AS folder_uid, subject, access, created_at, updated_at
FROM folder_storage_grants
WHERE folder_id = sqlc.arg('folder_id')
ORDER BY subject;

-- name: ListAllFolderStorageGrants :many
SELECT folder_id AS folder_uid, subject, access FROM folder_storage_grants;
