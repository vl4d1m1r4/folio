import { headText, titleWithSite } from "../lib/pageHead.js";

// The head of a product page (base.njk).
export default {
  socialMeta: "product",
  eleventyComputed: {
    pageTitle: (data) =>
      titleWithSite(data, data.item.product.meta_title || data.item.product.title),
    pageDescription: ({ item }) =>
      headText(item.product.meta_description || item.product.excerpt),
  },
};
