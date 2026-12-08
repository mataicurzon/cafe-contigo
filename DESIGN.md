# Cafe Contigo

## Abstract

This will be a web app that will be used the next time I host a cafe at home. 
The idea is to make people sign into it and complete challenges to get currency which they can then use to buy a drink from the barista. 
The system as a whole will also support the barista in drink queues.

Cafe contigo application will be a web based application that will provide a set of services:

1. "sign in" where you sign into the app to have an identifiable name
2. Challenges that you can complete
3. Currency that will be provided upon completion of challenges
4. Ordering menu and system to order drinks
5. Drink queue system for the barista
6. Live metrics

## High level design

There will be two client side portals. One for admin and session control. The other for user log in and engagement with the session. 

Both client will go to a backend which will have a persistence layer of Postgres.

### User client

This client will begin with a session log in page which will be accessible via QR code.
This will allow someone to log into a session with a unique name.
Upon logging in, the user will be prompted with their dashboard which will show the amount of curreny they have.
The footer bar will also have a section for challenges, a button for a menu and a section for metrics of that session.
User will be able to complete challenges to earn currency, then spend that currency on items in the menu.
The menu will be a full service food/beverage ordering POS.
The metrics will be for fun and will show session balances, challenge completions, arrival times, drinks made, biggest drinker, most complicated ready order, total credits spent, and average drink-making time. The exact MVP rules are in GetSessionMetrics below.
The vibe of the metrics is goofy funny.
This client will be browser based, not app based.

#### Challenges

As stated above, the challenges will be the way users will earn currency.
The goal of these challenges is to:
1. Spread out the barista load
2. Require people to interact with others they may not know as well.
3. Provide a sense of direction during the event.
4. Who doesn't love a soft competition?
A basic implementation of challenges will be a list of pre-created challenges associated with a session.
A user can open a challenge to see the details.
MVP will be no validation or integration between users for social challenges.
Expanded feature could allow two users to input each other's user id's in a field when completing challenges to track duo's and require an input for completing a challenge.

#### Menu

As stated above, a session will be pre populated with menu items.
These menu items will be viewable in a list following most recent UX for mobile based ordering.
The user client will be responsible for providing ordering items, customizable options per item, and the order processing.
The only check will be that there is enough currency at the moment of ordering. 

#### Metrics

There will be a visualization for the session metrics. See Session Metrics section below


#### Things to think about

Since this is browser based and not app based, there will be difficulties with users closing the app and reopening.
We will need to figure out how to make sure users can continue their session or log back into their session if they or their phone unloads the web app.

### Admin client

The admin client will be the other side of the UI.
This client will be responsible for session lifecycle (creation, start, stop, delete) and session management (menu, users, drink queue).
Pre session, the admin client will be mostly for management of a session and setting up the menu items, the challenges, the expected users (extended feature).
During the session, the admin UI will be mostly used to manage the drink order queueing system and admin tools.
Post session, the admin UI will be used to see metrics.

#### Sessions

A session is a high level concept that encompasses all other concepts.
The admin UI is where you can create sessions.
A session will have Challenges, Menu, Metrics, Users, Drinks Queue.
The admin UI is the single pane of glass for all sessions.
There will not be a user for the admin UI, so sessions will not be per user.
Unless I decide to do that, but it seems pointless tbh.

#### Drinks queue

As part of a session, there will be a drinks queue.
The drinks queue will accept user orders and display them for the barista.
The barista can manage the lifecycle of the drinks through the queue.

#### Menu

A menu will be associated with a session.
You can create a menu item pre session.
You can change the state of a menu item at any time (Available/Unavailable)

#### Session Metrics

MVP metrics cover richest and poorest participants, most accepted challenge completions, earliest and latest joins, drinks made, biggest drinker, most complicated ready order, total credits spent, and average drink-making time. The HTTP contract below defines the exact calculations. Social connections, coffee weight, cat photos, and caffeine estimates are ideas for later milestones.

#### Admin tools

1. Admin add or subtract currency from user
2. Admin start session
3. Admin end session
4. Admin edit menu item


## Additional ideas that may not happen

**Menu items have photos** which would be a cool visualization.

**Users have photos** which could be used in metrics.

**Upload photo** as part of challenge.
Take picture with Tigo/Smudge challenges?
We could farm cat photos.

**Order work request tracking** so users can see how many drinks are ahead of them.
If this is implemented it would be useful to add a tracker in the user client so users can easily keep track of the progress of their order.

**Dynamic earning** based on who you complete challenges with.
We would need to populate a graph of all social connections.
Completing a challenge with someone further steps away grants you more currency than someone closer to you on the familiarity graph.

**Integration with partiful?**
This is self explanatory.
If there is an integration point with Partiful, then we can utilize this the partiful event as the session and pre populate user lists and utilize that to populate familiarity graph.

## Deeper design

Below is the MVP API design. The API is JSON-first under `/api`; multipart is used only for photo uploads.

### Definitions

| Concept | Definition |
| --- | --- |
| Tenant | Owner/workspace boundary. A tenant owns sessions, admin auth, configuration, and uploaded assets. |
| Session | A cafe event containing participants, challenges, menu, orders, currency ledger entries, queue state, and metrics. |
| Admin | Host/barista operator using shared passcode auth for MVP. |
| Participant | A guest in a session, identified by display name plus durable browser token. |
| Challenge | A session task a participant can self-report as completed to earn currency. |
| Challenge completion | A participant's completion event for a challenge, optionally including text/photo evidence. |
| Currency | Fake session money. Balance is derived from append-only ledger entries. |
| Menu item | An orderable item in a session menu, optionally with JSON customization schema. |
| Order | A participant request for one or more menu items. |
| Drink queue | Barista workflow for moving orders through their lifecycle. |
| Asset | A tenant/session-owned uploaded file, stored separately from its metadata. |
| Challenge photo | Photo evidence attached to a challenge completion; shared with session participants unless an admin hides it. |
| Session photo gallery | The visible challenge photos for a session. Menu photos are separate. |

### API conventions

