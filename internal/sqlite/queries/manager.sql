-- Manager-owned persistence queries (naslo-m4m6 Phase 2). The alert outbox
-- is the durable delivery queue behind the management alert facts POSTed to
-- the Core /api/v1/service/alerts face: persist first, deliver second
-- (2xx deletes the row, 4xx deletes the row with a log record, network
-- and 5xx keep the row for the next flush tick). Delivery replays the
-- stored payload verbatim; the Core ingest is idempotent by eventId, so a
-- redelivered row never regenerates a notification. The table lives in the
-- shared migration chain, so the Core database also carries it as an unused
-- table -- the same accepted shape as the empty content-plane tables in the
-- manager database.

-- name: InsertAlertOutboxDoNothing :execrows
INSERT INTO alert_outbox (id, event_id, payload, created_at)
VALUES (sqlc.arg('id'), sqlc.arg('event_id'), sqlc.arg('payload'), sqlc.arg('created_at'))
ON CONFLICT (event_id) DO NOTHING;

-- name: ListAlertOutbox :many
SELECT id, event_id, payload, created_at
FROM alert_outbox
ORDER BY created_at, id
LIMIT sqlc.arg('limit');

-- name: DeleteAlertOutboxByEventID :execrows
DELETE FROM alert_outbox WHERE event_id = sqlc.arg('event_id');
