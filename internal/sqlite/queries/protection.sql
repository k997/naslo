-- Fixed local Naslo-schema queries for backup tasks, recovery points, restore
-- publication facts, verification evidence, and the external repository registry.

-- name: InsertProtectionTask :execrows
INSERT INTO backup_tasks (
    uid, name, source, target, schedule_json, retention_json, enabled,
    last_scheduled_slot, revision, created_at, updated_at
)
VALUES (sqlc.arg('uid'), sqlc.arg('name'), sqlc.arg('source'), sqlc.arg('target'),
        sqlc.arg('schedule_json'), sqlc.arg('retention_json'), sqlc.arg('enabled'),
        '', 1, sqlc.arg('created_at'), sqlc.arg('updated_at'));

-- name: GetProtectionTask :one
SELECT uid, name, source, target, schedule_json, retention_json, enabled,
       last_scheduled_slot, revision, created_at, updated_at
FROM backup_tasks WHERE uid = sqlc.arg('uid');

-- name: ListProtectionTasks :many
SELECT uid, name, source, target, schedule_json, retention_json, enabled,
       last_scheduled_slot, revision, created_at, updated_at
FROM backup_tasks ORDER BY created_at ASC, uid ASC;

-- name: ListEnabledProtectionTasks :many
SELECT uid, name, source, target, schedule_json, retention_json, enabled,
       last_scheduled_slot, revision, created_at, updated_at
FROM backup_tasks WHERE enabled = 1 ORDER BY created_at ASC, uid ASC;

-- name: ConsumeProtectionTaskSlotCAS :execrows
UPDATE backup_tasks SET last_scheduled_slot = sqlc.arg('slot'), updated_at = sqlc.arg('updated_at')
WHERE uid = sqlc.arg('uid') AND last_scheduled_slot < sqlc.arg('slot');

-- name: InsertRecoveryPoint :execrows
INSERT INTO recovery_points (
    uid, task_uid, run_key, slot, tag, snapshot_id, manifest_root, manifest_digest,
    receipt_json, state, accessibility, integrity, verification, revision,
    captured_at, updated_at
)
VALUES (sqlc.arg('uid'), sqlc.arg('task_uid'), sqlc.arg('run_key'), sqlc.arg('slot'),
        sqlc.arg('tag'), sqlc.arg('snapshot_id'), sqlc.arg('manifest_root'),
        sqlc.arg('manifest_digest'), sqlc.arg('receipt_json'), sqlc.arg('state'),
        sqlc.arg('accessibility'), sqlc.arg('integrity'), sqlc.arg('verification'),
        1, sqlc.arg('captured_at'), sqlc.arg('updated_at'));

-- name: GetRecoveryPointByUID :one
SELECT uid, task_uid, run_key, slot, tag, snapshot_id, manifest_root,
       manifest_digest, receipt_json, state, accessibility, integrity, verification,
       revision, captured_at, updated_at
FROM recovery_points WHERE uid = sqlc.arg('uid');

-- name: GetRecoveryPointByRunKey :one
SELECT uid, task_uid, run_key, slot, tag, snapshot_id, manifest_root,
       manifest_digest, receipt_json, state, accessibility, integrity, verification,
       revision, captured_at, updated_at
FROM recovery_points WHERE run_key = sqlc.arg('run_key');

-- name: ListRecoveryPointsByTaskSnapshot :many
SELECT uid, task_uid, run_key, slot, tag, snapshot_id, manifest_root,
       manifest_digest, receipt_json, state, accessibility, integrity, verification,
       revision, captured_at, updated_at
FROM recovery_points
WHERE task_uid = sqlc.arg('task_uid') AND snapshot_id = sqlc.arg('snapshot_id')
ORDER BY uid ASC;

-- name: ListRecoveryPointsByTask :many
SELECT uid, task_uid, run_key, slot, tag, snapshot_id, manifest_root,
       manifest_digest, receipt_json, state, accessibility, integrity, verification,
       revision, captured_at, updated_at
FROM recovery_points WHERE task_uid = sqlc.arg('task_uid') ORDER BY captured_at ASC, uid ASC;

-- name: MarkRecoveryPointsRemoved :execrows
UPDATE recovery_points
SET state = sqlc.arg('state'), accessibility = sqlc.arg('accessibility'),
    revision = revision + 1, updated_at = sqlc.arg('updated_at')
