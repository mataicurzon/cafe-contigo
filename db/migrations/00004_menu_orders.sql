-- +goose Up
CREATE TABLE menu_items (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id UUID NOT NULL,
    session_id UUID NOT NULL,
    name TEXT NOT NULL,
    description TEXT NOT NULL DEFAULT '',
    price_amount INTEGER NOT NULL,
    category TEXT NOT NULL DEFAULT 'drinks',
    sort_order INTEGER NOT NULL DEFAULT 0,
    is_available BOOLEAN NOT NULL DEFAULT true,
    option_schema JSONB NOT NULL DEFAULT '{}'::jsonb,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    CONSTRAINT menu_items_session_owner_fkey FOREIGN KEY (session_id, tenant_id)
        REFERENCES sessions (id, tenant_id) ON DELETE CASCADE,
    CONSTRAINT menu_items_id_owner_key UNIQUE (id, tenant_id, session_id),
    CONSTRAINT menu_items_name_not_blank CHECK (btrim(name) <> ''),
    CONSTRAINT menu_items_category_not_blank CHECK (btrim(category) <> ''),
    CONSTRAINT menu_items_price_nonnegative CHECK (price_amount >= 0),
    CONSTRAINT menu_items_option_schema_object CHECK (jsonb_typeof(option_schema) = 'object')
);

CREATE INDEX menu_items_session_order_idx
    ON menu_items (tenant_id, session_id, sort_order, created_at, id);
CREATE INDEX menu_items_available_order_idx
    ON menu_items (tenant_id, session_id, sort_order, created_at, id)
    WHERE is_available;

CREATE TABLE orders (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id UUID NOT NULL,
    session_id UUID NOT NULL,
    participant_id UUID NOT NULL,
    status TEXT NOT NULL DEFAULT 'PLACED',
    total_amount INTEGER NOT NULL,
    queue_position INTEGER NOT NULL,
    note TEXT NOT NULL DEFAULT '',
    placed_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    CONSTRAINT orders_participant_owner_fkey
        FOREIGN KEY (participant_id, tenant_id, session_id)
        REFERENCES participants (id, tenant_id, session_id) ON DELETE CASCADE,
    CONSTRAINT orders_id_session_owner_key UNIQUE (id, tenant_id, session_id),
    CONSTRAINT orders_id_owner_key UNIQUE (id, tenant_id, session_id, participant_id),
    CONSTRAINT orders_session_queue_position_key UNIQUE (session_id, queue_position),
    CONSTRAINT orders_total_nonnegative CHECK (total_amount >= 0),
    CONSTRAINT orders_queue_position_positive CHECK (queue_position > 0),
    CONSTRAINT orders_status_valid
        CHECK (status IN ('PLACED', 'IN_PROGRESS', 'READY', 'SERVED', 'CANCELLED'))
);

CREATE INDEX orders_participant_history_idx
    ON orders (tenant_id, session_id, participant_id, placed_at DESC, id);
CREATE INDEX orders_session_active_queue_idx
    ON orders (tenant_id, session_id, queue_position)
    WHERE status IN ('PLACED', 'IN_PROGRESS', 'READY');

CREATE TABLE order_items (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id UUID NOT NULL,
    session_id UUID NOT NULL,
    order_id UUID NOT NULL,
    menu_item_id UUID NOT NULL,
    quantity INTEGER NOT NULL,
    customizations JSONB NOT NULL DEFAULT '{}'::jsonb,
    menu_item_name TEXT NOT NULL,
    unit_price_amount INTEGER NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    CONSTRAINT order_items_order_owner_fkey
        FOREIGN KEY (order_id, tenant_id, session_id)
        REFERENCES orders (id, tenant_id, session_id) ON DELETE CASCADE,
    CONSTRAINT order_items_menu_item_owner_fkey
        FOREIGN KEY (menu_item_id, tenant_id, session_id)
        -- A session delete cascades orders and their items alongside menu items.
        -- Defer this check until those cascades finish; direct used-item deletion still fails.
        REFERENCES menu_items (id, tenant_id, session_id) DEFERRABLE INITIALLY DEFERRED,
    CONSTRAINT order_items_quantity_positive CHECK (quantity > 0),
    CONSTRAINT order_items_customizations_object CHECK (jsonb_typeof(customizations) = 'object'),
    CONSTRAINT order_items_name_not_blank CHECK (btrim(menu_item_name) <> ''),
    CONSTRAINT order_items_unit_price_nonnegative CHECK (unit_price_amount >= 0)
);

CREATE INDEX order_items_order_idx ON order_items (tenant_id, session_id, order_id, created_at, id);

ALTER TABLE currency_ledger_entries
    ADD CONSTRAINT currency_ledger_entries_order_owner_fkey
    FOREIGN KEY (order_id, tenant_id, session_id, participant_id)
    REFERENCES orders (id, tenant_id, session_id, participant_id);
ALTER TABLE currency_ledger_entries
    ADD CONSTRAINT currency_ledger_entries_spend_source_valid CHECK (
        (reason = 'ORDER_SPEND' AND order_id IS NOT NULL AND amount < 0)
        OR (reason = 'ORDER_REFUND' AND (order_id IS NULL OR amount > 0))
        OR (reason NOT IN ('ORDER_SPEND', 'ORDER_REFUND') AND order_id IS NULL)
    );
CREATE UNIQUE INDEX currency_ledger_entries_order_spend_unique_idx
    ON currency_ledger_entries (order_id) WHERE reason = 'ORDER_SPEND';

-- +goose Down
DROP INDEX currency_ledger_entries_order_spend_unique_idx;
ALTER TABLE currency_ledger_entries
    DROP CONSTRAINT currency_ledger_entries_spend_source_valid,
    DROP CONSTRAINT currency_ledger_entries_order_owner_fkey;
DROP TABLE order_items;
DROP TABLE orders;
DROP TABLE menu_items;
