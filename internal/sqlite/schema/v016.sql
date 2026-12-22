
CREATE TABLE sync_jobs (
	uid TEXT NOT NULL PRIMARY KEY,
	spec_json TEXT NOT NULL CHECK (json_valid(spec_json)),
	source_storage TEXT NOT NULL CHECK (source_storage <> ''),
	destination_storage TEXT NOT NULL CHECK (destination_storage <> ''),
	filter_revision INTEGER NOT NULL CHECK (filter_revision >= 1),
	created_at TEXT NOT NULL CHECK (length(created_at) = 30),
	updated_at TEXT NOT NULL CHECK (length(updated_at) = 30)
);

CREATE TABLE sync_runs (
	uid TEXT NOT NULL PRIMARY KEY,
	job_uid TEXT NOT NULL,
	state TEXT NOT NULL CHECK (state IN
		('IDLE','SCANNING','PLANNED','APPLYING','VERIFYING',
		 'COMPLETED','PARTIAL','CONFLICTED','BLOCKED','HISTORY_UNKNOWN')),
	source_identity_digest TEXT NOT NULL DEFAULT '',
	destination_identity_digest TEXT NOT NULL DEFAULT '',
	scan_id TEXT NOT NULL DEFAULT '',
	coverage_json TEXT NOT NULL DEFAULT '{}' CHECK (json_valid(coverage_json)),
	baseline_head TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL CHECK (length(created_at) = 30),
	updated_at TEXT NOT NULL CHECK (length(updated_at) = 30)
);
CREATE INDEX idx_sync_runs_job ON sync_runs (job_uid, created_at);
CREATE INDEX idx_sync_runs_active ON sync_runs (job_uid, state);

CREATE TABLE sync_items (
	job_uid TEXT NOT NULL,
	path_key TEXT NOT NULL CHECK (path_key <> ''),
	source_identity TEXT NOT NULL DEFAULT '',
	source_version TEXT NOT NULL DEFAULT '',
	destination_identity TEXT NOT NULL DEFAULT '',
	destination_version TEXT NOT NULL DEFAULT '',
	last_transferred_hash TEXT NOT NULL DEFAULT '' CHECK (length(last_transferred_hash) IN (0, 64)),
	last_success_run TEXT NOT NULL DEFAULT '',
	item_action_id TEXT NOT NULL DEFAULT '',
	state TEXT NOT NULL CHECK (state IN
		('ITEM_PREPARED','SYNCED','CONFLICTED','FAILED','KEPT_REMOTE')),
	updated_at TEXT NOT NULL CHECK (length(updated_at) = 30),
	PRIMARY KEY (job_uid, path_key)
);

CREATE TABLE sync_conflicts (
	uid TEXT NOT NULL PRIMARY KEY,
	job_uid TEXT NOT NULL,
	run_uid TEXT NOT NULL DEFAULT '',
	path_key TEXT NOT NULL CHECK (path_key <> ''),
	source_digest TEXT NOT NULL DEFAULT '',
	destination_digest TEXT NOT NULL DEFAULT '',
	detail_json TEXT NOT NULL DEFAULT '{}' CHECK (json_valid(detail_json)),
	state TEXT NOT NULL DEFAULT 'OPEN' CHECK (state IN ('OPEN','RESOLVED')),
	resolution TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL CHECK (length(created_at) = 30),
	updated_at TEXT NOT NULL CHECK (length(updated_at) = 30)
);
CREATE INDEX idx_sync_conflicts_open ON sync_conflicts (job_uid, path_key, state);

CREATE TABLE sync_history_heads (
	job_uid TEXT NOT NULL,
	head TEXT NOT NULL CHECK (head <> ''),
	endpoint_incarnations_json TEXT NOT NULL CHECK (json_valid(endpoint_incarnations_json)),
	filter_revision INTEGER NOT NULL CHECK (filter_revision >= 1),
	validity TEXT NOT NULL CHECK (validity IN ('VALID','HISTORY_UNKNOWN')),
	recorded_at TEXT NOT NULL CHECK (length(recorded_at) = 30),
	PRIMARY KEY (job_uid, head)
);
CREATE INDEX idx_sync_heads_recency ON sync_history_heads (job_uid, recorded_at);
