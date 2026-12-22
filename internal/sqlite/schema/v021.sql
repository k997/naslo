
ALTER TABLE sync_jobs ADD COLUMN last_scheduled_slot TEXT NOT NULL DEFAULT ''
	CHECK (last_scheduled_slot = ''
		OR (length(last_scheduled_slot) = 8
			AND last_scheduled_slot GLOB '[0-9][0-9][0-9][0-9][0-9][0-9][0-9][0-9]'));
