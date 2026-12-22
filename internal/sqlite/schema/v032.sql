CREATE TABLE space_migrations (
	id TEXT PRIMARY KEY CHECK (id GLOB 'smig-*' AND length(id) = 27),
	space_uid TEXT NOT NULL CHECK (length(space_uid) = 26 AND space_uid GLOB 'spc-*'),
	phase TEXT NOT NULL CHECK (phase IN ('PREPARE','COPY','VERIFY','WRITE_WINDOW','SWITCH','VALIDATE')),
	outcome TEXT NOT NULL CHECK (outcome IN ('RUNNING','SUCCEEDED','FAILED','UNCERTAIN','COMMIT_UNCERTAIN')),
	target_device_ref TEXT NOT NULL,
	target_major_minor TEXT NOT NULL CHECK (length(target_major_minor) > 0),
	target_fs_type TEXT NOT NULL,
	target_staging_mount TEXT NOT NULL,
	target_fs_uuid TEXT NOT NULL DEFAULT '',
	target_wwn TEXT NOT NULL DEFAULT '',
	target_serial TEXT NOT NULL DEFAULT '',
	source_fs_uuid TEXT NOT NULL DEFAULT '',
	source_device_ref TEXT NOT NULL DEFAULT '',
	source_major_minor TEXT NOT NULL DEFAULT '',
	source_mount_record_uid TEXT NOT NULL DEFAULT '',
	source_digest TEXT NOT NULL DEFAULT '',
	target_digest TEXT NOT NULL DEFAULT '',
	fail_phase TEXT NOT NULL DEFAULT '',
	fail_code TEXT NOT NULL DEFAULT '',
	fail_reason TEXT NOT NULL DEFAULT '',
	note TEXT NOT NULL DEFAULT '',
	entity_version INTEGER NOT NULL CHECK (entity_version >= 1),
	created_at TEXT NOT NULL CHECK (length(created_at) = 30),
	updated_at TEXT NOT NULL CHECK (length(updated_at) = 30)
);
CREATE UNIQUE INDEX idx_space_migrations_open
	ON space_migrations (space_uid)
	WHERE outcome IN ('RUNNING','UNCERTAIN','COMMIT_UNCERTAIN');
