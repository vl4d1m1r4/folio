import { headText, pageStrings, titleWithSite } from "../lib/pageHead.js";

// The head of the article list (base.njk).
export default {
  eleventyComputed: {
    pageTitle: (data) => titleWithSite(data, pageStrings(data).articles_title),
    pageDescription: (data) => headText(pageStrings(data).articles_intro),
  },
};
