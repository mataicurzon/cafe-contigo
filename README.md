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

Run the complete local stack with:

```sh
docker compose up --build
```

The app is then available at <http://localhost:3000>.

Run the Go tests with:

```sh
make test
```
