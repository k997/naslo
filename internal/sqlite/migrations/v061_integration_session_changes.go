package migrations

// v61 retains credential references before backend authentication and until
// retirement observations and conditional binding publication are confirmed.
const integrationSessionChangesV61 = `CREATE TABLE integration_session_changes (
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
)`

func init() { register(Migration{Version: 61, SQL: integrationSessionChangesV61}) }
