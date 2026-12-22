package migrations

// v56 records provider-confirmed managed-file fingerprints so external edits
// remain detectable after the daemon process restarts.
const managedConfigBaselinesV56 = `
CREATE TABLE managed_config_baselines (
    provider TEXT NOT NULL CHECK (provider IN ('smb','sftpgo','nfs')),
    managed_path TEXT NOT NULL CHECK (length(managed_path) > 0),
    fingerprint TEXT NOT NULL CHECK (length(fingerprint) BETWEEN 1 AND 256),
    updated_at TEXT NOT NULL CHECK (length(updated_at) = 30),
    PRIMARY KEY (provider, managed_path)
) WITHOUT ROWID;`

func init() { register(Migration{Version: 56, SQL: managedConfigBaselinesV56}) }
