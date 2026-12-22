
CREATE TABLE protection_orphan_snapshots (
	uid TEXT PRIMARY KEY CHECK (uid GLOB 'bos-*' AND length(uid) = 28),
	task_uid TEXT NOT NULL CHECK (task_uid GLOB 'bkt-*' AND length(task_uid) = 26),
	run_key TEXT NOT NULL CHECK (length(run_key) >= 1 AND length(run_key) <= 512),
	slot TEXT NOT NULL DEFAULT ''
		CHECK (slot = '' OR (length(slot) = 8 AND slot GLOB '[0-9][0-9][0-9][0-9][0-9][0-9][0-9][0-9]')),
	tag TEXT NOT NULL CHECK (tag GLOB 'naslo:point:*' AND length(tag) <= 128),
	snapshot_id TEXT NOT NULL CHECK (length(snapshot_id) = 64),
	state TEXT NOT NULL DEFAULT 'OPEN' CHECK (state IN ('OPEN','ANCHORED','RECLAIMED','PROVEN_ABSENT')),
	outcome_note TEXT NOT NULL DEFAULT '' CHECK (length(outcome_note) <= 512),
	discovered_at TEXT NOT NULL CHECK (length(discovered_at) = 30),
	settled_at TEXT NOT NULL DEFAULT '' CHECK (settled_at = '' OR length(settled_at) = 30)
);
CREATE INDEX idx_protection_orphan_snapshots_task ON protection_orphan_snapshots (task_uid, state, discovered_at, uid);
CREATE INDEX idx_protection_orphan_snapshots_run ON protection_orphan_snapshots (run_key, state, uid);
