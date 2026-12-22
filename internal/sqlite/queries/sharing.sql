-- Sharing store queries. Fixed statements for sharing-owned reads and writes
-- live here; the variable subject IN list in revocation.go remains hand-written
-- because sqlc.slice is not supported by the SQLite engine.

-- name: InsertSharingFolder :execrows
INSERT INTO shared_folders (
    id, name, space_id, path, read_only, protocol_hidden, ui_hidden, status,
    entity_version, created_at, updated_at
)
VALUES (
    sqlc.arg('id'), sqlc.arg('name'), sqlc.arg('space_id'), sqlc.arg('path'),
    sqlc.arg('read_only'), sqlc.arg('protocol_hidden'), sqlc.arg('ui_hidden'),
    sqlc.arg('status'), 1, sqlc.arg('created_at'), sqlc.arg('updated_at')
);

-- name: GetSharingSpaceReferenceCount :one
SELECT count(*) FROM storage_spaces WHERE id = sqlc.arg('space_id');

-- name: ListSharingSiblingFolders :many
SELECT id, name, space_id, path
FROM shared_folders
WHERE status = 'Active' AND space_id = sqlc.arg('space_id')
ORDER BY name, id;

-- name: GetSharingFolder :one
SELECT id, name, space_id, path, read_only, protocol_hidden, ui_hidden, status,
       entity_version, created_at, updated_at
FROM shared_folders
WHERE id = sqlc.arg('id');

-- name: ListSharingFolders :many
SELECT id, name, space_id, path, read_only, protocol_hidden, ui_hidden, status,
       entity_version, created_at, updated_at
FROM shared_folders
WHERE status = sqlc.arg('status')
ORDER BY name, id;

-- name: DeleteSharingFolderCas :execrows
UPDATE shared_folders
SET status = sqlc.arg('status'), entity_version = entity_version + 1,
    updated_at = sqlc.arg('updated_at')
WHERE id = sqlc.arg('id') AND entity_version = sqlc.arg('entity_version')
  AND status = 'Active';

-- name: UpdateSharingFolderCas :execrows
UPDATE shared_folders
SET name = sqlc.arg('name'), path = sqlc.arg('path'),
    read_only = sqlc.arg('read_only'),
    protocol_hidden = sqlc.arg('protocol_hidden'),
    ui_hidden = sqlc.arg('ui_hidden'),
    entity_version = entity_version + 1, updated_at = sqlc.arg('updated_at')
WHERE id = sqlc.arg('id') AND entity_version = sqlc.arg('entity_version')
  AND status = 'Active';

-- name: GetSharingPrincipalType :one
SELECT type FROM principals WHERE id = sqlc.arg('id');

-- name: InsertSharingBinding :execrows
INSERT INTO share_bindings (
    id, folder_id, protocol, share_name, access_semantics, config_json,
    status, entity_version, created_at, updated_at
)
VALUES (
    sqlc.arg('id'), sqlc.arg('folder_id'), sqlc.arg('protocol'),
    sqlc.arg('share_name'), sqlc.arg('access_semantics'), sqlc.arg('config_json'),
    sqlc.arg('status'), 1, sqlc.arg('created_at'), sqlc.arg('updated_at')
);

-- name: GetSharingBinding :one
SELECT id, folder_id, protocol, share_name, access_semantics, config_json,
       status, entity_version, created_at, updated_at
FROM share_bindings
WHERE id = sqlc.arg('id');

-- name: ListSharingBindings :many
SELECT id, folder_id, protocol, share_name, access_semantics, config_json,
       status, entity_version, created_at, updated_at
FROM share_bindings
WHERE folder_id = sqlc.arg('folder_id')
ORDER BY created_at, id;

-- name: DeleteSharingBindingCas :execrows
DELETE FROM share_bindings
WHERE id = sqlc.arg('id') AND entity_version = sqlc.arg('entity_version');

-- name: SetSharingBindingStatusCas :execrows
UPDATE share_bindings
SET status = sqlc.arg('status'), entity_version = entity_version + 1,
    updated_at = sqlc.arg('updated_at')
WHERE id = sqlc.arg('id') AND entity_version = sqlc.arg('entity_version')
  AND status <> sqlc.arg('status');

-- name: ListSharingFolderBindingsForDelete :many
SELECT id, protocol, share_name, status
FROM share_bindings
WHERE folder_id = sqlc.arg('folder_id')
ORDER BY id;

-- name: ListSharingFolderTrashItemsForDelete :many
SELECT uid, state FROM file_trash_items
WHERE folder_uid = sqlc.arg('folder_uid')
  AND state IN ('PREPARED', 'ACTIVE', 'RETIRING')
ORDER BY uid;

-- name: ListSharingSyncJobsForDelete :many
SELECT uid, source_storage, destination_storage, spec_json
FROM sync_jobs
WHERE source_storage = sqlc.arg('space_uid')
   OR destination_storage = sqlc.arg('space_uid')
ORDER BY uid;

-- name: CountSharingBackupTasks :one
SELECT count(*) FROM backup_tasks;

-- name: GetSharingSpaceBindingPath :one
SELECT path FROM space_bindings WHERE space_id = sqlc.arg('space_id');

-- name: ListSharingBackupTasks :many
SELECT uid, name, source FROM backup_tasks ORDER BY uid;

-- name: ListSharingSameBackingSpaceIDs :many
WITH seed AS (
    SELECT fs_uuid, wwn, serial FROM space_bindings anchor
    WHERE anchor.space_id = sqlc.arg('space_id')
)
SELECT b.space_id FROM space_bindings b JOIN seed s
  ON (s.fs_uuid <> '' AND b.fs_uuid = s.fs_uuid)
  OR (s.wwn <> '' AND b.wwn = s.wwn)
  OR (s.serial <> '' AND b.serial = s.serial)
UNION
SELECT sqlc.arg('space_id');

-- name: ListSharingFolderHostRoots :many
SELECT f.id AS folder_id, f.path AS folder_path, COALESCE(b.path, '') AS root_path
FROM shared_folders f
LEFT JOIN space_bindings b ON b.space_id = f.space_id
WHERE f.status = 'Active'
ORDER BY f.name, f.id;

-- name: DeleteSharingFolderStorageGrants :execrows
DELETE FROM folder_storage_grants
WHERE folder_id = sqlc.arg('folder_id');

-- name: CountSharingFolderStorageGrants :one
SELECT count(*) FROM folder_storage_grants
WHERE folder_id = sqlc.arg('folder_id');
