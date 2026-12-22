CREATE TABLE smb_account_gates (
	uid INTEGER PRIMARY KEY CHECK (uid > 0),
	state TEXT NOT NULL CHECK (state IN ('placeholder','established','uncertain')),
	generation INTEGER NOT NULL CHECK (generation > 0),
	updated_at TEXT NOT NULL CHECK (length(updated_at) = 30)
);
