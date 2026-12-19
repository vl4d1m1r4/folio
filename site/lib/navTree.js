// Turns nav/footer links into the tree the Sub-navigation block renders.

import { isLinkRef, resolveLink } from "./links.js";

/**
 * Where a nav/footer link leads in lang: { href, external }. builtin and
 * page links get the language prefix (the backend resolved a page's slug);
 * an external link's url is used as is and opens in a new tab, unless it is
 * a reference (folio:article/7, …), which resolves through resolveLink
 * (data: its link data) and opens in the same tab. href is null for groups,
 * dividers and references that resolve to nothing.
 */
export function navLinkTarget(l, lang, data) {
  if (!l) return { href: null, external: false };
  if (l.type === "builtin" || l.type === "page") {
    return { href: l.url ? "/" + lang + l.url : null, external: false };
  }
  if (l.type === "external") {
    if (isLinkRef(l.url)) return { href: resolveLink(l.url, lang, data), external: false };
    return { href: l.url || null, external: true };
  }
  return { href: null, external: false };
}

/** links (and their children) with href and external set (navLinkTarget); copies. */
export function navLinks(links, lang, data) {
  if (!Array.isArray(links)) return [];
  return links.map((l) => ({
    ...l,
    ...navLinkTarget(l, lang, data),
    children: Array.isArray(l.children) ? navLinks(l.children, lang, data) : l.children,
  }));
}

function normalise(url) {
  if (typeof url !== "string" || !url) return "";
  let u = url.split(/[?#]/)[0].replace(/index\.html$/, "");
  if (!u.endsWith("/")) u += "/";
  return u;
}

function sorted(list) {
  return list
    .map((l, i) => [l, i])
    .sort((a, b) => (a[0].order ?? 0) - (b[0].order ?? 0) || a[1] - b[1])
    .map(([l]) => l);
}

// opts.links: the link data references resolve against (lib/links.js).
// opts.openCurrent (default true): mark the parents of the current page open.
// When false every parent starts closed; `trail` still marks the current
// page's ancestors (and the page itself) for styling.
export function navItems(links, lang, pageUrl, opts) {
  const openCurrent = !(opts && opts.openCurrent === false);
  const page = normalise(pageUrl);
  const build = (list) =>
    sorted(Array.isArray(list) ? list : []).map((l) => {
      const isGroup = l.type === "group";
      const divider = l.type === "divider";
      const { href, external } = navLinkTarget(l, lang, opts && opts.links);
      const label = (l.labels && l.labels[lang]) || l.label || "";
      const children = build(l.children);
      const current = !!href && !external && !!page && normalise(href) === page;
      const trail = current || children.some((c) => c.trail);
      return {
        label,
        href,
        external,
        isGroup,
        divider,
        current,
        trail,
        open: openCurrent && children.length > 0 && trail,
        children,
      };
    });
  return build(links);
}
