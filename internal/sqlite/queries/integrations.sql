-- Fixed local Naslo-schema queries for Immich and Jellyfin integration state.
-- These statements use only versioned integration tables from the local control
-- database schema; no runtime metadata or external-schema SQL exception applies.

-- name: PutJellyfinInstance :execrows
INSERT INTO jellyfin_instances (
    app_instance_uid, backend_instance_id, backend_version, supported_contract,
    management_secret_ref, bootstrap_secret_ref, config_fingerprint, base_url,
    created_at, updated_at
)
VALUES (
    sqlc.arg('app_instance_uid'), sqlc.arg('backend_instance_id'), sqlc.arg('backend_version'),
    sqlc.arg('supported_contract'), sqlc.arg('management_secret_ref'),
    sqlc.arg('bootstrap_secret_ref'), sqlc.arg('config_fingerprint'),
    sqlc.arg('base_url'), sqlc.arg('created_at'), sqlc.arg('updated_at')
)
ON CONFLICT(app_instance_uid) DO UPDATE SET
    backend_instance_id = excluded.backend_instance_id,
    backend_version = excluded.backend_version,
    supported_contract = excluded.supported_contract,
    management_secret_ref = excluded.management_secret_ref,
    bootstrap_secret_ref = excluded.bootstrap_secret_ref,
    config_fingerprint = excluded.config_fingerprint,
    base_url = excluded.base_url,
    updated_at = excluded.updated_at;

-- name: GetJellyfinInstance :one
SELECT app_instance_uid, backend_instance_id, backend_version, supported_contract,
       management_secret_ref, bootstrap_secret_ref, config_fingerprint, base_url,
       created_at, updated_at
FROM jellyfin_instances
WHERE app_instance_uid = sqlc.arg('app_instance_uid');

-- name: ListJellyfinInstances :many
SELECT app_instance_uid, backend_instance_id, backend_version, supported_contract,
       management_secret_ref, bootstrap_secret_ref, config_fingerprint, base_url,
       created_at, updated_at
FROM jellyfin_instances
ORDER BY app_instance_uid;

-- DeleteJellyfinInstance is the inverse of PutJellyfinInstance (naslo-z7qd):
-- an official app's uninstall stops advertising the integration instance.
-- 0 rows = the row was already absent (idempotent); the caller settles the
-- end state by reading the absence back.
-- name: DeleteJellyfinInstance :execrows
DELETE FROM jellyfin_instances
WHERE app_instance_uid = sqlc.arg('app_instance_uid');

-- name: PutJellyfinUserMapping :execrows
INSERT INTO jellyfin_user_mappings (
    app_instance_uid, principal_uid, backend_user_id, backend_name, updated_at
)
VALUES (
    sqlc.arg('app_instance_uid'), sqlc.arg('principal_uid'), sqlc.arg('backend_user_id'),
    sqlc.arg('backend_name'), sqlc.arg('updated_at')
)
ON CONFLICT(app_instance_uid, principal_uid) DO UPDATE SET
    backend_user_id = excluded.backend_user_id,
    backend_name = excluded.backend_name,
    updated_at = excluded.updated_at;

-- name: GetJellyfinUserMapping :one
SELECT app_instance_uid, principal_uid, backend_user_id, backend_name, updated_at
FROM jellyfin_user_mappings
WHERE app_instance_uid = sqlc.arg('app_instance_uid')
  AND principal_uid = sqlc.arg('principal_uid');

-- name: ListJellyfinUserMappings :many
SELECT app_instance_uid, principal_uid, backend_user_id, backend_name, updated_at
FROM jellyfin_user_mappings
WHERE app_instance_uid = sqlc.arg('app_instance_uid')
ORDER BY principal_uid;

-- name: PutJellyfinSessionBinding :execrows
INSERT INTO jellyfin_session_bindings (
    session_id, app_instance_uid, principal_uid, backend_session_ref, updated_at
)
VALUES (
    sqlc.arg('session_id'), sqlc.arg('app_instance_uid'), sqlc.arg('principal_uid'),
    sqlc.arg('backend_session_ref'), sqlc.arg('updated_at')
)
ON CONFLICT(session_id) DO UPDATE SET
    app_instance_uid = excluded.app_instance_uid,
    principal_uid = excluded.principal_uid,
    backend_session_ref = excluded.backend_session_ref,
    updated_at = excluded.updated_at;

