# CLAUDE.md

This file provides guidance to Claude Code (claude.ai/code) when working with code in this repository.

## Overview

Folio is a self-hostable, multilingual blog platform made of four modules shipped as one Docker image:

| Module     | Root        | Stack                                                                             |
| ---------- | ----------- | --------------------------------------------------------------------------------- |
| `backend`  | `backend/`  | Go 1.25, Echo v4, SQLite (`modernc.org/sqlite`, no CGO)                           |
| `admin`    | `admin/`    | React 19, TypeScript, Vite, TanStack Query, Tailwind v4                           |
| `site`     | `site/`     | Eleventy 3, Nunjucks, **Tailwind v3** (`tailwind.config.js`)                      |
| `commerce` | `commerce/` | Go 1.25 module `folio-commerce` (Echo v4, its own SQLite DB); opt-in shop service |

## Commands

```bash
cp .env.example .env          # JWT_SECRET is required or the server exits
make setup                    # npm install (admin, site), go mod tidy, create admin user
make dev                      # backend (:$PORT, default 8080) + Eleventy dev server (:8081); + commerce (:8090) if .env has COMMERCE_ENABLED=true
cd admin && npm run dev       # admin UI on :5173 (proxies /api and /uploads to :8080); not started by make dev
make build                    # Go binary -> dist/, admin -> admin/dist, site -> site/dist
make docker-up / docker-down
```

Backend (run from `backend/`):
```bash
go vet ./...
go test ./...
go test ./internal/models -run TestName      # single test
go run ./cmd/create-admin/main.go            # create an admin user
```

Commerce: `cd commerce && go vet ./... && go test -race ./...` (a separate Go module; it must not import `folio/...`, and `backend/` must not import it).

`scripts/local-instance.sh start|stop|reset|rebuild|api|sql` runs an isolated instance on :18080 under `.local/` (own DB, uploads and site build; login `admin` / `local-admin`; `api <METHOD> <path> [json]` makes authenticated calls). It also starts commerce on :18090 (secret in `.local/commerce_secret`, log in `.local/commerce.log`) unless `FOLIO_LOCAL_COMMERCE=0`. It never touches `backend/blog.db` or :8080. Build `admin` first so `/admin` works.

Admin: `npm run build` runs `tsc -b`, which is the only type check/lint step. There is no ESLint. `npm test` runs `node --test` on `admin/tests/` (pure helpers only, no component tests). Site: `npm test` (`node --test`) runs the unit tests in `site/lib/`.

Site: `npm run build` builds Tailwind CSS and then Eleventy. The build fetches all its data from a running backend (`BACKEND_URL`, default `http://localhost:8080`), so start the backend first.

CI (`.github/workflows/ci.yml`) runs `go vet`, `go build` and `go test` for `backend` and for `commerce`, then the admin `npm test` and `npm run build`, then a site build against a backend it starts itself.

## Architecture

**Request flow.** A single Go server (`backend/cmd/server/main.go`) serves everything:
- `/api/v1/*`: public read endpoints (`/config/*`, `/articles`, `/pages`, forms) and JWT-protected `/api/v1/admin/*`
- `/admin/*`: the built React SPA (`ADMIN_DIST`), with an `index.html` fallback
- `/uploads`: the media files
- `/shop/*` and `/api/v1/admin/shop/*`: proxied to the commerce service, only when commerce is enabled
- `/`: the static Eleventy output (`SITE_DIST`), registered last as the catch-all

**Content → static site.** The public site is fully static. Saving content in the admin calls `triggerSiteRebuild()` (`backend/internal/api/handlers/admin.go`), which runs `site/build.sh` in a goroutine. That script builds into a temp dir and swaps it atomically into `$SITE_DIST`; keep the swap logic intact if you change it. Never block the HTTP response on the rebuild. The Eleventy data files in `site/src/_data/*.js` each fetch one backend endpoint at build time. To expose new data to the site, add an API endpoint and a matching `_data` file. Two templates writing one output file fail the whole build, so custom pages may not use a built-in page's slug (`articles`, `contact`, `unsubscribe`, `products`, `search`) and articles and products may not use `index`. The backend rejects these slugs, and the `_data` files drop any that already exist. The list is kept in `backend/internal/api/handlers/reserved_slugs.go`, `site/lib/reservedSlugs.js` and `PageEditPage.tsx`; add a new built-in page to all three. Catalog data comes from `shop.js`, `products.js`, `product_categories.js` and `product_layout.js`; the product pages (`product.njk`, `products.njk`, `product-category.njk`) paginate over them and emit nothing while the catalog is off.

