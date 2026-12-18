// Mirrors site/lib/productLinks.js for the canvas (iframeRenderer.ts): the
// button's "Link to this product" href and the product-duration text.

/** The product page of a product in a language, as product-title links it. */
export function productUrl(
  product: { slug: string } | null | undefined,
  lang: string,
): string {
  if (!product || !product.slug) return "";
  return `/${lang}/products/${product.slug}.html`;
}

/**
 * A button's href: the product's page when "Link to this product" is on and
 * there is a product context, else its own URL ("#" when empty). Not escaped.
 */
export function buttonHref(
  config: Record<string, unknown> | null | undefined,
  product: { slug: string } | null | undefined,
  lang: string,
): string {
  const c = config ?? {};
  if (c.linkToProduct) {
    const url = productUrl(product, lang);
    if (url) return url;
  }
  return c.href ? String(c.href) : "#";
}

/**
 * The booking_duration ui string ("{minutes} min") for a session length; ""
 * without one. Not escaped.
 */
export function durationText(
  minutes: number | null | undefined,
  template?: string,
): string {
  if (minutes === null || minutes === undefined || !(minutes > 0)) return "";
  return (template || "{minutes} min").split("{minutes}").join(String(minutes));
}
