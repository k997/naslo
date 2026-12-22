-- Fixed sync-domain persistence queries. The two batched projection queries in
-- internal/domain/sync/query.go keep a handwritten variable-length IN list:
-- sqlc's SQLite driver does not support sqlc.slice.

-- name: InsertSyncJob :execrows
INSERT INTO sync_jobs (uid, spec_json, source_storage, destination_storage,
    filter_revision, created_at, updated_at)
VALUES (sqlc.arg('uid'), sqlc.arg('spec_json'), sqlc.arg('source_storage'),
    sqlc.arg('destination_storage'), sqlc.arg('filter_revision'),
    sqlc.arg('created_at'), sqlc.arg('updated_at'));

-- name: GetSyncJob :one
SELECT uid, spec_json, source_storage, destination_storage, filter_revision,
       last_scheduled_slot, delete_authorized_at, paused, created_at, updated_at
FROM sync_jobs WHERE uid = sqlc.arg('uid');

-- name: GetSyncJobScheduleSlot :one
SELECT last_scheduled_slot FROM sync_jobs WHERE uid = sqlc.arg('uid');

-- name: InsertSyncRun :exec
INSERT INTO sync_runs (uid, job_uid, state, source_identity_digest,
    destination_identity_digest, scan_id, coverage_json, baseline_head,
    created_at, updated_at)
VALUES (sqlc.arg('uid'), sqlc.arg('job_uid'), sqlc.arg('state'),
    sqlc.arg('source_identity_digest'), sqlc.arg('destination_identity_digest'),
    sqlc.arg('scan_id'), sqlc.arg('coverage_json'), sqlc.arg('baseline_head'),
    sqlc.arg('created_at'), sqlc.arg('updated_at'));

-- name: GetSyncRunForTransition :one
SELECT uid, job_uid, source_identity_digest, destination_identity_digest,
       scan_id, coverage_json, baseline_head, state, updated_at
FROM sync_runs WHERE uid = sqlc.arg('uid');

-- name: UpdateSyncRunStateCAS :execrows
UPDATE sync_runs
SET source_identity_digest = sqlc.arg('source_identity_digest'),
    destination_identity_digest = sqlc.arg('destination_identity_digest'),
    scan_id = sqlc.arg('scan_id'), coverage_json = sqlc.arg('coverage_json'),
    baseline_head = sqlc.arg('baseline_head'), state = sqlc.arg('state'),
    updated_at = sqlc.arg('updated_at')
WHERE uid = sqlc.arg('uid') AND state = sqlc.arg('expected_state');

-- name: GetActiveSyncRun :one
SELECT uid, state, updated_at
FROM sync_runs
WHERE job_uid = sqlc.arg('job_uid')
  AND state IN ('IDLE','SCANNING','PLANNED','APPLYING','VERIFYING')
ORDER BY created_at DESC LIMIT 1;

-- name: SetSyncRunCoverage :execrows
UPDATE sync_runs
SET coverage_json = sqlc.arg('coverage_json'), updated_at = sqlc.arg('updated_at')
WHERE uid = sqlc.arg('uid');

-- name: ListSyncItems :many
SELECT job_uid, path_key, source_identity, source_version, destination_identity,
       destination_version, last_transferred_hash, last_success_run,
       item_action_id, state, updated_at
FROM sync_items WHERE job_uid = sqlc.arg('job_uid');

-- name: GetSyncItem :one
SELECT job_uid, path_key, source_identity, source_version, destination_identity,
       destination_version, last_transferred_hash, last_success_run,
       item_action_id, state, updated_at
FROM sync_items
WHERE job_uid = sqlc.arg('job_uid') AND path_key = sqlc.arg('path_key');

-- name: UpsertPreparedSyncItem :exec
INSERT INTO sync_items (job_uid, path_key, source_identity, source_version,
    destination_identity, last_transferred_hash, item_action_id, state, updated_at)
VALUES (sqlc.arg('job_uid'), sqlc.arg('path_key'), sqlc.arg('source_identity'),
    sqlc.arg('source_version'), sqlc.arg('destination_identity'),
    sqlc.arg('last_transferred_hash'), sqlc.arg('item_action_id'),
    sqlc.arg('state'), sqlc.arg('updated_at'))
