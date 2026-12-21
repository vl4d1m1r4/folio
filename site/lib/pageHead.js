/**
 * The <head> text of a page, for its *.11tydata.js: base.njk prints
 * pageTitle and pageDescription (escaping them) in place of the site's.
 * Missing values print as empty text, as they did in the templates.
 */

/** Joins the parts as text; null and undefined count as "". */
export function headText(...parts) {
  return parts.map((p) => (p == null ? "" : String(p))).join("");
}

/** The page's language code: from `item.lang` on item pages, else from the `lang` alias. */
export function pageLangCode(data) {
  return (data.item?.lang ?? data.lang)?.code;
}

/** The ui strings of the page's language ({} when missing). */
export function pageStrings(data) {
  return data.i18n?.[pageLangCode(data)] ?? {};
}

/** "<what> · <site name>", the title of most pages. */
export function titleWithSite(data, what) {
  return headText(what, " · ", data.site?.name);
}
