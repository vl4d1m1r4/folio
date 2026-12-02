# Media variants: article thumbnails, social previews, cleanup

Builds on PR #5 (`feat/image-optimization`), which converts JPEG/PNG uploads to WebP (max 1920px) via `cwebp` and falls back to storing the original when `cwebp` is missing.

## Why

Two goals:
1. **Social sharing** — article links shared on social media / chat apps should show a proper preview image, title and description.
2. **Page speed** — article listings should not download full-size (up to 1920px) cover images, and image layout should not shift while loading.

Plus: deleting an image from the media library must remove every file generated for it.

## Goals

- On upload of a decodable image, generate and record:
  - a **card thumbnail**: 600px wide, aspect preserved; images already ≤ 600px wide are not upscaled (the thumbnail is then the same width as the source). *(Builder-check call: limit by width, not longest side, so the `600w` srcset descriptor stays accurate.)*
  - a **social preview image**: 1200×630 JPEG, center-cropped (`og:image`)
  - the main image's **width and height**
- Article cards, article grids/blocks, featured/latest lists use the thumbnail, with `srcset`, `width`/`height`, `loading="lazy"`, `decoding="async"`.
- The article page cover uses the main image with `width`/`height`, `fetchpriority="high"`, not lazy.
- Article pages emit Open Graph + Twitter card tags with the social preview image; all pages emit basic `og:site_name` / `og:title` / `og:description`.
- Deleting a media item removes the main file, thumbnail and social image from disk, and the DB row.
- A one-off backfill command generates variants for images uploaded before this change.

## Non-goals

- Thumbnails/srcset for generic Image, Image+Text, Gallery or Hero blocks and for images inside the article rich-text body (they keep using the main file). Only article cover images get thumbnails.
- Pruning orphaned files that aren't in `media_files`.
- Warning when deleting an image still used as an article cover (existing behaviour: it breaks; unchanged).
- Per-image alt text in the media library.

## Anti-goals

- Uploads must not fail because variant generation failed — the main upload is the priority; missing variants degrade to the main file.
- Site rebuilds must not get slower (no image processing at build time).
- No CGO / native dependencies beyond the optional `cwebp` binary PR #5 already uses.

## Approaches considered

- **A. Generate variants at upload time (chosen).** Extends PR #5's pipeline; rebuilds stay fast; needs a backfill for existing uploads and ~3 files per image.
- B. Generate at Eleventy build time (`@11ty/eleventy-img`). Covers old images automatically, but adds `sharp` (native) to the site, slows every save-triggered rebuild, duplicates images into the site output.
- C. On-demand resize endpoint with cache. Runtime cost and cache management for what is a static site.

## Design

### Storage

Migration `004_media_variants.sql` adds to `media_files`:

| column           | type    | meaning                                   |
| ---------------- | ------- | ----------------------------------------- |
| `width`          | INTEGER | main image width, 0 if not an image       |
| `height`         | INTEGER | main image height, 0 if not an image      |
| `thumb_filename` | TEXT    | thumbnail file in `$UPLOAD_DIR`, '' if none |
| `og_filename`    | TEXT    | social preview file, '' if none           |

Variant filenames are recorded explicitly (not derived by convention) because the thumbnail's format depends on whether `cwebp` is available. Naming is still `<uuid>-thumb.<ext>` and `<uuid>-og.jpg`, sharing the main file's UUID; files stay flat in `$UPLOAD_DIR`.

### Generation (backend)

In `media_upload.go`, after the main file is stored:

- Decode the **original upload bytes** (JPEG/PNG via stdlib; WebP via `golang.org/x/image/webp` for WebP uploads and the backfill). GIF, SVG and non-images get no variants.
- Resize in pure Go with `golang.org/x/image/draw` (CatmullRom).
- Thumbnail: WebP via `cwebp` (`-resize`) when available, otherwise JPEG (q 82) encoded in Go.
- Social image: scale to cover 1200×630, center-crop, encode JPEG (q 85) in Go. JPEG because some platforms (notably LinkedIn and some chat apps) handle WebP previews unreliably.
- Variant failures are logged; the upload still succeeds with empty variant columns. Any partially written variant files are removed.
- Width/height recorded from the stored main image's dimensions (post-resize) for **every decodable image, including GIF**, as a step separate from variant generation. SVG and non-images keep 0. *(Builder-check call.)*