- IDs are UUID strings.
- Timestamps are ISO-8601 strings.
- Successful responses return resource objects directly, not a wrapper envelope.
- Error responses use:

```json
{
  "error": {
    "code": "INSUFFICIENT_BALANCE",
    "message": "Not enough currency"
  }
}
```

Common status codes:

| Status | Meaning |
| --- | --- |
| `400` | Invalid request shape or invalid field value. |
| `401` | Missing/invalid participant token or admin session. |
| `403` | Authenticated but not allowed for this tenant/session/resource. |
| `404` | Resource not found. |
| `409` | Conflict, such as duplicate participant name or invalid state transition. |
| `413` | Photo or request body exceeds the configured upload limit. |
| `415` | Photo format is unsupported or does not match its content. |
| `422` | Domain rule violation, such as insufficient balance or repeat challenge completion. |

### Authorization contexts

| Context | Used by | Notes |
| --- | --- | --- |
| Public session | Guest landing/join routes | Anyone with the public slug can see basic session landing data. |
| Participant | Guest app routes | Durable participant token identifies one participant in one session. |
| Admin/barista | Admin and queue routes | HttpOnly admin cookie backed by `admin_sessions`; barista is an admin-mode surface for MVP. |

Participant-facing resources are session-scoped. Menu, challenges, orders, and metrics belong to the session; the participant token personalizes the response and authorizes actions.

### Photo sharing and ownership

- Participants upload photos only as evidence for `PHOTO` or `TEXT_AND_PHOTO` challenges, one image per completion. There is no standalone participant upload route. Admin menu-photo upload is a separate purpose and never appears in the challenge-photo gallery.
- The challenge upload form clearly says that the image will be visible and downloadable by other authenticated participants in the session. A successful photo completion is shared by default. The live admin carousel and participant gallery include shared, non-hidden challenge photos only.
- The uploader can view their own evidence and an admin can view all evidence for their tenant/session, including hidden photos. An admin can hide or restore a challenge photo without changing its completion or reward. Hidden photos are absent from other participants' lists, content reads, and downloads. Deletion removes photo access for everyone while retaining the completion and ledger history.
- A public session slug or asset ID alone grants no photo access. Participant reads use the existing session cookie; admin reads use the tenant admin cookie. Every operation also checks the asset's tenant and session. Closing a session stops new guest completions but does not expire existing photo reads or downloads. Files remain until an explicit admin action; session closure is not deletion.
- The current join flow lets someone with the session link join while it is open, and lets someone with a saved participant cookie resume after close. This is an event-membership gate, not strong proof of identity. Shared gallery photos must be treated as visible to invitees who can join/resume; sensitive evidence should not be requested through a photo challenge without stronger authentication.

---

## Public API

### GetPublicSession

`GET /api/public/sessions/{publicSlug}`

Returns landing data for a public session link/QR.

**Auth**: public.

**Response**

| Field | Type | Description |
| --- | --- | --- |
| `id` | UUID | Session ID. |
| `publicSlug` | string | Public session slug. |
| `name` | string | Session name. |
| `description` | string | Session description. |
| `state` | string | `DRAFT`, `OPEN`, `CLOSED`, or `ARCHIVED`. |

Example:

```json
{
  "id": "00000000-0000-0000-0000-000000000000",
  "publicSlug": "cafe-2025",
  "name": "Cafe Contigo",
  "description": "Home cafe night",
  "state": "OPEN"
}
```

### JoinOrResumeParticipant

`POST /api/public/sessions/{publicSlug}/participants`

Creates or resumes a participant for an open session.

**Auth**: public, optional existing participant token.

**Request**

| Field | Required | Type | Description |
| --- | --- | --- | --- |
| `displayName` | yes | string | Guest display name. Normalized for session-scoped uniqueness. |

```json
{
  "displayName": "Matai"
}
```

**Response**

| Field | Type | Description |
| --- | --- | --- |
| `participant` | object | Participant identity. |
| `session` | object | Joined session summary. |

```json
{
  "participant": {
    "id": "00000000-0000-0000-0000-000000000001",
    "displayName": "Matai",
    "joinedAt": "2026-08-18T02:00:00Z"
  },
  "session": {
    "id": "00000000-0000-0000-0000-000000000000",
    "name": "Cafe Contigo",
    "state": "OPEN"
  }
}
```

**Behavior**

- If an existing participant token and normalized name match an active participant in the session, return that participant.
- Else if the normalized display name already exists, return `409 PARTICIPANT_NAME_TAKEN` without rotating the existing token.
- Else create a new participant if the session is `OPEN`.
- Closed sessions reject new joins.

Display names are trimmed, internal whitespace is collapsed, and the resulting
name is lowercased for session-scoped uniqueness. Returning browsers are asked
whether to continue as the saved participant. While open, they can instead join
with a different unused name. Lost cookies cannot be recovered by name alone.

Participant tokens are carried in a session-specific `cafe_participant_{sessionID}`
cookie with `Path=/api`, `HttpOnly`, `SameSite=Lax`, a 30-day max age, and
`Secure` in production. The join response never includes the raw token in JSON;
the database stores only its SHA-256 hash. The browser can retain cookies for
multiple sessions. Resuming by name rotates the token and invalidates the old
cookie for that participant; participant API routes, including `/me`, use the
cookie named for the requested session.

---

## Participant session API

### GetParticipantSessionContext

`GET /api/sessions/{sessionID}/me`

Returns the current participant context for a session.

**Auth**: participant token for the requested session.

**Response**

| Field | Type | Description |
| --- | --- | --- |
| `session` | object | Session summary. |
| `participant` | object | Current participant summary. |
| `balance` | integer | Current ledger-derived balance. |
| `activeOrderCount` | integer | Number of non-terminal orders. |
| `maxUploadBytes` | integer | Configured maximum photo file size for client guidance; the server enforces it on upload. |

```json
{
  "session": {
    "id": "00000000-0000-0000-0000-000000000000",
    "name": "Cafe Contigo",
    "state": "OPEN"
  },
  "participant": {
    "id": "00000000-0000-0000-0000-000000000001",
    "displayName": "Matai"
  },
  "balance": 12,
  "activeOrderCount": 1,
  "maxUploadBytes": 40000000
}
```