WHERE task_uid = sqlc.arg('task_uid') AND snapshot_id = sqlc.arg('snapshot_id')
  AND state = sqlc.arg('from_state');

-- name: MarkRecoveryPointIntegrity :execrows
UPDATE recovery_points SET integrity = sqlc.arg('integrity'), revision = revision + 1,
    updated_at = sqlc.arg('updated_at')
WHERE task_uid = sqlc.arg('task_uid') AND snapshot_id = sqlc.arg('snapshot_id')
  AND integrity <> sqlc.arg('integrity');

-- name: MarkRecoveryPointMissing :execrows
UPDATE recovery_points SET accessibility = sqlc.arg('accessibility'), revision = revision + 1,
    updated_at = sqlc.arg('updated_at')
WHERE task_uid = sqlc.arg('task_uid') AND snapshot_id = sqlc.arg('snapshot_id')
  AND accessibility = sqlc.arg('from_accessibility') AND state = sqlc.arg('state');

-- name: GetExternalRepoIdentity :one
SELECT engine, location FROM external_backup_repos WHERE uid = sqlc.arg('uid');

-- name: GetExternalRepoByLocationExceptUID :one
SELECT uid FROM external_backup_repos
WHERE engine = sqlc.arg('engine') AND location = sqlc.arg('location')
  AND uid <> sqlc.arg('uid');

-- name: UpsertExternalRepo :execrows
INSERT INTO external_backup_repos (
    uid, engine, location, secret_ref, repo_id, format_version,
    engine_series, engine_version, snapshot_count, registered_at, last_verified_at
)
VALUES (sqlc.arg('uid'), sqlc.arg('engine'), sqlc.arg('location'), sqlc.arg('secret_ref'),
        sqlc.arg('repo_id'), sqlc.arg('format_version'), sqlc.arg('engine_series'),
        sqlc.arg('engine_version'), sqlc.arg('snapshot_count'), sqlc.arg('registered_at'),
        sqlc.arg('last_verified_at'))
ON CONFLICT (uid) DO UPDATE SET
    engine = excluded.engine,
    location = excluded.location,
    secret_ref = excluded.secret_ref,
    repo_id = excluded.repo_id,
    format_version = excluded.format_version,
    engine_series = excluded.engine_series,
    engine_version = excluded.engine_version,
    snapshot_count = excluded.snapshot_count,
    registered_at = excluded.registered_at,
    last_verified_at = excluded.last_verified_at;

-- name: GetExternalRepo :one
SELECT uid, engine, location, secret_ref, repo_id, format_version,
       engine_series, engine_version, snapshot_count, registered_at, last_verified_at
FROM external_backup_repos WHERE uid = sqlc.arg('uid');

-- name: ListExternalRepos :many
SELECT uid, engine, location, secret_ref, repo_id, format_version,
       engine_series, engine_version, snapshot_count, registered_at, last_verified_at
FROM external_backup_repos ORDER BY registered_at ASC, uid ASC;

-- name: DeleteExternalRepo :execrows
DELETE FROM external_backup_repos WHERE uid = sqlc.arg('uid');

-- name: InsertRestoreItem :execrows
INSERT INTO restore_items (plan_key, point_uid, rel_path, item_type, item_size, published_at)
VALUES (sqlc.arg('plan_key'), sqlc.arg('point_uid'), sqlc.arg('rel_path'),
        sqlc.arg('item_type'), sqlc.arg('item_size'), sqlc.arg('published_at'));

-- name: ListRestoreItemsByPlan :many
SELECT plan_key, point_uid, rel_path, item_type, item_size, published_at
FROM restore_items WHERE plan_key = sqlc.arg('plan_key') ORDER BY rel_path ASC;

-- name: GetRestoreItem :one
SELECT plan_key, point_uid, rel_path, item_type, item_size, published_at
FROM restore_items
WHERE plan_key = sqlc.arg('plan_key') AND rel_path = sqlc.arg('rel_path');

