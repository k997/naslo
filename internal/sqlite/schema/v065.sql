
CREATE TABLE protection_view_leases (
	uid TEXT PRIMARY KEY CHECK (uid GLOB 'bvl-*' AND length(uid) = 28),
	op_id TEXT NOT NULL CHECK (length(op_id) >= 1 AND length(op_id) <= 128),
	run_key TEXT NOT NULL CHECK (length(run_key) >= 1 AND length(run_key) <= 512),
	space_uid TEXT NOT NULL CHECK (length(space_uid) >= 1 AND length(space_uid) <= 256),
	snapshot_name TEXT NOT NULL CHECK (length(snapshot_name) >= 1 AND length(snapshot_name) <= 256),
	state TEXT NOT NULL DEFAULT 'OPEN' CHECK (state IN ('OPEN','RELEASED','RESIDUAL')),
	outcome_note TEXT NOT NULL DEFAULT '' CHECK (length(outcome_note) <= 512),
	created_at TEXT NOT NULL CHECK (length(created_at) = 30),
	settled_at TEXT NOT NULL DEFAULT '' CHECK (settled_at = '' OR length(settled_at) = 30)
);
CREATE INDEX idx_protection_view_leases_open ON protection_view_leases (state, created_at, uid);
CREATE INDEX idx_protection_view_leases_op ON protection_view_leases (op_id, state, uid);
