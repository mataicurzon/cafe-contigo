# Finalize Deployment, Config, and Secrets Plan

Type: grilling
Status: resolved
Blocked by:

## Question

What is the concrete local Docker Compose setup, production container shape, configuration surface, secret bootstrap process, asset volume strategy, and later cloud migration path?

## Decision

Use a portable container-first deployment shape: one Go app container serving the API and built React assets, one Postgres database, and one writable asset volume. Local development uses Docker Compose; later public hosting can keep the same image and externalize Postgres/assets.

## Local Docker Compose

Services:

- `app`
  - Built from repo Dockerfile.
  - Runs migrations on startup in development or via a one-shot `migrate` command; prefer explicit `make migrate-up` once real ops matter.
  - Exposes `8080:8080`.
  - Depends on Postgres healthcheck.
  - Mounts `./var/assets:/data/assets` for uploaded photos.
- `postgres`
  - Image: current stable Postgres major, e.g. `postgres:16`.
  - Exposes `5432:5432` for local tools.
  - Uses named volume `postgres-data`.
  - Healthcheck via `pg_isready`.
- Optional dev-only frontend hot reload service can be added later, but MVP container should prove the production path early.

## App image

Multi-stage Dockerfile:

1. Node stage installs frontend deps and builds Vite static assets.
2. Go stage downloads modules, runs `sqlc` if generated files are not committed, and builds a static-ish Linux binary.
3. Runtime stage contains binary, migrations, and built frontend assets.

The Go server serves:

- `/api/*` via chi.
- `/assets/*` for local uploaded assets with access checks where needed.
- all other paths as SPA fallback to `index.html`.

## Configuration surface

Environment variables:

- `APP_ENV` = `development|production`.
- `HTTP_ADDR` default `:8080`.
- `PUBLIC_BASE_URL` used for QR/session links and asset URLs.
- `DATABASE_URL` Postgres connection string.
- `COOKIE_SECRET` random secret for signed/encrypted cookies.
- `ADMIN_TENANT_SLUG` bootstrap tenant slug for local/single-owner mode.
- `ADMIN_TENANT_NAME` bootstrap tenant display name.
- `ADMIN_PASSCODE` bootstrap passcode; app stores only hash and should not log it.
- `ASSET_BACKEND` default `local`.
- `ASSET_LOCAL_DIR` default `/data/assets`.
- `MAX_UPLOAD_BYTES` default something small such as `5242880`.
- `LOG_LEVEL` default `info`.

Future S3-compatible variables, unused in MVP until `ASSET_BACKEND=s3`:

- `S3_ENDPOINT`
- `S3_BUCKET`
- `S3_REGION`
- `S3_ACCESS_KEY_ID`
- `S3_SECRET_ACCESS_KEY`
- `S3_FORCE_PATH_STYLE`

## Secrets and bootstrap

- Local `.env` may contain non-production secrets and is gitignored.
- Provide `.env.example` with safe placeholders.
- On app startup, if `ADMIN_TENANT_SLUG` and `ADMIN_PASSCODE` are set:
  - create tenant if missing;
  - hash passcode with Argon2id or bcrypt;
  - create `tenant_admin_auth` if missing;
  - do not overwrite existing passcode unless an explicit `BOOTSTRAP_OVERWRITE_ADMIN_PASSCODE=true` is provided.
- Admin login exchanges tenant slug + passcode for a secure, HttpOnly, SameSite cookie backed by `admin_sessions.token_hash`.
- Participant identity uses a separate durable random browser token stored in localStorage or a participant cookie; only the hash is stored server-side.

## Asset volume strategy

Local layout under `ASSET_LOCAL_DIR`:

```text
/data/assets/
  tenants/<tenant_id>/sessions/<session_id>/<asset_id>/<original-or-normalized-filename>
```

The database `storage_key` is the canonical lookup key; filesystem layout is an implementation detail. Backups must include both Postgres and the asset volume.

## Production/cloud path

Initial public hosting can use the same app image with:

- managed Postgres replacing the Compose database;
- persistent disk volume for assets if the host supports it;
- HTTPS and public URL supplied by the platform/reverse proxy;
- secrets configured in platform secret manager.

Later migration path:

1. Move Postgres to managed Postgres by changing `DATABASE_URL`.
2. Move assets to S3-compatible storage by implementing the storage interface and setting `ASSET_BACKEND=s3`.
3. Keep app stateless except for uploaded assets when using local backend.

## Non-goals for MVP

- Kubernetes.
- Multi-region deployment.
- Per-admin accounts/OAuth.
- Background worker fleet.
