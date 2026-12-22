-- Fixed principal and user-management queries over the local schema.

-- name: InsertPrincipal :execrows
INSERT INTO principals (id, source, type, name, state, created_at, updated_at)
VALUES (
    sqlc.arg('id'), sqlc.arg('source'), sqlc.arg('type'), sqlc.arg('name'),
    sqlc.arg('state'), sqlc.arg('created_at'), sqlc.arg('updated_at')
);

-- name: GetPrincipalByUID :one
SELECT id, source, type, name, state, created_at, updated_at
FROM principals
WHERE id = sqlc.arg('id');

-- name: GetPrincipalBySourceAndName :one
SELECT id, source, type, name, state, created_at, updated_at
FROM principals
WHERE source = sqlc.arg('source') AND name = sqlc.arg('name');

-- name: GetLocalUserByLogin :one
SELECT id, source, type, name, state, created_at, updated_at
FROM principals
WHERE source = 'LOCAL' AND type = 'USER' AND name = sqlc.arg('login_name');

-- name: ListPrincipals :many
SELECT id, source, type, name, state, created_at, updated_at
FROM principals
ORDER BY type, source, name, id;

-- name: UpdatePrincipalState :execrows
UPDATE principals
SET state = sqlc.arg('state'), updated_at = sqlc.arg('updated_at')
WHERE id = sqlc.arg('id');

-- name: UpsertPrincipalRole :execrows
INSERT INTO principal_roles (principal_id, role, created_at)
VALUES (sqlc.arg('principal_id'), sqlc.arg('role'), sqlc.arg('created_at'))
ON CONFLICT(principal_id) DO UPDATE SET role = excluded.role;

-- name: GetPrincipalRole :one
SELECT role
FROM principal_roles
WHERE principal_id = sqlc.arg('principal_id');

-- name: DeletePrincipalPasskeys :execrows
DELETE FROM identity_passkeys
WHERE principal_uid = sqlc.arg('principal_uid');

-- name: DeletePrincipalWebAuthnCeremonies :execrows
DELETE FROM identity_webauthn_ceremonies
WHERE principal_uid = sqlc.arg('principal_uid');

-- name: DeletePrincipal :execrows
DELETE FROM principals
WHERE id = sqlc.arg('id');

-- name: CountPrincipalOwnedRows :one
SELECT
    (SELECT count(*) FROM principals WHERE id = sqlc.arg('id'))
  + (SELECT count(*) FROM principal_roles WHERE principal_id = sqlc.arg('id'))
  + (SELECT count(*) FROM identity_credentials WHERE principal_uid = sqlc.arg('id'))
  + (SELECT count(*) FROM identity_passkeys WHERE principal_uid = sqlc.arg('id'))
  + (SELECT count(*) FROM identity_webauthn_ceremonies WHERE principal_uid = sqlc.arg('id'))
  + (SELECT count(*) FROM identity_protocol_credentials WHERE principal_uid = sqlc.arg('id'));

-- name: ListUserAccounts :many
SELECT p.id AS uid, p.source, p.type, p.name, p.state,
       p.created_at, p.updated_at, r.role
FROM principals p
LEFT JOIN principal_roles r ON r.principal_id = p.id
WHERE p.type IN (sqlc.arg('user_type'), sqlc.arg('secondary_type'))
ORDER BY p.type, p.source, p.name, p.id;

-- name: ListGroups :many
SELECT id, source, type, name, state, created_at, updated_at
FROM principals
WHERE type = sqlc.arg('principal_type')
ORDER BY source, name, id;
