// Turns nav/footer links into the tree the Sub-navigation block renders.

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
      const external = l.type === "external";
      let href = null;
      if (l.type === "builtin" || l.type === "page") href = l.url ? "/" + lang + l.url : null;
      else if (external) href = l.url || null;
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
