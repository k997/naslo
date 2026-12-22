
CREATE TABLE blockshare_targets (
	id TEXT PRIMARY KEY CHECK (id GLOB 'bs-*' AND length(id) = 25),
	name TEXT NOT NULL UNIQUE CHECK (length(name) > 0 AND length(name) <= 223),
	state TEXT NOT NULL CHECK (state IN ('created','mapped','published','destroyed')),
	luns_json TEXT NOT NULL CHECK (json_valid(luns_json) AND json_type(luns_json) = 'array'),
	acls_json TEXT NOT NULL CHECK (json_valid(acls_json) AND json_type(acls_json) = 'array'),
	created_at TEXT NOT NULL CHECK (length(created_at) = 30),
	updated_at TEXT NOT NULL CHECK (length(updated_at) = 30)
);
