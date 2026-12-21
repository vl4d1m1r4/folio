import { pageStrings, titleWithSite } from "../lib/pageHead.js";

// The checkout page exists only while the shop is selling (catalog, commerce and "Sell online" on).
export default {
  noindex: true,
  // shop-strings.njk adds the country names and booking URLs on this page only.
  checkoutPage: true,
  eleventyComputed: {
    pageTitle: (data) => titleWithSite(data, pageStrings(data).checkout_title),
    permalink: (data) =>
      data.shop?.selling ? `/${data.lang.code}/checkout.html` : false,
  },
};
