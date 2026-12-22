
CREATE TABLE jellyfin_access_revocations (
	app_instance_uid TEXT NOT NULL,
	principal_uid    TEXT NOT NULL,
	revoked_at       TEXT NOT NULL CHECK (length(revoked_at) = 30),
	PRIMARY KEY (app_instance_uid, principal_uid)
)
;CREATE TABLE immich_access_revocations (
	app_instance_uid TEXT NOT NULL,
	principal_uid    TEXT NOT NULL,
	revoked_at       TEXT NOT NULL CHECK (length(revoked_at) = 30),
	PRIMARY KEY (app_instance_uid, principal_uid)
);
