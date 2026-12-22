-- Fixed local SQLite queries for mount, migration, import-intent, and import
-- record lifecycle ledgers. Host effects remain outside these queries.

-- name: GetOpenMountRecordByDeviceAndPoint :one
SELECT id
FROM mount_records
WHERE device = sqlc.arg('device') AND mount_point = sqlc.arg('mount_point')
  AND state IN (sqlc.arg('pending_state'), sqlc.arg('applied_state'));

-- name: InsertMountRecord :execrows
INSERT INTO mount_records (
    id, space_id, device, mount_point, fs_type, options, state, backup_path, created_at, updated_at
)
VALUES (
    sqlc.arg('id'), sqlc.arg('space_id'), sqlc.arg('device'), sqlc.arg('mount_point'),
    sqlc.arg('fs_type'), sqlc.arg('options'), sqlc.arg('state'), '',
    sqlc.arg('created_at'), sqlc.arg('updated_at')
);

-- name: SettleMountCAS :execrows
UPDATE mount_records
SET state = sqlc.arg('state'), backup_path = sqlc.arg('backup_path'), updated_at = sqlc.arg('updated_at')
WHERE id = sqlc.arg('id') AND state = sqlc.arg('expected_state');

-- name: AbandonMountCAS :execrows
UPDATE mount_records
SET state = sqlc.arg('state'), updated_at = sqlc.arg('updated_at')
WHERE id = sqlc.arg('id') AND state = sqlc.arg('expected_state');

-- name: RemoveMountCAS :execrows
UPDATE mount_records
SET state = sqlc.arg('state'), backup_path = sqlc.arg('backup_path'), updated_at = sqlc.arg('updated_at')
WHERE id = sqlc.arg('id') AND state = sqlc.arg('expected_state');

-- name: ListMountRecords :many
SELECT id AS uid, space_id, device, mount_point, fs_type, options, state, backup_path, created_at, updated_at
FROM mount_records
ORDER BY created_at, id;

-- name: GetMountRecord :one
SELECT id AS uid, space_id, device, mount_point, fs_type, options, state, backup_path, created_at, updated_at
FROM mount_records
WHERE id = sqlc.arg('id');

-- name: GetOpenZFSRecordByMountPoint :one
SELECT id
FROM storage_zfs_pool_records
WHERE mount_point = sqlc.arg('mount_point')
  AND state IN (sqlc.arg('pending_state'), sqlc.arg('mounted_state'));

-- name: InsertZFSRecord :execrows
INSERT INTO storage_zfs_pool_records (
    id, space_uid, pool_name, pool_guid, dataset, mount_point, state, created_at, updated_at
)
VALUES (
    sqlc.arg('id'), sqlc.arg('space_uid'), sqlc.arg('pool_name'), sqlc.arg('pool_guid'),
    sqlc.arg('dataset'), sqlc.arg('mount_point'), sqlc.arg('state'),
    sqlc.arg('created_at'), sqlc.arg('updated_at')
);

-- name: SettleZFSRecordCAS :execrows
UPDATE storage_zfs_pool_records
SET state = sqlc.arg('state'), updated_at = sqlc.arg('updated_at')
WHERE id = sqlc.arg('id') AND state = sqlc.arg('expected_state');

-- name: ListZFSRecords :many
SELECT id AS uid, space_uid, pool_name, pool_guid, dataset, mount_point, state, created_at, updated_at
FROM storage_zfs_pool_records
ORDER BY created_at, id;

-- name: GetZFSRecord :one
SELECT id AS uid, space_uid, pool_name, pool_guid, dataset, mount_point, state, created_at, updated_at
FROM storage_zfs_pool_records
WHERE id = sqlc.arg('id');

-- name: RebindStorageSpaceCAS :execrows
UPDATE storage_spaces
SET entity_version = entity_version + 1, updated_at = sqlc.arg('updated_at')
WHERE id = sqlc.arg('id') AND entity_version = sqlc.arg('entity_version')
  AND management = sqlc.arg('management');

-- name: UpdateStorageSpaceBindingIdentity :execrows
UPDATE space_bindings
SET provider = sqlc.arg('provider'), fs_uuid = sqlc.arg('fs_uuid'), wwn = sqlc.arg('wwn'),
    serial = sqlc.arg('serial'), path = sqlc.arg('path')
WHERE space_id = sqlc.arg('space_id');

