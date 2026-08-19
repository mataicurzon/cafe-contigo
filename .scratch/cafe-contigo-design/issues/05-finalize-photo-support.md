# Finalize Photo Support

Type: grilling
Status: resolved
Blocked by: 01

## Question

What photo support belongs in MVP: upload surfaces, asset ownership rules, file constraints, local disk layout, metadata fields, serving/access rules, and the seam for future S3-compatible storage?

## Decision

MVP photo support is limited to challenge evidence and optional menu item photos. Store files on local disk behind an asset service interface, persist metadata in `assets`, and avoid putting storage-path assumptions into higher-level domain code.

## MVP upload surfaces

1. Participant challenge evidence
   - A challenge with `evidence_type` of `PHOTO` or `TEXT_AND_PHOTO` shows a photo picker/camera input.
   - Completion submission can include text response plus one photo.
   - The server creates an `assets` row with purpose `CHALLENGE_EVIDENCE` and links it to `challenge_completions`.
2. Admin menu item photo
   - Optional admin upload while creating/editing a menu item.
   - The server creates an `assets` row with purpose `MENU_PHOTO` and stores `menu_items.photo_asset_id`.

Defer participant profile photos and multiple-photo challenge galleries.

## File constraints

- Accept: `image/jpeg`, `image/png`, `image/webp`.
- Reject GIF/video for MVP.
- Max upload: configurable, default 40 MB to accommodate typical iPhone uploads.
- Filename: never trust user filename for path safety; preserve original filename only as metadata.
- Generate server-side asset ID and storage key.
- Optional image dimensions can be detected server-side if simple; not required for initial vertical slice.
- Do not implement server-side resizing in MVP unless mobile uploads prove too large. Prefer client-side compression later as an enhancement.

## Ownership rules

- Every asset belongs to a tenant.
- Challenge evidence assets also belong to a session and participant.
- Menu item photos belong to tenant/session, no participant owner.
- An asset is not considered attached until the domain transaction links it to a challenge completion or menu item.
- Orphan cleanup can be manual/deferred; avoid complex background cleanup in MVP.

## Storage layout

Use `ASSET_LOCAL_DIR` plus database `storage_key`.

Recommended storage key pattern:

```text
tenants/<tenant_id>/sessions/<session_id>/assets/<asset_id>/<safe_filename>
```

For any future tenant-level asset without session:

```text
tenants/<tenant_id>/assets/<asset_id>/<safe_filename>
```

The storage service owns this mapping. Domain code only stores/reads `asset_id` and `storage_key`.

## Serving/access rules

- Do not expose raw filesystem paths.
- Serve assets through Go, e.g. `GET /api/assets/{assetID}/content` or `/assets/{assetID}`.
- Public guest session assets for an open session may be viewable by anyone with the session link if referenced by menu/challenge/metrics UI.
- Admin can view all tenant assets.
- Challenge evidence should not be listed to all participants by default; only surface aggregate metrics or admin review unless a specific challenge/metric intentionally displays it.
- Use conservative cache headers at first; later add immutable URLs if `storage_key` includes content hash.

## Storage abstraction seam

Define an app-level storage interface roughly equivalent to:

- `Put(ctx, key, reader, size, contentType) error`
- `Open(ctx, key) (ReadCloser, metadata, error)`
- `Delete(ctx, key) error`
- `PublicURL(ctx, key) (string, bool)` optional/future

Local implementation writes under `ASSET_LOCAL_DIR` and prevents path traversal. S3-compatible implementation can use the same `storage_key` as object key.

## Challenge completion flow with photo

1. Participant selects challenge and enters evidence.
2. Frontend submits multipart request containing JSON fields plus photo file.
3. Server validates participant session, session state, challenge active, file constraints.
4. Server stores file and inserts `assets` metadata.
5. In the same domain transaction, insert challenge completion, link asset, and insert reward ledger entry.
6. If database transaction fails after file write, leave harmless orphan or best-effort delete file; do not block MVP on perfect cleanup.
