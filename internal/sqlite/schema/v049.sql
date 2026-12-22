
CREATE TABLE storage_grants (
	space_id   TEXT NOT NULL,
	subject    TEXT NOT NULL CHECK (subject <> ''),
	created_at TEXT NOT NULL CHECK (length(created_at) = 30),
	updated_at TEXT NOT NULL CHECK (length(updated_at) = 30),
	PRIMARY KEY (space_id, subject)
);
