
CREATE TABLE jellyfin_collection_ownerships (
	app_instance_uid TEXT NOT NULL,
	collection_id    TEXT NOT NULL,
	backend_user_id  TEXT NOT NULL,
	updated_at       TEXT NOT NULL CHECK (length(updated_at) = 30),
	PRIMARY KEY (app_instance_uid, collection_id)
);
