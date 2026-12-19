/** The admin's name for a site, from the public site config. */

const FALLBACK = "Folio Admin";

/** The heading the admin shows: the site name, or "Folio Admin" without one. */
export function adminBrand(siteName: unknown): string {
  const name = typeof siteName === "string" ? siteName.trim() : "";
  return name || FALLBACK;
}

/** The browser tab title: "<site name> · Admin", or "Folio Admin". */
export function adminTitle(siteName: unknown): string {
  const name = typeof siteName === "string" ? siteName.trim() : "";
  return name ? `${name} · Admin` : FALLBACK;
}

/**
 * The favicon URL to use, or null for none: only same-site paths and
 * http(s) URLs, so a stored value can't become a javascript: or data: link.
 */
export function adminFavicon(favicon: unknown): string | null {
  const v = typeof favicon === "string" ? favicon.trim() : "";
  if (!v) return null;
  if (v.startsWith("/") && !v.startsWith("//")) return v;
  return /^https?:\/\//i.test(v) ? v : null;
}
