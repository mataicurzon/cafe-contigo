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

Run the Go tests with:

```sh
make test
```
