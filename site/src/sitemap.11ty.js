import { sitemapEntries, sitemapXml } from "../lib/seoFiles.js";

// Sitemaps need absolute URLs: without site.url no sitemap.xml is written.
let warned = false;

export const data = {
  eleventyExcludeFromCollections: true,
  permalink: (data) => {
    if (data.site?.url) return "/sitemap.xml";
    if (!warned) {
      warned = true;
      console.warn("[folio] site.url is empty — sitemap.xml not written.");
    }
    return false;
  },
};

export function render({ collections, config, site }) {
  return sitemapXml(
    sitemapEntries(collections.all, { languages: config.languages }),
    site.url,
  );
}
