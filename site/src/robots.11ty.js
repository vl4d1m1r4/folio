import { robotsTxt } from "../lib/seoFiles.js";

export const data = {
  permalink: "/robots.txt",
  eleventyExcludeFromCollections: true,
};

export function render({ robots, site }) {
  return robotsTxt(robots.content, site.url);
}