-- name: GetJellyfinSessionBinding :one
SELECT session_id, app_instance_uid, principal_uid, backend_session_ref, updated_at
FROM jellyfin_session_bindings
WHERE session_id = sqlc.arg('session_id');

-- name: DeleteJellyfinSessionBinding :execrows
DELETE FROM jellyfin_session_bindings
WHERE session_id = sqlc.arg('session_id');

-- name: PutJellyfinLibraryBinding :execrows
INSERT INTO jellyfin_library_bindings (
    app_instance_uid, library_uid, jellyfin_library_id, jellyfin_name, collection_type,
    mount_path, shared_folders, allowed_principals, updated_at
)
VALUES (
    sqlc.arg('app_instance_uid'), sqlc.arg('library_uid'), sqlc.arg('jellyfin_library_id'),
    sqlc.arg('jellyfin_name'), sqlc.arg('collection_type'), sqlc.arg('mount_path'),
    sqlc.arg('shared_folders'), sqlc.arg('allowed_principals'), sqlc.arg('updated_at')
)
ON CONFLICT(app_instance_uid, library_uid) DO UPDATE SET
    jellyfin_library_id = excluded.jellyfin_library_id,
    jellyfin_name = excluded.jellyfin_name,
    collection_type = excluded.collection_type,
    mount_path = excluded.mount_path,
    shared_folders = excluded.shared_folders,
    allowed_principals = excluded.allowed_principals,
    updated_at = excluded.updated_at;

-- name: GetJellyfinLibraryBinding :one
SELECT app_instance_uid, library_uid, jellyfin_library_id, jellyfin_name, collection_type,
       mount_path, shared_folders, allowed_principals, updated_at
FROM jellyfin_library_bindings
WHERE app_instance_uid = sqlc.arg('app_instance_uid')
  AND library_uid = sqlc.arg('library_uid');

-- name: ListJellyfinLibraryBindings :many
SELECT app_instance_uid, library_uid, jellyfin_library_id, jellyfin_name, collection_type,
       mount_path, shared_folders, allowed_principals, updated_at
FROM jellyfin_library_bindings
WHERE app_instance_uid = sqlc.arg('app_instance_uid')
ORDER BY library_uid;

-- name: DeleteJellyfinLibraryBinding :execrows
DELETE FROM jellyfin_library_bindings
WHERE app_instance_uid = sqlc.arg('app_instance_uid')
  AND library_uid = sqlc.arg('library_uid');

-- name: PutJellyfinAccessRevocation :execrows
INSERT INTO jellyfin_access_revocations (app_instance_uid, principal_uid, revoked_at)
VALUES (sqlc.arg('app_instance_uid'), sqlc.arg('principal_uid'), sqlc.arg('revoked_at'))
ON CONFLICT(app_instance_uid, principal_uid) DO UPDATE SET
    revoked_at = excluded.revoked_at;

-- name: GetJellyfinAccessRevocation :one
SELECT app_instance_uid, principal_uid, revoked_at
FROM jellyfin_access_revocations
WHERE app_instance_uid = sqlc.arg('app_instance_uid')
  AND principal_uid = sqlc.arg('principal_uid');

-- name: ListJellyfinPrincipalSessionBindings :many
SELECT session_id, app_instance_uid, principal_uid, backend_session_ref, updated_at
FROM jellyfin_session_bindings
WHERE app_instance_uid = sqlc.arg('app_instance_uid')
  AND principal_uid = sqlc.arg('principal_uid')
ORDER BY session_id;

-- name: DeleteJellyfinPrincipalSessionBindings :execrows
DELETE FROM jellyfin_session_bindings
WHERE app_instance_uid = sqlc.arg('app_instance_uid')
  AND principal_uid = sqlc.arg('principal_uid');

-- Jellyfin collection ownership (naslo-au18): BoxSet write verbs run on the
-- management key and the upstream applies no owner check, so naslo registers
-- the creator of every collection it creates and gates later writes on it.
-- The row is written by MediaCreateCollection and removed after a verified
-- MediaDeleteCollection; absence means the collection was not created through
-- naslo and write verbs refuse it (fail-closed).
-- name: PutJellyfinCollectionOwnership :execrows
INSERT INTO jellyfin_collection_ownerships (app_instance_uid, collection_id, backend_user_id, updated_at)
VALUES (sqlc.arg('app_instance_uid'), sqlc.arg('collection_id'), sqlc.arg('backend_user_id'), sqlc.arg('updated_at'))
ON CONFLICT(app_instance_uid, collection_id) DO UPDATE SET
    backend_user_id = excluded.backend_user_id,
    updated_at = excluded.updated_at;