**Config seeding.** `config.yaml` and `theme.json` (repo root) are read **only on first boot**. `seedSettings()` in `main.go` copies them, along with the default `nav_links`, `header_sections`, `home_sections`, `ui_strings` and so on, into the `site_settings` key-value table. After that the DB is the source of truth, with one exception: on every boot `ui_strings` gets the English default of any key it lacks (`backfillUIStrings`), so a new built-in string needs adding to `defaultUIStrings` in `main.go`, to `EN_DEFAULTS` in `site/src/_data/i18n.js` and to the Translations tab. A blank translation falls back to the default language, then to English (site, emails and the admin placeholders alike). `themes/*.json` holds the four bundled presets.

**Product catalog (opt-in).** The `shop` setting (`{catalog_enabled, selling_enabled, currency, default_vat_rate_bp}`, edited in Settings → Shop and served by `/config/shop`) is a catalog switch that defaults to off. An absent `shop` setting means `{catalog_enabled: false, currency: "MKD", default_vat_rate_bp: 1800}`. While the catalog is off, the public product endpoints stay registered but return empty results (product by slug: 404), the site emits no `/products` pages, and the admin hides the Shop nav (Products, Product Layout), so a blog-only install is unchanged. Products, variants and categories live in their own tables (migration `006_products.sql`). Prices are integer minor units, VAT is in basis points, and the product page layout is the `product_sections` setting (`/config/product-layout`). Categories are managed on Shop → Categories (`ProductCategoriesPage.tsx`); the site lists them by `sort`, which the page saves for all of them in one call (`PUT /admin/product-categories/order`, one rebuild), and `GET /admin/products?category=<id>` filters the admin product list.

**Commerce (opt-in).** Cart, checkout and cash-on-delivery orders run in the separate `commerce` service, which listens on `127.0.0.1` only (`COMMERCE_PORT`, default 8090) and keeps its own DB (`COMMERCE_DB_PATH`). The service runs when the `COMMERCE_ENABLED=true` env var is set (with `COMMERCE_SECRET`, at least 32 characters, shared by both processes, and `COMMERCE_URL`; see `loadCommerceConfig()` in `main.go`). In Docker, `entrypoint.sh` runs commerce in a restart loop next to the server and defaults its `FOLIO_URL` to `http://127.0.0.1:${PORT:-8080}`. The shop service is supported in the Docker image only: the bare-server deploy (`deploy/deploy.sh`, `deploy/Caddyfile.server`) runs without it. Folio proxies `/shop/*` (canonical paths only; the checkout POST also gets `formLimit` and Turnstile, and adding to the cart is limited to 60 requests a minute per IP) and `/api/v1/admin/shop/*` → commerce `/internal/admin/*` with `Authorization: Bearer <secret>` (`shop_proxy.go`); commerce accepts `/internal/*` only from loopback with that token. Folio pushes its catalog to commerce on product save/delete, on a change of the shop currency or the languages, at startup and on "Resync catalog" (`POST /admin/shop-resync`, `commerce_sync.go`); sellability is decided by `published_at` at read time. Commerce owns carts (cookie `folio_cart`, `Path=/shop`; `COMMERCE_SECURE_COOKIES=false` for plain http; carts untouched for 30 days are swept hourly), stock (`track_stock`, `on_hand`, `reserved`: reserved at checkout, committed on ship, released on cancel), orders (numbers from 1001, public URLs by token), shipping zones (one zone per country) and the COD toggle. It never trusts a price from the browser: it recomputes every total from the synced catalog, and a checkout whose `expected_total_minor` differs gets 409 `cart_changed`. Order events go through a signed outbox to `POST /api/v1/internal/commerce/events` (`X-Folio-Signature` = hex HMAC-SHA256(secret, timestamp + "." + body), ±300 s); Folio dedupes them by event id and sends the buyer and owner emails (`commerce_events.go`, `internal/emails`). The catalog payload and the signature are duplicated in both modules and pinned by the same test vectors. With email unconfigured, sends are logged as `[email skipped] to=… subject=…`. Buyers can order only while the shop is *selling*: commerce runs and the `shop.catalog_enabled` and `shop.selling_enabled` ("Sell online") settings are both on; `/config/shop` reports `commerce` (the service runs) and `selling`. Only then does the site emit the `product-buy` and `cart-icon` blocks' output, `shop.js` and the `/{lang}/cart.html`, `checkout.html` and `order.html?t=` pages, and the admin show Shop settings and the stock column. Otherwise the public `/shop/*` routes answer 404 `shop_closed` (`ShopOpen`), and the admin keeps Orders only while commerce has orders. The admin proxy, catalog sync and order events work whenever commerce runs. With `COMMERCE_ENABLED` unset there is no commerce process, `/shop/*` falls through to the static site, and product saves make no network call.