### Deletion cleanup

`DeleteMedia` deletes the DB row, then removes the main file, `thumb_filename` and `og_filename` (each via `filepath.Base` inside `$UPLOAD_DIR`). "Not exist" is ignored; other removal errors are logged but do not fail the request. The upload path's existing rollback (remove file when the DB insert fails) is extended to remove variants too.

### Backfill

New command `backend/cmd/backfill-media`: for every `media_files` row that is a raster image (JPEG/PNG/WebP/GIF by sniffed content) and has `width = 0`, or is JPEG/PNG/WebP and has an empty `thumb_filename`/`og_filename`, read the main file, generate variants, record dimensions. Idempotent, safe to re-run; prints a summary. Documented in the README; the Docker image ships it next to `create-admin`.

### Exposing variants to the site

Public article endpoints (`/api/v1/articles`, `/api/v1/articles/:slug`) add a `cover_image` object, resolved by joining `articles.cover_image_path` to `media_files.filename`:

```json
"cover_image": { "src": "x.webp", "thumb": "x-thumb.webp", "og": "x-og.jpg", "width": 1920, "height": 1080 }
```

`cover_image_path` stays as-is for backward compatibility. When no media row matches (or variants are missing), the fields are empty/0 and templates fall back to `cover_image_path`.

### Site templates

- `partials/article-card.njk`, `partials/blocks/article-image.njk` (and the grid/featured/latest blocks that render through them): `src` = thumbnail (fallback main), `srcset` = `thumb 600w, main <width>w` when both exist, `sizes` matching the card layout, `width`/`height` attributes, `loading="lazy" decoding="async"`.
- `article.njk` cover: main image, `width`/`height`, `fetchpriority="high"`, no lazy. This applies to **both** cover paths: the hand-written `<img id="article-cover">` (no article layout) and the `article-image` block when `article.njk` renders the article layout. `article.njk` sets a context flag (e.g. `_articleHero = true`) before rendering the layout; `article-image.njk` renders the hero variant when it is set and the card variant (thumbnail, lazy) otherwise, e.g. inside `article-grid` / `article-card`. No admin or block-config change. *(Builder-check call, follows from the page-speed goal.)*
- `layouts/base.njk`: new `{% block social %}` emitting `og:site_name`, `og:title`, `og:description`, `og:type=website`, `twitter:card=summary`.
- `article.njk` overrides it: `og:type=article`, `og:url`, `og:image` (+ `og:image:width`/`height`=1200/630, `og:image:alt`), `article:published_time`, `article:tag`, `twitter:card=summary_large_image`, `twitter:image`.
- When there is no social preview image (no cover, GIF/SVG cover, cover without a media row, or a row with empty `og_filename`), `og:image`/`twitter:image` are omitted and `twitter:card` is `summary`. The main WebP file is never used as `og:image`, and there is no site-wide default share image. *(Decided by the user.)*
- Absolute URLs come from the site URL (Settings → General, `site.url`). If it is empty, `og:image`/`og:url` are omitted and the Eleventy build logs a warning once.

### Admin

- Media library and media picker grids show the thumbnail when present (faster admin), still inserting the main `/uploads/<filename>` everywhere.
- `MediaFile` TS type gains the four new fields.

## Testing

- Go unit tests: variant generation (dimensions, crop to 1200×630, JPEG fallback without `cwebp`, no variants for non-images), failure cleanup, delete removing all files, backfill idempotence, public API `cover_image` join.
- Site: build against a backend with a seeded article; check emitted `og:*` tags and card `srcset`.

## Left to the builder

Exact `sizes` attribute values per layout, the backfill's CLI flags/output format, and the precise internal function boundaries in `media_upload.go`.
