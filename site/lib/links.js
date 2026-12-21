// Link references: a link field (button href, image linkUrl, hero/CTA band
// cta_url, an external nav link's url) may hold folio:page/<id>,
// folio:article/<id> or folio:product/<id>, optionally with #fragment,
// instead of a URL. resolveLink turns one into the target's URL in the
// page's language. Mirrored for the canvas in admin/src/utils/linkRefs.ts;
// the backend checks the format (internal/blocks/links.go).

const REF = /^folio:(page|article|product)\/([1-9][0-9]*)(#[\s\S]*)?$/;

/** { kind, id, fragment } for a reference, else null. */
export function parseLinkRef(value) {
  if (typeof value !== "string") return null;
  const m = REF.exec(value);
  if (!m) return null;
  return { kind: m[1], id: Number(m[2]), fragment: m[3] || "" };
}

/** Whether value is meant as a reference (starts with "folio:"), well-formed or not. */
export function isLinkRef(value) {
  return typeof value === "string" && value.startsWith("folio:");
}

const URLS = {
  page: (lang, slug) => `/${lang}/${slug}/`,
  article: (lang, slug) => `/${lang}/articles/${slug}.html`,
  product: (lang, slug) => `/${lang}/products/${slug}.html`,
};

const indexCache = new WeakMap();

/**
 * The id → { lang → slug } maps of the published pages, articles and
 * products. data holds the Eleventy data: { pages, articles, products }
 * (each with byLang) and languages ([{ code, default }]). Items a language
 * only lists as a fallback (lang_code of another language) don't count as
 * translations. Cached per data object.
 */
export function linkIndex(data) {
  const d = data || {};
  if (indexCache.has(d)) return indexCache.get(d);
  const languages = Array.isArray(d.languages) ? d.languages : [];
  const def = languages.find((l) => l && l.default) || languages[0];
  const index = {
    defaultLang: def ? def.code : "",
    langs: languages.map((l) => l.code),
    page: new Map(),
    article: new Map(),
    product: new Map(),
  };
  for (const [kind, source] of [
    ["page", d.pages],
    ["article", d.articles],
    ["product", d.products],
  ]) {
    const byLang = (source && source.byLang) || {};
    for (const lang of Object.keys(byLang)) {
      for (const item of byLang[lang] || []) {
        if (!item || item.id == null || !item.slug) continue;
        if (item.lang_code && item.lang_code !== lang) continue;
        let slugs = index[kind].get(item.id);
        if (!slugs) index[kind].set(item.id, (slugs = {}));
        slugs[lang] = item.slug;
      }
    }
  }
  indexCache.set(d, index);
  return index;
}

/**
 * The URL a link field's value leads to on a page in lang. A reference
 * resolves to its target's URL in lang, else in the default language, else
 * in any language that has it, and to null when the target is missing or
 * unpublished everywhere (or the reference is malformed): render the element
 * without a link. Any other value comes back unchanged. Not escaped.
 */
export function resolveLink(value, lang, data) {
  if (!isLinkRef(value)) return value;
  const ref = parseLinkRef(value);
  if (!ref) return null;
  const index = linkIndex(data);
  const slugs = index[ref.kind].get(ref.id);
  if (!slugs) return null;
  let useLang = null;
  if (slugs[lang]) useLang = lang;
  else if (slugs[index.defaultLang]) useLang = index.defaultLang;
  else useLang = index.langs.find((l) => slugs[l]) || Object.keys(slugs)[0];
  if (!useLang) return null;
  return URLS[ref.kind](useLang, slugs[useLang]) + ref.fragment;
}
