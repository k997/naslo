-- Fixed local Naslo-schema queries for config archive validation/reporting.
-- Runtime PRAGMA integrity_check and PRAGMA foreign_key_check remain direct
-- SQLite diagnostics. No arbitrary-version external database scan was found:
-- snapshots are gated to the binary's current schema before fixed queries run.

-- name: GetNasMetaFacts :one
SELECT schema_version, db_incarnation
FROM nas_meta
WHERE singleton = 1;

-- name: GetNasMetaRole :one
-- The database role word (v88, naslo-816pl). Deliberately a separate query:
-- GetNasMetaFacts also reads pre-v88 worlds during recovery/upgrade
-- inspection, where this column does not exist yet. Callers of this query
-- have already gated the schema version to this binary's current one.
SELECT db_role
FROM nas_meta
WHERE singleton = 1;

-- name: ListOrphanIdentityCredentialPrincipalUIDs :many
SELECT identity_credentials.principal_uid
FROM identity_credentials
LEFT JOIN principals ON principals.id = identity_credentials.principal_uid
WHERE principals.id IS NULL
ORDER BY 1;

-- name: ListOrphanIdentityPasskeyPrincipalUIDs :many
SELECT identity_passkeys.principal_uid
FROM identity_passkeys
LEFT JOIN principals ON principals.id = identity_passkeys.principal_uid
WHERE principals.id IS NULL
ORDER BY 1;

-- name: ListOrphanWebAuthnCeremonyPrincipalUIDs :many
SELECT identity_webauthn_ceremonies.principal_uid
FROM identity_webauthn_ceremonies
LEFT JOIN principals ON principals.id = identity_webauthn_ceremonies.principal_uid
WHERE identity_webauthn_ceremonies.principal_uid IS NOT NULL
  AND principals.id IS NULL
ORDER BY 1;

-- name: CountRetiredIdentityRecords :one
SELECT
 (SELECT count(*) FROM share_folder_grants g LEFT JOIN principals p
    ON p.id = CASE WHEN g.subject LIKE 'group:%' THEN substr(g.subject, 7) ELSE g.subject END
    WHERE p.id IS NULL)
 + (SELECT count(*) FROM upload_sessions s LEFT JOIN principals p ON p.id = s.principal WHERE p.id IS NULL)
 + (SELECT count(*) FROM upload_quota_accounts a LEFT JOIN principals p ON p.id = a.principal WHERE p.id IS NULL)
 + (SELECT count(*) FROM push_devices d LEFT JOIN principals p ON p.id = d.principal WHERE p.id IS NULL)
 + (SELECT count(*) FROM file_trash_items t LEFT JOIN principals p ON p.id = t.principal
    WHERE t.principal <> '' AND p.id IS NULL)
 + (SELECT count(*) FROM file_op_items o LEFT JOIN principals p ON p.id = o.principal
    WHERE o.principal <> '' AND p.id IS NULL)
 + (SELECT count(*) FROM jellyfin_user_mappings m LEFT JOIN principals p ON p.id = m.principal_uid WHERE p.id IS NULL)
 + (SELECT count(*) FROM immich_user_mappings m LEFT JOIN principals p ON p.id = m.principal_uid WHERE p.id IS NULL);
