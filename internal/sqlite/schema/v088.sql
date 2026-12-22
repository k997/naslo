ALTER TABLE nas_meta ADD COLUMN db_role TEXT NOT NULL DEFAULT ''
	CHECK (db_role IN ('','core','manager'));
