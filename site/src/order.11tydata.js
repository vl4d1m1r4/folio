// The order page exists only while the catalog and commerce are both on.
export default {
  eleventyComputed: {
    permalink: (data) =>
      data.shop?.catalog && data.shop?.commerce ? `/${data.lang.code}/order.html` : false,
  },
};
