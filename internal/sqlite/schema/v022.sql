CREATE TABLE notify_rules (
	seq INTEGER PRIMARY KEY AUTOINCREMENT,
	uid TEXT NOT NULL UNIQUE CHECK (uid GLOB 'nr-*' AND length(uid) = 25),
	name TEXT NOT NULL CHECK (length(name) BETWEEN 1 AND 128),
	recipient TEXT NOT NULL CHECK (length(recipient) BETWEEN 1 AND 128),
	channel TEXT NOT NULL CHECK (length(channel) BETWEEN 1 AND 256),
	severities TEXT NOT NULL DEFAULT '' CHECK (length(severities) <= 64),
	kinds TEXT NOT NULL DEFAULT '' CHECK (length(kinds) <= 32),
	subject_prefix TEXT NOT NULL DEFAULT '' CHECK (length(subject_prefix) <= 128),
	created_at TEXT NOT NULL CHECK (length(created_at) = 30),
	updated_at TEXT NOT NULL CHECK (length(updated_at) = 30)
);
