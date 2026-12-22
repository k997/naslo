-- Numeric identity allocator state and permanent allocation ledger.

-- name: GetAllocatorState :one
SELECT high_water, "floor" AS floor, frozen, freeze_reason
FROM id_allocator_state
WHERE singleton = 1;

-- name: GetAllocatorLedgerMax :one
SELECT CAST(COALESCE(MAX(numeric_id), 0) AS INTEGER) AS ledger_max
FROM id_allocations;

-- name: AdvanceAllocatorHighWater :one
UPDATE id_allocator_state
SET high_water = high_water + 1,
    "floor" = MAX("floor", high_water + 1)
WHERE singleton = 1
RETURNING high_water;

-- name: GetAllocatorID :one
SELECT 1
FROM id_allocations
WHERE numeric_id = sqlc.arg('numeric_id');

-- name: GetAllocatorIDReason :one
SELECT reason
FROM id_allocations
WHERE numeric_id = sqlc.arg('numeric_id');

-- name: InsertAllocatedID :execrows
INSERT INTO id_allocations (numeric_id, reason, created_at)
VALUES (sqlc.arg('numeric_id'), 'ALLOCATED', sqlc.arg('created_at'));

-- name: InsertTombstoneIDIfAbsent :execrows
INSERT INTO id_allocations (numeric_id, reason, created_at)
VALUES (sqlc.arg('numeric_id'), sqlc.arg('reason'), sqlc.arg('created_at'))
ON CONFLICT (numeric_id) DO NOTHING;

-- name: RaiseAllocatorHighWaterForTombstone :execrows
UPDATE id_allocator_state
SET high_water = MAX(high_water, sqlc.arg('numeric_id')),
    "floor" = MAX("floor", sqlc.arg('numeric_id'))
WHERE singleton = 1;

-- name: FreezeAllocator :execrows
UPDATE id_allocator_state
SET frozen = 1, freeze_reason = sqlc.arg('freeze_reason')
WHERE singleton = 1;
