# Article Publish Date, Scheduling & Updated Date Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Let authors pick any publish date/time (past or future), publish future-dated articles automatically, and show "Updated <date>" only after real content edits on a live article.

**Architecture:** New `content_updated_at` column set by the repository when a live article's title/excerpt/body/cover changes; a minute-tick scheduler goroutine with a persisted watermark rebuilds the site when scheduled articles come due; a publish-only endpoint fixes the list toggle; a dependency-free React `DateTimePicker`; the site shows the updated date on the article page only (gated by `_articleHero`).

**Tech Stack:** Go 1.25 / Echo / SQLite, React 19 + TS, Eleventy 3 + Nunjucks.

**Spec:** `docs/superpowers/specs/2026-12-04-article-publish-date-design.md`

## Global Constraints

- Scheduler never writes to `site_settings`; its state lives in `scheduler_state`.
- `updated_at` remains the concurrency token; its semantics don't change.
- No new admin npm dependency; no native `<input type="date|datetime-local">`.
- "Live" = `published_at IS NOT NULL AND published_at <= now`.
- Updated date is shown only when `content_updated_at` is on a later calendar day (UTC date of the ISO string) than `published_at`, and never inside article cards/grids.
- UI string key `article_updated`, default `"Updated"`.

## Review Focus

- Toggling Live/Draft from the list must not wipe `is_featured` / `cover_image_path` → test in Task 2.
- Unpublish → republish must clear `content_updated_at` → test in Task 1.
- Saving a scheduled (future) article with edited body must not set `content_updated_at` → test in Task 1.
- A failed rebuild must not advance the watermark (scheduled article would otherwise never appear) → test in Task 3.
- Picker hour/minute inputs given out-of-range or empty values must clamp, never emit an Invalid Date → handled in Task 4 (`clamp` + no emit on NaN).

---

### Task 1: Migration + content-change rule in the repository

**Files:**
- Create: `backend/internal/db/migrations/005_article_schedule.sql`
- Modify: `backend/internal/models/models.go` (Article, PublicArticle), `backend/internal/models/repository.go` (scanArticleRow, articleCols, public queries, UpdateArticle)
- Test: `backend/internal/models/repository_content_updated_test.go`

**Interfaces:**
- Produces: `Article.ContentUpdatedAt *time.Time` / `PublicArticle.ContentUpdatedAt *time.Time` (JSON `content_updated_at`); `func contentChanged(old *Article, next Article) bool` (unexported); `UpdateArticle` computes and writes `content_updated_at` itself (loads the stored article inside).

- [ ] Step 1: Migration: `ALTER TABLE articles ADD COLUMN content_updated_at DATETIME;` and `CREATE TABLE IF NOT EXISTS scheduler_state (key TEXT PRIMARY KEY, value TEXT NOT NULL);`
- [ ] Step 2: Write tests (each creates an article, then calls `UpdateArticle` with the fresh stamp, then reloads):
  - `TestContentUpdated_LiveBodyEdit` → `ContentUpdatedAt != nil`
  - `TestContentUpdated_LiveFeaturedOnly` (also changes tag/slug/meta) → nil
  - `TestContentUpdated_DraftEdit` → nil
  - `TestContentUpdated_PublishSave` (draft → published + body edit) → nil
  - `TestContentUpdated_BackdatedCreate` (create with `PublishedAt` 2019) → nil
  - `TestContentUpdated_ScheduledEdit` (future date, body edit) → nil
  - `TestContentUpdated_NewTranslation` (live, add `de`) → non-nil
  - `TestContentUpdated_CoverChange` (live) → non-nil
  - `TestContentUpdated_RepublishClears` (live edit sets it; unpublish; republish) → nil after republish