### ListSessionChallenges

`GET /api/sessions/{sessionID}/challenges`

Lists active session challenges, including current participant completion state.

**Auth**: participant token for the requested session.

**Response**

```json
[
  {
    "id": "00000000-0000-0000-0000-000000000010",
    "title": "Take a cat photo",
    "description": "Find Tigo or Smudge and take a photo.",
    "rewardAmount": 5,
    "evidenceType": "PHOTO",
    "repeatPolicy": "ONCE_PER_PARTICIPANT",
    "completed": false
  }
]
```

### CompleteChallenge

`POST /api/sessions/{sessionID}/challenges/{challengeID}/completions`

Self-reports a challenge completion and awards currency.

**Auth**: participant token for the requested session.

**Content types**

- `application/json` for `NONE` or `TEXT` evidence.
- `multipart/form-data` for photo evidence.

**JSON request**

| Field | Required | Type | Description |
| --- | --- | --- | --- |
| `response` | no | object | Flexible response payload, such as `{ "text": "..." }`. |

```json
{
  "response": {
    "text": "I introduced myself to someone new."
  }
}
```

**Multipart request**

| Field | Required | Type | Description |
| --- | --- | --- | --- |
| `response` | yes | JSON object string | `{}` for `PHOTO`; an object with nonblank `text` for `TEXT_AND_PHOTO`. |
| `photo` | yes | one file | Required for `PHOTO` or `TEXT_AND_PHOTO`; JPEG, PNG, or WebP up to `MAX_UPLOAD_BYTES` (40 MB by default). |

The mobile form offers camera capture and library selection, displays a preview, and explains that the photo is shared with the session before submission. The server detects the actual image format and rejects empty, malformed, mismatched, or oversized files; a client filename is metadata only. Multiple files and standalone participant uploads are not accepted. A device format outside JPEG/PNG/WebP needs a tested conversion path or a clear rejection in the picker.

Photo multipart requests require a client-generated `Idempotency-Key` that stays the same for retries of one submission. The key is unique per tenant/session/participant. A retry with the same key and request returns the original completion result without another reward; reusing a key with different text or photo returns `409`. The server records a digest of the normalized request to distinguish those cases. Existing JSON completion requests do not change.

For example, a `TEXT_AND_PHOTO` request can be sent as:

```sh
curl -X POST "${BASE_URL}/api/sessions/${SESSION_ID}/challenges/${CHALLENGE_ID}/completions" \
  -H "Idempotency-Key: ${SUBMISSION_ID}" \
  -b "cafe_participant_${SESSION_ID}=${PARTICIPANT_TOKEN}" \
  -F 'response={"text":"I completed the challenge"}' \
  -F 'photo=@photo.jpg;type=image/jpeg'
```

The server returns `201` for a new completion or matching retry, `400` for malformed multipart/response/key, `413` for a request over the configured limit, `415` for an unsupported or mismatched image type, `409` for conflicting key reuse or a closed session, and `422` for challenge rules such as a repeat of a one-shot challenge. A zero-reward photo completion has `ledgerEntry: null` and a saved unchanged balance.

**Response**

```json
{
  "completion": {
    "id": "00000000-0000-0000-0000-000000000020",
    "completedAt": "2026-08-18T02:15:00Z",
    "photoAssetID": "00000000-0000-0000-0000-000000000022"
  },
  "ledgerEntry": {
    "id": "00000000-0000-0000-0000-000000000021",
    "amount": 5
  },
  "balance": 17
}
```

**Transaction boundary**

Validate session/challenge/repeat policy and the photo before accepting a completion. Write the original and bounded preview under generated storage keys, then insert asset metadata, completion, photo link, idempotency record, and `CHALLENGE_REWARD` ledger entry in one database transaction. A failed database transaction triggers best-effort object deletion and orphan reporting; no completion or reward is committed without its asset metadata. If storage fails, no database write occurs. An idempotency retry returns the prior response.

For non-photo completions, `photoAssetID` is `null`. Image access uses the session-scoped asset routes below rather than a storage key or public bucket URL.

A challenge with `rewardAmount: 0` still records a completion. It inserts no ledger entry, returns `ledgerEntry: null`, and leaves the balance unchanged because ledger amounts cannot be zero.

### ListParticipantCompletionHistory

`GET /api/sessions/{sessionID}/challenges/completions/mine`

Returns the authenticated participant's accepted completions, newest first,
including completions of challenges later marked inactive. Each record has an
`id`, `challengeID`, current `challengeTitle`, `completedAt`, and `earnedAmount`
from its reward ledger entry (zero when no reward was awarded), plus a nullable
`photoAssetID` for the participant's own photo evidence. The read is
available after the session closes and never makes an inactive challenge
available for another completion.

**Auth**: participant token for the requested session.

**Response**: `200` with an array, or `[]` when there is no history.

### ListSessionMenu

`GET /api/sessions/{sessionID}/menu`

Lists available menu items for the participant.

**Auth**: participant token for the requested session.

**Response**

```json
[
  {
    "id": "00000000-0000-0000-0000-000000000030",
    "name": "Latte",
    "description": "Espresso with steamed milk.",
    "priceAmount": 6,
    "category": "drinks",
    "optionSchema": {
      "milk": ["whole", "oat", "almond"]
    },
    "photoAssetID": "00000000-0000-0000-0000-000000000031"
  }
]
```

### PlaceOrder

`POST /api/sessions/{sessionID}/orders`

Places an order and deducts currency.

**Auth**: participant token for the requested session.

**Request**

| Field | Required | Type | Description |
| --- | --- | --- | --- |
| `items` | yes | array | One or more order items. |
| `items[].menuItemID` | yes | UUID | Menu item being ordered. |
| `items[].quantity` | yes | integer | Quantity greater than zero. |
| `items[].customizations` | no | object | Selected options/customizations. |
| `note` | no | string | Optional order note. |

```json
{
  "items": [
    {
      "menuItemID": "00000000-0000-0000-0000-000000000030",
      "quantity": 1,
      "customizations": {
        "milk": "oat"
      }
    }
  ],
  "note": "less sweet"
}
```

