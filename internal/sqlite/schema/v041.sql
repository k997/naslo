CREATE TABLE identity_passkeys (
	credential_id TEXT PRIMARY KEY,
	principal_uid TEXT NOT NULL,
	label TEXT NOT NULL,
	public_key BLOB NOT NULL,
	attestation_format TEXT NOT NULL,
	aaguid TEXT NOT NULL,
	sign_count INTEGER NOT NULL CHECK (sign_count >= 0),
	transports TEXT NOT NULL,
	backup_eligible INTEGER NOT NULL CHECK (backup_eligible IN (0,1)),
	backup_state INTEGER NOT NULL CHECK (backup_state IN (0,1)),
	created_at TEXT NOT NULL CHECK (length(created_at) = 30),
	last_used_at TEXT CHECK (last_used_at IS NULL OR length(last_used_at) = 30)
);
CREATE INDEX identity_passkeys_principal ON identity_passkeys(principal_uid);
CREATE TABLE identity_webauthn_ceremonies (
	challenge TEXT PRIMARY KEY,
	kind TEXT NOT NULL CHECK (kind IN ('REGISTRATION','ASSERTION')),
	principal_uid TEXT,
	session_data TEXT NOT NULL,
	created_at TEXT NOT NULL CHECK (length(created_at) = 30),
	expires_at TEXT NOT NULL CHECK (length(expires_at) = 30)
);
