-- +goose Up
ALTER TABLE challenge_completions
    ADD COLUMN result_balance BIGINT,
    ADD CONSTRAINT challenge_completions_photo_result_valid CHECK (
        (idempotency_key IS NULL AND result_balance IS NULL)
        OR (idempotency_key IS NOT NULL AND photo_asset_id IS NOT NULL
            AND result_balance IS NOT NULL)
    );

-- +goose Down
ALTER TABLE challenge_completions
    DROP CONSTRAINT challenge_completions_photo_result_valid,
    DROP COLUMN result_balance;
