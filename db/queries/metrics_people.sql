-- name: GetTotalCreditsSpentMetric :one
SELECT COALESCE(SUM(-amount::bigint), 0)::bigint AS total_credits_spent
FROM currency_ledger_entries
WHERE tenant_id = $1 AND session_id = $2 AND reason = 'ORDER_SPEND';

-- name: GetRichestParticipantMetric :one
SELECT p.id, p.display_name, p.joined_at,
    COALESCE(SUM(l.amount), 0)::bigint AS balance
FROM participants p
LEFT JOIN currency_ledger_entries l
    ON l.tenant_id = p.tenant_id AND l.session_id = p.session_id
    AND l.participant_id = p.id
WHERE p.tenant_id = $1 AND p.session_id = $2
GROUP BY p.id, p.display_name, p.joined_at
ORDER BY balance DESC, p.joined_at ASC, p.id ASC
LIMIT 1;

-- name: GetPoorestParticipantMetric :one
SELECT p.id, p.display_name, p.joined_at,
    COALESCE(SUM(l.amount), 0)::bigint AS balance
FROM participants p
LEFT JOIN currency_ledger_entries l
    ON l.tenant_id = p.tenant_id AND l.session_id = p.session_id
    AND l.participant_id = p.id
WHERE p.tenant_id = $1 AND p.session_id = $2
GROUP BY p.id, p.display_name, p.joined_at
ORDER BY balance ASC, p.joined_at ASC, p.id ASC
LIMIT 1;

-- name: GetTopChallengeCompleterMetric :one
SELECT p.id, p.display_name, p.joined_at,
    COUNT(c.id)::bigint AS completion_count
FROM participants p
JOIN challenge_completions c
    ON c.tenant_id = p.tenant_id AND c.session_id = p.session_id
    AND c.participant_id = p.id AND c.status = 'ACCEPTED'
WHERE p.tenant_id = $1 AND p.session_id = $2
GROUP BY p.id, p.display_name, p.joined_at
ORDER BY completion_count DESC, p.joined_at ASC, p.id ASC
LIMIT 1;

-- name: GetEarliestParticipantMetric :one
SELECT id, display_name, joined_at FROM participants
WHERE tenant_id = $1 AND session_id = $2 AND is_active = true
ORDER BY joined_at ASC, id ASC
LIMIT 1;

-- name: GetLatestParticipantMetric :one
SELECT id, display_name, joined_at FROM participants
WHERE tenant_id = $1 AND session_id = $2
ORDER BY joined_at DESC, id ASC
LIMIT 1;
