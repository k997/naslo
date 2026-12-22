CREATE TABLE import_intents (
	id TEXT PRIMARY KEY,
	provider TEXT NOT NULL CHECK (provider <> ''),
	path TEXT NOT NULL CHECK (path <> ''),
	state TEXT NOT NULL CHECK (state IN ('OPEN','SETTLED','ABANDONED')),
	record_id TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL CHECK (length(created_at) = 30),
	updated_at TEXT NOT NULL CHECK (length(updated_at) = 30),
	CHECK (state <> 'SETTLED' OR record_id <> '')
);
CREATE UNIQUE INDEX import_intents_open_path ON import_intents(path) WHERE state = 'OPEN';
CREATE TABLE import_records (
	id TEXT PRIMARY KEY,
	space_id TEXT NOT NULL CHECK (space_id <> ''),
	provider TEXT NOT NULL CHECK (provider <> ''),
	path TEXT NOT NULL CHECK (path <> ''),
	device TEXT NOT NULL CHECK (device <> ''),
	inode INTEGER NOT NULL CHECK (inode >= 0),
	entry_count INTEGER NOT NULL CHECK (entry_count >= 0),
	total_bytes INTEGER NOT NULL CHECK (total_bytes >= 0),
	uid_inventory TEXT NOT NULL DEFAULT '',
	gid_inventory TEXT NOT NULL DEFAULT '',
	inventory_complete INTEGER NOT NULL CHECK (inventory_complete = 1),
	created_at TEXT NOT NULL CHECK (length(created_at) = 30)
);
CREATE UNIQUE INDEX import_records_path ON import_records(path);
CREATE UNIQUE INDEX import_records_identity ON import_records(device, inode);
