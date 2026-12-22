-- Fixed notification, subscription, device, and worker persistence queries.

-- name: InsertNotificationDoNothing :execrows
INSERT INTO notifications (
    seq, uid, idempotency_key, kind, incident_key, title, body,
    severity, subject_ref, recipient, channel,
    state, attempts, occurrences, last_alert_at, next_attempt_at,
    lease_expires_at, last_error, read_at, sent_at, created_at, updated_at
)
VALUES (
    NULL, sqlc.arg('uid'), sqlc.arg('idempotency_key'), sqlc.arg('kind'),
    sqlc.arg('incident_key'), sqlc.arg('title'), sqlc.arg('body'),
    sqlc.arg('severity'), sqlc.arg('subject_ref'), sqlc.arg('recipient'), sqlc.arg('channel'),
    'PENDING', 0, 1, sqlc.arg('last_alert_at'), sqlc.arg('next_attempt_at'),
    '', '', '', '', sqlc.arg('created_at'), sqlc.arg('updated_at')
)
ON CONFLICT (idempotency_key) DO NOTHING;

-- name: InsertNotificationFloorSentDoNothing :execrows
-- Management-fact admin floor row (naslo-m4m6): the in-site record IS the
-- delivery fact; never enters the delivery worker (state SENT + sent_at,
-- empty channel = no external transport).
INSERT INTO notifications (
    seq, uid, idempotency_key, kind, incident_key, title, body,
    severity, subject_ref, recipient, channel,
    state, attempts, occurrences, last_alert_at, next_attempt_at,
    lease_expires_at, last_error, read_at, sent_at, created_at, updated_at
)
VALUES (
    NULL, sqlc.arg('uid'), sqlc.arg('idempotency_key'), sqlc.arg('kind'),
    sqlc.arg('incident_key'), sqlc.arg('title'), sqlc.arg('body'),
    sqlc.arg('severity'), sqlc.arg('subject_ref'), sqlc.arg('recipient'), '',
    'SENT', 0, 1, sqlc.arg('last_alert_at'), sqlc.arg('next_attempt_at'),
    '', '', '', sqlc.arg('sent_at'), sqlc.arg('created_at'), sqlc.arg('updated_at')
)
ON CONFLICT (idempotency_key) DO NOTHING;

-- name: GetNotificationUIDByIdempotencyKey :one
SELECT uid FROM notifications WHERE idempotency_key = sqlc.arg('idempotency_key');

-- name: GetLatestMergeAlert :one
SELECT seq, uid, occurrences, last_alert_at FROM notifications
WHERE incident_key = sqlc.arg('incident_key') AND kind = 'ALERT'
  AND recipient = sqlc.arg('recipient') AND channel = sqlc.arg('channel')
  AND state IN ('PENDING','SENDING','SENT','FAILED')
ORDER BY seq DESC LIMIT 1;

-- name: IncrementNotificationOccurrenceCAS :execrows
UPDATE notifications SET occurrences = occurrences + 1, updated_at = sqlc.arg('updated_at')
WHERE seq = sqlc.arg('seq') AND state IN ('PENDING','SENDING','SENT','FAILED');

-- name: SupersedePendingAlertsByRecovery :execrows
UPDATE notifications SET state = 'EXPIRED', last_error = sqlc.arg('last_error'),
    updated_at = sqlc.arg('updated_at')
WHERE incident_key = sqlc.arg('incident_key') AND kind = 'ALERT' AND state = 'PENDING';

-- name: ListPendingAlertsByIncident :many
SELECT uid FROM notifications
WHERE incident_key = sqlc.arg('incident_key') AND kind = 'ALERT' AND state = 'PENDING';

-- name: GetNotificationState :one
SELECT state FROM notifications WHERE uid = sqlc.arg('uid');

-- name: RequeueNotificationCAS :execrows
UPDATE notifications SET state = 'PENDING', next_attempt_at = sqlc.arg('next_attempt_at'),
    created_at = sqlc.arg('created_at'), lease_expires_at = '', last_error = '',
    updated_at = sqlc.arg('updated_at')