**Response**

```json
{
  "order": {
    "id": "00000000-0000-0000-0000-000000000040",
    "status": "PLACED",
    "totalAmount": 6,
    "queuePosition": 12,
    "placedAt": "2026-08-18T02:20:00Z"
  },
  "balance": 11
}
```

**Transaction boundary**

Validate session is `OPEN`, validate menu item availability, compute total from current item prices, ensure participant balance, insert order and order items, and insert `ORDER_SPEND` ledger entry. Use serializable transaction/retry or participant-scoped advisory lock to prevent double-spend.

### ListMyOrders

`GET /api/sessions/{sessionID}/orders/mine?active=true`

Lists the current participant's orders.

**Auth**: participant token for the requested session.

**Query parameters**

| Parameter | Required | Type | Description |
| --- | --- | --- | --- |
| `active` | no | boolean | If true, return only `PLACED` and `IN_PROGRESS` orders. |

**Response**

```json
[
  {
    "id": "00000000-0000-0000-0000-000000000040",
    "status": "IN_PROGRESS",
    "totalAmount": 6,
    "queuePosition": 12,
    "placedAt": "2026-08-18T02:20:00Z",
    "items": [
      {
        "menuItemName": "Latte",
        "unitPriceAmount": 6,
        "quantity": 1,
        "customizations": {
          "milk": "oat"
        }
      }
    ]
  }
]
```

### GetSessionMetrics

`GET /api/sessions/{sessionID}/metrics`

Returns session-scoped live metrics computed from persisted data. Every query is scoped by tenant and session. The response has the same shape for participants and admins.

**Auth**: participant token for the requested session.

**Metric rules**

| Field | Calculation | No qualifying rows |
| --- | --- | --- |
| `richestParticipant`, `poorestParticipant` | Consider every participant in the session, including inactive participants. Each balance is the sum of that participant's signed currency ledger entries, or zero if they have none. Include challenge rewards, order spends and refunds, and admin adjustments as recorded. Choose the highest or lowest balance. | `null` if the session has no participants. |
| `topChallengeCompleter` | Count each `ACCEPTED` challenge completion per participant, including repeatable completions and completions of challenges later made inactive. Exclude `REVOKED` completions. | `null` if there are no accepted completions. |
| `totalCreditsSpent` | Sum the magnitudes of `ORDER_SPEND` ledger entries, including inactive participants and orders later cancelled. This is gross historical spend: rewards, adjustments, and refunds do not contribute or reduce it. | `0`. |
| `averageDrinkMakeSeconds` | For `READY` orders with a known `ready_at >= placed_at`, average elapsed seconds from placement to ready, weighted by saved item quantity. Each unit in an order shares its elapsed time, including queue wait. Exclude incomplete/cancelled orders and missing or negative timings. | `null`. |
| `drinksMade` | Sum `order_items.quantity` for orders in terminal `READY` status. Exclude `PLACED`, `IN_PROGRESS`, and `CANCELLED` orders. | `0`. |
| `earliestParticipant`, `latestParticipant` | Select the minimum or maximum original `participants.joined_at`, including inactive participants. Resuming a session does not change join time. | `null` if the session has no participants. |
| `biggestDrinker` | Sum `order_items.quantity` in `READY` orders per participant and select the highest total. | `null` if nobody has a ready item. |
| `mostComplicatedOrder` | Consider `READY` orders. Score each order as the number of saved order-item lines, plus the number of saved customization choices across those lines, plus one when `orders.note` is nonblank. Item quantity does not increase complexity. Select the highest score. | `null` if there are no ready orders. |

For this MVP, every ready menu-item unit counts as a drink in `drinksMade` and `biggestDrinker`. Menu `category` is a free-form, editable display group and is not saved on order items. Filtering by its current value would change historical counts after a menu edit. The same item-unit rule applies to average drink-making time. Legacy completed orders without timestamps still count as drinks made but do not contribute to the average; no timestamps are inferred or backfilled. Reliable food-versus-drink reporting would require an immutable item type on each order snapshot.

Break participant metric ties by `participants.joined_at` ascending, then participant UUID ascending. For latest join, sort join time descending and UUID ascending when times match. Break complexity-score ties by `orders.placed_at` ascending, then order UUID ascending. A single participant can be both richest and poorest, or both earliest and latest. Display names use the participant's current name; order summaries use saved order-item names and customizations.

The most complicated order summary is plain text generated from saved item names and quantities, the number of customization choices, and whether a note exists. Do not include note text or customization values. Keep it at most 160 Unicode characters, including any truncation marker, and escape it when rendered. For example, `1× Latte · 3 choices · special note` has a score of 5: one item line, three choices, and a note. The summary is not taken from the mutable menu item.

All ten keys are always present. `totalCreditsSpent`, `drinksMade`, `balance`, `count`, `drinkCount`, and `score` are JSON integers. `averageDrinkMakeSeconds` is a JSON number (fractional seconds allowed) or explicit `null`; a measured zero is `0`, not `null`. The dashboards round the duration to the nearest second for display. Winner fields are either an object with the fields shown below or explicit JSON `null`; they are never omitted. Join timestamps use ISO-8601 strings. A newly created session returns HTTP 200 and the empty payload below to an authorized admin.

Inactive participants remain in historical aggregates, although deactivation revokes their own access token. A `REVOKED` completion stops contributing to the completion count; its reward remains in the append-only ledger unless a separate compensating entry is posted. A `CANCELLED` order contributes no drinks, but its spend remains in the ledger unless refunded. Authorized metrics reads remain available after a session closes.

**Populated response**

```json
{
  "richestParticipant": { "displayName": "Matai", "balance": 17 },
  "poorestParticipant": { "displayName": "Alex", "balance": 0 },
  "topChallengeCompleter": { "displayName": "Sarah", "count": 4 },
  "drinksMade": 12,
  "totalCreditsSpent": 24,
  "averageDrinkMakeSeconds": 125.4,
  "earliestParticipant": { "displayName": "Nina", "joinedAt": "2026-08-18T02:00:00Z" },
  "latestParticipant": { "displayName": "Tom", "joinedAt": "2026-08-18T02:45:00Z" },
  "biggestDrinker": { "displayName": "Matai", "drinkCount": 3 },
  "mostComplicatedOrder": {
    "participantDisplayName": "Alex",
    "score": 5,
    "summary": "1× Latte · 3 choices · special note"
  }
}
```

