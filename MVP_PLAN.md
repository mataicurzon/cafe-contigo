# Cafe Contigo MVP Implementation Plan

## Goal

Build a usable MVP for a home cafe event where guests join a session, complete challenges for fake currency, spend that currency on drinks, and where the host/barista can manage sessions, menu, challenges, participants, the drink queue, and goofy live metrics.

## Scope

### In scope

- Shared-passcode admin login.
- Tenant-aware data model, even though initial use is single-owner.
- Session lifecycle: draft/open/closed/archived.
- Public session join link/QR flow.
- Participant join/resume by display name and durable browser token.
- Challenges with self-reported completion and currency rewards.
- Append-only currency ledger.
- Menu items with flexible customization schema.
- Participant ordering with balance check.
- Barista drink queue with order status lifecycle.
- Admin participant tools, including manual currency adjustments.
- Participant photo upload through photo challenges, optional admin menu photos, and a session gallery of shared challenge photos.
- Live admin photo carousel and participant/admin single, selected, and full-session photo downloads.
- Durable local asset storage behind an interface that can support hosted storage later.
- SQL-computed goofy live metrics.
- Docker Compose local development with app, Postgres, and asset storage.

### Out of scope for MVP

- Billing/SaaS monetization.
- Individual admin accounts or OAuth.
- Partiful integration.
- Social graph/dynamic earning.
- Duo challenge validation.
- WebSockets/SSE.
- Standalone participant photo uploads outside challenge completions.
- Participant profile photos and video/GIF uploads.
- Hosted cloud photo storage, tracked separately in #111.
- Advanced menu add-on pricing.
- Background worker fleet.

## Architecture

- Backend: Go, `net/http`, chi router.
- Database: Postgres.
- DB access: pgx + sqlc.
- Migrations: Goose.
- Frontend: Vite + React + TypeScript.
- Routing/query: TanStack Router + TanStack Query.
- UI library: HeroUI, themed toward a warm, modern, mobile-friendly cafe style.
- Runtime: one Go app serves both `/api/*` and built frontend assets.
- Local dev: Docker Compose with app + Postgres + a durable local asset volume.
- Hosted deployment of photo assets requires the separate private object-storage work in #111. The Go app will continue to authenticate and proxy uploads and reads.

## Domain model summary

- Tenant owns sessions, admin auth, and assets.
- Session owns participants, challenges, menu, orders, ledger entries, and metrics.
- Participant is session-scoped and identified by display name plus durable browser token.
- Challenge is session configuration.
- Challenge completion is participant activity and creates a reward ledger entry.
- Currency balance is derived from append-only ledger entries.
- Menu item is session configuration and may include JSON option schema.
- Order snapshots menu item name/price and moves from `PLACED` to `IN_PROGRESS` to terminal `READY`, or to `CANCELLED` before it is ready.
- Asset metadata and challenge/menu links are stored in Postgres; original and preview objects are stored on local disk or in private object storage.
- Challenge photos are shared with authenticated session participants by default, with a clear notice before upload and admin hide controls. Menu photos stay out of the session gallery.

## API shape

Use JSON-first REST endpoints under `/api`; use multipart only for photo uploads.

### Public

- `GET /api/public/sessions/{publicSlug}`
- `POST /api/public/sessions/{publicSlug}/participants`

### Participant/session-scoped

- `GET /api/sessions/{sessionID}/me`
- `GET /api/sessions/{sessionID}/challenges`
- `POST /api/sessions/{sessionID}/challenges/{challengeID}/completions`
- `GET /api/sessions/{sessionID}/photos`
- `POST /api/sessions/{sessionID}/photos/downloads`
- `GET /api/sessions/{sessionID}/assets/{assetID}/preview`
- `GET /api/sessions/{sessionID}/assets/{assetID}/content`
- `GET /api/sessions/{sessionID}/menu`
- `POST /api/sessions/{sessionID}/orders`
- `GET /api/sessions/{sessionID}/orders/mine?active=true`
- `GET /api/sessions/{sessionID}/metrics`

### Admin/barista

- `POST /api/admin/login`
- `POST /api/admin/logout`
- `GET /api/admin/sessions`
- `POST /api/admin/sessions`
- `GET /api/admin/sessions/{sessionID}`
- `PATCH /api/admin/sessions/{sessionID}`
- `POST /api/admin/sessions/{sessionID}/open`
- `POST /api/admin/sessions/{sessionID}/close`
- `GET/POST /api/admin/sessions/{sessionID}/challenges`
- `PATCH/DELETE /api/admin/sessions/{sessionID}/challenges/{challengeID}`
- `GET/POST /api/admin/sessions/{sessionID}/menu`
- `PATCH/DELETE /api/admin/sessions/{sessionID}/menu/{menuItemID}`
- `POST /api/admin/sessions/{sessionID}/menu/{menuItemID}/photo`
- `GET /api/admin/sessions/{sessionID}/photos`
- `PATCH/DELETE /api/admin/sessions/{sessionID}/photos/{assetID}`
- `POST /api/admin/sessions/{sessionID}/photos/downloads`
- `GET /api/admin/sessions/{sessionID}/assets/{assetID}/preview`
- `GET /api/admin/sessions/{sessionID}/assets/{assetID}/content`
- `GET /api/admin/sessions/{sessionID}/participants`
- `POST /api/admin/sessions/{sessionID}/participants/{participantID}/ledger-adjustments`
- `GET /api/admin/sessions/{sessionID}/orders?status=active`
- `PATCH /api/admin/sessions/{sessionID}/orders/{orderID}/status`
- `GET /api/admin/sessions/{sessionID}/metrics`

