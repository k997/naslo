-- Fixed trash ledger and policy queries.

-- name: SetTrashPolicy :execrows
INSERT INTO file_trash_policies (folder_uid, space_uid, anchor_rel, enabled, updated_at)
VALUES (sqlc.arg('folder_uid'), sqlc.arg('space_uid'), sqlc.arg('anchor_rel'), sqlc.arg('enabled'), sqlc.arg('updated_at'))
ON CONFLICT (folder_uid) DO UPDATE SET
    space_uid = excluded.space_uid,
    anchor_rel = excluded.anchor_rel,
    enabled = excluded.enabled,
    updated_at = excluded.updated_at;

-- name: GetTrashPolicy :one
SELECT space_uid, anchor_rel, enabled, updated_at
FROM file_trash_policies
WHERE folder_uid = sqlc.arg('folder_uid');

-- name: ListEnabledTrashPolicies :many
SELECT folder_uid, space_uid, anchor_rel
FROM file_trash_policies
WHERE enabled = 1
ORDER BY folder_uid;

-- name: InsertTrash :execrows
INSERT INTO file_trash_items (
    uid, folder_uid, root_id, principal, original_rel,
    slot_name, slot_ino, object_name,
    object_dev, object_ino, object_mtime_ns, object_size,
    deleted_at, retention_until, state, purge_uid, error_code, error_reason, updated_at
)
VALUES (
    sqlc.arg('uid'), sqlc.arg('folder_uid'), sqlc.arg('root_id'), sqlc.arg('principal'), sqlc.arg('original_rel'),
    sqlc.arg('slot_name'), sqlc.arg('slot_ino'), sqlc.arg('object_name'),
    sqlc.arg('object_dev'), sqlc.arg('object_ino'), sqlc.arg('object_mtime_ns'), sqlc.arg('object_size'),
    sqlc.arg('deleted_at'), sqlc.arg('retention_until'), sqlc.arg('state'), sqlc.arg('purge_uid'),
    sqlc.arg('error_code'), sqlc.arg('error_reason'), sqlc.arg('updated_at')
);

-- name: GetTrash :one
SELECT uid, folder_uid, root_id, principal, original_rel,
    slot_name, slot_ino, object_name,
    object_dev, object_ino, object_mtime_ns, object_size,
    deleted_at, retention_until, state, purge_uid, error_code, error_reason, updated_at
FROM file_trash_items
WHERE uid = sqlc.arg('uid');

-- name: ListTrashByState :many
SELECT uid, folder_uid, root_id, principal, original_rel,
    slot_name, slot_ino, object_name,
    object_dev, object_ino, object_mtime_ns, object_size,
    deleted_at, retention_until, state, purge_uid, error_code, error_reason, updated_at
FROM file_trash_items
WHERE state = sqlc.arg('state')
ORDER BY uid;

-- name: ListTrashByPath :many
SELECT uid, folder_uid, root_id, principal, original_rel,
    slot_name, slot_ino, object_name,
    object_dev, object_ino, object_mtime_ns, object_size,
    deleted_at, retention_until, state, purge_uid, error_code, error_reason, updated_at
FROM file_trash_items
WHERE folder_uid = sqlc.arg('folder_uid')
  AND root_id = sqlc.arg('root_id')
  AND original_rel = sqlc.arg('original_rel')
ORDER BY uid;

-- name: ListTrashSlots :many
SELECT slot_name
FROM file_trash_items;

-- name: TrashCAS :execrows
UPDATE file_trash_items SET
    state = sqlc.arg('to_state'),
    purge_uid = CASE WHEN sqlc.arg('purge_uid') <> '' THEN sqlc.arg('purge_uid') ELSE purge_uid END,
    error_code = CASE WHEN error_code = '' THEN sqlc.arg('error_code') ELSE error_code END,
    error_reason = CASE WHEN error_code = '' THEN sqlc.arg('error_reason') ELSE error_reason END,
    updated_at = sqlc.arg('updated_at')
WHERE uid = sqlc.arg('uid') AND state = sqlc.arg('from_state');

-- name: AnnotateTrash :execrows
UPDATE file_trash_items SET
    error_code = CASE WHEN error_code = '' THEN sqlc.arg('error_code') ELSE error_code END,
    error_reason = CASE WHEN error_code = '' THEN sqlc.arg('error_reason') ELSE error_reason END,
    updated_at = sqlc.arg('updated_at')
WHERE uid = sqlc.arg('uid')
  AND state NOT IN ('RESTORED', 'PURGED', 'ABANDONED');
