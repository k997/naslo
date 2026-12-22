CREATE TABLE upload_sessions (
	uid TEXT PRIMARY KEY CHECK (uid GLOB 'upl-*' AND length(uid) = 26),
	principal TEXT NOT NULL CHECK (principal <> ''),
	dest_rel TEXT NOT NULL CHECK (dest_rel <> ''),
	total_size INTEGER NOT NULL CHECK (total_size >= 0),
	declared_digest TEXT NOT NULL CHECK (length(declared_digest) = 64),
	state TEXT NOT NULL CHECK (state IN ('PENDING','ACTIVE','COMMITTED','COMMIT_UNCERTAIN','ABORTED')),
	next_offset INTEGER NOT NULL DEFAULT 0 CHECK (next_offset >= 0 AND next_offset <= total_size),
	staging_rel TEXT NOT NULL DEFAULT '',
	staging_dev INTEGER NOT NULL DEFAULT 0,
	staging_ino INTEGER NOT NULL DEFAULT 0,
	reserved_bytes INTEGER NOT NULL DEFAULT 0 CHECK (reserved_bytes >= 0),
	publish_intent INTEGER NOT NULL DEFAULT 0 CHECK (publish_intent IN (0,1)),
	target_dev INTEGER NOT NULL DEFAULT 0,
	target_ino INTEGER NOT NULL DEFAULT 0,
	last_code TEXT NOT NULL DEFAULT '',
	last_reason TEXT NOT NULL DEFAULT '',
	revision INTEGER NOT NULL DEFAULT 1 CHECK (revision >= 1),
	created_at TEXT NOT NULL CHECK (length(created_at) = 30),
	updated_at TEXT NOT NULL CHECK (length(updated_at) = 30),
	CHECK (state IN ('PENDING','ACTIVE','COMMIT_UNCERTAIN') OR reserved_bytes = 0)
);
CREATE INDEX idx_upload_sessions_state ON upload_sessions (state, publish_intent);
CREATE INDEX idx_upload_sessions_principal ON upload_sessions (principal, state);
CREATE TABLE upload_chunks (
	session_uid TEXT NOT NULL,
	offset INTEGER NOT NULL CHECK (offset >= 0),
	length INTEGER NOT NULL CHECK (length > 0),
	digest TEXT NOT NULL CHECK (length(digest) = 64),
	recorded_at TEXT NOT NULL CHECK (length(recorded_at) = 30),
	PRIMARY KEY (session_uid, offset)
);
CREATE TABLE upload_quota_accounts (
	principal TEXT PRIMARY KEY,
	capacity_bytes INTEGER NOT NULL DEFAULT 0 CHECK (capacity_bytes >= 0),
	used_bytes INTEGER NOT NULL DEFAULT 0 CHECK (used_bytes >= 0),
	reserved_bytes INTEGER NOT NULL DEFAULT 0 CHECK (reserved_bytes >= 0),
	updated_at TEXT NOT NULL CHECK (length(updated_at) = 30)
);
