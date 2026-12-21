import { headText, pageStrings, titleWithSite } from "../lib/pageHead.js";

// The head of the newsletter unsubscribe page (base.njk).
export default {
  eleventyComputed: {
    pageTitle: (data) => titleWithSite(data, pageStrings(data).unsubscribe_title),
    pageDescription: ({ site }) => headText("Unsubscribe from the ", site?.name, " newsletter."),
  },
};
