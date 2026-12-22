
CREATE TABLE file_trash_items (
	uid TEXT PRIMARY KEY,
	folder_uid TEXT NOT NULL CHECK (folder_uid <> ''),
	principal TEXT NOT NULL DEFAULT '',
	original_rel TEXT NOT NULL CHECK (original_rel <> ''),
	slot_name TEXT NOT NULL UNIQUE CHECK (slot_name <> ''),
	slot_ino INTEGER NOT NULL CHECK (slot_ino > 0),
	object_name TEXT NOT NULL CHECK (object_name <> ''),
	object_dev INTEGER NOT NULL DEFAULT 0,
	object_ino INTEGER NOT NULL CHECK (object_ino > 0),
	object_mtime_ns INTEGER NOT NULL DEFAULT 0,
	object_size INTEGER NOT NULL DEFAULT 0,
	deleted_at TEXT NOT NULL CHECK (length(deleted_at) = 30),
	retention_until TEXT NOT NULL CHECK (length(retention_until) = 30),
	state TEXT NOT NULL CHECK (state IN ('PREPARED','ACTIVE','RETIRING','RESTORED','PURGED','ABANDONED')),
	purge_uid TEXT NOT NULL DEFAULT '',
	error_code TEXT NOT NULL DEFAULT '',
	error_reason TEXT NOT NULL DEFAULT '',
	updated_at TEXT NOT NULL CHECK (length(updated_at) = 30)
);
CREATE INDEX idx_file_trash_items_state ON file_trash_items (state, retention_until);
CREATE INDEX idx_file_trash_items_path ON file_trash_items (folder_uid, original_rel, state);

CREATE TABLE file_trash_policies (
	folder_uid TEXT PRIMARY KEY,
	space_uid TEXT NOT NULL DEFAULT '',
	anchor_rel TEXT NOT NULL DEFAULT '',
	enabled INTEGER NOT NULL CHECK (enabled IN (0, 1)),
	updated_at TEXT NOT NULL CHECK (length(updated_at) = 30)
);
