CREATE TABLE apps (
	id TEXT PRIMARY KEY,
	name TEXT NOT NULL,
	kind TEXT NOT NULL CHECK (kind IN ('Generic','Official','ExternalCompose')),
	status TEXT NOT NULL CHECK (status IN ('Active','Uninstalled')),
	compose_path TEXT NOT NULL DEFAULT '',
	compose_fingerprint TEXT NOT NULL DEFAULT '',
	data_dir TEXT NOT NULL DEFAULT '',
	custom_data_dir INTEGER NOT NULL CHECK (custom_data_dir IN (0,1)),
	data_destroyed_at TEXT NOT NULL DEFAULT '' CHECK (data_destroyed_at = '' OR length(data_destroyed_at) = 30),
	entity_version INTEGER NOT NULL CHECK (entity_version >= 1),
	created_at TEXT NOT NULL CHECK (length(created_at) = 30),
	updated_at TEXT NOT NULL CHECK (length(updated_at) = 30)
);
CREATE UNIQUE INDEX apps_active_name ON apps (name) WHERE status = 'Active';
CREATE TABLE app_volumes (
	id TEXT PRIMARY KEY,
	app_id TEXT NOT NULL,
	target TEXT NOT NULL,
	ref_kind TEXT NOT NULL CHECK (ref_kind IN ('Space','Folder')),
	ref_uid TEXT NOT NULL,
	ref_path TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL CHECK (length(created_at) = 30),
	UNIQUE (app_id, target)
);