ON CONFLICT (job_uid, path_key) DO UPDATE SET
    source_identity = excluded.source_identity,
    source_version = excluded.source_version,
    destination_identity = excluded.destination_identity,
    last_transferred_hash = excluded.last_transferred_hash,
    item_action_id = excluded.item_action_id,
    state = excluded.state,
    updated_at = excluded.updated_at;

-- name: CommitSyncItem :execrows
UPDATE sync_items
SET destination_version = sqlc.arg('destination_version'),
    last_transferred_hash = sqlc.arg('last_transferred_hash'),
    last_success_run = sqlc.arg('last_success_run'), state = sqlc.arg('state'),
    updated_at = sqlc.arg('updated_at')
WHERE job_uid = sqlc.arg('job_uid') AND path_key = sqlc.arg('path_key');

-- name: SetSyncItemState :execrows
UPDATE sync_items SET state = sqlc.arg('state'), updated_at = sqlc.arg('updated_at')
WHERE job_uid = sqlc.arg('job_uid') AND path_key = sqlc.arg('path_key');

-- name: RefreshKeptEqualSyncItemCAS :execrows
UPDATE sync_items
SET source_identity = sqlc.arg('source_identity'), source_version = sqlc.arg('source_version'),
    destination_identity = sqlc.arg('destination_identity'), destination_version = sqlc.arg('destination_version'),
    last_transferred_hash = sqlc.arg('last_transferred_hash'),
    last_success_run = sqlc.arg('last_success_run'), item_action_id = '',
    state = sqlc.arg('state'), updated_at = sqlc.arg('updated_at')
WHERE job_uid = sqlc.arg('job_uid') AND path_key = sqlc.arg('path_key')
  AND state IN (sqlc.arg('expected_synced'), sqlc.arg('expected_kept_remote'));

-- name: DeleteSyncBaselineItem :exec
DELETE FROM sync_items
WHERE job_uid = sqlc.arg('job_uid') AND path_key = sqlc.arg('path_key');

-- name: DeleteSyncItemsForJob :exec
DELETE FROM sync_items WHERE job_uid = sqlc.arg('job_uid');

-- name: InsertSyncBaselineItem :exec
INSERT INTO sync_items (job_uid, path_key, source_identity, source_version,
    destination_identity, destination_version, last_transferred_hash,
    last_success_run, item_action_id, state, updated_at)
VALUES (sqlc.arg('job_uid'), sqlc.arg('path_key'), sqlc.arg('source_identity'),
    sqlc.arg('source_version'), sqlc.arg('destination_identity'),
    sqlc.arg('destination_version'), sqlc.arg('last_transferred_hash'),
    sqlc.arg('last_success_run'), sqlc.arg('item_action_id'), sqlc.arg('state'),
    sqlc.arg('updated_at'));

-- name: InsertSyncConflict :exec
INSERT INTO sync_conflicts (uid, job_uid, run_uid, path_key, source_digest,
    destination_digest, detail_json, state, created_at, updated_at)
VALUES (sqlc.arg('uid'), sqlc.arg('job_uid'), sqlc.arg('run_uid'),
    sqlc.arg('path_key'), sqlc.arg('source_digest'), sqlc.arg('destination_digest'),
    sqlc.arg('detail_json'), 'OPEN', sqlc.arg('created_at'), sqlc.arg('updated_at'));

-- name: CountOpenSyncConflicts :one
SELECT count(*) FROM sync_conflicts
WHERE job_uid = sqlc.arg('job_uid') AND state = 'OPEN';

-- name: UpsertSyncHistoryHead :exec
INSERT INTO sync_history_heads (job_uid, head, endpoint_incarnations_json,
    filter_revision, validity, recorded_at)
VALUES (sqlc.arg('job_uid'), sqlc.arg('head'), sqlc.arg('endpoint_incarnations_json'),
    sqlc.arg('filter_revision'), sqlc.arg('validity'), sqlc.arg('recorded_at'))
ON CONFLICT (job_uid, head) DO UPDATE SET
    endpoint_incarnations_json = excluded.endpoint_incarnations_json,
    filter_revision = excluded.filter_revision,
    validity = excluded.validity,
    recorded_at = excluded.recorded_at;

-- name: MarkSyncHistoryHeadUnknown :execrows
UPDATE sync_history_heads
SET validity = sqlc.arg('validity'), recorded_at = sqlc.arg('recorded_at')
WHERE job_uid = sqlc.arg('job_uid') AND head = sqlc.arg('head');

