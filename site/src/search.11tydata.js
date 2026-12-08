// The search page exists only while the catalog is on.
export default {
  eleventyComputed: {
    permalink: (data) =>
      data.shop?.catalog ? `/${data.lang.code}/search/index.html` : false,
  },
};
