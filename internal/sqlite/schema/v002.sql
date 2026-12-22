CREATE TABLE settings (
	id TEXT PRIMARY KEY,
	key TEXT NOT NULL UNIQUE,
	value TEXT NOT NULL,
	created_at TEXT NOT NULL CHECK (length(created_at) = 30)
);
CREATE TABLE principals (
	id TEXT PRIMARY KEY,
	name TEXT NOT NULL UNIQUE,
	created_at TEXT NOT NULL CHECK (length(created_at) = 30)
);
CREATE TABLE sessions (
	id TEXT PRIMARY KEY,
	principal TEXT NOT NULL,
	created_at TEXT NOT NULL CHECK (length(created_at) = 30)
);
CREATE TABLE audit_events (
	id TEXT PRIMARY KEY,
	at TEXT NOT NULL CHECK (length(at) = 30),
	actor TEXT NOT NULL,
	action TEXT NOT NULL,
	target TEXT,
	details_json TEXT NOT NULL CHECK (json_valid(details_json)),
	created_at TEXT NOT NULL CHECK (length(created_at) = 30)
);
