// The product search index of one language, written to /{lang}/search.json
// (search-json.11ty.js) and read by site-assets/search.js.
import { mediaImage } from "./mediaImage.js";
import { productPrice } from "./price.js";
import { skeleton } from "../src/site-assets/search-core.js";

const EXCERPT_MAX = 160;

function shorten(text, max) {
  const s = String(text ?? "").replace(/\s+/g, " ").trim();
  if (s.length <= max) return s;
  const cut = s.slice(0, max);
  const space = cut.lastIndexOf(" ");
  return (space > max * 0.6 ? cut.slice(0, space) : cut) + "…";
}

/**
 * {cats: [{id, name}], items: [entry]} where an entry is
 *   id, n (title), u (url), i (thumbnail url or ""), e (short excerpt),
 *   p (price), r (regular price when on sale, else ""), f (a "from" price),
 *   s (on sale), c (category ids) and k (the skeleton searched in: title,
 *   categories and SKUs).
 * Prices are formatted here, with the build's locale data, like the pages.
 */
export function searchIndex(products, lang, currency) {
  const cats = new Map();
  const items = (products || []).map((p) => {
    const price = productPrice(p, currency, lang);
    const img = p.images && p.images.length ? mediaImage(p.images[0]) : null;
    const categories = p.categories || [];
    for (const c of categories) cats.set(c.id, c.name);
    const skus = (p.variants || []).map((v) => v.sku).filter(Boolean);
    return {
      id: p.id,
      n: p.title,
      u: `/${lang}/products/${p.slug}.html`,
      i: img ? img.thumb : "",
      e: shorten(p.excerpt, EXCERPT_MAX),
      p: price.current,
      r: price.regular || "",
      f: price.from,
      s: Boolean(p.on_sale),
      c: categories.map((c) => c.id),
      k: skeleton([p.title, ...categories.map((c) => c.name), ...skus].join(" ")),
    };
  });
  return {
    cats: [...cats].map(([id, name]) => ({ id, name })),
    items,
  };
}

/** The search.js subset of one language's ui strings (the search_ keys). */
export function searchStrings(strings) {
  const out = {};
  for (const [k, v] of Object.entries(strings ?? {})) {
    if (k.startsWith("search_")) out[k] = v;
  }
  return out;
}
