package migrations

// v67 records the durable floor of each instance's common config version
// epoch (naslo-tper): the epoch folded from provider fingerprints was
// process-local and restarted at 1; persisting the last settled
// (instance, fingerprint, epoch) makes the epoch monotonic across restarts
// — a fresh process resumes from the durable floor instead of recounting,
// and a same-fingerprint republication after restart folds to the same
// version (§4.3: 各协议视角读回一致,不各自维护一份).
const instanceConfigVersionsV67 = `
CREATE TABLE instance_config_versions (
    instance_uid TEXT NOT NULL CHECK (length(instance_uid) > 0),
    fingerprint TEXT NOT NULL CHECK (length(fingerprint) BETWEEN 1 AND 256),
    epoch INTEGER NOT NULL CHECK (epoch >= 1),
    updated_at TEXT NOT NULL CHECK (length(updated_at) = 30),
    PRIMARY KEY (instance_uid)
) WITHOUT ROWID;`

func init() { register(Migration{Version: 67, SQL: instanceConfigVersionsV67}) }
