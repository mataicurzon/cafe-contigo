# Cafe Contigo

Cafe Contigo is a Go and React app for running a home cafe event.

## Local database

Start Postgres:

```sh
docker compose up -d db
```

Apply all database migrations:

```sh
make migrate-up
```

Roll back the most recently applied migration:

```sh
make migrate-down
```

The migration targets use `DATABASE_URL` when it is set and otherwise connect to
the Postgres instance defined by `compose.yaml`. Run `make migrate-status` to see
which migrations have been applied.

Create a new migration with a descriptive snake-case name:

```sh
make migrate-create name=add_feature
```

## Development

Create a local `.env` file (ignored by Git) and choose a private admin passcode
if the stack will be reachable by anyone else:

```dotenv
APP_ENV=development
ADMIN_TENANT_SLUG=home
ADMIN_TENANT_NAME=Home Cafe
ADMIN_PASSCODE=change-me-for-local-development
```

On first startup, the app creates the tenant configured by
`ADMIN_TENANT_SLUG`, `ADMIN_TENANT_NAME`, and `ADMIN_PASSCODE`. The passcode is
stored only as a bcrypt hash. Later restarts leave an existing tenant and its
credential unchanged.

Run the complete local stack with:

```sh
docker compose up --build
```

The app is then available at <http://localhost:3000>.

## Admin authentication

`POST /api/admin/login` accepts JSON with `tenantSlug` and `passcode` and returns
`{"tenant":{"id":"...","slug":"home","name":"Home Cafe"}}`. Invalid credentials
return `401` with the common `error.code` / `error.message` JSON shape. All other
admin endpoints require the `cafe_admin` cookie.

The cookie is HttpOnly, host-only, `SameSite=Lax`, and scoped to `/api`. It expires
24 hours after login, without renewal from browser activity. Postgres stores only
a SHA-256 hash of the random 256-bit browser token. The server checks expiry on
every authenticated request, so retaining a cookie cannot extend its lifetime.

`POST /api/admin/logout` requires a valid cookie, deletes that browser's database
session, clears its cookie, and returns `204`. Other browsers remain logged in.
Missing, unknown, expired, or revoked cookies receive `401`.

Cookies require HTTPS unless `APP_ENV=development` is explicitly selected.
Compose defaults to `development` for local HTTP; other launch methods default
to `production`. Set `APP_ENV=production` when serving through HTTPS. When running
the Go server directly, export the environment variables yourself; it does not
load `.env` automatically. Cookie tokens are opaque and verified against Postgres,
so `COOKIE_SECRET` is not required by this implementation.

## Admin cafe sessions

Authenticated admins can list and create sessions at `/api/admin/sessions`,
and get or PATCH details at `/api/admin/sessions/{sessionID}`. Requests to create
or edit a session must use `Content-Type: application/json`. Creation requires
`name` and `publicSlug`; `description`, `startsAt`, and `endsAt` are optional.
Sessions start in `DRAFT`. Names must not be blank, public slugs must be globally
unique lowercase letters/digits separated by single hyphens, and planned end
times cannot precede planned start times. Timestamps use RFC3339.

PATCH can change those same five fields. Omitted fields stay unchanged; `null`
clears either planned timestamp, and an empty description clears the description.
An empty PATCH returns the existing session without changing its timestamps.
Responses include the session's details, state, planned times, and
`openedAt`, `closedAt`, `createdAt`, and `updatedAt` timestamps.

`POST /api/admin/sessions/{sessionID}/open` opens a draft or closed session.
`POST /api/admin/sessions/{sessionID}/close` closes an open session. Reopening
sets `openedAt` to the latest opening time and clears `closedAt`. Invalid or
repeated transitions return `409`, as do duplicate public slugs. Invalid fields
return `400`; missing and other tenants' session IDs both return `404`.
Every read and mutation is tenant-scoped. State transitions and partial updates
are atomic, including when multiple admin browsers submit requests concurrently.

`GET /api/public/sessions/{publicSlug}` requires no cookie and returns the
session landing fields `id`, `publicSlug`, `name`, `description`, and `state`.
Lookup is exact and returns the current state for draft, open, closed, or archived
sessions. Unknown slugs return the common `404` response. Tenant identity,
credentials, planned times, and internal timestamps are never included.

## Verification

Run the Go tests with:

```sh
make test
```

To run the session API integration test against a migrated Postgres database:

```sh
TEST_DATABASE_URL='postgres://cafe_contigo:cafe_contigo@localhost:5432/cafe_contigo?sslmode=disable' \
  go test ./internal/httpapi -run TestSessionAPIWithPostgres -count=1
```

This exercises real authentication, tenant isolation, session lifecycle,
validation, and concurrent requests. It creates unique test tenants and removes
their data afterward. Without `TEST_DATABASE_URL`, this test is skipped by the
standard Go suite.
