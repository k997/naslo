
CREATE TABLE immich_instances (
	app_instance_uid      TEXT PRIMARY KEY,
	backend_instance_id   TEXT NOT NULL,
	backend_version       TEXT NOT NULL,
	supported_contract    TEXT NOT NULL,
	management_secret_ref TEXT NOT NULL,
	bootstrap_secret_ref  TEXT NOT NULL,
	allow_setup_baseline  TEXT NOT NULL CHECK (allow_setup_baseline IN ('open','closed')),
	config_fingerprint    TEXT NOT NULL,
	created_at            TEXT NOT NULL CHECK (length(created_at) = 30),
	updated_at            TEXT NOT NULL CHECK (length(updated_at) = 30)
)
;CREATE TABLE immich_user_mappings (
	app_instance_uid    TEXT NOT NULL,
	principal_uid       TEXT NOT NULL,
	backend_user_id     TEXT NOT NULL,
	backend_email       TEXT NOT NULL,
	backend_name        TEXT NOT NULL,
	password_secret_ref TEXT NOT NULL,
	updated_at          TEXT NOT NULL CHECK (length(updated_at) = 30),
	PRIMARY KEY (app_instance_uid, principal_uid)
)
;CREATE TABLE immich_session_bindings (
	session_id          TEXT PRIMARY KEY,
	app_instance_uid    TEXT NOT NULL,
	principal_uid       TEXT NOT NULL,
	backend_session_ref TEXT NOT NULL,
	updated_at          TEXT NOT NULL CHECK (length(updated_at) = 30)
);