**Empty-session response**

```json
{
  "richestParticipant": null,
  "poorestParticipant": null,
  "topChallengeCompleter": null,
  "drinksMade": 0,
  "totalCreditsSpent": 0,
  "averageDrinkMakeSeconds": null,
  "earliestParticipant": null,
  "latestParticipant": null,
  "biggestDrinker": null,
  "mostComplicatedOrder": null
}
```

For a joined but idle session, richest and poorest both name a zero-balance participant, and earliest and latest use joined participants; the challenge and order winners remain `null`. The SQL and API checks must also cover tied winners, ledger adjustments, accepted versus revoked completions, ready versus cancelled orders, inactive participants, and cross-session or cross-tenant data.

---

## Admin API

### AdminLogin

`POST /api/admin/login`

Authenticates an admin using tenant slug and shared passcode.

**Auth**: public.

**Request**

| Field | Required | Type | Description |
| --- | --- | --- | --- |
| `tenantSlug` | yes | string | Tenant slug. |
| `passcode` | yes | string | Shared admin passcode. |

```json
{
  "tenantSlug": "home",
  "passcode": "secret"
}
```

**Response**

Sets an HttpOnly admin session cookie.

```json
{
  "tenant": {
    "id": "00000000-0000-0000-0000-000000000100",
    "slug": "home",
    "name": "Home Cafe"
  }
}
```

### AdminLogout

`POST /api/admin/logout`

Deletes the current admin session.

**Auth**: admin cookie.

**Response**: `204 No Content`.

### ListAdminSessions

`GET /api/admin/sessions`

Lists sessions for the admin tenant.

**Auth**: admin cookie.

**Response**

```json
[
  {
    "id": "00000000-0000-0000-0000-000000000000",
    "name": "Cafe Contigo",
    "description": "Home cafe night",
    "publicSlug": "cafe-2025",
    "state": "OPEN",
    "startsAt": null,
    "endsAt": null
  }
]
```

### CreateAdminSession

`POST /api/admin/sessions`

Creates a draft session.

**Auth**: admin cookie.

**Request**

| Field | Required | Type | Description |
| --- | --- | --- | --- |
| `name` | yes | string | Session name. |
| `description` | no | string | Optional description. |
| `publicSlug` | yes | string | Public join slug. |
| `startsAt` | no | timestamp | Optional planned start time. |
| `endsAt` | no | timestamp | Optional planned end time. |

```json
{
  "name": "Cafe Contigo",
  "description": "Home cafe night",
  "publicSlug": "cafe-2025"
}
```

**Response**: created session object.

### GetAdminSession

`GET /api/admin/sessions/{sessionID}`

Returns full admin session details.

**Auth**: admin cookie for the session's tenant.

### UpdateAdminSession

`PATCH /api/admin/sessions/{sessionID}`

Updates editable session fields.

**Auth**: admin cookie for the session's tenant.

**Request**

```json
{
  "name": "Cafe Contigo 2025",
  "description": "Updated description",
  "publicSlug": "cafe-2025"
}
```

**Response**: updated session object.

### OpenAdminSession

`POST /api/admin/sessions/{sessionID}/open`

Transitions a draft/closed session to `OPEN`.

**Auth**: admin cookie.

**Response**: updated session object.

### CloseAdminSession

`POST /api/admin/sessions/{sessionID}/close`

Transitions an open session to `CLOSED`.

**Auth**: admin cookie.

**Response**: updated session object.

---

## Admin challenge API

### ListAdminChallenges

`GET /api/admin/sessions/{sessionID}/challenges`

Lists challenges for a session, including deactivated ones. Deleted challenges
are omitted even when their records are retained for completion history.

**Auth**: admin cookie.

### CreateAdminChallenge

`POST /api/admin/sessions/{sessionID}/challenges`

**Request**

| Field | Required | Type | Description |
| --- | --- | --- | --- |
| `title` | yes | string | Challenge title. |
| `description` | no | string | Challenge details. |
| `rewardAmount` | yes | integer | Non-negative reward. |
| `evidenceType` | yes | string | `NONE`, `TEXT`, `PHOTO`, or `TEXT_AND_PHOTO`. |
| `repeatPolicy` | yes | string | `ONCE_PER_PARTICIPANT` or `REPEATABLE`. |
| `sortOrder` | no | integer | Display order. |
| `isActive` | no | boolean | Defaults to true. |

```json
{
  "title": "Take a cat photo",
  "description": "Find Tigo or Smudge and take a photo.",
  "rewardAmount": 5,
  "evidenceType": "PHOTO",
  "repeatPolicy": "ONCE_PER_PARTICIPANT",
  "sortOrder": 10,
  "isActive": true
}
```

**Response**: created challenge object.

### UpdateAdminChallenge

`PATCH /api/admin/sessions/{sessionID}/challenges/{challengeID}`

Updates challenge fields.

**Auth**: admin cookie.

**Response**: updated challenge object.

### DeleteAdminChallenge

`DELETE /api/admin/sessions/{sessionID}/challenges/{challengeID}`

Hard deletes only if no completions exist; otherwise marks inactive and records
deletion. Retained deleted challenges are omitted from the admin and guest setup
lists, while existing completion history remains readable.

**Auth**: admin cookie.

**Response**: `204 No Content` or updated inactive challenge object.

---

## Admin menu API

### ListAdminMenu

`GET /api/admin/sessions/{sessionID}/menu`

Lists all menu items for a session, including unavailable ones.

**Auth**: admin cookie.

### CreateAdminMenuItem

`POST /api/admin/sessions/{sessionID}/menu`

**Request**

