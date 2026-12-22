
CREATE TABLE content_index_policies (
	folder_uid TEXT PRIMARY KEY,
	space_uid TEXT NOT NULL DEFAULT '',
	anchor_rel TEXT NOT NULL DEFAULT '',
	enabled INTEGER NOT NULL CHECK (enabled IN (0, 1)),
	updated_at TEXT NOT NULL CHECK (length(updated_at) = 30)
);

CREATE TABLE content_index_docs (
	rowid_pk INTEGER PRIMARY KEY,
	folder_uid TEXT NOT NULL CHECK (folder_uid <> ''),
	rel TEXT NOT NULL CHECK (rel <> ''),
	mtime_ns INTEGER NOT NULL DEFAULT 0,
	size INTEGER NOT NULL DEFAULT 0,
	updated_at TEXT NOT NULL CHECK (length(updated_at) = 30),
	UNIQUE (folder_uid, rel)
);
CREATE INDEX idx_content_index_docs_folder ON content_index_docs (folder_uid, rowid_pk);

CREATE VIRTUAL TABLE content_index_fts USING fts5(body, tokenize = 'unicode61 remove_diacritics 2');
