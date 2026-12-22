CREATE TABLE maintenance_tasks (
	id TEXT PRIMARY KEY CHECK (id GLOB 'mt-*' AND length(id) = 25),
	kind TEXT NOT NULL CHECK (kind IN ('MAINTENANCE','SELFTEST','UPDATE')),
	name TEXT NOT NULL CHECK (length(name) BETWEEN 1 AND 128),
	schedule_json TEXT NOT NULL DEFAULT '{}' CHECK (json_valid(schedule_json) AND length(schedule_json) BETWEEN 2 AND 256),
	resource_key TEXT NOT NULL DEFAULT '' CHECK (length(resource_key) <= 128),
	last_scheduled_slot TEXT NOT NULL DEFAULT ''
		CHECK (last_scheduled_slot = ''
			OR (length(last_scheduled_slot) = 8
				AND last_scheduled_slot GLOB '[0-9][0-9][0-9][0-9][0-9][0-9][0-9][0-9]')),
	created_at TEXT NOT NULL CHECK (length(created_at) = 30),
	updated_at TEXT NOT NULL CHECK (length(updated_at) = 30)
);
