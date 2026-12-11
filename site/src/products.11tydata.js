// The listing emits nothing when the catalog is disabled.
export default {
  eleventyComputed: {
    permalink: (data) =>
      data.shop?.catalog ? `/${data.lang.code}/products/index.html` : false,
  },
};
