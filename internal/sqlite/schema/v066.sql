
CREATE TABLE storage_destroy_attempts (
	id TEXT PRIMARY KEY CHECK (id GLOB 'datt-*' AND length(id) = 27),
	space_uid TEXT NOT NULL CHECK (length(space_uid) = 26 AND space_uid GLOB 'spc-*'),
	anchor TEXT NOT NULL CHECK (length(anchor) = 64),
	fs_uuid TEXT NOT NULL CHECK (length(fs_uuid) > 0),
	provider TEXT NOT NULL CHECK (length(provider) > 0),
	members_json TEXT NOT NULL CHECK (json_valid(members_json) AND json_type(members_json) = 'array'),
	wiped_json TEXT NOT NULL CHECK (json_valid(wiped_json) AND json_type(wiped_json) = 'array'),
	state TEXT NOT NULL CHECK (state IN ('RUNNING','SETTLED')),
	created_at TEXT NOT NULL CHECK (length(created_at) = 30),
	updated_at TEXT NOT NULL CHECK (length(updated_at) = 30)
);
CREATE UNIQUE INDEX idx_storage_destroy_attempts_open
	ON storage_destroy_attempts (space_uid) WHERE state = 'RUNNING';
