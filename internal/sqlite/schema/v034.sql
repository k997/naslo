CREATE TABLE identity_credentials (
	principal_uid TEXT PRIMARY KEY,
	credential_epoch INTEGER NOT NULL CHECK (credential_epoch >= 1),
	password_ref TEXT NOT NULL,
	totp_ref TEXT,
	totp_pending_ref TEXT,
	updated_at TEXT NOT NULL CHECK (length(updated_at) = 30)
);
DROP TABLE sessions;
CREATE TABLE sessions (
	token_hash TEXT PRIMARY KEY,
	principal_uid TEXT NOT NULL,
	credential_epoch INTEGER NOT NULL CHECK (credential_epoch >= 0),
	issued_at TEXT NOT NULL CHECK (length(issued_at) = 30),
	idle_expires_at TEXT NOT NULL CHECK (length(idle_expires_at) = 30),
	absolute_expires_at TEXT NOT NULL CHECK (length(absolute_expires_at) = 30),
	state TEXT NOT NULL CHECK (state IN ('ACTIVE','REVOKED','EXPIRED'))
);
CREATE INDEX sessions_principal_state ON sessions(principal_uid, state);
