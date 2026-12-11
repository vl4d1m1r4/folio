// The cart page exists only while the shop is selling (catalog, commerce and "Sell online" on).
export default {
  eleventyComputed: {
    permalink: (data) =>
      data.shop?.selling ? `/${data.lang.code}/cart.html` : false,
  },
};
