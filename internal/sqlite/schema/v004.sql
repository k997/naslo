CREATE TABLE operations (
	id TEXT PRIMARY KEY,
	kind TEXT NOT NULL,
	target TEXT NOT NULL,
	conflict_domains_json TEXT NOT NULL CHECK (json_valid(conflict_domains_json) AND json_type(conflict_domains_json) = 'array'),
	params_json TEXT NOT NULL CHECK (json_valid(params_json)),
	state TEXT NOT NULL CHECK (state IN ('queued','running','succeeded','failed','cancelled','interrupted')),
	danger TEXT NOT NULL CHECK (danger IN ('NORMAL','DANGEROUS')),
	confirm_state TEXT NOT NULL CHECK (confirm_state IN ('NOT_REQUIRED','PENDING','CONFIRMED')),
	progress_done INTEGER NOT NULL CHECK (progress_done >= 0),
	progress_total INTEGER NOT NULL CHECK (progress_total >= 0),
	result_json TEXT NOT NULL CHECK (json_valid(result_json)),
	error_message TEXT,
	idempotency_key TEXT CHECK (idempotency_key IS NULL OR idempotency_key <> ''),
	request_hash TEXT NOT NULL,
	revision INTEGER NOT NULL CHECK (revision > 0),
	created_at TEXT NOT NULL CHECK (length(created_at) = 30),
	updated_at TEXT NOT NULL CHECK (length(updated_at) = 30),
	started_at TEXT CHECK (started_at IS NULL OR length(started_at) = 30),
	finished_at TEXT CHECK (finished_at IS NULL OR length(finished_at) = 30),
	CHECK ((danger = 'NORMAL' AND confirm_state = 'NOT_REQUIRED')
	    OR (danger = 'DANGEROUS' AND confirm_state IN ('PENDING','CONFIRMED')))
);
CREATE UNIQUE INDEX operations_idempotency_key ON operations (idempotency_key) WHERE idempotency_key IS NOT NULL;
CREATE INDEX operations_state_created ON operations (state, created_at, id);
CREATE INDEX operations_target_state ON operations (target, state);
CREATE TABLE secret_blobs (
  secret_uid     TEXT PRIMARY KEY,
  purpose        TEXT NOT NULL,
  version        INTEGER NOT NULL,
  key_generation INTEGER NOT NULL,
  envelope       BLOB NOT NULL,
  updated_at     TEXT NOT NULL
);
