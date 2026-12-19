# Web Shop (Catalog, Cart, Checkout, Payments) — Design

Date: 2026-12-08
Status: Draft, awaiting approval

## Intent

We are moving client sites off WordPress onto Folio. A site that runs a WooCommerce
shop cannot move until Folio can sell. This feature makes Folio a replacement for
WooCommerce *for the shops we actually migrate*: Macedonian shops selling physical
goods in MKD, paid by card (cPay, Halk) or cash on delivery. It is not a
feature-for-feature WooCommerce clone.

## Goals

- A product catalog that works like articles: a Products admin page, a product editor,
  one global **product layout** built from blocks, and `product-*` blocks bound to the
  product being shown. Product pages are static, multilingual, built by Eleventy.
- A persistent, server-side cart (survives reloads and browser restarts) and a
  checkout that collects buyer details and a shipping address.
- Orders with statuses, VAT recorded per line, flat-rate shipping by zone, stock that
  is reserved and decremented safely.
- Payment methods: cPay, Halk, cash on delivery, configured in the admin.
- Order emails to buyer and owner, in the buyer's language.
- **One admin.** The shop owner manages products, orders and payment settings in the
  Folio admin; the commerce companion has no UI of its own.

## Non-goals (for now)

- Customer accounts / login, coupons, tax calculation beyond fixed VAT rates, digital
  downloads, reviews, multiple currencies, refunds through the bank API (refund is a
  manual status change), product import from WooCommerce (products are entered by hand).
- A hosted, multi-tenant payment service. The companion serves exactly one shop.

## Anti-goals (failure even if it works)

- Blog-only installs get slower, heavier or need new configuration. The shop is off by
  default and nothing commerce-related runs or shows until it is enabled.
- Card data, bank credentials or bank callbacks touch the Folio CMS process.
- A price or total taken from the browser is trusted.
- Overselling: two buyers both getting the last item.
- A site rebuild blocks an HTTP response, or the atomic site swap in `site/build.sh`
  is broken.

## Constraints

- Folio ships as one Docker image and is self-hostable (ONCE-style `/storage` volume).
- Go 1.25, Echo v4, SQLite via `modernc.org/sqlite` (no CGO), raw SQL, numbered
  embedded migrations — same conventions as `backend/`.
- The public site is static; anything live (cart, stock, checkout) is client-side JS
  calling an API on the same origin.
- Block types exist in three places that must stay in sync (`blockShared.tsx` +
  inspector, `iframeRenderer.ts`, `site/src/_includes/partials/blocks/*.njk`); dynamic
  Tailwind classes need safelist entries in `site/tailwind.config.js`.
- The admin canvas iframe stays `sandbox="allow-scripts"` (no `allow-same-origin`).
- cPay and Halk adapters exist in `../train-buddy/backend/internal/services/`
  (`payment_provider_cpay.go`, `cpay.go`, `payment_provider_halk*.go`,
  `payment_credentials.go`, ~2k lines with tests). They are tied to clubs and gateway
  versions and must be trimmed to a single merchant.

## Approaches considered

How the commerce companion is packaged next to Folio:

- **A) Separate app in this repo, same Docker image (chosen).** Own Go module
  `commerce/`, own binary, own SQLite file. The entrypoint starts it next to the Folio
  server; the Folio server reverse-proxies `/shop/*` to it, so buyers see one origin
  (cookies, checkout and bank callbacks work without CORS or third-party cookies).
  Keeps the one-image promise while code, database and bank secrets stay separate.
  Cheap to split into its own image later.
- **B) Separate app, own image.** Cleaner process isolation and independent restarts,
  but every self-hoster runs and updates two images, even blog-only users.
- **C) Separate repo/product**, versioned independently so non-Folio sites can use it.
  Essentially the hosted option without the hosting: a second repo and coordinated
  releases for no current need.
- *(Rejected outright)* a package inside the Folio server: loses the separation the
  user asked for — bank secrets and money logic would share the CMS process.

