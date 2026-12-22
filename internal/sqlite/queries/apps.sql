-- Fixed app-domain queries over the local Naslo schema.

-- name: GetActiveAppByComposePath :one
SELECT id
FROM apps
WHERE compose_path = sqlc.arg('compose_path') AND status = 'Active';

-- InsertApp (naslo-q8s4p): compose_project rides the import registration;
-- management is born '' (never taken over) - the takeover verb's CAS is the
-- only writer of 'TakenOver'.
-- name: InsertApp :execrows
INSERT INTO apps (
    id, name, kind, status, compose_path, compose_fingerprint,
    compose_project, management,
    data_dir, custom_data_dir, data_destroyed_at, entity_version, created_at, updated_at
)
VALUES (
    sqlc.arg('id'), sqlc.arg('name'), sqlc.arg('kind'), sqlc.arg('status'),
    sqlc.arg('compose_path'), sqlc.arg('compose_fingerprint'),
    sqlc.arg('compose_project'), '',
    sqlc.arg('data_dir'),
    sqlc.arg('custom_data_dir'), '', 1, sqlc.arg('created_at'), sqlc.arg('updated_at')
);

-- name: GetAppByID :one
SELECT id, name, kind, status, compose_path, compose_fingerprint,
       data_dir, custom_data_dir, data_destroyed_at,
       entity_version, created_at, updated_at,
       compose_project, management
FROM apps
WHERE id = sqlc.arg('id');

-- name: ListActiveApps :many
SELECT id, name, kind, status, compose_path, compose_fingerprint,
       data_dir, custom_data_dir, data_destroyed_at,
       entity_version, created_at, updated_at,
       compose_project, management
FROM apps
WHERE status = 'Active'
ORDER BY name, id;

-- TakeOverAppCAS (naslo-q8s4p): the explicit takeover's one-transaction row
-- CAS. The domain gates (confirm boolean, If-Match anchor, live engine
-- re-verification, declaration re-admission) all run BEFORE this statement;
-- the WHERE re-pins the invariants that matter at write time: same row, same
-- version, still Active, still an ExternalCompose registration, the recorded
-- compose_project anchor present, and not already taken over. Zero rows = a
-- moved anchor; the domain attributes the miss against the current row.
-- name: TakeOverAppCAS :execrows
UPDATE apps
SET management = 'TakenOver',
    entity_version = entity_version + 1,
    updated_at = sqlc.arg('updated_at')
WHERE id = sqlc.arg('id')
  AND entity_version = sqlc.arg('entity_version')
  AND status = 'Active'
  AND kind = 'ExternalCompose'
  AND compose_project <> ''
  AND management = '';

-- name: AcknowledgeAppComposeCAS :execrows
UPDATE apps
SET compose_fingerprint = sqlc.arg('compose_fingerprint'),
    entity_version = entity_version + 1,
    updated_at = sqlc.arg('updated_at')
WHERE id = sqlc.arg('id') AND entity_version = sqlc.arg('entity_version');

-- name: UpdateActiveAppComposeCAS :execrows
UPDATE apps
SET compose_fingerprint = sqlc.arg('compose_fingerprint'),
    entity_version = entity_version + 1,
    updated_at = sqlc.arg('updated_at')
WHERE id = sqlc.arg('id')
  AND entity_version = sqlc.arg('entity_version')
  AND status = 'Active';

-- name: UninstallActiveAppCAS :execrows
UPDATE apps
SET status = 'Uninstalled',
    entity_version = entity_version + 1,
    updated_at = sqlc.arg('updated_at')
WHERE id = sqlc.arg('id')
  AND entity_version = sqlc.arg('entity_version')
  AND status = 'Active';

-- name: DestroyUninstalledAppDataCAS :execrows
UPDATE apps
SET data_destroyed_at = sqlc.arg('data_destroyed_at'),
    entity_version = entity_version + 1,
    updated_at = sqlc.arg('updated_at')
WHERE id = sqlc.arg('id')
  AND entity_version = sqlc.arg('entity_version')
  AND status = 'Uninstalled';

-- name: InsertAppVolume :execrows
INSERT INTO app_volumes (id, app_id, target, ref_kind, ref_uid, ref_path, created_at)
VALUES (
    sqlc.arg('id'), sqlc.arg('app_id'), sqlc.arg('target'), sqlc.arg('ref_kind'),
    sqlc.arg('ref_uid'), sqlc.arg('ref_path'), sqlc.arg('created_at')
);

-- name: GetAppVolumeByID :one
SELECT id, app_id, target, ref_kind, ref_uid, ref_path, created_at
FROM app_volumes
WHERE id = sqlc.arg('id');

-- name: CountStorageSpaceByID :one
SELECT count(*) FROM storage_spaces WHERE id = sqlc.arg('id');

-- name: GetSharedFolderStatus :one
SELECT status FROM shared_folders WHERE id = sqlc.arg('id');