- [ ] Step 3: Run `cd backend && go test ./internal/models -run ContentUpdated` → FAIL (field missing).
- [ ] Step 4: Implement. In `UpdateArticle`, load the stored article by ID first; `wasLive := live(old.PublishedAt, now)`, `isLive := live(a.PublishedAt, now)`. SQL value for `content_updated_at`: `CURRENT_TIMESTAMP` if `wasLive && isLive && contentChanged`; `NULL` if `!wasLive && isLive`; else keep the column (`content_updated_at = content_updated_at`). `contentChanged` compares the cover path and, per incoming translation, title/excerpt/body against the stored one with the same lang; a lang missing from the stored set counts as changed. Add the column to `articleCols`, `scanArticleRow`, and both public SELECTs.
- [ ] Step 5: `go test ./internal/models` → PASS (including existing concurrency tests).
- [ ] Step 6: Commit `feat(backend): track content_updated_at on live article edits`.

### Task 2: Publish-only endpoint

**Files:**
- Modify: `backend/internal/models/repository.go`, `backend/internal/api/handlers/admin.go`, `backend/cmd/server/main.go`
- Test: `backend/internal/models/repository_content_updated_test.go`

**Interfaces:**
- Produces: `func (r *Repository) SetArticlePublishedAt(ctx, id int64, publishedAt *time.Time, knownUpdatedAt string) error` (returns `ErrStaleWrite`); handler `SetArticlePublished` on `PUT /api/v1/admin/articles/:id/publish` with body `{published_at: string|null, updated_at: string}`, responds with the reloaded `Article` (+ `rebuild_warning`).

- [ ] Step 1: Tests `TestSetArticlePublishedAt_KeepsFields` (featured + cover survive, translations untouched, `published_at` set) and `TestSetArticlePublishedAt_Stale` (old stamp → `ErrStaleWrite`), `TestSetArticlePublishedAt_RepublishClears`.
- [ ] Step 2: Run → FAIL.
- [ ] Step 3: Implement the repository method (same `content_updated_at` NULL-on-going-live rule) and the handler (404 on missing, 409 on stale, rebuild like `UpdateArticle`); register the route.
- [ ] Step 4: `go test ./...` → PASS.
- [ ] Step 5: Commit `fix(backend): add publish-only endpoint so toggling status keeps article fields`.

### Task 3: Scheduler + serialized rebuilds

**Files:**
- Create: `backend/internal/api/handlers/scheduler.go`, `backend/internal/api/handlers/scheduler_test.go`
- Modify: `backend/internal/api/handlers/admin.go` (`triggerSiteRebuild` mutex), `backend/internal/models/repository.go`, `backend/cmd/server/main.go`

**Interfaces:**
- Produces: repo `GetSchedulerState(ctx, key) (string, bool, error)`, `SetSchedulerState(ctx, key, value string) error`, `CountArticlesPublishedBetween(ctx, after, upTo string) (int, error)` (strings in `2006-01-02 15:04:05` UTC); `type PublishScheduler struct{ repo; now func() time.Time; rebuild func() error }`, `func (s *PublishScheduler) Tick(ctx) error`, `func StartPublishScheduler(repo *models.Repository)` (ticks at start then every 60 s; skipped when `FOLIO_SKIP_SCHEDULER` is set).

- [ ] Step 1: Tests with a fake clock and fake rebuild: `TestTick_InitialisesWatermark` (no state → watermark = now, no rebuild), `TestTick_DueArticleRebuildsAndAdvances`, `TestTick_NothingDue`, `TestTick_RebuildFailureKeepsWatermark` (next tick rebuilds again).
- [ ] Step 2: Run `go test ./internal/api/handlers -run Tick` → FAIL.
- [ ] Step 3: Implement. Tick: capture `now`; read watermark (init + return if absent); count `published_at > wm AND published_at <= now`; if > 0 call rebuild; on success set watermark = now. Wrap `triggerSiteRebuild`'s goroutine body in a package-level `sync.Mutex`. Start from `main.go` next to `StartupMediaBackfill`.
- [ ] Step 4: `go vet ./... && go test ./...` → PASS.
- [ ] Step 5: Commit `feat(backend): publish scheduled articles with a background scheduler`.

### Task 4: DateTimePicker component

**Files:**
- Create: `admin/src/components/admin/DateTimePicker.tsx`

**Interfaces:**
- Produces: `export function DateTimePicker({ value, onChange }: { value: string | null; onChange: (iso: string) => void })`.

