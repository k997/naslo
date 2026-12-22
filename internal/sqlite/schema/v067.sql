
CREATE TABLE instance_config_versions (
    instance_uid TEXT NOT NULL CHECK (length(instance_uid) > 0),
    fingerprint TEXT NOT NULL CHECK (length(fingerprint) BETWEEN 1 AND 256),
    epoch INTEGER NOT NULL CHECK (epoch >= 1),
    updated_at TEXT NOT NULL CHECK (length(updated_at) = 30),
    PRIMARY KEY (instance_uid)
) WITHOUT ROWID;
