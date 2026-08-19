# Finalize HTTP API Contract

Type: grilling
Status: resolved
Blocked by: 01

## Question

What are the MVP HTTP API resources, request/response shapes, authorization rules, and transaction boundaries for guest, admin, and barista workflows?

## Decision

Expose a small JSON-first REST API under `/api`, with multipart only for photo uploads. Use three authorization contexts: public session lookup, participant token, and admin session cookie. Treat barista as an admin-mode surface for MVP, not a separate role.

## Auth contexts

- Public guest session: routes with `publicSlug` can reveal session name/state and allow join while session is `OPEN`.
- Participant: durable participant token identifies one participant in one session. Server stores token hash. Required for dashboard, challenges, ordering, and own orders.
- Admin/barista: HttpOnly cookie backed by `admin_sessions`. Required for tenant/session setup, queue management, admin adjustments, and metrics admin views.

## Response conventions

- JSON envelope is not required; return resource objects directly.
- Errors: `{ "error": { "code": "INSUFFICIENT_BALANCE", "message": "Not enough currency" } }`.
- Use HTTP statuses: `400` validation, `401` unauthenticated, `403` wrong context, `404`, `409` conflict, `422` domain rule violation.
- IDs are UUID strings.
- Times are ISO-8601 timestamps.

## Public and participant API

Participant-facing resources are session-scoped. Menu, challenges, orders, and metrics belong to the session; the participant token only determines the current participant's permissions and personalized fields.

### Get public session

`GET /api/public/sessions/{publicSlug}`

Returns session landing data:

```json
{
  "id": "uuid",
  "publicSlug": "cafe-2025",
  "name": "Cafe Contigo",
  "description": "...",
  "state": "OPEN"
}
```

### Join or resume participant

`POST /api/public/sessions/{publicSlug}/participants`

Request:

```json
{ "displayName": "Matai" }
```

Behavior:

- Normalize display name.
- If browser participant token matches an existing participant in the session, return it.
- Else if exact normalized name exists, resume that participant and rotate/store token.
- Else create participant if session is `OPEN`.

Response includes participant token delivery via cookie or JSON depending frontend choice; prefer HttpOnly-ish cookie if feasible, otherwise localStorage token.

```json
{
  "participant": { "id": "uuid", "displayName": "Matai", "joinedAt": "..." },
  "session": { "id": "uuid", "name": "Cafe Contigo", "state": "OPEN" }
}
```

### Participant dashboard

`GET /api/sessions/{sessionID}/me`

Returns current participant context:

```json
{
  "session": { "id": "uuid", "name": "Cafe Contigo", "state": "OPEN" },
  "participant": { "id": "uuid", "displayName": "Matai" },
  "balance": 12,
  "activeOrderCount": 1
}
```

### List challenges

`GET /api/sessions/{sessionID}/challenges`

Returns active challenges with completion state for current participant:

```json
[
  {
    "id": "uuid",
    "title": "Take a cat photo",
    "description": "...",
    "rewardAmount": 5,
    "evidenceType": "PHOTO",
    "repeatPolicy": "ONCE_PER_PARTICIPANT",
    "completed": false
  }
]
```

### Complete challenge

`POST /api/sessions/{sessionID}/challenges/{challengeID}/completions`

- Use JSON for no-photo/text-only evidence.
- Use multipart for photo evidence with fields `response` JSON and `photo` file.

Response:

```json
{
  "completion": { "id": "uuid", "completedAt": "..." },
  "ledgerEntry": { "id": "uuid", "amount": 5 },
  "balance": 17
}
```

Transaction: validate session/challenge/repeat policy, insert completion, asset link if any, and reward ledger entry together.

### List menu

`GET /api/sessions/{sessionID}/menu`

Returns available menu items:

```json
[
  {
    "id": "uuid",
    "name": "Latte",
    "description": "...",
    "priceAmount": 6,
    "category": "drinks",
    "optionSchema": {},
    "photoAssetID": "uuid"
  }
]
```

### Place order

