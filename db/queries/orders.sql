-- name: NextOrderQueuePosition :one
SELECT COALESCE(MAX(queue_position), 0)::integer + 1 AS queue_position
FROM orders WHERE tenant_id = $1 AND session_id = $2;

-- name: InsertOrder :one
INSERT INTO orders (tenant_id, session_id, participant_id, total_amount, queue_position, note)
VALUES ($1, $2, $3, $4, $5, $6)
RETURNING *;

-- name: InsertOrderItem :one
INSERT INTO order_items (
    tenant_id, session_id, order_id, menu_item_id, quantity,
    customizations, menu_item_name, unit_price_amount
) VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
RETURNING *;

-- name: InsertOrderSpend :one
INSERT INTO currency_ledger_entries (
    tenant_id, session_id, participant_id, amount, reason, order_id
)
SELECT o.tenant_id, o.session_id, o.participant_id, -o.total_amount, 'ORDER_SPEND', o.id
FROM orders o
WHERE o.tenant_id = $1 AND o.session_id = $2 AND o.participant_id = $3
    AND o.id = $4 AND o.total_amount > 0
RETURNING *;

-- name: ListParticipantOrders :many
SELECT * FROM orders
WHERE tenant_id = $1 AND session_id = $2 AND participant_id = $3
    AND (NOT sqlc.arg(active)::boolean OR status IN ('PLACED', 'IN_PROGRESS', 'READY'))
ORDER BY placed_at DESC, id DESC;

-- name: ListOrderItems :many
SELECT * FROM order_items
WHERE tenant_id = $1 AND session_id = $2 AND order_id = $3
ORDER BY created_at, id;

-- name: CountActiveParticipantOrders :one
SELECT count(*)::bigint AS active_order_count FROM orders
WHERE tenant_id = $1 AND session_id = $2 AND participant_id = $3
    AND status IN ('PLACED', 'IN_PROGRESS', 'READY');

-- name: ListActiveSessionOrders :many
SELECT o.*, p.display_name AS participant_display_name
FROM orders o
JOIN participants p ON p.id = o.participant_id AND p.tenant_id = o.tenant_id AND p.session_id = o.session_id
WHERE o.tenant_id = $1 AND o.session_id = $2
    AND o.status IN ('PLACED', 'IN_PROGRESS', 'READY')
ORDER BY o.queue_position;
