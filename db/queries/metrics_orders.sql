-- name: GetReadyDrinkTimingMetric :one
SELECT COALESCE(SUM(EXTRACT(EPOCH FROM (o.ready_at - o.placed_at)) * oi.quantity), 0)::double precision AS total_drink_seconds,
    COALESCE(SUM(oi.quantity), 0)::bigint AS timed_drink_count
FROM orders o
JOIN order_items oi
    ON oi.tenant_id = o.tenant_id AND oi.session_id = o.session_id
    AND oi.order_id = o.id
WHERE o.tenant_id = $1 AND o.session_id = $2 AND o.status = 'READY'
    AND o.ready_at IS NOT NULL AND o.ready_at >= o.placed_at;

-- name: CountReadyDrinkUnits :one
SELECT COALESCE(SUM(oi.quantity), 0)::bigint AS drinks_made
FROM orders o
JOIN order_items oi
    ON oi.tenant_id = o.tenant_id AND oi.session_id = o.session_id
    AND oi.order_id = o.id
WHERE o.tenant_id = $1 AND o.session_id = $2 AND o.status = 'READY';

-- name: GetBiggestDrinkerMetric :one
SELECT p.id, p.display_name, SUM(oi.quantity)::bigint AS drink_count
FROM participants p
JOIN orders o
    ON o.tenant_id = p.tenant_id AND o.session_id = p.session_id
    AND o.participant_id = p.id AND o.status = 'READY'
JOIN order_items oi
    ON oi.tenant_id = o.tenant_id AND oi.session_id = o.session_id
    AND oi.order_id = o.id
WHERE p.tenant_id = $1 AND p.session_id = $2
GROUP BY p.id, p.display_name, p.joined_at
ORDER BY drink_count DESC, p.joined_at ASC, p.id ASC
LIMIT 1;

-- name: GetMostComplicatedOrderMetric :one
WITH item_scores AS (
    SELECT oi.order_id, COUNT(*)::bigint AS line_count,
        COALESCE(SUM(choices.choice_count), 0)::bigint AS choice_count
    FROM order_items oi
    CROSS JOIN LATERAL (
        SELECT COUNT(*)::bigint AS choice_count
        FROM jsonb_object_keys(oi.customizations)
    ) choices
    WHERE oi.tenant_id = $1 AND oi.session_id = $2
    GROUP BY oi.order_id
)
SELECT o.id, p.id AS participant_id, p.display_name AS participant_display_name,
    (item_scores.line_count + item_scores.choice_count +
        CASE WHEN btrim(o.note) <> '' THEN 1 ELSE 0 END)::bigint AS score,
    item_scores.choice_count,
    (btrim(o.note) <> '') AS has_note
FROM orders o
JOIN participants p
    ON p.tenant_id = o.tenant_id AND p.session_id = o.session_id
    AND p.id = o.participant_id
JOIN item_scores ON item_scores.order_id = o.id
WHERE o.tenant_id = $1 AND o.session_id = $2 AND o.status = 'READY'
ORDER BY score DESC, o.placed_at ASC, o.id ASC
LIMIT 1;

-- name: ListComplicatedOrderSummaryItems :many
SELECT menu_item_name, quantity FROM order_items
WHERE tenant_id = $1 AND session_id = $2 AND order_id = $3
ORDER BY created_at ASC, id ASC;