`POST /api/sessions/{sessionID}/orders`

Request:

```json
{
  "items": [
    { "menuItemID": "uuid", "quantity": 1, "customizations": { "milk": "oat" } }
  ],
  "note": "less sweet"
}
```

Response:

```json
{
  "order": {
    "id": "uuid",
    "status": "PLACED",
    "totalAmount": 6,
    "queuePosition": 12,
    "placedAt": "..."
  },
  "balance": 11
}
```

Transaction: validate session open, menu availability, compute total from current prices, ensure balance, insert order/items, insert `ORDER_SPEND` ledger. Use serializable transaction or participant-scoped advisory lock to avoid double-spend.

### My orders

`GET /api/sessions/{sessionID}/orders/mine?active=true`

Returns participant orders with items and statuses for progress tracking.

### Public/session metrics

`GET /api/sessions/{sessionID}/metrics`

Returns goofy live metrics computed from SQL. Poll every few seconds.

## Admin API

### Login/logout

`POST /api/admin/login`

```json
{ "tenantSlug": "home", "passcode": "..." }
```

Sets admin cookie. Returns tenant context.

`POST /api/admin/logout`

Deletes admin session.

### Sessions

- `GET /api/admin/sessions`
- `POST /api/admin/sessions`
- `GET /api/admin/sessions/{sessionID}`
- `PATCH /api/admin/sessions/{sessionID}`
- `POST /api/admin/sessions/{sessionID}/open`
- `POST /api/admin/sessions/{sessionID}/close`

Create/update fields: `name`, `description`, `publicSlug`, optional times. State transitions are explicit endpoints.

### Challenges

- `GET /api/admin/sessions/{sessionID}/challenges`
- `POST /api/admin/sessions/{sessionID}/challenges`
- `PATCH /api/admin/sessions/{sessionID}/challenges/{challengeID}`
- `DELETE /api/admin/sessions/{sessionID}/challenges/{challengeID}` only if no completions; otherwise set inactive.

### Menu

- `GET /api/admin/sessions/{sessionID}/menu`
- `POST /api/admin/sessions/{sessionID}/menu`
- `PATCH /api/admin/sessions/{sessionID}/menu/{menuItemID}`
- `POST /api/admin/sessions/{sessionID}/menu/{menuItemID}/photo` multipart upload
- `DELETE /api/admin/sessions/{sessionID}/menu/{menuItemID}` only if no orders; otherwise set unavailable.

### Participants/admin tools

- `GET /api/admin/sessions/{sessionID}/participants` includes balances and order/challenge counts.
- `POST /api/admin/sessions/{sessionID}/participants/{participantID}/ledger-adjustments`

Adjustment request:

```json
{ "amount": 5, "note": "bonus beans" }
```

Transaction: insert `ADMIN_ADJUSTMENT` ledger entry only.

### Barista queue

- `GET /api/admin/sessions/{sessionID}/orders?status=active`
- `PATCH /api/admin/sessions/{sessionID}/orders/{orderID}/status`

Status request:

```json
{ "status": "IN_PROGRESS" }
```

Legal transitions:

- `PLACED -> IN_PROGRESS | CANCELLED`
- `IN_PROGRESS -> READY | CANCELLED`
- `READY -> SERVED | CANCELLED`
- no transitions out of `SERVED` or `CANCELLED` for MVP.

Cancellation does not auto-refund in MVP unless explicitly adding `refund: true`; default is manual admin adjustment.

### Admin metrics

`GET /api/admin/sessions/{sessionID}/metrics`

Same metric payload as participant route plus any admin-only operational numbers.

## Asset API

- `GET /api/assets/{assetID}/content`

Authorization depends on asset purpose/session:

- menu photos for public/open sessions are viewable to participants with session access;
- challenge evidence viewable to owner participant and admin; not broadly listed to guests by default.

## Polling expectations

- Participant dashboard/orders/metrics: 3-5 seconds while page visible.
- Barista queue: 2-3 seconds while page visible.
- Admin setup pages: refetch after mutations; no live polling required.
