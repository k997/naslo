
CREATE TABLE storage_zfs_pool_records_v73 (
	id TEXT PRIMARY KEY CHECK (id GLOB 'zfsr-*' AND length(id) = 27),
	space_uid TEXT NOT NULL CHECK (length(space_uid) = 26 AND space_uid GLOB 'spc-*'),
	pool_name TEXT NOT NULL CHECK (length(pool_name) > 0 AND length(pool_name) <= 128 AND pool_name NOT GLOB '-*'),
	pool_guid TEXT NOT NULL CHECK (length(pool_guid) > 0 AND length(pool_guid) <= 20),
	dataset TEXT NOT NULL CHECK (length(dataset) > 1 AND length(dataset) <= 257),
	mount_point TEXT NOT NULL CHECK (length(mount_point) > 1 AND mount_point GLOB '/*'),
	state TEXT NOT NULL CHECK (state IN ('PENDING','MOUNTED','EXPORTED')),
	created_at TEXT NOT NULL CHECK (length(created_at) = 30),
	updated_at TEXT NOT NULL CHECK (length(updated_at) = 30),
	UNIQUE (space_uid),
	UNIQUE (pool_guid)
);
INSERT INTO storage_zfs_pool_records_v73 (id, space_uid, pool_name, pool_guid, dataset, mount_point, state, created_at, updated_at)
    SELECT id, space_uid, pool_name, pool_guid, dataset, mount_point, state, created_at, updated_at FROM storage_zfs_pool_records;
DROP TABLE storage_zfs_pool_records;
ALTER TABLE storage_zfs_pool_records_v73 RENAME TO storage_zfs_pool_records;
CREATE UNIQUE INDEX idx_storage_zfs_pool_records_open_point
	ON storage_zfs_pool_records (mount_point) WHERE state IN ('PENDING','MOUNTED');
