# Shop Stage 1 — Product Catalog Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Add a multilingual product catalog to Folio: products with images, categories, options and variants managed in the admin; one global product layout built from `product-*` blocks; static product, listing and category pages; product grids usable on any page — all behind a catalog on/off setting.

**Architecture:** Products mirror articles end to end: new tables and repository functions in `backend/`, admin and public endpoints, an Eleventy `_data` file per endpoint, a `product.njk` page that renders the `product_sections` layout with `_productCtx` bound to the current product, and `product-*` blocks implemented in the three usual places (admin definitions/inspectors, `iframeRenderer.ts`, `.njk` partials). No commerce process exists in this stage; prices live in Folio.

**Tech Stack:** Go 1.25 / Echo v4 / SQLite (`modernc.org/sqlite`), React 19 + TanStack Query + Tailwind v4 (admin), Eleventy 3 + Nunjucks + Tailwind v3 (site), `node --test`.

**Spec:** `docs/superpowers/specs/2026-12-08-web-shop-design.md` (stage 1 = "Catalog"; read "Folio side" and "Processes and packaging → Two switches").

## Global Constraints

- No ORM: raw SQL and manual scanning, as in `backend/internal/models/repository.go`. Product code goes in new files (`repository_products.go`, `products.go`), not appended to `repository.go`.
- Migrations: new embedded numbered file `backend/internal/db/migrations/006_products.sql`.
- Responses via `respondError(c, code, msg)` / `msgResponse`; pagination via `paginationParams(c)`.
- Optimistic concurrency: product updates take `knownUpdatedAt` (`"2006-01-02 15:04:05"` UTC of the client's `updated_at`) and return `models.ErrStaleWrite` → HTTP 409 with the existing message `"This record was modified by someone else since you opened it. Reload to get the latest version."`.
- Money: integer minor units (`*_minor INTEGER`), prices entered **VAT-inclusive**; one shop currency, default `"MKD"`.
- VAT rate stored in basis points (`vat_rate_bp`): 1800 = 18 %. Admin offers 18 %, 10 %, 5 %, 0 %; the backend accepts any integer 0–10000.
- Rebuilds go through `triggerSiteRebuild()` with the same 30 s wait-then-detach pattern as articles; never block indefinitely.
- Admin: API calls through `adminApi.*`; authenticated query keys start with `["admin", ...]`; colours via CSS variables (`text-(--color-accent)` etc.).
- Every block type is added in all three places; the admin canvas iframe stays `sandbox="allow-scripts"` and makes no network calls for product blocks (it uses context or mock data).
- Product blocks that take `elementId` also take `customClass`, placed on the same element in `.njk` and `iframeRenderer.ts`.
- New dynamic Tailwind class families need a safelist entry in `site/tailwind.config.js` (existing patterns already cover spacing, grid, text, rounded).
- Catalog switch: settings key `shop` = `{"catalog_enabled": bool, "currency": "MKD", "default_vat_rate_bp": 1800}`; default (absent) means catalog **off**. Public product endpoints are always registered and return empty/404 when off.
- URLs: product `/{lang}/products/{slug}.html`, listing `/{lang}/products/`, category `/{lang}/products/category/{slug}/`.
- Commits: Conventional Commits with scopes `backend`, `admin`, `site`; end each message with `Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>`.

## Local Instance Testing

Every task that changes behaviour a user can see is verified on a **local Folio instance** built from the working tree, not only by unit tests. Task 0 adds `scripts/local-instance.sh` for this. Rules:

- The instance is isolated: its own port (`FOLIO_LOCAL_PORT`, default `18080`), DB, uploads and site dist under `.local/` (gitignored). It never touches the developer's `.env`, `backend/blog.db` or port 8080.
- It serves everything from one origin like production: API, the **built** admin (`admin/dist`) at `/admin/`, and the built site. After admin changes, run `cd admin && npm run build` before checking the UI.
- API checks use `scripts/local-instance.sh api <METHOD> <path> [json]` (logged-in curl). Site checks read the generated HTML in `.local/site-dist` or fetch it from the instance.
- Admin UI checks are throwaway Playwright scripts kept in the session scratchpad, **not** committed, run with `npx -y -p playwright node <script>.mjs` (browsers are already in `~/.cache/ms-playwright`). Another agent is building the committed e2e suite; do not add e2e tests to the repo.
- Each "Local check" step lists what to do and what to see. Report the actual output. If a check cannot be run, the task is not done: say why.

## Review Focus

1. **Missing translation in a non-default language** — the product (and its category) still gets a page in every language using the default-language content, as articles do; option labels fall back to the default language. Pinned in Task 2 (`TestPublicProduct_OptionLabelFallback`) and Task 5 (fallback in `products.js`, checked in the build step).
2. **Publishing a product with no enabled variant** — rejected with 422 `"a published product needs at least one enabled variant"`, so no product page ever shows without a price. Pinned in Task 3 (`TestCreateProduct_PublishedNeedsEnabledVariant`).
3. **Variant referencing a removed option value** — saving rejects it (422) instead of storing a dangling key. Pinned in Task 3 (`TestUpdateProduct_UnknownValueKey`).
4. **Deleting a category used by products** — links go, products stay published and unchanged. Pinned in Task 2 (`TestDeleteProductCategory_KeepsProducts`).
5. **Turning the catalog off after products exist** — public list is empty, product by slug is 404, site build emits no product pages, admin hides the Shop nav. Pinned in Task 3 (`TestPublicProducts_CatalogOff`) and Task 5 build check.

---

## File Structure

Backend
- Create `backend/internal/db/migrations/006_products.sql` — all catalog tables.
- Create `backend/internal/models/products.go` — product/category types.
- Create `backend/internal/models/repository_products.go` — product + category SQL.
- Create `backend/internal/models/repository_products_test.go`.
- Create `backend/internal/api/handlers/products.go` — admin + public product/category/shop handlers, validation.
- Create `backend/internal/api/handlers/products_test.go`.
- Modify `backend/internal/api/handlers/settings.go` — add `"shop"`, `"product_sections"` to `settingsKeys`.
- Modify `backend/cmd/server/main.go` — routes; add product UI strings to the `ui_strings` seed.

Site
- Create `site/lib/price.js` + `site/lib/price.test.js` — price formatting and ranges.
- Create `site/lib/mediaImage.js` + `site/lib/mediaImage.test.js` — `{src,thumb,og,width,height}` → URLs (shared by `coverImage`).
- Modify `site/eleventy.config.js` — filters `formatPrice`, `productPrice`, `mediaImage`; `coverImage` uses `mediaImage`; `langSwitchUrl` index learns products and categories.
- Create `site/src/_data/shop.js`, `products.js`, `product_categories.js`, `product_layout.js`.
- Modify `site/src/_data/i18n.js` — product string defaults.
- Create `site/src/product.njk`, `products.njk`, `product-category.njk`.
- Create block partials in `site/src/_includes/partials/blocks/`: `product-grid.njk`, `product-card.njk`, `product-image.njk`, `product-title.njk`, `product-price.njk`, `product-excerpt.njk`, `product-category.njk`, `product-sku.njk`, `product-gallery.njk`, `product-description.njk`.
- Modify dispatchers: `site/src/index.njk`, `page.njk`, `article.njk`, `_includes/partials/blocks/container.njk`, `slideshow.njk`.

Admin
- Modify `admin/src/api/types.ts`, `admin/src/api/client.ts`.
- Create `admin/src/utils/price.ts` — same rules as `site/lib/price.js`.
- Create `admin/src/pages/admin/ProductsPage.tsx` (list + categories panel), `ProductEditPage.tsx`, `ProductBuilderPage.tsx`.
- Create `admin/src/components/admin/ProductVariantsEditor.tsx` — options + variant table.
- Modify `admin/src/App.tsx`, `admin/src/layouts/AdminLayout.tsx`, `admin/src/pages/admin/SettingsPage.tsx`.
- Blocks: modify `admin/src/components/admin/blockShared.tsx`, `wysiwyg/LeftSidebar.tsx`, `wysiwyg/InspectorPanel.tsx`, `wysiwyg/iframeRenderer.ts`, `wysiwyg/Canvas.tsx`, `wysiwyg/WysiwygShell.tsx`; create `wysiwyg/ProductFieldInspector.tsx`, `wysiwyg/ProductGridInspector.tsx`.

Docs
- Modify `CLAUDE.md` (product block family, `shop` setting), `README.md` feature list.

---

### Task 0: Local instance script

**Files:**
- Create: `scripts/local-instance.sh` (executable)
- Modify: `.gitignore` (add `.local/`)

**Interfaces:**
- Produces: `scripts/local-instance.sh <command>`, run from any directory (resolves the repo root from its own path):
  - `start` — creates `.local/{uploads,site-dist}`; builds `.local/folio-server` and `.local/create-admin` from `backend/`; starts the server from `backend/` (so `../config.yaml` and `../site/build.sh` resolve) in the background with `PORT=$FOLIO_LOCAL_PORT` (default 18080), `DB_PATH=.local/folio.db`, `UPLOAD_DIR=.local/uploads`, `SITE_DIST=.local/site-dist`, `ADMIN_DIST=admin/dist`, `JWT_SECRET` = a random value saved in `.local/jwt_secret` (reused on restart), and every email/Turnstile variable empty; writes the PID to `.local/server.pid` and logs to `.local/server.log`; waits for `GET /up` (30 s max); creates or updates the admin user `admin` / `local-admin`; logs in and stores the cookie in `.local/cookies.txt`; runs an initial site build (`SITE_DIST=.local/site-dist BACKEND_URL=http://localhost:$PORT bash site/build.sh`). Prints the URLs. Does not use `.env`.
  - `stop` — kills the PID, removes the pid file.
  - `reset` — `stop`, then deletes `.local/` (fresh DB).
  - `api <METHOD> <path> [json-body]` — `curl -sS -b/-c .local/cookies.txt -X METHOD http://localhost:$PORT/api/v1<path>` with `Content-Type: application/json`, printing the body and then `HTTP <code>` on its own line; logs in again once on 401.
  - `rebuild` — `POST /admin/rebuild` and waits for it to finish.
  - `sql <statement>` — `sqlite3 .local/folio.db "<statement>"`.
  The server serves the built admin from `admin/dist`, so `start` warns when `admin/dist/index.html` is missing.

- [ ] **Step 1: Write the script and the `.gitignore` entry**

- [ ] **Step 2: Local check**

Run: `scripts/local-instance.sh reset && scripts/local-instance.sh start && scripts/local-instance.sh api GET /admin/articles && curl -s -o /dev/null -w '%{http_code}\n' http://localhost:18080/en/ && scripts/local-instance.sh stop`
Expected: the article list JSON then `HTTP 200`; the home page returns `200`; nothing written to `backend/blog.db` (check its mtime is unchanged) and port 8080 not used.

- [ ] **Step 3: Commit**

```bash
git add scripts/local-instance.sh .gitignore
git commit -m "chore: add a script to run an isolated local instance"
```

---

### Task 1: Catalog schema and product admin repository

**Files:**
- Create: `backend/internal/db/migrations/006_products.sql`
- Create: `backend/internal/models/products.go`
- Create: `backend/internal/models/repository_products.go`
- Test: `backend/internal/models/repository_products_test.go`

**Interfaces:**
- Produces (package `models`):
  ```go
  var ErrDuplicateSKU = errors.New("duplicate SKU")

  type ProductTranslation struct {
      LangCode, Slug, Title, Excerpt, Description, MetaTitle, MetaDescription string // json: lang_code, slug, title, excerpt, description, meta_title, meta_description
  }
  type ProductOptionValue struct {
      Key    string            `json:"key"`    // client-generated, stable, unique within product
      Sort   int               `json:"sort"`
      Labels map[string]string `json:"labels"` // lang → label
  }
  type ProductOption struct {
      Key    string               `json:"key"`
      Sort   int                  `json:"sort"`
      Names  map[string]string    `json:"names"` // lang → name
      Values []ProductOptionValue `json:"values"`
  }
  type ProductVariant struct {
      ID             int64    `json:"id"`               // 0 = new
      SKU            string   `json:"sku"`
      PriceMinor     int64    `json:"price_minor"`
      SalePriceMinor *int64   `json:"sale_price_minor"` // nil = not on sale
      VATRateBP      int      `json:"vat_rate_bp"`
      Enabled        bool     `json:"enabled"`
      Sort           int      `json:"sort"`
      ValueKeys      []string `json:"value_keys"`       // one key per option; empty for a simple product
  }
  type Product struct {
      ID           int64                `json:"id"`
      IsFeatured   bool                 `json:"is_featured"`
      PublishedAt  *time.Time           `json:"published_at"`
      CreatedAt    time.Time            `json:"created_at"`
      UpdatedAt    time.Time            `json:"updated_at"`
      Translations []ProductTranslation `json:"translations"`
      Images       []string             `json:"images"`       // media filenames, in display order
      CategoryIDs  []int64              `json:"category_ids"`
      Options      []ProductOption      `json:"options"`
      Variants     []ProductVariant     `json:"variants"`
  }
  type PaginatedProducts struct { Items []Product; Total, Page, Limit int } // json like PaginatedArticles

  func (r *Repository) CreateProduct(ctx context.Context, p Product) (int64, error)
  func (r *Repository) GetProductByID(ctx context.Context, id int64) (*Product, error)        // nil,nil when absent
  func (r *Repository) ListAllProducts(ctx context.Context, limit, offset int) ([]Product, int, error) // newest first
  func (r *Repository) UpdateProduct(ctx context.Context, p Product, knownUpdatedAt string) error
  func (r *Repository) DeleteProduct(ctx context.Context, id int64) error
  func (r *Repository) ProductSlugConflictExists(ctx context.Context, slug, langCode string, excludeProductID int64) (bool, error)
  ```
  Slices are never nil in returned products (empty `[]`), maps never nil.

- [ ] **Step 1: Write `006_products.sql`**

Tables (all `ON DELETE CASCADE` to their parent; `IF NOT EXISTS`):
- `products (id PK, is_featured INT NOT NULL DEFAULT 0, published_at DATETIME, created_at, updated_at DEFAULT CURRENT_TIMESTAMP)`
- `product_translations (product_id, lang_code, slug, title, excerpt, description, meta_title, meta_description; UNIQUE(product_id, lang_code), UNIQUE(lang_code, slug))`
- `product_images (product_id, path TEXT NOT NULL, sort INT)`
- `product_categories (id PK, sort INT NOT NULL DEFAULT 0, created_at)`, `product_category_translations (category_id, lang_code, slug, name; UNIQUE(category_id, lang_code), UNIQUE(lang_code, slug))`, `product_category_links (product_id, category_id, PRIMARY KEY(product_id, category_id))`
- `product_options (id PK, product_id, key TEXT, sort, names TEXT NOT NULL DEFAULT '{}'  -- JSON lang→name; UNIQUE(product_id, key))`
- `product_option_values (id PK, option_id, product_id INT NOT NULL, key TEXT, sort, labels TEXT NOT NULL DEFAULT '{}'; UNIQUE(product_id, key))` — `product_id` is denormalised so value keys are unique per product
- `product_variants (id PK, product_id, sku TEXT NOT NULL UNIQUE, price_minor INT NOT NULL, sale_price_minor INT, vat_rate_bp INT NOT NULL DEFAULT 1800, enabled INT NOT NULL DEFAULT 1, sort INT)`
- `product_variant_values (variant_id, value_key TEXT, PRIMARY KEY(variant_id, value_key))`

No seed rows.

- [ ] **Step 2: Write the failing tests** in `repository_products_test.go` (reuse `openTestDB` from `repository_concurrency_test.go`):

```go
func TestProduct_CreateGetRoundTrip(t *testing.T)
// create a product with 2 translations (en, mk), images ["a.webp","b.webp"],
// option {Key:"size", Names:{"en":"Size"}, Values:[{Key:"s",Labels:{"en":"S"}},{Key:"m",Labels:{"en":"M"}}]},
// variants [{SKU:"TS-S",PriceMinor:120000,VATRateBP:1800,Enabled:true,ValueKeys:["s"]},
//           {SKU:"TS-M",PriceMinor:130000,SalePriceMinor:ptr(110000),VATRateBP:1800,Enabled:true,ValueKeys:["m"]}]
// GetProductByID returns identical translations, images in order, option/values in sort order,
// variants with non-zero IDs, SalePriceMinor nil for TS-S and 110000 for TS-M.

func TestUpdateProduct_KeepsVariantIDs(t *testing.T)
// after create, update with TS-S (same ID, price 125000) and a new TS-L (ID 0), TS-M omitted.
// want: TS-S keeps its ID with price 125000; TS-L gets a new ID; TS-M is gone.

func TestUpdateProduct_StaleWrite(t *testing.T)
// update with knownUpdatedAt "2000-01-01 00:00:00" → errors.Is(err, models.ErrStaleWrite).

func TestProduct_DuplicateSKU(t *testing.T)
// second product reusing SKU "TS-S" → errors.Is(err, models.ErrDuplicateSKU) on create and on update;
// a failed update leaves the product unchanged (transaction rolled back).

func TestProductSlugConflictExists(t *testing.T)
// same slug in same lang for another product → true; excluding own id → false; other lang → false.
```

- [ ] **Step 3: Run to verify they fail**

Run: `cd backend && go test ./internal/models -run 'TestProduct|TestUpdateProduct' -v`
Expected: FAIL (compile errors: undefined `models.Product`).

- [ ] **Step 4: Implement `products.go` types and the six repository functions**

`CreateProduct` and `UpdateProduct` run in one `sql.Tx`. Update: guarded `UPDATE products ... WHERE id=? AND updated_at=?` (0 rows → `ErrStaleWrite`); upsert translations as `UpdateArticle` does; replace images, category links, options and option values wholesale; variants: update rows whose ID belongs to this product, insert ID 0 rows, delete this product's variants not in the list; rebuild `product_variant_values`. Map a SQLite UNIQUE violation on `product_variants.sku` (error text contains `product_variants.sku`) to `ErrDuplicateSKU`. `names`/`labels` are stored as JSON text.

- [ ] **Step 5: Run to verify they pass**

Run: `cd backend && go test ./internal/models -v -run 'TestProduct|TestUpdateProduct' && go vet ./...`
Expected: PASS, vet clean.

- [ ] **Step 6: Commit**

```bash
git add backend/internal/db/migrations/006_products.sql backend/internal/models/products.go backend/internal/models/repository_products.go backend/internal/models/repository_products_test.go
git commit -m "feat(backend): add product catalog schema and repository"
```

---

### Task 2: Categories and public product queries

**Files:**
- Modify: `backend/internal/models/products.go`, `backend/internal/models/repository_products.go`
- Test: `backend/internal/models/repository_products_test.go`

**Interfaces:**
- Consumes: Task 1 types; `CoverImage` from `models.go`.
- Produces:
  ```go
  type ProductCategoryTranslation struct { LangCode, Slug, Name string } // json lang_code, slug, name
  type ProductCategory struct { ID int64; Sort int; Translations []ProductCategoryTranslation } // json id, sort, translations
  type PublicProductCategory struct { ID int64; Slug, Name string } // json id, slug, name

  type PublicOptionValue  struct { Key, Label string }                      // json key, label
  type PublicOption       struct { Key, Name string; Values []PublicOptionValue } // json key, name, values
  type PublicVariant      struct { ID int64; SKU string; PriceMinor int64; SalePriceMinor *int64; VATRateBP int; ValueKeys []string } // json as ProductVariant
  type PublicProduct struct {
      ID int64; IsFeatured bool; PublishedAt *time.Time; UpdatedAt time.Time
      LangCode, Slug, Title, Excerpt, Description, MetaTitle, MetaDescription string
      Images     []CoverImage            `json:"images"`     // Src = filename; variants resolved from media_files
      Categories []PublicProductCategory `json:"categories"`
      Options    []PublicOption          `json:"options"`
      Variants   []PublicVariant         `json:"variants"`   // enabled only, sort order
      PriceMinMinor int64 `json:"price_min_minor"` // over enabled variants of effective price (sale if set, else price)
      PriceMaxMinor int64 `json:"price_max_minor"`
      RegularMinMinor int64 `json:"regular_min_minor"` // min of regular price over enabled variants
      OnSale bool `json:"on_sale"` // any enabled variant has a sale price
  }
  type PaginatedPublicProducts struct { Items []PublicProduct; Total, Page, Limit int }

  func (r *Repository) ListProductCategories(ctx context.Context) ([]ProductCategory, error) // by sort, id
  func (r *Repository) CreateProductCategory(ctx context.Context, c ProductCategory) (int64, error)
  func (r *Repository) UpdateProductCategory(ctx context.Context, c ProductCategory) error
  func (r *Repository) DeleteProductCategory(ctx context.Context, id int64) error
  func (r *Repository) ProductCategorySlugConflictExists(ctx context.Context, slug, langCode string, excludeID int64) (bool, error)
  func (r *Repository) ListPublicProductCategories(ctx context.Context, langCode string) ([]PublicProductCategory, error) // only categories with a translation in langCode
  func (r *Repository) ListPublishedProducts(ctx context.Context, langCode, fallbackLang, categorySlug string, limit, offset int) ([]PublicProduct, int, error)
  func (r *Repository) GetPublishedProductBySlug(ctx context.Context, slug, langCode, fallbackLang string) (*PublicProduct, error)
  ```
  "Published" = `published_at IS NOT NULL AND published_at <= datetime('now')`. List order: `published_at DESC, id DESC`, like articles. Products are listed only in languages they have a translation for (the site adds fallbacks, as for articles). `categorySlug` matches the category's slug in `langCode`. `fallbackLang` is used only for option names/labels and category names missing in `langCode`.

- [ ] **Step 1: Write the failing tests**

```go
func TestListPublishedProducts_FiltersAndPrices(t *testing.T)
// p1 published with variants 120000 and 130000/sale 110000 → PriceMin 110000, PriceMax 120000, RegularMin 120000, OnSale true.
// p2 draft → excluded. p3 published with one disabled variant + one enabled 50000 → Variants has 1 item.
// category "shirts" (en) linked to p1 only: ListPublishedProducts(ctx,"en","en","shirts",100,0) → [p1].

func TestPublicProduct_OptionLabelFallback(t *testing.T)
// option Names {"en":"Size"}, value Labels {"en":"S"}; product has en+mk translations.
// GetPublishedProductBySlug(ctx, mkSlug, "mk", "en") → Options[0].Name == "Size", Values[0].Label == "S".

func TestPublicProduct_ImagesResolveVariants(t *testing.T)
// media_files row for "a.webp" with thumb "a-thumb.webp", 1200x800; product image "a.webp"
// → Images[0] == CoverImage{Src:"a.webp", Thumb:"a-thumb.webp", Width:1200, Height:800, OG: ...as stored}.

func TestDeleteProductCategory_KeepsProducts(t *testing.T)
// delete a category linked to a published product → product still listed, Categories empty,
// GetProductByID(...).CategoryIDs empty.
```

- [ ] **Step 2: Run to verify they fail**

Run: `cd backend && go test ./internal/models -run 'TestListPublishedProducts|TestPublicProduct|TestDeleteProductCategory' -v`
Expected: FAIL (undefined functions).

- [ ] **Step 3: Implement the category functions and the two public queries**

Load list rows first, then batch-load images (joined to `media_files` the way `coverImageJoin` picks the newest row per filename), categories, options and enabled variants for the page's product IDs, as `loadTranslations` does for articles. Compute the price fields in Go.

- [ ] **Step 4: Run to verify they pass**

Run: `cd backend && go test ./internal/models -v && go vet ./...`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add backend/internal/models
git commit -m "feat(backend): add product categories and public product queries"
```

---

### Task 3: Product, category and shop handlers and routes

**Files:**
- Create: `backend/internal/api/handlers/products.go`
- Test: `backend/internal/api/handlers/products_test.go`
- Modify: `backend/internal/api/handlers/settings.go` (`settingsKeys` += `"shop"`, `"product_sections"`)
- Modify: `backend/cmd/server/main.go` (routes, `ui_strings` seed)

**Interfaces:**
- Consumes: Tasks 1–2 repository functions; `triggerSiteRebuild`, `paginationParams`, `resolveBlockTranslations`, `respondError` (package `handlers`); `cfg.DefaultLanguage().Code`.
- Produces:
  ```go
  type ProductsHandler struct { repo *models.Repository; cfg *config.Config; rebuild func() <-chan error }
  func NewProductsHandler(repo *models.Repository, cfg *config.Config) *ProductsHandler // rebuild = triggerSiteRebuild

  // shopSettings is the parsed "shop" setting; defaults when absent or invalid.
  type shopSettings struct { CatalogEnabled bool `json:"catalog_enabled"`; Currency string `json:"currency"`; DefaultVATRateBP int `json:"default_vat_rate_bp"` }
  func (h *ProductsHandler) loadShop(ctx context.Context) shopSettings // defaults {false, "MKD", 1800}

  func validateProduct(p models.Product) error // returns a user-facing message error or nil
  ```
  Routes (register in `main.go`):
  - Public: `GET /api/v1/config/shop` → `GetShopConfig` returns `{"catalog":bool,"commerce":false,"currency":"MKD","default_vat_rate_bp":1800}`; `GET /api/v1/config/product-layout?lang=` → `GetProductLayoutConfig` (copy of `GetArticleLayoutConfig` for key `product_sections`); `GET /api/v1/products?lang=&category=&page=&limit=` → `PublicListProducts` (`PaginatedPublicProducts`); `GET /api/v1/products/:slug?lang=` → `PublicGetProduct`; `GET /api/v1/product-categories?lang=` → `PublicListCategories`.
  - Admin (in the existing `admin` group): `GET/POST /products`, `GET/PUT/DELETE /products/:id`, `GET/POST /product-categories`, `PUT/DELETE /product-categories/:id`.
  - When the catalog is off: public list → `{"items":[],"total":0,...}`, product by slug → 404, categories → `[]`. Admin routes work regardless.

Validation rules (`validateProduct`, 422 with these exact messages):
- at least one translation: `"at least one translation is required"`
- each translation has slug and title: `translation "<lang>" requires slug and title`
- at least one variant: `"at least one variant is required"`
- SKU non-empty and unique within the request: `"every variant needs a unique SKU"`
- `price_minor >= 0`: `"prices cannot be negative"`
- sale price, when set, `0 <= sale < price`: `"sale price must be lower than the regular price"`
- `0 <= vat_rate_bp <= 10000`: `"invalid VAT rate"`
- each variant has exactly one value key per option, each key existing in that option: `"each variant must pick one value of every option"`
- no two variants with the same value-key combination: `"two variants have the same options"`
- published (`published_at != nil`) needs ≥ 1 enabled variant: `"a published product needs at least one enabled variant"`

Slug conflicts → 409 `slug "<slug>" already used in language "<lang>"` (products and categories alike); `ErrDuplicateSKU` → 409 `"SKU already used by another product"`; `ErrStaleWrite` → 409 with the standard message. Create/update/delete of a product rebuilds when it is or was published; any category change rebuilds; both use the 30 s wait pattern and return `rebuild_warning` like articles.

Add to the `ui_strings` seed (en): `products_title: "Products"`, `products_intro: "Browse our products."`, `products_all_filter: "All"`, `products_no_products: "No products yet. Check back soon."`, `product_price_from: "From"`, `product_back: "Back to Products"`.

- [ ] **Step 1: Write the failing tests** (`products_test.go`; build the handler with an in-memory DB like `newCustomCodeTestHandler`, and set `h.rebuild` to a func returning a closed-nil channel so no script runs)

```go
func TestCreateProduct_Validation(t *testing.T)
// table test over the rules above: each bad payload → 422 and the exact message.

func TestCreateProduct_PublishedNeedsEnabledVariant(t *testing.T)
// published_at set, single variant enabled=false → 422 "a published product needs at least one enabled variant";
// same payload with published_at null → 201.

func TestUpdateProduct_UnknownValueKey(t *testing.T)
// existing product with option "size" {s,m}; PUT removing value "m" while a variant still has ValueKeys ["m"]
// → 422 "each variant must pick one value of every option".

func TestUpdateProduct_Conflicts(t *testing.T)
// stale updated_at → 409 standard message; SKU used by another product → 409 "SKU already used by another product";
// slug used by another product in same lang → 409.

func TestPublicProducts_CatalogOff(t *testing.T)
// published product exists, no "shop" setting → GET /products?lang=en → total 0; GET /products/<slug> → 404;
// GET /config/shop → catalog false, commerce false, currency "MKD".
// After SetSetting("shop", `{"catalog_enabled":true}`) → list total 1, slug 200, config catalog true, currency "MKD".
```

- [ ] **Step 2: Run to verify they fail**

Run: `cd backend && go test ./internal/api/handlers -run 'Product' -v`
Expected: FAIL (undefined `NewProductsHandler`).

- [ ] **Step 3: Implement `products.go`, register routes in `main.go`, extend `settingsKeys` and the `ui_strings` seed**

- [ ] **Step 4: Run to verify they pass, plus the whole backend**

Run: `cd backend && go vet ./... && go build ./... && go test ./...`
Expected: all PASS.

- [ ] **Step 5: Local check (API on a real instance)**

`scripts/local-instance.sh reset && scripts/local-instance.sh start`, then with `api`:
1. `GET /config/shop` → `catalog:false`. `POST /admin/products` with a published product (en, option Size S/M, two variants) → `HTTP 201`, `rebuild_warning` absent. `GET /products?lang=en` → `total 0` (catalog off).
2. `PUT /admin/settings` `{"shop":{"catalog_enabled":true,"currency":"MKD","default_vat_rate_bp":1800}}` → 200. `GET /products?lang=en` → 1 item with `price_min_minor`/`price_max_minor` as sent; `GET /products/<slug>?lang=en` → 200.
3. `POST /admin/product-categories`, then `PUT /admin/products/<id>` with that `category_ids` and the returned `updated_at` → 200; `GET /products?lang=en&category=<slug>` → 1 item. Repeat the same PUT with the old `updated_at` → `HTTP 409`.
4. `POST` a second product reusing an SKU → `HTTP 409` "SKU already used by another product".
5. `.local/server.log` shows a `[site rebuild] OK` after the publish.
`scripts/local-instance.sh stop`.

- [ ] **Step 6: Commit**

```bash
git add backend
git commit -m "feat(backend): add product, category and shop config endpoints"
```

---

### Task 4: Site helpers for prices and media images

**Files:**
- Create: `site/lib/price.js`, `site/lib/price.test.js`, `site/lib/mediaImage.js`, `site/lib/mediaImage.test.js`
- Modify: `site/eleventy.config.js`

**Interfaces:**
- Produces:
  ```js
  // price.js
  export function formatPrice(minor, currency, lang) // string
  export function productPrice(product, currency, lang) // { current: string, regular: string|null, from: boolean }
  // mediaImage.js
  export function mediaImage(img, thumbWidth) // img = {src,thumb,og,width,height} (src = filename) → same shape as the coverImage filter result, or null
  ```
  Eleventy filters: `formatPrice(minor, currency, lang)`, `productPrice(product, currency, lang)`, `mediaImage(img)`. `coverImage(article)` becomes `mediaImage({src: article.cover_image_path, ...article.cover_image})` with unchanged output.

Rules:
- `formatPrice` uses `Intl.NumberFormat(lang, {style:"currency", currency})`, with 0 fraction digits when `minor % 100 === 0`, else 2. Minor units are 1/100 of the currency unit.
- `productPrice`: `from = price_min_minor !== price_max_minor`; `current = formatPrice(price_min_minor)`; `regular = formatPrice(regular_min_minor)` only when `!from && on_sale`, else `null`.

- [ ] **Step 1: Write the failing tests**

```js
test("formatPrice drops zero decimals", () => {
  assert.equal(formatPrice(120000, "MKD", "en"), new Intl.NumberFormat("en", {style:"currency",currency:"MKD",minimumFractionDigits:0,maximumFractionDigits:0}).format(1200));
});
test("formatPrice keeps cents", () => {
  assert.equal(formatPrice(1999, "EUR", "en"), "€19.99");
});
test("productPrice single sale variant shows regular", () => {
  assert.deepEqual(productPrice({price_min_minor:110000,price_max_minor:110000,regular_min_minor:130000,on_sale:true},"EUR","en"),
    {current:"€1,100", regular:"€1,300", from:false});
});
test("productPrice range has no regular", () => {
  assert.equal(productPrice({price_min_minor:1000,price_max_minor:2000,regular_min_minor:1000,on_sale:true},"EUR","en").regular, null);
});
test("mediaImage matches coverImage output for a cover with variants", () => { /* src, thumb, srcset, og, sizes for {src:"a.webp",thumb:"a-t.webp",og:"a-og.jpg",width:1600,height:900} */ });
test("mediaImage returns null for empty src", () => { assert.equal(mediaImage({src:""}), null); });
```

- [ ] **Step 2: Run to verify they fail**

Run: `cd site && npm test`
Expected: FAIL (modules not found).

- [ ] **Step 3: Implement both modules and register the filters; refactor `coverImage` onto `mediaImage`**

- [ ] **Step 4: Run to verify they pass**

Run: `cd site && npm test`
Expected: all PASS (existing tests included).

- [ ] **Step 5: Commit**

```bash
git add site/lib site/eleventy.config.js
git commit -m "feat(site): add price and media image helpers"
```

---

### Task 5: Site data, product pages, listing and category pages

**Files:**
- Create: `site/src/_data/shop.js`, `products.js`, `product_categories.js`, `product_layout.js`
- Create: `site/src/product.njk`, `site/src/products.njk`, `site/src/product-category.njk`
- Modify: `site/src/_data/i18n.js` (EN_DEFAULTS += the six strings from Task 3), `site/eleventy.config.js` (`buildLangIndex` keys `product:<id>` from `item.product.id` and `category:<id>` from `item.category.id`)

**Interfaces:**
- Consumes: Task 3 endpoints; Task 4 filters.
- Produces (Eleventy globals):
  - `shop` = `{catalog, commerce, currency, default_vat_rate_bp}` (fallback `{catalog:false, commerce:false, currency:"MKD", default_vat_rate_bp:1800}` on fetch error).
  - `products` = `{ byLang: {[lang]: PublicProduct[]}, pages: Array<{lang, product}> }` — empty when `!shop.catalog`; default-language fallback for missing translations exactly as `articles.js` does.
  - `product_categories` = `{ byLang: {[lang]: PublicProductCategory[]}, pages: Array<{lang, category, products: PublicProduct[]}> }` — `products` filtered from `products.byLang[lang]` by category id; categories missing in a language fall back to the default language entry.
  - `product_layout` = `{ byLang: {[lang]: HomeBlock[]} }` (same shape and filtering as `article_layout.js`).
  - In templates, `_productCtx` is the bound product (like `_articleCtx`).

Pages:
- `product.njk`: paginates `products.pages`, permalink `/{{ item.lang.code }}/products/{{ item.product.slug }}.html`; title/description/OG like `article.njk` with `og:type` `product`, `product:price:amount` (major units, `price_min_minor/100`) and `product:price:currency`; renders `product_layout.byLang[lang]` with `_productCtx = product` through the same dispatch chain as `article.njk` (plus the product types from Task 6). Fallback when the layout is empty: breadcrumb (Home › Products › title), `product-gallery`, title, price (via `productPrice`), excerpt, description, back link `product_back` — markup in the style of the article fallback.
- `products.njk`: per language, `/{lang}/products/index.html`; heading `products_title`, intro, category filter links (`products_all_filter` + each category → its page), grid of product cards (image, title, price with "From" prefix when `from`), empty state `products_no_products`.
- `product-category.njk`: paginates `product_categories.pages`, permalink `/{{ item.lang.code }}/products/category/{{ item.category.slug }}/index.html`, same grid as `products.njk` with the category name as heading.
- `products.njk` must emit nothing when `!shop.catalog`: set `permalink: false` via `eleventyComputed` when the catalog is off.

- [ ] **Step 1: Write the data files, i18n defaults and `langSwitchUrl` keys**

- [ ] **Step 2: Write the three page templates**

- [ ] **Step 3: Local check — catalog off**

`scripts/local-instance.sh reset && scripts/local-instance.sh start` (fresh DB, catalog off). Create a published product via `api`, then `scripts/local-instance.sh rebuild`.
Expected: rebuild succeeds; `test ! -e .local/site-dist/en/products` passes; `curl -s -o /dev/null -w '%{http_code}' http://localhost:18080/en/products/` → `404`.

- [ ] **Step 4: Local check — catalog on, fallback, language switch**

Add a second language through `PUT /admin/settings` (`languages`), enable the catalog, create one category (en only) and one published product with only an `en` translation, rebuild.
Expected, fetched from the instance with `curl`:
- `/en/products/<slug>.html` and `/<lang2>/products/<slug>.html` both `200` (fallback); title, formatted price and `product:price:amount` / `product:price:currency` meta present.
- `/en/products/` lists the product with its price; `/en/products/category/<cat-slug>/` lists it too.
- The language switcher link on the `en` product page points to the `<lang2>` product URL, not the home page.
Then turn the catalog off, rebuild: those URLs return `404` again.

- [ ] **Step 5: Commit**

```bash
git add site/src
git commit -m "feat(site): add product, listing and category pages"
```

---

### Task 6: Site product blocks

**Files:**
- Create: `site/src/_includes/partials/blocks/product-grid.njk`, `product-card.njk`, `product-image.njk`, `product-title.njk`, `product-price.njk`, `product-excerpt.njk`, `product-category.njk`, `product-sku.njk`, `product-gallery.njk`, `product-description.njk`
- Modify: `site/src/product.njk`, `index.njk`, `page.njk`, `article.njk`, `_includes/partials/blocks/container.njk`, `_includes/partials/blocks/slideshow.njk` (dispatch)

**Interfaces:**
- Consumes: `_productCtx`, `products.byLang`, `product_categories.byLang`, `shop.currency`, filters `productPrice`, `mediaImage`.
- Produces block configs (the admin defaults in Task 8 must match):
  - `product-grid`: `config.source` `"latest" | "featured" | "category"`, `category_slug`, `max_count` (6), `grid_cols` (3), `gap` (6), `padding_top`/`padding_bottom` (10), `show_view_all` (true → `/{lang}/products/`); children: one `product-card` template. Mirrors `article-grid.njk` (sets `_productCtx` per item).
  - `product-card`: container config + `config.productSlug` for standalone use; mirrors `article-card.njk`.
  - `product-title` (links to the product page, default tag `h3`, `h1` on the product page via config), `product-excerpt`, `product-category` (first category name, linked to its page), `product-sku` (SKU of the first variant; hidden when the product has options) — each delegates to `text.njk` like `article-title.njk`.
  - `product-price`: text-style config; outputs current price, struck-through regular price when present (`<s>` with `color:var(--color-muted)`), and the `product_price_from` prefix when `from`.
  - `product-image`: first product image, like `article-image.njk` (`config` same keys).
  - `product-gallery`: `config.height` (480), `config.thumbs` (true), `config.rounded` ("xl"); main images in a horizontal CSS scroll-snap strip with ids `pg-<blockid>-<n>`; thumbnails are `<a href="#pg-<blockid>-<n>">` links. No JavaScript.
  - `product-description`: renders `_productCtx.description | safe` in a `prose` container with the `article-body.njk` layout config keys.
  - Every product block: `elementId` and `customClass` on the same element as its article counterpart.

- [ ] **Step 1: Write the ten partials**

- [ ] **Step 2: Add `product-*` cases to every dispatcher listed above** (all ten types in `product.njk`; `product-grid` and `product-card` in `index.njk`, `page.njk`, `article.njk`, `container.njk`, `slideshow.njk`; the field types in `container.njk` and `slideshow.njk` too, since cards render their children through `container.njk`).

- [ ] **Step 3: Local check with a hand-made layout**

On the local instance (catalog on, a product with two images, a sale variant, and a second product with differing variant prices), `PUT /admin/settings` a `product_sections` value with a container holding `product-gallery`, `product-title`, `product-price`, `product-description`, and add to `home_sections` a `product-grid` (card children: `product-image`, `product-title`, `product-price`). Rebuild.
Expected, from the instance:
- product page: title, gallery with two `#pg-…` anchors that scroll to their image (check with a Playwright script: click the second thumbnail, the second image is in view), sale price with the regular price struck through, description HTML.
- the multi-price product shows the `From` prefix and no struck price.
- home page: grid cards with image, title, price, linking to the product pages.
- a screenshot of the product page and the home grid (Playwright, saved to the scratchpad) to look at layout and theme colours.
- every Tailwind class in the new partials is present in `site/src/site-assets/tailwind.css`; add safelist patterns only for new dynamic families.

- [ ] **Step 4: Run site tests**

Run: `cd site && npm test`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add site
git commit -m "feat(site): add product blocks"
```

---

### Task 7: Admin product management and catalog setting

**Files:**
- Modify: `admin/src/api/types.ts`, `admin/src/api/client.ts`, `admin/src/App.tsx`, `admin/src/layouts/AdminLayout.tsx`, `admin/src/pages/admin/SettingsPage.tsx`
- Create: `admin/src/utils/price.ts`, `admin/src/pages/admin/ProductsPage.tsx`, `admin/src/pages/admin/ProductEditPage.tsx`, `admin/src/components/admin/ProductVariantsEditor.tsx`

**Interfaces:**
- Consumes: Task 3 admin endpoints and JSON shapes.
- Produces:
  ```ts
  // types.ts — mirror the Go JSON exactly
  export interface ProductTranslation { lang_code: string; slug: string; title: string; excerpt: string; description: string; meta_title: string; meta_description: string }
  export interface ProductOptionValue { key: string; sort: number; labels: Record<string, string> }
  export interface ProductOption { key: string; sort: number; names: Record<string, string>; values: ProductOptionValue[] }
  export interface ProductVariant { id: number; sku: string; price_minor: number; sale_price_minor: number | null; vat_rate_bp: number; enabled: boolean; sort: number; value_keys: string[] }
  export interface Product { id: number; is_featured: boolean; published_at: string | null; created_at: string; updated_at: string; translations: ProductTranslation[]; images: string[]; category_ids: number[]; options: ProductOption[]; variants: ProductVariant[] }
  export interface PaginatedProducts { items: Product[]; total: number; page: number; limit: number }
  export interface ProductCategory { id: number; sort: number; translations: { lang_code: string; slug: string; name: string }[] }
  export interface ShopSettings { catalog_enabled: boolean; currency: string; default_vat_rate_bp: number }
  // AllSettings += shop: ShopSettings | null; product_sections: HomeBlock[] | null

  // client.ts (adminApi)
  listProducts(page?: number, limit?: number): Promise<PaginatedProducts>
  getProduct(id: number): Promise<Product>
  createProduct(data: Omit<Product, "id" | "created_at" | "updated_at">): Promise<Product>
  updateProduct(id: number, data: Partial<Product>): Promise<Product>
  deleteProduct(id: number): Promise<void>
  listProductCategories(): Promise<ProductCategory[]>
  createProductCategory(data: Omit<ProductCategory, "id">): Promise<ProductCategory>
  updateProductCategory(id: number, data: ProductCategory): Promise<ProductCategory>
  deleteProductCategory(id: number): Promise<void>

  // utils/price.ts — same rules as site/lib/price.js
  export function formatPrice(minor: number, currency: string, lang: string): string
  export function parsePriceInput(text: string): number | null // "1.200" / "1200,50" / "1200.50" → minor units; null if invalid
  ```
  Query keys: `["admin","products",page]`, `["admin","product",id]`, `["admin","product-categories"]`.

UI:
- Settings → General tab gets a **Shop** section: "Enable product catalog" checkbox, currency (3-letter code input, default `MKD`), default VAT select (18 %, 10 %, 5 %, 0 %). Saved under the `shop` key with the existing settings save (which already triggers a rebuild).
- `AdminLayout` nav: a "Shop" section with **Products** (`/admin/products`) and **Product Layout** (`/admin/product-builder`, route added in Task 8), shown only when `settings.shop?.catalog_enabled`. Reads `["admin","settings"]`.
- `ProductsPage`: table like `ArticlesPage` (title, price via `formatPrice` of the min enabled price, status Published/Draft, updated) + "New product"; a **Categories** panel on the same page: list, inline add/rename per language, delete with confirm.
- `ProductEditPage` (`/admin/products/:id`, `new` for create), modelled on `ArticleEditPage`: language tabs (title with auto-slug, slug, excerpt, description via `RichTextEditor`, SEO fields); images (multiple, `MediaPickerModal`, reorder with up/down, remove); categories (checkboxes); featured; Publish/Unpublish (sets `published_at` to now / null — no scheduling); `ProductVariantsEditor`; shows server 409/422 messages; sends `updated_at` back for concurrency.
- `ProductVariantsEditor`: options list (name per active language, values with labels per active language; keys generated with `crypto.randomUUID()`), and a variant table generated as the cartesian product of option values (keeping existing rows whose `value_keys` still match, preserving their `id`); columns: combination label, SKU, price, sale price (inputs parsed with `parsePriceInput`), VAT select, enabled. A product with no options has exactly one variant row. New rows get `vat_rate_bp = shop.default_vat_rate_bp`.
- Translations tab (`SettingsPage` around the `articles_title` entry): add the six product strings.

- [ ] **Step 1: Types, client, `utils/price.ts`**
- [ ] **Step 2: Settings Shop section and conditional nav**
- [ ] **Step 3: `ProductsPage` with categories panel, routes in `App.tsx`**
- [ ] **Step 4: `ProductEditPage` and `ProductVariantsEditor`**
- [ ] **Step 5: Type-check**

Run: `cd admin && npm run build`
Expected: succeeds with no TypeScript errors.

- [ ] **Step 6: Local check — admin flows in a real browser**

`cd admin && npm run build`, `scripts/local-instance.sh reset && scripts/local-instance.sh start`. A Playwright script (scratchpad) logs in at `http://localhost:18080/admin/login` as `admin` / `local-admin` and:
1. Settings → General → Shop: enable the catalog, save → the "Shop" nav section with Products and Product Layout appears.
2. Products → Categories: add "Shirts" (en) with a translation in a second language.
3. New product: title (slug auto-fills), two images from the media picker (upload two small images first through Media), category Shirts, option Size with values S and M → exactly two variant rows; prices `1.200` and `1.300`, sale `1.100` on M; Publish → saved without error; reload the page → all values round-trip (prices, sale, VAT, value labels, image order).
4. Edit: add value L → a third row appears and the S/M rows keep their prices; save → `GET /admin/products/<id>` (via `api`) shows the S and M variant IDs unchanged.
5. Open the same product in two tabs, save in one, then save in the other → the 409 message is shown.
6. `curl` `/en/products/<slug>.html` after the rebuild → `200` with "From" and the min price.
7. Disable the catalog → Shop nav hidden; after rebuild the product URL is `404`.
Screenshots of the product editor and products list go to the scratchpad for a visual check. Report each numbered result.

- [ ] **Step 7: Commit**

```bash
git add admin
git commit -m "feat(admin): add products, categories and catalog setting"
```

---

### Task 8: Admin product blocks and Product Layout builder

**Files:**
- Modify: `admin/src/api/types.ts` (`BlockType` += the ten product types), `admin/src/components/admin/blockShared.tsx`, `wysiwyg/LeftSidebar.tsx`, `wysiwyg/InspectorPanel.tsx`, `wysiwyg/iframeRenderer.ts`, `wysiwyg/Canvas.tsx`, `wysiwyg/WysiwygShell.tsx`, `admin/src/App.tsx`
- Create: `wysiwyg/ProductFieldInspector.tsx`, `wysiwyg/ProductGridInspector.tsx`, `admin/src/pages/admin/ProductBuilderPage.tsx`

**Interfaces:**
- Consumes: Task 6 config keys and defaults; Task 7 client and types; `formatPrice`.
- Produces:
  ```ts
  // iframeRenderer.ts
  export interface ProductCtx {
    slug: string; title: string; excerpt: string; description: string; sku: string; category: string;
    images: string[];      // absolute URLs
    price: string; regular: string | null; from: boolean; fromLabel: string;
  }
  // mode union everywhere: "home" | "page" | "article" | "product"
  // buildSrcdoc / renderBlocksHtml / Canvas / WysiwygShell gain an optional productCtx?: ProductCtx
  ```
  - `BLOCK_LABELS`: "Product Grid", "Product Card", "Product Image", "Product Title", "Product Price", "Product Excerpt", "Product Category", "Product SKU", "Product Gallery", "Product Description".
  - Defaults in `blockShared.tsx` equal Task 6 defaults; a new `product-grid` is created with one `product-card` child holding `product-image`, `product-title`, `product-price` (as `article-grid` creates its card).
  - LeftSidebar: group **Product** (field blocks + gallery + description) with `productOnly: true` (shown in mode `"product"` only); group **Products** (`product-grid`, `product-card`) shown in every mode when the catalog is enabled (pass `catalogEnabled` from the builder pages' settings query).
  - Inspectors: `ProductFieldInspector` reuses `TextInspector` read-only like `ArticleFieldInspector` (image types reuse its image settings; gallery gets height/thumbs/rounded); `ProductGridInspector` like `ArticlesInspector` with source select (Latest / Featured / Category + category select from `listProductCategories`), count, columns, gap, padding, view-all.
  - `iframeRenderer`: renderers for all ten types matching the `.njk` output, `INNER_CLASS_TYPES` += the text-like product types and `product-image`; grids and standalone cards use `MOCK_PRODUCTS` (3 items, prices formatted with `formatPrice` in the shop currency); product-layout mode uses `productCtx`.
  - `ProductBuilderPage` (`/admin/product-builder`), copied from `ArticleBuilderPage`: setting `product_sections`, sample-product selector from `listProducts(1, 100)`, `mode="product"`, builds `ProductCtx` from the selected product and active language (price via the same rules as `productPrice`), saves then `triggerRebuild()`.

- [ ] **Step 1: Types, labels, defaults, sidebar groups and icons**
- [ ] **Step 2: `ProductFieldInspector`, `ProductGridInspector`, wire into `InspectorPanel`**
- [ ] **Step 3: `iframeRenderer` renderers, `ProductCtx`, `MOCK_PRODUCTS`, mode `"product"` through `Canvas` and `WysiwygShell`**
- [ ] **Step 4: `ProductBuilderPage` and route**
- [ ] **Step 5: Type-check**

Run: `cd admin && npm run build`
Expected: succeeds.

- [ ] **Step 6: Local check — canvas/site parity in a real browser**

`cd admin && npm run build`, start the local instance with the catalog on and the two products from Task 6's check. A Playwright script (scratchpad):
1. Opens Product Layout, drags in container(row) → [product-gallery] + container(column) → [product-title (h1), product-price, product-excerpt], then product-description; picks the sale product as the sample; saves.
2. Screenshots the canvas iframe, then (after the rebuild) the real `/en/products/<slug>.html` at the same viewport width; both go to the scratchpad and are compared by eye: same structure, spacing, strike-through sale price. Switching the sample to the multi-price product shows "From" in both.
3. Adds a product-grid to the Home layout, saves, and compares canvas vs `/en/` the same way.
4. Records the iframe's network requests while editing: none go to `/api/` or `/shop/`.
5. Confirms the Product palette group is absent in the Home builder and the Products group (grid/card) is present.
Report each numbered result with the screenshot paths.

- [ ] **Step 7: Commit**

```bash
git add admin
git commit -m "feat(admin): add product blocks and product layout builder"
```

---

### Task 9: Docs and full verification

**Files:**
- Modify: `CLAUDE.md` (Block system: product block family and `_productCtx`; Config: `shop` setting and catalog switch; data files list), `README.md` (feature list: product catalog).

- [ ] **Step 1: Update `CLAUDE.md` and `README.md`**
- [ ] **Step 2: Run everything CI runs**

Run:
```bash
cd backend && go vet ./... && go build ./... && go test ./... && cd ../admin && npm run build && cd ../site && npm test
```
Then `scripts/local-instance.sh reset && scripts/local-instance.sh start` and rerun the local checks of Tasks 5, 7 and 8 end to end on the fresh instance (one combined Playwright script is fine). Finally confirm a blog-only instance is unaffected: on a fresh instance with the catalog off, the home page, an article page and the admin Articles page look and behave as on `main` (screenshots of both), and no `products` directory exists in `.local/site-dist`.
Expected: all green, every local check passes. `scripts/local-instance.sh stop`.

- [ ] **Step 3: Commit**

```bash
git add CLAUDE.md README.md
git commit -m "docs: document the product catalog"
```
