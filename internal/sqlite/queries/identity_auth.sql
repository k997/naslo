-- Identity authentication queries. Keep this file ASCII-only: sqlc SQLite
-- annotation parsing can silently truncate non-ASCII query comments.

-- name: AuthGetCredential :one
SELECT principal_uid, credential_epoch, password_ref, totp_ref,
       totp_pending_ref, updated_at
FROM identity_credentials
WHERE principal_uid = ?;

-- name: AuthUpsertPasswordCredential :execrows
INSERT INTO identity_credentials
    (principal_uid, credential_epoch, password_ref, totp_ref, totp_pending_ref, updated_at)
VALUES (?, ?, ?, NULL, NULL, ?)
ON CONFLICT(principal_uid) DO UPDATE SET
    credential_epoch = excluded.credential_epoch,
    password_ref = excluded.password_ref,
    updated_at = excluded.updated_at;

-- name: AuthSetPendingTOTP :execrows
UPDATE identity_credentials
SET totp_pending_ref = ?, updated_at = ?
WHERE principal_uid = ?;

-- The three credential-epoch UPDATEs below are compare-and-set writes
-- (naslo-mh2j): expected_epoch pins the decision-time epoch the caller
-- verified its change against; a concurrent credential change makes the
-- WHERE clause miss (0 rows) and the caller refuses with a typed version
-- conflict instead of collapsing or regressing the epoch.

-- name: AuthPromoteTOTP :execrows
UPDATE identity_credentials
SET credential_epoch = sqlc.arg('credential_epoch'), totp_ref = sqlc.arg('totp_ref'),
    totp_pending_ref = NULL, updated_at = sqlc.arg('updated_at')
WHERE principal_uid = sqlc.arg('principal_uid')
  AND credential_epoch = sqlc.arg('expected_epoch');

-- name: AuthClearTOTP :execrows
UPDATE identity_credentials
SET credential_epoch = sqlc.arg('credential_epoch'), totp_ref = NULL, totp_pending_ref = NULL,
    updated_at = sqlc.arg('updated_at')
WHERE principal_uid = sqlc.arg('principal_uid')
  AND credential_epoch = sqlc.arg('expected_epoch');

-- name: AuthDeleteCredential :execrows
DELETE FROM identity_credentials
WHERE principal_uid = ?;

-- name: AuthCreateSession :execrows
INSERT INTO sessions
    (token_hash, principal_uid, credential_epoch, issued_at, idle_expires_at, absolute_expires_at, state)
VALUES (?, ?, ?, ?, ?, ?, ?);

-- name: AuthGetSession :one
SELECT token_hash, principal_uid, credential_epoch, issued_at,
       idle_expires_at, absolute_expires_at, state
FROM sessions
WHERE token_hash = ?;

-- name: AuthSlideSessionIdle :execrows
UPDATE sessions
SET idle_expires_at = sqlc.arg('deadline')
WHERE token_hash = sqlc.arg('token_hash') AND state = 'ACTIVE'
  AND idle_expires_at < sqlc.arg('deadline_again');

-- name: AuthMarkSessionTerminal :execrows
UPDATE sessions
SET state = ?
WHERE token_hash = ? AND state = 'ACTIVE';

-- name: AuthListExpiredSessionHashes :many
SELECT token_hash
FROM sessions
WHERE state = 'ACTIVE'
  AND (idle_expires_at <= sqlc.arg('idle_cutoff')
       OR absolute_expires_at <= sqlc.arg('absolute_cutoff'));

-- name: AuthGetSessionPrincipalState :one
SELECT principal_uid, state
FROM sessions
WHERE token_hash = ?;

-- name: AuthRevokeSession :execrows
UPDATE sessions
SET state = ?
WHERE token_hash = ? AND state = 'ACTIVE';

-- name: AuthListActiveSessionsByPrincipal :many
SELECT token_hash, principal_uid, credential_epoch, issued_at,
       idle_expires_at, absolute_expires_at, state
FROM sessions
WHERE principal_uid = ? AND state = 'ACTIVE'
ORDER BY issued_at, token_hash;

-- name: AuthFindSessionHashesByPrefix :many
SELECT token_hash
FROM sessions
WHERE principal_uid = sqlc.arg('principal_uid') AND state = 'ACTIVE'
  AND substr(token_hash, 1, sqlc.arg('prefix_length')) = sqlc.arg('prefix');

-- name: AuthListActiveSessionPrincipals :many
SELECT DISTINCT principal_uid
FROM sessions
WHERE state = 'ACTIVE';

-- name: AuthCountActiveSessions :one
SELECT count(*)
FROM sessions
WHERE state = 'ACTIVE';

-- name: AuthCountActiveSessionsByPrincipal :one
SELECT count(*)
FROM sessions
WHERE principal_uid = ? AND state = 'ACTIVE';

-- name: AuthRevokeAllActiveSessions :execrows
UPDATE sessions
SET state = ?
WHERE state = 'ACTIVE';

-- name: AuthRevokePrincipalActiveSessions :execrows
UPDATE sessions
SET state = ?
WHERE principal_uid = ? AND state = 'ACTIVE';

-- name: AuthPruneDeadSessions :execrows
DELETE FROM sessions
WHERE state <> 'ACTIVE' AND token_hash IN (
    SELECT token_hash
    FROM sessions
    WHERE state <> 'ACTIVE'
    ORDER BY absolute_expires_at DESC, token_hash DESC
    LIMIT -1 OFFSET ?
);