| Field | Required | Type | Description |
| --- | --- | --- | --- |
| `name` | yes | string | Menu item name. |
| `description` | no | string | Item description. |
| `priceAmount` | yes | integer | Non-negative price. |
| `category` | no | string | Defaults to `drinks`. |
| `isAvailable` | no | boolean | Defaults to true. |
| `sortOrder` | no | integer | Display order. |
| `optionSchema` | no | object | Flexible customization schema. |

```json
{
  "name": "Latte",
  "description": "Espresso with steamed milk.",
  "priceAmount": 6,
  "category": "drinks",
  "isAvailable": true,
  "sortOrder": 10,
  "optionSchema": {
    "milk": ["whole", "oat", "almond"]
  }
}
```

**Response**: created menu item object.

### UpdateAdminMenuItem

`PATCH /api/admin/sessions/{sessionID}/menu/{menuItemID}`

Updates menu item fields, including availability.

**Auth**: admin cookie.

**Response**: updated menu item object.

### UploadAdminMenuItemPhoto

`POST /api/admin/sessions/{sessionID}/menu/{menuItemID}/photo`

Uploads/replaces the menu item photo.

**Auth**: admin cookie.

**Content type**: `multipart/form-data`.

| Field | Required | Type | Description |
| --- | --- | --- | --- |
| `photo` | yes | file | JPEG, PNG, or WebP up to configured max size. Default max is 40 MB. |

**Response**

```json
{
  "asset": {
    "id": "00000000-0000-0000-0000-000000000031",
    "contentType": "image/jpeg",
    "byteSize": 1234567
  },
  "menuItem": {
    "id": "00000000-0000-0000-0000-000000000030",
    "photoAssetID": "00000000-0000-0000-0000-000000000031"
  }
}
```

The upload accepts exactly one `photo` part. Menu responses include nullable
`photoAssetID`. Admin and guest menu views use their session-scoped protected
asset preview route; menu photos do not appear in the shared challenge gallery.
Replacing a photo soft-deletes the previous asset and removes its stored
renditions after the database swap commits.

### RemoveAdminMenuItemPhoto

`DELETE /api/admin/sessions/{sessionID}/menu/{menuItemID}/photo`

Removes the current menu photo, if any. The menu item remains. The operation
returns `200` with the updated menu item and `photoAssetID: null`; repeating it
has the same result. Removal soft-deletes the prior asset and deletes its
stored renditions after the database update commits.

**Auth**: admin cookie.

### DeleteAdminMenuItem

`DELETE /api/admin/sessions/{sessionID}/menu/{menuItemID}`

Hard deletes only if no orders reference it; otherwise marks unavailable.

**Auth**: admin cookie.

**Response**: `204 No Content` or updated unavailable menu item object.

---

## Admin participants and ledger API

### CreateAdminParticipant

`POST /api/admin/sessions/{sessionID}/participants`

Creates a participant in an `OPEN` session with `{ "displayName": "Alex" }`.
The name follows the same normalization and per-session uniqueness rules as a
guest join. The participant has no browser token until they enter the public
session link with that name. Returns `201` with the participant record.

### RenameAdminParticipant

`PATCH /api/admin/sessions/{sessionID}/participants/{participantID}`

Corrects the display name with `{ "displayName": "Alex Doe" }` while keeping
the participant ID, token, balance, orders, and challenge history. This is
available in open and closed sessions. Returns `200` with the participant record.

### DeactivateAdminParticipant / ReactivateAdminParticipant

`POST /api/admin/sessions/{sessionID}/participants/{participantID}/deactivate`

`POST /api/admin/sessions/{sessionID}/participants/{participantID}/reactivate`

These transitions are available in open and closed sessions. Deactivation
revokes the participant token and blocks participant access, challenge
completion, and new orders. Reactivation leaves the token empty; name-only login cannot restore access.
The guest must join with a new unused name. Both retain all historical
data and return `200` with the participant record. Repeating a transition
returns `409`.

### ListAdminParticipants

`GET /api/admin/sessions/{sessionID}/participants`

Lists participants with balances and activity counts.

**Auth**: admin cookie.

**Response**

```json
[
  {
    "id": "00000000-0000-0000-0000-000000000001",
    "displayName": "Matai",
    "isActive": true,
    "balance": 17,
    "challengeCompletionCount": 3,
    "orderCount": 1,
    "joinedAt": "2026-08-18T02:00:00Z",
    "lastSeenAt": "2026-08-18T02:30:00Z"
  }
]
```

### CreateAdminLedgerAdjustment

`POST /api/admin/sessions/{sessionID}/participants/{participantID}/ledger-adjustments`

Adds or subtracts participant currency by inserting an admin adjustment ledger entry.
The amount must fit a signed 32-bit integer, and the note must contain non-whitespace text.
Adjustments are allowed while a session is open or closed, including for inactive participants.
A debit that would make the balance negative is rejected without writing a ledger entry.

**Auth**: admin cookie.

**Request**

| Field | Required | Type | Description |
| --- | --- | --- | --- |
| `amount` | yes | integer | Positive or negative non-zero amount. |
| `note` | yes | string | Admin reason for adjustment. |

```json
{
  "amount": 5,
  "note": "bonus beans"
}
```

**Response**

```json
{
  "ledgerEntry": {
    "id": "00000000-0000-0000-0000-000000000050",
    "amount": 5,
    "reason": "ADMIN_ADJUSTMENT",
    "note": "bonus beans",
    "createdAt": "2026-08-18T02:30:00Z"
  },
  "balance": 22
}
```

### ListAdminParticipantLedger

`GET /api/admin/sessions/{sessionID}/participants/{participantID}/ledger-adjustments`

Returns all ledger entries for one participant in newest-first order, including
challenge rewards, order spends, refunds, and signed admin adjustments. The
`note` is the saved admin reason for an adjustment and is empty for other entry
types. History remains readable when the participant is inactive or the session
is closed.

**Auth**: admin cookie. A participant in another tenant or session returns `404`.

**Response**

```json
[
  {
    "id": "00000000-0000-0000-0000-000000000050",
    "amount": -2,
    "reason": "ADMIN_ADJUSTMENT",
    "note": "corrected duplicate reward",
    "createdAt": "2026-08-18T02:30:00Z"
  }
]
```