WHERE uid = sqlc.arg('uid') AND state IN ('FAILED','EXPIRED');

-- name: InsertNotifyRequeueAudit :execrows
INSERT INTO audit_events (id, at, source, actor_id, action, result, target, details_json, created_at)
VALUES (sqlc.arg('id'), sqlc.arg('at'), 'SERVICE', sqlc.arg('actor_id'),
    'notify.requeue', 'OK', sqlc.arg('target'), sqlc.arg('details_json'), sqlc.arg('created_at'));

-- MarkNotificationReadCAS marks a personal notification read (naslo-smuz):
-- uid AND recipient both match, so rows owned by another principal are
-- invisible to this CAS (0 rows -> NOT_FOUND path, no existence leak).
-- name: MarkNotificationReadCAS :execrows
UPDATE notifications SET read_at = sqlc.arg('read_at'), updated_at = sqlc.arg('updated_at')
WHERE uid = sqlc.arg('uid') AND recipient = sqlc.arg('recipient') AND read_at = '';

-- name: GetNotificationExists :one
SELECT 1 FROM notifications WHERE uid = sqlc.arg('uid');

-- name: GetNotificationReadStateForRecipient :one
SELECT read_at FROM notifications
WHERE uid = sqlc.arg('uid') AND recipient = sqlc.arg('recipient');

-- name: GetNotificationByUID :one
SELECT seq, uid, idempotency_key, kind, incident_key, title, body,
       severity, subject_ref, recipient, channel, state, attempts, occurrences,
       last_alert_at, next_attempt_at, lease_expires_at, last_error, read_at, sent_at,
       created_at, updated_at
FROM notifications WHERE uid = sqlc.arg('uid');

-- name: ListNotifications :many
SELECT seq, uid, idempotency_key, kind, incident_key, title, body,
       severity, subject_ref, recipient, channel, state, attempts, occurrences,
       last_alert_at, next_attempt_at, lease_expires_at, last_error, read_at, sent_at,
       created_at, updated_at
FROM notifications
WHERE (sqlc.arg('has_state') = 0 OR state = sqlc.arg('filter_state'))
  AND (sqlc.arg('has_severity') = 0 OR severity = sqlc.arg('filter_severity'))
  AND (sqlc.arg('has_after_seq') = 0 OR seq < sqlc.arg('cursor_seq'))
  AND recipient = sqlc.arg('recipient')
ORDER BY seq DESC LIMIT sqlc.arg('limit');

-- name: CountUnreadNotifications :one
SELECT count(*) FROM notifications WHERE read_at = '' AND recipient = sqlc.arg('recipient');

-- name: InsertNotifyRule :execrows
INSERT INTO notify_rules (
    uid, name, recipient, channel, severities, kinds, subject_prefix,
    created_at, updated_at
)
VALUES (
    sqlc.arg('uid'), sqlc.arg('name'), sqlc.arg('recipient'), sqlc.arg('channel'),
    sqlc.arg('severities'), sqlc.arg('kinds'), sqlc.arg('subject_prefix'),
    sqlc.arg('created_at'), sqlc.arg('updated_at')
);

-- name: DeleteNotifyRule :execrows
DELETE FROM notify_rules WHERE uid = sqlc.arg('uid');

-- name: ListNotifyRules :many
SELECT uid, name, recipient, channel, severities, kinds, subject_prefix, created_at, updated_at
FROM notify_rules ORDER BY seq;

-- name: GetNotifyRuleByUID :one
SELECT uid, name, recipient, channel, severities, kinds, subject_prefix, created_at, updated_at
FROM notify_rules WHERE uid = sqlc.arg('uid');

-- name: HasNotifyRules :one
SELECT EXISTS (SELECT 1 FROM notify_rules);

-- name: UpsertNotifyPushDevice :one
INSERT INTO push_devices (id, principal, token, label, created_at, updated_at)
VALUES (sqlc.arg('id'), sqlc.arg('principal'), sqlc.arg('token'), sqlc.arg('label'),
    sqlc.arg('created_at'), sqlc.arg('updated_at'))
