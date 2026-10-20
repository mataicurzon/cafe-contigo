-- name: ListAdminChallenges :many
SELECT * FROM challenges
WHERE tenant_id = $1 AND session_id = $2 AND deleted_at IS NULL
ORDER BY sort_order, created_at, id;

-- name: CreateChallenge :one
INSERT INTO challenges (
    tenant_id, session_id, title, description, reward_amount,
    evidence_type, repeat_policy, sort_order, is_active
)
SELECT $1, $2, $3, $4, $5, $6, $7, $8, $9 FROM sessions
WHERE tenant_id = $1 AND id = $2
RETURNING *;

-- name: GetChallenge :one
SELECT * FROM challenges
WHERE tenant_id = $1 AND session_id = $2 AND id = $3;

-- name: UpdateChallenge :one
UPDATE challenges SET
    title = COALESCE(sqlc.narg(title)::text, title),
    description = COALESCE(sqlc.narg(description)::text, description),
    reward_amount = COALESCE(sqlc.narg(reward_amount)::integer, reward_amount),
    evidence_type = COALESCE(sqlc.narg(evidence_type)::text, evidence_type),
    repeat_policy = COALESCE(sqlc.narg(repeat_policy)::text, repeat_policy),
    sort_order = COALESCE(sqlc.narg(sort_order)::integer, sort_order),
    is_active = COALESCE(sqlc.narg(is_active)::boolean, is_active),
    updated_at = statement_timestamp()
WHERE tenant_id = sqlc.arg(tenant_id) AND session_id = sqlc.arg(session_id) AND id = sqlc.arg(id)
    AND deleted_at IS NULL
RETURNING *;

-- name: DeleteUnusedChallenge :execrows
DELETE FROM challenges AS c
WHERE c.tenant_id = $1 AND c.session_id = $2 AND c.id = $3
    AND c.deleted_at IS NULL
    AND NOT EXISTS (
        SELECT 1 FROM challenge_completions WHERE challenge_id = $3
    );

-- name: MarkChallengeDeleted :one
UPDATE challenges SET is_active = false, deleted_at = statement_timestamp(), updated_at = statement_timestamp()
WHERE tenant_id = $1 AND session_id = $2 AND id = $3 AND deleted_at IS NULL
RETURNING *;

-- name: ListParticipantChallenges :many
SELECT c.id, c.title, c.description, c.reward_amount, c.evidence_type,
    c.repeat_policy, c.sort_order, c.is_active,
    EXISTS (
        SELECT 1 FROM challenge_completions cc
        WHERE cc.challenge_id = c.id AND cc.participant_id = $3
            AND cc.status = 'ACCEPTED'
    ) AS completed
FROM challenges c
WHERE c.tenant_id = $1 AND c.session_id = $2 AND c.is_active AND c.deleted_at IS NULL
ORDER BY c.sort_order, c.created_at, c.id;

-- name: CountAcceptedChallengesByParticipant :one
SELECT count(*)::bigint FROM challenge_completions
WHERE tenant_id = $1 AND session_id = $2 AND participant_id = $3
    AND status = 'ACCEPTED';

-- name: ListParticipantCompletionHistory :many
SELECT cc.id, cc.challenge_id, c.title AS challenge_title, cc.completed_at,
    COALESCE(l.amount, 0)::integer AS earned_amount, cc.photo_asset_id
FROM challenge_completions cc
JOIN challenges c ON c.id = cc.challenge_id AND c.tenant_id = cc.tenant_id AND c.session_id = cc.session_id
LEFT JOIN currency_ledger_entries l ON l.challenge_completion_id = cc.id AND l.reason = 'CHALLENGE_REWARD'
WHERE cc.tenant_id = $1 AND cc.session_id = $2 AND cc.participant_id = $3 AND cc.status = 'ACCEPTED'
ORDER BY cc.completed_at DESC, cc.id DESC;

