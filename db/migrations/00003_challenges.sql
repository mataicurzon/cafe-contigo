-- +goose Up
CREATE TABLE challenges (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id UUID NOT NULL,
    session_id UUID NOT NULL,
    title TEXT NOT NULL,
    description TEXT NOT NULL DEFAULT '',
    reward_amount INTEGER NOT NULL,
    evidence_type TEXT NOT NULL,
    repeat_policy TEXT NOT NULL,
    sort_order INTEGER NOT NULL DEFAULT 0,
    is_active BOOLEAN NOT NULL DEFAULT true,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    CONSTRAINT challenges_session_owner_fkey FOREIGN KEY (session_id, tenant_id)
        REFERENCES sessions (id, tenant_id) ON DELETE CASCADE,
    CONSTRAINT challenges_id_owner_key UNIQUE (id, tenant_id, session_id),
    CONSTRAINT challenges_title_not_blank CHECK (btrim(title) <> ''),
    CONSTRAINT challenges_reward_nonnegative CHECK (reward_amount >= 0),
    CONSTRAINT challenges_evidence_type_valid
        CHECK (evidence_type IN ('NONE', 'TEXT', 'PHOTO', 'TEXT_AND_PHOTO')),
    CONSTRAINT challenges_repeat_policy_valid
        CHECK (repeat_policy IN ('ONCE_PER_PARTICIPANT', 'REPEATABLE'))
);

CREATE INDEX challenges_session_order_idx
    ON challenges (tenant_id, session_id, is_active, sort_order, id);

CREATE TABLE challenge_completions (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id UUID NOT NULL,
    session_id UUID NOT NULL,
    challenge_id UUID NOT NULL,
    participant_id UUID NOT NULL,
    response JSONB NOT NULL DEFAULT '{}'::jsonb,
    status TEXT NOT NULL DEFAULT 'ACCEPTED',
    completed_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    CONSTRAINT challenge_completions_challenge_owner_fkey
        FOREIGN KEY (challenge_id, tenant_id, session_id)
        REFERENCES challenges (id, tenant_id, session_id),
    CONSTRAINT challenge_completions_participant_owner_fkey
        FOREIGN KEY (participant_id, tenant_id, session_id)
        REFERENCES participants (id, tenant_id, session_id) ON DELETE CASCADE,
    CONSTRAINT challenge_completions_id_owner_key
        UNIQUE (id, tenant_id, session_id, participant_id),
    CONSTRAINT challenge_completions_response_object
        CHECK (jsonb_typeof(response) = 'object'),
    CONSTRAINT challenge_completions_status_valid
        CHECK (status IN ('ACCEPTED', 'REVOKED'))
);

CREATE INDEX challenge_completions_participant_idx
    ON challenge_completions (tenant_id, session_id, participant_id, status);
CREATE INDEX challenge_completions_repeat_idx
    ON challenge_completions (challenge_id, participant_id, status);

ALTER TABLE currency_ledger_entries
    ADD CONSTRAINT currency_ledger_entries_completion_owner_fkey
    FOREIGN KEY (challenge_completion_id, tenant_id, session_id, participant_id)
    REFERENCES challenge_completions (id, tenant_id, session_id, participant_id);

ALTER TABLE currency_ledger_entries
    ADD CONSTRAINT currency_ledger_entries_reward_source_valid
    CHECK (
        (reason = 'CHALLENGE_REWARD' AND challenge_completion_id IS NOT NULL AND amount > 0)
        OR (reason <> 'CHALLENGE_REWARD' AND challenge_completion_id IS NULL)
    );

CREATE UNIQUE INDEX currency_ledger_entries_completion_unique_idx
    ON currency_ledger_entries (challenge_completion_id)
    WHERE challenge_completion_id IS NOT NULL;

-- +goose Down
DROP INDEX currency_ledger_entries_completion_unique_idx;
ALTER TABLE currency_ledger_entries
    DROP CONSTRAINT currency_ledger_entries_reward_source_valid,
    DROP CONSTRAINT currency_ledger_entries_completion_owner_fkey;
DROP TABLE challenge_completions;
DROP TABLE challenges;