**Block system (the cross-module part).** The home page, header, footer and custom pages are trees of blocks (`{id, type, visible, order, config, translations, children}`) stored as JSON in settings or the pages table. One block type is implemented in three places, and all three must stay in sync:
1. Admin definitions and defaults: `admin/src/components/admin/blockShared.tsx`, with an inspector in `admin/src/components/admin/wysiwyg/*Inspector.tsx`
2. The admin canvas preview: `admin/src/components/admin/wysiwyg/iframeRenderer.ts` turns blocks into HTML for the iframe, mirroring the Nunjucks output
3. The public render: `site/src/_includes/partials/blocks/<type>.njk`, dispatched by type in `site/src/page.njk`, `index.njk` and related templates

**Product blocks.** `product-grid`, `product-card` and the product family (`product-image`, `-title`, `-price`, `-excerpt`, `-category`, `-sku`, `-gallery`, `-description`) follow the same three-place rule. `product-grid` and `product-card` (palette group "Products", shown only when the catalog is on) are containers that set the product context for the family blocks placed inside them. The family also appears in the Product Layout builder (palette group "Product", product-only) and is absent from the other builders. Family partials read the product from `_productCtx` (set by `product.njk` and by grid/card) and in the canvas from `ProductCtx` in `iframeRenderer.ts`, which uses `MOCK_PRODUCTS` or the chosen sample, never the API. Bindings are by id: `product-grid` stores `category_id`, standalone `product-card` stores `productId` (slug lookups remain only as a fallback for old data). Escape product text in templates and mirror it in `iframeRenderer.ts`; format prices with `site/lib/price.js`. The shop blocks `product-buy` (options, quantity and Add to cart) and `cart-icon` (opens the cart drawer, with a count badge) follow the same three-place rule, and `shop.js` wires them on the site. `cart-icon` is in the palette group "Shop" (`commerceOnly`: shown while the shop is selling); `product-buy` is in the Product Layout's "Product" group, shown there only while the shop is selling.

**Block names, duplicate and saved patterns.** Any block may carry an admin-only `name` (shown in Layers, the inspector and the canvas label); the public templates ignore it. Duplicate (Layers button or Ctrl/Cmd+D) puts the copy right after its source with fresh ids, a cleared `elementId` and "<name> copy" (`admin/src/components/admin/wysiwyg/blockTree.ts`). Saved patterns live in the `block_patterns` setting (`blockPatternsKey` in `repository.go`), which is excluded from `settings_updated_at`; the admin reads and writes them through `admin/src/api/blockPatterns.ts` under the `["admin","block-patterns"]` query, and pattern changes (or anything else that happens mid-edit) must never invalidate or refetch `["admin","settings"]`, because the builders reset their unsaved edits when it refetches (their own save handlers do invalidate it). The palette's "Saved" group lists the patterns usable in the current builder, and inserting one into a page converts the block's `translations` text into `config`; in the other direction the text stays in `config`, which every language falls back to. Hover or keyboard focus shows a sandboxed preview (`PatternPreview.tsx`).

