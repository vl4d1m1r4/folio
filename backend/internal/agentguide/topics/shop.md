# Shop: the product catalog

Folio can show a product catalog and, with the shop service, sell from it.
The catalog tools need the `catalog` scope; the `shop` setting needs
`settings`. Orders, payments, stock and customers are the owner's: no tool
reads or changes them.

## Switching it on

The `shop` setting turns the parts on:

```json
{"key": "shop", "patch": {"catalog_enabled": true, "currency": "EUR", "default_vat_rate_bp": 1800}}
```

Send it with `update_settings()`. Then:

- `catalog_enabled` shows the products on the site. While it is off, the site
  has no product pages at all.
- `selling_enabled` ("Sell online") adds the cart, checkout and buy buttons.
  It works only when the shop service runs (`get_site_overview()` reports
  `commerce_enabled`) and the owner has turned on a payment method; see
  `get_guide("secrets")`.
- `currency` is an ISO code in capitals, and it is required: on a new site
  `shop` is empty, so the first patch must include it. Changing it later
  re-sends the whole catalog to the shop service with the same amounts
  (100.00 EUR becomes 100.00 MKD).
- `currency`, `default_vat_rate_bp`, `catalog_enabled` and `selling_enabled`
  change what customers pay or whether they can buy, so changing them needs
  the `catalog` scope as well as `settings`.
- `owner_email` receives new-order emails (else `site.contactEmail`). Only the
  owner can set it, in the admin (`get_guide("secrets")`).

## The model

- **Product**: `translations` (one per language: `slug`, `title`, `excerpt`
  as plain text, `description` as HTML, `meta_title`, `meta_description`),
  `images` (upload URLs from `upload_media()`, the first is the main
  picture), `category_ids`, `is_featured`, `published_at` (`"now"` publishes;
  without it the product is a draft), `options` and `variants`.
- **A product appears only in the languages it has a translation in.** Give
  every product a translation for every site language.
- **Variants** are what is bought. A simple product has one variant and no
  options. Each variant has a unique `sku`, `price_minor` (an integer in
  minor units: `1999` is 19.99), an optional lower `sale_price_minor`,
  `vat_rate_bp` (basis points: `1800` is 18 %) and `enabled`. **Set
  `vat_rate_bp` on every variant**: the admin's form fills in the shop's
  default rate, the tools don't, and a variant without it has 0 % VAT.
- **Options** (size, colour) have a `key`, per-language `names` and
  `values`, each with a `key` (unique across the product) and per-language
  `labels`. Add one variant per combination; each variant names one value of
  every option in `value_keys`.
- **Categories**: `create_category()` with a `slug` and `name` per language;
  `reorder_categories()` sets their order. A product joins categories through
  its `category_ids`.

```json
{"product": {
  "translations": [
    {"lang_code": "mk", "slug": "keramicka-solja", "title": "Керамичка шолја", "excerpt": "Рачно изработена, 350 ml.", "description": "<p>Секоја шолја е уникатна.</p>"},
    {"lang_code": "en", "slug": "ceramic-mug", "title": "Ceramic mug", "excerpt": "Handmade, 350 ml.", "description": "<p>Every mug is one of a kind.</p>"}
  ],
  "images": ["/uploads/3f2b8c1e-0a5d-4f7e-9a41-2c6d8e7b9f10.webp"],
  "category_ids": [2],
  "options": [
    {"key": "glaze", "names": {"mk": "Глазура", "en": "Glaze"}, "values": [
      {"key": "glaze-white", "labels": {"mk": "Бела", "en": "White"}},
      {"key": "glaze-blue", "labels": {"mk": "Сина", "en": "Blue"}}
    ]}
  ],
  "variants": [
    {"sku": "MUG-WHITE", "price_minor": 1800, "vat_rate_bp": 1800, "enabled": true, "value_keys": ["glaze-white"]},
    {"sku": "MUG-BLUE", "price_minor": 2000, "sale_price_minor": 1600, "vat_rate_bp": 1800, "enabled": true, "value_keys": ["glaze-blue"]}
  ],
  "published_at": "now"
}}
```

Send it with `create_product()`. To change a product, call `get_product()`,
edit the result and send all of it to `update_product()`, with its `version`
as `base_version`: fields you leave out are cleared, a variant keeps its `id`
to be updated, and stored variants you leave out are deleted. If the product
changed since your read (say the owner edited a price), the write is refused;
call `get_product()` again and redo your change on that. `delete_product()` and `delete_category()` remove
them (a category's products stay).

The `description` is edited in the admin with the same rich-text editor as
Rich text blocks, so keep it to paragraphs, headings, lists, links, images
and simple formatting (`get_guide("raw-html")`).

## On the site

| Address | What |
|---|---|
| `/<lang>/products/` | All products, newest first |
| `/<lang>/products/category/<category-slug>/` | One category |
| `/<lang>/products/<slug>.html` | A product page |
| `/<lang>/search/` | Product search results (`?sale=1` lists products on sale) |

Link the lists from the navigation with builtin links (`"url": "/products/"`,
`"/search/?sale=1"`). To show one product elsewhere, use a Product card block
with its `productId`; a Button with `linkToProduct: true` inside a card links
to that card's product.

- **Product page layout**: one tree for every product, `product_sections`.
  Build it from the product blocks (Product image, title, price,
  description, gallery, Buy box, …), which show the current product, plus
  Containers, Text and Buttons. While it is empty, Folio uses its built-in
  product page.
- **Product card**: `product_card` is the card design of the product list,
  the category pages and the search results. While it is empty, Folio uses
  its built-in card. A Product grid block carries its own card design as its
  child, so save that card as a pattern (`get_guide("patterns")`) to reuse it.
- **Product grid** blocks list products anywhere (latest, featured or one
  category, with your own card inside); a **Product card** block outside a
  grid shows one chosen product. The **Search** block searches products.
- The Buy box, the Cart icon, and the cart and checkout pages appear only
  while the shop is selling. Without selling, products are a catalog with
  prices.
- Interface texts of the shop ("Add to cart", "From", …) are `ui_strings`
  (`get_guide("translations")`).

Bookable services are products too: see `get_guide("booking")`.
