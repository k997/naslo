
CREATE TABLE managed_config_baselines_v72 (
    provider TEXT NOT NULL CHECK (provider IN ('smb','sftpgo','nfs','webdav','gerbera')),
    managed_path TEXT NOT NULL CHECK (length(managed_path) > 0),
    fingerprint TEXT NOT NULL CHECK (length(fingerprint) BETWEEN 1 AND 256),
    updated_at TEXT NOT NULL CHECK (length(updated_at) = 30),
    PRIMARY KEY (provider, managed_path)
) WITHOUT ROWID;
INSERT INTO managed_config_baselines_v72 (provider, managed_path, fingerprint, updated_at)
    SELECT provider, managed_path, fingerprint, updated_at FROM managed_config_baselines;
DROP TABLE managed_config_baselines;
ALTER TABLE managed_config_baselines_v72 RENAME TO managed_config_baselines;
