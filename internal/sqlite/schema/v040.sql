
CREATE TABLE sftpgo_accounts (
	instance_uid TEXT NOT NULL CHECK (instance_uid GLOB 'pin-*' AND length(instance_uid) = 26),
	username     TEXT NOT NULL CHECK (length(username) BETWEEN 1 AND 64),
	secret_hash  TEXT NOT NULL DEFAULT '' CHECK (length(secret_hash) <= 256),
	public_keys  TEXT NOT NULL DEFAULT '[]',
	created_at   TEXT NOT NULL CHECK (length(created_at) = 30),
	updated_at   TEXT NOT NULL CHECK (length(updated_at) = 30),
	PRIMARY KEY (instance_uid, username)
);