- [ ] Step 1: Implement per the spec sketch: trigger button showing local date + `HH:mm`; popover with days view (Monday start, ‹ › month nav, header click → year grid of 12 years with ‹ › paging), hour (0–23) and minute (0–59) text inputs clamped on blur/ArrowUp/ArrowDown, "Now" and "Done". Outside click / Escape close. Arrow keys move the focused day, Enter picks it. Emits `toISOString()`; never emits when the composed date is invalid. Theme variables only.
- [ ] Step 2: `cd admin && npm run build` → no TS errors.
- [ ] Step 3: Commit with Task 5.

### Task 5: Admin wiring

**Files:**
- Modify: `admin/src/api/types.ts`, `admin/src/api/client.ts`, `admin/src/pages/admin/ArticleEditPage.tsx`, `admin/src/pages/admin/ArticlesPage.tsx`

**Interfaces:**
- Consumes: `DateTimePicker` (Task 4), `PUT /admin/articles/:id/publish` (Task 2).
- Produces: `adminApi.setArticlePublished(id: number, published_at: string | null, updated_at: string): Promise<Article>`; `content_updated_at: string | null` on `Article` and `PublicArticle`.

- [ ] Step 1: Types + client method.
- [ ] Step 2: Editor Publish panel: checkbox unchanged; below it when published: `DateTimePicker` and a status line "Live since <date>" / "Scheduled for <date, time>"; "Content updated <date>" when `existing.content_updated_at`.
- [ ] Step 3: List: toggle uses `setArticlePublished` with the row's `updated_at`; on error show `alert(err.message)` and invalidate the list; pill shows "◷ Scheduled" (amber) when `published_at > now`; date column shows date+time for scheduled. Dashboard unchanged (builder's call: scheduled count as published).
- [ ] Step 4: `npm run build` → PASS.
- [ ] Step 5: Commit `feat(admin): pick publish date and time, show scheduled articles`.

### Task 6: Site + canvas rendering of the updated date

**Files:**
- Create: `site/lib/articleDates.js`, `site/lib/articleDates.test.js`
- Modify: `site/eleventy.config.js`, `site/src/article.njk`, `site/src/_includes/partials/blocks/article-date.njk`, `site/src/_data/i18n.js`, `backend/cmd/server/main.go` (seed `article_updated`), `admin/src/components/admin/wysiwyg/iframeRenderer.ts`, `admin/src/components/admin/wysiwyg/ArticleFieldInspector.tsx`, `admin/src/pages/admin/ArticleBuilderPage.tsx`

**Interfaces:**
- Produces: `export function showUpdatedDate(publishedAt, contentUpdatedAt): boolean` (both ISO strings or null; true iff both set and `contentUpdatedAt.slice(0,10) > publishedAt.slice(0,10)`), registered as Eleventy filter `showUpdated` taking the article; `ArticleCtx.updated?: string` in the renderer.

- [ ] Step 1: Tests: null updated → false; same day → false; later day → true; null published → false.
- [ ] Step 2: `cd site && npm test` → FAIL, implement, → PASS.
- [ ] Step 3: `article.njk`: meta row appends `<span>·</span><span>{{ i18n[lang].article_updated }} <time datetime=…>…</time></span>` when `article | showUpdated`; add `article:modified_time` meta under the same condition.
- [ ] Step 4: `article-date.njk`: when `_articleHero` and `b.config.showUpdated !== false` and `_articleCtx | showUpdated`, content becomes `"<published> · <label> <updated>"` (plain text through text.njk).
- [ ] Step 5: Renderer: `articleDateHtml` appends ` · Updated <ctx.updated>` when `ctx.updated` and `c.showUpdated !== false`; `articleCardToHtml` passes children `{...ctx, updated: undefined}`. Builder page sets `updated` with the same day rule. Inspector: "Show updated date" checkbox for `article-date`, label notes it never shows in cards.
- [ ] Step 6: `article_updated: "Updated"` in `i18n.js` defaults and the `main.go` seed.
- [ ] Step 7: `cd admin && npm run build`; `cd site && npm test`; site build against a running backend.
- [ ] Step 8: Commit `feat(site): show updated date on articles after content edits`.
