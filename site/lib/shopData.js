/**
 * Build-time helpers for the shop UI (buy block data, the #folio-shop config).
 */

/** ui_strings keys shop.js needs in the browser. */
const SHOP_STRING_PREFIXES = ["cart_", "checkout_", "order_", "shop_error_"];
const SHOP_STRING_KEYS = new Set(["product_sold_out", "product_choose_options"]);

/** The shop.js subset of one language's ui strings. */
export function shopStrings(strings) {
  const out = {};
  for (const [k, v] of Object.entries(strings ?? {})) {
    if (SHOP_STRING_KEYS.has(k) || SHOP_STRING_PREFIXES.some((p) => k.startsWith(p))) {
      out[k] = v;
    }
  }
  return out;
}

/**
 * JSON for a <script type="application/json"> body: `<`, `>`, `&` and the
 * JS line separators are \u-escaped, so the text can never close the tag.
 */
export function jsonScript(value) {
  return JSON.stringify(value ?? null)
    .replace(/</g, "\\u003c")
    .replace(/>/g, "\\u003e")
    .replace(/&/g, "\\u0026")
    .replace(/\u2028/g, "\\u2028")
    .replace(/\u2029/g, "\\u2029");
}

/** The buy block's data for a public product: options and enabled variants. */
export function productBuyData(product) {
  return {
    options: (product?.options ?? []).map((o) => ({
      key: o.key,
      name: o.name,
      values: (o.values ?? []).map((v) => ({ key: v.key, label: v.label })),
    })),
    variants: (product?.variants ?? []).map((v) => ({
      id: v.id,
      value_keys: v.value_keys ?? [],
      price_minor: v.price_minor,
      sale_price_minor: v.sale_price_minor ?? null,
    })),
  };
}
