CREATE TABLE quota_limits (
	id TEXT PRIMARY KEY CHECK (id GLOB 'qta-*' AND length(id) = 26),
	layer TEXT NOT NULL CHECK (layer IN ('SPACE','SHARED_FOLDER','USER')),
	subject_uid TEXT NOT NULL CHECK (length(subject_uid) = 26),
	scope_uid TEXT NOT NULL CHECK (length(scope_uid) = 26 AND scope_uid GLOB 'spc-*'),
	limit_bytes INTEGER NOT NULL CHECK (limit_bytes > 0),
	entity_version INTEGER NOT NULL CHECK (entity_version >= 1),
	created_at TEXT NOT NULL CHECK (length(created_at) = 30),
	updated_at TEXT NOT NULL CHECK (length(updated_at) = 30),
	CHECK (layer <> 'SPACE' OR subject_uid GLOB 'spc-*'),
	CHECK (layer <> 'SHARED_FOLDER' OR subject_uid GLOB 'shf-*'),
	CHECK (layer <> 'USER' OR subject_uid GLOB 'usr-*'),
	CHECK (layer <> 'SPACE' OR scope_uid = subject_uid)
);
CREATE UNIQUE INDEX idx_quota_limits_subject
	ON quota_limits (layer, subject_uid, scope_uid);
CREATE TABLE quota_usage (
	layer TEXT NOT NULL CHECK (layer IN ('SPACE','SHARED_FOLDER','USER')),
	subject_uid TEXT NOT NULL CHECK (length(subject_uid) = 26),
	scope_uid TEXT NOT NULL CHECK (length(scope_uid) = 26 AND scope_uid GLOB 'spc-*'),
	usage_bytes INTEGER NOT NULL CHECK (usage_bytes >= 0),
	observed_at TEXT NOT NULL CHECK (length(observed_at) = 30),
	updated_at TEXT NOT NULL CHECK (length(updated_at) = 30),
	CHECK (layer <> 'SPACE' OR subject_uid GLOB 'spc-*'),
	CHECK (layer <> 'SHARED_FOLDER' OR subject_uid GLOB 'shf-*'),
	CHECK (layer <> 'USER' OR subject_uid GLOB 'usr-*'),
	PRIMARY KEY (layer, subject_uid, scope_uid)
);