-- name: GetLatestSyncHistoryHead :one
SELECT job_uid, head, endpoint_incarnations_json, filter_revision, validity, recorded_at
FROM sync_history_heads WHERE job_uid = sqlc.arg('job_uid')
ORDER BY recorded_at DESC LIMIT 1;

-- name: ListSyncJobs :many
SELECT uid, spec_json, filter_revision, last_scheduled_slot,
       delete_authorized_at, paused, created_at, updated_at
FROM sync_jobs
WHERE (sqlc.arg('has_cursor') = 0 OR created_at < sqlc.arg('after_created_at')
       OR (created_at = sqlc.arg('after_created_at') AND uid < sqlc.arg('after_uid')))
ORDER BY created_at DESC, uid DESC LIMIT sqlc.arg('limit');

-- name: ListScheduledSyncJobs :many
SELECT uid, spec_json, filter_revision, last_scheduled_slot FROM sync_jobs
WHERE paused = 0;

-- name: ConsumeSyncJobSlotCAS :execrows
UPDATE sync_jobs
SET last_scheduled_slot = sqlc.arg('slot'), updated_at = sqlc.arg('updated_at')
WHERE uid = sqlc.arg('uid') AND last_scheduled_slot < sqlc.arg('slot');

-- name: ListSyncEndpoints :many
SELECT uid, name, host, port, username, auth_method, credential_ref,
       host_key_fingerprint, root, created_at, updated_at
FROM sync_endpoints ORDER BY created_at, uid;

-- name: DeleteSyncEndpoint :execrows
DELETE FROM sync_endpoints WHERE uid = sqlc.arg('uid');

-- name: InsertSyncEndpoint :execrows
INSERT INTO sync_endpoints (uid, name, host, port, username, auth_method,
    credential_ref, host_key_fingerprint, root, created_at, updated_at)
VALUES (sqlc.arg('uid'), sqlc.arg('name'), sqlc.arg('host'), sqlc.arg('port'),
    sqlc.arg('username'), sqlc.arg('auth_method'), sqlc.arg('credential_ref'),
    sqlc.arg('host_key_fingerprint'), sqlc.arg('root'), sqlc.arg('created_at'),
    sqlc.arg('updated_at'));

-- name: GetSyncEndpoint :one
SELECT uid, name, host, port, username, auth_method, credential_ref,
       host_key_fingerprint, root, created_at, updated_at
FROM sync_endpoints WHERE uid = sqlc.arg('uid');

-- name: GetSyncRunCoverage :one
SELECT coverage_json FROM sync_runs WHERE uid = sqlc.arg('uid');

-- name: ArchiveStaleSyncRunCAS :execrows
UPDATE sync_runs
SET state = sqlc.arg('state'), coverage_json = sqlc.arg('coverage_json'),
    updated_at = sqlc.arg('updated_at')
WHERE uid = sqlc.arg('uid') AND state = sqlc.arg('expected_state')
  AND updated_at = sqlc.arg('expected_updated_at');

-- name: AuthorizeSyncJobDeletionCAS :execrows
UPDATE sync_jobs
SET delete_authorized_at = sqlc.arg('delete_authorized_at'), updated_at = sqlc.arg('updated_at')
WHERE uid = sqlc.arg('uid') AND delete_authorized_at = '';

-- name: UpsertPreparedTwoWaySyncItem :exec
INSERT INTO sync_items (job_uid, path_key, source_identity, destination_identity,
    destination_version, last_transferred_hash, item_action_id, state, updated_at)
VALUES (sqlc.arg('job_uid'), sqlc.arg('path_key'), sqlc.arg('source_identity'),
    sqlc.arg('destination_identity'), sqlc.arg('destination_version'),
    sqlc.arg('last_transferred_hash'), sqlc.arg('item_action_id'), sqlc.arg('state'),
    sqlc.arg('updated_at'))
ON CONFLICT (job_uid, path_key) DO UPDATE SET
    source_identity = excluded.source_identity,
    destination_identity = excluded.destination_identity,
    destination_version = excluded.destination_version,
    last_transferred_hash = excluded.last_transferred_hash,
    item_action_id = excluded.item_action_id,
    state = excluded.state,
    updated_at = excluded.updated_at;

-- name: CommitTwoWaySyncItem :execrows
UPDATE sync_items
SET source_version = sqlc.arg('source_version'), destination_version = sqlc.arg('destination_version'),
    last_transferred_hash = sqlc.arg('last_transferred_hash'),
    last_success_run = sqlc.arg('last_success_run'), state = sqlc.arg('state'),
    updated_at = sqlc.arg('updated_at')
