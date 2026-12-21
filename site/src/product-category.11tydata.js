import { headText, pageStrings, titleWithSite } from "../lib/pageHead.js";

// The head of a product category page (base.njk).
export default {
  eleventyComputed: {
    pageTitle: (data) =>
      titleWithSite(data, headText(data.item.category.name, " · ", pageStrings(data).products_title)),
    pageDescription: (data) => headText(pageStrings(data).products_intro),
  },
};
