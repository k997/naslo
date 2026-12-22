CREATE TABLE mount_records (
	id TEXT PRIMARY KEY,
	space_id TEXT NOT NULL DEFAULT '',
	device TEXT NOT NULL CHECK (device <> ''),
	mount_point TEXT NOT NULL CHECK (mount_point <> ''),
	fs_type TEXT NOT NULL CHECK (fs_type <> ''),
	options TEXT NOT NULL DEFAULT '',
	state TEXT NOT NULL CHECK (state IN ('PENDING','APPLIED','REMOVED')),
	backup_path TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL CHECK (length(created_at) = 30),
	updated_at TEXT NOT NULL CHECK (length(updated_at) = 30)
);
CREATE UNIQUE INDEX mount_records_active ON mount_records(device, mount_point) WHERE state IN ('PENDING','APPLIED');