-- name: GetJellyfinCollectionOwnership :one
SELECT app_instance_uid, collection_id, backend_user_id, updated_at
FROM jellyfin_collection_ownerships
WHERE app_instance_uid = sqlc.arg('app_instance_uid')
  AND collection_id = sqlc.arg('collection_id');

-- name: DeleteJellyfinCollectionOwnership :execrows
DELETE FROM jellyfin_collection_ownerships
WHERE app_instance_uid = sqlc.arg('app_instance_uid')
  AND collection_id = sqlc.arg('collection_id');

-- name: PutImmichInstance :execrows
INSERT INTO immich_instances (
    app_instance_uid, backend_instance_id, backend_version, supported_contract,
    management_secret_ref, bootstrap_secret_ref, allow_setup_baseline,
    config_fingerprint, base_url, created_at, updated_at
)
VALUES (
    sqlc.arg('app_instance_uid'), sqlc.arg('backend_instance_id'), sqlc.arg('backend_version'),
    sqlc.arg('supported_contract'), sqlc.arg('management_secret_ref'),
    sqlc.arg('bootstrap_secret_ref'), sqlc.arg('allow_setup_baseline'),
    sqlc.arg('config_fingerprint'), sqlc.arg('base_url'),
    sqlc.arg('created_at'), sqlc.arg('updated_at')
)
ON CONFLICT(app_instance_uid) DO UPDATE SET
    backend_instance_id = excluded.backend_instance_id,
    backend_version = excluded.backend_version,
    supported_contract = excluded.supported_contract,
    management_secret_ref = excluded.management_secret_ref,
    bootstrap_secret_ref = excluded.bootstrap_secret_ref,
    config_fingerprint = excluded.config_fingerprint,
    base_url = excluded.base_url,
    updated_at = excluded.updated_at;

-- name: GetImmichInstance :one
SELECT app_instance_uid, backend_instance_id, backend_version, supported_contract,
       management_secret_ref, bootstrap_secret_ref, allow_setup_baseline,
       config_fingerprint, base_url, created_at, updated_at
FROM immich_instances
WHERE app_instance_uid = sqlc.arg('app_instance_uid');

-- name: ListImmichInstances :many
SELECT app_instance_uid, backend_instance_id, backend_version, supported_contract,
       management_secret_ref, bootstrap_secret_ref, allow_setup_baseline,
       config_fingerprint, base_url, created_at, updated_at
FROM immich_instances
ORDER BY app_instance_uid;

-- DeleteImmichInstance is the inverse of PutImmichInstance (naslo-z7qd;
-- same batch and shape as DeleteJellyfinInstance, separately implemented
-- without shared code). 0 rows = the row was already absent (idempotent).
-- name: DeleteImmichInstance :execrows
DELETE FROM immich_instances
WHERE app_instance_uid = sqlc.arg('app_instance_uid');

-- name: GetImmichSetupBaseline :one
SELECT allow_setup_baseline
FROM immich_instances
WHERE app_instance_uid = sqlc.arg('app_instance_uid');

-- name: UpdateImmichSetupBaseline :execrows
UPDATE immich_instances
SET allow_setup_baseline = sqlc.arg('allow_setup_baseline'),
    updated_at = sqlc.arg('updated_at')
WHERE app_instance_uid = sqlc.arg('app_instance_uid');

-- name: PutImmichUserMapping :execrows
INSERT INTO immich_user_mappings (
    app_instance_uid, principal_uid, backend_user_id, backend_email, backend_name,
    password_secret_ref, updated_at
)
VALUES (
    sqlc.arg('app_instance_uid'), sqlc.arg('principal_uid'), sqlc.arg('backend_user_id'),
    sqlc.arg('backend_email'), sqlc.arg('backend_name'), sqlc.arg('password_secret_ref'),
    sqlc.arg('updated_at')
)
ON CONFLICT(app_instance_uid, principal_uid) DO UPDATE SET
    backend_user_id = excluded.backend_user_id,
    backend_email = excluded.backend_email,
    backend_name = excluded.backend_name,
    password_secret_ref = excluded.password_secret_ref,
    updated_at = excluded.updated_at;

-- name: GetImmichUserMapping :one
SELECT app_instance_uid, principal_uid, backend_user_id, backend_email,
       backend_name, password_secret_ref, updated_at
FROM immich_user_mappings
WHERE app_instance_uid = sqlc.arg('app_instance_uid')
  AND principal_uid = sqlc.arg('principal_uid');