-- name: ListStorageMigrationsBySpace :many
SELECT id AS uid, space_uid, phase, outcome,
       target_device_ref, target_major_minor, target_fs_type, target_staging_mount,
       target_fs_uuid, target_wwn, target_serial,
       source_fs_uuid, source_device_ref, source_major_minor, source_mount_record_uid,
       source_digest, target_digest,
       fail_phase, fail_code, fail_reason, note,
       entity_version, created_at, updated_at
FROM space_migrations
WHERE space_uid = sqlc.arg('space_uid')
ORDER BY created_at, id;

-- name: GetStorageMigration :one
SELECT id AS uid, space_uid, phase, outcome,
       target_device_ref, target_major_minor, target_fs_type, target_staging_mount,
       target_fs_uuid, target_wwn, target_serial,
       source_fs_uuid, source_device_ref, source_major_minor, source_mount_record_uid,
       source_digest, target_digest,
       fail_phase, fail_code, fail_reason, note,
       entity_version, created_at, updated_at
FROM space_migrations
WHERE id = sqlc.arg('id');

-- name: InsertStorageMigration :execrows
INSERT INTO space_migrations (
    id, space_uid, phase, outcome,
    target_device_ref, target_major_minor, target_fs_type, target_staging_mount,
    target_fs_uuid, target_wwn, target_serial,
    source_fs_uuid, source_device_ref, source_major_minor, source_mount_record_uid,
    source_digest, target_digest,
    fail_phase, fail_code, fail_reason, note,
    entity_version, created_at, updated_at
)
VALUES (
    sqlc.arg('id'), sqlc.arg('space_uid'), sqlc.arg('phase'), sqlc.arg('outcome'),
    sqlc.arg('target_device_ref'), sqlc.arg('target_major_minor'), sqlc.arg('target_fs_type'), sqlc.arg('target_staging_mount'),
    sqlc.arg('target_fs_uuid'), sqlc.arg('target_wwn'), sqlc.arg('target_serial'),
    sqlc.arg('source_fs_uuid'), sqlc.arg('source_device_ref'), sqlc.arg('source_major_minor'), sqlc.arg('source_mount_record_uid'),
    sqlc.arg('source_digest'), sqlc.arg('target_digest'),
    sqlc.arg('fail_phase'), sqlc.arg('fail_code'), sqlc.arg('fail_reason'), sqlc.arg('note'),
    sqlc.arg('entity_version'), sqlc.arg('created_at'), sqlc.arg('updated_at')
);

-- name: SaveStorageMigrationCAS :execrows
UPDATE space_migrations
SET phase = sqlc.arg('phase'), outcome = sqlc.arg('outcome'),
    target_fs_uuid = sqlc.arg('target_fs_uuid'), target_wwn = sqlc.arg('target_wwn'),
    target_serial = sqlc.arg('target_serial'), source_digest = sqlc.arg('source_digest'),
    target_digest = sqlc.arg('target_digest'), fail_phase = sqlc.arg('fail_phase'),
    fail_code = sqlc.arg('fail_code'), fail_reason = sqlc.arg('fail_reason'),
    note = sqlc.arg('note'), entity_version = entity_version + 1, updated_at = sqlc.arg('updated_at')
WHERE id = sqlc.arg('id') AND entity_version = sqlc.arg('entity_version');

-- name: GetImportRecordIDByPath :one
SELECT id FROM import_records WHERE path = sqlc.arg('path');

-- name: GetImportRecordIDByIdentity :one
SELECT id FROM import_records
WHERE device = sqlc.arg('device') AND inode = sqlc.arg('inode');

-- name: GetOpenImportIntentIDByPath :one
SELECT id FROM import_intents
WHERE path = sqlc.arg('path') AND state = sqlc.arg('state');

-- name: InsertImportIntent :execrows
INSERT INTO import_intents (id, provider, path, state, record_id, created_at, updated_at)
VALUES (
    sqlc.arg('id'), sqlc.arg('provider'), sqlc.arg('path'), sqlc.arg('state'), '',
    sqlc.arg('created_at'), sqlc.arg('updated_at')
);

-- name: AbandonImportIntentCAS :execrows
UPDATE import_intents
SET state = sqlc.arg('state'), updated_at = sqlc.arg('updated_at')
WHERE id = sqlc.arg('id') AND state = sqlc.arg('expected_state');

