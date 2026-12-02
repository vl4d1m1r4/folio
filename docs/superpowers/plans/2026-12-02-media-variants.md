# Media Variants Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Every uploaded image gets a card thumbnail, a 1200×630 social preview JPEG and recorded dimensions. The public site uses them for fast article listings and Open Graph/Twitter tags. Deleting media removes every generated file.

**Architecture:** A new `backend/internal/media` package reads the *stored main file* and writes variants next to it. Both the upload handler (on top of PR #5's `storeMediaUpload`) and a new `backfill-media` command call it. `media_files` gains four columns. Public article endpoints join them in as `cover_image`, and the Eleventy templates consume that.

**Tech Stack:** Go 1.25, `golang.org/x/image` (`draw`, `webp`), stdlib `image/jpeg|png|gif`, optional `cwebp` binary; Eleventy 3 / Nunjucks; React 19 admin.

**Spec:** `docs/superpowers/specs/2026-12-02-media-variants-design.md`

## Global Constraints

- No CGO, and no native dependency beyond the optional `cwebp` binary.
- Thumbnail: 600px wide, aspect ratio preserved, never upscaled. WebP via `cwebp` when available, else JPEG quality 82.
- Social image: exactly 1200×630, scaled to cover and center-cropped, JPEG quality 85.
- Variant names share the main file's UUID: `<uuid>-thumb.webp|.jpg`, `<uuid>-og.jpg`, flat in `$UPLOAD_DIR`.
- Dimensions are recorded for every decodable raster image (JPEG/PNG/WebP/GIF). Variants are made only for JPEG/PNG/WebP. SVG and non-images get 0 and ''.
- A failed variant generation never fails the upload. Partial variant files are removed.
- The main WebP file is never used as `og:image`. With no social image: omit `og:image`/`twitter:image` and use `twitter:card=summary`.
- `og:image`/`og:url` need `site.url`. When it is empty, omit them and warn once at build time.
- `cover_image_path` stays in all API responses unchanged.
- Commits use Conventional Commits with scope `backend` / `admin` / `site`.

## Review Focus

1. **Cover with no matching media row** (deleted from the library, or a path typed by hand): `cover_image.src` falls back to `cover_image_path`, `thumb`/`og` are empty, and the page renders with no `og:image`. Test in Task 5.
2. **`cwebp` not installed:** the main file is the original PNG/JPEG, the thumbnail is `-thumb.jpg`, and the social image is still made. Test in Task 2.
3. **Small source image (300×200):** the thumbnail stays 300×200 (no upscale) and the social image is still 1200×630. Test in Task 2.
4. **Deleting when a variant file is already missing from disk:** returns 204, and the remaining files and the row are removed. Test in Task 3.
5. **Running the backfill twice:** the second run processes 0 rows, including a GIF that has dimensions but can never have variants. Test in Task 4.

---

### Task 1: Schema and repository support for variant columns

**Files:**
- Create: `backend/internal/db/migrations/004_media_variants.sql`
- Modify: `backend/internal/models/models.go` (`MediaFile`)
- Modify: `backend/internal/models/repository.go` (media section, ~line 489)
- Test: `backend/internal/models/repository_media_test.go`

**Interfaces:**
- Produces:
  - `MediaFile` gains `Width int json:"width"`, `Height int json:"height"`, `ThumbFilename string json:"thumb_filename"`, `OGFilename string json:"og_filename"`
  - `CreateMediaFile` persists the four new fields
  - `ListMediaFiles` and `GetMediaFile` scan them
  - `(*Repository) UpdateMediaVariants(ctx context.Context, id int64, width, height int, thumb, og string) error`
  - `(*Repository) ListAllMediaFiles(ctx context.Context) ([]MediaFile, error)`, ordered by id

- [ ] **Step 1: Write failing tests** in package `models_test`. Reuse the `openTestDB` helper from `repository_concurrency_test.go`.
  - `TestMediaFile_VariantColumnsRoundTrip`: create with `Width:1920, Height:1080, ThumbFilename:"a-thumb.webp", OGFilename:"a-og.jpg"`. `GetMediaFile` returns the same four values.
  - `TestUpdateMediaVariants`: create with zero values, call `UpdateMediaVariants(ctx, id, 800, 600, "b-thumb.jpg", "b-og.jpg")`. `GetMediaFile` reflects it, and `ListAllMediaFiles` returns 1 item with the same values.
- [ ] **Step 2: Run** `cd backend && go test ./internal/models -run 'MediaFile|MediaVariants'`. Expected: FAIL (compile errors on unknown fields).
- [ ] **Step 3: Implement.** The migration adds `width INTEGER NOT NULL DEFAULT 0`, `height INTEGER NOT NULL DEFAULT 0`, `thumb_filename TEXT NOT NULL DEFAULT ''` and `og_filename TEXT NOT NULL DEFAULT ''` with four `ALTER TABLE media_files ADD COLUMN` statements. Update the struct, the three existing queries and the two new methods.
- [ ] **Step 4: Run** `go test ./internal/models`. Expected: PASS, including the existing concurrency tests.
- [ ] **Step 5: Commit** `feat(backend): add media variant columns`

### Task 2: `media` package for dimension probing and variant generation

**Files:**
- Create: `backend/internal/media/variants.go`, `backend/internal/media/cwebp.go`
- Test: `backend/internal/media/variants_test.go`
- Modify: `backend/go.mod`, `go.sum` (`go get golang.org/x/image`)

**Interfaces:**
- Produces:
  ```go
  package media
  const ThumbWidth = 600; const OGWidth, OGHeight = 1200, 630
  const ThumbJPEGQuality = 82; const OGJPEGQuality = 85; const ThumbWebPQuality = 82
  var ErrWebPUnavailable = errors.New("webp encoder unavailable")
  // WebPEncoder writes img as WebP to dstPath, or returns ErrWebPUnavailable.
  type WebPEncoder func(img image.Image, dstPath string, quality int) error
  type Result struct { Width, Height int; ThumbFilename, OGFilename string }
  // Process reads uploadDir/filename and records its dimensions. For JPEG/PNG/WebP
  // it also writes the thumbnail and the social image. Non-images and SVG return a
  // zero Result and nil. If variant generation fails, it returns a Result that still
  // has Width/Height set, plus the error, and leaves no partial variant files behind.
  func Process(uploadDir, filename string, enc WebPEncoder) (Result, error)
  // NeedsProcessing reports whether the backfill should (re)process mf. It takes
  // primitive fields so it doesn't import models.
  func NeedsProcessing(mimeType string, width int, thumb, og string) bool
  // RemoveFiles deletes each non-empty name, taken through filepath.Base, from
  // uploadDir. It ignores "not exist" and logs other errors.
  func RemoveFiles(uploadDir string, names ...string)
  // CWebP is the production encoder. It writes img as a temp PNG and runs
  // `cwebp -quiet -q <quality> -metadata none`. It maps exec.ErrNotFound to
  // ErrWebPUnavailable and writes the output with mode 0644.
  func CWebP(img image.Image, dstPath string, quality int) error
  ```
- `Process` sniffs the content type from the file bytes, as PR #5 does with `http.DetectContentType`. It registers decoders via blank imports of `image/jpeg`, `image/png`, `image/gif` and `golang.org/x/image/webp`, and resizes with `draw.CatmullRom`. Thumbnail height is `round(h*600/w)`, or the source size when `w <= 600`. The social image scales by `max(1200/w, 630/h)` and center-crops.
- `NeedsProcessing` returns true when the type is raster (`image/jpeg|png|webp|gif`) and `width == 0`, or when it is `image/jpeg|png|webp` and `thumb == "" || og == ""`.

- [ ] **Step 1: Write failing tests.** Generate fixtures in-test with `image/png` / `image/jpeg`, as `pngData` in PR #5's `media_upload_test.go` does. The fake encoder `fakeWebP` writes `"RIFF....WEBP"` bytes.
  - `TestProcess_LargePNG`: 2400×1200 → `Width 2400, Height 1200`, `ThumbFilename == "<base>-thumb.webp"`, `OGFilename == "<base>-og.jpg"`. Decoding the og file gives 1200×630. The thumbnail image the encoder receives has bounds 600×300.
  - `TestProcess_SmallImageNotUpscaled`: 300×200 → the thumbnail the encoder receives is 300×200, and the og file decodes to 1200×630.
  - `TestProcess_WebPUnavailableFallsBackToJPEG`: an encoder returning `ErrWebPUnavailable` gives `ThumbFilename == "<base>-thumb.jpg"`, which decodes as JPEG with width 600.
  - `TestProcess_GIFDimensionsOnly`: a 40×30 GIF gives `Result{Width:40, Height:30}`, with no variant files in the dir.
  - `TestProcess_NonImage`: a text file gives a zero `Result`, a nil error and no new files.
  - `TestProcess_EncoderFailureCleansUp`: an encoder that writes a partial file and then returns `errors.New("boom")` gives an error, `Width`/`Height` still set, and the dir holds only the main file.
  - `TestNeedsProcessing`: table-driven:
    - gif + width 40 → false
    - gif + 0 → true
    - png + 100 + both variants → false
    - png + 100 + og "" → true
    - `text/plain` + 0 → false
    - `image/svg+xml` + 0 → false
  - `TestRemoveFiles_IgnoresMissing`: given one existing and one missing name, the existing file is gone and nothing panics.
  - `TestCWebP` (skip if `cwebp` isn't on PATH): the output starts with RIFF/WEBP and has mode 0644.
- [ ] **Step 2: Run** `go test ./internal/media`. Expected: FAIL (package doesn't exist).
- [ ] **Step 3: Implement** `variants.go` and `cwebp.go` to the interfaces above.
- [ ] **Step 4: Run** `go test ./internal/media && go vet ./...`. Expected: PASS.
- [ ] **Step 5: Commit** `feat(backend): generate image thumbnails and social preview variants`

### Task 3: Wire variants into upload and delete

**Files:**
- Modify: `backend/internal/api/handlers/admin.go` (`UploadMedia`, `DeleteMedia`)
- Test: `backend/internal/api/handlers/media_handlers_test.go`

**Interfaces:**
- Consumes: `media.Process`, `media.RemoveFiles`, `media.CWebP`, and Task 1's repository fields.
- Produces: `AdminHandler` fields `webp media.WebPEncoder` (default `media.CWebP`) and `optimize imageOptimizer` (default PR #5's `optimizeImageWithCWebP`), both set in `NewAdminHandler`. Tests overwrite them.

Behaviour:
- **`UploadMedia`:** after `storeMediaUpload` succeeds, call `media.Process(h.uploadDir, stored.Filename, h.webp)`. On error, `log.Printf("[media] variants for %q: %v", ...)` and continue with whatever `Result` came back. Fill the four `MediaFile` fields. If `CreateMediaFile` fails, call `media.RemoveFiles(uploadDir, stored.Filename, res.ThumbFilename, res.OGFilename)`.
- **`DeleteMedia`:** get the row, `DeleteMediaFile`, then `media.RemoveFiles(uploadDir, mf.Filename, mf.ThumbFilename, mf.OGFilename)`, then return 204. The row is deleted first so a failed file removal can't leave a row pointing at missing files.

- [ ] **Step 1: Write failing tests.** Use echo's `httptest` with `models.NewRepository(db.Open(":memory:"))` and `t.TempDir()` as the upload dir.
  - `TestUploadMedia_RecordsVariants`: multipart upload of a 2400×1200 PNG with `h.optimize` set to a fake that writes a real 1920×960 PNG to `dstPath`, and `h.webp` set to a fake encoder. The JSON response has `width>0`, a non-empty `thumb_filename` and `og_filename`, and all three files exist on disk.
  - `TestUploadMedia_VariantFailureStillSucceeds`: a fake encoder returning `errors.New("boom")` gives 201. `thumb_filename` and `og_filename` are empty and `width>0`.
  - `TestDeleteMedia_RemovesAllFiles`: seed a row plus three files. DELETE gives 204, the dir is empty and `GetMediaFile` returns nil.
  - `TestDeleteMedia_MissingVariantOnDisk`: seed a row whose `og_filename` file doesn't exist. DELETE gives 204, and the main and thumbnail files are gone.
- [ ] **Step 2: Run** `go test ./internal/api/handlers -run 'UploadMedia|DeleteMedia'`. Expected: FAIL.
- [ ] **Step 3: Implement** as described, passing `h.optimize` to `storeMediaUpload`.
- [ ] **Step 4: Run** `go test ./... && go vet ./...`. Expected: PASS.
- [ ] **Step 5: Commit** `feat(backend): create variants on upload and remove them on delete`

### Task 4: `backfill-media` command

**Files:**
- Create: `backend/cmd/backfill-media/main.go`, `backend/cmd/backfill-media/backfill.go`
- Test: `backend/cmd/backfill-media/backfill_test.go`
- Modify: `Dockerfile` (build and copy `/app/backfill-media` next to `create-admin`), `README.md` (one short section next to the `create-admin` docs, ~line 233)

**Interfaces:**
- Consumes: `Repository.ListAllMediaFiles`, `UpdateMediaVariants`, `media.NeedsProcessing`, `media.Process`, `media.CWebP`.
- Produces: `func run(ctx context.Context, repo *models.Repository, uploadDir string, enc media.WebPEncoder, out io.Writer) (processed, failed int, err error)`. `main` parses `-db` (default `$DB_PATH` or `./blog.db`) and `-uploads` (default `$UPLOAD_DIR` or `./uploads`), loads `.env` like the server, and prints `processed N, failed M`.

- [ ] **Step 1: Write failing tests**
  - `TestRun_ProcessesAndIsIdempotent`: seed a PNG row (zero variants), a GIF row and a text row, with files. The first `run` gives `processed == 2`; the PNG row then has both variants and the GIF row has `width 40`. The second `run` gives `processed == 0`.
  - `TestRun_MissingMainFileCountsAsFailed`: a PNG row with no file on disk gives `failed == 1` and a nil `err`.
- [ ] **Step 2: Run** `go test ./cmd/backfill-media`. Expected: FAIL.
- [ ] **Step 3: Implement.** Persist `Result` via `UpdateMediaVariants` even when `Process` returned an error but set dimensions.
- [ ] **Step 4: Run** `go test ./... && CGO_ENABLED=0 go build ./...`. Expected: PASS.
- [ ] **Step 5: Commit** `feat(backend): add backfill-media command for existing uploads`

### Task 5: Expose `cover_image` on public article endpoints

**Files:**
- Modify: `backend/internal/models/models.go` (`PublicArticle`), `backend/internal/models/repository.go` (`ListPublishedArticles`, `GetPublishedArticleBySlug`)
- Test: `backend/internal/models/repository_media_test.go`

**Interfaces:**
- Produces: `type CoverImage struct { Src string json:"src"; Thumb string json:"thumb"; OG string json:"og"; Width int json:"width"; Height int json:"height" }`, and `PublicArticle.CoverImage CoverImage json:"cover_image"` (not a pointer; always present).
- Both queries add `LEFT JOIN media_files m ON m.filename = a.cover_image_path` and select `COALESCE(m.thumb_filename,''), COALESCE(m.og_filename,''), COALESCE(m.width,0), COALESCE(m.height,0)`. `Src` is `cover_image_path`. Check that the COUNT query and pagination are unaffected (filename is unique per upload).

- [ ] **Step 1: Write failing tests**
  - `TestPublishedArticle_CoverImageJoined`: create a media row `x.webp` with variants and 1920×1080, plus a published article with `cover_image_path "x.webp"`. Both `GetPublishedArticleBySlug` and `ListPublishedArticles` return `CoverImage{Src:"x.webp", Thumb:"x-thumb.webp", OG:"x-og.jpg", Width:1920, Height:1080}`.
  - `TestPublishedArticle_CoverImageNoMediaRow`: `cover_image_path "gone.png"` with no row gives `CoverImage{Src:"gone.png"}` with everything else zero.
- [ ] **Step 2: Run** `go test ./internal/models -run CoverImage`. Expected: FAIL.
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run** `go test ./...`. Expected: PASS.
- [ ] **Step 5: Commit** `feat(backend): include cover image variants in public article API`

### Task 6: Site — thumbnails, hero cover and social meta tags

**Files:**
- Modify: `site/src/_includes/layouts/base.njk`, `site/src/article.njk`, `site/src/_includes/partials/article-card.njk`, `site/src/_includes/partials/blocks/article-image.njk`, `site/src/_includes/partials/blocks/image.njk`, `site/src/_includes/partials/blocks/article-grid.njk`, `site/src/_includes/partials/blocks/article-card.njk`, `site/src/_data/site.js`

**Interfaces:**
- Consumes: `article.cover_image` from Task 5. Templates must tolerate it being absent (older backend) by falling back to `cover_image_path`.
- Produces: the template variable `_articleHero`. `article.njk` sets it to `true` right after `{%- set _articleCtx = article -%}`. `blocks/article-grid.njk` (inside the loop) and `blocks/article-card.njk` (at the top) set it to `false`.
- New optional `image.njk` config keys: `srcset`, `sizes`, `imgWidth`, `imgHeight`, `eager` (bool). When set, emit the attributes. `eager` gives `fetchpriority="high"` and no `loading="lazy"`; otherwise `loading="lazy" decoding="async"`. The non-aspect-ratio `<img>` branch currently has no `loading` attribute; it gets the same rule. Existing Image blocks are unaffected because the keys are absent.

Rendering rules:
- **Card image** (`partials/article-card.njk`, and `article-image.njk` when `_articleHero` isn't true):
  - `src` = `/uploads/` + (`cover_image.thumb` or `cover_image_path`)
  - when `thumb` and `width` exist, `srcset` = `/uploads/<thumb> <min(600,width)>w, /uploads/<src> <width>w` and `sizes="(min-width: 1024px) 33vw, (min-width: 768px) 50vw, 100vw"`
  - `width`/`height` attributes are the thumbnail size `min(600,w)` × `round(h*min(600,w)/w)` when known
  - `loading="lazy" decoding="async"`
- **Hero** (`article.njk`'s `#article-cover`, and `article-image.njk` when `_articleHero` is true): main `src`, `width`/`height` when known, `fetchpriority="high"`, no lazy.
- **`base.njk`:** add `{% block social %}` inside `<head>` with `og:site_name`, `og:title` (= page `<title>` text via a `socialTitle` variable defaulting to `site.name`), `og:description`, `og:type=website`, `twitter:card=summary`.
- **`article.njk`** overrides `social`:
  - `og:type=article`, `og:title`, `og:description` (`meta_description or excerpt`)
  - `article:published_time` (ISO), `article:tag`
  - if `site.url`: `og:url = site.url|trimEnd("/") + "/" + lang + "/articles/" + slug + ".html"`
  - if `site.url and cover_image.og`: `og:image` (absolute), `og:image:width 1200`, `og:image:height 630`, `og:image:alt = title`, `twitter:card=summary_large_image`, `twitter:image`
  - otherwise `twitter:card=summary`
  - Escape every value (Nunjucks autoescape is on; don't use `| safe`).
- **`_data/site.js`:** after a successful fetch, if `!data.url`, `console.warn("[folio] site.url is empty — og:image and og:url tags will be omitted.")`. The data file is evaluated once per build, so this warns once.

- [ ] **Step 1: Write the end-to-end check script** `site/scripts/check-media-seo.sh`, kept in the repo for reviewers. In order, it:
  1. uses a temp dir
  2. writes a temp `config.yaml` with `site.url: "https://example.test"`
  3. builds and starts `backend` with `CONFIG_PATH`, `DB_PATH`, `UPLOAD_DIR` and `JWT_SECRET` set
  4. runs `create-admin -db $DB -user admin -pass test1234`
  5. logs in via `POST /api/v1/auth/login`
  6. uploads a 2400×1200 PNG generated with `python3 -c` or Go to `/api/v1/admin/media`
  7. creates a published article (`published_at` = now − 1h) with that `filename` as `cover_image_path`
  8. builds the site with `SITE_DIST=$TMP/dist bash site/build.sh`
  9. asserts with `grep` that the article HTML contains `og:image" content="https://example.test/uploads/` + `-og.jpg`, `summary_large_image` and `fetchpriority="high"`, and that `$TMP/dist/en/articles/index.html` contains `-thumb.` and `srcset=`
  10. kills the backend on exit
- [ ] **Step 2: Run** `bash site/scripts/check-media-seo.sh`. Expected: FAIL on the first `og:image` assertion.
- [ ] **Step 3: Implement** the template changes above.
- [ ] **Step 4: Run** `bash site/scripts/check-media-seo.sh`. Expected: PASS. Then run it with `site.url` empty (script flag `--no-url`): no `og:image`, `twitter:card" content="summary"` present, and the build log contains the warning.
- [ ] **Step 5: Commit** `feat(site): use image thumbnails and add social meta tags`

### Task 7: Admin — types and thumbnails in media grids

**Files:**
- Modify: `admin/src/api/types.ts` (`MediaFile`: `width: number; height: number; thumb_filename: string; og_filename: string`), `admin/src/pages/admin/MediaPage.tsx`, `admin/src/components/admin/MediaPickerModal.tsx`

Behaviour: grid previews use `/uploads/${f.thumb_filename || f.filename}` with `loading="lazy"`. Everything that *inserts* or copies a URL (copy-URL button `MediaPage.tsx:34` and `:109`, picker callbacks) keeps using `f.filename`. `iframeRenderer.ts` is intentionally unchanged, since the spec's non-goals rule out block thumbnails in the preview.

- [ ] **Step 1: Implement** the type and the two grid `src` changes.
- [ ] **Step 2: Run** `cd admin && npm run build`. Expected: exit 0 with no `tsc` errors.
- [ ] **Step 3: Manual check:** with `make dev` and `npm run dev`, upload an image. The Network tab shows the grid loading `-thumb.`, and "copy URL" still yields the main file.
- [ ] **Step 4: Commit** `feat(admin): show media thumbnails in library and picker`

---

Final verification (whole branch): `cd backend && go vet ./... && go test ./...`, `cd admin && npm run build`, `bash site/scripts/check-media-seo.sh`.
