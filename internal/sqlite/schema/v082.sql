
CREATE TABLE identity_protocol_credentials_v82 (
	principal_uid TEXT NOT NULL,
	protocol TEXT NOT NULL CHECK (protocol IN ('SMB','SFTP')),
	created_at TEXT NOT NULL CHECK (length(created_at) = 30),
	updated_at TEXT NOT NULL CHECK (length(updated_at) = 30),
	PRIMARY KEY (principal_uid, protocol)
);
INSERT INTO identity_protocol_credentials_v82 (principal_uid, protocol, created_at, updated_at)
	SELECT principal_uid, protocol, created_at, updated_at FROM identity_protocol_credentials;
DROP TABLE identity_protocol_credentials;
ALTER TABLE identity_protocol_credentials_v82 RENAME TO identity_protocol_credentials;
