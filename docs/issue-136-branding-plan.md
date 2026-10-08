# Issue #136: Cat favicon and link previews

Planned and implemented 2026-10-08 for [#136 — Add Favicon and Open Graph tags](https://github.com/mataicurzon/cafe-contigo/issues/136).

## Goal and scope

Replace the starter favicon with a cat face and give shared Cafe Contigo links a branded image, title, and description. Use the supplied Partiful cover as visual reference. This issue covers one shared brand identity across the site, including public session links. Session-specific titles, descriptions, and images would need a separate server metadata feature.

## Implementation at planning time

- `frontend/index.html` references `/favicon.svg`, sets the title to `frontend`, and contains no description or Open Graph metadata.
- `frontend/public/favicon.svg` contains the starter graphic.
- Vite builds the frontend; Docker copies `frontend/dist` into the app image.
- `internal/httpapi/spa.go` already serves static files and returns the same `index.html` for client routes, including `/s/{publicSlug}`. Metadata in that HTML is available in a plain HTTP response.
- Production deployment work currently exists as local changes. Its Caddy configuration uses `SITE_DOMAIN`; the proposed workflow also has that variable. `PUBLIC_BASE_URL` appears in the older MVP plan but is not implemented in Go configuration.

## Visual direction

Reference: [original Partiful cover](assets/issue-136/partiful-cover.png).

**Favicon:** a friendly green pixel cat face on a near-black square, inspired by the small cat on the cover's laptop. Keep pointed ears, two eyes, and a tiny nose/mouth; simplify whiskers if they become noise at 16 pixels. Use an intentional opaque background to keep the green silhouette readable in both light and dark browser tabs. The face should fill most of the square with a small safe margin. No lettering, coffee cup, scanlines, or detailed fur in the favicon.

**Link preview:** a new 1200 × 630 landscape composition inspired by the cover. Use a near-black background, green pixel typography reading “CAFE CONTIGO,” the gray and orange cats holding coffee, and a restrained terminal-style border or prompt. Recompose the portrait artwork rather than stretching or blindly cropping it: remove the large empty bottom terminal area and arrange the title and cats within the wide canvas. Keep the main content inset from the edges and inspect a centered square crop as well as the full landscape image. Target less than 1 MB for the PNG. If the two-cat scene loses clarity at preview size, use the favicon cat enlarged beside the title with a small coffee motif.

## Deliverables

| Path | Purpose |
| --- | --- |
| `frontend/public/favicon.svg` | Primary cat-face icon with crisp pixel geometry |
| `frontend/public/favicon.ico` | Matching 16 × 16 and 32 × 32 fallback images |
| `frontend/public/apple-touch-icon.png` | Matching 180 × 180 icon with opaque background |
| `frontend/public/og-cafe-contigo-v1.png` | 1200 × 630 landscape preview |
| `frontend/index.html` | Brand title, description, icon links, Open Graph and social-card metadata |

Keep editable artwork or generation instructions with the reference under `docs/assets/issue-136/`. All served files belong in `frontend/public`, so they retain predictable paths in both development and the built app. [Vite public-directory documentation](https://vite.dev/guide/assets#the-public-directory).

## Metadata

Set the browser title and social title to **Cafe Contigo**. Proposed description: **Coffee, challenges, and good company at Cafe Contigo.**

Add icon links for the SVG (`image/svg+xml`, `sizes="any"`), ICO, and Apple touch icon. Add the normal description plus:

| Property/name | Value |
| --- | --- |
| `og:type` | `website` |
| `og:site_name` / `og:title` | `Cafe Contigo` |
| `og:description` | Proposed description above |
| `og:url` | Public site origin followed by `/` |
| `og:image` | Absolute public HTTPS URL ending in `/og-cafe-contigo-v1.png` |
| `og:image:type` | `image/png` |
| `og:image:width` / `og:image:height` | `1200` / `630` |
| `og:image:alt` | `Gray and orange pixel cats holding coffee beneath the Cafe Contigo title.` |
| `twitter:card` | `summary_large_image` |
| `twitter:title` / `twitter:description` | Same title and description |
| `twitter:image` / `twitter:image:alt` | Same image URL and image description |

Adjust the alt text if the single-cat fallback artwork is chosen. Open Graph tags use `property`; description and Twitter tags use `name`. The required Open Graph fields and structured image fields follow the [Open Graph protocol](https://ogp.me/).

This initial implementation intentionally uses the homepage as the shared brand object's `og:url` on all routes. Session invitations keep their original navigable links, but do not get separate Open Graph identities. Do not add a site-wide canonical link claiming all session pages are the homepage. A later session-specific preview feature should emit the public session URL and public session fields in server-returned HTML.

## Public URL and build integration

Confirmed public origin: `https://cafecontigo.mataicurzon.com`.

Use `https://cafecontigo.mataicurzon.com/` for `og:url` and `https://cafecontigo.mataicurzon.com/og-cafe-contigo-v1.png` for both social image tags. Write these literal URLs in `frontend/index.html` for this single-site deployment. Keep icon links root-relative so they load on localhost and nested routes too. Local builds will show the local cat icon while their social tags identify the public site.

The existing Vite and Docker asset pipeline can carry these files without new build arguments or environment configuration. No Go server, database, authentication, application page, or deployment workflow changes are needed. If separate staging domains become a requirement, introduce configurable build-time metadata then. Changing the public domain requires updating the URLs and rebuilding.

## Implementation order

1. Finalize the cat silhouette and inspect it at 16 and 32 pixels; export the SVG, ICO, and touch icon from the same design.
2. Produce the landscape preview using the preserved cover reference; check full-size, reduced, and square-cropped views.
3. Add the metadata with the confirmed public origin and document the asset paths and artwork source.
4. Build and check the actual served HTML and image responses, then verify the deployed share preview.

## Acceptance and validation

- Browser tabs show a recognizable cat face at small size in light and dark browser chrome. The title reads “Cafe Contigo.”
- `npm --prefix frontend run lint` and `npm --prefix frontend run build` pass.
- Inspect `frontend/dist/index.html`: metadata is already in the head, occurs once per field, contains absolute image URLs, and has no unresolved `%...%` placeholders or starter title.
- Through the Go-served build, fetch `/`, a real `/s/{publicSlug}`, and `/admin/login` without cookies or JavaScript. Each initial HTML response includes the shared metadata.
- Fetch every referenced icon and preview path without cookies. Confirm status 200, the expected image content type, and actual image bytes. The current SPA fallback can return HTML for a missing file, so status 200 alone is insufficient.
- Build the app container and verify its static HTML and image files. This specifically checks the new public assets are copied into the final image.
- After deployment, verify the HTTPS image URL is publicly accessible and share a root link and a guest invitation in the messaging app used for invitations. Confirm title, image, and click destination. Inspect cropping on mobile.
- Use the versioned preview filename for this first release; bump it for subsequent artwork revisions to help with preview caches. Refresh/re-scrape supported platform previews when needed.

## Implementation results

Implemented on `codex/issue-136-branding` from fetched `origin/main` at
`fa6dc782a84a88059bcdc318c323d03ea2f50d0e`. Exported the three matching cat icons,
added the 1200 × 630 preview (811,241 bytes), and placed metadata in the static
HTML using the confirmed origin. Artwork reference, final generation prompt,
and icon regeneration instructions are in [the asset notes](assets/issue-136/README.md).

Validation passed: frontend lint and build, existing Go router/SPA tests,
GET/HEAD checks through the real Go router for three HTML routes and all four
image paths, metadata uniqueness, PNG/ICO dimensions, and a complete Docker
app build. Container HTML and image hashes match the checked local build.
The icon was visually inspected at 16/32 pixels on light and dark backgrounds;
the preview was inspected at thumbnail size and with a centered square crop.
The square crop keeps both cats while cropping the sides of the title.

Existing lint and bundle-size warnings remain in the frontend. No app backend
or deployment files changed. Live HTTPS and messaging-app previews still need
verification after deployment; this branch has not been deployed.
