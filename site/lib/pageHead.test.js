import { test } from "node:test";
import assert from "node:assert/strict";
import { headText, pageLangCode, pageStrings, titleWithSite } from "./pageHead.js";

test("headText prints missing parts as empty text", () => {
  assert.equal(headText("a", null, undefined, 0, " b"), "a0 b");
});

test("pageLangCode reads the item's language, else the lang alias", () => {
  assert.equal(pageLangCode({ item: { lang: { code: "mk" } }, lang: { code: "en" } }), "mk");
  assert.equal(pageLangCode({ lang: { code: "sq" } }), "sq");
  assert.equal(pageLangCode({}), undefined);
});

test("pageStrings and titleWithSite tolerate missing data", () => {
  assert.deepEqual(pageStrings({ lang: { code: "en" } }), {});
  assert.equal(titleWithSite({ site: { name: "S & Co" } }, "Cart"), "Cart · S & Co");
  assert.equal(titleWithSite({}, undefined), " · ");
});