### Assets

Photo bytes use session-scoped participant or admin routes above. The public session slug and raw storage key never grant access.

## Frontend route summary

### Participant

- `/s/$publicSlug`
- `/app/dashboard`
- `/app/challenges`
- `/app/challenges/$challengeId`
- `/app/photos`
- `/app/menu`
- `/app/menu/$menuItemId`
- `/app/orders`
- `/app/metrics`

Participant shell uses bottom navigation: Dashboard, Challenges, Menu, Orders, Metrics.

### Admin/barista

- `/admin/login`
- `/admin/sessions`
- `/admin/sessions/$sessionId`
- `/admin/sessions/$sessionId/menu`
- `/admin/sessions/$sessionId/challenges`
- `/admin/sessions/$sessionId/photos`
- `/admin/sessions/$sessionId/participants`
- `/admin/sessions/$sessionId/queue`
- `/admin/sessions/$sessionId/metrics`

## Configuration

Environment variables:

- `APP_ENV`
- `HTTP_ADDR`
- `PUBLIC_BASE_URL`
- `DATABASE_URL`
- `COOKIE_SECRET`
- `ADMIN_TENANT_SLUG`
- `ADMIN_TENANT_NAME`
- `ADMIN_PASSCODE`
- `ASSET_BACKEND` (`local`; `s3` is reserved for #111 and currently fails startup)
- `ASSET_LOCAL_DIR`
- `MAX_UPLOAD_BYTES`, default 40 MB
- `LOG_LEVEL`

## Implementation milestones

### Milestone 0: Repo foundation

Create the runnable project skeleton.

Acceptance:

- `docker compose up` starts app and Postgres.
- `GET /api/healthz` returns OK.
- Root path serves React shell.
- Goose migrations can run from documented command.

### Milestone 1: Tenant/admin bootstrap and session setup

Implement admin auth and session lifecycle.

Acceptance:

- Fresh local env bootstraps one tenant with hashed passcode.
- Admin can log in, create draft session, open it, and close it.
- Public session endpoint returns open session landing data.

### Milestone 2: Participant join + dashboard

Implement guest join/resume and dashboard context.

Acceptance:

- Guest opens public link, enters name, and reaches dashboard.
- Refresh/browser reopen resumes participant when token remains.
- Exact same display name resumes if token is lost.
- Duplicate exact name does not create second participant in one session.

### Milestone 3: Challenge earning

Implement challenge management and reward ledger flow.

Acceptance:

- Admin creates active one-shot challenge with reward.
- Participant completes it once and balance increases.
- Second completion of one-shot challenge is rejected.
- Admin participant list shows updated balance/challenge count.

### Milestone 4: Menu spending and orders

Implement menu and participant ordering.

Acceptance:

- Admin creates available menu item with price.
- Participant with enough currency places order and balance decreases.
- Participant without enough currency gets clear error and no order/spend ledger entry.
- Unavailable item cannot be ordered.
- Order snapshots item name/price.

### Milestone 5: Barista queue

Implement active order queue and status transitions.

Acceptance:

- New orders appear on queue after polling.
- Barista can move order `PLACED -> IN_PROGRESS -> READY`.
- Participant sees order status update by polling.
- Cancelled/ready orders leave active queue.

### Milestone 6: Admin tools and session operations

Implement participant tools and closed-session rules.

Acceptance:

- Admin can add/subtract participant currency through ledger entry.
- Closed session blocks joins, challenge completions, and new orders.
- Existing data remains readable after close.

### Milestone 7: Photo support

Implement challenge photo evidence, optional admin menu photos, and a retained session photo gallery. Participants upload photos only while completing `PHOTO` or `TEXT_AND_PHOTO` challenges, one photo per completion.

Acceptance:

- Photo challenge completion stores file and asset metadata and awards currency.
- Oversized/unsupported files are rejected.
- Menu item photo displays in participant menu if present.
- Stored files survive app restart with Compose volume/bind mount.
- Shared challenge photos appear in a live admin carousel and an authenticated participant gallery; admins can hide a photo without changing its completion or reward.
- Admins and authorized participants can download one, selected, or all permitted challenge photos after upload and after session close.

Hosted cloud photo storage is a separate follow-up (#111).

### Milestone 8: Goofy live metrics

Implement SQL-backed metrics API and UI.

The participant and admin endpoints return the same session-scoped payload defined in `DESIGN.md`. Balances include all signed ledger entries; the challenge leader counts accepted completions. Drinks made and biggest drinker count item quantities only after an order reaches `READY`. All ready menu items count as drinks for this MVP because category is editable and absent from order snapshots. The most complicated ready order scores saved item lines and customization choices, plus a nonblank-note bonus; quantity does not raise that score. Historical activity from inactive participants remains in the metrics.

Acceptance:

- Metrics show richest/poorest, top challenge completer, drinks made, earliest/latest, biggest drinker, most complicated order, total credits spent, and average drink-making time.
- Values update after challenge completion, ledger adjustment, or order readiness within the visible-page polling interval. Revoked completions and cancelled orders follow the documented rules.
- Empty/new sessions return zero drinks and null winners without errors; ties resolve deterministically.
- Authorized metrics reads continue after session close, with the same payload for participants and admins.

### Milestone 9: Event-day hardening

Polish operational readiness.

Acceptance:

- Fresh clone can run locally from README.
- Smoke test covers admin login, session open, participant join, challenge earn, order spend, queue serve, and metrics.
- App can be restarted without losing database/assets.
