# Shop Stage 2 — Cart, Checkout, Orders Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Let a Folio shop sell: a persistent cart, a checkout with shipping by zone and cash on delivery, orders with stock that can't be oversold, order emails, and Orders / Shop settings in the Folio admin. All of it is behind a deployment switch, so blog-only and catalog-only installs are unchanged.

**Architecture:** A new Go module `commerce/` runs as its own process (`127.0.0.1:8090`, own SQLite file) in the same Docker image. Folio reverse-proxies `/shop/*` to it for the buyer-facing API, and proxies `/api/v1/admin/shop/*` to its `/internal/admin/*` for the admin, adding a shared bearer secret. Folio pushes product variants to commerce on every product save. Commerce prices carts and orders only from that copy, and reports order events back to Folio through signed webhooks; Folio sends the emails. The static site gets `product-buy` and `cart-icon` blocks, a cart drawer and cart / checkout / order pages driven by `site-assets/shop.js`.

**Tech Stack:** Go 1.25 / Echo v4 / SQLite (`modernc.org/sqlite`, no CGO) in both modules, React 19 + TanStack Query + Tailwind v4 (admin), Eleventy 3 + Nunjucks + Tailwind v3 (site), browser ES modules for `shop.js`, `node --test`.

**Spec:** `docs/superpowers/specs/2026-12-08-web-shop-design.md` (stage 2 = "Cart, checkout, orders"; read "Architecture", "Data ownership", "Catalog sync", "Folio side → API / Admin / Blocks / Site", "Commerce side" except Payments, "Webhooks to Folio"). Stage 1 (catalog) is finished on this branch; its plan is `docs/superpowers/plans/2026-12-08-shop-catalog.md`.

## Global Constraints

