# Finalize Frontend Routes and Workflows

Type: prototype
Status: resolved
Blocked by: 02

## Question

What are the MVP frontend routes, screens, navigation model, polling behavior, and key user flows for participant, admin, and barista use?

## Decision

Build one Vite React TypeScript SPA with TanStack Router, TanStack Query, and HeroUI as the component library. Keep participant routes mobile-first; keep admin/barista routes desktop/tablet-friendly but usable on mobile. Use polling/refetch, not websockets.

## Route map

### Public/participant routes

- `/s/$publicSlug`
  - Landing/join/resume page from QR code.
  - Shows session name/state and display name form.
- `/app`
  - Participant shell; requires participant auth/context.
  - Redirects to last joined session dashboard if token is valid.
- `/app/dashboard`
  - Balance, active order cards, quick links.
- `/app/challenges`
  - Challenge list with completion state and rewards.
- `/app/challenges/$challengeId`
  - Challenge details and completion form.
- `/app/menu`
  - Menu item list grouped by category.
- `/app/menu/$menuItemId`
  - Item customization/details, add to order.
- `/app/orders`
  - Current and recent participant orders.
- `/app/metrics`
  - Goofy live metrics.

Participant shell bottom navigation:

- Dashboard
- Challenges
- Menu
- Orders
- Metrics

### Admin/barista routes

- `/admin/login`
  - Tenant slug + passcode form.
- `/admin`
  - Admin shell; requires admin cookie.
- `/admin/sessions`
  - List/create sessions.
- `/admin/sessions/$sessionId`
  - Session overview with public link/QR, state controls, metrics summary.
- `/admin/sessions/$sessionId/menu`
  - CRUD menu items, availability toggles, optional photo upload.
- `/admin/sessions/$sessionId/challenges`
  - CRUD challenges, rewards, evidence type, active toggle.
- `/admin/sessions/$sessionId/participants`
  - Participants, balances, admin currency adjustment.
- `/admin/sessions/$sessionId/queue`
  - Barista queue board.
- `/admin/sessions/$sessionId/metrics`
  - Metrics view for host/post-session.

Admin shell navigation:

- Sessions
- Current session overview
- Menu
- Challenges
- Participants
- Queue
- Metrics

## Key participant workflows

### Join/resume

1. Guest scans QR and lands on `/s/$publicSlug`.
2. Frontend fetches public session.
3. If valid participant token already resumes, send user to `/app/dashboard`.
4. Otherwise guest enters display name.
5. API joins or resumes exact normalized name and stores participant token.
6. User lands on dashboard.

UX notes:

- Warn if session is not open.
- If exact-name resume occurs, say “Welcome back, {name}”.
- Keep display name editing out of MVP unless admin needs it.

### Complete challenge

1. User opens challenge list.
2. Completed one-shot challenges are disabled/marked done.
3. Details page renders text/photo fields based on `evidenceType`.
4. Submit completion.
5. Success screen/toast shows reward and updated balance.
6. Query invalidates dashboard, challenges, metrics.

### Place order

1. User opens menu.
2. Select item and customizations.
3. Submit order.
4. API rejects insufficient balance or unavailable item with friendly message.
5. Success screen shows queue position/status and updated balance.
6. Order appears in dashboard active order card and `/app/orders`.

For MVP, cart can be simple: either single-item order or a minimal cart. Prefer minimal cart if option schemas make it easy, but do not block vertical slice on a complex POS cart.

### Track order

- Dashboard and Orders page show status timeline: Placed → In progress → Ready → Served.
- Poll every 3-5 seconds while visible.

### View metrics

- Metrics page uses cards/lists, not complex charts.
- Poll every 5 seconds while visible.
- Empty states should be funny and clear.

## Key admin/barista workflows

### Setup session

1. Admin logs in.
2. Creates session in `DRAFT`.
3. Adds challenges and menu items.
4. Opens session.
5. Shares QR/public link.

### Operate barista queue

1. Barista opens queue page for current session.
2. Queue polls every 2-3 seconds.
3. Orders grouped by status columns or list sections: Placed, In Progress, Ready.
4. Each card shows participant, item snapshots, customizations, note, placed time, and queue position.
5. Buttons advance legal status transitions.
6. Served/cancelled orders leave active queue but remain visible via filter/history later if needed.

### Admin participant tools

1. Admin opens participants page.
2. Sees participant balance, challenge count, order count.
3. Adds/subtracts currency with required note.
4. Balance updates by invalidating queries.

### Session close/post view

- Closing session blocks new joins/challenge completions/orders.
- Metrics remain visible.
- Admin can still inspect queue/participants and make manual adjustments if needed.

## Query/polling policy

- TanStack Query owns server state.
- Mutations invalidate affected queries rather than manually patching everywhere.
- Poll only while tab/page visible.
- Suggested intervals:
  - participant me/dashboard: 5s
  - participant active orders: 3s
  - participant metrics: 5s
  - barista active queue: 2s
  - admin metrics: 5s
- Admin setup lists refetch after mutation, no constant polling.

## Component library and visual direction

Use HeroUI as the base component library. The target style is modern, polished, mobile-friendly, and light/warm rather than dark/minimal. Customize the theme toward a cafe/event feel: warm neutrals, coffee accents, rounded cards, large mobile tap targets, and playful metric cards.

HeroUI should cover common UI primitives:

- buttons
- cards
- inputs/textareas/selects
- modals/drawers
- tabs
- badges/chips
- tables/lists
- toasts/notifications

Avoid mixing in another full component framework unless HeroUI is clearly missing a primitive. Custom event-specific components are expected for the participant dashboard, drink queue cards, and goofy metrics.

## Component shape

- `ParticipantShell`, `AdminShell` layout components.
- `AuthBoundary` components for participant/admin.
- Feature folders: `features/session`, `features/challenges`, `features/menu`, `features/orders`, `features/metrics`, `features/admin`.
- Shared API client wraps fetch, error parsing, and auth token/cookie behavior.

## MVP UX constraints

- Mobile-first participant pages.
- Large barista queue controls for event-day use.
- Avoid elaborate custom design system; use HeroUI components plus simple reusable feature components.
- QR code can be generated client-side from `PUBLIC_BASE_URL + /s/{publicSlug}` or server-returned link.
