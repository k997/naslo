CREATE TABLE backup_tasks (
	uid TEXT PRIMARY KEY CHECK (uid GLOB 'bkt-*' AND length(uid) = 26),
	name TEXT NOT NULL CHECK (length(name) >= 1 AND length(name) <= 256),
	source TEXT NOT NULL CHECK (length(source) >= 1 AND length(source) <= 4096),
	target TEXT NOT NULL CHECK (length(target) >= 1 AND length(target) <= 4096),
	schedule_json TEXT NOT NULL CHECK (length(schedule_json) >= 2 AND length(schedule_json) <= 256),
	retention_json TEXT NOT NULL CHECK (length(retention_json) >= 2 AND length(retention_json) <= 256),
	enabled INTEGER NOT NULL CHECK (enabled IN (0,1)),
	last_scheduled_slot TEXT NOT NULL DEFAULT ''
		CHECK (last_scheduled_slot = '' OR (length(last_scheduled_slot) = 8 AND last_scheduled_slot GLOB '[0-9][0-9][0-9][0-9][0-9][0-9][0-9][0-9]')),
	revision INTEGER NOT NULL DEFAULT 1 CHECK (revision >= 1),
	created_at TEXT NOT NULL CHECK (length(created_at) = 30),
	updated_at TEXT NOT NULL CHECK (length(updated_at) = 30)
);
CREATE INDEX idx_backup_tasks_enabled ON backup_tasks (enabled, last_scheduled_slot);
CREATE TABLE recovery_points (
	uid TEXT PRIMARY KEY CHECK (uid GLOB 'bpt-*' AND length(uid) = 28),
	task_uid TEXT NOT NULL CHECK (task_uid GLOB 'bkt-*' AND length(task_uid) = 26),
	run_key TEXT NOT NULL UNIQUE CHECK (length(run_key) >= 1 AND length(run_key) <= 512),
	slot TEXT NOT NULL DEFAULT ''
		CHECK (slot = '' OR (length(slot) = 8 AND slot GLOB '[0-9][0-9][0-9][0-9][0-9][0-9][0-9][0-9]')),
	tag TEXT NOT NULL CHECK (tag GLOB 'naslo:point:*' AND length(tag) <= 128),
	snapshot_id TEXT NOT NULL CHECK (length(snapshot_id) = 64),
	manifest_root TEXT NOT NULL DEFAULT '',
	manifest_digest TEXT NOT NULL CHECK (length(manifest_digest) = 64),
	receipt_json TEXT NOT NULL CHECK (length(receipt_json) >= 2 AND length(receipt_json) <= 65536),
	state TEXT NOT NULL CHECK (state IN ('ACTIVE','REMOVED')),
	accessibility TEXT NOT NULL CHECK (accessibility IN ('PRESENT','MISSING')),
	integrity TEXT NOT NULL CHECK (integrity IN ('HEALTHY','DAMAGED')),
	verification TEXT NOT NULL CHECK (verification IN ('MANIFEST_DIGEST')),
	revision INTEGER NOT NULL DEFAULT 1 CHECK (revision >= 1),
	captured_at TEXT NOT NULL CHECK (length(captured_at) = 30),
	updated_at TEXT NOT NULL CHECK (length(updated_at) = 30)
);
CREATE INDEX idx_recovery_points_task ON recovery_points (task_uid, captured_at);
CREATE INDEX idx_recovery_points_snapshot ON recovery_points (task_uid, snapshot_id);
