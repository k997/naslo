
CREATE TABLE principals_v51 (
	id TEXT PRIMARY KEY,
	source TEXT NOT NULL CHECK (source IN ('LOCAL','LINUX_LOCAL','LDAP','AD')),
	type TEXT NOT NULL CHECK (type IN ('USER','GROUP','APP','PROTOCOL')),
	name TEXT NOT NULL,
	state TEXT NOT NULL CHECK (state IN ('PROVISIONING','ACTIVE','DISABLED','DELETING','TOMBSTONED')),
	created_at TEXT NOT NULL CHECK (length(created_at) = 30),
	updated_at TEXT NOT NULL CHECK (length(updated_at) = 30),
	UNIQUE (source, name)
);
INSERT INTO principals_v51 (id, source, type, name, state, created_at, updated_at)
	SELECT id, source, type, name, state, created_at, updated_at FROM principals;
DROP TABLE principals;
ALTER TABLE principals_v51 RENAME TO principals;
CREATE TABLE identity_protocol_credentials (
	principal_uid TEXT NOT NULL,
	protocol TEXT NOT NULL CHECK (protocol IN ('SMB')),
	created_at TEXT NOT NULL CHECK (length(created_at) = 30),
	updated_at TEXT NOT NULL CHECK (length(updated_at) = 30),
	PRIMARY KEY (principal_uid, protocol)
);
