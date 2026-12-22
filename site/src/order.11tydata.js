import { pageStrings, titleWithSite } from "../lib/pageHead.js";

// The order page exists only while the shop is selling (catalog, commerce and "Sell online" on).
export default {
  noindex: true,
  headPartial: "partials/head/order.njk",
  eleventyComputed: {
    pageTitle: (data) => titleWithSite(data, pageStrings(data).order_title),
    permalink: (data) =>
      data.shop?.selling ? `/${data.lang.code}/order.html` : false,
  },
};
