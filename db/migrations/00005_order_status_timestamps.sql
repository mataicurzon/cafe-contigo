-- +goose Up
ALTER TABLE orders
    ADD COLUMN in_progress_at TIMESTAMPTZ,
    ADD COLUMN ready_at TIMESTAMPTZ,
    ADD COLUMN cancelled_at TIMESTAMPTZ;

-- Earlier schemas allowed SERVED, but READY is now the final completed state.
UPDATE orders SET status = 'READY' WHERE status = 'SERVED';
ALTER TABLE orders DROP CONSTRAINT orders_status_valid;
ALTER TABLE orders ADD CONSTRAINT orders_status_valid
    CHECK (status IN ('PLACED', 'IN_PROGRESS', 'READY', 'CANCELLED'));

DROP INDEX orders_session_active_queue_idx;
CREATE INDEX orders_session_active_queue_idx
    ON orders (tenant_id, session_id, queue_position)
    WHERE status IN ('PLACED', 'IN_PROGRESS');

-- +goose Down
ALTER TABLE orders DROP CONSTRAINT orders_status_valid;
ALTER TABLE orders ADD CONSTRAINT orders_status_valid
    CHECK (status IN ('PLACED', 'IN_PROGRESS', 'READY', 'SERVED', 'CANCELLED'));

DROP INDEX orders_session_active_queue_idx;
CREATE INDEX orders_session_active_queue_idx
    ON orders (tenant_id, session_id, queue_position)
    WHERE status IN ('PLACED', 'IN_PROGRESS', 'READY');

ALTER TABLE orders
    DROP COLUMN cancelled_at,
    DROP COLUMN ready_at,
    DROP COLUMN in_progress_at;
