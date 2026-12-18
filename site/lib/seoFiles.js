/**
 * Build-time SEO files: robots.txt and sitemap.xml (robots.11ty.js,
 * sitemap.11ty.js). pageKey is shared with the langSwitchUrl filter in
 * eleventy.config.js, so the sitemap's hreflang alternates and the language
 * switcher pair pages the same way.
 */

/**
 * The language-independent key of an item page (an article, custom page,
 * product or category rendered per language), or null for other pages.
 *
 * @param {{data?: object}} page an Eleventy collection entry
 * @returns {{key: string, lang: string} | null} e.g. {key: "article:3", lang: "mk"}
 */
export function pageKey(page) {
  const item = page?.data?.item;
  const lang = item?.lang?.code;
  const key = item?.article?.id != null ? `article:${item.article.id}`
    : item?.page?.id != null ? `page:${item.page.id}`
    : item?.product?.id != null ? `product:${item.product.id}`
    : item?.category?.id != null ? `category:${item.category.id}`
    : null;
  return key && lang ? { key, lang } : null;
}

/** "https://x.com/" → "https://x.com" */
function siteBase(siteUrl) {
  return String(siteUrl ?? "").trim().replace(/\/+$/, "");
}

/**
 * The robots.txt text: content as stored, with a trailing newline, plus a
 * Sitemap line when the site URL is known and content has none yet.
 *
 * @param {string} content
 * @param {string} siteUrl
 * @returns {string}
 */
export function robotsTxt(content, siteUrl) {
  let text = String(content ?? "");
  const eol = text.includes("\r\n") ? "\r\n" : "\n";
  if (text && !text.endsWith("\n")) text += eol;
  const base = siteBase(siteUrl);
  if (base && !/^[ \t]*sitemap[ \t]*:/im.test(text)) {
    text += `${text ? eol : ""}Sitemap: ${base}/sitemap.xml${eol}`;
  }
  return text;
}

function escapeXml(s) {
  return String(s)
    .replace(/&/g, "&amp;")
    .replace(/</g, "&lt;")
    .replace(/>/g, "&gt;")
    .replace(/"/g, "&quot;")
    .replace(/'/g, "&apos;");
}

/** Percent-encode a site path (non-ASCII slugs) without double-encoding. */
function encodePath(path) {
  try {
    return encodeURI(decodeURI(path));
  } catch {
    return encodeURI(path);
  }
}

/** "2026-12-01T10:20:30Z" → "2026-12-01"; null for missing or zero dates. */
function lastmodDate(value) {
  const m = /^(\d{4})-\d{2}-\d{2}/.exec(String(value ?? ""));
  return m && Number(m[1]) > 1 ? m[0] : null;
}

/**
 * The sitemap.xml document.
 *
 * @param {Array<{url: string, lastmod?: string, alternates?: Array<{lang: string, url: string}>}>} entries
 *   site-relative URLs; alternates include the entry itself (and x-default)
 * @param {string} siteUrl absolute site URL, with or without a trailing slash
 * @returns {string}
 */
export function sitemapXml(entries, siteUrl) {
  const base = siteBase(siteUrl);
  const abs = (url) => escapeXml(base + encodePath(url));
  const lines = [
    '<?xml version="1.0" encoding="UTF-8"?>',
    '<urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9" xmlns:xhtml="http://www.w3.org/1999/xhtml">',
  ];
  for (const e of entries) {
    lines.push("  <url>", `    <loc>${abs(e.url)}</loc>`);
    const date = lastmodDate(e.lastmod);
    if (date) lines.push(`    <lastmod>${date}</lastmod>`);
    for (const a of e.alternates ?? []) {
      lines.push(
        `    <xhtml:link rel="alternate" hreflang="${escapeXml(a.lang)}" href="${abs(a.url)}"/>`,
      );
    }
    lines.push("  </url>");
  }
  lines.push("</urlset>", "");
  return lines.join("\n");
}

function isListed(page) {
  const url = page?.url;
  if (!url || typeof url !== "string") return false;
  if (url === "/" || url === "/index.html") return false; // redirect to the default language
  if (!url.endsWith(".html") && !url.endsWith("/")) return false;
  const data = page.data ?? {};
  return data.sitemap !== false && !data.eleventyExcludeFromCollections;
}

/**
 * Sitemap entries for Eleventy's collections.all. Each built HTML URL is
 * listed once. Translations of one item (by pageKey), and language-prefixed
 * pages that differ only in the prefix (/en/contact/ ↔ /mk/contact/), get
 * reciprocal hreflang alternates, plus x-default → the default language's
 * URL. Alternates only point to URLs listed in the sitemap.
 *
 * @param {Array<{url: string, data: object}>} pages
 * @param {{languages: Array<{code: string, default?: boolean}>}} opts
 */
export function sitemapEntries(pages, { languages }) {
  const codes = new Set((languages ?? []).map((l) => l.code));
  const defaultLang = (languages ?? []).find((l) => l.default)?.code ?? languages?.[0]?.code;

  const seen = new Set();
  const entries = [];
  const groups = new Map(); // group key → [{lang, url}]
  const groupOf = new Map(); // url → group key

  for (const page of pages ?? []) {
    if (!isListed(page) || seen.has(page.url)) continue;
    seen.add(page.url);
    const item = page.data?.item;
    const lastmod = item?.article?.updated_at ?? item?.page?.updated_at ?? item?.product?.updated_at;
    entries.push(lastmod ? { url: page.url, lastmod } : { url: page.url });

    let group = null;
    let lang = null;
    const keyed = pageKey(page);
    if (keyed) {
      group = keyed.key;
      lang = keyed.lang;
    } else {
      const m = /^\/([^/]+)\/(.*)$/.exec(page.url);
      if (m && codes.has(m[1])) {
        group = `path:${m[2]}`;
        lang = m[1];
      }
    }
    if (!group) continue;
    const members = groups.get(group) ?? [];
    if (!members.some((a) => a.lang === lang)) members.push({ lang, url: page.url });
    groups.set(group, members);
    groupOf.set(page.url, group);
  }

  for (const entry of entries) {
    const members = groups.get(groupOf.get(entry.url));
    // A second page for a language already in the group stays unpaired.
    if (!members || members.length < 2 || !members.some((a) => a.url === entry.url)) continue;
    const alternates = [...members];
    const def = members.find((a) => a.lang === defaultLang);
    if (def) alternates.push({ lang: "x-default", url: def.url });
    entry.alternates = alternates;
  }
  return entries;
}
