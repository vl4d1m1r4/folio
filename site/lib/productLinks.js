// Product links and the session length, for the button block ("Link to this
// product") and the product-duration block. Mirrored in
// admin/src/utils/productLinks.ts for the canvas.

/** The product page of a product in a language, as product-title links it. */
export function productUrl(product, lang) {
  if (!product || !product.slug) return "";
  return `/${lang}/products/${product.slug}.html`;
}

/**
 * A button's href: the product's page when "Link to this product" is on and
 * there is a product context, else its own URL ("#" when empty). Not escaped.
 */
export function buttonHref(config, product, lang) {
  const c = config || {};
  if (c.linkToProduct) {
    const url = productUrl(product, lang);
    if (url) return url;
  }
  return c.href ? String(c.href) : "#";
}

/**
 * The booking_duration ui string ("{minutes} min") for a session length; ""
 * without one. Minutes may be a token (the search card template's
 * __fduration__). Not escaped.
 */
export function durationText(minutes, template) {
  if (minutes === null || minutes === undefined || minutes === "") return "";
  if (typeof minutes === "number" && !(minutes > 0)) return "";
  const t = template || "{minutes} min";
  return t.split("{minutes}").join(String(minutes));
}
