// The checkout page exists only while the catalog and commerce are both on.
export default {
  eleventyComputed: {
    permalink: (data) =>
      data.shop?.catalog && data.shop?.commerce ? `/${data.lang.code}/checkout.html` : false,
  },
};
