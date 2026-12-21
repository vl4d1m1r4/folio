import { headText, titleWithSite } from "../lib/pageHead.js";

// The head of an article page (base.njk).
export default {
  socialMeta: "article",
  eleventyComputed: {
    pageTitle: (data) =>
      titleWithSite(data, data.item.article.meta_title || data.item.article.title),
    pageDescription: ({ item }) =>
      headText(item.article.meta_description || item.article.excerpt),
  },
};
