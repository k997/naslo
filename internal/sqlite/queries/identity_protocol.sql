-- Protocol-account credentials (identity_protocol_credentials, v051) and the
-- protocol account list read. One row per (principal, protocol): the recorded
-- supply fact of a protocol-specific account's protocol authentication
-- credential (naslo-8pdi). The login credential face stays identity_credentials;
-- this table carries the protocol dimension only.

-- name: InsertProtocolCredential :execrows
INSERT INTO identity_protocol_credentials (principal_uid, protocol, created_at, updated_at)
VALUES (sqlc.arg('principal_uid'), sqlc.arg('protocol'), sqlc.arg('created_at'), sqlc.arg('updated_at'))
ON CONFLICT(principal_uid, protocol) DO UPDATE
SET updated_at = excluded.updated_at;

-- name: DeletePrincipalProtocolCredentials :execrows
DELETE FROM identity_protocol_credentials
WHERE principal_uid = sqlc.arg('principal_uid');

-- name: DeleteProtocolCredential :execrows
DELETE FROM identity_protocol_credentials
WHERE principal_uid = sqlc.arg('principal_uid') AND protocol = sqlc.arg('protocol');

-- name: CountProtocolCredential :one
SELECT count(*) FROM identity_protocol_credentials
WHERE principal_uid = sqlc.arg('principal_uid') AND protocol = sqlc.arg('protocol');

-- name: CountPrincipalProtocolCredentials :one
SELECT count(*) FROM identity_protocol_credentials
WHERE principal_uid = sqlc.arg('principal_uid');

-- name: ListProtocolAccounts :many
SELECT p.id AS uid, p.source, p.type, p.name, p.state,
       p.created_at, p.updated_at
FROM principals p
JOIN identity_protocol_credentials c ON c.principal_uid = p.id
WHERE c.protocol = sqlc.arg('protocol') AND p.type = 'PROTOCOL'
ORDER BY p.source, p.name, p.id;

-- name: ListIdentityAccounts :many
SELECT p.id AS uid, p.source, p.type, p.name, p.state,
       COALESCE(r.role, '') AS role,
       p.created_at, p.updated_at,
       CASE WHEN c.principal_uid IS NULL THEN 0 ELSE 1 END AS smb_supplied,
       COALESCE(b.unix_name, '') AS unix_name,
       COALESCE(b.unix_uid, 0) AS unix_uid,
       COALESCE(b.unix_gid, 0) AS unix_gid,
       COALESCE(g.state, '') AS smb_gate_state,
       COALESCE(g.operation, '') AS smb_operation,
       COALESCE(g.outcome, '') AS smb_outcome,
       COALESCE(g.detail, '') AS smb_detail
FROM principals p
LEFT JOIN principal_roles r ON r.principal_id = p.id
LEFT JOIN identity_protocol_credentials c
       ON c.principal_uid = p.id AND c.protocol = 'SMB'
LEFT JOIN identity_protocol_unix_bindings b ON b.principal_uid = p.id
LEFT JOIN smb_account_gates g ON g.uid = b.unix_uid
WHERE p.type IN ('USER','PROTOCOL')
ORDER BY p.type, p.source, p.name, p.id;

-- name: GetProtocolUnixBinding :one
SELECT principal_uid, unix_name, unix_uid, unix_gid, created_at, updated_at
FROM identity_protocol_unix_bindings
WHERE principal_uid = sqlc.arg('principal_uid');

-- name: InsertProtocolUnixBinding :execrows
INSERT INTO identity_protocol_unix_bindings
    (principal_uid, unix_name, unix_uid, unix_gid, created_at, updated_at)
VALUES
    (sqlc.arg('principal_uid'), sqlc.arg('unix_name'), sqlc.arg('unix_uid'),
     sqlc.arg('unix_gid'), sqlc.arg('created_at'), sqlc.arg('updated_at'));
