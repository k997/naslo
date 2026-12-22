
CREATE TABLE onlyoffice_instances (
	app_instance_uid   TEXT PRIMARY KEY,
	base_url           TEXT NOT NULL,
	callback_base_url  TEXT NOT NULL,
	jwt_secret_ref     TEXT NOT NULL,
	backend_version    TEXT NOT NULL,
	supported_contract TEXT NOT NULL,
	created_at         TEXT NOT NULL CHECK (length(created_at) = 30),
	updated_at         TEXT NOT NULL CHECK (length(updated_at) = 30)
);
