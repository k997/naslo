-- SMB account generation gate persistence.

-- name: GetSMBAccountGate :one
SELECT state, generation
FROM smb_account_gates
WHERE uid = sqlc.arg('uid');

-- name: GetSMBAccountGateGeneration :one
SELECT generation
FROM smb_account_gates
WHERE uid = sqlc.arg('uid');

-- name: InsertSMBAccountGate :execrows
INSERT INTO smb_account_gates (uid, state, generation, updated_at)
VALUES (sqlc.arg('uid'), sqlc.arg('state'), sqlc.arg('generation'), sqlc.arg('updated_at'));

-- name: UpdateSMBAccountGateCAS :execrows
UPDATE smb_account_gates
SET state = sqlc.arg('state'), generation = sqlc.arg('generation'),
    updated_at = sqlc.arg('updated_at'), operation = '', outcome = 'SUCCEEDED', detail = ''
WHERE uid = sqlc.arg('uid') AND generation = sqlc.arg('expected_generation');

-- name: GetSMBAccountGateEffect :one
SELECT state, generation, operation, outcome, detail, previous_state, previous_present
FROM smb_account_gates
WHERE uid = sqlc.arg('uid');

-- name: InsertSMBAccountGateIntent :execrows
INSERT INTO smb_account_gates
    (uid, state, generation, updated_at, operation, outcome, detail, previous_state, previous_present)
VALUES
    (sqlc.arg('uid'), 'uncertain', sqlc.arg('generation'), sqlc.arg('updated_at'),
     sqlc.arg('operation'), 'UNCERTAIN', '', sqlc.arg('previous_state'), sqlc.arg('previous_present'));

-- name: UpdateSMBAccountGateIntentCAS :execrows
UPDATE smb_account_gates
SET state = 'uncertain', generation = sqlc.arg('generation'),
    updated_at = sqlc.arg('updated_at'), operation = sqlc.arg('operation'),
    outcome = 'UNCERTAIN', detail = '',
    previous_state = sqlc.arg('previous_state'), previous_present = sqlc.arg('previous_present')
WHERE uid = sqlc.arg('uid') AND generation = sqlc.arg('expected_generation');

-- name: SettleSMBAccountGateIntentCAS :execrows
UPDATE smb_account_gates
SET state = sqlc.arg('state'), updated_at = sqlc.arg('updated_at'),
    operation = sqlc.arg('operation'), outcome = sqlc.arg('outcome'), detail = sqlc.arg('detail')
WHERE uid = sqlc.arg('uid') AND generation = sqlc.arg('generation')
  AND operation = sqlc.arg('operation') AND outcome = 'UNCERTAIN';
