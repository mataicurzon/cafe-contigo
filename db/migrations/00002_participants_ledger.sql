-- +goose Up
-- Composite keys keep redundant tenant_id and session_id columns consistent.
ALTER TABLE sessions ADD CONSTRAINT sessions_id_tenant_id_key UNIQUE (id, tenant_id);

CREATE TABLE participants (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id UUID NOT NULL,
    session_id UUID NOT NULL,
    display_name TEXT NOT NULL,
    normalized_display_name TEXT NOT NULL,
    browser_token_hash TEXT,
    joined_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    last_seen_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    CONSTRAINT participants_session_owner_fkey FOREIGN KEY (session_id, tenant_id)
        REFERENCES sessions (id, tenant_id) ON DELETE CASCADE,
    CONSTRAINT participants_session_id_normalized_display_name_key
        UNIQUE (session_id, normalized_display_name),
    CONSTRAINT participants_id_tenant_id_session_id_key UNIQUE (id, tenant_id, session_id),
    CONSTRAINT participants_display_name_not_blank CHECK (btrim(display_name) <> ''),
    CONSTRAINT participants_normalized_display_name_not_blank CHECK (btrim(normalized_display_name) <> ''),
    CONSTRAINT participants_browser_token_hash_not_blank
        CHECK (browser_token_hash IS NULL OR btrim(browser_token_hash) <> '')
);

CREATE UNIQUE INDEX participants_session_token_hash_key
    ON participants (session_id, browser_token_hash)
    WHERE browser_token_hash IS NOT NULL;

CREATE TABLE currency_ledger_entries (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id UUID NOT NULL,
    session_id UUID NOT NULL,
    participant_id UUID NOT NULL,
    amount INTEGER NOT NULL,
    reason TEXT NOT NULL,
    challenge_completion_id UUID,
    order_id UUID,
    admin_note TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    CONSTRAINT currency_ledger_entries_participant_owner_fkey
        FOREIGN KEY (participant_id, tenant_id, session_id)
        REFERENCES participants (id, tenant_id, session_id) ON DELETE CASCADE,
    CONSTRAINT currency_ledger_entries_amount_nonzero CHECK (amount <> 0),
    CONSTRAINT currency_ledger_entries_reason_valid
        CHECK (reason IN ('CHALLENGE_REWARD', 'ORDER_SPEND', 'ADMIN_ADJUSTMENT', 'ORDER_REFUND'))
);

CREATE INDEX currency_ledger_entries_balance_idx
    ON currency_ledger_entries (tenant_id, session_id, participant_id);

-- Source UUIDs remain nullable until their tables arrive in later milestones.

-- +goose Down
DROP TABLE currency_ledger_entries;
DROP TABLE participants;
ALTER TABLE sessions DROP CONSTRAINT sessions_id_tenant_id_key;
