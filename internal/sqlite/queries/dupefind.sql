-- Fixed queries for the dupefind scan result ledger (v085 tables).
-- Sweep discipline (naslo-zplfk): a new submit of the same subject sweeps
-- the subject's old scan results inside the submit transaction, plus an
-- age-based fallback for rows past the retention horizon. No background GC
-- job exists; these deletes run where the submit writes.

-- name: InsertDupefindGroup :execrows
INSERT INTO dupefind_groups (
    uid, scan_uid, seq, digest, size, count, wasted_bytes, keep_seq, created_at
)
VALUES (
    sqlc.arg('uid'), sqlc.arg('scan_uid'), sqlc.arg('seq'), sqlc.arg('digest'),
    sqlc.arg('size'), sqlc.arg('count'), sqlc.arg('wasted_bytes'), sqlc.arg('keep_seq'),
    sqlc.arg('created_at')
);

-- name: InsertDupefindMember :execrows
INSERT INTO dupefind_members (
    scan_uid, group_seq, seq, root_id, rel_path, size, mtime_ns, ino
)
VALUES (
    sqlc.arg('scan_uid'), sqlc.arg('group_seq'), sqlc.arg('seq'), sqlc.arg('root_id'),
    sqlc.arg('rel_path'), sqlc.arg('size'), sqlc.arg('mtime_ns'), sqlc.arg('ino')
);

-- name: DeleteDupefindScanResults :execrows
DELETE FROM dupefind_groups
WHERE scan_uid = sqlc.arg('scan_uid');

-- name: DeleteDupefindScanMembers :execrows
DELETE FROM dupefind_members
WHERE scan_uid = sqlc.arg('scan_uid');

-- name: DeleteDupefindSubjectScanUIDs :many
-- Terminal scans only: a queued/running/interrupted scan keeps its rows
-- (occupancy discipline, cleared by its own resume leg on re-run), and the
-- target fence already serializes non-terminal scans of this kind.
SELECT id FROM operations
WHERE kind = 'files.dupefind.scan' AND subject = sqlc.arg('subject')
  AND state IN ('succeeded', 'failed', 'cancelled');

-- name: DeleteDupefindAgedScanUIDs :many
-- Aged fallback over terminal scans only (same occupancy discipline).
SELECT id FROM operations
WHERE kind = 'files.dupefind.scan'
  AND state IN ('succeeded', 'failed', 'cancelled')
  AND finished_at IS NOT NULL AND finished_at < sqlc.arg('before');

-- name: CountDupefindGroupsOfScan :one
SELECT count(*) FROM dupefind_groups
WHERE scan_uid = sqlc.arg('scan_uid');

-- name: ListDupefindGroupsOfScan :many
SELECT uid, scan_uid, seq, digest, size, count, wasted_bytes, keep_seq, created_at
FROM dupefind_groups
WHERE scan_uid = sqlc.arg('scan_uid') AND seq > sqlc.arg('after_seq')
ORDER BY seq
LIMIT sqlc.arg('limit');

-- name: ListDupefindMembersOfGroup :many
SELECT scan_uid, group_seq, seq, root_id, rel_path, size, mtime_ns, ino
FROM dupefind_members
WHERE scan_uid = sqlc.arg('scan_uid') AND group_seq = sqlc.arg('group_seq')
  AND seq > sqlc.arg('after_seq')
ORDER BY seq
LIMIT sqlc.arg('limit');
