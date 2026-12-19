import test from "node:test";
import assert from "node:assert/strict";
import { buttonHref, durationText, productUrl } from "./productLinks.js";

test("productUrl: the product page in a language", () => {
  assert.equal(productUrl({ slug: "session" }, "mk"), "/mk/products/session.html");
  assert.equal(productUrl({ slug: "" }, "mk"), "");
  assert.equal(productUrl(null, "mk"), "");
});

test("buttonHref: link to this product, with the manual URL as fallback", () => {
  const p = { slug: "couples" };
  assert.equal(buttonHref({ linkToProduct: true, href: "/x" }, p, "en"), "/en/products/couples.html");
  assert.equal(buttonHref({ linkToProduct: true, href: "/x" }, null, "en"), "/x");
  assert.equal(buttonHref({ linkToProduct: true }, undefined, "en"), "#");
  assert.equal(buttonHref({ linkToProduct: false, href: "/x" }, p, "en"), "/x");
  assert.equal(buttonHref({ href: "" }, p, "en"), "#");
  assert.equal(buttonHref(undefined, p, "en"), "#");
  // The search card template's slug token passes through.
  assert.equal(buttonHref({ linkToProduct: true }, { slug: "__fslug__" }, "en"), "/en/products/__fslug__.html");
});

test("durationText: the booking_duration string, nothing without a length", () => {
  assert.equal(durationText(30, "{minutes} минути"), "30 минути");
  assert.equal(durationText(50), "50 min");
  assert.equal(durationText(45, ""), "45 min");
  assert.equal(durationText("__fduration__", "{minutes} min"), "__fduration__ min");
  assert.equal(durationText(0, "{minutes} min"), "");
  assert.equal(durationText(null, "{minutes} min"), "");
  assert.equal(durationText(undefined, "{minutes} min"), "");
});