-- name: UpdateImportIntentSettledCAS :execrows
UPDATE import_intents
SET state = sqlc.arg('state'), record_id = sqlc.arg('record_id'), updated_at = sqlc.arg('updated_at')
WHERE id = sqlc.arg('id') AND state = sqlc.arg('expected_state');

-- name: GetImportIntent :one
SELECT id AS uid, provider, path, state, record_id, created_at, updated_at
FROM import_intents
WHERE id = sqlc.arg('id');

-- name: ListImportIntents :many
SELECT id AS uid, provider, path, state, record_id, created_at, updated_at
FROM import_intents
ORDER BY created_at, id;

-- name: GetImportRecordByPath :one
SELECT id AS uid, space_id AS space_uid, provider, path, device, inode,
       entry_count, total_bytes, uid_inventory, gid_inventory, created_at
FROM import_records
WHERE path = sqlc.arg('path');

-- name: GetImportRecordBySpace :one
SELECT id AS uid, space_id AS space_uid, provider, path, device, inode,
       entry_count, total_bytes, uid_inventory, gid_inventory, created_at
FROM import_records
WHERE space_id = sqlc.arg('space_id');

-- name: ListImportRecords :many
SELECT id AS uid, space_id AS space_uid, provider, path, device, inode,
       entry_count, total_bytes, uid_inventory, gid_inventory, created_at
FROM import_records
ORDER BY path, id;

-- name: InsertImportRecord :execrows
INSERT INTO import_records (
    id, space_id, provider, path, device, inode,
    entry_count, total_bytes, uid_inventory, gid_inventory, inventory_complete, created_at
)
VALUES (
    sqlc.arg('id'), sqlc.arg('space_id'), sqlc.arg('provider'), sqlc.arg('path'),
    sqlc.arg('device'), sqlc.arg('inode'), sqlc.arg('entry_count'), sqlc.arg('total_bytes'),
    sqlc.arg('uid_inventory'), sqlc.arg('gid_inventory'), 1, sqlc.arg('created_at')
);

-- name: GetOpenStorageDestroyAttempt :one
SELECT id AS uid, space_uid, anchor, fs_uuid, provider, members_json, wiped_json,
       state, created_at, updated_at
FROM storage_destroy_attempts
WHERE space_uid = sqlc.arg('space_uid') AND state = 'RUNNING';

-- name: GetStorageDestroyAttempt :one
SELECT id AS uid, space_uid, anchor, fs_uuid, provider, members_json, wiped_json,
       state, created_at, updated_at
FROM storage_destroy_attempts
WHERE id = sqlc.arg('id');

-- name: InsertStorageDestroyAttempt :execrows
INSERT INTO storage_destroy_attempts (
    id, space_uid, anchor, fs_uuid, provider, members_json, wiped_json,
    state, created_at, updated_at
)
VALUES (
    sqlc.arg('id'), sqlc.arg('space_uid'), sqlc.arg('anchor'), sqlc.arg('fs_uuid'),
    sqlc.arg('provider'), sqlc.arg('members_json'), sqlc.arg('wiped_json'),
    sqlc.arg('state'), sqlc.arg('created_at'), sqlc.arg('updated_at')
);

-- name: DeleteRunningStorageDestroyAttempt :execrows
DELETE FROM storage_destroy_attempts
WHERE space_uid = sqlc.arg('space_uid') AND state = 'RUNNING';

-- name: RecordStorageDestroyAttemptWiped :execrows
UPDATE storage_destroy_attempts
SET wiped_json = sqlc.arg('wiped_json'), updated_at = sqlc.arg('updated_at')
WHERE id = sqlc.arg('id') AND state = 'RUNNING';

-- name: SettleStorageDestroyAttemptCAS :execrows
UPDATE storage_destroy_attempts
SET state = 'SETTLED', updated_at = sqlc.arg('updated_at')
WHERE id = sqlc.arg('id') AND state = 'RUNNING';

-- name: GetZFSRecordBySpaceUID :one
SELECT id AS uid, space_uid, pool_name, pool_guid, dataset, mount_point, state, created_at, updated_at
FROM storage_zfs_pool_records
WHERE space_uid = sqlc.arg('space_uid');

-- name: DeleteZFSRecordByUID :execrows
DELETE FROM storage_zfs_pool_records
WHERE id = sqlc.arg('id');
