
ALTER TABLE shared_folders ADD COLUMN protocol_hidden INTEGER NOT NULL DEFAULT 0 CHECK (protocol_hidden IN (0,1));
ALTER TABLE shared_folders ADD COLUMN ui_hidden INTEGER NOT NULL DEFAULT 0 CHECK (ui_hidden IN (0,1));