**Product card design.** The `product_card` setting (Product Card builder, `ProductCardBuilderPage.tsx`, product mode; served by `/config/product-card`, `_data/product_card.js`) is the block tree every product is drawn with on the product list, the category pages and the search results (`partials/product-card-design.njk`). Empty, those pages use the built-in `partials/product-card.njk`; the builder starts from `buildDefaultProductCard()`, which looks like it. Product Grid blocks keep their own card.

**Product search (static).** While the catalog is on, the build writes `/{lang}/search.json` (`search-json.njk`, entries from `site/lib/searchIndex.js`: name, url, thumbnail, formatted prices, sale flag, category ids and a search key) and the page `/{lang}/search/` (`search.njk`), and `base.njk` loads `site-assets/search.js` with the `#folio-search` config. Matching runs in the browser (`site-assets/search-core.js`, shared with the build and the tests): text is folded to a Latin "skeleton" so Cyrillic and Latin, with or without accents, match each other, and every query word must match. The `search` block (palette group "Products", same three-place rule) is a box with a dropdown of the best matches; Enter opens the search page, which reads `?q=`, `?category=` and `?sale=1` (alone: the products on sale, offered as the "On sale" built-in nav link) and draws each result with the Product Card design (below), rendered once for `searchCardProduct`, a product whose fields are `__f<name>__` tokens that `search.js` replaces (escaped); optional parts are marked `data-s` (family blocks wrap theirs while `_cardTemplate` is set) and removed when a result lacks them, and the gallery, description and buy blocks render nothing there. Its strings are the `search_*` ui strings. `base.njk` holds the single import map for module scripts (`siteImportMap`).

**Navigation links.** A nav or footer link of type `group` (Settings → Navigation, "Group (label only)") is a label that is never a link, in every nav renderer. The Sub-navigation block (`subnav-links`) has a `children` setting: `hide` (default), `show` or `expand`, honored only without `parent_key`. `site/lib/navTree.js` (`navItems`, a Nunjucks filter) resolves hrefs and the current/open state (a current parent is open too; a page link without a url is a label) for the `show` and `expand` modes (the other nav templates still resolve hrefs inline), and `iframeRenderer.ts` mirrors it. In `expand` mode `site-assets/nav.js` collapses the children and wires the toggles, so without JS they stay visible. Style through the hooks `folio-subnav`, `folio-subnav--js`, `folio-subnav-item`, `folio-subnav-link`, `folio-subnav-toggle`, `folio-subnav-children`, `folio-subnav-divider` and `has-children` and the states `is-open` and `is-current` (collapsed lists use `hidden`, kept by an `!important` rule); the block also takes `elementId` and `customClass`.

Block styling uses Tailwind classes that are built dynamically. The site keeps them through safelist patterns in `site/tailwind.config.js`, so a new dynamic class family needs a safelist entry there. The admin preview loads the site's built `tailwind.css`, `animations.js` and `slideshow.js` from `site/src/site-assets/`.

The admin preview iframe (`Canvas.tsx`) is sandboxed with `sandbox="allow-scripts"` so that admin-authored custom JS can't reach the admin token or API. Never add `allow-same-origin`. The parent can't read the iframe's DOM, so all communication goes through `postMessage` (for example the `hitTest` / `hitTestResult` round-trip for palette drops). Blocks that support `elementId` also take `customClass`, which goes on the same element in both the `.njk` template and `iframeRenderer.ts`.

