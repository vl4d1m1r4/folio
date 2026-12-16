/**
 * Build-time helpers for the shop UI (buy block data, the #folio-shop config).
 */

/** ui_strings keys shop.js needs in the browser. */
const SHOP_STRING_PREFIXES = ["cart_", "checkout_", "order_", "shop_error_", "booking_"];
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

/**
 * Country names in lang by ISO code, from this (build) process's Intl, for
 * the checkout's country list: browsers may lack a locale's names (Chrome
 * has none for "mk").
 */
export function regionNames(lang) {
  let names;
  try {
    names = new Intl.DisplayNames([lang], { type: "region", fallback: "none" });
  } catch {
    return {};
  }
  const out = {};
  for (let a = 65; a <= 90; a++) {
    for (let b = 65; b <= 90; b++) {
      const code = String.fromCharCode(a, b);
      let name;
      try {
        name = names.of(code);
      } catch {
        continue;
      }
      if (name && name !== code && code !== "ZZ") out[code] = name; // ZZ: "Unknown region"
    }
  }
  return out;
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
