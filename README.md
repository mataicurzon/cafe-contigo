# Cafe Contigo

Cafe Contigo is a Go and React app for running a home cafe event.

## Local database

Start Postgres:

```sh
docker compose up -d db
```

Apply all database migrations:

```sh
make migrate-up
```

Roll back the most recently applied migration:

```sh
make migrate-down
```

The migration targets use `DATABASE_URL` when it is set and otherwise connect to
the Postgres instance defined by `compose.yaml`. Run `make migrate-status` to see
which migrations have been applied. `docker compose up --build` also runs the
migrations automatically before starting the app, including when an existing
Compose database volume needs a newer migration.

Create a new migration with a descriptive snake-case name:

```sh
make migrate-create name=add_feature
```

## Development

Create a local `.env` file (ignored by Git) and choose a private admin passcode
if the stack will be reachable by anyone else:

```dotenv
APP_ENV=development
ADMIN_TENANT_SLUG=home
ADMIN_TENANT_NAME="Home Cafe"
ADMIN_PASSCODE=replace-with-a-private-local-passcode
```

On first startup, the app creates the tenant configured by
`ADMIN_TENANT_SLUG`, `ADMIN_TENANT_NAME`, and `ADMIN_PASSCODE`. The passcode is
stored only as a bcrypt hash. Later restarts leave an existing tenant and its
credential unchanged: changing `ADMIN_PASSCODE` in the environment does **not**
rotate a passcode already stored for that slug. The server still requires a
nonblank value at startup. Use a fresh database for a new local tenant; passcode
rotation for an existing tenant needs a separate supported operation.

Run the complete local stack with:

```sh
docker compose up --build
```

The app is then available at <http://localhost:3000>.
Compose waits for the one-shot `migrate` service to finish successfully before
starting the app. It does not reset the database volume.

To inspect the running database without installing another app:

```sh
docker compose exec db sh -c 'psql -U "$POSTGRES_USER" -d "$POSTGRES_DB"'
```

