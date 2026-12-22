
CREATE TABLE share_folder_grants (
	folder_id  TEXT NOT NULL,
	subject    TEXT NOT NULL CHECK (subject <> ''),
	access     TEXT NOT NULL CHECK (access IN ('RW','RO','DENY')),
	created_at TEXT NOT NULL CHECK (length(created_at) = 30),
	updated_at TEXT NOT NULL CHECK (length(updated_at) = 30),
	PRIMARY KEY (folder_id, subject)
);