-- name: InsertVerifyEvidence :execrows
INSERT INTO verify_evidence (uid, point_uid, level, outcome, anchor_digest, evidence_json, created_at)
VALUES (sqlc.arg('uid'), sqlc.arg('point_uid'), sqlc.arg('level'), sqlc.arg('outcome'),
        sqlc.arg('anchor_digest'), sqlc.arg('evidence_json'), sqlc.arg('created_at'));

-- name: GetLatestVerifyEvidence :one
SELECT uid, point_uid, level, outcome, anchor_digest, evidence_json, created_at
FROM verify_evidence WHERE point_uid = sqlc.arg('point_uid') AND level = sqlc.arg('level')
ORDER BY created_at DESC, uid DESC LIMIT 1;

-- name: GetVerifyEvidenceByUID :one
SELECT uid, point_uid, level, outcome, anchor_digest, evidence_json, created_at
FROM verify_evidence WHERE uid = sqlc.arg('uid');

-- View leases: the recovery evidence of temp snapshot views (naslo-vk0m).
-- One row per (op, snapshot name); OPEN rows are the boot sweep's input.

-- name: InsertViewLease :execrows
INSERT INTO protection_view_leases (
    uid, op_id, run_key, space_uid, snapshot_name, state, outcome_note,
    created_at, settled_at
)
VALUES (sqlc.arg('uid'), sqlc.arg('op_id'), sqlc.arg('run_key'), sqlc.arg('space_uid'),
        sqlc.arg('snapshot_name'), 'OPEN', '', sqlc.arg('created_at'), '');

-- name: GetViewLeaseByUID :one
SELECT uid, op_id, run_key, space_uid, snapshot_name, state, outcome_note,
       created_at, settled_at
FROM protection_view_leases WHERE uid = sqlc.arg('uid');

-- name: ListOpenViewLeasesByOp :many
SELECT uid, op_id, run_key, space_uid, snapshot_name, state, outcome_note,
       created_at, settled_at
FROM protection_view_leases
WHERE op_id = sqlc.arg('op_id') AND state = 'OPEN'
ORDER BY created_at ASC, uid ASC;

-- name: ListOpenViewLeases :many
SELECT uid, op_id, run_key, space_uid, snapshot_name, state, outcome_note,
       created_at, settled_at
FROM protection_view_leases WHERE state = 'OPEN'
ORDER BY created_at ASC, uid ASC;

-- name: SettleViewLease :execrows
UPDATE protection_view_leases
SET state = sqlc.arg('state'), outcome_note = sqlc.arg('outcome_note'),
    settled_at = sqlc.arg('settled_at')
WHERE uid = sqlc.arg('uid') AND state = 'OPEN';

-- Unanchored engine snapshots (v087 protection_orphan_snapshots, naslo-qyrd6):
-- the pre-acceptance registration face. A row is written right after Capture
-- proves a snapshot id and settled ANCHORED once the ledger row lands; OPEN
-- rows are the retention/cleanup candidates and the re-observation entry.

-- name: InsertOrphanSnapshot :execrows
INSERT INTO protection_orphan_snapshots (
    uid, task_uid, run_key, slot, tag, snapshot_id, state, outcome_note,
    discovered_at, settled_at
)
VALUES (sqlc.arg('uid'), sqlc.arg('task_uid'), sqlc.arg('run_key'), sqlc.arg('slot'),
        sqlc.arg('tag'), sqlc.arg('snapshot_id'), 'OPEN', '',
        sqlc.arg('discovered_at'), '');

-- name: GetOrphanSnapshotByUID :one
SELECT uid, task_uid, run_key, slot, tag, snapshot_id, state, outcome_note,
       discovered_at, settled_at
FROM protection_orphan_snapshots WHERE uid = sqlc.arg('uid');

-- name: ListOrphanSnapshotsByTask :many
SELECT uid, task_uid, run_key, slot, tag, snapshot_id, state, outcome_note,
       discovered_at, settled_at
FROM protection_orphan_snapshots
WHERE task_uid = sqlc.arg('task_uid') AND state = sqlc.arg('state')
ORDER BY discovered_at ASC, uid ASC;

-- name: SettleOrphanSnapshot :execrows
UPDATE protection_orphan_snapshots
SET state = sqlc.arg('state'), outcome_note = sqlc.arg('outcome_note'),
    settled_at = sqlc.arg('settled_at')
WHERE uid = sqlc.arg('uid') AND state = 'OPEN';
