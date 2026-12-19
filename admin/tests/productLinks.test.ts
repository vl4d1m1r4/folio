import { test } from "node:test";
import assert from "node:assert/strict";
import {
  buttonHref,
  durationText,
  productUrl,
} from "../src/utils/productLinks.ts";

test("productUrl: the product page in a language", () => {
  assert.equal(productUrl({ slug: "session" }, "mk"), "/mk/products/session.html");
  assert.equal(productUrl({ slug: "" }, "mk"), "");
  assert.equal(productUrl(undefined, "mk"), "");
});

test("buttonHref: link to this product, with the manual URL as fallback", () => {
  const p = { slug: "couples" };
  assert.equal(buttonHref({ linkToProduct: true, href: "/x" }, p, "en"), "/en/products/couples.html");
  assert.equal(buttonHref({ linkToProduct: true, href: "/x" }, undefined, "en"), "/x");
  assert.equal(buttonHref({ linkToProduct: true }, null, "en"), "#");
  assert.equal(buttonHref({ linkToProduct: false, href: "/x" }, p, "en"), "/x");
  assert.equal(buttonHref({}, p, "en"), "#");
});

test("durationText: the booking_duration string, nothing without a length", () => {
  assert.equal(durationText(30, "{minutes} минути"), "30 минути");
  assert.equal(durationText(50), "50 min");
  assert.equal(durationText(0), "");
  assert.equal(durationText(undefined), "");
});
