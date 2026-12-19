// The Nunjucks filters that resolve link references (lib/links.js) against
// the build's data, which they read from the template context (this.ctx):
// pages, articles, products and config.languages.

import { resolveLink } from "./links.js";
import { navItems, navLinks } from "./navTree.js";

const dataCache = new WeakMap();

/**
 * The link data of a template context. Eleventy deep-copies plain objects
 * into each template's data but shares arrays, so the cache is keyed on the
 * pagination arrays (pages.items, …): one data object, and so one lib/links.js
 * index, per build rather than per template.
 */
export function linkData(ctx) {
  const c = ctx || {};
  const key = [c.pages && c.pages.items, c.articles && c.articles.pages, c.products && c.products.pages, c.config && c.config.languages]
    .find((v) => Array.isArray(v));
  if (key && dataCache.has(key)) return dataCache.get(key);
  const d = {
    pages: c.pages,
    articles: c.articles,
    products: c.products,
    languages: c.config && c.config.languages,
  };
  if (key) dataCache.set(key, d);
  return d;
}

/**
 * Registers resolveLink, navLinks and navItems on an Eleventy config or a
 * Nunjucks environment (anything with addFilter(name, fn)).
 *   {{ cc.href | resolveLink(lang) }}  → the URL, "" for a reference to nothing
 *   {% set links = nav.byLang[lang] | navLinks(lang) %}  → links with href/external
 *   {{ links | navItems(lang, page.url, opts) }}  → the Sub-navigation tree
 */
export function addLinkFilters(target) {
  target.addFilter("resolveLink", function (value, lang) {
    const out = resolveLink(value, lang, linkData(this && this.ctx));
    return out === null ? "" : out;
  });
  target.addFilter("navLinks", function (links, lang) {
    return navLinks(links, lang, linkData(this && this.ctx));
  });
  target.addFilter("navItems", function (links, lang, pageUrl, opts) {
    return navItems(links, lang, pageUrl, { ...(opts || {}), links: linkData(this && this.ctx) });
  });
}
