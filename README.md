# Cafe Contigo

Cafe Contigo is an app for hosting a home cafe event. Hosts manage sessions,
menus, challenges, participants, and an order queue. Guests join through a public
link, earn credits by completing challenges, and spend them on cafe orders.

## Design

- **Frontend:** React and TypeScript, built with Vite. TanStack Router and Query
  handle navigation and API state; HeroUI and Tailwind provide the UI.
- **Backend:** Go serves the JSON API and the built frontend. HTTP handlers live
  in `internal/httpapi`, business logic in `internal/service`, and persistence
  in `internal/store`.
- **Database:** PostgreSQL stores tenants, sessions, participants, orders, and a
  credit ledger. SQL queries in `db/queries` generate Go code with sqlc;
  versioned migrations in `db/migrations` run with Goose.
- **Authentication and photos:** Admin and guest access uses cookie sessions.
  Photos are served through the backend and stored on local disk by default,
  with an optional S3-compatible backend.

See [DESIGN.md](DESIGN.md#deeper-design) for the detailed design and API reference.

## Run locally with Docker

Requires Docker with Compose. Run all commands from the repository root.

Create an ignored `.env` file with your local configuration:

```dotenv
APP_ENV=development
ADMIN_TENANT_SLUG=home
ADMIN_TENANT_NAME="Home Cafe"
ADMIN_PASSCODE=replace-with-your-local-passcode
```

Build and start the app and database:

```sh
docker compose up --build -d
```

Open [http://localhost:3000/admin/login](http://localhost:3000/admin/login) and
sign in with the configured tenant slug and passcode. The first startup creates
that tenant; changing `.env` later does not reset its stored passcode.

Compose applies migrations before starting the app. Database and photo data
persist in named volumes across restarts and rebuilds.

```sh
docker compose logs -f app  # Follow app logs
docker compose down         # Stop the stack and retain data
```

## Develop locally

Requires Go 1.26.1 or newer, Node.js 24 with npm, Make, and Docker for Postgres.
Install frontend dependencies:

```sh
npm --prefix frontend ci
```

With the `.env` file above in place, start the database and Go API:

```sh
set -a
. ./.env
set +a
docker compose up -d db
make migrate-up
go run ./cmd/server
```

In another terminal, start the frontend development server:

```sh
npm --prefix frontend run dev
```

Open [http://localhost:5173](http://localhost:5173). Vite proxies `/api` to the Go
server on port 3000. Stop the Compose app first if it is already using that port.

Use `make migrate-status` to inspect migrations and `make generate` to regenerate
Go database code after changing SQL queries. Set `DATABASE_URL` when using a
database other than the default local Compose instance.

## Tests

After installing frontend dependencies, run all backend unit/handler tests and
frontend unit/component tests across every milestone:

```sh
make test
```

This needs no external services and disables Postgres and real-S3 integration
tests. Use `make test-backend` or `make test-frontend` to run one side.

Run the backend integration suite against an already migrated test database:

```sh
TEST_DATABASE_URL='postgres://test_user:test_password@localhost:5432/test_db?sslmode=disable' \
  go test ./... -count=1
```

For the full suite with disposable Postgres, frontend lint/build, and migration
upgrade checks (requires Docker), use the existing verification target:

```sh
make verify-milestone-8
```

Additional Docker smoke checks cover Compose migrations and local asset
persistence with backup/restore:

```sh
bash scripts/verify-compose-migrations.sh
bash scripts/verify-local-assets.sh
```

Storage adapter tests run with `make test`. To also test a real S3-compatible
bucket, supply AWS credentials and `TEST_S3_BUCKET`, `TEST_S3_REGION`, and optional
`TEST_S3_ENDPOINT` / `TEST_S3_USE_PATH_STYLE`, then run
`go test ./internal/assetstorage -run TestStorageContract -count=1`.
Frontend tests use jsdom and mocked APIs; there is no automated browser
end-to-end suite.

Run frontend lint and production build checks separately:

```sh
npm --prefix frontend run lint
npm --prefix frontend run build
```
