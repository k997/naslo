
CREATE TABLE jellyfin_instances (
	app_instance_uid     TEXT PRIMARY KEY,
	backend_instance_id  TEXT NOT NULL,
	backend_version      TEXT NOT NULL,
	supported_contract   TEXT NOT NULL,
	management_secret_ref TEXT NOT NULL,
	bootstrap_secret_ref TEXT NOT NULL,
	config_fingerprint   TEXT NOT NULL,
	created_at           TEXT NOT NULL CHECK (length(created_at) = 30),
	updated_at           TEXT NOT NULL CHECK (length(updated_at) = 30)
)
;CREATE TABLE jellyfin_user_mappings (
	app_instance_uid TEXT NOT NULL,
	principal_uid    TEXT NOT NULL,
	backend_user_id  TEXT NOT NULL,
	backend_name     TEXT NOT NULL,
	updated_at       TEXT NOT NULL CHECK (length(updated_at) = 30),
	PRIMARY KEY (app_instance_uid, principal_uid)
)
;CREATE TABLE jellyfin_session_bindings (
	session_id          TEXT PRIMARY KEY,
	app_instance_uid    TEXT NOT NULL,
	principal_uid       TEXT NOT NULL,
	backend_session_ref TEXT NOT NULL,
	updated_at          TEXT NOT NULL CHECK (length(updated_at) = 30)
)
;CREATE TABLE jellyfin_library_bindings (
	app_instance_uid    TEXT NOT NULL,
	library_uid         TEXT NOT NULL,
	jellyfin_library_id TEXT NOT NULL,
	jellyfin_name       TEXT NOT NULL,
	collection_type     TEXT NOT NULL,
	mount_path          TEXT NOT NULL,
	shared_folders      TEXT NOT NULL,
	allowed_principals  TEXT NOT NULL,
	updated_at          TEXT NOT NULL CHECK (length(updated_at) = 30),
	PRIMARY KEY (app_instance_uid, library_uid)
);
