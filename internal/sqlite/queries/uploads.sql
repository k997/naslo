-- Upload ledger queries. Keep state-transition shapes literal so each CAS is
-- statically auditable and sqlc does not build state or quota SQL at runtime.

-- name: UploadGetSession :one
SELECT uid, principal, root_id, dest_rel, total_size, declared_digest, state,
       next_offset, staging_rel, staging_dev, staging_ino, staging_btime, reserved_bytes, publish_intent,
       target_dev, target_ino, last_code, last_reason, revision, created_at, updated_at
FROM upload_sessions
WHERE uid = sqlc.arg('uid');

-- name: UploadCreateQuotaAccount :execrows
INSERT INTO upload_quota_accounts (principal, capacity_bytes, used_bytes, reserved_bytes, updated_at)
VALUES (sqlc.arg('principal'), 0, 0, 0, sqlc.arg('updated_at'))
ON CONFLICT (principal) DO NOTHING;

-- name: UploadReserveQuota :execrows
UPDATE upload_quota_accounts
SET reserved_bytes = reserved_bytes + sqlc.arg('reserved_bytes'),
    updated_at = sqlc.arg('updated_at')
WHERE principal = sqlc.arg('principal')
  AND (capacity_bytes = 0 OR used_bytes + reserved_bytes + sqlc.arg('reserved_bytes') <= capacity_bytes);

-- name: UploadInsertSession :execrows
INSERT INTO upload_sessions (uid, principal, root_id, dest_rel, total_size, declared_digest,
                             state, next_offset, staging_rel, staging_dev, staging_ino, staging_btime,
                             reserved_bytes, publish_intent, target_dev, target_ino,
                             last_code, last_reason, revision, created_at, updated_at)
VALUES (sqlc.arg('uid'), sqlc.arg('principal'), sqlc.arg('root_id'), sqlc.arg('dest_rel'),
        sqlc.arg('total_size'), sqlc.arg('declared_digest'), 'PENDING', 0, '',
        sqlc.arg('staging_dev'), sqlc.arg('staging_ino'), sqlc.arg('staging_btime'), sqlc.arg('reserved_bytes'),
        0, 0, 0, '', '', 1, sqlc.arg('created_at'), sqlc.arg('updated_at'));

-- name: UploadGetChunk :one
SELECT session_uid, offset, length, digest, recorded_at
FROM upload_chunks
WHERE session_uid = sqlc.arg('session_uid') AND offset = sqlc.arg('offset');

-- name: UploadInsertChunk :execrows
INSERT INTO upload_chunks (session_uid, offset, length, digest, recorded_at)
VALUES (sqlc.arg('session_uid'), sqlc.arg('offset'), sqlc.arg('length'),
        sqlc.arg('digest'), sqlc.arg('recorded_at'));

-- name: UploadAdvanceFrontierCAS :execrows
UPDATE upload_sessions
SET next_offset = sqlc.arg('next_offset'),
    state = CASE WHEN state = 'PENDING' THEN 'ACTIVE' ELSE state END,
    staging_rel = CASE WHEN staging_rel = '' THEN sqlc.arg('staging_rel') ELSE staging_rel END,
    staging_dev = CASE WHEN staging_dev = 0 THEN sqlc.arg('staging_dev') ELSE staging_dev END,
    staging_ino = CASE WHEN staging_ino = 0 THEN sqlc.arg('staging_ino') ELSE staging_ino END,
    staging_btime = CASE WHEN staging_btime = 0 THEN sqlc.arg('staging_btime') ELSE staging_btime END,
    revision = revision + 1,
    updated_at = sqlc.arg('updated_at')
WHERE uid = sqlc.arg('uid') AND state IN ('PENDING', 'ACTIVE')
  AND next_offset = sqlc.arg('expected_offset');

-- name: UploadRecordStagingIdentityCAS :execrows
UPDATE upload_sessions
SET staging_dev = sqlc.arg('staging_dev'),
    staging_ino = sqlc.arg('staging_ino'),
    staging_btime = sqlc.arg('staging_btime'),
    updated_at = sqlc.arg('updated_at')
WHERE uid = sqlc.arg('uid') AND staging_ino = 0 AND state IN ('PENDING', 'ACTIVE');

-- name: UploadBeginPublishCAS :execrows
UPDATE upload_sessions
SET publish_intent = 1, revision = revision + 1, updated_at = sqlc.arg('updated_at')
WHERE uid = sqlc.arg('uid') AND state IN ('PENDING', 'ACTIVE')
  AND revision = sqlc.arg('expected_revision');

-- name: UploadClearPublishIntent :execrows
UPDATE upload_sessions
SET publish_intent = 0,
    last_code = CASE WHEN last_code = '' THEN sqlc.arg('code') ELSE last_code END,
    last_reason = CASE WHEN last_code = '' THEN sqlc.arg('reason') ELSE last_reason END,
    revision = revision + 1,
    updated_at = sqlc.arg('updated_at')
WHERE uid = sqlc.arg('uid') AND publish_intent = 1 AND state IN ('PENDING', 'ACTIVE');

-- name: UploadAckCommitCAS :execrows
UPDATE upload_sessions
SET state = 'COMMITTED', publish_intent = 0,
    target_dev = sqlc.arg('target_dev'), target_ino = sqlc.arg('target_ino'),
    reserved_bytes = 0, revision = revision + 1, updated_at = sqlc.arg('updated_at')
