// The product search index of one language, written to /{lang}/search.json
// (search-json.11ty.js) and read by site-assets/search.js.
import { mediaImage } from "./mediaImage.js";
import { productPrice } from "./price.js";
import { skeleton } from "../src/site-assets/search-core.js";

/**
 * {cats: [{id, name, slug}], items: [entry]} where an entry is
 *   id, n (title), g (slug), u (url), i (thumbnail url or ""),
 *   im ([image, thumbnail, width, height] upload names, or absent),
 *   e (excerpt), p (price), r (regular price when on sale, else ""),
 *   f (a "from" price), s (on sale), c (category ids), sk (the SKU the card
 *   shows: the first variant's, only for a product without options), d (the
 *   session length in minutes of a bookable product, else absent) and
 *   k (the skeleton searched in: title, categories and SKUs).
 * Prices are formatted here, with the build's locale data, like the pages.
 */
export function searchIndex(products, lang, currency) {
  const cats = new Map();
  const items = (products || []).map((p) => {
    const price = productPrice(p, currency, lang);
    const first = p.images && p.images.length ? p.images[0] : null;
    const img = first ? mediaImage(first) : null;
    const categories = p.categories || [];
    for (const c of categories) if (!cats.has(c.id)) cats.set(c.id, { id: c.id, name: c.name, slug: c.slug });
    const variants = p.variants || [];
    const skus = variants.map((v) => v.sku).filter(Boolean);
    const entry = {
      id: p.id,
      n: p.title,
      g: p.slug,
      u: `/${lang}/products/${p.slug}.html`,
      i: img ? img.thumb : "",
      e: p.excerpt || "",
      p: price.current,
      r: price.regular || "",
      f: price.from,
      s: Boolean(p.on_sale),
      c: categories.map((c) => c.id),
      k: skeleton([p.title, ...categories.map((c) => c.name), ...skus].join(" ")),
    };
    if (img) entry.im = [first.src, first.thumb || "", Number(first.width) || 0, Number(first.height) || 0];
    if (!(p.options && p.options.length) && variants[0]?.sku) entry.sk = variants[0].sku;
    if (p.booking && p.booking.duration_min > 0) entry.d = p.booking.duration_min;
    return entry;
  });
  return { cats: [...cats.values()], items };
}

/**
 * The product the search page renders its card template with: every field
 * the card can show is a token (__f<name>__) that search.js replaces with
 * a result's value (escaped). productPrice() returns price tokens for it,
 * and the gallery, description and buy blocks render nothing for it.
 */
export const SEARCH_CARD_PRODUCT = Object.freeze({
  __tpl: true,
  id: 0,
  slug: "__fslug__",
  title: "__ftitle__",
  excerpt: "__fexcerpt__",
  images: [{ src: "__fimg__", thumb: "__fthumb__", width: 1200, height: 1200 }],
  categories: [{ id: -1, slug: "__fcatslug__", name: "__fcat__" }],
  options: [],
  variants: [{ sku: "__fsku__" }],
  // product-duration only: the booking block renders nothing for __tpl.
  booking: { duration_min: "__fduration__" },
  price_min_minor: 0,
  price_max_minor: 0,
  regular_min_minor: 0,
  on_sale: true,
});

/** The search.js subset of one language's ui strings (the search_ keys). */
export function searchStrings(strings) {
  const out = {};
  for (const [k, v] of Object.entries(strings ?? {})) {
    if (k.startsWith("search_")) out[k] = v;
  }
  return out;
}
