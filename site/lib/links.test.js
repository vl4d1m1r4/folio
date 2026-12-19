import test from "node:test";
import assert from "node:assert/strict";
import { isLinkRef, linkIndex, parseLinkRef, resolveLink } from "./links.js";

// Shaped like the Eleventy data: byLang lists include the default
// language's items as fallbacks (lang_code "en") in other languages.
function data() {
  const about = { id: 3, lang_code: "en", slug: "about" };
  const hello = { id: 7, lang_code: "en", slug: "hello" };
  const chair = { id: 2, lang_code: "en", slug: "chair" };
  const onlyDe = { id: 9, lang_code: "de", slug: "nur-de" };
  return {
    languages: [
      { code: "mk" },
      { code: "en", default: true },
      { code: "de" },
    ],
    pages: {
      byLang: {
        en: [about],
        mk: [{ id: 3, lang_code: "mk", slug: "za-nas" }],
        de: [about, onlyDe],
      },
    },
    articles: { byLang: { en: [hello], mk: [hello], de: [hello] } },
    products: {
      byLang: { en: [chair], mk: [{ id: 2, lang_code: "mk", slug: "stol" }], de: [chair] },
    },
  };
}

test("parseLinkRef and isLinkRef", () => {
  assert.deepEqual(parseLinkRef("folio:page/12"), { kind: "page", id: 12, fragment: "" });
  assert.deepEqual(parseLinkRef("folio:article/3#top"), { kind: "article", id: 3, fragment: "#top" });
  for (const v of ["", "/en/", "folio:page/0", "folio:pages/1", "folio:page/x", null, 5]) {
    assert.equal(parseLinkRef(v), null, String(v));
  }
  assert.equal(isLinkRef("folio:pages/1"), true);
  assert.equal(isLinkRef("/folio:page/1"), false);
});

test("resolveLink resolves each type in the page's language", () => {
  const d = data();
  assert.equal(resolveLink("folio:page/3", "mk", d), "/mk/za-nas/");
  assert.equal(resolveLink("folio:page/3", "en", d), "/en/about/");
  assert.equal(resolveLink("folio:product/2", "mk", d), "/mk/products/stol.html");
  assert.equal(resolveLink("folio:article/7", "en", d), "/en/articles/hello.html");
});

test("resolveLink falls back to the default language's URL", () => {
  const d = data();
  // mk and de only list the English article as a fallback.
  assert.equal(resolveLink("folio:article/7", "mk", d), "/en/articles/hello.html");
  assert.equal(resolveLink("folio:page/3", "de", d), "/en/about/");
  assert.equal(resolveLink("folio:product/2", "de", d), "/en/products/chair.html");
  // Neither the language nor the default has it: any language that does.
  assert.equal(resolveLink("folio:page/9", "mk", d), "/de/nur-de/");
  assert.equal(resolveLink("folio:page/9", "de", d), "/de/nur-de/");
});

test("resolveLink keeps a fragment", () => {
  const d = data();
  assert.equal(resolveLink("folio:page/3#team", "mk", d), "/mk/za-nas/#team");
  assert.equal(resolveLink("folio:article/7#", "en", d), "/en/articles/hello.html#");
});

test("resolveLink returns null for missing or malformed references", () => {
  const d = data();
  assert.equal(resolveLink("folio:page/404", "en", d), null);
  assert.equal(resolveLink("folio:product/2", "en", { ...d, products: { byLang: {} } }), null);
  assert.equal(resolveLink("folio:pages/3", "en", d), null);
  assert.equal(resolveLink("folio:page/3", "en", undefined), null);
});

test("resolveLink passes other values through unchanged", () => {
  const d = data();
  for (const v of ["", "#contact", "/en/contact/", "https://example.com/", "/uploads/menu.pdf", "javascript:alert(1)", undefined, null]) {
    assert.equal(resolveLink(v, "en", d), v);
  }
});

test("linkIndex caches per data object", () => {
  const d = data();
  assert.equal(linkIndex(d), linkIndex(d));
  assert.equal(linkIndex(d).defaultLang, "en");
});