-- name: DeleteAppVolume :execrows
DELETE FROM app_volumes
WHERE id = sqlc.arg('id') AND app_id = sqlc.arg('app_id');

-- name: ListAppVolumes :many
SELECT id, app_id, target, ref_kind, ref_uid, ref_path, created_at
FROM app_volumes
WHERE app_id = sqlc.arg('app_id')
ORDER BY target, id;

-- name: InsertAppCatalogSource :execrows
INSERT INTO app_catalog_sources (id, name, kind, url, created_at)
VALUES (sqlc.arg('id'), sqlc.arg('name'), sqlc.arg('kind'), sqlc.arg('url'), sqlc.arg('created_at'));

-- name: DeleteAppCatalogSource :execrows
DELETE FROM app_catalog_sources WHERE id = sqlc.arg('id');

-- name: ListAppCatalogSources :many
SELECT id, name, kind, url, created_at, store_id
FROM app_catalog_sources
ORDER BY name, id;

-- name: GetAppCatalogSourceByID :one
SELECT id, name, kind, url, created_at, store_id
FROM app_catalog_sources
WHERE id = sqlc.arg('id');

-- name: BindAppCatalogStoreID :execrows
UPDATE app_catalog_sources
SET store_id = sqlc.arg('store_id')
WHERE id = sqlc.arg('id') AND store_id = '';

-- name: GetAppCatalogInstallByIdempotencyKey :one
SELECT idempotency_key, request_hash, app_uid, source_uid, source_kind,
       entry_json, created_at
FROM app_catalog_installs
WHERE idempotency_key = sqlc.arg('idempotency_key');

-- name: InsertAppCatalogInstall :execrows
INSERT INTO app_catalog_installs (
    idempotency_key, request_hash, app_uid, source_uid, source_kind, entry_json, created_at
)
VALUES (
    sqlc.arg('idempotency_key'), sqlc.arg('request_hash'), sqlc.arg('app_uid'),
    sqlc.arg('source_uid'), sqlc.arg('source_kind'), sqlc.arg('entry_json'), sqlc.arg('created_at')
);

-- name: InsertUpgradeJournal :execrows
INSERT INTO app_upgrade_journals (
    id, app_uid, phase, effect_issued, evidence, recovery_eligibility,
    settled_outcome, from_generation, to_generation, created_at, updated_at
)
VALUES (
    sqlc.arg('id'), sqlc.arg('app_uid'), sqlc.arg('phase'), sqlc.arg('effect_issued'),
    sqlc.arg('evidence'), sqlc.arg('recovery_eligibility'), sqlc.arg('settled_outcome'),
    sqlc.arg('from_generation'), sqlc.arg('to_generation'),
    sqlc.arg('created_at'), sqlc.arg('updated_at')
);

-- name: GetActiveUpgradeJournalByApp :one
SELECT id, app_uid, phase, effect_issued, evidence, recovery_eligibility,
       settled_outcome, from_generation, to_generation, created_at, updated_at
FROM app_upgrade_journals
WHERE app_uid = sqlc.arg('app_uid') AND settled_outcome IN ('', 'uncertain')
ORDER BY created_at DESC;

-- name: GetLatestUpgradeJournalByApp :one
SELECT id, app_uid, phase, effect_issued, evidence, recovery_eligibility,
       settled_outcome, from_generation, to_generation, created_at, updated_at
FROM app_upgrade_journals
WHERE app_uid = sqlc.arg('app_uid')
ORDER BY created_at DESC;

-- name: GetUpgradeJournalByID :one
SELECT id, app_uid, phase, effect_issued, evidence, recovery_eligibility,
       settled_outcome, from_generation, to_generation, created_at, updated_at
FROM app_upgrade_journals
WHERE id = sqlc.arg('id');

-- name: AdvanceUpgradeJournalPhase :execrows
UPDATE app_upgrade_journals
SET phase = sqlc.arg('phase'),
    effect_issued = sqlc.arg('effect_issued'),
    evidence = sqlc.arg('evidence'),
    recovery_eligibility = sqlc.arg('recovery_eligibility'),
    updated_at = sqlc.arg('updated_at')
WHERE id = sqlc.arg('id') AND settled_outcome IN ('', 'uncertain');

-- name: SettleUpgradeJournal :execrows
UPDATE app_upgrade_journals
SET phase = sqlc.arg('phase'),
    evidence = sqlc.arg('evidence'),
    settled_outcome = sqlc.arg('settled_outcome'),
    recovery_eligibility = sqlc.arg('recovery_eligibility'),
    updated_at = sqlc.arg('updated_at')
WHERE id = sqlc.arg('id') AND settled_outcome IN ('', 'uncertain');

-- name: AppendUpgradeJournalEvidence :execrows
UPDATE app_upgrade_journals
SET evidence = sqlc.arg('evidence'),
    updated_at = sqlc.arg('updated_at')
WHERE id = sqlc.arg('id');