A hosted multi-tenant service (one service for many sites, possibly train-buddy too)
was considered earlier and declined in favour of one companion per install.

## Architecture

```
browser ──► Folio server (:8080)
              ├── /api/v1/*            Folio API (content, config, admin)
              │     └── /api/v1/admin/shop/*  ──(JWT checked, then forwarded with
              │                                   COMMERCE_SECRET)──► commerce internal admin API
              ├── /shop/*              reverse proxy ──► commerce (:8090, localhost only)
              │                          public cart/checkout API + bank callbacks
              ├── /admin/*             admin SPA
              └── /                    static Eleventy site

commerce ──(signed webhook)──► Folio  /api/v1/internal/commerce/events
Folio    ──(COMMERCE_SECRET)──► commerce  /internal/*  (catalog sync, admin ops)
```

### Processes and packaging

- `commerce/` is a new Go module with `cmd/commerce/main.go`. It listens on
  `127.0.0.1:$COMMERCE_PORT` (default 8090) and stores data in `$COMMERCE_DB_PATH`
  (Docker: `/storage/commerce.db`).
- **Two switches, two layers** *(builder's call, settled during review)*:
  - **Catalog** — admin setting `catalog_enabled` (Settings, default off). Turns on the
    Products / Product layout admin pages, the product blocks in the palette, and the
    product + listing pages in the site build. Works with no commerce process: a
    catalog-only site is a supported setup (stage 1, and any later site that only
    shows products). Product API routes are always registered; they return empty when
    off.
  - **Commerce** — deployment env `COMMERCE_ENABLED=true` plus a required
    `COMMERCE_SECRET`. Starts the process and registers `/shop/*`, the shop admin proxy
    and the webhook endpoint. Exposed to the admin and site via `GET /api/v1/config/shop`
    (`{catalog, commerce, currency}`); the admin shows Orders / Shop settings and the
    stock column, and the site loads `shop.js` and renders `product-buy`, `cart-icon`
    and the cart/checkout/order pages, only when `commerce` is true. Commerce without
    catalog is meaningless; the admin shows a hint to turn the catalog on.
  - There is no third "shop enabled" flag. Selling can be paused by disabling every
    payment method, which makes checkout refuse orders with a translated message.
- Catalog sync runs only when commerce is enabled. With commerce off, saving a product
  never calls it.
- `entrypoint.sh` starts the commerce binary in the background before `exec`-ing the
  server, and restarts it if it exits (simple loop). The Dockerfile builds the extra
  binary. `make dev` starts it too when enabled.
- `docker-compose.yml` / `deploy/Caddyfile`: add `handle /shop/* { reverse_proxy backend:8080 }`
  so the Caddy deployment routes the same way.
- In dev, Vite's proxy adds `/shop` alongside `/api` and `/uploads`.

### Trust between the two

- One shared secret, `COMMERCE_SECRET`.
- Folio → commerce internal calls carry it as a bearer token; commerce's `/internal/*`
  is reachable only from localhost **and** requires the token. The `/shop/*` proxy in
  Folio never forwards to `/internal/*`.
- Commerce → Folio webhooks are signed `HMAC-SHA256(secret, timestamp + "." + body)`
  in a header with the timestamp; Folio rejects bad signatures and timestamps older
  than 5 minutes.

## Data ownership

| Data | Owner | Notes |
| --- | --- | --- |
| Product content: translations (title, slug, description, excerpt, meta), images, categories, option names/values | Folio DB | Rendered statically |
| Variants: SKU, price, sale price, VAT rate, enabled | Folio DB | Rendered statically; **pushed** to commerce on save |
| Stock per variant | commerce | Edited from the Folio product editor via the admin proxy; shown live on the site |
| Carts, orders, order lines, payments, shipping zones, payment-provider settings & credentials | commerce | |
| Shop settings shown on the site (currency label, `catalog_enabled`) | Folio settings | |
| Email sending, UI strings, theme | Folio | Commerce asks nothing of them except via webhooks |

Money is stored as integer minor units everywhere (`*_minor INTEGER`), with a single
shop currency (default `MKD`). Prices are entered **VAT-inclusive**.

### Catalog sync

On every product save/publish/unpublish/delete in the Folio admin, the Folio handler
pushes the product's sellable variants (`variant_id, product_id, sku, title per lang,
price_minor, sale_price_minor, vat_rate_bp, enabled, published`) to
`PUT /internal/catalog/products/:id`. The save fails visibly (502 with a message) if
commerce is unreachable, so the two never silently diverge. An admin "Resync catalog"
action pushes everything (also run once at commerce startup by Folio's request, or on
demand). Commerce prices carts and orders **only** from its synced copy.

## Folio side

### Database (new migration in `backend/internal/db/migrations/`)

- `products` (id, is_featured, published_at, created_at, updated_at) — mirrors `articles`.
- `product_translations` (product_id, lang_code, slug, title, excerpt, description,
  meta_title, meta_description; UNIQUE(product_id, lang_code), UNIQUE(lang_code, slug)).
- `product_images` (product_id, media path, sort order).
- `product_categories` + `product_category_translations` (slug, name per lang) and a
  `product_category_links` join. Flat categories (no nesting) for v1.
- `product_options` / `product_option_values` with translations (e.g. Size: S/M/L).
- `product_variants` (id, product_id, sku UNIQUE, price_minor, sale_price_minor NULL,
  vat_rate_bp, enabled, sort) + `product_variant_values` (variant ↔ option value).
  A simple product has exactly one variant with no option values.

Optimistic concurrency as for articles (`knownUpdatedAt`, 409 on stale write).

### API

- Public: `GET /api/v1/products`, `GET /api/v1/products/:slug`,
  `GET /api/v1/product-categories`, `GET /api/v1/config/product-layout`,
  `GET /api/v1/config/shop` (`catalog`, `commerce`, currency, display format). Matching
  `site/src/_data/products.js`, `product_layout.js`, `shop.js`.
- Admin: CRUD for products and categories (mirrors articles); `GET/PUT` of the
  `product_layout` setting (mirrors `article_layout`).
- Admin proxy: `/api/v1/admin/shop/*` → commerce `/internal/admin/*` (orders,
  stock, shipping zones, payment settings). JWT + `SameOrigin` as for other admin
  writes; Folio adds the bearer secret.
- Internal: `POST /api/v1/internal/commerce/events` (signed webhook, see below).
- `/shop/*` reverse proxy (`httputil.ReverseProxy`), registered before the static
  catch-all, only when enabled.
- Saving products/categories/layout calls `triggerSiteRebuild()` as articles do.

### Admin (React)

- **Products** list + **Product edit** page (like `ArticlesPage` / `ArticleEditPage`):
  per-language tabs for content, images from the media picker, categories, options and
  a generated variant table (SKU, price, sale price, VAT rate, enabled, **stock** — the
  stock column reads/writes commerce through the proxy).
- **Product layout** builder page (like `ArticleBuilderPage`), previewing with a chosen
  sample product.
- **Orders** list (filter by status, search by number/email) and **Order detail**
  (lines, totals with VAT breakdown, buyer, address, payment method and provider
  reference, status history, internal note, status change buttons).
- **Shop settings**: currency, owner notification email, default VAT rate,
  shipping VAT rate, shipping zones and rates, payment methods (cPay, Halk, COD) with
  their settings. Secrets are write-only: the admin shows "set" / "not set", never the
  value.
- Query keys: `["admin", "products", ...]`, `["admin", "shop", "orders", ...]` etc.

### Blocks (each in all three places)

Product layout (bound to the current product, like `article-*`):
- `product-title`, `product-price` (shows sale price with struck-through regular price),
  `product-gallery`, `product-description`, `product-excerpt`, `product-category`,
  `product-sku`.
- `product-buy`: option pickers + quantity + "Add to cart". Client JS selects the
  variant, shows its price, fetches live stock and disables out-of-stock combinations.

Anywhere (home, pages, header):
- `product-grid` (by category / featured / latest, like `article-grid`) and
  `product-card`.
- `cart-icon` (header): count badge, opens the cart drawer.

In the admin canvas the buy block and cart icon render static placeholders (no calls
to `/shop/*` from the sandboxed iframe).

### Site (Eleventy)

- `/{lang}/products/{slug}.html` from `product.njk` with the product layout
  (pagination like `article.njk`), OG tags with `og:type=product` and price meta.
- `/{lang}/products/` and `/{lang}/products/category/{slug}/` listing pages.
- `/{lang}/cart.html`, `/{lang}/checkout.html`, `/{lang}/order.html` — static shells in
  the site's own layout (header, footer, theme) whose content is driven by
  `site-assets/shop.js` calling the commerce API. *(Builder note: this replaces the
  earlier idea of a checkout page rendered by commerce — it gets the shop's header,
  footer, theme and translations for free, and commerce stays UI-less.)*
- `shop.js`: cart drawer, add-to-cart, live stock on product pages, checkout form,
  submission, payment redirect (auto-submitted form for the bank's `CheckoutAction`),
  order-result polling. Initialises on `DOMContentLoaded`; not loaded at all when the
  shop is disabled.
- New UI strings (cart, checkout, order statuses, errors) added to the `ui_strings`
  defaults in `seedSettings()`, translated per language like existing strings.

## Commerce side

### Public API (under `/shop/api`, via Folio's proxy)

- `GET  /shop/api/cart` / `POST /shop/api/cart/items` / `PATCH|DELETE /shop/api/cart/items/:variant_id`
  — cart identified by cookie `folio_cart` (random 256-bit token, HttpOnly, Secure in
  prod, `SameSite=Lax`, `Path=/shop`, 30-day sliding expiry). Responses include
  current prices from the synced catalog, line totals and a `changed` flag when a price
  or availability changed since the item was added.
- `GET  /shop/api/stock?variants=...` — live availability for product pages.
- `GET  /shop/api/checkout/options?country=...` — shipping zones/rates and enabled
  payment methods.
- `POST /shop/api/checkout` — buyer (name, email, phone), shipping address, note,
  shipping choice, payment method, language, and the cart total the buyer saw.
  Commerce recomputes everything; if the total differs it returns 409 with the new
  cart. Creates the order, reserves stock, and returns either
  `{kind:"redirect", url, fields}` (card) or `{kind:"done", order}` (COD).
- `GET  /shop/api/orders/:public_token` — order status for the result page (random
  token, not the sequential number).
- `/shop/payments/{provider}/callback/{ok|fail}` and the cPay push endpoint — bank
  callbacks.
- Rate-limit and Turnstile on `POST /checkout`, reusing Folio's approach (Turnstile is
  verified by Folio's proxy before forwarding, so commerce needs no Turnstile key).

### Orders and stock

- Statuses: `pending_payment` → `paid` → `shipped` → `completed`; `cancelled` from any
  status before `shipped`; `refunded` after `paid` (manual);
  `paid_needs_attention` for a late payment on a cancelled order with no stock left
  (see Payments). COD orders go
  `awaiting_fulfillment` → `shipped` → `completed` (marked paid on completion).
- Order number: sequential per shop (`#1001`…) for humans; `public_token` for URLs.
- Lines snapshot SKU, title in the buyer's language, unit price, VAT rate and VAT
  amount; totals store subtotal, shipping, VAT total, grand total.
- Stock: per-variant `on_hand` and `reserved` in one SQLite transaction
  (`BEGIN IMMEDIATE`). Checkout reserves; a paid card order or a shipped COD order
  commits (on_hand −= qty, reserved −= qty); cancellation, a failed card payment or a
  card order left `pending_payment` for 30 minutes releases the reservation (a
  background sweeper). A variant with no stock tracking (`track_stock=false`) is always
  available.

### Shipping and VAT

- Zones: a name, a list of country codes (default zone "North Macedonia" = `MK`), a
  flat rate, and an optional free-shipping threshold. Address country picks the zone;
  no zone → cannot ship there.
- VAT: per-variant rate in basis points (1800/1000/500, default from settings).
  VAT per line = `round(gross × rate / (10000 + rate))`. Shipping uses the shipping VAT
  rate setting. Rounding to whole minor units per line.

### Payments

- Port `PaymentProvider` from train-buddy, single merchant: drop club IDs, gateway
  versions and per-club routes; keep `BuildCheckout`, `ParseReference`,
  `VerifyCallback`, `CallbackChannel` (including cPay push-source CIDR trust and Halk
  hash v3), environments `mock`/`test`/`prod`, and the in-process mock gateway for dev.
  Port their tests.
- Credentials stored encrypted in the commerce DB (AES-GCM, key derived from
  `COMMERCE_SECRET` via HKDF), following `payment_credentials.go`.
- Every attempt is a `payments` row (order, provider, reference, amount, status, raw
  provider reference). Only a verified callback on a trusted channel marks an order
  paid, and only if amount and currency match. Duplicate callbacks are idempotent.
- **Late and missing confirmations** *(decided by the user)*:
  - Before the 30-minute sweeper cancels a `pending_payment` card order, it asks the
    provider for the status where the provider supports it (Halk: port
    `payment_provider_halk_query.go`). Paid → apply as a verified result; still
    pending/unknown or failed → cancel. cPay has no status query and relies on its push.
  - A verified payment that arrives for a **cancelled** order tries to reserve and
    commit the stock again. If enough stock exists, the order becomes `paid` as normal.
    If not, it becomes `paid_needs_attention` (shown prominently in Orders, owner gets
    an email via a `order.needs_attention` webhook event). The owner refunds manually
    in the bank's merchant panel and then sets the order to `refunded`, or restocks
    and moves it on. No automatic refund through the bank API.
  - The 30-minute hold is a setting (`card_hold_minutes`, default 30).
- After the bank, the browser lands on `/{lang}/order.html?t=<public_token>`, which
  polls the order status.

### Webhooks to Folio

- Events: `order.created`, `order.paid`, `order.status_changed`, `order.cancelled`,
  `order.needs_attention`.
- Written to an `outbox` table in the same transaction as the change, delivered by a
  worker with exponential backoff, at-least-once; each event has an id so Folio can
  dedupe.
- Folio sends: buyer confirmation on `order.created` (COD) or `order.paid` (card),
  owner notification on the same, buyer notice on `shipped` and `cancelled`. Templates
  in Folio, in the order's language, through the existing `EmailSender`.

## Delivery stages

Each stage is shippable on its own.

1. **Catalog** — Folio tables, API, admin Products + Product layout, all product
   blocks except `product-buy` / `cart-icon`, site product and listing pages. Variant
   prices live in Folio. No commerce process yet; the shop shows products only.
2. **Cart, checkout, orders** — the `commerce/` module and packaging, catalog sync,
   cart, stock, checkout, shipping, VAT, COD, outbox webhooks, emails, `product-buy`,
   `cart-icon`, cart/checkout/order pages, admin Orders and Shop settings (without
   card providers).
3. **Card payments** — cPay and Halk adapters (incl. Halk status query), credential
   storage, callbacks, pre-cancel status check, late-payment handling
   (`paid_needs_attention`), mock gateway, Payments section in Shop settings.

## Left to the builder

- Exact table/column names, package layout inside `commerce/`, and handler file split.
- The commerce supervision loop in `entrypoint.sh` (keep it simple).
- Visual design of the cart drawer, checkout form and admin order pages, within the
  existing admin and theme conventions.
- Which product blocks get `elementId` / `customClass` (follow existing block rules).
- Test coverage: commerce pricing/VAT rounding, stock reservation under concurrency,
  outbox delivery, webhook signature checks, ported provider tests; Folio product
  repository tests mirroring the article ones; `site/lib` unit tests for any new
  helpers.
