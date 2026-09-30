-- name: CreateAsset :one
INSERT INTO assets (
    id, tenant_id, session_id, participant_id, purpose,
    original_storage_key, preview_storage_key, original_filename,
    content_type, byte_size, content_sha256,
    preview_content_type, preview_byte_size, preview_sha256
) VALUES (
    sqlc.arg(id), sqlc.arg(tenant_id), sqlc.arg(session_id), sqlc.narg(participant_id), sqlc.arg(purpose),
    sqlc.arg(original_storage_key), sqlc.arg(preview_storage_key), sqlc.arg(original_filename),
    sqlc.arg(content_type), sqlc.arg(byte_size), sqlc.arg(content_sha256),
    sqlc.arg(preview_content_type), sqlc.arg(preview_byte_size), sqlc.arg(preview_sha256)
)
RETURNING *;

-- name: GetAsset :one
SELECT * FROM assets
WHERE tenant_id = $1 AND session_id = $2 AND id = $3;

-- name: IsChallengePhotoLinked :one
SELECT EXISTS (
    SELECT 1 FROM challenge_completions AS cc
    WHERE cc.tenant_id = sqlc.arg(tenant_id) AND cc.session_id = sqlc.arg(session_id)
        AND cc.photo_asset_id = sqlc.arg(asset_id)
);

-- name: IsCurrentMenuPhotoVisible :one
SELECT EXISTS (
    SELECT 1 FROM menu_items AS m
    WHERE m.tenant_id = sqlc.arg(tenant_id) AND m.session_id = sqlc.arg(session_id)
        AND m.photo_asset_id = sqlc.arg(asset_id) AND m.is_available
);

-- name: LinkChallengePhoto :one
UPDATE challenge_completions AS cc
SET photo_asset_id = a.id
FROM assets AS a
WHERE cc.tenant_id = sqlc.arg(tenant_id) AND cc.session_id = sqlc.arg(session_id)
    AND cc.id = sqlc.arg(completion_id) AND cc.photo_asset_id IS NULL
    AND a.id = sqlc.arg(asset_id)
    AND a.tenant_id = cc.tenant_id AND a.session_id = cc.session_id
    AND a.participant_id = cc.participant_id
    AND a.purpose = 'CHALLENGE_EVIDENCE' AND a.deleted_at IS NULL
RETURNING cc.photo_asset_id;

-- name: ReplaceMenuPhoto :one
UPDATE menu_items AS m
SET photo_asset_id = a.id, updated_at = statement_timestamp()
FROM assets AS a
WHERE m.tenant_id = sqlc.arg(tenant_id) AND m.session_id = sqlc.arg(session_id)
    AND m.id = sqlc.arg(menu_item_id)
    AND a.id = sqlc.arg(asset_id)
    AND a.tenant_id = m.tenant_id AND a.session_id = m.session_id
    AND a.purpose = 'MENU_PHOTO' AND a.participant_id IS NULL AND a.deleted_at IS NULL
RETURNING m.photo_asset_id;

-- name: SetChallengePhotoHidden :one
UPDATE assets
SET hidden_at = CASE WHEN sqlc.arg(hidden)::boolean THEN statement_timestamp() ELSE NULL END
WHERE tenant_id = sqlc.arg(tenant_id) AND session_id = sqlc.arg(session_id)
    AND id = sqlc.arg(asset_id) AND purpose = 'CHALLENGE_EVIDENCE' AND deleted_at IS NULL
RETURNING *;

-- name: SoftDeleteChallengePhoto :one
UPDATE assets
SET deleted_at = statement_timestamp()
WHERE tenant_id = sqlc.arg(tenant_id) AND session_id = sqlc.arg(session_id)
    AND id = sqlc.arg(asset_id) AND purpose = 'CHALLENGE_EVIDENCE' AND deleted_at IS NULL
RETURNING *;

-- name: ListSharedChallengePhotos :many
SELECT a.id AS asset_id, cc.id AS completion_id, cc.challenge_id,
    c.title AS challenge_title, p.display_name AS uploaded_by,
    a.created_at, a.hidden_at
FROM assets AS a
JOIN challenge_completions AS cc
    ON cc.photo_asset_id = a.id AND cc.tenant_id = a.tenant_id
    AND cc.session_id = a.session_id AND cc.participant_id = a.participant_id
JOIN challenges AS c
    ON c.id = cc.challenge_id AND c.tenant_id = cc.tenant_id AND c.session_id = cc.session_id
JOIN participants AS p
    ON p.id = cc.participant_id AND p.tenant_id = cc.tenant_id AND p.session_id = cc.session_id
WHERE a.tenant_id = sqlc.arg(tenant_id) AND a.session_id = sqlc.arg(session_id)
    AND a.purpose = 'CHALLENGE_EVIDENCE'
    AND a.hidden_at IS NULL AND a.deleted_at IS NULL
    AND (sqlc.narg(cursor_at)::timestamptz IS NULL
        OR (a.created_at, a.id) < (sqlc.narg(cursor_at)::timestamptz, sqlc.narg(cursor_id)::uuid))
ORDER BY a.created_at DESC, a.id DESC
LIMIT sqlc.arg(page_limit)::int;

-- name: ListAdminChallengePhotos :many
SELECT a.id AS asset_id, cc.id AS completion_id, cc.challenge_id,
    c.title AS challenge_title, p.display_name AS uploaded_by,
    a.created_at, a.hidden_at
FROM assets AS a
JOIN challenge_completions AS cc
    ON cc.photo_asset_id = a.id AND cc.tenant_id = a.tenant_id
    AND cc.session_id = a.session_id AND cc.participant_id = a.participant_id
JOIN challenges AS c
    ON c.id = cc.challenge_id AND c.tenant_id = cc.tenant_id AND c.session_id = cc.session_id
JOIN participants AS p
    ON p.id = cc.participant_id AND p.tenant_id = cc.tenant_id AND p.session_id = cc.session_id
WHERE a.tenant_id = sqlc.arg(tenant_id) AND a.session_id = sqlc.arg(session_id)
    AND a.purpose = 'CHALLENGE_EVIDENCE' AND a.deleted_at IS NULL
    AND (sqlc.narg(cursor_at)::timestamptz IS NULL
        OR (a.created_at, a.id) < (sqlc.narg(cursor_at)::timestamptz, sqlc.narg(cursor_id)::uuid))
ORDER BY a.created_at DESC, a.id DESC
LIMIT sqlc.arg(page_limit)::int;
