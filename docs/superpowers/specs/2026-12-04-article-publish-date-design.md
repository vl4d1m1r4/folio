# Article publish date, scheduling and "updated" date — design

## Intent

Authors need to publish articles with a date other than "now": mainly backdating
(imported or late-posted articles), and also scheduling for a future date.
Separately, readers should see an "Updated <date>" only when the article's
content actually changed after it went live — not on every save.

## Current state

- `articles.published_at` exists; the API accepts any value the client sends.
  The admin only ever sends `new Date().toISOString()` (checkbox in
  `ArticleEditPage.tsx`, Live/Draft toggle in `ArticlesPage.tsx`).
- Public queries already hide articles with `published_at > datetime('now')`
  (`ListPublishedArticles`, single-article lookup in `repository.go`).
- `updated_at` is bumped on every save (it is also the optimistic-concurrency
  token, `knownUpdatedAt`). It is returned publicly but never rendered.
- Nothing rebuilds the site when a future `published_at` passes.

## Goals

1. A custom date + time picker in the article editor to set `published_at`
   to any date, past or future. Works identically in Chrome, Firefox, Safari
   (no native `<input type="date|datetime-local">`, whose UI differs per browser).
2. Scheduled publishing: a future-dated article appears on the site
   automatically within about a minute of its publish time, surviving restarts.
3. A separate `content_updated_at` timestamp, set only when reader-visible
   content changes while the article is live; shown on the site as "Updated <date>".

## Non-goals

- Scheduling for pages, or scheduled unpublishing.
- Per-language publish dates (publish date stays article-level).
- Changing `updated_at` semantics — it stays the concurrency token.

## Anti-goals

- A backdated import must not show "Updated today".
- The scheduler must not write to `site_settings` (that would bump
  `MAX(updated_at)` and make admins' settings saves fail with 409 via
  `SetSettingIfFresh`).
- No new admin npm dependency for the picker (decided: custom component).

## Approaches considered

**Scheduler**
- **1A (chosen): polling goroutine with a persisted watermark.** Every minute,
  look for articles with `watermark < published_at <= now`; if any, rebuild and
  advance the watermark. Simple, restart-safe, precision of ~1 minute is fine
  for a static site.
- 1B: precise timer armed for the next `published_at`, re-armed on every save.
  More moving parts (re-arming, restarts) for precision a static site doesn't need.
- External cron hitting an endpoint: rejected — Folio is one self-hosted image.

**"Content changed" detection**
- **2A (chosen): server-side diff in `UpdateArticle`.** Compare stored vs incoming
  content; the rule lives in one place and is independent of the client.
- 2B: admin computes dirty fields and sends a flag. Trusts the client and
  duplicates logic in the editor and the list toggle.

## Design

### Database (migration `005_article_schedule.sql`)

- `ALTER TABLE articles ADD COLUMN content_updated_at DATETIME;` (NULL = never
  updated after going live). No backfill: existing articles show no "Updated".
- `CREATE TABLE scheduler_state (key TEXT PRIMARY KEY, value TEXT NOT NULL);`
  holding `publish_watermark` (UTC `YYYY-MM-DD HH:MM:SS`, same format as other
  DATETIME columns).

### Backend: content-change detection

In `UpdateArticle` (handler) / repository:

- "Live" means `published_at IS NOT NULL AND published_at <= now`.
- A save counts as a content change only if the article is live **both before
  and after** the save (stored `published_at` and incoming `published_at`).
  Consequences: edits to drafts or scheduled articles don't count; the save
  that publishes doesn't count; a backdated import saved in one go doesn't count.
- Compared fields: per-translation `title`, `excerpt`, `body`; article-level
  `cover_image_path`; and a translation present in the incoming set but not in
  the stored one (new language). Not compared: `is_featured`, `slug`, `tag`,
  `meta_title`, `meta_description`, `published_at`, removed translations.
  Comparison is exact string equality.
