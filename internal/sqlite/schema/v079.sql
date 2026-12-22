
ALTER TABLE jellyfin_instances ADD COLUMN base_url TEXT NOT NULL DEFAULT '';
ALTER TABLE immich_instances ADD COLUMN base_url TEXT NOT NULL DEFAULT '';
