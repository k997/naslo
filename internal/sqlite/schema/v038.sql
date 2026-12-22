
CREATE TABLE sync_endpoints (
	uid                  TEXT NOT NULL PRIMARY KEY,
	name                 TEXT NOT NULL CHECK (name <> ''),
	host                 TEXT NOT NULL CHECK (host <> ''),
	port                 INTEGER NOT NULL CHECK (port >= 1 AND port <= 65535),
	username             TEXT NOT NULL CHECK (username <> ''),
	auth_method          TEXT NOT NULL CHECK (auth_method IN ('PASSWORD','PRIVATE_KEY')),
	credential_ref       TEXT NOT NULL CHECK (credential_ref <> ''),
	host_key_fingerprint TEXT NOT NULL CHECK (host_key_fingerprint LIKE 'SHA256:%'),
	root                 TEXT NOT NULL DEFAULT '',
	created_at           TEXT NOT NULL CHECK (length(created_at) = 30),
	updated_at           TEXT NOT NULL CHECK (length(updated_at) = 30)
);
