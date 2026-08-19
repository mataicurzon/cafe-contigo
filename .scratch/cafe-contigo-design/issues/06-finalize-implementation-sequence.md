# Finalize Implementation Sequence

Type: grilling
Status: resolved
Blocked by: 01, 02, 03, 04, 05

## Question

What milestone sequence should implement Cafe Contigo from empty repo to usable MVP, including the first vertical slice and acceptance checks for each milestone?

## Decision

Build the app in vertical slices that prove event-day value early: infrastructure, participant join, challenge earning, menu spending, barista queue, admin setup, photos, metrics, then hardening.

## Milestone 0: Repo foundation

Scope:

- Go module and server skeleton using `net/http` + chi.
- Vite React TypeScript app.
- Docker Compose for app + Postgres + asset volume.
- Goose migrations wiring.
- pgx/sqlc wiring.
- Basic health endpoint and SPA serving.

Acceptance:

- `docker compose up` starts app and Postgres.
- `GET /api/healthz` returns OK.
- Root path serves React shell.
- Migrations can run from a documented command.

## Milestone 1: Tenant/admin bootstrap and session setup

Scope:

- Tenant/admin auth schema and bootstrap from env.
- Admin login/logout cookie.
- Admin session CRUD/state transitions.
- Admin sessions UI and session overview with public link/QR text.

Acceptance:

- Fresh local env bootstraps one tenant with hashed passcode.
- Admin can log in, create a draft session, open it, close it.
- Public session endpoint returns open session landing data.

## Milestone 2: First participant vertical slice: join + dashboard

Scope:

- Participant join/resume by public slug + display name.
- Durable participant token storage/hash.
- Participant `/app/dashboard` with session, participant, balance.
- Empty balance from ledger sum.

Acceptance:

- Guest can scan/open public link, enter name, and reach dashboard.
- Refresh/browser reopen resumes participant when token remains.
- Exact same display name resumes if token is lost.
- Duplicate exact name does not create a second participant in one session.

## Milestone 3: Challenge earning

Scope:

- Challenge schema/API/admin CRUD.
- Participant challenge list/detail.
- Self-report completion with optional text evidence.
- Ledger reward insertion and balance refresh.

Acceptance:

- Admin creates active one-shot challenge with reward.
- Participant completes it once and balance increases.
- Second completion of one-shot challenge is rejected.
- Admin participant list shows updated balance/challenge count.

## Milestone 4: Menu spending and orders

Scope:

- Menu item schema/API/admin CRUD and availability.
- Participant menu list/detail.
- Place order transaction with balance check and ledger spend.
- Participant active/recent orders view.

Acceptance:

- Admin creates available menu item with price.
- Participant with enough currency places order and balance decreases.
- Participant without enough currency gets a clear error and no order/ledger spend.
- Unavailable item cannot be ordered.
- Order snapshots item name/price.

## Milestone 5: Barista queue

Scope:

- Admin queue endpoint and UI.
- Legal order status transitions with timestamps.
- Participant order tracking polling.

Acceptance:

- New orders appear on barista queue without page reload after polling.
- Barista can move order PLACED → IN_PROGRESS → READY → SERVED.
- Participant sees order status update by polling.
- Cancelled/served orders leave active queue.

## Milestone 6: Admin tools and session operations

Scope:

- Participant admin table with balances/order/challenge counts.
- Admin currency adjustments with notes.
- Session close behavior enforced across participant mutations.
- Basic delete/inactivate rules for setup resources with activity.

Acceptance:

- Admin can add/subtract participant currency through ledger entry.
- Closed session blocks joins, challenge completions, and new orders.
- Existing data remains readable after close.

## Milestone 7: Photo support

Scope:

- Asset metadata table and local disk storage service.
- Challenge photo evidence multipart upload.
- Optional menu item photo upload and serving.
- File validation and configured size limit.

Acceptance:

- Photo challenge completion stores file and asset metadata and awards currency.
- Oversized/unsupported files are rejected.
- Menu item photo displays in participant menu if present.
- Stored files survive app restart with Compose volume/bind mount.

## Milestone 8: Goofy live metrics

Scope:

- Metrics SQL queries/API.
- Participant/admin metrics pages.
- Polling and empty states.

Acceptance:

- Metrics show richest/poorest, top challenge completer, drinks made, earliest/latest, biggest drinker, and most complicated order.
- Values update after challenge completion/order serving within polling interval.
- Empty/new session metrics do not error.

## Milestone 9: Event-day hardening

Scope:

- Error handling polish.
- Seed/sample data command or fixtures for local rehearsal.
- Basic logging.
- README with local run, bootstrap, migration, and event-day checklist.
- Manual smoke test script/checklist.

Acceptance:

- A fresh clone can run locally from README.
- Smoke test covers admin login, session open, participant join, challenge earn, order spend, queue serve, metrics.
- App can be restarted without losing database/assets.

## First vertical slice recommendation

The first meaningful vertical slice is Milestones 0-3: admin opens a session, guest joins, completes a challenge, and sees currency. This proves tenant/session scoping, auth, database access, frontend routing, and ledger model before building ordering complexity.

## Deferrals after MVP

- Individual admin accounts/OAuth.
- Social/duo challenge validation.
- Partiful import.
- Websocket/SSE live updates.
- S3 asset backend.
- Advanced menu add-on pricing.
- Background cleanup jobs.
