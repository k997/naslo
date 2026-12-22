-- Fixed SQLite queries for the Files per-item evidence ledger.

-- name: ListFileOpItems :many
SELECT batch_uid, seq, op_kind, principal, src_rel, dst_rel, src_root, dst_root, state,
       src_dev, src_ino, src_mtime_ns, src_size, digest, staging_dir, staging_file,
       dest_dev, dest_ino, error_code, error_reason, updated_at
FROM file_op_items
WHERE batch_uid = sqlc.arg('batch_uid')
ORDER BY seq;

-- name: GetFileOpItem :one
SELECT batch_uid, seq, op_kind, principal, src_rel, dst_rel, src_root, dst_root, state,
       src_dev, src_ino, src_mtime_ns, src_size, digest, staging_dir, staging_file,
       dest_dev, dest_ino, error_code, error_reason, updated_at
FROM file_op_items
WHERE batch_uid = sqlc.arg('batch_uid') AND seq = sqlc.arg('seq');

-- name: InsertFileOpItem :execrows
INSERT INTO file_op_items (
    batch_uid, seq, op_kind, principal, src_rel, dst_rel, src_root, dst_root, state,
    src_dev, src_ino, src_mtime_ns, src_size, digest,
    staging_dir, staging_file, dest_dev, dest_ino,
    error_code, error_reason, updated_at
)
VALUES (
    sqlc.arg('batch_uid'), sqlc.arg('seq'), sqlc.arg('op_kind'), sqlc.arg('principal'),
    sqlc.arg('src_rel'), sqlc.arg('dst_rel'), sqlc.arg('src_root'), sqlc.arg('dst_root'), sqlc.arg('state'),
    sqlc.arg('src_dev'), sqlc.arg('src_ino'), sqlc.arg('src_mtime_ns'), sqlc.arg('src_size'), sqlc.arg('digest'),
    sqlc.arg('staging_dir'), sqlc.arg('staging_file'), sqlc.arg('dest_dev'), sqlc.arg('dest_ino'),
    sqlc.arg('error_code'), sqlc.arg('error_reason'), sqlc.arg('updated_at')
)
ON CONFLICT (batch_uid, seq) DO NOTHING;

-- name: SettleFileOpItemCAS :execrows
UPDATE file_op_items
SET state = sqlc.arg('state'),
    digest = CASE WHEN sqlc.arg('digest') <> '' THEN sqlc.arg('digest') ELSE digest END,
    staging_dir = CASE WHEN sqlc.arg('staging_dir') <> '' THEN sqlc.arg('staging_dir') ELSE staging_dir END,
    staging_file = CASE WHEN sqlc.arg('staging_file') <> '' THEN sqlc.arg('staging_file') ELSE staging_file END,
    dest_dev = CASE WHEN sqlc.arg('dest_dev') <> 0 THEN sqlc.arg('dest_dev') ELSE dest_dev END,
    dest_ino = CASE WHEN sqlc.arg('dest_ino') <> 0 THEN sqlc.arg('dest_ino') ELSE dest_ino END,
    error_code = CASE WHEN sqlc.arg('error_code') <> '' THEN sqlc.arg('error_code') ELSE error_code END,
    error_reason = CASE WHEN sqlc.arg('error_reason') <> '' THEN sqlc.arg('error_reason') ELSE error_reason END,
    updated_at = sqlc.arg('updated_at')
WHERE batch_uid = sqlc.arg('batch_uid') AND seq = sqlc.arg('seq') AND state = sqlc.arg('from_state');

-- name: AnnotateFileOpItemCAS :execrows
UPDATE file_op_items
SET error_code = CASE WHEN error_code = '' THEN sqlc.arg('code') ELSE error_code END,
    error_reason = CASE WHEN error_code = '' THEN sqlc.arg('reason') ELSE error_reason END,
    updated_at = sqlc.arg('updated_at')
WHERE batch_uid = sqlc.arg('batch_uid') AND seq = sqlc.arg('seq')
  AND state NOT IN ('DONE', 'FAILED', 'UNRESOLVED');

-- name: DeleteUnownedFileOpItems :execrows
DELETE FROM file_op_items
WHERE batch_uid = sqlc.arg('batch_uid') AND NOT EXISTS (
    SELECT 1 FROM operations
    WHERE json_extract(params_json, '$.batchUid') = sqlc.arg('batch_uid')
);

-- name: CountUnownedFileOpItems :one
SELECT count(*)
FROM file_op_items
WHERE batch_uid = sqlc.arg('batch_uid') AND NOT EXISTS (
    SELECT 1 FROM operations
    WHERE json_extract(params_json, '$.batchUid') = sqlc.arg('batch_uid')
);

-- name: PruneOrphanFileOpItems :execrows
DELETE FROM file_op_items
WHERE batch_uid NOT IN (
    SELECT json_extract(params_json, '$.batchUid') FROM operations
    WHERE json_valid(params_json)
      AND json_extract(params_json, '$.batchUid') IS NOT NULL
);

-- name: CountOrphanFileOpItems :one
SELECT count(*)
FROM file_op_items
WHERE batch_uid NOT IN (
    SELECT json_extract(params_json, '$.batchUid') FROM operations
    WHERE json_valid(params_json)
      AND json_extract(params_json, '$.batchUid') IS NOT NULL
);

-- name: ListFileBatchOperationStates :many
-- The owning operation state of every files batch uid (the same params_json
-- $.batchUid linkage the ownership guards above use; only batch operations
-- carry a batchUid in params).
SELECT json_extract(params_json, '$.batchUid') AS batch_uid, state
FROM operations
WHERE json_extract(params_json, '$.batchUid') IS NOT NULL;
