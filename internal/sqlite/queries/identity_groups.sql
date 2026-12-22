-- name: CountGroupMembershipsByMember :one
SELECT count(*)
FROM group_members
WHERE member_id = ?;

-- name: CountGroupMembershipPair :one
SELECT count(*)
FROM group_members
WHERE group_id = sqlc.arg('group_id')
  AND member_id = sqlc.arg('member_id');

-- name: InsertGroupMembership :execrows
INSERT INTO group_members (group_id, member_id, created_at)
VALUES (sqlc.arg('group_id'), sqlc.arg('member_id'), sqlc.arg('created_at'));

-- name: DeleteGroupMembership :execrows
DELETE FROM group_members
WHERE group_id = sqlc.arg('group_id')
  AND member_id = sqlc.arg('member_id');

-- name: ListGroupMembers :many
SELECT p.id, p.source, p.type, p.name, p.state, p.created_at, p.updated_at
FROM group_members m
JOIN principals p ON p.id = m.member_id
WHERE m.group_id = ?
ORDER BY p.name, p.id;

-- name: ListGroupsForMember :many
SELECT p.id, p.source, p.type, p.name, p.state, p.created_at, p.updated_at
FROM group_members m
JOIN principals p ON p.id = m.group_id
WHERE m.member_id = ?
ORDER BY p.name, p.id;
