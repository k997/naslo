-- System metrics history and maintenance registry.

-- name: InsertSystemMetricSampleReturningID :one
INSERT INTO metric_samples (
    collected_at, cpu_usage_pct, mem_total_bytes, mem_available_bytes,
    temp_max_celsius, fan_max_rpm, created_at
)
VALUES (
    sqlc.arg('collected_at'), sqlc.arg('cpu_usage_pct'), sqlc.arg('mem_total_bytes'),
    sqlc.arg('mem_available_bytes'), sqlc.arg('temp_max_celsius'), sqlc.arg('fan_max_rpm'),
    sqlc.arg('created_at')
)
RETURNING id;

-- name: ListSystemMetricHistory :many
SELECT id, collected_at, cpu_usage_pct, mem_total_bytes, mem_available_bytes, temp_max_celsius, fan_max_rpm
FROM metric_samples
WHERE (sqlc.arg('has_from') = 0 OR collected_at >= sqlc.arg('from_at'))
  AND (sqlc.arg('has_to') = 0 OR collected_at < sqlc.arg('to_at'))
ORDER BY collected_at DESC, id DESC
LIMIT sqlc.arg('limit');

-- name: DeleteSystemMetricsBefore :execrows
DELETE FROM metric_samples WHERE collected_at < sqlc.arg('cutoff');

-- name: PruneSystemMetricsToLatestRows :execrows
DELETE FROM metric_samples
WHERE id NOT IN (
    SELECT id FROM metric_samples ORDER BY collected_at DESC, id DESC LIMIT sqlc.arg('max_rows')
);

-- name: InsertMaintenanceTask :execrows
INSERT INTO maintenance_tasks (
    id, kind, name, schedule_json, resource_key, last_scheduled_slot, created_at, updated_at
)
VALUES (
    sqlc.arg('id'), sqlc.arg('kind'), sqlc.arg('name'), sqlc.arg('schedule_json'),
    sqlc.arg('resource_key'), '', sqlc.arg('created_at'), sqlc.arg('updated_at')
);

-- name: DeleteMaintenanceTask :execrows
DELETE FROM maintenance_tasks WHERE id = sqlc.arg('id');

-- name: ListMaintenanceTasks :many
SELECT id, kind, name, schedule_json, resource_key, last_scheduled_slot, created_at, updated_at
FROM maintenance_tasks
ORDER BY created_at, id;

-- name: ConsumeMaintenanceSlotCAS :execrows
UPDATE maintenance_tasks
SET last_scheduled_slot = sqlc.arg('slot'), updated_at = sqlc.arg('updated_at')
WHERE id = sqlc.arg('id') AND last_scheduled_slot < sqlc.arg('slot');
