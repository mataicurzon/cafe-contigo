## Parent

Part of #8.

## Goal

Serve the health endpoint and built SPA from the Go app.

## Scope

- Add `GET /api/healthz` endpoint.
- Serve built frontend assets from Go runtime.
- Add SPA fallback to `index.html` for non-API routes.
- Ensure API 404s are not swallowed by SPA fallback.

## Acceptance criteria

- `GET /api/healthz` returns OK.
- `/` serves the React app.
- Deep frontend links serve the React app.
- Unknown `/api/*` routes return API-style 404.