-- name: ListImmichUserMappings :many
SELECT app_instance_uid, principal_uid, backend_user_id, backend_email,
       backend_name, password_secret_ref, updated_at
FROM immich_user_mappings
WHERE app_instance_uid = sqlc.arg('app_instance_uid')
ORDER BY principal_uid;

-- name: PutImmichSessionBinding :execrows
INSERT INTO immich_session_bindings (
    session_id, app_instance_uid, principal_uid, backend_session_ref, updated_at
)
VALUES (
    sqlc.arg('session_id'), sqlc.arg('app_instance_uid'), sqlc.arg('principal_uid'),
    sqlc.arg('backend_session_ref'), sqlc.arg('updated_at')
)
ON CONFLICT(session_id) DO UPDATE SET
    app_instance_uid = excluded.app_instance_uid,
    principal_uid = excluded.principal_uid,
    backend_session_ref = excluded.backend_session_ref,
    updated_at = excluded.updated_at;

-- name: GetImmichSessionBinding :one
SELECT session_id, app_instance_uid, principal_uid, backend_session_ref, updated_at
FROM immich_session_bindings
WHERE session_id = sqlc.arg('session_id');

-- name: DeleteImmichSessionBinding :execrows
DELETE FROM immich_session_bindings
WHERE session_id = sqlc.arg('session_id');

-- name: PutImmichAccessRevocation :execrows
INSERT INTO immich_access_revocations (app_instance_uid, principal_uid, revoked_at)
VALUES (sqlc.arg('app_instance_uid'), sqlc.arg('principal_uid'), sqlc.arg('revoked_at'))
ON CONFLICT(app_instance_uid, principal_uid) DO UPDATE SET
    revoked_at = excluded.revoked_at;

-- name: GetImmichAccessRevocation :one
SELECT app_instance_uid, principal_uid, revoked_at
FROM immich_access_revocations
WHERE app_instance_uid = sqlc.arg('app_instance_uid')
  AND principal_uid = sqlc.arg('principal_uid');

-- name: ListImmichPrincipalSessionBindings :many
SELECT session_id, app_instance_uid, principal_uid, backend_session_ref, updated_at
FROM immich_session_bindings
WHERE app_instance_uid = sqlc.arg('app_instance_uid')
  AND principal_uid = sqlc.arg('principal_uid')
ORDER BY session_id;

-- name: DeleteImmichPrincipalSessionBindings :execrows
DELETE FROM immich_session_bindings
WHERE app_instance_uid = sqlc.arg('app_instance_uid')
  AND principal_uid = sqlc.arg('principal_uid');

-- ONLYOFFICE Document Server external-instance connect row (naslo-wsgw7).
-- One fixed-key row per deployment: the row IS the "exactly one instance"
-- policy (upsert converges duplicate connects onto the same line).

-- name: PutOnlyOfficeInstance :execrows
INSERT INTO onlyoffice_instances (
    app_instance_uid, base_url, callback_base_url, jwt_secret_ref,
    backend_version, supported_contract, created_at, updated_at
)
VALUES (
    sqlc.arg('app_instance_uid'), sqlc.arg('base_url'), sqlc.arg('callback_base_url'),
    sqlc.arg('jwt_secret_ref'), sqlc.arg('backend_version'),
    sqlc.arg('supported_contract'), sqlc.arg('created_at'), sqlc.arg('updated_at')
)
ON CONFLICT(app_instance_uid) DO UPDATE SET
    base_url = excluded.base_url,
    callback_base_url = excluded.callback_base_url,
    jwt_secret_ref = excluded.jwt_secret_ref,
    backend_version = excluded.backend_version,
    supported_contract = excluded.supported_contract,
    updated_at = excluded.updated_at;

-- name: GetOnlyOfficeInstance :one
SELECT app_instance_uid, base_url, callback_base_url, jwt_secret_ref,
       backend_version, supported_contract, created_at, updated_at
FROM onlyoffice_instances
WHERE app_instance_uid = sqlc.arg('app_instance_uid');

-- name: ListOnlyOfficeInstances :many
SELECT app_instance_uid, base_url, callback_base_url, jwt_secret_ref,
       backend_version, supported_contract, created_at, updated_at
FROM onlyoffice_instances
ORDER BY app_instance_uid;

-- name: DeleteOnlyOfficeInstance :execrows
DELETE FROM onlyoffice_instances
WHERE app_instance_uid = sqlc.arg('app_instance_uid');
