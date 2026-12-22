
ALTER TABLE upload_sessions ADD COLUMN root_id TEXT NOT NULL DEFAULT '';
ALTER TABLE file_op_items ADD COLUMN src_root TEXT NOT NULL DEFAULT '';
ALTER TABLE file_op_items ADD COLUMN dst_root TEXT NOT NULL DEFAULT '';
ALTER TABLE file_trash_items ADD COLUMN root_id TEXT NOT NULL DEFAULT '';
DROP INDEX idx_file_trash_items_path;
CREATE INDEX idx_file_trash_items_path ON file_trash_items (folder_uid, root_id, original_rel, state);
