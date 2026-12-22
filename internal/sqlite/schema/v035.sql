
ALTER TABLE sync_jobs ADD COLUMN delete_authorized_at TEXT NOT NULL DEFAULT ''
	CHECK (delete_authorized_at = '' OR length(delete_authorized_at) = 30);
