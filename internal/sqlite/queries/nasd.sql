-- NAS daemon storage adapters with fixed table and column names.

-- name: GetNasdUserPreferences :one
SELECT locale, theme, shortcuts_enabled
FROM user_preferences
WHERE principal = sqlc.arg('principal');

-- name: UpsertNasdUserPreferences :one
INSERT INTO user_preferences (principal, locale, theme, shortcuts_enabled, updated_at)
VALUES (sqlc.arg('principal'), sqlc.arg('locale'), sqlc.arg('theme'), sqlc.arg('shortcuts_enabled'), sqlc.arg('updated_at'))
ON CONFLICT(principal) DO UPDATE SET
    locale = excluded.locale, theme = excluded.theme,
    shortcuts_enabled = excluded.shortcuts_enabled, updated_at = excluded.updated_at
RETURNING locale, theme, shortcuts_enabled, updated_at;

-- name: ListNasdSFTPAccounts :many
SELECT username, secret_hash, public_keys
FROM sftpgo_accounts
WHERE instance_uid = sqlc.arg('instance_uid')
ORDER BY username;

-- name: UpsertNasdSFTPAccount :execrows
INSERT INTO sftpgo_accounts (instance_uid, username, secret_hash, public_keys, created_at, updated_at)
VALUES (sqlc.arg('instance_uid'), sqlc.arg('username'), sqlc.arg('secret_hash'),
        sqlc.arg('public_keys'), sqlc.arg('created_at'), sqlc.arg('updated_at'))
ON CONFLICT (instance_uid, username) DO UPDATE SET
    secret_hash = excluded.secret_hash, public_keys = excluded.public_keys,
    updated_at = excluded.updated_at;

-- name: GetNasdSFTPAccount :one
SELECT secret_hash, public_keys
FROM sftpgo_accounts
WHERE instance_uid = sqlc.arg('instance_uid') AND username = sqlc.arg('username');

-- name: DeleteNasdSFTPAccount :execrows
DELETE FROM sftpgo_accounts
WHERE instance_uid = sqlc.arg('instance_uid') AND username = sqlc.arg('username');

-- name: ListNasdJellyfinSessionBindingKeys :many
SELECT session_id FROM jellyfin_session_bindings;

-- name: GetNasdJellyfinSessionBindingKey :one
SELECT session_id FROM jellyfin_session_bindings WHERE session_id = sqlc.arg('session_id');

-- name: ListNasdImmichSessionBindingKeys :many
SELECT session_id FROM immich_session_bindings;

-- name: GetNasdImmichSessionBindingKey :one
SELECT session_id FROM immich_session_bindings WHERE session_id = sqlc.arg('session_id');

-- name: GetNasdSessionTokenHashPresence :one
SELECT EXISTS (SELECT 1 FROM sessions AS raw_session
               WHERE raw_session.token_hash = sqlc.arg('session_id')) AS is_hash_form,
       EXISTS (SELECT 1 FROM sessions AS hashed_session
               WHERE hashed_session.token_hash = sqlc.arg('hashed_session_id')) AS is_verifiable;

-- name: UpdateNasdJellyfinSessionBindingKey :execrows
UPDATE jellyfin_session_bindings
SET session_id = sqlc.arg('hashed_session_id')
WHERE session_id = sqlc.arg('session_id');

-- name: UpdateNasdImmichSessionBindingKey :execrows
UPDATE immich_session_bindings
SET session_id = sqlc.arg('hashed_session_id')
WHERE session_id = sqlc.arg('session_id');
