-- name: ListSessions :many
SELECT * FROM sessions
WHERE tenant_id = $1
ORDER BY created_at DESC, id DESC;

-- name: CreateSession :one
INSERT INTO sessions (tenant_id, name, description, public_slug, starts_at, ends_at)
VALUES ($1, $2, $3, $4, $5, $6)
RETURNING *;

-- name: GetSession :one
SELECT * FROM sessions WHERE tenant_id = $1 AND id = $2;

-- name: GetPublicSession :one
SELECT id, public_slug, name, description, state
FROM sessions
WHERE public_slug = $1;

-- name: UpdateSession :one
UPDATE sessions SET
    name = COALESCE(sqlc.narg(name)::text, name),
    description = COALESCE(sqlc.narg(description)::text, description),
    public_slug = COALESCE(sqlc.narg(public_slug)::text, public_slug),
    starts_at = CASE WHEN sqlc.arg(set_starts_at)::boolean THEN sqlc.narg(starts_at)::timestamptz ELSE starts_at END,
    ends_at = CASE WHEN sqlc.arg(set_ends_at)::boolean THEN sqlc.narg(ends_at)::timestamptz ELSE ends_at END,
    updated_at = statement_timestamp()
WHERE tenant_id = sqlc.arg(tenant_id) AND id = sqlc.arg(id)
RETURNING *;

-- name: TransitionSession :one
UPDATE sessions SET
    state = sqlc.arg(next_state)::text,
    opened_at = CASE WHEN sqlc.arg(next_state)::text = 'OPEN' THEN statement_timestamp() ELSE opened_at END,
    closed_at = CASE WHEN sqlc.arg(next_state)::text = 'CLOSED' THEN statement_timestamp() ELSE NULL END,
    updated_at = statement_timestamp()
WHERE tenant_id = sqlc.arg(tenant_id) AND id = sqlc.arg(id)
    AND state = sqlc.arg(expected_state)::text
RETURNING *;
