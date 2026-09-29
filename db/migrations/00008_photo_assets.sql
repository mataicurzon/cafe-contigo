-- +goose Up
CREATE TABLE assets (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id UUID NOT NULL,
    session_id UUID NOT NULL,
    participant_id UUID,
    purpose TEXT NOT NULL,
    original_storage_key TEXT NOT NULL UNIQUE,
    preview_storage_key TEXT NOT NULL UNIQUE,
    original_filename TEXT NOT NULL DEFAULT '',
    content_type TEXT NOT NULL,
    byte_size BIGINT NOT NULL,
    content_sha256 BYTEA NOT NULL,
    preview_content_type TEXT NOT NULL,
    preview_byte_size BIGINT NOT NULL,
    preview_sha256 BYTEA NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    hidden_at TIMESTAMPTZ,
    deleted_at TIMESTAMPTZ,
    CONSTRAINT assets_session_owner_fkey FOREIGN KEY (session_id, tenant_id)
        REFERENCES sessions (id, tenant_id) ON DELETE RESTRICT,
    CONSTRAINT assets_participant_owner_fkey FOREIGN KEY (participant_id, tenant_id, session_id)
        REFERENCES participants (id, tenant_id, session_id) ON DELETE RESTRICT,
    CONSTRAINT assets_id_session_owner_key UNIQUE (id, tenant_id, session_id),
    CONSTRAINT assets_id_participant_owner_key UNIQUE (id, tenant_id, session_id, participant_id),
    CONSTRAINT assets_purpose_owner_valid CHECK (
        (purpose = 'CHALLENGE_EVIDENCE' AND participant_id IS NOT NULL)
        OR (purpose = 'MENU_PHOTO' AND participant_id IS NULL)
    ),
    CONSTRAINT assets_storage_keys_distinct CHECK (original_storage_key <> preview_storage_key),
    CONSTRAINT assets_storage_keys_nonblank CHECK (
        btrim(original_storage_key) <> '' AND btrim(preview_storage_key) <> ''
    ),
    CONSTRAINT assets_content_type_valid CHECK (content_type IN ('image/jpeg', 'image/png', 'image/webp')),
    CONSTRAINT assets_preview_content_type_valid CHECK (
        preview_content_type IN ('image/jpeg', 'image/png', 'image/webp')
    ),
    CONSTRAINT assets_sizes_positive CHECK (byte_size > 0 AND preview_byte_size > 0),
    CONSTRAINT assets_checksums_valid CHECK (
        octet_length(content_sha256) = 32 AND octet_length(preview_sha256) = 32
    ),
    CONSTRAINT assets_hidden_challenge_only CHECK (
        hidden_at IS NULL OR purpose = 'CHALLENGE_EVIDENCE'
    )
);

CREATE INDEX assets_shared_gallery_idx
    ON assets (tenant_id, session_id, created_at DESC, id DESC)
    WHERE purpose = 'CHALLENGE_EVIDENCE' AND hidden_at IS NULL AND deleted_at IS NULL;
CREATE INDEX assets_admin_gallery_idx
    ON assets (tenant_id, session_id, created_at DESC, id DESC)
    WHERE purpose = 'CHALLENGE_EVIDENCE' AND deleted_at IS NULL;

ALTER TABLE challenge_completions
    ADD COLUMN photo_asset_id UUID,
    ADD COLUMN idempotency_key TEXT,
    ADD COLUMN request_digest BYTEA,
    ADD CONSTRAINT challenge_completions_photo_owner_fkey
        FOREIGN KEY (photo_asset_id, tenant_id, session_id, participant_id)
        REFERENCES assets (id, tenant_id, session_id, participant_id),
    ADD CONSTRAINT challenge_completions_idempotency_valid CHECK (
        (idempotency_key IS NULL AND request_digest IS NULL)
        OR (idempotency_key IS NOT NULL AND request_digest IS NOT NULL
            AND btrim(idempotency_key) <> '' AND length(idempotency_key) <= 128
            AND octet_length(request_digest) = 32)
    );

CREATE UNIQUE INDEX challenge_completions_photo_asset_unique_idx
    ON challenge_completions (photo_asset_id) WHERE photo_asset_id IS NOT NULL;
CREATE UNIQUE INDEX challenge_completions_idempotency_unique_idx
    ON challenge_completions (tenant_id, session_id, participant_id, idempotency_key)
    WHERE idempotency_key IS NOT NULL;

ALTER TABLE menu_items
    ADD COLUMN photo_asset_id UUID,
    ADD CONSTRAINT menu_items_photo_owner_fkey
        FOREIGN KEY (photo_asset_id, tenant_id, session_id)
        REFERENCES assets (id, tenant_id, session_id);

CREATE UNIQUE INDEX menu_items_photo_asset_unique_idx
    ON menu_items (photo_asset_id) WHERE photo_asset_id IS NOT NULL;

-- +goose Down
DROP INDEX menu_items_photo_asset_unique_idx;
ALTER TABLE menu_items
    DROP CONSTRAINT menu_items_photo_owner_fkey,
    DROP COLUMN photo_asset_id;

DROP INDEX challenge_completions_idempotency_unique_idx;
DROP INDEX challenge_completions_photo_asset_unique_idx;
ALTER TABLE challenge_completions
    DROP CONSTRAINT challenge_completions_idempotency_valid,
    DROP CONSTRAINT challenge_completions_photo_owner_fkey,
    DROP COLUMN request_digest,
    DROP COLUMN idempotency_key,
    DROP COLUMN photo_asset_id;

DROP TABLE assets;
