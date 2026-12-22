CREATE TABLE nas_meta (
	singleton INTEGER PRIMARY KEY CHECK (singleton = 1),
	schema_version INTEGER NOT NULL,
	db_incarnation TEXT NOT NULL,
	created_at TEXT NOT NULL
);
