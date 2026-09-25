-- name: GetParticipantJoinSession :one
SELECT id, tenant_id, name, state FROM sessions WHERE public_slug = $1;

-- name: GetParticipantSessionByID :one
SELECT id, tenant_id, name, state FROM sessions WHERE id = $1;

-- name: CreateParticipant :one
INSERT INTO participants (
    tenant_id, session_id, display_name, normalized_display_name, browser_token_hash
) SELECT $1, $2, $3, $4, $5 FROM sessions
WHERE tenant_id = $1 AND id = $2 AND state = 'OPEN'
FOR SHARE
RETURNING *;

-- name: GetParticipantByName :one
SELECT * FROM participants
WHERE tenant_id = $1 AND session_id = $2 AND normalized_display_name = $3;

-- name: GetParticipantByTokenHash :one
SELECT * FROM participants
WHERE tenant_id = $1 AND session_id = $2 AND browser_token_hash = $3;

-- name: RotateParticipantToken :one
UPDATE participants SET
    browser_token_hash = $4,
    last_seen_at = statement_timestamp(),
    updated_at = statement_timestamp()
WHERE tenant_id = $1 AND session_id = $2 AND id = $3
RETURNING *;

-- name: GetParticipantBalance :one
SELECT COALESCE(SUM(amount), 0)::bigint AS balance
FROM currency_ledger_entries
WHERE tenant_id = $1 AND session_id = $2 AND participant_id = $3;
