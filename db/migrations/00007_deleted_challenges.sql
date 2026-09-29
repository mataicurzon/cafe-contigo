-- +goose Up
ALTER TABLE challenges ADD COLUMN deleted_at TIMESTAMPTZ;
ALTER TABLE challenges ADD CONSTRAINT challenges_deleted_inactive CHECK (deleted_at IS NULL OR NOT is_active);

-- +goose Down
ALTER TABLE challenges DROP CONSTRAINT challenges_deleted_inactive;
ALTER TABLE challenges DROP COLUMN deleted_at;
