#!/usr/bin/env bash
set -euo pipefail

project_name="cafe_migration_check_${RANDOM}_$$"
override_file=$(mktemp)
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
}
trap cleanup EXIT

"${compose[@]}" build --quiet app migrate
"${compose[@]}" up -d --wait db
"${compose[@]}" run --rm --no-deps migrate up-to 1
"${compose[@]}" exec -T db sh -c 'psql -U "$POSTGRES_USER" -d "$POSTGRES_DB" -v ON_ERROR_STOP=1 -Atc "SELECT (SELECT max(version_id) FROM goose_db_version WHERE is_applied) = 1 AND to_regclass('\''public.participants'\'') IS NULL"' | grep -qx t

"${compose[@]}" up -d --wait app
"${compose[@]}" exec -T db sh -c 'psql -U "$POSTGRES_USER" -d "$POSTGRES_DB" -v ON_ERROR_STOP=1 -Atc "SELECT (SELECT max(version_id) FROM goose_db_version WHERE is_applied) >= 8 AND to_regclass('\''public.participants'\'') IS NOT NULL AND to_regclass('\''public.challenges'\'') IS NOT NULL AND to_regclass('\''public.menu_items'\'') IS NOT NULL AND to_regclass('\''public.assets'\'') IS NOT NULL AND to_regclass('\''public.orders'\'') IS NOT NULL AND to_regclass('\''public.order_items'\'') IS NOT NULL AND (SELECT count(*) FROM information_schema.columns WHERE table_schema = '\''public'\'' AND table_name = '\''orders'\'' AND column_name IN ('\''in_progress_at'\'', '\''ready_at'\'', '\''cancelled_at'\'')) = 3 AND (SELECT count(*) FROM information_schema.columns WHERE table_schema = '\''public'\'' AND table_name = '\''participants'\'' AND column_name = '\''is_active'\'') = 1 AND (SELECT count(*) FROM information_schema.columns WHERE table_schema = '\''public'\'' AND table_name = '\''challenges'\'' AND column_name = '\''deleted_at'\'') = 1"' | grep -qx t
"${compose[@]}" exec -T app wget -qO- http://127.0.0.1:3000/api/healthz | grep -q '"status":"ok"'
"${compose[@]}" exec -T db sh -c 'psql -U "$POSTGRES_USER" -d "$POSTGRES_DB" -v ON_ERROR_STOP=1 -Atc "INSERT INTO sessions (tenant_id, public_slug, name, state) SELECT id, '\''migration-check'\'', '\''Migration check'\'', '\''OPEN'\'' FROM tenants LIMIT 1"' >/dev/null
"${compose[@]}" exec -T app wget -qO- --header='Content-Type: application/json' --post-data='{"displayName":"Migration Check Guest"}' http://127.0.0.1:3000/api/public/sessions/migration-check/participants | grep -q '"displayName":"Migration Check Guest"'

# A second disposable database checks that migration 6 preserves participants
# and their existing ledger entries while adding the active flag.
"${compose[@]}" down -v --remove-orphans >/dev/null
"${compose[@]}" up -d --wait db
"${compose[@]}" run --rm --no-deps migrate up-to 5
"${compose[@]}" exec -T db sh -c 'psql -U "$POSTGRES_USER" -d "$POSTGRES_DB" -v ON_ERROR_STOP=1' <<'SQL'
INSERT INTO tenants (id, slug, name, admin_passcode_hash)
VALUES ('10000000-0000-0000-0000-000000000001', 'upgrade-fixture', 'Upgrade fixture', 'fixture-hash');
INSERT INTO sessions (id, tenant_id, public_slug, name, state)
VALUES ('10000000-0000-0000-0000-000000000002', '10000000-0000-0000-0000-000000000001', 'upgrade-fixture-session', 'Upgrade fixture', 'OPEN');
INSERT INTO participants (id, tenant_id, session_id, display_name, normalized_display_name)
VALUES ('10000000-0000-0000-0000-000000000003', '10000000-0000-0000-0000-000000000001', '10000000-0000-0000-0000-000000000002', 'Existing Guest', 'existing guest');
INSERT INTO currency_ledger_entries (tenant_id, session_id, participant_id, amount, reason, admin_note)
VALUES ('10000000-0000-0000-0000-000000000001', '10000000-0000-0000-0000-000000000002', '10000000-0000-0000-0000-000000000003', 7, 'ADMIN_ADJUSTMENT', 'before upgrade');
SQL
"${compose[@]}" run --rm --no-deps migrate up-to 7
"${compose[@]}" exec -T db sh -c 'psql -U "$POSTGRES_USER" -d "$POSTGRES_DB" -v ON_ERROR_STOP=1' <<'SQL'
INSERT INTO challenges (id, tenant_id, session_id, title, reward_amount, evidence_type, repeat_policy)
VALUES ('10000000-0000-0000-0000-000000000004', '10000000-0000-0000-0000-000000000001', '10000000-0000-0000-0000-000000000002', 'Existing challenge', 1, 'TEXT', 'ONCE_PER_PARTICIPANT');
INSERT INTO challenge_completions (id, tenant_id, session_id, challenge_id, participant_id)
VALUES ('10000000-0000-0000-0000-000000000005', '10000000-0000-0000-0000-000000000001', '10000000-0000-0000-0000-000000000002', '10000000-0000-0000-0000-000000000004', '10000000-0000-0000-0000-000000000003');
INSERT INTO menu_items (id, tenant_id, session_id, name, price_amount)
VALUES ('10000000-0000-0000-0000-000000000006', '10000000-0000-0000-0000-000000000001', '10000000-0000-0000-0000-000000000002', 'Existing menu item', 2);
SQL
"${compose[@]}" up -d --wait app
"${compose[@]}" exec -T db sh -c 'psql -U "$POSTGRES_USER" -d "$POSTGRES_DB" -v ON_ERROR_STOP=1 -Atc "SELECT (SELECT max(version_id) FROM goose_db_version WHERE is_applied) >= 8 AND (SELECT is_active FROM participants WHERE id = '\''10000000-0000-0000-0000-000000000003'\'') AND (SELECT count(*) FROM currency_ledger_entries WHERE participant_id = '\''10000000-0000-0000-0000-000000000003'\'' AND amount = 7 AND admin_note = '\''before upgrade'\'') = 1 AND (SELECT count(*) FROM challenge_completions WHERE id = '\''10000000-0000-0000-0000-000000000005'\'' AND photo_asset_id IS NULL AND idempotency_key IS NULL AND request_digest IS NULL) = 1 AND (SELECT count(*) FROM menu_items WHERE id = '\''10000000-0000-0000-0000-000000000006'\'' AND photo_asset_id IS NULL) = 1"' | grep -qx t
"${compose[@]}" exec -T app wget -qO- http://127.0.0.1:3000/api/healthz | grep -q '"status":"ok"'
