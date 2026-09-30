#!/usr/bin/env bash
set -euo pipefail

project_name="cafe_asset_check_${RANDOM}_$$"
override_file=$(mktemp)
backup_dir=$(mktemp -d)
cat > "$override_file" <<'YAML'
services:
  app:
    ports: !reset []
  db:
    ports: !reset []
YAML
compose=(docker compose -p "$project_name" -f compose.yaml -f "$override_file")
cleanup() {
  "${compose[@]}" down -v --remove-orphans >/dev/null 2>&1 || true
  rm -f "$override_file"
  rm -rf "$backup_dir"
}
trap cleanup EXIT

tenant_id=30000000-0000-0000-0000-000000000001
session_id=30000000-0000-0000-0000-000000000002
asset_id=30000000-0000-0000-0000-000000000003
original_key="tenants/$tenant_id/sessions/$session_id/assets/$asset_id/original"
preview_key="tenants/$tenant_id/sessions/$session_id/assets/$asset_id/preview"

"${compose[@]}" build --quiet app migrate
"${compose[@]}" up -d --wait app
"${compose[@]}" exec -T app sh -c 'test "$(id -u)" -ne 0 && test -w /app/assets && ! touch /app/root-write-check'

original_file=$("${compose[@]}" exec -T app sh -c "printf '%s' '$original_key' | sha256sum | cut -d' ' -f1")
preview_file=$("${compose[@]}" exec -T app sh -c "printf '%s' '$preview_key' | sha256sum | cut -d' ' -f1")
"${compose[@]}" exec -T app sh -c "printf 'photo-original' > /app/assets/$original_file && printf 'photo-preview' > /app/assets/$preview_file"
original_sha=$("${compose[@]}" exec -T app sh -c "sha256sum /app/assets/$original_file | cut -d' ' -f1")
preview_sha=$("${compose[@]}" exec -T app sh -c "sha256sum /app/assets/$preview_file | cut -d' ' -f1")

"${compose[@]}" exec -T db sh -c 'psql -U "$POSTGRES_USER" -d "$POSTGRES_DB" -v ON_ERROR_STOP=1' <<SQL
INSERT INTO tenants (id, slug, name, admin_passcode_hash)
VALUES ('$tenant_id', 'asset-check', 'Asset check', 'hash');
INSERT INTO sessions (id, tenant_id, public_slug, name, state)
VALUES ('$session_id', '$tenant_id', 'asset-check', 'Asset check', 'CLOSED');
INSERT INTO assets (id, tenant_id, session_id, purpose, original_storage_key, preview_storage_key,
    content_type, byte_size, content_sha256, preview_content_type, preview_byte_size, preview_sha256)
VALUES ('$asset_id', '$tenant_id', '$session_id', 'MENU_PHOTO', '$original_key', '$preview_key',
    'image/jpeg', 14, decode('$original_sha', 'hex'), 'image/webp', 13, decode('$preview_sha', 'hex'));
SQL

"${compose[@]}" restart app
"${compose[@]}" up -d --build --wait app
"${compose[@]}" exec -T app sh -c "test -r /app/assets/$original_file && test -r /app/assets/$preview_file"

"${compose[@]}" stop app
"${compose[@]}" exec -T db sh -c 'pg_dump -U "$POSTGRES_USER" -Fc "$POSTGRES_DB"' > "$backup_dir/cafe.dump"
"${compose[@]}" run --rm --no-deps --entrypoint sh app -c 'tar -C /app/assets -cf - .' > "$backup_dir/assets.tar"

"${compose[@]}" down -v --remove-orphans >/dev/null
"${compose[@]}" up -d --wait db
"${compose[@]}" exec -T db sh -c 'pg_restore -U "$POSTGRES_USER" -d "$POSTGRES_DB" --clean --if-exists' < "$backup_dir/cafe.dump"
"${compose[@]}" run --rm --no-deps --entrypoint sh app -c 'tar -C /app/assets -xf -' < "$backup_dir/assets.tar"
"${compose[@]}" up -d --wait app

restored_original_sha=$("${compose[@]}" exec -T app sh -c "sha256sum /app/assets/$original_file | cut -d' ' -f1")
restored_preview_sha=$("${compose[@]}" exec -T app sh -c "sha256sum /app/assets/$preview_file | cut -d' ' -f1")
test "$restored_original_sha" = "$original_sha"
test "$restored_preview_sha" = "$preview_sha"
"${compose[@]}" exec -T db sh -c 'psql -U "$POSTGRES_USER" -d "$POSTGRES_DB" -v ON_ERROR_STOP=1 -At' <<SQL | grep -qx t
SELECT EXISTS (
    SELECT 1 FROM assets WHERE id = '$asset_id' AND tenant_id = '$tenant_id'
        AND session_id = '$session_id' AND original_storage_key = '$original_key'
        AND preview_storage_key = '$preview_key' AND byte_size = 14 AND preview_byte_size = 13
        AND content_sha256 = decode('$restored_original_sha', 'hex')
        AND preview_sha256 = decode('$restored_preview_sha', 'hex')
);
SQL

echo "Local asset volume, restart/rebuild, and paired backup/restore passed"
