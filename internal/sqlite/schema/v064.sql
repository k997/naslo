
ALTER TABLE operations ADD COLUMN subject TEXT NOT NULL DEFAULT 'SYSTEM' CHECK (subject <> '');
CREATE INDEX operations_subject_created ON operations (subject, created_at, id);