- All work stays on branch `feat/web-shop`. Never merge or push to `main`.
- `commerce/` is its own Go module (`module folio-commerce`, `go 1.25`) with `github.com/labstack/echo/v4` and `modernc.org/sqlite`. It must not import `folio/...` packages, and `backend/` must not import it. Shared formats (catalog payload, webhook signature) are duplicated and pinned by the same test vectors on both sides.
- Commerce conventions mirror `backend/`: raw SQL, embedded numbered migrations (`commerce/internal/db/migrations/001_init.sql`), JSON errors `{"error": "<message>", "code": "<code>"}`.
- Commerce DB DSN: `file:<path>?_pragma=foreign_keys(1)&_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_txlock=immediate`, so every write transaction is `BEGIN IMMEDIATE`.
- Money: integer minor units (`*_minor`), prices VAT-inclusive, one currency (Folio's `shop.currency`, pushed to commerce). Unit price of a variant = `sale_price_minor` if set, else `price_minor`.
- VAT per line = `round(gross × rate / (10000 + rate))`, rounding half away from zero, on the line total (unit × qty). Shipping VAT uses the `shipping_vat_rate_bp` setting (default 1800).
- **Never trust the browser:** commerce recomputes every price and total from its synced catalog. A checkout whose `expected_total_minor` differs from the recomputed total gets 409 `cart_changed`.
- Env vars:
  - Folio: `COMMERCE_ENABLED` (`"true"` enables), `COMMERCE_SECRET` (required when enabled; Folio exits with an error if it is shorter than 32 characters), `COMMERCE_URL` (default `http://127.0.0.1:8090`).
  - Commerce: `COMMERCE_PORT` (default `8090`), `COMMERCE_DB_PATH` (default `./commerce.db`; Docker `/storage/commerce.db`), `COMMERCE_SECRET` (required, ≥32 chars, else exit 1), `FOLIO_URL` (webhook target, default `http://127.0.0.1:8080`), `COMMERCE_SECURE_COOKIES` (default `true`; the local instance sets `false`).
  - Commerce always listens on `127.0.0.1`.
- Trust:
  - Folio → commerce `/internal/*` calls carry `Authorization: Bearer <COMMERCE_SECRET>`. Commerce accepts `/internal/*` only from a loopback remote address **and** with that token; otherwise it returns 401 `{"error":"unauthorized","code":"unauthorized"}`.
  - Folio's `/shop/*` proxy never forwards a path outside `/shop/`.
- Webhooks:
  - Commerce → Folio `POST /api/v1/internal/commerce/events` with headers `X-Folio-Timestamp` (unix seconds) and `X-Folio-Signature` = lowercase hex `HMAC-SHA256(COMMERCE_SECRET, timestamp + "." + body)`.
  - Folio rejects a bad signature, or a timestamp more than 300 s away from now, with 401.
  - Test vector (both modules): secret `test-secret-0123456789abcdef0123456789`, timestamp `1765000000`, body `{"id":"evt_1"}` → `1d2f525f43dd250e9551166c1ef6c77ead946d60faef8d0a46b35e5ec460fb6b`.
- Cart cookie: `folio_cart`, 32 random bytes base64url (raw), `HttpOnly`, `SameSite=Lax`, `Path=/shop`, `Max-Age=2592000` (30 days), renewed on every cart response, `Secure` when `COMMERCE_SECURE_COOKIES` is true. Commerce stores only the SHA-256 of the token.
- Order statuses in this stage: `awaiting_fulfillment` (COD, new) → `shipped` → `completed`; `cancelled` from `awaiting_fulfillment`; `refunded` from `completed`. Order numbers start at `1001`. Public order URLs use `public_token` (24 random bytes, base64url), never the number.
- Stock:
  - Each variant has `track_stock` (default **false**, meaning always available), `on_hand` and `reserved`.
  - Available = `on_hand − reserved` when tracked.
  - Checkout reserves (`reserved += qty`). `→ shipped` commits (`on_hand −= qty`, `reserved −= qty`). `→ cancelled` releases (`reserved −= qty`). All of these happen in one transaction with the status change.
- Blog-only and catalog-only installs (`COMMERCE_ENABLED` unset) behave exactly as now: no commerce process, `/shop/*` falls through to the static site (404), no Orders / Shop settings nav, no `shop.js`, no cart/checkout/order pages, `/config/shop` reports `"commerce": false`, and product saves make no network call.
- Admin: API calls through `adminApi.*`, query keys `["admin", "shop", ...]` for commerce data, colours via CSS variables. Block rules from stage 1 apply: three places, no network calls from the canvas, `elementId` + `customClass` on the same element.
- UI strings: every new visible site string is a `ui_strings` key added to the seed in `backend/cmd/server/main.go`, to `EN_DEFAULTS` in `site/src/_data/i18n.js` and to the admin Translations tab, with the English values listed in this plan. `{number}` in a string is replaced with the order number.
- Commits: Conventional Commits with scopes `backend`, `admin`, `site`, `commerce` (new scope; add it to the scope list in CLAUDE.md in Task 11). End each message with `Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>`.

## Local Instance Testing

The stage 1 rules apply: every task that changes something a user can see is checked on the local instance, and throwaway Playwright scripts stay in the session scratchpad, uncommitted. Task 2 extends `scripts/local-instance.sh` so that:
- `start` also builds and starts commerce on `FOLIO_LOCAL_COMMERCE_PORT` (default `18090`), with `COMMERCE_DB_PATH=.local/commerce.db`, `COMMERCE_SECURE_COOKIES=false`, a secret persisted in `.local/commerce_secret`, its pid in `.local/commerce.pid`, logging to `.local/commerce.log`. `FOLIO_LOCAL_COMMERCE=0 scripts/local-instance.sh start` runs without commerce (the blog-only and catalog-only checks).
- `stop` stops both; `reset` deletes `.local/commerce.db` too.
- Email stays unconfigured; Folio logs every email it would send as `[email skipped] to=<addr> subject=<subject>` (Task 7), and the checks read those lines from `.local/server.log`.

## Review Focus

1. **Two buyers, one item left.** Exactly one checkout succeeds; the other gets 409 `insufficient_stock` and nothing is reserved for it. Pinned in Task 5 (`TestCheckout_ConcurrentLastItem`).
2. **Price changed between cart and checkout.** The buyer saw an old total, the owner then changed the price: checkout returns 409 `cart_changed` with the new cart, creates no order and reserves nothing. Pinned in Task 5 (`TestCheckout_TotalMismatch`).
3. **Product unpublished, disabled or deleted while it sits in a cart.** The cart shows the line as unavailable and leaves it out of the subtotal, and checkout refuses with 409 `unavailable` until it is removed. Pinned in Task 4 (`TestCart_UnavailableVariant`) and Task 5 (`TestCheckout_UnavailableLine`).
4. **Commerce down while the owner saves a product.** The save persists in Folio, but the response is 502 with the resync message, and Resync later brings commerce up to date. Pinned in Task 3 (`TestUpdateProduct_SyncFailureIs502`, `TestResync_ReplacesCatalog`).
5. **The same webhook delivered twice, or a forged one.** Folio sends the email once; a forged or stale signature gets 401 and sends nothing. Pinned in Task 7 (`TestCommerceEvents_Duplicate`, `TestCommerceEvents_BadSignature`, `TestCommerceEvents_StaleTimestamp`).

---

## File Structure

Commerce (new module)
- `commerce/go.mod`, `commerce/cmd/commerce/main.go` — config from env, open DB, start the outbox worker, serve.
- `commerce/internal/db/db.go`, `migrations/001_init.sql` — all commerce tables.
- `commerce/internal/money/vat.go` (+ test) — `VATFromGross`.
- `commerce/internal/store/` — `store.go` (`Store`, `New`), `catalog.go`, `stock.go`, `cart.go`, `zones.go`, `settings.go`, `orders.go`, `outbox.go`, with tests per file.
- `commerce/internal/api/` — `server.go` (`New(st *store.Store, cfg Config) *echo.Echo`), `auth.go`, `cart.go`, `checkout.go`, `catalog.go`, `admin.go`, with tests.
- `commerce/internal/outbox/` — `sign.go` (`Sign`), `worker.go` (delivery with backoff), with tests.

Folio backend
- `backend/internal/commerce/client.go` — catalog push client; `signature.go` — `Verify`.
- `backend/internal/api/handlers/shop_proxy.go` — `/shop/*` and `/api/v1/admin/shop/*` proxies.
- `backend/internal/api/handlers/commerce_sync.go` — product → catalog payload, sync hooks, resync.
- `backend/internal/api/handlers/commerce_events.go` — webhook receiver and order emails.
- `backend/internal/shopmail/` — order email rendering and `FormatMoney`.
- `backend/internal/db/migrations/007_commerce_events.sql` — webhook dedupe table.
- Modify: `cmd/server/main.go` (env, routes, ui_strings seed, startup resync), `handlers/products.go` (`/config/shop` commerce flag, `owner_email`, sync calls).

Site
- `site/src/site-assets/shop-core.js` — pure logic (variant choice, option states, money); tests in `site/lib/shopCore.test.js`.
- `site/src/site-assets/shop.js` — browser module: cart drawer, add to cart, live stock, cart/checkout/order pages.
- `site/src/_includes/partials/blocks/product-buy.njk`, `cart-icon.njk`; `site/src/_includes/partials/shop-strings.njk`.
- `site/src/cart.njk`, `checkout.njk`, `order.njk`.
- Modify: `_includes/layouts/base.njk`, `_data/i18n.js`, `_data/shop.js`, the block dispatchers, `tailwind.config.js` if new dynamic classes.

Admin
- `admin/src/pages/admin/OrdersPage.tsx`, `OrderDetailPage.tsx`, `ShopSettingsPage.tsx`.
- `admin/src/components/admin/wysiwyg/ProductBuyInspector.tsx`, `CartIconInspector.tsx`.
- Modify: `api/types.ts`, `api/client.ts`, `App.tsx`, `layouts/AdminLayout.tsx`, `components/admin/ProductVariantsEditor.tsx` (stock column), `pages/admin/ProductEditPage.tsx`, `SettingsPage.tsx` (Translations keys), `blockShared.tsx`, `wysiwyg/LeftSidebar.tsx`, `wysiwyg/InspectorPanel.tsx`, `wysiwyg/iframeRenderer.ts`, `vite.config.ts`.

Packaging
- Modify: `Dockerfile`, `entrypoint.sh`, `deploy/Caddyfile`, `deploy/Caddyfile.server` (if it routes `/api`), `Makefile` (`dev`, `build`), `.github/workflows/ci.yml`, `.env.example`, `scripts/local-instance.sh`.

---

### Task 1: Commerce module skeleton

**Files:**
- Create: `commerce/go.mod`, `commerce/cmd/commerce/main.go`, `commerce/internal/db/db.go`, `commerce/internal/db/migrations/001_init.sql`, `commerce/internal/money/vat.go`, `commerce/internal/store/store.go`, `commerce/internal/api/server.go`, `commerce/internal/api/auth.go`
- Test: `commerce/internal/money/vat_test.go`, `commerce/internal/db/db_test.go`, `commerce/internal/api/auth_test.go`

**Interfaces:**
- Produces:
  - `db.Open(path string) (*sql.DB, error)`, which applies migrations.
  - `money.VATFromGross(grossMinor int64, rateBP int) int64`.
  - `store.New(db *sql.DB) *store.Store`.
  - `api.Config{Secret string; SecureCookies bool}`, `api.New(st *store.Store, cfg api.Config) *echo.Echo`.
  - Route groups: `/shop/api` (public) and `/internal` (behind `RequireInternal(secret)`).
  - `GET /shop/api/health` → `{"ok":true}`.

Schema of `001_init.sql` (the column names are interfaces later tasks use):
- `catalog_variants(variant_id INTEGER PRIMARY KEY, product_id INTEGER NOT NULL, sku TEXT NOT NULL, titles TEXT NOT NULL /* JSON {lang: title} */, price_minor INTEGER NOT NULL, sale_price_minor INTEGER, vat_rate_bp INTEGER NOT NULL, enabled INTEGER NOT NULL, published INTEGER NOT NULL, updated_at TEXT NOT NULL)`, plus an index on `product_id`.
- `stock(variant_id INTEGER PRIMARY KEY, track_stock INTEGER NOT NULL DEFAULT 0, on_hand INTEGER NOT NULL DEFAULT 0 CHECK(on_hand >= 0), reserved INTEGER NOT NULL DEFAULT 0 CHECK(reserved >= 0))`.
- `settings(key TEXT PRIMARY KEY, value TEXT NOT NULL)`, seeded with `currency=MKD`, `shipping_vat_rate_bp=1800`, `cod_enabled=true`, `next_order_number=1001`.
- `shipping_zones(id INTEGER PRIMARY KEY, name TEXT NOT NULL, countries TEXT NOT NULL /* "MK,AL" */, rate_minor INTEGER NOT NULL, free_over_minor INTEGER, sort INTEGER NOT NULL DEFAULT 0)`, seeded with `("North Macedonia", "MK", 0, NULL, 0)`.
- `carts(id INTEGER PRIMARY KEY, token_hash TEXT NOT NULL UNIQUE, created_at TEXT, updated_at TEXT)`.
- `cart_items(cart_id INTEGER REFERENCES carts(id) ON DELETE CASCADE, variant_id INTEGER NOT NULL, qty INTEGER NOT NULL, seen_price_minor INTEGER NOT NULL, seen_available INTEGER NOT NULL, added_at TEXT, PRIMARY KEY(cart_id, variant_id))`.
- `orders(id INTEGER PRIMARY KEY, number INTEGER NOT NULL UNIQUE, public_token TEXT NOT NULL UNIQUE, status TEXT NOT NULL, lang TEXT NOT NULL, currency TEXT NOT NULL, payment_method TEXT NOT NULL, buyer_name, email, phone, address_line1, address_line2, city, postal_code, country, note, shipping_zone TEXT, subtotal_minor, shipping_minor, shipping_vat_minor, vat_total_minor, total_minor INTEGER NOT NULL, internal_note TEXT NOT NULL DEFAULT '', paid_at TEXT, created_at TEXT NOT NULL, updated_at TEXT NOT NULL)`. Text columns default to `''`.
- `order_lines(id INTEGER PRIMARY KEY, order_id INTEGER NOT NULL REFERENCES orders(id), variant_id, product_id INTEGER, sku TEXT, title TEXT, qty INTEGER, unit_price_minor, line_total_minor, vat_rate_bp, vat_minor INTEGER)`.
- `order_events(id INTEGER PRIMARY KEY, order_id INTEGER NOT NULL REFERENCES orders(id), from_status TEXT, to_status TEXT NOT NULL, note TEXT NOT NULL DEFAULT '', created_at TEXT NOT NULL)`.
- `outbox(id TEXT PRIMARY KEY, type TEXT NOT NULL, payload TEXT NOT NULL, created_at TEXT NOT NULL, attempts INTEGER NOT NULL DEFAULT 0, next_attempt_at TEXT NOT NULL, delivered_at TEXT, last_error TEXT NOT NULL DEFAULT '')`.

- [ ] **Step 1: Write the failing tests**

```go
// money/vat_test.go
func TestVATFromGross(t *testing.T) {
	cases := []struct{ gross int64; rate int; want int64 }{
		{118000, 1800, 18000}, // 1,180.00 at 18 % → 180.00
		{100, 1800, 15},       // 15.25 → 15
		{1000, 500, 48},       // 47.62 → 48
		{0, 1800, 0},
		{5000, 0, 0},
	}
	for _, c := range cases {
		if got := money.VATFromGross(c.gross, c.rate); got != c.want {
			t.Errorf("VATFromGross(%d, %d) = %d, want %d", c.gross, c.rate, got, c.want)
		}
	}
}
```

- `db_test.go`: `TestOpen_AppliesMigrationsAndSeeds`. Open a file DB in `t.TempDir()`, open it a second time (idempotent), then assert `settings.next_order_number = "1001"` and one shipping zone with countries `"MK"`.
- `auth_test.go`: `TestRequireInternal` table:
  - remote `127.0.0.1:5000` + correct bearer → 200.
  - remote `[::1]:5000` + correct bearer → 200.
  - remote `10.0.0.2:5000` + correct bearer → 401.
  - loopback with no or wrong bearer → 401.
  - In every 401 case the body is `{"error":"unauthorized","code":"unauthorized"}`.
  - The remote address is `Request().RemoteAddr`, not a forwarded header.
  - The token comparison is constant-time.

- [ ] **Step 2: Run tests to verify they fail**

Run: `cd commerce && go test ./...`
Expected: FAIL (packages missing).

- [ ] **Step 3: Implement the module.** `main.go` reads the env vars from Global Constraints, exits 1 with `COMMERCE_SECRET must be at least 32 characters` when the secret is short, and serves `api.New` on `127.0.0.1:$COMMERCE_PORT`. The migration runner records applied files in a `schema_migrations` table, as in `backend/internal/db`.

- [ ] **Step 4: Run tests to verify they pass**

Run: `cd commerce && go vet ./... && go test ./...`
Expected: PASS.

- [ ] **Step 5: Commit** — `feat(commerce): add the commerce service skeleton`

---

### Task 2: Wire commerce into Folio and the packaging

**Files:**
- Create: `backend/internal/api/handlers/shop_proxy.go`, `backend/internal/api/handlers/shop_proxy_test.go`
- Modify: `backend/cmd/server/main.go`, `backend/internal/api/handlers/products.go` (`GetShopConfig`), `site/src/_data/shop.js` (already reads `commerce`), `Dockerfile`, `entrypoint.sh`, `deploy/Caddyfile` (and `deploy/Caddyfile.server` if it has an `/api` route), `Makefile`, `.github/workflows/ci.yml`, `.env.example`, `admin/vite.config.ts`, `scripts/local-instance.sh`

**Interfaces:**
- Consumes: commerce `GET /shop/api/health` (Task 1).
- Produces:
  - `handlers.CommerceConfig{Enabled bool; Secret string; URL *url.URL}`, read once in `main.go`.
  - `handlers.ShopProxy(cfg CommerceConfig) echo.HandlerFunc` for `/shop/*`.
  - `handlers.AdminShopProxy(cfg CommerceConfig) echo.HandlerFunc` for `/api/v1/admin/shop/*` → `/internal/admin/*`.
  - `ProductsHandler.commerceEnabled bool` (set by `main.go`), so `GET /config/shop` returns `"commerce": true` when enabled.

Route registration, only when enabled, before the static catch-all:
- `/shop/*`, with `sameOrigin` on non-GET requests.
- `POST /shop/api/checkout` additionally takes `formLimit` and `turnstile`, in that order, as `/contact` does.
- `/api/v1/admin/shop/*` behind the admin JWT group, with `sameOrigin` on writes.

- [ ] **Step 1: Write the failing tests** (`shop_proxy_test.go`, against an `httptest.Server` standing in for commerce):
  - `TestShopProxy_ForwardsShopPaths`: `GET /shop/api/cart?lang=en` arrives upstream with the same path and query. The upstream `Set-Cookie` header reaches the client.
  - `TestShopProxy_RejectsEscapingPaths`: `/shop/../internal/catalog` and `/shop/%2e%2e/internal/catalog` → 404, and the upstream sees no request.
  - `TestAdminShopProxy_RewritesAndAuthenticates`: `PUT /api/v1/admin/shop/orders/7/status` → upstream `PUT /internal/admin/orders/7/status` with `Authorization: Bearer <secret>`. The incoming `Cookie` and `Authorization` headers are not forwarded, and the body is passed through.
  - `TestShopProxy_UpstreamDown`: the upstream is closed → 502 `{"error":"the shop service is unavailable"}`.
  - `TestGetShopConfig_CommerceFlag`: `false` by default, `true` when `commerceEnabled`.

- [ ] **Step 2: Run them to verify they fail** — `cd backend && go test ./internal/api/handlers -run 'ShopProxy|AdminShopProxy|ShopConfig_Commerce'`.

- [ ] **Step 3: Implement.**
  - **Proxies:** both use `httputil.ReverseProxy` with a `Rewrite` func. The shop proxy cleans the path (`path.Clean`) and returns 404 unless the result starts with `/shop/`. Proxy errors map to the 502 above.
  - **`main.go`:** reads `COMMERCE_ENABLED`, `COMMERCE_SECRET` and `COMMERCE_URL`. When enabled with a secret under 32 characters, it exits with the message `COMMERCE_SECRET must be at least 32 characters when COMMERCE_ENABLED=true`.
  - **Docker:** builds `/app/commerce` from `commerce/` in the Go stage and sets `ENV COMMERCE_DB_PATH=/storage/commerce.db`.
  - **`entrypoint.sh`:** when `COMMERCE_ENABLED=true`, starts a background supervision loop before `exec /app/server`: `while true; do /app/commerce; echo "[commerce] exited ($?), restarting in 2s"; sleep 2; done &`.
  - **Caddy:** `handle /shop/* { reverse_proxy backend:8080 }`, placed before the static handler.
  - **Vite:** proxies `"/shop"` like `/api`.
  - **`make dev`:** also runs `cd commerce && go run ./cmd/commerce` when `COMMERCE_ENABLED=true` in `.env`. `make build` builds `dist/folio-commerce`.
  - **CI:** a `commerce` job with vet, build and test, like `backend`.
  - **`.env.example`:** documents the three Folio variables, commented out.
  - **`scripts/local-instance.sh`:** per "Local Instance Testing" above, with `COMMERCE_URL=http://127.0.0.1:$FOLIO_LOCAL_COMMERCE_PORT` and `FOLIO_URL=http://127.0.0.1:$FOLIO_LOCAL_PORT`.

- [ ] **Step 4: Run tests** — `cd backend && go vet ./... && go test ./...` and `cd commerce && go test ./...`. Expected: PASS.

- [ ] **Step 5: Local check.**
  1. `scripts/local-instance.sh reset && scripts/local-instance.sh start`.
  2. `curl -s localhost:18080/shop/api/health` → `{"ok":true}`.
  3. `curl -s -o /dev/null -w '%{http_code}' localhost:18080/shop/%2e%2e/internal/catalog` → `404`.
  4. `scripts/local-instance.sh api GET /config/shop` → `"commerce":true`.
  5. Stop, then `FOLIO_LOCAL_COMMERCE=0 scripts/local-instance.sh start`: `/shop/api/health` → 404, `/config/shop` → `"commerce":false`, and `.local/commerce.log` was not written.
  6. `docker build .` succeeds (report if Docker is unavailable).

- [ ] **Step 6: Commit** — `feat: run the commerce service behind Folio`

---

### Task 3: Catalog sync and stock administration

**Files:**
- Create: `commerce/internal/store/catalog.go`, `commerce/internal/store/stock.go`, `commerce/internal/api/catalog.go` (+ tests), `backend/internal/commerce/client.go` (+ test), `backend/internal/api/handlers/commerce_sync.go` (+ test)
- Modify: `backend/internal/api/handlers/products.go` (call the syncer after create, update and delete), `backend/cmd/server/main.go` (route, startup resync), `commerce/internal/api/admin.go` (stock routes)

**Interfaces:**
- Catalog payload (JSON, identical on both sides):

```json
{"product_id": 12, "variants": [{"variant_id": 40, "sku": "TEE-M", "titles": {"en": "Tee — M", "mk": "Маица — M"},
  "price_minor": 120000, "sale_price_minor": null, "vat_rate_bp": 1800, "enabled": true, "published": true}]}
```

- Commerce endpoints:
  - `PUT /internal/catalog/products/:id` replaces that product's variants. Variants not in the payload are deleted from `catalog_variants`; `stock` rows are kept.
  - `DELETE /internal/catalog/products/:id`.
  - `PUT /internal/catalog` (full resync) with `{"currency": "MKD", "products": [<payload>…]}` replaces the whole catalog and sets `settings.currency`.
  - `GET /internal/admin/stock?product_id=12` → `[{"variant_id":40,"track_stock":false,"on_hand":0,"reserved":0}]`, with one row per catalog variant of the product (defaults when there is no stock row).
  - `PUT /internal/admin/stock/:variant_id` with `{"track_stock":true,"on_hand":5}` → the updated row. A negative `on_hand` → 422 `invalid_quantity`. A `variant_id` not in the catalog → 404.
- Folio:
  - `commerce.Client{BaseURL *url.URL; Secret string; HTTP *http.Client}` (5 s timeout) with `PutProduct(ctx, commerce.CatalogProduct) error`, `DeleteProduct(ctx, productID int64) error` and `PutCatalog(ctx, currency string, products []commerce.CatalogProduct) error`.
  - Handler-side interface `catalogSyncer` (implemented by `*commerce.Client`, nil when commerce is off).
  - `buildCatalogProduct(p models.Product, langs []string, defaultLang string) commerce.CatalogProduct`. A title is the product title in that language, falling back to the default language. When the variant has option values, the title is followed by ` — ` and the value labels joined by ` / `, in option order, each label also falling back. `published` = `p.PublishedAt != nil && !p.PublishedAt.After(now)`.
  - `POST /api/v1/admin/shop-resync` → 200 `{"products": n}` or 502.
  - At startup, when commerce is enabled, a goroutine calls the same resync, retrying every 2 s for up to 60 s and logging the outcome.

- [ ] **Step 1: Write the failing tests**
  - Commerce `catalog_test.go`:
    - `TestPutProduct_ReplacesVariantsKeepsStock`: put a product with variants 40 and 41, set stock on 41, put again with only 40. Variant 41 is gone from the catalog and its stock row still exists.
    - `TestPutCatalog_FullReplace`: products absent from the payload disappear, and the currency is stored.
    - `TestStockAdmin`: get with defaults, put, negative → 422, unknown variant → 404.
  - Folio `commerce_sync_test.go`:
    - `TestBuildCatalogProduct_TitlesAndFallback`: en/mk, with mk missing one option label → `"Tee — M"` / `"Маица — M"`.
    - `TestCreateProduct_SyncsWhenEnabled`: a fake syncer receives the payload with the new variant ids.
    - `TestUpdateProduct_SyncFailureIs502`: the fake syncer returns an error → 502 `{"error":"Saved, but the shop could not be updated: <err>. Run Resync catalog in Shop settings."}`, and `GetProductByID` shows the saved change.
    - `TestProducts_NoSyncWhenDisabled`: a nil syncer, create/update/delete → 2xx and no calls.
    - `TestResync_ReplacesCatalog`: the fake receives every product, unpublished ones too (with `published:false`), plus the currency.
  - `client_test.go`: the bearer header is set, non-2xx becomes an error carrying the upstream `error` message, and the timeout is honoured.

- [ ] **Step 2: Run to verify they fail** — the commerce and backend test commands from Task 2.

- [ ] **Step 3: Implement.**
  - Sync runs after the Folio write succeeds and before the rebuild trigger.
  - On delete, call `DeleteProduct`.
  - The settings PUT for key `shop` also pushes the currency, via a full resync when commerce is enabled.

- [ ] **Step 4: Run tests** — expected PASS.

- [ ] **Step 5: Local check** (commerce on):
  1. Enable the catalog and create a published product with two variants in the admin.
  2. `curl -s -H "Authorization: Bearer $(cat .local/commerce_secret)" localhost:18090/internal/admin/stock?product_id=<id>` → two rows.
  3. Stop only the commerce process (`kill` the pid in `.local/commerce.pid`), then edit the product price in the admin. The editor shows the 502 message and the price is saved in Folio.
  4. Restart with `scripts/local-instance.sh start`, then `scripts/local-instance.sh api POST /admin/shop-resync` → `{"products":1}`.

- [ ] **Step 6: Commit** — `feat: sync the catalog to the commerce service`

---

### Task 4: Cart and live stock (commerce public API)

**Files:**
- Create: `commerce/internal/store/cart.go`, `commerce/internal/api/cart.go` (+ tests)
- Modify: `commerce/internal/api/server.go`

**Interfaces:**
- `GET /shop/api/cart?lang=en` → the cart response below (an empty cart when there is no cookie; no cookie is set until the first add).
- `POST /shop/api/cart/items` `{"variant_id":40,"qty":1}` adds to the existing quantity → cart response.
- `PATCH /shop/api/cart/items/:variant_id` `{"qty":3}` sets the quantity (`0` removes) → cart response.
- `DELETE /shop/api/cart/items/:variant_id` → cart response.
- `GET /shop/api/stock?variants=40,41` → `{"40":{"available":true,"qty":null},"41":{"available":false,"qty":0}}`. `qty` is `null` when not tracked; at most 100 ids, else 422.
- Cart response:

```json
{"currency":"MKD","count":3,"subtotal_minor":360000,"changed":false,
 "items":[{"variant_id":40,"product_id":12,"sku":"TEE-M","title":"Tee — M","qty":3,
   "unit_price_minor":120000,"regular_price_minor":150000,"line_total_minor":360000,
   "available":true,"max_qty":null,"changed":false}]}
```

- Rules:
  - `qty` must be 1–99 (422 `invalid_quantity`).
  - A variant that is missing, disabled or unpublished → 422 `unavailable` on add. In an existing cart it is listed with `available:false`, `line_total_minor:0`, and is excluded from `count` and `subtotal_minor`.
  - A tracked variant may not exceed its availability → 409 `{"code":"insufficient_stock","available":n}`. `max_qty` is the availability for tracked variants.
  - `title` uses `lang`, falling back to the first title.
  - A line is `changed` when its unit price differs from `seen_price_minor`, or its availability from `seen_available`. Each change is reported once: after building the response, the seen values are updated. The top-level `changed` is true when any line changed.
  - Every cart response renews the cookie.

- [ ] **Step 1: Write the failing tests** (`api/cart_test.go`, through `api.New` with a temp DB and seeded catalog):
  - `TestCart_AddCreatesCookieAndTotals`: the cookie attributes match Global Constraints (Secure off in the test config), and the totals are correct.
  - `TestCart_PersistsAcrossRequests`: same cookie, new request, same items. A different cookie gives an empty cart.
  - `TestCart_QuantityRules`: 0 on add, 100 → 422. PATCH 0 removes the line.
  - `TestCart_InsufficientStock`: tracked, on_hand 2, add 3 → 409 with `available:2`.
  - `TestCart_PriceChangeFlaggedOnce`: change the price via catalog PUT. The next GET has `changed:true` and the new price; the GET after that has `changed:false`.
  - `TestCart_UnavailableVariant`: unpublish via catalog PUT → the line is `available:false` and the subtotal excludes it.
  - `TestStock_Endpoint`: tracked vs untracked shape, and the 101-id limit.

- [ ] **Step 2: Run to verify they fail.**
- [ ] **Step 3: Implement.** Look the cart up by `sha256(token)`. An unknown token behaves as no cart.
- [ ] **Step 4: Run tests** — expected PASS.
- [ ] **Step 5: Local check:** with commerce on and the product from Task 3, use `curl -c/-b` against `localhost:18080/shop/api/cart/items` to add an item, GET the cart, and see the cookie with `Path=/shop; HttpOnly; SameSite=Lax`. A POST with `Origin: https://evil.example` → 403 from Folio's SameOrigin.
- [ ] **Step 6: Commit** — `feat(commerce): add the cart and live stock API`

---

### Task 5: Shipping, checkout and orders (cash on delivery)

**Files:**
- Create: `commerce/internal/store/zones.go`, `settings.go`, `orders.go`, `outbox.go`, `commerce/internal/api/checkout.go` (+ tests)

**Interfaces:**
- `GET /shop/api/checkout/options?lang=en` →

```json
{"currency":"MKD","countries":["MK"],"zones":[{"id":1,"name":"North Macedonia","countries":["MK"],"rate_minor":15000,"free_over_minor":300000}],
 "payment_methods":["cod"]}
```

- `POST /shop/api/checkout` request:

```json
{"lang":"mk","buyer":{"name":"Ana","email":"ana@example.com","phone":"+38970000000"},
 "address":{"line1":"Ul. 1","line2":"","city":"Skopje","postal_code":"1000","country":"MK"},
 "note":"","payment_method":"cod","expected_total_minor":375000}
```

- Success: 201 `{"kind":"done","order":<public order>}`.
- Public order (also from `GET /shop/api/orders/:token`, 404 `not_found` otherwise):

```json
{"number":1001,"token":"…","status":"awaiting_fulfillment","lang":"mk","currency":"MKD","payment_method":"cod",
 "created_at":"2026-12-08T12:00:00Z","lines":[{"title":"Маица — M","sku":"TEE-M","qty":3,"unit_price_minor":120000,"line_total_minor":360000}],
 "subtotal_minor":360000,"shipping_minor":15000,"vat_total_minor":57203,"total_minor":375000}
```

- Errors:
  - 422 `invalid_field` with `"field"`: name required; email must match `^[^@\s]+@[^@\s]+\.[^@\s]+$`; phone, line1, city and postal code required; country must be 2 uppercase letters; lang required.
  - 422 `cart_empty`: no available lines.
  - 409 `unavailable`: any unavailable line.
  - 422 `no_shipping`: the country is in no zone.
  - 422 `shop_closed`: no payment method enabled.
  - 422 `method_unavailable`: the method is not enabled.
  - 409 `cart_changed` with `"cart"`: the total differs.
  - 409 `insufficient_stock` with `"variant_id"` and `"available"`.
- Totals:
  - The zone is the first zone (by `sort`, `id`) containing the country.
  - `shipping_minor` = 0 if `free_over_minor` is set and the subtotal ≥ it, else `rate_minor`.
  - `vat_total_minor` = Σ line VAT + `VATFromGross(shipping, shipping_vat_rate_bp)`.
  - `total_minor` = subtotal + shipping.
- Store:
  - `store.PlaceOrder(ctx, cartID int64, in CheckoutInput) (Order, error)` runs everything in one write transaction: re-read prices, check stock and reserve, take the number from `next_order_number`, insert the order, lines, the first `order_events` row (`from_status` NULL → `awaiting_fulfillment`) and an `outbox` row `order.created`, then delete the cart items.
  - `store.EnqueueEvent(tx, type string, order Order)` writes the outbox row. Task 6 reuses it.
  - Outbox payload: `{"id":"<uuid>","type":"order.created","created_at":"…","order":<admin order>}` (admin order shape in Task 6).

- [ ] **Step 1: Write the failing tests** (`api/checkout_test.go`, `store/orders_test.go`):
  - `TestCheckout_COD_CreatesOrder`: status `awaiting_fulfillment`, number 1001 then 1002, line snapshot in the buyer's language, cart emptied, `reserved` incremented for tracked variants, one outbox row `order.created`.
  - `TestCheckout_Totals`: subtotal 360000, zone rate 15000, free over 300000 → shipping 0, total 360000. VAT 18 % on 360000 = 54915. With free-over unset: shipping 15000 (VAT 2288), total 375000, VAT total 57203.
  - `TestCheckout_TotalMismatch`: expected 1 → 409 `cart_changed` with the cart; no order and no reservation.
  - `TestCheckout_UnavailableLine`, `TestCheckout_NoShipping`, `TestCheckout_ShopClosed` (`cod_enabled=false`), `TestCheckout_InvalidFields` (one case per field).
  - `TestCheckout_ConcurrentLastItem`: tracked `on_hand=1`, two carts each with qty 1, both checking out from two goroutines (file DB) → exactly one 201, the other 409 `insufficient_stock`; final `reserved=1`.
  - `TestOrderByToken`: found / 404; the public order contains no email, phone or address.

- [ ] **Step 2: Run to verify they fail.**
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run tests** — expected PASS, including with `-race`.
- [ ] **Step 5: Local check:** with commerce on, add to the cart via curl, read the total from `GET /shop/api/cart` and the checkout options, and POST a checkout through `localhost:18080` → 201 with order 1001. `GET /shop/api/orders/<token>` returns it.
- [ ] **Step 6: Commit** — `feat(commerce): add checkout and cash-on-delivery orders`

---

### Task 6: Order administration and event delivery

**Files:**
- Create: `commerce/internal/api/admin.go` (orders, settings, zones), `commerce/internal/outbox/sign.go`, `commerce/internal/outbox/worker.go` (+ tests)
- Modify: `commerce/internal/store/orders.go`, `commerce/cmd/commerce/main.go` (start the worker)

**Interfaces:**
- `GET /internal/admin/orders?status=&q=&page=1&limit=20`:
  - Returns `{"items":[{"id","number","status","buyer_name","email","total_minor","currency","payment_method","created_at"}],"total","page","limit"}`, newest first.
  - `q` matches the number exactly or a substring of email or name, case-insensitive.
- `GET /internal/admin/orders/:id` → admin order: the public order plus `id`, `buyer` `{name,email,phone}`, `address`, `note`, `shipping_zone`, `shipping_vat_minor`, `internal_note`, `paid_at`, `lines[].vat_rate_bp`, `lines[].vat_minor`, `lines[].variant_id`, and `events` `[{from_status,to_status,note,created_at}]`.
- `POST /internal/admin/orders/:id/status` `{"status":"shipped","note":""}` → the admin order. Not allowed → 422 `invalid_transition` `"cannot change status from <a> to <b>"`.
  - Transitions: `awaiting_fulfillment→shipped|cancelled`, `shipped→completed`, `completed→refunded`.
  - Effects, in the same transaction:
    - `shipped`: commit stock for tracked lines.
    - `cancelled`: release reservations.
    - `completed` for a COD order: `paid_at=now`.
  - Each change writes an `order_events` row, plus outbox `order.status_changed` (payload adds `"previous_status"`) and additionally `order.cancelled` for cancellations.
- `PUT /internal/admin/orders/:id/note` `{"internal_note":"…"}` → the admin order.
- `GET|PUT /internal/admin/settings` → `{"shipping_vat_rate_bp":1800,"cod_enabled":true,"currency":"MKD"}`. `currency` is read-only here (it comes from the catalog); the rate must be 0–10000.
- Zones:
  - `GET /internal/admin/zones`, `POST /internal/admin/zones`, `PUT /internal/admin/zones/:id`, `DELETE /internal/admin/zones/:id`.
  - Body `{"name","countries":["MK"],"rate_minor","free_over_minor":null,"sort"}`.
  - Validation: name required; at least one country, each 2 uppercase letters; `rate_minor ≥ 0`.
- `outbox.Sign(secret string, timestamp int64, body []byte) string`.
- Worker:
  - `outbox.Worker{Store, URL, Secret, HTTP}.Run(ctx)` polls every 2 s for undelivered rows with `next_attempt_at <= now`.
  - It POSTs each to `<FOLIO_URL>/api/v1/internal/commerce/events` with the signature headers.
  - A 2xx marks the row delivered. Otherwise `attempts++` and `next_attempt_at = now + min(2^attempts minutes, 60 minutes)`, `last_error` is recorded, and the row is given up after 20 attempts.

- [ ] **Step 1: Write the failing tests**
  - `TestSign_Vector`: the Global Constraints test vector.
  - `TestStatusTransitions`: every allowed transition, plus `shipped→cancelled` and `completed→shipped` → 422.
  - `TestShip_CommitsStock`, `TestCancel_ReleasesStock` (tracked: `on_hand` and `reserved` before and after), `TestComplete_COD_SetsPaidAt`.
  - `TestOrders_ListFilterSearch`.
  - `TestStatusChange_EnqueuesEvents`: cancel → `order.status_changed` + `order.cancelled`.
  - `TestWorker_DeliversAndRetries`: an `httptest` server fails once, then succeeds. The row is delivered on the second run, the signature verifies, and the backoff is set after the failure.
  - `TestZones_Validation`, `TestSettings_RateBounds`.

- [ ] **Step 2: Run to verify they fail.**
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run tests** — expected PASS.
- [ ] **Step 5: Local check:** through Folio's admin proxy (`scripts/local-instance.sh api GET /admin/shop/orders`), list order 1001, mark it shipped, and see stock committed via `/admin/shop/stock?product_id=`. `.local/commerce.log` shows the delivery attempts; before Task 7 they fail with 404, which is expected.
- [ ] **Step 6: Commit** — `feat(commerce): add order administration and event delivery`

---

### Task 7: Folio receives order events and sends the emails

**Files:**
- Create: `backend/internal/commerce/signature.go` (+ test), `backend/internal/shopmail/shopmail.go` (+ test), `backend/internal/api/handlers/commerce_events.go` (+ test), `backend/internal/db/migrations/007_commerce_events.sql`
- Modify: `backend/internal/services/email_service.go` (skipped-send log line), `backend/cmd/server/main.go` (route; ui_strings seed), `backend/internal/api/handlers/products.go` (`shopSettings.OwnerEmail`), `backend/internal/api/handlers/settings.go` (validate `owner_email`), `site/src/_data/i18n.js`, admin Translations keys in `SettingsPage.tsx`

**Interfaces:**
- `commerce.Verify(secret, timestamp, signature string, body []byte, now time.Time) error` checks the 300 s skew and compares in constant time.
- Table `commerce_events(id TEXT PRIMARY KEY, type TEXT NOT NULL, received_at TEXT NOT NULL)`.
- `POST /api/v1/internal/commerce/events` (only when enabled, no JWT):
  - Verify, insert the id (duplicate → 200 `{"duplicate":true}` and nothing sent), send the emails.
  - An email send error deletes the id row and returns 502, so commerce retries. Success → 200.
- Emails per event:
  - `order.created` with `payment_method == "cod"` and `order.paid` (stage 3): buyer confirmation + owner notification.
  - `order.status_changed` to `shipped`: buyer "shipped".
  - `order.cancelled`: buyer "cancelled".
  - Other events: no email.
- Owner address: `shop.owner_email` (new optional field, validated like the checkout email, 422 `"owner email is not a valid address"`), falling back to `config.ContactEmail`. With neither set, no owner email.
- `shopmail.Render(kind string, order Order, strings map[string]string) (subject, html string)`, where `kind` ∈ `confirmation|owner|shipped|cancelled`. `strings` is the order language's `ui_strings` merged over the English defaults. The body lists the lines (title, qty, line total), shipping, total, "incl. VAT" amount and the shipping address, all HTML-escaped.
- `shopmail.FormatMoney(minor int64, currency string) string`: `"1,200 MKD"` when the minor part is 0, else `"1,200.50 MKD"`.
- When the configured provider has no credentials (SMTP without host, Microsoft Graph without tenant and client id), both senders log `[email skipped] to=<addr> subject=<subject>` and return nil, replacing today's `[email] … not configured — skipping send` lines. Bodies are never logged, since they hold buyer addresses. This applies to contact and newsletter emails too, so it also shows in the production logs. Test: `TestSendEmail_UnconfiguredLogsRecipientAndSubject` for both senders (capture `log` output).
- New `ui_strings` (English):

| Key | English value |
|---|---|
| `email_order_confirmed_subject` | `Order #{number} confirmed` |
| `email_order_confirmed_intro` | `Thank you for your order. We will contact you when it ships.` |
| `email_owner_new_order_subject` | `New order #{number}` |
| `email_order_shipped_subject` | `Your order #{number} has shipped` |
| `email_order_shipped_intro` | `Your order is on its way.` |
| `email_order_cancelled_subject` | `Order #{number} cancelled` |
| `email_order_cancelled_intro` | `Your order has been cancelled. If you have questions, reply to this email.` |
| `email_items` | `Items` |
| `email_shipping` | `Shipping` |
| `email_total` | `Total` |
| `email_vat_included` | `incl. VAT` |
| `email_shipping_address` | `Shipping address` |
| `email_payment_cod` | `Payment: cash on delivery` |

- [ ] **Step 1: Write the failing tests**
  - `TestVerify_Vector` (the Global Constraints vector).
  - `TestCommerceEvents_BadSignature`, `TestCommerceEvents_StaleTimestamp` (now + 301 s) → 401, no email.
  - `TestCommerceEvents_Duplicate`: the same event twice → one buyer and one owner email (fake sender).
  - `TestCommerceEvents_SendFailureRetries`: the sender errors → 502, the id is not stored, a re-delivery succeeds.
  - `TestCommerceEvents_EmailLanguage`: order `lang:"mk"` with mk ui_strings → mk subject with the number substituted.
  - `TestRender_EscapesBuyerText`: a buyer name `<b>&` appears escaped.
  - `TestFormatMoney`: `120000`→`1,200 MKD`, `120050`→`1,200.50 MKD`, `5`→`0.05 MKD`.
  - `TestPutSettings_OwnerEmailValidation`.

- [ ] **Step 2: Run to verify they fail.**
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run tests** — expected PASS.
- [ ] **Step 5: Local check:** set `owner_email` via the settings API, place a COD order via curl (Task 5 check) → within a few seconds `.local/server.log` has two `[email skipped]` lines (buyer and owner) with `Order #1002 confirmed` and `New order #1002`. Ship it via the admin proxy → a third line `Your order #1002 has shipped`.
- [ ] **Step 6: Commit** — `feat(backend): send order emails from commerce events`

---

### Task 8: Buy block, cart icon and cart drawer (site + admin blocks)

**Files:**
- Create: `site/src/site-assets/shop-core.js`, `site/lib/shopCore.test.js`, `site/src/site-assets/shop.js`, `site/src/_includes/partials/blocks/product-buy.njk`, `cart-icon.njk`, `site/src/_includes/partials/shop-strings.njk`, `admin/src/components/admin/wysiwyg/ProductBuyInspector.tsx`, `CartIconInspector.tsx`
- Modify: `site/src/_includes/layouts/base.njk`, block dispatchers (`product.njk`, `index.njk`, `page.njk`, `article.njk`, `container.njk`, `slideshow.njk`, header/footer rendering), `site/src/_data/i18n.js`, `backend/cmd/server/main.go` (ui_strings seed), `admin/src/components/admin/blockShared.tsx`, `wysiwyg/LeftSidebar.tsx` (group `Product` gets `product-buy`; new group `Shop` with `cart-icon`, flag `commerceOnly`), `wysiwyg/InspectorPanel.tsx`, `wysiwyg/iframeRenderer.ts`, `SettingsPage.tsx` (Translations keys)

**Interfaces:**
- `shop-core.js` exports (pure, no DOM):
  - `findVariant(variants, selected)`: `variants` are `{id, value_keys:[…]}`; `selected` is `{optionKey: valueKey}` → the variant whose `value_keys` equal the selected values in option order, or `null`. A product with no options returns its single variant.
  - `optionStates(options, variants, selected, stock)` → `{[optionKey]: {[valueKey]: "available"|"soldout"|"none"}}`, where `none` means no enabled variant has this value together with the other current selections. `stock` is the `/shop/api/stock` response.
  - `formatMoney(minor, currency, locale)` uses the same rules as `site/lib/price.js` `formatPrice`.
  - `replaceNumber(text, number)`.
- `product-buy.njk` (inside `_productCtx` only; renders nothing without a product, or when `shop.commerce` is false):
  - Wrapper `<div data-product-buy data-product-id="…">` holding `<script type="application/json" data-product-buy-data>` with `{options:[{key,name,values:[{key,label}]}], variants:[{id,value_keys,price_minor,sale_price_minor}]}`, escaped for a script context.
  - One fieldset per option with radio buttons (`name="opt-<key>"`, `value="<valueKey>"`) styled as buttons, a quantity input (1–99), a price line, an "Add to cart" button and an `aria-live="polite"` message element.
  - Block config: `buttonStyle` (`primary`|`outline`), `showQuantity` (bool), `elementId`, `customClass`.
- `cart-icon.njk`: `<button type="button" data-cart-open aria-label="{{ i18n.cart_title }}">` with an inline SVG bag icon and `<span data-cart-count hidden>`. Config: `size` (`sm`|`md`|`lg`), `color`, `elementId`, `customClass`. Renders nothing when `shop.commerce` is false.
- `shop-strings.njk` (included by `base.njk` only when `shop.commerce`): `<script type="application/json" id="folio-shop">` with `{lang, currency, urls:{cart,checkout,order}, strings:{…all cart_/checkout_/order_/shop_error_/product_sold_out keys…}}`, then `<script type="module" src="/site-assets/shop.js">` (via `assetUrl`).
- `shop.js`:
  - On `folio:render`, reads `#folio-shop` and wires every `[data-product-buy]`: selection → `findVariant` → price and state, live stock via one `/shop/api/stock` call per page, sold-out and `none` values disabled, add → `POST /shop/api/cart/items` → opens the drawer.
  - Wires `[data-cart-open]` and keeps `[data-cart-count]` in sync from `GET /shop/api/cart?lang=`.
  - The drawer is one `<div role="dialog" aria-modal="true">` appended to `body`: lines with − / + / remove (`PATCH`/`DELETE`), a `changed` notice, the subtotal, and "View cart" and "Checkout" links. It closes on Esc and backdrop click and restores focus.
  - Errors show the `shop_error_<code>` string, falling back to `shop_error_generic`.
- Canvas (`iframeRenderer.ts`): `product-buy` renders the `ProductCtx` options as disabled buttons, a quantity box and a disabled "Add to cart" button; `cart-icon` renders the icon with a `0` badge. No requests.
- New `ui_strings` (English):

| Key | English value |
|---|---|
| `cart_title` | `Cart` |
| `cart_empty` | `Your cart is empty.` |
| `cart_add` | `Add to cart` |
| `cart_added` | `Added to cart.` |
| `cart_view` | `View cart` |
| `cart_checkout` | `Checkout` |
| `cart_subtotal` | `Subtotal` |
| `cart_remove` | `Remove` |
| `cart_qty` | `Quantity` |
| `cart_close` | `Close` |
| `cart_changed` | `Some prices or availability changed. Please review your cart.` |
| `cart_unavailable` | `No longer available` |
| `product_sold_out` | `Sold out` |
| `product_choose_options` | `Please choose all options.` |
| `shop_error_insufficient_stock` | `Not enough stock for one of the items.` |
| `shop_error_unavailable` | `An item in your cart is no longer available.` |
| `shop_error_invalid_quantity` | `Please enter a quantity between 1 and 99.` |
| `shop_error_generic` | `Something went wrong. Please try again.` |

- [ ] **Step 1: Write the failing tests** (`site/lib/shopCore.test.js`):
  - `findVariant`: no options → single variant; complete selection → match; partial → `null`; disabled combination absent → `null`.
  - `optionStates`: with Size S/M and Colour Red/Blue, variants S·Red, S·Blue and M·Red only, and M·Red sold out → selecting M marks Blue `none` and Red `soldout`.
  - `formatMoney` equals `formatPrice` from `site/lib/price.js` for `120000 MKD en`, `1999 EUR en` and `120000 MKD mk`.
  - `replaceNumber("Order #{number}", 1001)` → `"Order #1001"`.

- [ ] **Step 2: Run to verify they fail** — `cd site && npm test`.
- [ ] **Step 3: Implement** the site, then the admin blocks in all three places. Run `cd admin && npm run build`.
- [ ] **Step 4: Run tests** — `cd site && npm test` and `cd admin && npm run build`. Expected: PASS.
- [ ] **Step 5: Local check** (Playwright, commerce on):
  - **Setup:** a product with Size S/M, M tracked with `on_hand 0`; Product Layout gets `product-buy`; header gets `cart-icon`.
  - **Product page:**
    - M is disabled as sold out.
    - Choosing S updates the price.
    - Add to cart opens the drawer, and the badge shows 1.
    - A reload keeps the count.
    - + / − / remove work.
  - **Canvas:** in the Product Layout builder, the buy block renders with no `/shop/` request from the iframe.
  - **Commerce off:** `FOLIO_LOCAL_COMMERCE=0`, then rebuild → product pages contain no `data-product-buy`, `cart-icon` renders nothing, and `shop.js` is not referenced.
- [ ] **Step 6: Commit** — `feat: add the buy block, cart icon and cart drawer`

---

### Task 9: Cart, checkout and order pages

**Files:**
- Create: `site/src/cart.njk`, `site/src/checkout.njk`, `site/src/order.njk` (each with an `.11tydata.js` that sets `permalink: false` unless `shop.catalog && shop.commerce`, as `products.11tydata.js` does)
- Modify: `site/src/site-assets/shop.js`, `site/src/_data/i18n.js`, `backend/cmd/server/main.go` (seed), `admin/src/pages/admin/SettingsPage.tsx` (Translations keys), `backend/internal/api/handlers/reserved_slugs.go` + `site/lib/reservedSlugs.js` + `PageEditPage.tsx` (reserve `cart`, `checkout`, `order`), `site/eleventy.config.js` `langSwitchUrl` (the three pages switch language in place)

**Interfaces:**
- URLs: `/{lang}/cart.html`, `/{lang}/checkout.html`, `/{lang}/order.html?t=<token>`, using the site layout (header, footer, theme), `noindex`.
- `cart.njk`: `<div data-shop-cart>`, rendered by the same line renderer as the drawer, full width.
- `checkout.njk`:
  - A server-rendered `<form data-shop-checkout novalidate>` with fields `name`, `email`, `phone`, `line1`, `line2`, `city`, `postal_code`, `country` (`<select>` filled from checkout options, labelled with `Intl.DisplayNames(lang, {type: "region"})`, defaulting to the first country), `note`, payment radios (`cod` only in this stage), an order summary area and a submit button.
  - A `[data-turnstile]` placeholder when Turnstile is configured, reusing `forms.js` widget rendering. The token is sent as the `X-Turnstile-Token` header.
- `shop.js` checkout flow:
  1. Load the cart and options.
  2. Show lines, shipping for the chosen country (with free-over), "incl. VAT" total and the total.
  3. Submit with `expected_total_minor`.
  4. On 201, go to `order.html?t=<token>`.
  5. On 409 `cart_changed`, re-render with the new cart and show `cart_changed`.
  6. On 422 `invalid_field`, mark the field (`aria-invalid`) with `shop_error_invalid_field`.
  7. On 403 from Turnstile, show `form_verification_failed`.
  8. Disable the button while submitting.
- `order.html`: fetch `/shop/api/orders/:token`. Show `order_thanks` with the number, the status label (`order_status_<status>`), lines and totals. On 404, show `order_not_found`.
- New `ui_strings` (English):

| Key | English value |
|---|---|
| `checkout_title` | `Checkout` |
| `checkout_contact` | `Contact details` |
| `checkout_name` | `Full name` |
| `checkout_email` | `Email` |
| `checkout_phone` | `Phone` |
| `checkout_address` | `Shipping address` |
| `checkout_line1` | `Address` |
| `checkout_line2` | `Apartment, floor (optional)` |
| `checkout_city` | `City` |
| `checkout_postal` | `Postal code` |
| `checkout_country` | `Country` |
| `checkout_note` | `Note for the order (optional)` |
| `checkout_shipping` | `Shipping` |
| `checkout_free` | `Free` |
| `checkout_vat_included` | `incl. VAT` |
| `checkout_total` | `Total` |
| `checkout_payment` | `Payment` |
| `checkout_cod` | `Cash on delivery` |
| `checkout_place_order` | `Place order` |
| `order_title` | `Order` |
| `order_thanks` | `Thank you! Your order #{number} has been received.` |
| `order_not_found` | `We could not find this order.` |
| `order_status_awaiting_fulfillment` | `Being prepared` |
| `order_status_shipped` | `Shipped` |
| `order_status_completed` | `Completed` |
| `order_status_cancelled` | `Cancelled` |
| `order_status_refunded` | `Refunded` |
| `shop_error_invalid_field` | `Please check the highlighted fields.` |
| `shop_error_cart_empty` | `Your cart is empty.` |
| `shop_error_no_shipping` | `We don't ship to this country.` |
| `shop_error_shop_closed` | `The shop is not taking orders right now.` |
| `shop_error_method_unavailable` | `This payment method is not available.` |
| `shop_error_cart_changed` | `Some prices or availability changed. Please review your order.` |

- [ ] **Step 1: Write the failing tests:** extend `site/lib/reservedSlugs.test.js` (`cart`, `checkout`, `order` are reserved) and `backend/internal/api/handlers/reserved_slugs_test.go` (the same three slugs → 422). Add a `shopCore.test.js` case: `checkoutTotals(cart, zone, freeOver)` → `{shipping_minor, total_minor}`, shared by the summary rendering, with the Task 5 numbers (shipping 15000 / total 375000, and 0 / 360000 with free-over).
- [ ] **Step 2: Run to verify they fail.**
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run tests** — backend, site and admin build. Expected: PASS.
- [ ] **Step 5: Local check** (Playwright, en + mk):
  1. Add two items and open `/mk/cart.html`: the lines show, and the quantity edits.
  2. On checkout, choose MK: shipping and total match `GET /shop/api/cart` + options.
  3. Submit with an empty phone: the field is marked and no order is made.
  4. Fill it in and submit: you land on `order.html` with "#100x" and "Being prepared", in Macedonian.
  5. Change the product price in the admin between opening checkout and submitting: the cart-changed message appears with the new total, and no order is made.
  6. A page with the slug `checkout` is rejected in the page editor.
  7. With commerce off, the build has no cart/checkout/order pages.
- [ ] **Step 6: Commit** — `feat(site): add the cart, checkout and order pages`

---

### Task 10: Admin Orders, Shop settings and stock

**Files:**
- Create: `admin/src/pages/admin/OrdersPage.tsx`, `OrderDetailPage.tsx`, `ShopSettingsPage.tsx`
- Modify: `admin/src/api/types.ts`, `admin/src/api/client.ts`, `admin/src/App.tsx` (`orders`, `orders/:id`, `shop-settings`), `admin/src/layouts/AdminLayout.tsx` (Shop section adds Orders and Shop settings when `/config/shop` reports `commerce`), `admin/src/components/admin/ProductVariantsEditor.tsx` (stock column), `admin/src/pages/admin/ProductEditPage.tsx` (save changed stock after the product save)

**Interfaces:**
- `adminApi.shop`:
  - Orders: `listOrders({status,q,page})`, `getOrder(id)`, `setOrderStatus(id, status, note)`, `setOrderNote(id, note)`.
  - Settings and zones: `getSettings()`, `putSettings(s)`, `listZones()`, `createZone(z)`, `updateZone(id,z)`, `deleteZone(id)`.
  - Stock: `getStock(productId)`, `putStock(variantId, {track_stock,on_hand})`.
  - `resync()` → `POST /api/v1/admin/shop-resync`.
  - Everything except `resync` goes through `/api/v1/admin/shop/…`.
- Query keys: `["admin","shop","orders",filters]`, `["admin","shop","order",id]`, `["admin","shop","settings"]`, `["admin","shop","zones"]`, `["admin","shop","stock",productId]`. `["shopConfig"]` holds the public `/config/shop`.
- **Orders page:**
  - A status filter (all + each status, labelled in English as in the table below) and search.
  - Table columns: number, date, buyer, email, total (`formatPrice`), status badge, payment.
  - Pagination as `ArticlesPage`. Each row links to the detail page.
  - When email is not configured (`settings.email_status.configured` from the admin settings GET, which the Settings page already reads), a warning banner: `Order emails are not being sent. Configure email (SMTP or Microsoft Graph) to send confirmations to buyers and new-order alerts to you.` The same banner shows on the Shop settings page.
- **Order detail page:**
  - Lines with VAT per line, then subtotal, shipping (with its VAT), VAT total and total.
  - Buyer, address, note, payment method.
  - Status history.
  - An internal note with Save.
  - One button per allowed next status: Mark shipped, Mark completed, Cancel order, Mark refunded. Cancel and Refund ask for confirmation.
  - A 422 shows its message.
- **Shop settings page:**
  - Owner notification email, saved to Folio `shop.owner_email` through the existing settings PUT.
  - Shipping VAT rate (18/10/5/0 %).
  - Cash on delivery on/off.
  - The zones table (name, countries as comma-separated codes, rate and free-over, entered as prices via `parsePriceInput`) with add, edit and delete.
  - A "Resync catalog" button showing the product count or the error.
  - The currency is shown read-only, with a link to Settings → Shop.
  - When the catalog is off, a hint links to Settings → Shop to turn it on.
- **Stock column:**
  - Shown only when `commerce` is true.
  - Per saved variant (`id > 0`): a "Track" checkbox and an on-hand number input. "Reserved: n" shows when n > 0.
  - New rows show "Save the product first".
  - After a successful product save, changed rows are PUT. A stock error is shown without undoing the product save.
- Status labels (admin, English): `awaiting_fulfillment` "Awaiting fulfilment", `shipped` "Shipped", `completed` "Completed", `cancelled` "Cancelled", `refunded` "Refunded".

- [ ] **Step 1: Build check as the test gate:** `cd admin && npm run build` must pass. There are no admin unit tests in this repo.
- [ ] **Step 2: Implement.**
- [ ] **Step 3: Local check** (Playwright, commerce on):
  1. **Nav:** Orders and Shop settings appear under Shop. With `FOLIO_LOCAL_COMMERCE=0` they don't, and the stock column is hidden.
  2. **Settings and zones:** create a zone (MK, 150 MKD, free over 3,000 MKD) and set the owner email.
  3. **Stock:** track M with on-hand 2 in the product editor and save; the stock API shows it.
  4. **Order flow:**
     - Place an order on the site.
     - The orders list shows it, search by number finds it, and the status filter works.
     - The detail page shows the totals as on the site.
     - Mark it shipped: on-hand drops and history shows the change.
     - Cancel is no longer offered.
  5. **Resync:** shows the product count.
- [ ] **Step 4: Commit** — `feat(admin): add orders, shop settings and stock editing`

---

### Task 11: Docs and full verification

**Files:**
- Modify: `CLAUDE.md`, `README.md`, `.env.example` (if not complete)

- [ ] **Step 1: Docs.**
  - **CLAUDE.md:**
    - Add `commerce` to the module table and the Commands section (`cd commerce && go test ./...`).
    - Add a "Commerce (opt-in)" paragraph: the two switches, `/shop/*` and the admin proxy, catalog sync, signed webhooks, that commerce owns stock/carts/orders, and that prices are never trusted from the browser.
    - Add the `commerce` commit scope.
    - Note that `local-instance.sh` starts commerce unless `FOLIO_LOCAL_COMMERCE=0`.
  - **README:** the shop feature list, and the env vars for enabling commerce in Docker.
- [ ] **Step 2: Full CI-equivalent run with real outputs:**
  - `cd backend && go vet ./... && go build ./... && go test ./...`
  - `cd commerce && go vet ./... && go build ./... && go test -race ./...`
  - `cd admin && npm run build`
  - `cd site && npm test`
  - `docker build .` (say so if unavailable)
- [ ] **Step 3: End-to-end on a fresh local instance** (Playwright):
  1. Reset, en + mk, catalog on, commerce on.
  2. Product with variants and stock, layout with the buy block, header cart icon, zone and owner email.
  3. Buy in mk with COD and see the order page.
  4. The buyer and owner email lines appear in the log.
  5. Ship in the admin, see the stock commit and the shipped email line.
  6. Cancel a second order: its reservation is released and the cancelled email line appears.
- [ ] **Step 4: Unchanged installs.**
  - `FOLIO_LOCAL_COMMERCE=0` with the catalog on: the site matches stage 1, with no shop.js, no buy block output and no cart pages.
  - The catalog also off: a home screenshot byte-identical to `main` (worktree method from stage 1 Task 9).
- [ ] **Step 5: Commit** — `docs: document the commerce service`
