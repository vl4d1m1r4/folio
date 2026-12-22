import { headText, pageStrings, titleWithSite } from "../lib/pageHead.js";

// The listing emits nothing when the catalog is disabled.
export default {
  eleventyComputed: {
    pageTitle: (data) => titleWithSite(data, pageStrings(data).products_title),
    pageDescription: (data) => headText(pageStrings(data).products_intro),
    permalink: (data) =>
      data.shop?.catalog ? `/${data.lang.code}/products/index.html` : false,
  },
};
