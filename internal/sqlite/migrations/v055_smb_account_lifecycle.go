package migrations

// v55 persists disabled and withdrawn SMB gate states without dropping the
// generation/intent evidence carried by v54.
const smbAccountLifecycleV55 = `
ALTER TABLE smb_account_gates RENAME TO smb_account_gates_v54;
CREATE TABLE smb_account_gates (
    uid INTEGER PRIMARY KEY CHECK (uid > 0),
    state TEXT NOT NULL CHECK (state IN ('placeholder','established','uncertain','disabled','withdrawn')),
    generation INTEGER NOT NULL CHECK (generation > 0),
    updated_at TEXT NOT NULL CHECK (length(updated_at) = 30),
    operation TEXT NOT NULL DEFAULT '' CHECK (operation IN ('','SUPPLY','RESET','DISABLE','ENABLE','WITHDRAW')),
    outcome TEXT NOT NULL DEFAULT 'SUCCEEDED' CHECK (outcome IN ('SUCCEEDED','FAILED','UNCERTAIN')),
    detail TEXT NOT NULL DEFAULT '',
    previous_state TEXT NOT NULL DEFAULT '' CHECK (previous_state IN ('','placeholder','established','uncertain','disabled','withdrawn')),
    previous_present INTEGER NOT NULL DEFAULT 0 CHECK (previous_present IN (0,1))
);
INSERT INTO smb_account_gates
    (uid,state,generation,updated_at,operation,outcome,detail,previous_state,previous_present)
SELECT uid,state,generation,updated_at,operation,outcome,detail,previous_state,previous_present
FROM smb_account_gates_v54;
DROP TABLE smb_account_gates_v54;`

func init() { register(Migration{Version: 55, SQL: smbAccountLifecycleV55}) }
