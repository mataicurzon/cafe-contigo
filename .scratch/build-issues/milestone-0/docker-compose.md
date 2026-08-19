## Parent

Part of #8.

## Goal

Create local Docker Compose runtime for app, Postgres, and asset storage.

## Scope

- Add `docker-compose.yml` with `app` and `postgres` services.
- Configure Postgres healthcheck and persistent named volume.
- Mount local asset directory to app container.
- Add `.env.example` with required local variables.

## Acceptance criteria

- `docker compose up` starts Postgres and app.
- App can connect to Postgres using `DATABASE_URL`.
- Asset directory is mounted at configured `ASSET_LOCAL_DIR`.
