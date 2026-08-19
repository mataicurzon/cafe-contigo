# Wayfinder Map: Cafe Contigo MVP Implementation Design

## Destination

A finished MVP implementation plan/spec for Cafe Contigo: scoped features, domain model, core workflows, API/data model direction, deployment approach, and implementation sequence clear enough to begin building the Go + React app.

## Notes

- Use `/skill:wayfinder` for this effort.
- Use grilling and domain-modeling vocabulary when resolving decision tickets.
- Planning only: tickets should resolve design decisions, not implement the app.
- The app is a hobby project but should practice multi-tenant design.
- Backend must be Go. Frontend must be TypeScript.
- Initial development should run locally with Docker Compose.

## Decisions so far

- [MVP scope](../../DESIGN.md) — Build the candidate MVP: guest sign-in, challenges, currency, menu ordering, barista drink queue, admin session/menu/challenge/user tools, basic goofy live metrics, plus initial photo support; defer social graph, Partiful, advanced validation, and other expanded features.
- [Single-owner use, multi-tenant design](../../CONTEXT.md) — Personal single-tenant usage is acceptable, but the model should include tenants/workspaces from the start for practice.
- [Guest re-entry model](../../CONTEXT.md) — Guests are session-scoped participants identified by display name plus durable browser token, with exact-name resume if the token is lost.
- [Currency ledger](../../CONTEXT.md) — Currency balance is derived from append-only ledger entries rather than stored as the source of truth.
- [Challenge completion](../../CONTEXT.md) — MVP challenge completion is self-reported; some challenges may require text or photo evidence.
- [Order lifecycle](../../DESIGN.md) — Orders move through PLACED, IN_PROGRESS, READY, SERVED, and CANCELLED; currency is deducted at placement and cancellation refunding can be handled manually at MVP.
- [Live updates](../../DESIGN.md) — Use simple polling every few seconds rather than websockets/SSE.
- [Frontend stack](../../DESIGN.md) — Use one Vite + React + TypeScript frontend with TanStack Router and TanStack Query; Go is the only production HTTP server and serves both API and built frontend assets.
- [Database](../../DESIGN.md) — Use Postgres, relational-first, with JSONB for flexible drink customizations/options, challenge responses, and possible metric snapshots.
- [Photo storage](../../CONTEXT.md) — Store uploaded assets on local disk initially, keeping the model evolvable toward S3-compatible storage later.
- [Deployment posture](../../DESIGN.md) — Design portable container-first; begin with Docker Compose for app + Postgres + local assets, later externalize Postgres and host publicly for guest convenience.
- [Tenant resolution](../../CONTEXT.md) — Admin session determines tenant; guest URLs use public session slug/QR and resolve session to tenant; no tenant subdomains for MVP.
- [Session join](../../DESIGN.md) — Anyone with the public session link/QR can join the session in MVP.
- [Admin auth](../../CONTEXT.md) — Initial admin auth uses a shared passcode stored as a per-tenant hash bootstrapped from environment configuration, not plaintext.
- [Go server stack](../../DESIGN.md) — Use Go net/http with chi routing.
- [DB access and migrations](../../DESIGN.md) — Use pgx + sqlc for database access and Goose for SQL migrations.
- [Metrics computation](../../DESIGN.md) — Start with live SQL queries; consider future integration with an open-source metrics/BI provider as an extended feature.
- [Postgres schema](issues/01-finalize-postgres-schema.md) — Use UUID relational tables scoped by tenant/session, append-only currency ledger, local asset metadata, order snapshots, and live SQL metrics queries.
- [HTTP API contract](issues/02-finalize-api-contract.md) — Expose JSON-first REST endpoints under `/api`; participant-facing resources use session-scoped paths like `/api/sessions/{sessionID}/menu` and `/api/sessions/{sessionID}/challenges`; auth contexts are public session, participant token, and admin cookie; barista is admin-mode for MVP.
- [Frontend workflows](issues/03-finalize-frontend-workflows.md) — Build one Vite React TypeScript SPA with participant mobile routes, admin/barista routes, TanStack Router/Query, HeroUI components, and polling-based updates.
- [Deployment/config/secrets](issues/04-finalize-deployment-config-secrets.md) — Use Docker Compose locally with app + Postgres + asset volume; one Go app image serves API and frontend; bootstrap shared admin passcode from env into a hash.
- [Photo support](issues/05-finalize-photo-support.md) — MVP photos cover challenge evidence and optional menu photos, stored on local disk behind an asset service with DB metadata and future S3 seam.
- [Implementation sequence](issues/06-finalize-implementation-sequence.md) — Build in milestones from repo foundation to admin session setup, participant join, challenge earning, menu ordering, queue, photos, metrics, and hardening; first vertical slice is through challenge earning.

## Not yet specified

- Whether/which open-source metrics provider is worth integrating later; not needed for MVP because live SQL metrics are sufficient.
- Exact custom HeroUI theme tokens and visual details beyond the direction of warm, modern, mobile-friendly cafe styling.

## Out of scope

- Billing and SaaS monetization.
- Partiful integration for MVP.
- Social graph/dynamic earning for MVP.
- Duo challenge validation for MVP.
- Real-time websockets/SSE for MVP.
- Individual admin accounts/OAuth for initial implementation.
