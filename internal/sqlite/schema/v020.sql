CREATE TABLE app_catalog_sources (
	id TEXT PRIMARY KEY,
	name TEXT NOT NULL,
	kind TEXT NOT NULL CHECK (kind IN ('Official','ThirdParty')),
	url TEXT NOT NULL UNIQUE,
	created_at TEXT NOT NULL CHECK (length(created_at) = 30)
);
