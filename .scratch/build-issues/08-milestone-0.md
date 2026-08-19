## Goal

Create the runnable project skeleton for Cafe Contigo.

## Scope

- Go module and server skeleton using `net/http` + chi.
- Vite React TypeScript app.
- HeroUI frontend dependency/theme setup.
- Docker Compose for app + Postgres + asset volume.
- Goose migrations wiring.
- pgx/sqlc wiring.
- Basic health endpoint and SPA serving.

## Acceptance criteria

- `docker compose up` starts app and Postgres.
- `GET /api/healthz` returns OK.
- Root path serves React shell.
- Migrations can run from a documented command.
