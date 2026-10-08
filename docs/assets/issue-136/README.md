# Cafe Contigo branding assets

Implemented for [issue #136](https://github.com/mataicurzon/cafe-contigo/issues/136).

`partiful-cover.png` is the original user-supplied reference. The green terminal
palette, gray/orange cats, and coffee mugs inspired the shipped landscape image
at `frontend/public/og-cafe-contigo-v1.png` (1200 × 630, opaque PNG).

The preview was generated with the built-in imagegen tool using the reference
cover. The output was downscaled to the published dimensions with Pillow's
Lanczos resampling. The final image is committed; generation is not part of the
application build. Use a new versioned filename when changing the preview, and
update both image URLs and alt text in `frontend/index.html`.

## Generation prompt

Use case: ads-marketing. Asset: Cafe Contigo Open Graph link preview, landscape
1200x630 (1.905:1).

Input image: attached Partiful cover is a style and character reference. Create
a fresh wide composition inspired by it.

Near-black background with crisp luminous green pixel typography. Exact large
readable title: "CAFE CONTIGO". Two adorable pixel cats, one gray and one orange
tabby, peacefully holding coffee mugs with small green pixel hearts. Keep both
characters faithful to reference, friendly closed eyes. Restrained thin green
pixel terminal frame, tiny coffee steam detail. Recompose into a wide layout:
title centered across upper area, two cats together below it, recognizable at
reduced thumbnail size. Keep all important artwork within inset margins; cats
grouped near center so square crop retains them. Clean pixel art, consistent
square pixels, limited palette, no blurry glow, no scanline noise. No giant empty
terminal footer. No subtitle, URL, event details, extra words or watermark.
Generate a horizontal canvas as close as possible to 1200x630. Opaque background.

## Icon master

`scripts/generate-brand-icons.py` contains the editable 16 × 16 cat-face master.
Run `python3 scripts/generate-brand-icons.py` to regenerate the SVG, the ICO
containing 16 × 16 and 32 × 32 images, and the 180 × 180 Apple touch icon. The
export uses only Python's standard library and preserves solid square pixels.
Commit all three exports together after changing the master.

## Metadata behavior

The static HTML carries the same Cafe Contigo branding on every app route,
including public guest links. The confirmed production origin is
`https://cafecontigo.mataicurzon.com`; localhost uses local icons but points
social image metadata at that public origin. Session links retain their original
click destination. Their Open Graph object URL is the homepage until a separate
session-specific server metadata feature is implemented.
