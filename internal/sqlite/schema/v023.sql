CREATE TABLE app_catalog_installs (
	idempotency_key TEXT NOT NULL PRIMARY KEY CHECK (length(idempotency_key) <= 200),
	request_hash TEXT NOT NULL CHECK (length(request_hash) = 64),
	app_uid TEXT NOT NULL CHECK (app_uid <> ''),
	source_uid TEXT NOT NULL CHECK (source_uid <> ''),
	source_kind TEXT NOT NULL CHECK (source_kind IN ('Official','ThirdParty')),
	entry_json TEXT NOT NULL CHECK (json_valid(entry_json)),
	created_at TEXT NOT NULL CHECK (length(created_at) = 30)
);
