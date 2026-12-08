// Slugs that would make two templates write the same output file, which fails
// the whole Eleventy build. The backend rejects them on save
// (backend/internal/api/handlers/reserved_slugs.go); the data files also drop
// them so content saved before that check cannot break the site.

// Built-in pages at /<lang>/<slug>/index.html.
export const BUILT_IN_PAGE_SLUGS = ["articles", "contact", "unsubscribe", "products", "search"];

const normalize = (slug) =>
  String(slug ?? "").trim().replace(/^\/+|\/+$/g, "").toLowerCase();

/** A custom page may not use the home page's or a built-in page's address. */
export function isReservedPageSlug(slug) {
  const s = normalize(slug);
  return s === "" || s === "index" || BUILT_IN_PAGE_SLUGS.includes(s);
}

/** An article or product slug of "index" would overwrite its listing page. */
export function isReservedItemSlug(slug) {
  return normalize(slug) === "index";
}

/** Items whose slug is reserved are dropped; onDrop is called for each. */
export function dropReserved(items, isReserved, onDrop = () => {}) {
  return items.filter((item) => {
    if (!isReserved(item.slug)) return true;
    onDrop(item);
    return false;
  });
}
