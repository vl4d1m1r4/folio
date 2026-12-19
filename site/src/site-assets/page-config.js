/**
 * page-config.js — read the JSON config the build puts in the page, safely
 * (no DOM beyond the lookup). Used by shop.js and search.js, tested by
 * site/lib/pageConfig.test.js.
 *
 * Page content (blocks, rich text, article bodies) can carry any id, so
 * getElementById("folio-shop") could return an element an editor or agent
 * wrote above the real config ("DOM clobbering"), and its text would become
 * the config. Only a <script type="application/json"> with the id is read:
 * content can never contain a <script>. URLs from a config are used only
 * when they are paths on this site, so even a forged config can't send a
 * click to javascript: or another origin.
 */

/** The parsed JSON of <script type="application/json" id="<id>">, or null. */
export function readConfigScript(doc, id) {
  const el = doc.querySelector(`script[type="application/json"]#${id}`);
  if (!el) return null;
  try {
    return JSON.parse(el.textContent || "null");
  } catch {
    return null;
  }
}

/**
 * u when it is a path on this site ("/x", not "//host" or "/\host"), else
 * null. Control characters are refused too: browsers drop tabs and newlines
 * from URLs, which would turn "/\t/evil" into "//evil".
 */
export function localPath(u) {
  if (typeof u !== "string" || !u.startsWith("/")) return null;
  if (u[1] === "/" || /[\\\u0000-\u001f\u007f]/.test(u)) return null;
  return u;
}
