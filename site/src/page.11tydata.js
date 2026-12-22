import { headText } from "../lib/pageHead.js";

// The head of a custom page (base.njk).
export default {
  eleventyComputed: {
    pageTitle: ({ item, site }) =>
      headText(item.page.meta_title || item.page.title, " — ", site?.name),
    pageDescription: ({ item, site }) =>
      headText(item.page.meta_description || site?.tagline),
  },
};
