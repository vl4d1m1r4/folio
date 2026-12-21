import { pageStrings, titleWithSite } from "../lib/pageHead.js";

// The cart page exists only while the shop is selling (catalog, commerce and "Sell online" on).
export default {
  noindex: true,
  eleventyComputed: {
    pageTitle: (data) => titleWithSite(data, pageStrings(data).cart_title),
    permalink: (data) =>
      data.shop?.selling ? `/${data.lang.code}/cart.html` : false,
  },
};
