
CREATE TABLE dupefind_groups (
	uid TEXT PRIMARY KEY,
	scan_uid TEXT NOT NULL CHECK (scan_uid <> ''),
	seq INTEGER NOT NULL CHECK (seq > 0),
	digest TEXT NOT NULL CHECK (length(digest) = 64),
	size INTEGER NOT NULL CHECK (size >= 0),
	count INTEGER NOT NULL CHECK (count > 1),
	wasted_bytes INTEGER NOT NULL CHECK (wasted_bytes > 0),
	keep_seq INTEGER NOT NULL CHECK (keep_seq > 0),
	created_at TEXT NOT NULL CHECK (length(created_at) = 30),
	UNIQUE (scan_uid, seq)
);
CREATE INDEX idx_dupefind_groups_scan ON dupefind_groups (scan_uid, seq);

CREATE TABLE dupefind_members (
	scan_uid TEXT NOT NULL CHECK (scan_uid <> ''),
	group_seq INTEGER NOT NULL CHECK (group_seq > 0),
	seq INTEGER NOT NULL CHECK (seq > 0),
	root_id TEXT NOT NULL CHECK (root_id <> ''),
	rel_path TEXT NOT NULL CHECK (rel_path <> ''),
	size INTEGER NOT NULL CHECK (size >= 0),
	mtime_ns INTEGER NOT NULL DEFAULT 0,
	ino INTEGER NOT NULL CHECK (ino > 0),
	UNIQUE (scan_uid, group_seq, seq)
);
CREATE INDEX idx_dupefind_members_scan ON dupefind_members (scan_uid, group_seq, seq);
