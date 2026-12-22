
CREATE TABLE app_upgrade_journals (
	id TEXT PRIMARY KEY CHECK (id GLOB 'upgj-*' AND length(id) = 27),
	app_uid TEXT NOT NULL CHECK (length(app_uid) = 26 AND app_uid GLOB 'app-*'),
	phase TEXT NOT NULL CHECK (phase IN ('authorized','prepared','stopped','started','verified','settled','recovery-pending')),
	effect_issued TEXT NOT NULL CHECK (length(effect_issued) > 0 AND length(effect_issued) <= 64),
	evidence TEXT NOT NULL CHECK (length(evidence) <= 4096),
	recovery_eligibility TEXT NOT NULL CHECK (recovery_eligibility IN ('none','pre-start-rollback','restore-required','manual-recovery-required')),
	settled_outcome TEXT NOT NULL CHECK (settled_outcome IN ('','succeeded','failed','uncertain')),
	from_generation TEXT NOT NULL CHECK (length(from_generation) > 0 AND length(from_generation) <= 128),
	to_generation TEXT NOT NULL CHECK (length(to_generation) > 0 AND length(to_generation) <= 128),
	created_at TEXT NOT NULL CHECK (length(created_at) = 30),
	updated_at TEXT NOT NULL CHECK (length(updated_at) = 30)
);
CREATE INDEX idx_app_upgrade_journals_app_created
	ON app_upgrade_journals (app_uid, created_at);
CREATE UNIQUE INDEX idx_app_upgrade_journals_one_active
	ON app_upgrade_journals (app_uid) WHERE settled_outcome <> 'succeeded' AND settled_outcome <> 'failed';
