CREATE TABLE integration_session_changes (
 kind TEXT NOT NULL CHECK(kind IN ('jellyfin','immich')),
 session_id TEXT NOT NULL,
 operation_uid TEXT NOT NULL,
 app_instance_uid TEXT NOT NULL,
 principal_uid TEXT NOT NULL,
 backend_user_id TEXT NOT NULL,
 old_ref TEXT NOT NULL,
 new_ref TEXT NOT NULL,
 phase TEXT NOT NULL CHECK(phase IN ('LOGIN_STARTED','CREATED','READY','REVOKING')),
 updated_at TEXT NOT NULL,
 PRIMARY KEY(kind,session_id)
);