ON CONFLICT(token) DO UPDATE SET
    principal = excluded.principal, label = excluded.label, updated_at = excluded.updated_at
RETURNING id, created_at, updated_at;

-- name: ListNotifyPushDevices :many
SELECT id, principal, token, label, created_at, updated_at
FROM push_devices WHERE principal = sqlc.arg('principal') ORDER BY created_at, id;

-- name: GetNotifyPushDeviceByToken :one
SELECT id, principal, token, label, created_at, updated_at
FROM push_devices WHERE token = sqlc.arg('token');

-- name: GetNotifyPushDeviceByID :one
SELECT id, principal, token, label, created_at, updated_at
FROM push_devices WHERE id = sqlc.arg('id');

-- name: DeleteNotifyPushDevice :execrows
DELETE FROM push_devices WHERE id = sqlc.arg('id') AND principal = sqlc.arg('principal');

-- name: ReclaimStaleNotifications :execrows
UPDATE notifications SET state = 'PENDING', lease_expires_at = '',
    last_error = sqlc.arg('last_error'), updated_at = sqlc.arg('updated_at')
WHERE state = 'SENDING' AND lease_expires_at <= sqlc.arg('lease_cutoff');

-- name: ListStaleSendingNotifications :many
SELECT uid FROM notifications
WHERE state = 'SENDING' AND lease_expires_at <= sqlc.arg('lease_cutoff');

-- name: RearmBackoffNotifications :execrows
UPDATE notifications SET state = 'PENDING', updated_at = sqlc.arg('updated_at')
WHERE state = 'FAILED' AND next_attempt_at <= sqlc.arg('due_at');

-- name: ListDueFailedNotifications :many
SELECT uid FROM notifications
WHERE state = 'FAILED' AND next_attempt_at <= sqlc.arg('due_at');

-- name: ListDueNotifications :many
SELECT uid FROM notifications
WHERE state = 'PENDING' AND next_attempt_at <= sqlc.arg('due_at')
ORDER BY CASE WHEN kind = 'RECOVERY' THEN 0 ELSE 1 END, next_attempt_at, seq
LIMIT sqlc.arg('limit');

-- name: ClaimNotificationCAS :execrows
UPDATE notifications SET state = 'SENDING', lease_expires_at = sqlc.arg('lease_expires_at'),
    attempts = attempts + 1, updated_at = sqlc.arg('updated_at')
WHERE uid = sqlc.arg('uid') AND state = 'PENDING' AND next_attempt_at <= sqlc.arg('due_at');

-- name: SettleSentNotificationCAS :execrows
UPDATE notifications SET state = 'SENT', sent_at = sqlc.arg('sent_at'),
    lease_expires_at = '', last_error = '', updated_at = sqlc.arg('updated_at')
WHERE uid = sqlc.arg('uid') AND state = 'SENDING';

-- name: FailNotificationBackoffCAS :execrows
UPDATE notifications SET state = 'FAILED', next_attempt_at = sqlc.arg('next_attempt_at'),
    lease_expires_at = '', last_error = sqlc.arg('last_error'), updated_at = sqlc.arg('updated_at')
WHERE uid = sqlc.arg('uid') AND state = 'SENDING';

-- name: ExpirePendingNotificationCAS :execrows
UPDATE notifications SET state = 'EXPIRED', last_error = sqlc.arg('last_error'),
    updated_at = sqlc.arg('updated_at')
WHERE uid = sqlc.arg('uid') AND state = 'PENDING';

-- Permanent provider rejection is terminal while the worker still owns SENDING.
-- Keep this CAS separate from pending expiration so a racing sender is not cut off.
-- name: ExpireSendingNotificationCAS :execrows
UPDATE notifications SET state = 'EXPIRED', lease_expires_at = '',
    last_error = sqlc.arg('last_error'), updated_at = sqlc.arg('updated_at')
WHERE uid = sqlc.arg('uid') AND state = 'SENDING';
