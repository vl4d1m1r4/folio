import { test } from "node:test";
import assert from "node:assert/strict";
import {
  canvasHref,
  filterByTitle,
  isLinkRef,
  isUnpublished,
  linkFieldView,
  makeLinkRef,
  parseLinkRef,
  titleFor,
  uploadFilename,
} from "../src/utils/linkRefs.ts";

test("parseLinkRef: the three kinds, with a fragment", () => {
  assert.deepEqual(parseLinkRef("folio:page/12"), { kind: "page", id: 12, fragment: "" });
  assert.deepEqual(parseLinkRef("folio:article/3#top"), { kind: "article", id: 3, fragment: "#top" });
  assert.deepEqual(parseLinkRef("folio:product/7"), { kind: "product", id: 7, fragment: "" });
  for (const v of ["", "/en/", "folio:page/0", "folio:pages/1", "folio:page/x", null, 3]) {
    assert.equal(parseLinkRef(v), null, String(v));
  }
});

test("makeLinkRef and isLinkRef", () => {
  assert.equal(makeLinkRef("page", 4), "folio:page/4");
  assert.equal(makeLinkRef("article", 4, "c"), "folio:article/4#c");
  assert.equal(makeLinkRef("product", 4, "#c"), "folio:product/4#c");
  assert.equal(isLinkRef("folio:whatever"), true);
  assert.equal(isLinkRef("https://folio:page/1"), false);
});

test("uploadFilename recognises /uploads links", () => {
  assert.equal(uploadFilename("/uploads/abc-1.pdf"), "abc-1.pdf");
  assert.equal(uploadFilename("/uploads/abc-1.pdf#page=2"), "abc-1.pdf");
  assert.equal(uploadFilename("/uploads/"), null);
  assert.equal(uploadFilename("https://x.test/uploads/a.pdf"), null);
  assert.equal(uploadFilename("/uploads/a/b.pdf"), null);
});

test("canvasHref: references become #, the rest stays", () => {
  assert.equal(canvasHref("folio:page/1"), "#");
  assert.equal(canvasHref("/uploads/a.pdf"), "/uploads/a.pdf");
  assert.equal(canvasHref("#contact"), "#contact");
});

test("titleFor and filterByTitle", () => {
  const t = [
    { lang_code: "en", title: "About" },
    { lang_code: "mk", title: "За нас" },
  ];
  assert.equal(titleFor(t, "mk", "en"), "За нас");
  assert.equal(titleFor(t, "de", "en"), "About");
  assert.equal(titleFor([{ lang_code: "de", title: "Über" }], "mk", "en"), "Über");
  assert.equal(titleFor([], "mk", "en"), "");
  const items = [{ title: "About us" }, { title: "За нас" }, { title: "Contact" }];
  assert.deepEqual(filterByTitle(items, "ABOUT"), [{ title: "About us" }]);
  assert.deepEqual(filterByTitle(items, "за"), [{ title: "За нас" }]);
  assert.equal(filterByTitle(items, "  ").length, 3);
});

test("linkFieldView: chips only when not editing", () => {
  assert.equal(linkFieldView("folio:page/1", false), "ref");
  assert.equal(linkFieldView("folio:page/1", true), "text");
  assert.equal(linkFieldView("/uploads/a.pdf", false), "file");
  assert.equal(linkFieldView("folio:pag", false), "text");
  assert.equal(linkFieldView("https://x.test/", false), "text");
});

test("isUnpublished: pages by flag, articles and products by date", () => {
  const now = new Date("2026-06-01T00:00:00Z");
  assert.equal(isUnpublished({ is_published: false }, now), true);
  assert.equal(isUnpublished({ is_published: true }, now), false);
  assert.equal(isUnpublished({ published_at: null }, now), true);
  assert.equal(isUnpublished({ published_at: "2026-01-01T00:00:00Z" }, now), false);
  assert.equal(isUnpublished({ published_at: "2027-01-01T00:00:00Z" }, now), true);
});
