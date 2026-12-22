CREATE TABLE restore_items (
	plan_key TEXT NOT NULL CHECK (length(plan_key) = 24 AND plan_key GLOB 'rst-*'),
	point_uid TEXT NOT NULL CHECK (point_uid GLOB 'bpt-*' AND length(point_uid) = 28),
	rel_path TEXT NOT NULL CHECK (length(rel_path) >= 1 AND length(rel_path) <= 4096),
	item_type TEXT NOT NULL CHECK (item_type IN ('file','dir')),
	item_size INTEGER NOT NULL CHECK (item_size >= 0),
	published_at TEXT NOT NULL CHECK (length(published_at) = 30),
	PRIMARY KEY (plan_key, rel_path)
);
CREATE INDEX idx_restore_items_point ON restore_items (point_uid);
CREATE TABLE verify_evidence (
	uid TEXT PRIMARY KEY CHECK (uid GLOB 'ver-*' AND length(uid) = 26),
	point_uid TEXT NOT NULL CHECK (point_uid GLOB 'bpt-*' AND length(point_uid) = 28),
	level TEXT NOT NULL CHECK (level IN ('CONTENT_METADATA','RESTORE_DRILL')),
	outcome TEXT NOT NULL CHECK (outcome IN ('PASSED','FAILED')),
	anchor_digest TEXT NOT NULL CHECK (length(anchor_digest) = 64),
	evidence_json TEXT NOT NULL CHECK (length(evidence_json) >= 2 AND length(evidence_json) <= 65536),
	created_at TEXT NOT NULL CHECK (length(created_at) = 30)
);
CREATE INDEX idx_verify_evidence_point ON verify_evidence (point_uid, level, created_at);
