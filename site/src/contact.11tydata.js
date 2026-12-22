import { headText, pageStrings, titleWithSite } from "../lib/pageHead.js";

// The head of the contact page (base.njk).
export default {
  eleventyComputed: {
    pageTitle: (data) => titleWithSite(data, pageStrings(data).contact_title),
    pageDescription: ({ site }) => headText("Get in touch with ", site?.name, "."),
  },
};
