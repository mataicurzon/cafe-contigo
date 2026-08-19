## Parent

Part of #8.

## Goal

Initialize the Go backend project and HTTP server skeleton.

## Scope

- Create Go module.
- Add chi router dependency.
- Establish backend package layout for config, HTTP routing, database, and app services.
- Add a minimal server entrypoint.
- Load runtime config from environment with sensible local defaults.

## Acceptance criteria

- `go test ./...` succeeds.
- App starts locally and binds to configured `HTTP_ADDR`.
- Router has a clear place for future `/api/*` routes.
