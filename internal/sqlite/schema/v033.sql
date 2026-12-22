CREATE TABLE external_backup_repos (
	uid TEXT PRIMARY KEY CHECK (uid GLOB 'xrp-*' AND length(uid) = 26),
	engine TEXT NOT NULL CHECK (length(engine) BETWEEN 1 AND 64),
	location TEXT NOT NULL CHECK (length(location) BETWEEN 1 AND 4096),
	secret_ref TEXT NOT NULL CHECK (length(secret_ref) BETWEEN 1 AND 256),
	repo_id TEXT NOT NULL CHECK (length(repo_id) BETWEEN 1 AND 256),
	format_version INTEGER NOT NULL CHECK (format_version >= 0),
	engine_series TEXT NOT NULL DEFAULT '',
	engine_version TEXT NOT NULL DEFAULT '',
	snapshot_count INTEGER NOT NULL CHECK (snapshot_count >= 0),
	registered_at TEXT NOT NULL CHECK (length(registered_at) = 30),
	last_verified_at TEXT NOT NULL CHECK (length(last_verified_at) = 30)
);
CREATE UNIQUE INDEX idx_external_backup_repos_engine_location
	ON external_backup_repos (engine, location);