- If changed: set `content_updated_at = CURRENT_TIMESTAMP` in the same UPDATE
  (still guarded by the `knownUpdatedAt` check). Otherwise leave it unchanged.
- *(Our call)* Reset: when a save takes the article from not-live to live
  (publish, republish after unpublishing, or a scheduled article's date moved
  into the past), clear `content_updated_at` to NULL. A republished article
  starts fresh, so it never shows an "Updated" date older than its publish date.
- `CreateArticle` never sets it.
- Expose `content_updated_at` (`*time.Time`, JSON `content_updated_at`) on
  `Article` and `PublicArticle`, and in every SELECT using `articleCols` or the
  public article queries.
- Rebuild trigger in `UpdateArticle` stays as is (it already rebuilds whenever
  the article is or was published). A future-dated save still triggers a rebuild
  (harmless; the article stays hidden).

### Backend: scheduler

- New file, e.g. `internal/api/handlers/scheduler.go` (or `internal/scheduler`),
  started from `main.go` as a goroutine after the server is configured
  (alongside `StartupMediaBackfill`). Disable-able with an env var
  `FOLIO_SKIP_SCHEDULER` for tests, mirroring `FOLIO_SKIP_STARTUP_BACKFILL`.
- On start: read `publish_watermark`; if missing, initialise it to now (fresh
  installs and upgrades don't trigger a spurious rebuild).
- Every 60 s (and once at start, to catch articles that came due while the
  server was down):
  `SELECT COUNT(*) FROM articles WHERE published_at > ? AND published_at <= datetime('now')`
  with the watermark. If > 0, call `triggerSiteRebuild()` and wait for it; on
  success set the watermark to the `now` captured before the query. On failure
  log and leave the watermark, so the next tick retries.
- Writes go only to `scheduler_state`, never to `site_settings`.
- *(Our call)* Serialize rebuilds: `site/build.sh` deletes any
  `$SITE_DIST.tmp.*` on start, so two concurrent runs can break each other.
  The scheduler adds a new source of concurrent rebuilds, so
  `triggerSiteRebuild()` gets a package-level mutex (a call made while one is
  running waits for it, then runs).

### Backend: publish-only endpoint (fixes the list toggle)

*(Our call, found during review)* The Articles list Live/Draft toggle is
broken today: it sends only `{published_at}` to `PUT /admin/articles/:id`, so
`updated_at` binds as zero time and every toggle fails with 409. Relaxing that
would also wipe `is_featured`/`cover_image_path`, and the new content diff
would misfire on the partial payload.

- New `PUT /admin/articles/:id/publish` taking `{published_at: string|null, updated_at}`.
  It updates only `published_at` (plus `updated_at`, and the
  `content_updated_at` reset rule above), guarded by `knownUpdatedAt` → 409.
  It never runs the content diff. It triggers a rebuild like `UpdateArticle`.
- `ArticlesPage.tsx` uses it via a new `adminApi.setArticlePublished(id, publishedAt, updatedAt)`,
  sending the row's `updated_at`. On 409 it shows the conflict message and refetches the list.

### Admin: `DateTimePicker` component

New `admin/src/components/admin/DateTimePicker.tsx`, no dependencies beyond
React and `lucide-react`:

```
 [ 📅  Mar 14, 2019 · 09:30        ▾ ]
 ┌──────────────────────────────────┐
 │  ‹   March 2019   ›              │
 │  Mo Tu We Th Fr Sa Su            │
 │               1  2  3            │
 │   4  5  6  7  8  9 10            │
 │  11 12 13 [14] 15 16 17          │
 │  ...                             │
 │  Time  [09] : [30]               │
 │  [Now]                 [Done]    │
 └──────────────────────────────────┘
```

- Props: `value: string | null` (ISO UTC), `onChange(iso: string)`.
- Displays and edits in the browser's local time zone; emits UTC ISO.
- Calendar grid built from `Date` math; week starts Monday; month/year
  navigation (‹ › plus a clickable month-year header that switches to a year
  grid, so jumping to e.g. 2015 is quick). Hours 00–23 and minutes as two
  numeric text inputs (clamped, arrow keys increment). "Now" shortcut.
- Popover positioned under the trigger, closes on outside click / Escape.
  Keyboard: arrow keys move the focused day, Enter selects.
- Styling with theme variables (`--color-accent`, `--color-border`, …), like
  the rest of the admin.

### Admin: wiring

- `ArticleEditPage.tsx` "Publish Status" panel: keep the Published checkbox
  (checking sets now, unchecking sets null). When published, show the
  `DateTimePicker` below it, plus a status line: "Live since <date>" when
  `published_at <= now`, "Scheduled for <date, time>" when in the future.
  If `content_updated_at` is set, show "Content updated <date>" (read-only).
- `ArticlesPage.tsx` (uses the publish-only endpoint above): the status pill shows a third state "◷ Scheduled" for
  future dates (click still toggles to Draft). "Published At" column shows date
  and time for scheduled ones.
- `DashboardPage.tsx`: count scheduled articles as neither "Published" nor
  "Draft" only if trivial; otherwise leave counts as is (builder's call).
- `types.ts`: add `content_updated_at: string | null` to the article types.

### Site

- Display rule everywhere (our call): show the updated date only when
  `content_updated_at` is set **and** falls on a later calendar day than
  `published_at`. Same-day fixes don't produce "Updated <same date>".
  Implement it as one Eleventy filter (e.g. `showUpdated(article)`) and mirror
  it in `iframeRenderer.ts`.
- `article.njk` meta row: after the publish `<time>`, when the rule holds,
  render
  `· <span>{{ updatedLabel }} <time datetime="…">{{ … | localizedDate(lang) }}</time></span>`.
  Add `<meta property="article:modified_time" content="{{ article.content_updated_at }}">`
  when set.
- Label: new `ui_strings` key `article_updated` (default "Updated"), added to the
  seed default in `main.go` and to the defaults in `site/src/_data/i18n.js`, which
  already fills in keys missing from older installs.
- `article-date` block: new boolean config `showUpdated`. *(Our call)* A missing
  key counts as `true`, so existing article layouts pick it up. Inside
  `article-card` / `article-grid` the updated date is **never** shown, whatever
  the flag says: the card templates set a context marker (e.g. `_inCard`)
  next to `_articleCtx`, and `iframeRenderer.ts` passes the same flag when
  rendering card children. The inspector hides the toggle in card context.
  When enabled and the display rule holds, append the updated label + date.
  Implemented in all three block places: `blockShared.tsx` default + the
  inspector for article-date (`ArticleFieldInspector.tsx`),
  `iframeRenderer.ts`, and `partials/blocks/article-date.njk`. Preview data in
  `ArticleBuilderPage.tsx` needs a sample updated date.
- Article cards keep only the publish date.

## Testing

- Go: repository/handler tests for the content-change rule (draft edit, publish
  save, backdated create, live edit of body, live edit of only featured/tags,
  new translation, scheduled article edit, unpublish → republish clears it), that
  `knownUpdatedAt` still gates the write, and for the publish-only endpoint
  (toggle leaves featured/cover/content untouched; stale `updated_at` → 409). Scheduler tick logic tested with an injected clock and a
  rebuild func (watermark init, due article → rebuild + advance, rebuild failure
  → no advance).
- Admin: `npm run build` (tsc). Manually check the picker in Chrome, Firefox
  and Safari/WebKit.
- Site: `node --test` for the `showUpdated` filter (same day, later day, null). Build against a backend with a live-updated and a scheduled article.

## Left to the builder

- Exact file/package for the scheduler and how the tick logic is made testable.
- Popover positioning details and visual polish of the picker.
- Dashboard handling of scheduled articles.