WHERE uid = sqlc.arg('uid') AND state IN ('PENDING', 'ACTIVE') AND publish_intent = 1;

-- name: UploadConsumeQuota :execrows
UPDATE upload_quota_accounts
SET used_bytes = used_bytes + sqlc.arg('reserved_bytes'),
    reserved_bytes = upload_quota_accounts.reserved_bytes - sqlc.arg('reserved_bytes'),
    updated_at = sqlc.arg('updated_at')
WHERE principal = (SELECT principal FROM upload_sessions WHERE uid = sqlc.arg('uid'))
  AND upload_quota_accounts.reserved_bytes >= sqlc.arg('reserved_bytes');

-- name: UploadMarkCommitUncertainCAS :execrows
UPDATE upload_sessions
SET state = 'COMMIT_UNCERTAIN', publish_intent = 0,
    last_code = CASE WHEN last_code = '' THEN 'COMMIT_UNCERTAIN' ELSE last_code END,
    last_reason = CASE WHEN last_code = '' THEN sqlc.arg('reason') ELSE last_reason END,
    revision = revision + 1, updated_at = sqlc.arg('updated_at'),
    target_dev = sqlc.arg('target_dev'), target_ino = sqlc.arg('target_ino')
WHERE uid = sqlc.arg('uid') AND state IN ('PENDING', 'ACTIVE');

-- name: UploadCommitFromUncertainCAS :execrows
UPDATE upload_sessions
SET state = 'COMMITTED', publish_intent = 0, reserved_bytes = 0,
    last_code = CASE WHEN last_code = '' THEN 'COMMIT_UNCERTAIN' ELSE last_code END,
    last_reason = CASE WHEN last_code = '' THEN sqlc.arg('reason') ELSE last_reason END,
    revision = revision + 1, updated_at = sqlc.arg('updated_at')
WHERE uid = sqlc.arg('uid') AND state = 'COMMIT_UNCERTAIN';

-- name: UploadAbortOpenCAS :execrows
UPDATE upload_sessions
SET state = 'ABORTED', publish_intent = 0, reserved_bytes = 0,
    last_reason = CASE WHEN last_code = '' THEN sqlc.arg('reason') ELSE last_reason END,
    revision = revision + 1, updated_at = sqlc.arg('updated_at')
WHERE uid = sqlc.arg('uid') AND state IN ('PENDING', 'ACTIVE');

-- name: UploadAbortUncertainCAS :execrows
UPDATE upload_sessions
SET state = 'ABORTED', publish_intent = 0, reserved_bytes = 0,
    last_reason = CASE WHEN last_code = '' THEN sqlc.arg('reason') ELSE last_reason END,
    revision = revision + 1, updated_at = sqlc.arg('updated_at')
WHERE uid = sqlc.arg('uid') AND state = 'COMMIT_UNCERTAIN';

-- name: UploadReleaseQuota :execrows
UPDATE upload_quota_accounts
SET reserved_bytes = upload_quota_accounts.reserved_bytes - sqlc.arg('reserved_bytes'),
    updated_at = sqlc.arg('updated_at')
WHERE principal = (SELECT principal FROM upload_sessions WHERE uid = sqlc.arg('uid'))
  AND upload_quota_accounts.reserved_bytes >= sqlc.arg('reserved_bytes');

-- name: UploadAnnotateLast :execrows
UPDATE upload_sessions
SET last_code = CASE WHEN last_code = '' THEN sqlc.arg('code') ELSE last_code END,
    last_reason = CASE WHEN last_code = '' THEN sqlc.arg('reason') ELSE last_reason END,
    updated_at = sqlc.arg('updated_at')
WHERE uid = sqlc.arg('uid') AND state NOT IN ('COMMITTED', 'ABORTED');

-- name: UploadSessionsWithIntent :many
SELECT uid, principal, root_id, dest_rel, total_size, declared_digest, state,
       next_offset, staging_rel, staging_dev, staging_ino, staging_btime, reserved_bytes, publish_intent,
       target_dev, target_ino, last_code, last_reason, revision, created_at, updated_at
FROM upload_sessions
WHERE state IN ('PENDING', 'ACTIVE') AND publish_intent = 1
ORDER BY created_at;

-- name: UploadStaleOpenSessions :many
SELECT uid, principal, root_id, dest_rel, total_size, declared_digest, state,
       next_offset, staging_rel, staging_dev, staging_ino, staging_btime, reserved_bytes, publish_intent,
       target_dev, target_ino, last_code, last_reason, revision, created_at, updated_at
FROM upload_sessions
WHERE state IN ('PENDING', 'ACTIVE') AND publish_intent = 0
  AND updated_at < sqlc.arg('cutoff')
ORDER BY updated_at, uid;

-- name: UploadChunksThrough :many
SELECT offset, length, digest
FROM upload_chunks
WHERE session_uid = sqlc.arg('session_uid') AND offset < sqlc.arg('cap')
ORDER BY offset;

-- name: UploadGetQuotaAccount :one
SELECT principal, capacity_bytes, used_bytes, reserved_bytes, updated_at
FROM upload_quota_accounts
WHERE principal = sqlc.arg('principal');
