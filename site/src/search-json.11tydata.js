// The search index exists only while the catalog is on.
export default {
  eleventyComputed: {
    permalink: (data) =>
      data.shop?.catalog ? `/${data.lang.code}/search.json` : false,
  },
};
