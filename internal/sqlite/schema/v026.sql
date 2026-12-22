CREATE TABLE push_devices (
	id TEXT PRIMARY KEY CHECK (id GLOB 'pd-*' AND length(id) = 25),
	principal TEXT NOT NULL CHECK (principal <> ''),
	token TEXT NOT NULL UNIQUE CHECK (length(token) BETWEEN 1 AND 512),
	label TEXT NOT NULL DEFAULT '' CHECK (length(label) <= 128),
	created_at TEXT NOT NULL CHECK (length(created_at) = 30),
	updated_at TEXT NOT NULL CHECK (length(updated_at) = 30)
);
CREATE INDEX idx_push_devices_principal ON push_devices (principal);
