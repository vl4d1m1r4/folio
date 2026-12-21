import { pageStrings, titleWithSite } from "../lib/pageHead.js";

// The search page exists only while the catalog is on.
export default {
  noindex: true,
  eleventyComputed: {
    pageTitle: (data) => titleWithSite(data, pageStrings(data).search_title),
    permalink: (data) =>
      data.shop?.catalog ? `/${data.lang.code}/search/index.html` : false,
  },
};
