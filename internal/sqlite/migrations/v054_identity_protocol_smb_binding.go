package migrations

// v54 persists the Unix identity projection and the effect intent needed to
// recover interrupted SMB account operations.
const identityProtocolSMBBindingV54 = `
ALTER TABLE smb_account_gates
    ADD COLUMN operation TEXT NOT NULL DEFAULT ''
        CHECK (operation IN ('','SUPPLY','RESET','DISABLE','ENABLE','WITHDRAW'));
ALTER TABLE smb_account_gates
    ADD COLUMN outcome TEXT NOT NULL DEFAULT 'SUCCEEDED'
        CHECK (outcome IN ('SUCCEEDED','FAILED','UNCERTAIN'));
ALTER TABLE smb_account_gates
    ADD COLUMN detail TEXT NOT NULL DEFAULT '';
ALTER TABLE smb_account_gates
    ADD COLUMN previous_state TEXT NOT NULL DEFAULT ''
        CHECK (previous_state IN ('','placeholder','established','uncertain'));
ALTER TABLE smb_account_gates
    ADD COLUMN previous_present INTEGER NOT NULL DEFAULT 0
        CHECK (previous_present IN (0,1));
CREATE TABLE identity_protocol_unix_bindings (
    principal_uid TEXT PRIMARY KEY,
    unix_name TEXT NOT NULL UNIQUE,
    unix_uid INTEGER NOT NULL UNIQUE CHECK (unix_uid > 0 AND unix_uid <= 2147483647),
    unix_gid INTEGER NOT NULL UNIQUE CHECK (unix_gid > 0 AND unix_gid <= 2147483647),
    created_at TEXT NOT NULL CHECK (length(created_at) = 30),
    updated_at TEXT NOT NULL CHECK (length(updated_at) = 30)
)`

func init() {
	register(Migration{Version: 54, SQL: identityProtocolSMBBindingV54})
}
