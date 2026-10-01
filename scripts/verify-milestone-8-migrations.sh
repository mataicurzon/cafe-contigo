#!/usr/bin/env bash
set -euo pipefail

container_name="cafe-contigo-metrics-migrations-${RANDOM}-$$"
database_user="milestone_eight_migrations"
database_password="disposable_local_test_only"
fresh_database="milestone_eight_fresh_upgrade"
seeded_database="milestone_eight_seeded_upgrade"

cleanup() {
  docker stop "$container_name" >/dev/null 2>&1 || true
}
trap cleanup EXIT

docker run --rm -d --name "$container_name" \
  -e "POSTGRES_USER=$database_user" \
  -e "POSTGRES_PASSWORD=$database_password" \
  -e "POSTGRES_DB=$fresh_database" \
  -p 127.0.0.1::5432 postgres:17-alpine >/dev/null

ready=false
for _ in {1..30}; do
  if docker exec "$container_name" pg_isready -U "$database_user" -d "$fresh_database" >/dev/null 2>&1; then
    ready=true
    break
  fi
  sleep 1
done
if [[ "$ready" != true ]]; then
  docker logs "$container_name"
  echo "Postgres did not become ready" >&2
  exit 1
fi

port_binding=$(docker port "$container_name" 5432/tcp)
database_port=${port_binding##*:}
database_url() {
  printf 'postgres://%s:%s@127.0.0.1:%s/%s?sslmode=disable' \
    "$database_user" "$database_password" "$database_port" "$1"
}
goose_up_to() {
  CGO_ENABLED=0 go run -mod=mod \
    -tags='no_azuresql no_clickhouse no_libsql no_mssql no_mysql no_sqlite3 no_vertica no_ydb' \
    github.com/pressly/goose/v3/cmd/goose@v3.28.0 \
    -dir db/migrations postgres "$(database_url "$1")" up-to "$2"
}

goose_up_to "$fresh_database" 1
docker exec "$container_name" psql -U "$database_user" -d "$fresh_database" -v ON_ERROR_STOP=1 -Atc \
  "SELECT (SELECT max(version_id) FROM goose_db_version WHERE is_applied) = 1 AND to_regclass('public.participants') IS NULL" | grep -qx t
DATABASE_URL="$(database_url "$fresh_database")" make migrate-up
docker exec "$container_name" psql -U "$database_user" -d "$fresh_database" -v ON_ERROR_STOP=1 -Atc \
  "SELECT (SELECT max(version_id) FROM goose_db_version WHERE is_applied) = 9 AND to_regclass('public.participants') IS NOT NULL AND to_regclass('public.orders') IS NOT NULL AND (SELECT count(*) FROM information_schema.columns WHERE table_name = 'challenge_completions' AND column_name = 'result_balance') = 1" | grep -qx t

docker exec "$container_name" psql -U "$database_user" -d "$fresh_database" -v ON_ERROR_STOP=1 \
  -c "CREATE DATABASE $seeded_database" >/dev/null
goose_up_to "$seeded_database" 5
docker exec -i "$container_name" psql -U "$database_user" -d "$seeded_database" -v ON_ERROR_STOP=1 >/dev/null <<'SQL'
INSERT INTO tenants (id, slug, name, admin_passcode_hash)
VALUES ('10000000-0000-0000-0000-000000000001', 'metrics-upgrade', 'Metrics upgrade', 'fixture-hash');
INSERT INTO sessions (id, tenant_id, public_slug, name, state)
VALUES ('10000000-0000-0000-0000-000000000002', '10000000-0000-0000-0000-000000000001', 'metrics-upgrade-session', 'Metrics upgrade', 'OPEN');
INSERT INTO participants (id, tenant_id, session_id, display_name, normalized_display_name)
VALUES ('10000000-0000-0000-0000-000000000003', '10000000-0000-0000-0000-000000000001', '10000000-0000-0000-0000-000000000002', 'Existing Guest', 'existing guest');
INSERT INTO currency_ledger_entries (tenant_id, session_id, participant_id, amount, reason, admin_note)
VALUES ('10000000-0000-0000-0000-000000000001', '10000000-0000-0000-0000-000000000002', '10000000-0000-0000-0000-000000000003', 7, 'ADMIN_ADJUSTMENT', 'before upgrade');
SQL
goose_up_to "$seeded_database" 7
docker exec -i "$container_name" psql -U "$database_user" -d "$seeded_database" -v ON_ERROR_STOP=1 >/dev/null <<'SQL'
INSERT INTO challenges (id, tenant_id, session_id, title, reward_amount, evidence_type, repeat_policy)
VALUES ('10000000-0000-0000-0000-000000000004', '10000000-0000-0000-0000-000000000001', '10000000-0000-0000-0000-000000000002', 'Existing challenge', 1, 'TEXT', 'ONCE_PER_PARTICIPANT');
INSERT INTO challenge_completions (id, tenant_id, session_id, challenge_id, participant_id)
VALUES ('10000000-0000-0000-0000-000000000005', '10000000-0000-0000-0000-000000000001', '10000000-0000-0000-0000-000000000002', '10000000-0000-0000-0000-000000000004', '10000000-0000-0000-0000-000000000003');
INSERT INTO menu_items (id, tenant_id, session_id, name, price_amount)
VALUES ('10000000-0000-0000-0000-000000000006', '10000000-0000-0000-0000-000000000001', '10000000-0000-0000-0000-000000000002', 'Existing menu item', 2);
SQL
DATABASE_URL="$(database_url "$seeded_database")" make migrate-up
docker exec "$container_name" psql -U "$database_user" -d "$seeded_database" -v ON_ERROR_STOP=1 -Atc \
  "SELECT (SELECT max(version_id) FROM goose_db_version WHERE is_applied) = 9 AND (SELECT is_active FROM participants WHERE id = '10000000-0000-0000-0000-000000000003') AND (SELECT count(*) FROM currency_ledger_entries WHERE participant_id = '10000000-0000-0000-0000-000000000003' AND amount = 7 AND admin_note = 'before upgrade') = 1 AND (SELECT count(*) FROM challenge_completions WHERE id = '10000000-0000-0000-0000-000000000005' AND photo_asset_id IS NULL AND idempotency_key IS NULL AND request_digest IS NULL AND result_balance IS NULL) = 1 AND (SELECT count(*) FROM menu_items WHERE id = '10000000-0000-0000-0000-000000000006' AND photo_asset_id IS NULL) = 1" | grep -qx t
TEST_DATABASE_URL="$(database_url "$seeded_database")" \
  go test ./internal/httpapi -run '^TestSessionMetricsAPIWithPostgres$' -count=1

echo "Milestone 8 migration upgrades passed"
