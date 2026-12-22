CREATE TABLE file_op_items (
	batch_uid TEXT NOT NULL,
	seq INTEGER NOT NULL CHECK (seq >= 0),
	op_kind TEXT NOT NULL CHECK (op_kind IN ('files.copy','files.move','files.delete')),
	principal TEXT NOT NULL DEFAULT '',
	src_rel TEXT NOT NULL CHECK (src_rel <> ''),
	dst_rel TEXT NOT NULL DEFAULT '',
	state TEXT NOT NULL CHECK (state IN ('PENDING','STAGED','DEST_DURABLE','DELETE_PENDING','DONE','FAILED','UNRESOLVED')),
	src_dev INTEGER NOT NULL DEFAULT 0,
	src_ino INTEGER NOT NULL DEFAULT 0,
	src_mtime_ns INTEGER NOT NULL DEFAULT 0,
	src_size INTEGER NOT NULL DEFAULT 0,
	digest TEXT NOT NULL DEFAULT '' CHECK (length(digest) IN (0, 64)),
	staging_dir TEXT NOT NULL DEFAULT '',
	staging_file TEXT NOT NULL DEFAULT '',
	dest_dev INTEGER NOT NULL DEFAULT 0,
	dest_ino INTEGER NOT NULL DEFAULT 0,
	error_code TEXT NOT NULL DEFAULT '',
	error_reason TEXT NOT NULL DEFAULT '',
	updated_at TEXT NOT NULL CHECK (length(updated_at) = 30),
	PRIMARY KEY (batch_uid, seq),
	CHECK ((op_kind = 'files.delete' AND dst_rel = '') OR (op_kind <> 'files.delete' AND dst_rel <> ''))
);
CREATE INDEX idx_file_op_items_state ON file_op_items (state, updated_at);
