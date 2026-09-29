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
WHERE tenant_id = $1 AND session_id = $2 AND browser_token_hash = $3 AND is_active;

-- name: GetParticipantByID :one
SELECT * FROM participants
WHERE tenant_id = $1 AND session_id = $2 AND id = $3;

-- name: RenameParticipant :one
UPDATE participants SET
    display_name = $4,
    normalized_display_name = $5,
    updated_at = statement_timestamp()
WHERE tenant_id = $1 AND session_id = $2 AND id = $3
RETURNING *;

-- name: SetParticipantActive :one
UPDATE participants SET
    is_active = $4,
    browser_token_hash = NULL,
    updated_at = statement_timestamp()
WHERE tenant_id = $1 AND session_id = $2 AND id = $3 AND is_active <> $4
RETURNING *;

-- name: RotateParticipantToken :one
UPDATE participants SET
    browser_token_hash = $4,
    last_seen_at = statement_timestamp(),
    updated_at = statement_timestamp()
WHERE tenant_id = $1 AND session_id = $2 AND id = $3
    AND normalized_display_name = $5 AND is_active
RETURNING *;

-- name: GetParticipantBalance :one
SELECT COALESCE(SUM(amount), 0)::bigint AS balance
FROM currency_ledger_entries
WHERE tenant_id = $1 AND session_id = $2 AND participant_id = $3;

-- name: ListParticipantLedgerEntries :many
SELECT id, amount, reason, admin_note, created_at
FROM currency_ledger_entries
WHERE tenant_id = $1 AND session_id = $2 AND participant_id = $3
ORDER BY created_at DESC, id DESC;

-- name: InsertAdminLedgerAdjustment :one
INSERT INTO currency_ledger_entries (
    tenant_id, session_id, participant_id, amount, reason, admin_note
) VALUES ($1, $2, $3, $4, 'ADMIN_ADJUSTMENT', $5)
RETURNING id, amount, reason, admin_note, created_at;

-- name: ListAdminParticipants :many
SELECT p.id, p.display_name, p.is_active, p.joined_at, p.last_seen_at,
    COALESCE(ledger.balance, 0)::bigint AS balance,
    COALESCE(completions.challenge_completion_count, 0)::bigint AS challenge_completion_count,
    COALESCE(placed_orders.order_count, 0)::bigint AS order_count
FROM participants p
LEFT JOIN LATERAL (
    SELECT SUM(amount) AS balance FROM currency_ledger_entries
    WHERE tenant_id = p.tenant_id AND session_id = p.session_id AND participant_id = p.id
) ledger ON true
LEFT JOIN LATERAL (
    SELECT count(*) AS challenge_completion_count FROM challenge_completions
    WHERE tenant_id = p.tenant_id AND session_id = p.session_id
        AND participant_id = p.id AND status = 'ACCEPTED'
) completions ON true
LEFT JOIN LATERAL (
    SELECT count(*) AS order_count FROM orders
    WHERE tenant_id = p.tenant_id AND session_id = p.session_id
        AND participant_id = p.id
) placed_orders ON true
WHERE p.tenant_id = $1 AND p.session_id = $2
ORDER BY p.joined_at, p.id;
