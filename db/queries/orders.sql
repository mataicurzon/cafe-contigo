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
    AND (NOT sqlc.arg(active)::boolean OR status IN ('PLACED', 'IN_PROGRESS'))
ORDER BY placed_at DESC, id DESC;

-- name: GetOrder :one
SELECT * FROM orders
WHERE tenant_id = $1 AND session_id = $2 AND id = $3;

-- name: TransitionOrderStatus :one
UPDATE orders SET
    status = sqlc.arg(next_status)::text,
    in_progress_at = CASE WHEN sqlc.arg(next_status)::text = 'IN_PROGRESS' THEN statement_timestamp() ELSE in_progress_at END,
    ready_at = CASE WHEN sqlc.arg(next_status)::text = 'READY' THEN statement_timestamp() ELSE ready_at END,
    cancelled_at = CASE WHEN sqlc.arg(next_status)::text = 'CANCELLED' THEN statement_timestamp() ELSE cancelled_at END,
    updated_at = statement_timestamp()
WHERE tenant_id = sqlc.arg(tenant_id) AND session_id = sqlc.arg(session_id) AND id = sqlc.arg(id)
    AND status = sqlc.arg(expected_status)::text
    AND (
        (status = 'PLACED' AND sqlc.arg(next_status)::text IN ('IN_PROGRESS', 'CANCELLED'))
        OR (status = 'IN_PROGRESS' AND sqlc.arg(next_status)::text IN ('READY', 'CANCELLED'))
    )
RETURNING *;

-- name: ListOrderItems :many
SELECT * FROM order_items
WHERE tenant_id = $1 AND session_id = $2 AND order_id = $3
ORDER BY created_at, id;

-- name: ListOrderItemsForOrders :many
SELECT * FROM order_items
WHERE tenant_id = sqlc.arg(tenant_id) AND session_id = sqlc.arg(session_id)
    AND order_id = ANY(sqlc.arg(order_ids)::uuid[])
ORDER BY order_id, created_at, id;

-- name: CountActiveParticipantOrders :one
SELECT count(*)::bigint AS active_order_count FROM orders
WHERE tenant_id = $1 AND session_id = $2 AND participant_id = $3
    AND status IN ('PLACED', 'IN_PROGRESS');

-- name: ListSessionOrders :many
SELECT o.*, p.display_name AS participant_display_name
FROM orders o
JOIN participants p ON p.id = o.participant_id AND p.tenant_id = o.tenant_id AND p.session_id = o.session_id
WHERE o.tenant_id = $1 AND o.session_id = $2
    AND (
        (sqlc.arg(status)::text = 'active' AND o.status IN ('PLACED', 'IN_PROGRESS'))
        OR o.status = sqlc.arg(status)::text
    )
ORDER BY o.queue_position;