At the `psql` prompt, use `\dt` to list tables, `\d participants` to inspect
the participant schema, or `SELECT version_id, is_applied FROM goose_db_version
ORDER BY id;` to see migration history. Type `\q` to exit. For a graphical view,
connect [pgAdmin](https://www.pgadmin.org/download/) or another PostgreSQL client
to `localhost:5432` using `POSTGRES_DB`, `POSTGRES_USER`, and `POSTGRES_PASSWORD`
from your `.env` file (or the Compose defaults in `compose.yaml`). The database
host is `db` only when the client itself runs inside the Compose network.

For a direct Go server run, first load the ignored `.env` into the shell (the Go
process does not read the file itself), start Postgres, and apply migrations:

```sh
set -a
. ./.env
set +a
docker compose up -d db
make migrate-up
go run ./cmd/server
```

## Local photo storage

`ASSET_BACKEND=local` stores private original and preview objects in
`ASSET_LOCAL_DIR`. A direct Go run defaults to `.data/assets` in the current
directory; it is ignored by Git. Compose sets `/app/assets` and mounts the
durable `asset-data` named volume there. The app keeps its root filesystem
read-only and runs as a non-root user; only the asset volume is writable. The
volume is initialized with private permissions for that user. The default
`MAX_UPLOAD_BYTES` is 40,000,000 bytes per original upload. Set it to a positive
integer to change the limit.

For an existing **private** S3-compatible bucket, select `ASSET_BACKEND=s3`
and set `ASSET_S3_BUCKET` and `ASSET_S3_REGION`. AWS S3 needs no endpoint
override. Other providers can set `ASSET_S3_ENDPOINT` and, if required,
`ASSET_S3_USE_PATH_STYLE=true`. Use HTTPS outside local test services.
Credentials use the AWS SDK's default chain, including environment variables
(`AWS_ACCESS_KEY_ID`, `AWS_SECRET_ACCESS_KEY`, optional `AWS_SESSION_TOKEN`)
and hosting roles. Compose forwards these environment credentials; it does
not automatically mount host credential files. Keep secrets out of source
control. The adapter never provisions a bucket or changes its access policy.

S3 startup validates settings, resolves credentials, and checks bucket access
within 10 seconds. The identity needs `s3:ListBucket` on the bucket for that
check, and `s3:PutObject`, `s3:GetObject`, and `s3:DeleteObject` on its asset
keys. The provider must support conditional `PutObject` with
`If-None-Match: *` and SHA-256 upload checksums. Originals and previews keep
their existing keys; all uploads and authorized reads still pass through Go,
so no browser bucket CORS or signed URLs are needed. Private temporary files
stage uploads in the system temp directory and are removed afterward; this
directory must be writable and have space for concurrent uploads.

`go test ./internal/assetstorage` runs the same storage contract against local
disk and the real AWS SDK connected to a test HTTP endpoint. To also exercise
an existing test bucket, set `TEST_S3_BUCKET`, `TEST_S3_REGION`, optional
`TEST_S3_ENDPOINT` and `TEST_S3_USE_PATH_STYLE`, and supply credentials through
the SDK chain before running `go test ./internal/assetstorage -run TestStorageContract`.
The test writes generated asset keys and deletes those objects afterward.

The storage layer uses server-generated asset IDs and keys. Client filenames
are metadata and never become disk paths. Files survive app restarts and image
rebuilds as long as the named volume is retained. Closing a session keeps its
challenge and menu photos available for permitted viewing and downloads.
`docker compose down -v` **deletes both the database and asset volumes**.
Cloud hosting must use durable object storage and database backups from the
same recovery point; a temporary container filesystem is not a photo store.

Back up both stores in the same maintenance window. Stop the app first so no
database row or object changes between the two copies, then run:

```sh
docker compose stop app
mkdir -p backups
docker compose exec -T db sh -c 'pg_dump -U "$POSTGRES_USER" -Fc "$POSTGRES_DB"' > backups/cafe.dump
docker compose run --rm --no-deps --entrypoint sh app -c 'tar -C /app/assets -cf - .' > backups/assets.tar
docker compose up -d app
```

Store both backup files privately. Restore into **new, empty** Compose volumes
with the app stopped. Start only the database, restore the database dump and
the asset archive, then start the app:

```sh
docker compose up -d db
docker compose exec -T db sh -c 'pg_restore -U "$POSTGRES_USER" -d "$POSTGRES_DB" --clean --if-exists' < backups/cafe.dump
docker compose run --rm --no-deps --entrypoint sh app -c 'tar -C /app/assets -xf -' < backups/assets.tar
docker compose up -d app
```

Check a restored original and preview against their `assets` row's byte sizes
and SHA-256 checksums before serving traffic. A missing or mismatched object
means the database and file backups are not a matched pair. The storage module
provides `assetstorage.Verify` for a streaming integrity check. Restore and
verification should first be rehearsed with a disposable Compose project.
Run `bash scripts/verify-local-assets.sh` for a disposable restart, rebuild,
and paired backup/restore check; it removes its test volumes afterward.

An admin can hide a challenge photo from guests and the live carousel, restore
it, or delete it from the admin gallery. Deletion revokes reads and downloads
first, then removes its original and preview files. Challenge completion and
reward history stay intact. Menu photos use the menu editor instead. If a file
delete fails, the admin sees a cleanup pending notice; retry the photo delete
or run the asset audit. Hidden photos remain available to the admin and their
uploader, while deleted photos are unavailable to everyone.

Audit the **whole** local asset volume against every undeleted database asset
row, including other sessions and menu photos. Dry run is the default:

```sh
docker compose run --rm --no-deps --entrypoint /app/cafe-asset-audit app
```

The JSON report lists missing referenced keys, old and recent unreferenced
objects, unknown files, and removed objects. Investigate missing keys and take
a paired backup before cleanup. To remove only unreferenced objects at least
24 hours old, stop the app to prevent concurrent uploads, keep the database
running, and run:

```sh
docker compose stop app
docker compose run --rm --no-deps --entrypoint /app/cafe-asset-audit app --delete-old-orphans
docker compose up -d app
```

The audit never removes an unknown filename or an object referenced by any
undeleted asset row. It cannot recover missing objects; restore those from a
matching backup. Run the same reconciliation after a failed upload, menu photo
replacement, or failed deletion. For cloud object storage, use a whole-bucket
inventory and the same database comparison, age floor, dry run, and stopped
writer procedure before deleting unreferenced keys.

Open <http://localhost:3000/admin/login>, enter the configured tenant slug and
passcode, create a draft cafe, open it, and follow its `/s/{publicSlug}` guest
link. Enter a display name to join and reach `/app/dashboard`. Return to the
admin detail to close the cafe, then log out. This walkthrough assumes the
tenant was created with the passcode you are entering on the first startup of
this database.

## Admin authentication

`POST /api/admin/login` accepts JSON with `tenantSlug` and `passcode` and returns
`{"tenant":{"id":"...","slug":"home","name":"Home Cafe"}}`. Invalid credentials
return `401` with the common `error.code` / `error.message` JSON shape. All other
admin endpoints require the `cafe_admin` cookie.

The cookie is HttpOnly, host-only, `SameSite=Lax`, and scoped to `/api`. It expires
24 hours after login, without renewal from browser activity. Postgres stores only
a SHA-256 hash of the random 256-bit browser token. The server checks expiry on
every authenticated request, so retaining a cookie cannot extend its lifetime.

`POST /api/admin/logout` requires a valid cookie, deletes that browser's database
session, clears its cookie, and returns `204`. Other browsers remain logged in.
Missing, unknown, expired, or revoked cookies receive `401`.

Cookies require HTTPS unless `APP_ENV=development` is explicitly selected.
Compose defaults to `development` for local HTTP; other launch methods default
to `production`. Set `APP_ENV=production` when serving through HTTPS. When running
the Go server directly, export the environment variables yourself; it does not
load `.env` automatically. Cookie tokens are opaque and verified against Postgres,
so `COOKIE_SECRET` is not required by this implementation.

## Admin cafe sessions

Authenticated admins can list and create sessions at `/api/admin/sessions`,
and get or PATCH details at `/api/admin/sessions/{sessionID}`. Requests to create
or edit a session must use `Content-Type: application/json`. Creation requires
`name` and `publicSlug`; `description`, `startsAt`, and `endsAt` are optional.
Sessions start in `DRAFT`. Names must not be blank, public slugs must be globally
unique lowercase letters/digits separated by single hyphens, and planned end
times cannot precede planned start times. Timestamps use RFC3339.

PATCH can change those same five fields. Omitted fields stay unchanged; `null`
clears either planned timestamp, and an empty description clears the description.
An empty PATCH returns the existing session without changing its timestamps.
Responses include the session's details, state, planned times, and
`openedAt`, `closedAt`, `createdAt`, and `updatedAt` timestamps.

`POST /api/admin/sessions/{sessionID}/open` opens a draft or closed session.
`POST /api/admin/sessions/{sessionID}/close` closes an open session. Reopening
sets `openedAt` to the latest opening time and clears `closedAt`. Invalid or
repeated transitions return `409`, as do duplicate public slugs. Invalid fields
return `400`; missing and other tenants' session IDs both return `404`.
Every read and mutation is tenant-scoped. State transitions and partial updates
are atomic, including when multiple admin browsers submit requests concurrently.

`GET /api/public/sessions/{publicSlug}` requires no cookie and returns the
session landing fields `id`, `publicSlug`, `name`, `description`, and `state`.
Lookup is exact and returns the current state for draft, open, closed, or archived
sessions. Unknown slugs return the common `404` response. Tenant identity,
credentials, planned times, and internal timestamps are never included.

## Admin participant management

Authenticated admins can list participants with balances, order and challenge
counts, and active status at `GET /api/admin/sessions/{sessionID}/participants`.
They can create a participant while the session is open with
`POST /api/admin/sessions/{sessionID}/participants` and a `displayName` JSON
field. This reserves the name; guest login cannot claim a host-created record
by name alone.

`PATCH /api/admin/sessions/{sessionID}/participants/{participantID}` corrects a
display name. `POST` to that participant's `/deactivate` or `/reactivate` path
changes access. Deactivation revokes the browser token and blocks participant
access, challenge completion, and new orders without deleting balances or
history. Reactivation retains that history but does not restore the revoked
browser token; guests must join with a new unused name.
Name and status corrections remain available after the session closes; adding
a participant requires an open session. These operations return `400` for
invalid input, `404` for missing or foreign records, and `409` for duplicate
names or invalid state transitions. The participant admin screen offers these
controls alongside order and challenge counts, status, and activity times. An
admin can also credit or debit a participant with a signed ledger adjustment
and required reason note. The screen previews the resulting balance and asks
for confirmation before a debit or deactivation. Corrections and adjustments
remain available after close, while new participants cannot be added.

## Guest join and dashboard

The public link `/s/{publicSlug}` looks up a session without admin credentials.
An open session offers a name form. `POST /api/public/sessions/{publicSlug}/participants`
creates a participant or resumes the saved browser identity when the name matches.
A name already used in the session returns `409 PARTICIPANT_NAME_TAKEN` and asks
the guest to choose another name. The browser receives a session-specific
`cafe_participant_{sessionID}` cookie. It is HttpOnly, host-only, `SameSite=Lax`,
scoped to `/api`, and lasts 30 days. Production uses `Secure`; development can
use it over local HTTP. The response never exposes the raw token, and Postgres
stores only its SHA-256 hash. Returning browsers see a “Continue as [name]”
choice, plus “Join as someone else” while open. A lost or expired cookie cannot
reclaim an existing participant by name; the guest must choose a new name.
New joins are offered only while the session is open.

Closing a session makes guest activity read-only. A new join, challenge
completion, or order placement returns `409 CONFLICT` with no participant,
reward, order, or spend written. These checks occur in the database transaction
that performs each write, so an action racing with close either commits before
close or receives the conflict. Existing guests can use their saved session cookie to resume a closed session. They can still see their
balance, completed challenges, menu, and order history; admins can still see
participant summaries and queue history. The challenge and checkout pages
disable submission when they learn the session closed, while preserving a
checkout cart for a later reopening. Reopening permits new joins, completions,
and orders again.

## Admin participant details and challenge responses

Participant cards start collapsed. **Show details** reveals activity totals,
management controls, ledger history, and **View challenge responses**. History
loads when requested; **Refresh** also updates any visible response history.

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

## Setup-resource deletion and history

The admin menu form provides **Add customization** and **Add option** controls
for choices such as milk or size, plus a **Default option** selector for each
customization. Existing items load into the same editor. Names and options must
be non-empty and unique within their scope; removing all customizations saves
an empty object. The form sends the existing `optionSchema` JSON format, for
example `{"milk":["oat","whole"]}`, with the selected default first in each
array so the guest menu preselects it.

Admins can delete challenges and menu items from their session setup pages.
`DELETE /api/admin/sessions/{sessionID}/challenges/{challengeID}` and the
corresponding `/menu/{menuItemID}` route return `204` when an unused resource is
removed. If a completion or order references it, deletion returns `200` with
the retained challenge marked inactive or menu item marked unavailable. A
deleted challenge disappears from admin setup; its record remains available to
completion history. Retained menu items remain visible in admin setup. Guests
cannot complete or order deleted resources. The delete confirmation explains
this outcome.

Guests can view their past completions, including those for inactive
challenges, through **View past completions** on the Challenges page or
`GET /api/sessions/{sessionID}/challenges/completions/mine`. The response is
scoped to their participant cookie and includes the challenge title, completion
time, and points actually earned. This history remains available after close.
Past order item names, prices, and customizations remain available in order
history after menu deletion.

`GET /api/sessions/{sessionID}/me` reads that session's cookie and returns the
session, participant, ledger-derived balance, and active order count. Active
orders have status `PLACED` or `IN_PROGRESS`; `READY` is terminal. The participant can read
their newest-first history with `GET /api/sessions/{sessionID}/orders/mine` and
filter to active orders with `?active=true`; each order includes stored item
names, prices, quantities, and customizations. The dashboard refreshes context
about every five seconds while visible. The Orders page refreshes the guest's
order history about every three seconds while visible, moving ready and cancelled
orders into recent history. The dashboard refreshes its active order cards about
every three seconds and derives the displayed active count from that list. Both
pages recheck orders when the tab becomes visible again. The browser saves only
the public slug and session ID in local storage to restore the dashboard route
after a reload; the secret stays in the cookie. If the cookie is lost, the
dashboard returns to that session's public join page.

An authenticated admin can read `/api/admin/sessions/{sessionID}/orders`. It
defaults to the active queue (`PLACED` and `IN_PROGRESS`) in queue-position order;
`?status=active` is equivalent, and `?status=PLACED`, `IN_PROGRESS`, `READY`, or
`CANCELLED` selects one status. Each order includes its participant, stored item
names/prices/customizations, note, and available transition timestamps.
An authenticated admin can advance an order with
`PATCH /api/admin/sessions/{sessionID}/orders/{orderID}/status` and a JSON body
such as `{"status":"IN_PROGRESS"}`. The allowed transitions are `PLACED` to
`IN_PROGRESS` or `CANCELLED`, and `IN_PROGRESS` to `READY` or `CANCELLED`.
`READY` and `CANCELLED` are terminal. The response contains the updated order
and its transition timestamps. A stale or illegal transition returns `409`;
`refund:true` is rejected and cancellation does not refund an order.
From the admin session page, **Order queue** opens
`/admin/sessions/{sessionID}/queue`. It shows active orders in queue order,
including the saved item details, and refreshes about every two seconds while
visible. Admins can start an order, mark it ready, or cancel it after
confirmation.

## Verification

For the complete local Milestone 8 metrics workflow, run from the repository
root:

```sh
make verify-milestone-8
```

This requires a running Docker daemon, Make, Go, Node.js, and npm. It starts a
disposable Postgres 17 container on a random loopback port, applies every
migration, runs all Go tests against persisted data, and runs frontend lint,
build, and UI tests. It then checks migration upgrades from version 1 and from
a seeded version 5/7 database through the current schema, and runs the metrics
HTTP scenario against that upgraded database. The command removes only its own
containers; it does not reset the normal Compose database or photo volume. The
HTTP metrics scenario checks all ten fields through both authenticated APIs
as guests join, complete a challenge, place orders, and an admin marks an order
ready. It also checks empty and closed sessions, ties, a revoked completion, a
cancelled order, gross spend, fractional timing, inactive history, tenant/session
boundaries, and token access.
The frontend tests check both dashboards' five-second visible polling, refresh
on return, empty states, retries, expired auth, and session switches.

For an event rehearsal after `docker compose up --build`, use an admin window
and a guest window:

1. Sign in at `/admin/login`. Create a session with an active one-time challenge
   worth 10 credits and an available Latte priced at 2 credits. Open the
   session, then open **Live metrics** from its management page. Confirm the
   new session shows zero drinks, zero credits spent, no timed average, and no
   winners.
2. Open the guest link and join as Alex. The guest `/app/metrics` page and admin
   dashboard should show Alex as both balance winners and both arrival winners,
   with no challenge or order winners. Complete the challenge. Within five
   seconds while visible, both pages should show Alex as top completer with one
   completion and 10 credits.
3. Order two Lattes. Before service, drinks made remains zero, total credits spent
   is four, and average drink-making time has no value yet. In the admin
   **Order queue**, start the order and mark it ready. Within five seconds,
   both dashboards should show two drinks made, Alex as biggest drinker with
   two drinks, and Alex's `2× Latte` as the most complicated order with score
   one. Alex's balance should be six credits. Credits spent remains four, and
   average drink-making time shows placement-to-ready duration, including queue
   time. Cancelled orders retain their recorded spend but do not affect timing.
4. Join as Blair in another guest browser. The earliest arrival remains Alex,
   the latest becomes Blair, and Blair is poorest at zero credits. Close the
   session and confirm both dashboards still show the same history. Hidden
   tabs pause polling and refresh when shown again.

For the complete local Milestone 7 photo workflow, run:

```sh
make verify-milestone-7
```

This uses disposable databases and Compose volumes. It runs all Go tests
against fresh migrated Postgres, frontend lint/build/tests, migration upgrade
checks, and the local asset restart/rebuild and paired backup/restore check.
The photo integration tests cover one-file challenge completion and rewards,
upload validation and retries, tenant/session access, menu photos, the live
feed, paginated galleries and ZIP exports, moderation, and post-close reads.
Unit tests cover JPEG/PNG/WebP decoding, EXIF orientation, the 40 MB boundary,
large dimensions, bounded previews/exports, and orphan cleanup safety. The
local command verifies the milestone's local storage path; hosted storage is
tracked separately in #111.

For a browser check, use a mobile-sized window for the guest and a second
window for the admin:

1. Sign in at `/admin/login`. Create a draft session with a `PHOTO` challenge
   worth 5 and an available menu item. Upload a menu photo, then open the
   session. Follow the guest invitation link and join as a new participant.
2. Open the menu and confirm its photo appears. Open the challenge, use
   **Take photo** or the library picker, confirm the sharing notice and local
   preview, and submit. Check that the completion and five-credit balance
   appear once, including after a page refresh.
3. Keep the admin session page open and confirm the new challenge photo enters
   the live carousel. Join as a second guest and complete the same challenge
   with another photo. Open both galleries, view a preview, download an
   original, select both photos for a ZIP, and download the full permitted set.
   Check that each guest sees the other's shared photo.
4. Hide one photo in the admin gallery. It should leave the guest gallery,
   guest ZIP, and carousel; the uploader can still open their own evidence.
   Restore it, then delete it. Check that completion and balance remain while
   its image is unavailable to everyone.
5. Close the session. Existing permitted photos and downloads still work, while
   new photo challenge completions are rejected. Restart the app with
   `docker compose restart app`; photos should still load. The automated
   verification command checks the same persistence path on disposable
   volumes, including image rebuild and paired backup/restore.

For the full Milestone 6 admin and guest workflow, run from the repository root:

```sh
make verify-milestone-6
```

The command starts a fresh disposable Postgres database, applies every
migration, and runs all Go tests, frontend lint, build, and UI tests. It also
checks Compose startup upgrades a version 1 database through migration 7, then upgrades a seeded
version 5 database while preserving an existing participant and their noted
ledger entry. The scripts remove only their own disposable containers and
volumes. `TestMilestoneSixWithPostgres` checks session setup, guest earning and
spending, admin add/rename/deactivate/reactivate, signed adjustments, inactive
challenge and menu records, final counts and balance, closed-session reads and
rejected writes, tenant and session isolation, and reopening. The focused
Postgres tests in the same suite check concurrent balance and close races,
including that rejected requests leave no partial ledger writes.

For a browser check after `docker compose up --build`:

1. Sign in at `/admin/login`, create a session, add a challenge worth 10 and a menu item priced at 4, then open the session. Follow its guest link in another browser, join as Alex, complete the challenge, and order the item. The guest balance should be 6.
2. On the admin session page, open **Participants**. Alex should show one completed challenge, one order, and balance 6. Add Blair. Rename Alex, deactivate Alex, and confirm the existing guest tab loses access. Reactivate Alex; join again with the new name to receive a new guest cookie.
3. Adjust Alex by +5 with a reason note, then by -2 with another note. Confirm the balance is 9. Open **View ledger** and confirm the two signed adjustments and their notes appear above the order spend and challenge reward. Attempt a debit that would make the balance negative; confirm the balance and history do not change.
4. Remove the challenge and menu item in the admin view. The guest should no longer see them as available, while Alex's completed challenge, order history, counts, balance, and ledger remain intact.
5. Close the session. New guest joins, challenge completions, and orders should be rejected. Existing guests can still read their balance and history, and the admin can still review participant summaries and ledger notes. Apply one documented correction while closed, then reopen the session and confirm a new guest can join.

For a fresh Milestone 5 queue and order-progress check, run from the repository
root:

```sh
make verify-milestone-5
```

This starts disposable Postgres, applies all migrations, runs the backend suite,
then runs frontend lint, build, and UI tests. It also builds the Compose app and
checks that startup upgrades a version 1 database through migration 7, including
the order transition timestamps. The command removes only its disposable
containers. `TestMilestoneFiveWithPostgres` follows admin login, session/menu/
challenge setup, guest checkout, queue pickup, every legal status transition,
guest history and active count updates, isolation, rejected transitions,
concurrent requests, and the unchanged balance after cancellation.
`TestAdminOrderQueueWithPostgres` covers the queue filters and API error cases;
`AdminQueue.test.tsx`, `GuestOrders.test.tsx`, and `GuestDashboard.test.tsx`
cover visible-page polling, transitions, terminal removal, and error states.

For a browser check after `docker compose up --build`:

1. Sign in at `/admin/login`, create a session, add an available menu item and a challenge that awards enough credits for four orders, then open the session. Open **Order queue** in the admin browser and leave it visible.
2. In another browser, follow the guest link, join, complete the challenge, and place an order. Keep the guest **Orders** page visible. Within about two seconds, the order should appear in the admin queue without a reload, with its position, participant, item choices, and note.
3. In the admin queue, select **Start order**. Within about three seconds, the guest order should show **In progress** and **Being prepared**. Select **Mark ready**; the order should leave the active queue and move to the guest's **Recent orders** with **Ready to collect**. The dashboard should show no active card for it.
4. Place another guest order and choose **Cancel order** in the admin queue. Confirm the prompt. The order should leave the active queue and appear as **Cancelled** in guest history. The guest balance should stay at its charged value because milestone 5 does not refund cancellations.
5. Place a third order, start it, then leave guest **Orders** in a background tab. Cancel the order from **In progress** in the admin queue and return to the guest tab. It should recheck immediately and show **Cancelled** in recent history. Repeat with the admin queue in the background while placing a new order; it should pick up the order when visible again. Visible tabs continue polling about every two seconds for the admin queue and three seconds for guest orders.

For a fresh Milestone 4 ordering check, run this from the repository root:

```sh
make verify-milestone-4
```

This starts disposable Postgres, applies all migrations, runs the backend suite,
then runs frontend lint, build, and UI tests. It also checks that Compose startup
upgrades an older database through the menu and order migration. The command
removes only its disposable containers. `TestMilestoneFourWithPostgres` follows
admin menu creation, guest challenge earning, menu browse, customized checkout,
balance and count refresh, order history, and the saved `PLACED` queue record.
The order tests also cover insufficient funds, unavailable and foreign items,
closed sessions, invalid choices, concurrent spending, rollback, and historical
snapshots. Queue management and status polling are in Milestone 5; menu photos
are in Milestone 7.
`TestAdminOrderQueueWithPostgres` checks the admin queue filters, order snapshots,
empty queues, tenant isolation, status updates, and concurrent transitions.

For a manual browser check after `docker compose up --build`:

1. Sign in at `/admin/login`, create a session, open **Manage menu**, and create an available item with a price and optional choices. Create a challenge whose reward covers the item price, then open the session.
2. Follow its guest link, join, complete the challenge, and confirm the new balance on `/app/dashboard`. Open **Menu**, choose the item and any options, then add it to the cart.
3. Open **Checkout**, place the order, and confirm `PLACED`, the charged total, and the lower balance. Open **Orders** and confirm the item, choices, and total; return to the dashboard and confirm one active order.
4. Add the same item to the cart again. With too few credits left, confirm Checkout shows how many more are needed and disables **Place order**; Orders should still show only the first order.
5. In the admin session, open **View participants** and confirm the guest's balance and order count. Edit the item's name and price, then delete it. Return to the guest's Checkout to confirm the cart item is unavailable and cannot be submitted; the earlier order in Orders should keep its original name and price.

For a fresh Milestone 3 challenge-earning check, run this from the repository root:

```sh
make verify-milestone-3
```

This starts a disposable Postgres 17 database, applies all migrations, runs the
backend integration suite, installs frontend dependencies, and runs frontend
lint, build, and UI tests. It also verifies that Compose startup upgrades an
existing database through the challenge migration. The command removes only
its disposable containers and does not touch the normal Compose database.

`TestMilestoneThreeWithPostgres` walks the API from admin login through draft
session creation, challenge creation, session opening, guest joins, text
completion, dashboard balance, and admin participant totals. It checks that a
second one-shot submission and a closed-session submission fail, while the
database has exactly one completion and one reward for the guest. Other
Postgres tests cover concurrent duplicate attempts, tenant and session
isolation, inactive challenges, and repeatable or zero-reward challenges. The
frontend tests cover the admin and guest pages, including refreshed balance,
completed state, validation, and recovery paths.

For a manual browser check after `docker compose up --build`:

1. Sign in at `/admin/login`, create a session, open **Manage challenges**, and create an active challenge with **Once per guest**, a positive point reward, and optionally **Text response**.
2. Open the session and follow its guest link. Join as a guest, open **Challenges**, select the challenge, and complete it. For a text challenge, enter a response.
3. Confirm the challenge shows **Completed**, its one-shot completion action is unavailable, and `/app/dashboard` shows the higher balance.
4. Return to the admin session, open **View participants**, and confirm the guest's balance and completed challenge count. Use **Refresh** if the page was already open.

Photo evidence and admin ledger adjustments are tracked in Milestones 7 and 6,
respectively.

For a fresh Milestone 2 guest-flow check, run this from the repository root:

```sh
make verify-milestone-2
```

This starts a disposable Postgres 17 container, applies migrations, runs the
backend suite against it, then installs and checks the frontend with lint,
build, and UI tests. It also starts an isolated Compose project at migration 1
and verifies that app startup applies migration 2 before a real guest join. The
HTTP integration test exercises public lookup, first join, `/me`, cookie reuse,
duplicate-name rejection after token loss, preservation of the original token,
cross-session isolation, ledger balance, and concurrent same-name joins. The UI
tests exercise the public link through dashboard navigation, refresh recovery,
and a balance change visible on the dashboard within one polling interval. The
command stops its own containers and does not touch the normal Compose database.

For a manual browser check after `docker compose up --build`, sign in at
`/admin/login`, create and open a session, visit its `/s/{publicSlug}` link in
the same browser, enter a name, and confirm `/app/dashboard` shows that name,
the session, `0` credits, and `0` active orders. Reload the dashboard and revisit
the public link and confirm the resume prompt. Clear the participant cookie,
revisit the public link, and enter the same name to confirm it is rejected; then
add a last name or initial to join as a new participant.

For a fresh, repeatable Milestone 1 check, run this from the repository root:

```sh
make verify-milestone-1
```

This requires a running Docker daemon, Make, Go, Node.js, and npm. The command starts
a disposable `postgres:17-alpine` container on a random loopback port, migrates
its empty database, runs the backend suite with `TEST_DATABASE_URL`, then runs
`npm ci`, frontend lint, build, and UI tests. It stops and removes only its own
container when finished; it does not touch the Compose database or its volume.
The integration test starts the real app, verifies tenant bootstrap and hashed
passcode storage, then uses HTTP and a browser-style cookie jar for login, draft
creation, open, unauthenticated public lookup, close, logout, and rejected
post-logout access. It also checks that the stored admin token is not plaintext.
All credentials used by this command are disposable local test values.

For routine checks without a disposable database, run:

```sh
make test
npm --prefix frontend ci
npm --prefix frontend run lint
npm --prefix frontend run build
npm --prefix frontend run test
```

Without `TEST_DATABASE_URL`, the Postgres integration tests are skipped by
`make test`. To run just the Milestone 1 flow against an already migrated test
database:

```sh
TEST_DATABASE_URL='postgres://test_user:test_password@localhost:5432/test_db?sslmode=disable' \
  go test ./internal/httpapi -run TestMilestoneOneWithPostgres -count=1
```

The separate session API integration test can be run the same way:

```sh
TEST_DATABASE_URL='postgres://cafe_contigo:cafe_contigo@localhost:5432/cafe_contigo?sslmode=disable' \
  go test ./internal/httpapi -run TestSessionAPIWithPostgres -count=1
```

This exercises real authentication, tenant isolation, session lifecycle,
validation, and concurrent requests. It creates unique test tenants and removes
their data afterward. Without `TEST_DATABASE_URL`, this test is skipped by the
standard Go suite.
