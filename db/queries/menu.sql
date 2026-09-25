-- name: ListAdminMenuItems :many
SELECT * FROM menu_items
WHERE tenant_id = $1 AND session_id = $2
ORDER BY sort_order, created_at, id;

-- name: ListAvailableMenuItems :many
SELECT * FROM menu_items
WHERE tenant_id = $1 AND session_id = $2 AND is_available
ORDER BY sort_order, created_at, id;

-- name: GetMenuItem :one
SELECT * FROM menu_items
WHERE tenant_id = $1 AND session_id = $2 AND id = $3;

-- name: CreateMenuItem :one
INSERT INTO menu_items (
    tenant_id, session_id, name, description, price_amount,
    category, sort_order, is_available, option_schema
) SELECT $1, $2, $3, $4, $5, $6, $7, $8, $9 FROM sessions
WHERE tenant_id = $1 AND id = $2
RETURNING *;

-- name: UpdateMenuItem :one
UPDATE menu_items SET
    name = COALESCE(sqlc.narg(name)::text, name),
    description = COALESCE(sqlc.narg(description)::text, description),
    price_amount = COALESCE(sqlc.narg(price_amount)::integer, price_amount),
    category = COALESCE(sqlc.narg(category)::text, category),
    sort_order = COALESCE(sqlc.narg(sort_order)::integer, sort_order),
    is_available = COALESCE(sqlc.narg(is_available)::boolean, is_available),
    option_schema = COALESCE(sqlc.narg(option_schema)::jsonb, option_schema),
    updated_at = statement_timestamp()
WHERE tenant_id = sqlc.arg(tenant_id) AND session_id = sqlc.arg(session_id) AND id = sqlc.arg(id)
RETURNING *;

-- name: DeleteUnusedMenuItem :execrows
DELETE FROM menu_items AS m
WHERE m.tenant_id = $1 AND m.session_id = $2 AND m.id = $3
    AND NOT EXISTS (SELECT 1 FROM order_items WHERE menu_item_id = $3);

-- name: DeactivateMenuItem :one
UPDATE menu_items SET is_available = false, updated_at = statement_timestamp()
WHERE tenant_id = $1 AND session_id = $2 AND id = $3
RETURNING *;

-- name: LockAvailableMenuItemForOrder :one
SELECT m.* FROM menu_items m
JOIN sessions s ON s.id = m.session_id AND s.tenant_id = m.tenant_id
WHERE m.tenant_id = $1 AND m.session_id = $2 AND m.id = $3
    AND m.is_available AND s.state = 'OPEN'
FOR SHARE OF m, s;
