-- name: EnableContentIndexPolicy :execrows
INSERT INTO content_index_policies
    (folder_uid, space_uid, anchor_rel, enabled, updated_at)
VALUES (sqlc.arg('folder_uid'), sqlc.arg('space_uid'), sqlc.arg('anchor_rel'), 1, sqlc.arg('updated_at'))
ON CONFLICT (folder_uid) DO UPDATE SET
    space_uid = excluded.space_uid,
    anchor_rel = excluded.anchor_rel,
    enabled = 1,
    updated_at = excluded.updated_at;

-- name: DisableContentIndexPolicy :execrows
INSERT INTO content_index_policies
    (folder_uid, space_uid, anchor_rel, enabled, updated_at)
VALUES (sqlc.arg('folder_uid'), '', '', 0, sqlc.arg('updated_at'))
ON CONFLICT (folder_uid) DO UPDATE SET
    enabled = 0,
    updated_at = excluded.updated_at;

-- name: GetContentIndexPolicy :one
SELECT folder_uid, space_uid, anchor_rel, enabled
FROM content_index_policies
WHERE folder_uid = sqlc.arg('folder_uid');

-- name: ListEnabledContentIndexPolicies :many
SELECT folder_uid, space_uid, anchor_rel
FROM content_index_policies
WHERE enabled = 1
ORDER BY folder_uid;

-- name: GetContentIndexDocByFolderRel :one
SELECT rowid_pk, folder_uid, rel, mtime_ns, size, updated_at
FROM content_index_docs
WHERE folder_uid = sqlc.arg('folder_uid') AND rel = sqlc.arg('rel');

-- name: GetContentIndexDocByRowID :one
SELECT rowid_pk, folder_uid, rel, mtime_ns, size, updated_at
FROM content_index_docs
WHERE rowid_pk = sqlc.arg('rowid_pk');

-- name: InsertContentIndexDoc :execrows
INSERT INTO content_index_docs
    (folder_uid, rel, mtime_ns, size, updated_at)
VALUES (sqlc.arg('folder_uid'), sqlc.arg('rel'), sqlc.arg('mtime_ns'),
        sqlc.arg('size'), sqlc.arg('updated_at'));

-- name: GetContentIndexFTSBody :one
SELECT f.body
FROM content_index_fts AS f
JOIN content_index_docs AS d ON d.rowid_pk = f.rowid
WHERE d.rowid_pk = sqlc.arg('rowid_pk');

-- name: CountContentIndexFTSByRowID :one
SELECT count(*)
FROM content_index_fts AS f
JOIN content_index_docs AS d ON d.rowid_pk = f.rowid
WHERE d.rowid_pk = sqlc.arg('rowid_pk');

-- name: CountContentIndexDocsByFolder :one
SELECT count(*)
FROM content_index_docs
WHERE folder_uid = sqlc.arg('folder_uid');

-- name: CountContentIndexPairsByFolder :one
SELECT count(*)
FROM content_index_docs AS d
JOIN content_index_fts AS f ON f.rowid = d.rowid_pk
WHERE d.folder_uid = sqlc.arg('folder_uid');

-- name: DeleteContentIndexFTSByFolder :execrows
DELETE FROM content_index_fts
WHERE rowid IN (
    SELECT f.rowid
    FROM content_index_fts AS f
    JOIN content_index_docs AS d ON d.rowid_pk = f.rowid
    WHERE d.folder_uid = sqlc.arg('folder_uid')
);

-- name: DeleteContentIndexFTSByRowID :execrows
DELETE FROM content_index_fts
WHERE rowid IN (
    SELECT f.rowid
    FROM content_index_fts AS f
    JOIN content_index_docs AS d ON d.rowid_pk = f.rowid
    WHERE d.rowid_pk = sqlc.arg('rowid_pk')
);

-- name: DeleteContentIndexDocsByFolder :execrows
DELETE FROM content_index_docs
WHERE folder_uid = sqlc.arg('folder_uid');

-- name: DeleteContentIndexDocByRowID :execrows
DELETE FROM content_index_docs
WHERE rowid_pk = sqlc.arg('rowid_pk');

-- name: ListContentIndexFolderWitness :many
SELECT rel, mtime_ns, size
FROM content_index_docs
WHERE folder_uid = sqlc.arg('folder_uid')
LIMIT sqlc.arg('row_limit');

-- name: ContentIndexSnippet :one
SELECT snippet(content_index_fts, 0,
               sqlc.arg('start_marker'), sqlc.arg('end_marker'),
               sqlc.arg('ellipsis_marker'), sqlc.arg('tokens'))
FROM content_index_fts
JOIN content_index_docs AS d ON d.rowid_pk = content_index_fts.rowid
WHERE body MATCH sqlc.arg('match') AND d.rowid_pk = sqlc.arg('rowid_pk');