### ListAdminParticipantChallengeResponses

`GET /api/admin/sessions/{sessionID}/participants/{participantID}/challenge-responses`
requires the tenant's admin cookie. The function
`ListAdminParticipantChallengeResponses(ctx, tenantID, sessionID, participantID)`
validates both IDs and verifies that the session and participant belong to the
authenticated tenant before reading responses. It returns `400` for malformed
IDs, `401` without admin authentication, and `404` for missing or out-of-scope
records. Successful responses use `Cache-Control: private, no-store`.

The result is an array grouped by completed challenge, ordered by challenge
sort order, creation time, and ID. Only accepted completions count. A participant
with no completions gets `[]`; challenges they have never completed are omitted.
For a challenge without evidence, only its metadata and completion count are
returned:

```json
[
  {
    "challengeID": "11111111-1111-1111-1111-111111111111",
    "challengeTitle": "Help clean up",
    "evidenceType": "NONE",
    "completionCount": 3
  },
  {
    "challengeID": "22222222-2222-2222-2222-222222222222",
    "challengeTitle": "Meet someone new",
    "evidenceType": "TEXT",
    "completionCount": 1,
    "responses": [
      {
        "id": "33333333-3333-3333-3333-333333333333",
        "completedAt": "2026-09-25T02:00:00Z",
        "response": { "text": "I met Blair." },
        "photoAssetID": null
      }
    ]
  }
]
```

Evidence responses are ordered newest first, with completion ID breaking ties.
Each includes the stored response object and a photo asset ID when available.
Photos use the existing authenticated admin asset preview/content routes.
Hidden photos remain viewable by admins with `photoHidden: true`; deleted photos
return `photoAssetID: null` and `photoUnavailable: true`. Their text and completion
counts remain available. Inactive/deleted challenges, inactive participants,
and closed/archived sessions retain readable history. Challenge titles and
evidence types reflect current configuration; evidence submitted before a later
change to `NONE` is still returned rather than hidden by that configuration edit.
This read requires no schema migration and does not change rewards or balances.

---

## Admin/barista order API

### ListAdminOrders

`GET /api/admin/sessions/{sessionID}/orders?status=active`

Lists session orders for the queue.

**Auth**: admin cookie.

**Query parameters**

| Parameter | Required | Type | Description |
| --- | --- | --- | --- |
| `status` | no | string | Use `active` for `PLACED` and `IN_PROGRESS`, or pass a specific order status. `READY` is terminal. |

**Response**

```json
[
  {
    "id": "00000000-0000-0000-0000-000000000040",
    "participant": {
      "id": "00000000-0000-0000-0000-000000000001",
      "displayName": "Matai"
    },
    "status": "PLACED",
    "totalAmount": 6,
    "queuePosition": 12,
    "placedAt": "2026-08-18T02:20:00Z",
    "inProgressAt": null,
    "readyAt": null,
    "cancelledAt": null,
    "updatedAt": "2026-08-18T02:20:00Z",
    "note": "less sweet",
    "items": [
      {
        "menuItemName": "Latte",
        "quantity": 1,
        "customizations": {
          "milk": "oat"
        }
      }
    ]
  }
]
```

### UpdateAdminOrderStatus

`PATCH /api/admin/sessions/{sessionID}/orders/{orderID}/status`

Moves an order through the queue lifecycle.

**Auth**: admin cookie.

**Request**

| Field | Required | Type | Description |
| --- | --- | --- | --- |
| `status` | yes | string | Target status. |
| `refund` | no | boolean | `true` is rejected. Cancellation does not refund in MVP. |

```json
{
  "status": "IN_PROGRESS"
}
```

**Legal transitions**

- `PLACED -> IN_PROGRESS | CANCELLED`
- `IN_PROGRESS -> READY | CANCELLED`
- no transitions out of `READY` or `CANCELLED` for MVP.

Migration 5 maps any legacy `SERVED` orders to `READY`; new orders cannot enter `SERVED`.

**Response**: updated order object.

---

## Admin metrics API

### GetAdminSessionMetrics

`GET /api/admin/sessions/{sessionID}/metrics`

Returns exactly the same metric payload and empty-state behavior as `GetSessionMetrics` for the requested session. Admin-only operational metrics, if added later, require a separate contract change.

**Auth**: admin cookie.

---

## Asset API

### Asset model and storage

An `assets` row records `id`, `tenant_id`, `session_id`, `purpose` (`CHALLENGE_EVIDENCE` or `MENU_PHOTO`), nullable `participant_id`, verified content type, byte size, original filename as metadata, original/preview storage keys, creation time, and nullable `hidden_at`/`deleted_at`. `challenge_completions.photo_asset_id` links at most one image to its completion; `menu_items.photo_asset_id` points to the current menu photo. Tenant/session ownership is enforced by scoped foreign keys and queries. An asset is inserted as attached metadata in the same database transaction as its completion or menu link. Photo visibility is independent of completion status and currency history.

The storage seam provides `Put`, `Open`, and `Delete` for opaque keys and byte streams. It does not make public URLs or decide who can read an asset. The app generates an asset ID and immutable keys such as `tenants/{tenantID}/sessions/{sessionID}/assets/{assetID}/original` and `/preview`; client filenames never enter a path. Local disk uses `ASSET_LOCAL_DIR` on a durable Compose volume. A private S3-compatible bucket uses the same keys for a hosted app. The Go app authenticates and proxies reads/downloads and uploads for both backends, so the browser does not need bucket credentials or bucket CORS. The selected host must be checked against the 40 MB upload limit and expected request duration before deployment.

`ASSET_BACKEND` selects `local` or `s3`. Hosted credentials come from the deployment environment or workload identity, never from Postgres or committed files; the bucket is private. A local-to-cloud move copies objects without changing their keys, verifies bytes/metadata against Postgres, switches the backend only after verification, and keeps the local copy until a restore check succeeds. The S3-compatible adapter must test the specific object operations it uses against the chosen provider.

