package migrations

const identityReauthTicketsV57 = `
CREATE TABLE identity_reauth_tickets (
    token_hash TEXT PRIMARY KEY CHECK (length(token_hash) = 64),
    principal_uid TEXT NOT NULL CHECK (length(principal_uid) > 0),
    session_token_hash TEXT NOT NULL CHECK (length(session_token_hash) = 64),
    operation TEXT NOT NULL CHECK (length(operation) BETWEEN 1 AND 128),
    target TEXT NOT NULL CHECK (length(target) BETWEEN 1 AND 512),
    intent_digest TEXT NOT NULL CHECK (length(intent_digest) = 64),
    state TEXT NOT NULL CHECK (state IN ('ACTIVE','RESERVED','UNCERTAIN','CONSUMED')),
    created_at TEXT NOT NULL CHECK (length(created_at) = 30),
    expires_at TEXT NOT NULL CHECK (length(expires_at) = 30)
) WITHOUT ROWID;

CREATE INDEX idx_identity_reauth_target
    ON identity_reauth_tickets (principal_uid, operation, target, state, expires_at);

CREATE UNIQUE INDEX idx_identity_reauth_one_unresolved_target
    ON identity_reauth_tickets (principal_uid, operation, target)
    WHERE state IN ('RESERVED','UNCERTAIN');`

func init() { register(Migration{Version: 57, SQL: identityReauthTicketsV57}) }
