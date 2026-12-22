-- Secret envelope persistence queries. Keep this file ASCII-only because the
-- sqlc SQLite annotation parser has mishandled non-ASCII comments.

-- name: CreateSecret :exec
INSERT INTO secret_blobs (secret_uid, purpose, version, key_generation, envelope, updated_at)
VALUES (?, ?, ?, ?, ?, ?);

-- name: GetSecret :one
SELECT secret_uid, purpose, version, key_generation, envelope, updated_at
FROM secret_blobs
WHERE secret_uid = ?;

-- name: GetSecretVersion :one
SELECT version FROM secret_blobs WHERE secret_uid = ?;

-- name: ListSecretUidsByPurpose :many
SELECT secret_uid FROM secret_blobs
WHERE purpose = ?
ORDER BY secret_uid;

-- name: BumpSecretVersionIfMatch :execrows
UPDATE secret_blobs
SET version = version + 1, updated_at = ?
WHERE secret_uid = ? AND version = ?;

-- name: DeleteSecret :exec
DELETE FROM secret_blobs WHERE secret_uid = ?;

-- name: UpsertSecret :execrows
INSERT INTO secret_blobs (secret_uid, purpose, version, key_generation, envelope, updated_at)
VALUES (
    sqlc.arg('secret_uid'), sqlc.arg('purpose'), sqlc.arg('version'),
    sqlc.arg('key_generation'), sqlc.arg('envelope'), sqlc.arg('updated_at')
)
ON CONFLICT(secret_uid) DO UPDATE SET
    purpose = excluded.purpose,
    version = excluded.version,
    key_generation = excluded.key_generation,
    envelope = excluded.envelope,
    updated_at = excluded.updated_at;

-- name: ReplaceSecretEnvelopeIfVersion :execrows
UPDATE secret_blobs
SET version = sqlc.arg('version'),
    key_generation = sqlc.arg('key_generation'),
    envelope = sqlc.arg('envelope'),
    updated_at = sqlc.arg('updated_at')
WHERE secret_uid = sqlc.arg('secret_uid')
  AND version = sqlc.arg('expected_version');
