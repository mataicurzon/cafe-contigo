#!/usr/bin/env bash
set -euo pipefail

milestone_name="${1:?usage: verify-fresh-postgres.sh milestone_name}"
container_name="cafe-contigo-${milestone_name//_/-}-${RANDOM}-$$"
database_user="${milestone_name}_test"
database_password="disposable_local_test_only"
database_name="${milestone_name}_test"

cleanup() {
  docker stop "$container_name" >/dev/null 2>&1 || true
}
trap cleanup EXIT

docker run --rm -d --name "$container_name" \
  -e "POSTGRES_USER=$database_user" \
  -e "POSTGRES_PASSWORD=$database_password" \
  -e "POSTGRES_DB=$database_name" \
  -p 127.0.0.1::5432 postgres:17-alpine >/dev/null

ready=false
for _ in {1..30}; do
  if docker exec "$container_name" pg_isready -U "$database_user" -d "$database_name" >/dev/null 2>&1; then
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
database_url="postgres://$database_user:$database_password@127.0.0.1:$database_port/$database_name?sslmode=disable"

DATABASE_URL="$database_url" make migrate-up
TEST_DATABASE_URL="$database_url" go test ./... -count=1
npm --prefix frontend ci
npm --prefix frontend run lint
npm --prefix frontend run build
npm --prefix frontend run test
