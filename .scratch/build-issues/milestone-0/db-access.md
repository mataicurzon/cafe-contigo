## Parent

Part of #8.

## Goal

Wire pgx and sqlc for database access.

## Scope

- Add pgx dependency and connection pool setup.
- Add sqlc configuration.
- Add queries directory/package structure.
- Add at least one simple query or placeholder pattern to prove generation.

## Acceptance criteria

- sqlc generation succeeds.
- Go code compiles with generated query package.
- Database pool lifecycle is wired into app startup/shutdown.