-- name: AuthCountDeadSessions :one
SELECT count(*)
FROM sessions
WHERE state <> 'ACTIVE';

-- name: AuthInsertReauthTicket :execrows
INSERT INTO identity_reauth_tickets
    (token_hash, principal_uid, session_token_hash, operation, target,
     intent_digest, state, created_at, expires_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?);

-- name: AuthGetReauthTicket :one
SELECT token_hash, principal_uid, session_token_hash, operation, target,
       intent_digest, state, created_at, expires_at
FROM identity_reauth_tickets
WHERE token_hash = ?;

-- name: AuthGetUnresolvedReauthTarget :one
SELECT token_hash, principal_uid, session_token_hash, operation, target,
       intent_digest, state, created_at, expires_at
FROM identity_reauth_tickets
WHERE principal_uid = sqlc.arg('principal_uid')
  AND operation = sqlc.arg('operation')
  AND target = sqlc.arg('target')
  AND state IN ('RESERVED','UNCERTAIN')
LIMIT 1;

-- name: AuthReserveReauthTicket :execrows
UPDATE identity_reauth_tickets
SET state = 'RESERVED'
WHERE token_hash = sqlc.arg('token_hash')
  AND principal_uid = sqlc.arg('principal_uid')
  AND session_token_hash = sqlc.arg('session_token_hash')
  AND operation = sqlc.arg('operation')
  AND target = sqlc.arg('target')
  AND intent_digest = sqlc.arg('intent_digest')
  AND state = 'ACTIVE'
  AND expires_at > sqlc.arg('now');

-- name: AuthCompleteReauthTicket :execrows
UPDATE identity_reauth_tickets
SET state = 'CONSUMED'
WHERE token_hash = ? AND state IN ('RESERVED','UNCERTAIN');

-- name: AuthMarkReauthTicketUncertain :execrows
UPDATE identity_reauth_tickets
SET state = 'UNCERTAIN'
WHERE token_hash = ? AND state = 'RESERVED';

-- name: AuthCountExpiredReauthTickets :one
SELECT count(*)
FROM identity_reauth_tickets
WHERE state NOT IN ('RESERVED','UNCERTAIN') AND expires_at <= ?;

-- name: AuthDeleteExpiredReauthTickets :execrows
DELETE FROM identity_reauth_tickets
WHERE state NOT IN ('RESERVED','UNCERTAIN') AND expires_at <= ?;

-- name: AuthInsertWebAuthnCeremony :execrows
INSERT INTO identity_webauthn_ceremonies
    (challenge, kind, principal_uid, session_data, created_at, expires_at)
VALUES (?, ?, ?, ?, ?, ?);

-- name: AuthPruneWebAuthnCeremonies :execrows
DELETE FROM identity_webauthn_ceremonies
WHERE expires_at < ?;

-- name: AuthCountExpiredWebAuthnCeremonies :one
SELECT count(*)
FROM identity_webauthn_ceremonies
WHERE expires_at < ?;

-- name: AuthGetWebAuthnCeremony :one
SELECT kind, principal_uid, session_data, created_at, expires_at
FROM identity_webauthn_ceremonies
WHERE challenge = ?;

-- name: AuthDeleteWebAuthnCeremony :execrows
DELETE FROM identity_webauthn_ceremonies
WHERE challenge = ?;

-- name: AuthListPasskeysByPrincipal :many
SELECT credential_id, principal_uid, label, public_key, attestation_format, aaguid,
       sign_count, transports, backup_eligible, backup_state, created_at, last_used_at
FROM identity_passkeys
WHERE principal_uid = ?
ORDER BY created_at, credential_id;

-- name: AuthGetPasskeyByCredentialID :one
SELECT credential_id, principal_uid, label, public_key, attestation_format, aaguid,
       sign_count, transports, backup_eligible, backup_state, created_at, last_used_at
FROM identity_passkeys
WHERE credential_id = ?;

-- name: AuthInsertPasskey :execrows
INSERT INTO identity_passkeys
    (credential_id, principal_uid, label, public_key, attestation_format, aaguid,
     sign_count, transports, backup_eligible, backup_state, created_at, last_used_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, NULL);

-- name: AuthTouchPasskey :execrows
UPDATE identity_passkeys
SET sign_count = ?, backup_state = ?, last_used_at = ?
WHERE credential_id = ?;

-- name: AuthDeletePasskey :execrows
DELETE FROM identity_passkeys
WHERE credential_id = ? AND principal_uid = ?;

-- name: AuthUpdateCredentialEpoch :execrows
UPDATE identity_credentials
SET credential_epoch = sqlc.arg('credential_epoch'), updated_at = sqlc.arg('updated_at')
WHERE principal_uid = sqlc.arg('principal_uid')
  AND credential_epoch = sqlc.arg('expected_epoch');

-- name: AuthCountExpiredUncertainReauthTickets :one
SELECT count(*) FROM identity_reauth_tickets
WHERE state = 'UNCERTAIN' AND created_at <= ?;

-- name: AuthDeleteExpiredUncertainReauthTickets :execrows
DELETE FROM identity_reauth_tickets
WHERE state = 'UNCERTAIN' AND created_at <= ?;

-- name: AuthSweepStaleReauthReservations :execrows
UPDATE identity_reauth_tickets
SET state = 'UNCERTAIN'
WHERE state = 'RESERVED';

-- name: AuthCountStaleReauthReservations :one
SELECT count(*) FROM identity_reauth_tickets
WHERE state = 'RESERVED';
