-- name: ListAdminChallenges :many
SELECT * FROM challenges
WHERE tenant_id = $1 AND session_id = $2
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
    title = $4,
    description = $5,
    reward_amount = $6,
    evidence_type = $7,
    repeat_policy = $8,
    sort_order = $9,
    is_active = $10,
    updated_at = statement_timestamp()
WHERE tenant_id = $1 AND session_id = $2 AND id = $3
RETURNING *;

-- name: DeleteUnusedChallenge :execrows
DELETE FROM challenges AS c
WHERE c.tenant_id = $1 AND c.session_id = $2 AND c.id = $3
    AND NOT EXISTS (
        SELECT 1 FROM challenge_completions WHERE challenge_id = $3
    );

-- name: DeactivateChallenge :one
UPDATE challenges SET is_active = false, updated_at = statement_timestamp()
WHERE tenant_id = $1 AND session_id = $2 AND id = $3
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
WHERE c.tenant_id = $1 AND c.session_id = $2 AND c.is_active
ORDER BY c.sort_order, c.created_at, c.id;

-- name: CountAcceptedChallengesByParticipant :one
SELECT count(*)::bigint FROM challenge_completions
WHERE tenant_id = $1 AND session_id = $2 AND participant_id = $3
    AND status = 'ACCEPTED';

-- name: InsertChallengeCompletion :one
INSERT INTO challenge_completions (
    tenant_id, session_id, challenge_id, participant_id, response
) VALUES ($1, $2, $3, $4, $5)
RETURNING *;

-- name: InsertChallengeReward :one
INSERT INTO currency_ledger_entries (
    tenant_id, session_id, participant_id, amount, reason, challenge_completion_id
) VALUES ($1, $2, $3, $4, 'CHALLENGE_REWARD', $5)
RETURNING *;
