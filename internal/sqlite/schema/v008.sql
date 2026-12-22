CREATE TABLE shared_folders (
	id TEXT PRIMARY KEY,
	name TEXT NOT NULL UNIQUE,
	space_id TEXT NOT NULL,
	path TEXT NOT NULL,
	read_only INTEGER NOT NULL CHECK (read_only IN (0,1)),
	status TEXT NOT NULL CHECK (status IN ('Active','Deleted')),
	entity_version INTEGER NOT NULL CHECK (entity_version >= 1),
	created_at TEXT NOT NULL CHECK (length(created_at) = 30),
	updated_at TEXT NOT NULL CHECK (length(updated_at) = 30)
);
CREATE TABLE share_bindings (
	id TEXT PRIMARY KEY,
	folder_id TEXT NOT NULL,
	protocol TEXT NOT NULL,
	share_name TEXT NOT NULL,
	access_semantics TEXT NOT NULL CHECK (access_semantics IN ('NATIVE','POSIX_PORTABLE','WINDOWS_ACL')),
	config_json TEXT NOT NULL DEFAULT '',
	status TEXT NOT NULL CHECK (status IN ('Enabled','Disabled')),
	entity_version INTEGER NOT NULL CHECK (entity_version >= 1),
	created_at TEXT NOT NULL CHECK (length(created_at) = 30),
	updated_at TEXT NOT NULL CHECK (length(updated_at) = 30),
	UNIQUE (folder_id, protocol)
);
