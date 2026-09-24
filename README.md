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
admin endpoints require the `cafe_admin` cookie; session management endpoints
remain placeholders until the session lifecycle API is implemented.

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

## Verification

Run the Go tests with:

```sh
make test
```
