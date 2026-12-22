
CREATE TABLE principals_v3 (
	id TEXT PRIMARY KEY,
	source TEXT NOT NULL CHECK (source IN ('LOCAL','LDAP','AD')),
	type TEXT NOT NULL CHECK (type IN ('USER','GROUP','APP')),
	name TEXT NOT NULL,
	state TEXT NOT NULL CHECK (state IN ('PROVISIONING','ACTIVE','DISABLED','DELETING','TOMBSTONED')),
	created_at TEXT NOT NULL CHECK (length(created_at) = 30),
	updated_at TEXT NOT NULL CHECK (length(updated_at) = 30),
	UNIQUE (source, name)
);
INSERT INTO principals_v3 (id, source, type, name, state, created_at, updated_at)
	SELECT id, 'LOCAL', 'USER', name, 'ACTIVE', created_at, created_at FROM principals;
DROP TABLE principals;
ALTER TABLE principals_v3 RENAME TO principals;
CREATE TABLE principal_roles (
	principal_id TEXT PRIMARY KEY REFERENCES principals(id) ON DELETE CASCADE,
	role TEXT NOT NULL CHECK (role IN ('ADMIN','USER')),
	created_at TEXT NOT NULL CHECK (length(created_at) = 30)
);
CREATE TABLE group_members (
	group_id TEXT NOT NULL REFERENCES principals(id),
	member_id TEXT NOT NULL REFERENCES principals(id),
	created_at TEXT NOT NULL CHECK (length(created_at) = 30),
	PRIMARY KEY (group_id, member_id),
	CHECK (group_id <> member_id)
);