**Global custom code.** Settings → Custom Code stores `custom_code` = `{css, js, site_html}`, served by `GET /api/v1/config/custom-code`. On the site, the `custom-css-inject` transform in `eleventy.config.js` adds the CSS after `#folio-theme`, and `base.njk` adds `site_html`, then the JS, then a single `folio:render` event. The canvas gets the same CSS and JS (never `site_html`) and fires `folio:render` again after every block update, so client scripts should initialize on that event. The canvas `<html>` carries `data-folio-canvas` (slideshows don't auto-advance there). The canvas iframe is as tall as its content, so `vh`, `svh`, `lvh` and `dvh` in block styles and custom CSS are rewritten to `var(--folio-vh)`, one hundredth of the editor's visible height (`canvasViewportUnits` in `iframeRenderer.ts`); `window.innerHeight` there is still the whole canvas. Escaping helpers live in `site/lib/customCode.js` and are mirrored in `iframeRenderer.ts`.

**Theming.** Theme JSON is flattened into CSS custom properties (`--color-*`, `--font-*`, `--radius-*`) and injected as `<style id="folio-theme">`. The Eleventy config does this from `/api/v1/config/theme`, and a Vite plugin in `admin/vite.config.ts` does it from `theme.json`. Use these variables instead of hard-coded colors and fonts, e.g. `className="text-(--color-accent)"` in admin.

## Backend conventions

- Emails (the order emails, the contact form notification, the test email) are rendered by `internal/emails` from `html/template` files in `internal/emails/templates/` (embedded; `layout.html` is the frame, each email defines `content`). Their words are `email_*` ui strings, so a new one needs `emails.Defaults` plus the three places above (a test checks `defaultUIStrings` against `emails.Defaults`); never write email text or HTML in Go.

- No ORM: raw SQL and manual scanning in `internal/models/repository.go`.
- Migrations are numbered SQL files in `internal/db/migrations/` (`004_*.sql`, …). They are embedded and applied automatically on `db.Open`.
- Send responses through `respondError(c, code, msg)` / `msgResponse(c, code, msg)`, and paginate with `paginationParams(c)`.
- Optimistic concurrency: article updates take `knownUpdatedAt`, and settings writes go through `SetSettingIfFresh`, which compares against `MAX(updated_at)`. Handlers turn `ErrStaleWrite` into a 409. See `repository_concurrency_test.go`.
- Uploads are flat, UUID-named files in `$UPLOAD_DIR` with no subdirectories. When `STORAGE_QUOTA_MB` is set, `UploadMedia` refuses uploads (413) once the database files plus `$UPLOAD_DIR` would exceed it (`storage_quota.go`; usage is cached for 60 s and invalidated on upload/delete). The check compares the uploaded file's size, so stored variants (optimized file, thumbnail, OG image) can take usage slightly past the limit; it is a soft limit.
- Path resolution depends on the working directory. In dev the server runs from `backend/` and finds `../config.yaml` and `../site/build.sh`. In Docker, `CONFIG_PATH`, `SITE_BUILD_SCRIPT`, `ADMIN_DIST` and `SITE_DIST` are set explicitly.

## Admin conventions

- Call the API through `adminApi.*` in `src/api/client.ts`; it redirects on a 401. The session is an HttpOnly `folio_session` cookie (`Path=/api`, `SameSite=Strict`) set by `POST /auth/login`, so JS never sees the token and the `Authorization` header is ignored. `AuthContext` learns the state from `GET /auth/me` on load, and logout calls `POST /auth/logout`. Writes to `/auth/*` and `/admin/*` must be same-origin (`SameOrigin` middleware).
- TanStack Query keys start with `["admin", ...]` for authenticated data. Public data has no prefix, e.g. `["languages"]`.
- Vite `base` is `/admin/` to match the production mount path.

## Commits

Use Conventional Commits: `<type>(<scope>): <description>` with a lowercase type. Scopes are `backend`, `admin`, `site` and `commerce`; omit the scope for cross-cutting changes. Types are `feat`, `fix`, `perf`, `refactor`, `docs`, `chore`, `ci`, `test`, `style` and `build`. Only `feat`, `fix` and `perf` reach the changelog, which git-cliff generates (`cliff.toml`). Mark breaking changes with `!` or a `BREAKING CHANGE:` footer. Releases are cut by pushing a `vX.Y.Z[-beta.N]` tag, which builds and publishes the image to ghcr.io.

Design specs and implementation plans for past features are in `docs/superpowers/`.