A bounded, browser-ready preview is produced for every successful photo upload; list/carousel views use previews rather than full originals. Preview generation must respect image orientation and not depend on client-provided MIME type. Replacing a menu photo changes its link without changing historical records. Failed database transactions trigger best-effort deletion of staged objects. An orphan report/cleanup path reconciles objects left by crashes or failed deletes. Closing a session never deletes objects; explicit deletion and any future session deletion must account for both Postgres rows and stored objects. Backups and restore checks cover both stores together.

### ListSessionPhotos

`GET /api/sessions/{sessionID}/photos?limit=30&cursor={opaqueCursor}`

`GET /api/admin/sessions/{sessionID}/photos?limit=30&cursor={opaqueCursor}`

Lists challenge photos newest first using `(created_at, id)` keyset pagination. The participant list contains only shared, non-hidden, non-deleted evidence. The admin list may include hidden evidence for moderation; the live carousel filters it out. The cursor is opaque and the response includes `items` and nullable `nextCursor`. Each item includes asset/completion/challenge IDs, challenge title, uploader display name, creation time, `hidden` for admin, and session-scoped preview/content URLs. New uploads appear on a fresh first page; paging older rows does not duplicate them.

```json
{
  "items": [
    {
      "assetID": "00000000-0000-0000-0000-000000000022",
      "completionID": "00000000-0000-0000-0000-000000000020",
      "challengeID": "00000000-0000-0000-0000-000000000010",
      "challengeTitle": "Take a cat photo",
      "uploadedBy": "Matai",
      "createdAt": "2026-08-18T02:15:00Z",
      "previewURL": "/api/sessions/{sessionID}/assets/{assetID}/preview",
      "contentURL": "/api/sessions/{sessionID}/assets/{assetID}/content"
    }
  ],
  "nextCursor": null
}
```

The response URLs contain actual session and asset IDs; placeholders above show their shape. The admin response adds `hidden` to each item and uses admin URLs. `visible=1` on the admin route returns only non-hidden, non-deleted challenge photos for the live carousel; the default admin route includes hidden photos for moderation. Menu photos never appear. Limit defaults to 30 with a documented maximum of 100; malformed cursors or limits return `400`. Cursors bind to the session and feed view (participant, admin, or admin visible), so a cursor from one view cannot be used in another. `nextCursor` is null after the final page. A fresh first-page read shows newly completed photos without disturbing older-page traversal.

**Auth**: participant token for this session or admin cookie for the tenant, according to route. Reads remain available after session close.

### GetAssetPreview / GetAssetContent

`GET /api/sessions/{sessionID}/assets/{assetID}/preview`

`GET /api/sessions/{sessionID}/assets/{assetID}/content[?download=1]`

Admin routes use the same suffix under `/api/admin/sessions/{sessionID}`. The content endpoint serves the original inline or as an attachment when `download=1`; preview serves the bounded rendition inline. Responses use verified `Content-Type`, safe `Content-Disposition`, `X-Content-Type-Options: nosniff`, and private cache policy. The current global `/api/assets/{assetID}/content` placeholder is replaced by these session-scoped routes.

| Asset purpose/state | Participant access | Admin access |
| --- | --- | --- |
| Current `MENU_PHOTO` | Read while the menu item is visible to that participant. Never listed in the session photo gallery. | Read for the admin's tenant/session. |
| Shared `CHALLENGE_EVIDENCE` | Read by an authenticated participant in that session. | Read for the admin's tenant/session. |
| Hidden `CHALLENGE_EVIDENCE` | Only its uploader may read it through their completion history; no guest gallery/export access. | Read for moderation; excluded from the live carousel. |
| Deleted asset | No content access; completion/reward metadata remains. | No content access; metadata can remain for audit/cleanup. |

An invalid, cross-session, cross-tenant, hidden, or deleted asset ID is returned as `404` to callers without access, so its existence is not disclosed. Missing/invalid credentials return `401`. Storage failure after successful authorization returns a server error and is logged for reconciliation.

### DownloadSessionPhotos

`POST /api/sessions/{sessionID}/photos/downloads`

`POST /api/admin/sessions/{sessionID}/photos/downloads`

The JSON body contains exactly one of `{ "assetIDs": ["..."] }` or `{ "all": true }`. Selected IDs are deduplicated and all must belong to the authorized challenge-photo set in this session; a foreign or inaccessible ID fails the request rather than silently disappearing. `all: true` resolves the full permitted set on the server, including hidden photos for admin only. No menu photos enter these archives. A single original can also use the content route with `download=1`.

The response is a streamed `application/zip` attachment with deterministic, path-safe, collision-free entry names. The server resolves/authorizes the full set and checks object availability before response headers; a later read failure aborts the transfer and is logged rather than completing a corrupt archive as successful. An empty permitted set returns a valid empty ZIP. Exports remain available after session close. An export is limited to 5,000 photos or 8 GiB of original bytes; larger requests return `413` before ZIP headers. The UI can select individual images, a page range, or the full set without sending thousands of IDs.

### ModerateSessionPhoto

`PATCH /api/admin/sessions/{sessionID}/photos/{assetID}` with `{ "hidden": true|false }` hides or restores challenge evidence from other guests' content access, the shared gallery, guest exports, and the live carousel without changing completion or reward records. The uploader retains direct access to their hidden photo. `DELETE` on the same route marks the photo deleted and removes its objects after the metadata change; its `cleanupPending` response field reports failed object cleanup, and repeating the request retries it. Only the tenant admin may moderate, including after close. Menu-photo replacement/removal uses its admin menu route instead. The local asset audit compares every undeleted asset key across the database with the whole volume, reports missing and unreferenced objects by age, and deletes old unreferenced objects only with an explicit operator flag while uploads are stopped.

---

## Polling expectations

- Participant dashboard/session context: every 5 seconds while visible.
- Participant active orders: every 3 seconds while visible.
- Participant metrics: every 5 seconds while visible.
- Barista active queue: every 2 seconds while visible.
- Admin setup pages: refetch after mutations; no constant polling required.
- Admin photo carousel: refresh its first page every 5 seconds while visible; gallery pagination and previews load on demand.
