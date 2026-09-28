-- +goose Up
ALTER TABLE participants ADD COLUMN is_active BOOLEAN NOT NULL DEFAULT TRUE;

-- +goose Down
ALTER TABLE participants DROP COLUMN is_active;
