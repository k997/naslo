CREATE TABLE storage_spaces (
	id TEXT PRIMARY KEY,
	name TEXT NOT NULL UNIQUE,
	management TEXT NOT NULL CHECK (management IN ('External','Managed')),
	availability TEXT NOT NULL CHECK (availability IN ('Available','Unavailable','Unknown')),
	confirmed_revision INTEGER NOT NULL CHECK (confirmed_revision >= 0),
	observed_revision INTEGER NOT NULL CHECK (observed_revision >= 0),
	entity_version INTEGER NOT NULL CHECK (entity_version >= 1),
	created_at TEXT NOT NULL CHECK (length(created_at) = 30),
	updated_at TEXT NOT NULL CHECK (length(updated_at) = 30)
);
CREATE TABLE space_bindings (
	id TEXT PRIMARY KEY,
	space_id TEXT NOT NULL UNIQUE,
	provider TEXT NOT NULL,
	fs_uuid TEXT NOT NULL DEFAULT '',
	wwn TEXT NOT NULL DEFAULT '',
	serial TEXT NOT NULL DEFAULT '',
	path TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL CHECK (length(created_at) = 30),
	CHECK (fs_uuid <> '' OR wwn <> '' OR serial <> '')
);