WHERE job_uid = sqlc.arg('job_uid') AND path_key = sqlc.arg('path_key');

-- name: ListSyncConflictLedgerRows :many
SELECT uid, job_uid, run_uid, path_key, source_digest, destination_digest,
       detail_json, state, resolution, created_at
FROM sync_conflicts WHERE job_uid = sqlc.arg('job_uid')
ORDER BY created_at, uid;

-- name: GetSyncConflictByUID :one
SELECT uid, job_uid, run_uid, path_key, source_digest, destination_digest,
       detail_json, state, resolution, updated_at
FROM sync_conflicts WHERE uid = sqlc.arg('uid');

-- name: UpsertResolvedSyncItem :exec
INSERT INTO sync_items (job_uid, path_key, source_identity, source_version,
    destination_identity, destination_version, last_transferred_hash,
    last_success_run, item_action_id, state, updated_at)
VALUES (sqlc.arg('job_uid'), sqlc.arg('path_key'), sqlc.arg('source_identity'),
    sqlc.arg('source_version'), sqlc.arg('destination_identity'),
    sqlc.arg('destination_version'), sqlc.arg('last_transferred_hash'), '', '',
    sqlc.arg('state'), sqlc.arg('updated_at'))
ON CONFLICT (job_uid, path_key) DO UPDATE SET
    source_identity = excluded.source_identity,
    source_version = excluded.source_version,
    destination_identity = excluded.destination_identity,
    destination_version = excluded.destination_version,
    last_transferred_hash = excluded.last_transferred_hash,
    item_action_id = '', state = excluded.state, updated_at = excluded.updated_at;

-- name: MarkSyncConflictResolvedCAS :execrows
UPDATE sync_conflicts
SET state = sqlc.arg('state'), resolution = sqlc.arg('resolution'),
    detail_json = sqlc.arg('detail_json'), updated_at = sqlc.arg('updated_at')
WHERE uid = sqlc.arg('uid') AND state = sqlc.arg('expected_state');

-- name: GetOpenSyncConflictDetail :one
SELECT detail_json FROM sync_conflicts
WHERE uid = sqlc.arg('uid') AND state = sqlc.arg('state');

-- name: MarkSyncConflictManualCAS :execrows
UPDATE sync_conflicts
SET resolution = sqlc.arg('resolution'), detail_json = sqlc.arg('detail_json'),
    updated_at = sqlc.arg('updated_at')
WHERE uid = sqlc.arg('uid') AND state = sqlc.arg('state');

-- name: ListSupersededOpenSyncConflicts :many
SELECT uid, detail_json FROM sync_conflicts
WHERE job_uid = sqlc.arg('job_uid') AND path_key = sqlc.arg('path_key')
  AND state = sqlc.arg('state') AND uid != sqlc.arg('resolved_uid');

-- name: ListOpenSyncConflictsForPath :many
SELECT uid, source_digest, destination_digest, detail_json
FROM sync_conflicts
WHERE job_uid = sqlc.arg('job_uid') AND path_key = sqlc.arg('path_key')
  AND state = sqlc.arg('state')
ORDER BY created_at, uid;

-- name: SupersedeOpenSyncConflictCAS :execrows
UPDATE sync_conflicts
SET state = sqlc.arg('state'), detail_json = sqlc.arg('detail_json'),
    updated_at = sqlc.arg('updated_at')
WHERE uid = sqlc.arg('uid') AND state = sqlc.arg('expected_state');

-- name: SetSyncJobPausedCAS :execrows
UPDATE sync_jobs
SET paused = sqlc.arg('paused'), updated_at = sqlc.arg('updated_at')
WHERE uid = sqlc.arg('uid') AND paused = sqlc.arg('expected_paused');

-- name: ListSyncRunsForJob :many
SELECT uid, job_uid, state, coverage_json, baseline_head, created_at, updated_at
FROM sync_runs
WHERE job_uid = sqlc.arg('job_uid')
ORDER BY created_at DESC, uid DESC
LIMIT sqlc.arg('limit');

-- name: GetSyncRunByUID :one
SELECT uid, job_uid, state, coverage_json, baseline_head, created_at, updated_at
FROM sync_runs WHERE uid = sqlc.arg('uid');