-- name: ListAdminParticipantChallengeResponses :many
SELECT c.id AS challenge_id, c.title AS challenge_title, c.evidence_type,
    count(*)::bigint AS completion_count,
    COALESCE(jsonb_agg(jsonb_build_object(
        'id', cc.id,
        'completedAt', cc.completed_at,
        'response', cc.response,
        'photoAssetID', CASE WHEN a.deleted_at IS NULL THEN a.id ELSE NULL END,
        'photoHidden', a.hidden_at IS NOT NULL,
        'photoUnavailable', cc.photo_asset_id IS NOT NULL AND (a.id IS NULL OR a.deleted_at IS NOT NULL)
    ) ORDER BY cc.completed_at DESC, cc.id DESC) FILTER (
        WHERE c.evidence_type <> 'NONE' OR cc.response <> '{}'::jsonb OR cc.photo_asset_id IS NOT NULL
    ), '[]'::jsonb)::jsonb AS responses
FROM challenge_completions cc
JOIN challenges c ON c.id = cc.challenge_id AND c.tenant_id = cc.tenant_id AND c.session_id = cc.session_id
LEFT JOIN assets a ON a.id = cc.photo_asset_id AND a.tenant_id = cc.tenant_id
    AND a.session_id = cc.session_id AND a.participant_id = cc.participant_id
WHERE cc.tenant_id = $1 AND cc.session_id = $2 AND cc.participant_id = $3 AND cc.status = 'ACCEPTED'
GROUP BY c.id
ORDER BY c.sort_order, c.created_at, c.id;

-- name: InsertChallengeCompletion :one
INSERT INTO challenge_completions (
    tenant_id, session_id, challenge_id, participant_id, response
) VALUES ($1, $2, $3, $4, $5)
RETURNING *;

-- name: InsertPhotoChallengeCompletion :one
INSERT INTO challenge_completions (
    tenant_id, session_id, challenge_id, participant_id, response,
    photo_asset_id, idempotency_key, request_digest, result_balance
) VALUES (
    sqlc.arg(tenant_id), sqlc.arg(session_id), sqlc.arg(challenge_id),
    sqlc.arg(participant_id), sqlc.arg(response), sqlc.arg(photo_asset_id),
    sqlc.arg(idempotency_key), sqlc.arg(request_digest), sqlc.arg(result_balance)
)
RETURNING *;

-- name: GetPhotoCompletionByKey :one
SELECT cc.id, cc.completed_at, cc.photo_asset_id, cc.request_digest,
    cc.result_balance, l.id AS ledger_id, COALESCE(l.amount, 0)::integer AS reward_amount
FROM challenge_completions AS cc
LEFT JOIN currency_ledger_entries AS l
    ON l.challenge_completion_id = cc.id AND l.reason = 'CHALLENGE_REWARD'
WHERE cc.tenant_id = sqlc.arg(tenant_id) AND cc.session_id = sqlc.arg(session_id)
    AND cc.participant_id = sqlc.arg(participant_id)
    AND cc.idempotency_key = sqlc.arg(idempotency_key);

-- name: LockChallengeForCompletion :one
SELECT c.id, c.tenant_id, c.session_id, c.reward_amount, c.evidence_type,
    c.repeat_policy, c.is_active, s.state AS session_state
FROM challenges c
JOIN sessions s ON s.id = c.session_id AND s.tenant_id = c.tenant_id
WHERE c.tenant_id = $1 AND c.session_id = $2 AND c.id = $3
FOR UPDATE OF c, s;

-- name: HasAcceptedChallengeCompletion :one
SELECT EXISTS (
    SELECT 1 FROM challenge_completions
    WHERE challenge_id = $1 AND participant_id = $2 AND status = 'ACCEPTED'
);

-- name: InsertChallengeReward :one
INSERT INTO currency_ledger_entries (
    tenant_id, session_id, participant_id, amount, reason, challenge_completion_id
) VALUES ($1, $2, $3, $4, 'CHALLENGE_REWARD', $5)
RETURNING *;
