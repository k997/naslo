-- Provider instance registration, authorization, and identity continuity.

-- name: InsertInstanceRegistration :execrows
INSERT INTO provider_instances (
    id, provider, backend_identity, creation, creation_marker,
    identity_state, observed_identity, dispute_reason, created_at, updated_at
)
VALUES (
    sqlc.arg('id'), sqlc.arg('provider'), sqlc.arg('backend_identity'),
    sqlc.arg('creation'), sqlc.arg('creation_marker'), sqlc.arg('identity_state'),
    '', '', sqlc.arg('created_at'), sqlc.arg('updated_at')
);

-- name: DeleteInstanceRegistration :execrows
DELETE FROM provider_instances WHERE id = sqlc.arg('id');

-- name: ListInstanceRegistrations :many
SELECT id, provider, backend_identity, creation, creation_marker,
       identity_state, observed_identity, dispute_reason, created_at, updated_at
FROM provider_instances
ORDER BY provider, id;

-- name: GetInstanceRegistrationByID :one
SELECT id, provider, backend_identity, creation, creation_marker,
       identity_state, observed_identity, dispute_reason, created_at, updated_at
FROM provider_instances
WHERE id = sqlc.arg('id');

-- name: GetInstanceRegistrationByIdentity :one
SELECT id, provider, backend_identity, creation, creation_marker,
       identity_state, observed_identity, dispute_reason, created_at, updated_at
FROM provider_instances
WHERE provider = sqlc.arg('provider') AND backend_identity = sqlc.arg('backend_identity');

-- name: RecordInstanceIdentityDispute :execrows
UPDATE provider_instances
SET identity_state = sqlc.arg('identity_state'),
    observed_identity = sqlc.arg('observed_identity'),
    dispute_reason = sqlc.arg('dispute_reason'),
    updated_at = sqlc.arg('updated_at')
WHERE id = sqlc.arg('id');

-- name: ReconfirmInstanceIdentityCAS :execrows
UPDATE provider_instances
SET backend_identity = sqlc.arg('backend_identity'), identity_state = sqlc.arg('identity_state'),
    observed_identity = '', dispute_reason = '', updated_at = sqlc.arg('updated_at')
WHERE id = sqlc.arg('id') AND identity_state = sqlc.arg('expected_identity_state')
  AND observed_identity = sqlc.arg('expected_observed_identity');

-- Durable floor of the common config version epoch (naslo-tper): one row
-- per instance holds the last settled (fingerprint, epoch). The in-process
-- epoch resumes from this floor so a restart never recounts from 1; writes
-- only advance (a regression is a typed invariant break).

-- name: ListInstanceConfigVersions :many
SELECT instance_uid, fingerprint, epoch, updated_at
FROM instance_config_versions;

-- name: GetInstanceConfigVersion :one
SELECT instance_uid, fingerprint, epoch, updated_at
FROM instance_config_versions
WHERE instance_uid = sqlc.arg('instance_uid');

-- name: UpsertInstanceConfigVersionIfAdvance :execrows
INSERT INTO instance_config_versions (instance_uid, fingerprint, epoch, updated_at)
VALUES (sqlc.arg('instance_uid'), sqlc.arg('fingerprint'), sqlc.arg('epoch'), sqlc.arg('updated_at'))
ON CONFLICT (instance_uid) DO UPDATE SET
    fingerprint = excluded.fingerprint,
    epoch = excluded.epoch,
    updated_at = excluded.updated_at
WHERE excluded.epoch > instance_config_versions.epoch;
