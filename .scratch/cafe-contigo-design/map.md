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

## Not yet specified

- Exact Postgres schema: tenant/session/admin/passcode tables, participant identity, currency ledger, menu/options, orders, challenges, assets, and metrics query shape.
- Exact HTTP API/resource contract and transaction boundaries.
- Exact frontend route map and event-day workflows for guest, admin, and barista.
- Exact deployment/config/secrets plan across local Compose and later cloud hosting.
- Exact photo upload UX and storage metadata lifecycle.
- Whether/which open-source metrics provider is worth integrating later.
- Implementation milestone order and first vertical slice.

## Out of scope

- Billing and SaaS monetization.
- Partiful integration for MVP.
- Social graph/dynamic earning for MVP.
- Duo challenge validation for MVP.
- Real-time websockets/SSE for MVP.
- Individual admin accounts/OAuth for initial implementation.
