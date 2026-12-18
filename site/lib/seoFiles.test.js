import { test } from "node:test";
import assert from "node:assert/strict";
import { pageKey, robotsTxt, sitemapEntries, sitemapXml } from "./seoFiles.js";

const LANGS = [{ code: "en", default: true }, { code: "mk" }];

// ── robotsTxt ────────────────────────────────────────────────────────────────

test("robotsTxt appends the Sitemap line after a blank line", () => {
  const out = robotsTxt("User-agent: *\nDisallow:", "https://x.com/");
  assert.ok(out.endsWith("Disallow:\n\nSitemap: https://x.com/sitemap.xml\n"), out);
  assert.equal(out, "User-agent: *\nDisallow:\n\nSitemap: https://x.com/sitemap.xml\n");
});

test("robotsTxt keeps an existing Sitemap line (any case)", () => {
  const content = "User-agent: *\nDisallow:\nsitemap: https://other/s.xml";
  assert.equal(robotsTxt(content, "https://x.com"), content + "\n");
  assert.equal(robotsTxt(content + "\n", "https://x.com"), content + "\n");
});

test("robotsTxt adds no Sitemap line without a site URL", () => {
  const out = robotsTxt("User-agent: *\nDisallow:\n", "");
  assert.equal(out, "User-agent: *\nDisallow:\n");
  assert.doesNotMatch(out, /sitemap/i);
});

test("robotsTxt writes CRLF text verbatim and appends with CRLF", () => {
  const content = "User-agent: *\r\nDisallow: /x\r\n";
  assert.equal(
    robotsTxt(content, "https://x.com"),
    content + "\r\nSitemap: https://x.com/sitemap.xml\r\n",
  );
  assert.equal(robotsTxt("User-agent: *\r\nDisallow:", ""), "User-agent: *\r\nDisallow:\r\n");
});

test("robotsTxt does not match 'sitemap' outside a directive", () => {
  const content = "# see our sitemap: below\nUser-agent: *\nDisallow:\n";
  assert.match(robotsTxt(content, "https://x.com"), /\nSitemap: https:\/\/x\.com\/sitemap\.xml\n$/);
});

// ── sitemapXml ───────────────────────────────────────────────────────────────

test("sitemapXml writes the header and namespaces", () => {
  const xml = sitemapXml([{ url: "/en/" }], "https://x.com");
  assert.ok(xml.startsWith('<?xml version="1.0" encoding="UTF-8"?>'));
  assert.match(xml, /xmlns="http:\/\/www\.sitemaps\.org\/schemas\/sitemap\/0\.9"/);
  assert.match(xml, /xmlns:xhtml="http:\/\/www\.w3\.org\/1999\/xhtml"/);
  assert.match(xml, /<loc>https:\/\/x\.com\/en\/<\/loc>/);
  assert.ok(xml.endsWith("</urlset>\n"));
});

test("sitemapXml joins the site URL without a double slash", () => {
  const xml = sitemapXml([{ url: "/en/a.html" }], "https://x.com/");
  assert.match(xml, /<loc>https:\/\/x\.com\/en\/a\.html<\/loc>/);
  assert.doesNotMatch(xml, /x\.com\/\//);
});

test("sitemapXml escapes & and < in locs", () => {
  const xml = sitemapXml([{ url: "/en/a&b<c.html" }], "https://x.com");
  assert.ok(xml.includes("<loc>https://x.com/en/a&amp;b%3Cc.html</loc>"), xml);
  assert.doesNotMatch(xml, /a&b/);
});

test("sitemapXml percent-encodes non-ASCII paths once", () => {
  const xml = sitemapXml(
    [{ url: "/mk/статии.html" }, { url: "/mk/%D1%81.html" }],
    "https://x.com",
  );
  assert.match(xml, /<loc>https:\/\/x\.com\/mk\/%D1%81%D1%82%D0%B0%D1%82%D0%B8%D0%B8\.html<\/loc>/);
  assert.match(xml, /<loc>https:\/\/x\.com\/mk\/%D1%81\.html<\/loc>/);
});

test("sitemapXml writes alternates and the date part of lastmod", () => {
  const xml = sitemapXml(
    [{
      url: "/en/a.html",
      lastmod: "2026-12-01T10:20:30Z",
      alternates: [
        { lang: "en", url: "/en/a.html" },
        { lang: "mk", url: "/mk/a.html" },
        { lang: "x-default", url: "/en/a.html" },
      ],
    }],
    "https://x.com",
  );
  assert.match(xml, /<lastmod>2026-12-01<\/lastmod>/);
  assert.ok(xml.includes('<xhtml:link rel="alternate" hreflang="mk" href="https://x.com/mk/a.html"/>'));
  assert.ok(xml.includes('<xhtml:link rel="alternate" hreflang="x-default" href="https://x.com/en/a.html"/>'));
});

test("sitemapXml drops an unusable lastmod", () => {
  const xml = sitemapXml(
    [{ url: "/en/a.html", lastmod: "0001-01-01T00:00:00Z" }, { url: "/en/b.html", lastmod: "nope" }],
    "https://x.com",
  );
  assert.doesNotMatch(xml, /lastmod/);
});

test("sitemapXml with no entries is still a valid urlset", () => {
  const xml = sitemapXml([], "https://x.com");
  assert.match(xml, /<urlset [^>]*>\n<\/urlset>\n$/);
});

// ── pageKey ──────────────────────────────────────────────────────────────────

test("pageKey derives the item key and language", () => {
  const item = (k, id, lang = "en") => ({ data: { item: { lang: { code: lang }, [k]: { id } } } });
  assert.deepEqual(pageKey(item("article", 3, "mk")), { key: "article:3", lang: "mk" });
  assert.deepEqual(pageKey(item("page", 0)), { key: "page:0", lang: "en" });
  assert.deepEqual(pageKey(item("product", 5)), { key: "product:5", lang: "en" });
  assert.deepEqual(pageKey(item("category", 7)), { key: "category:7", lang: "en" });
  assert.equal(pageKey({ data: { lang: { code: "en" } } }), null);
  assert.equal(pageKey({ data: { item: { article: { id: 1 } } } }), null);
  assert.equal(pageKey({}), null);
});

// ── sitemapEntries ───────────────────────────────────────────────────────────

const article = (lang, id, slug, extra = {}) => ({
  url: `/${lang}/articles/${slug}.html`,
  data: { item: { lang: { code: lang }, article: { id, slug, ...extra } } },
});
const plain = (url, data = {}) => ({ url, data });

test("sitemapEntries drops excluded, non-HTML and root pages", () => {
  const entries = sitemapEntries(
    [
      plain("/en/cart.html", { sitemap: false }),
      plain("/en/hidden/", { eleventyExcludeFromCollections: true }),
      plain(false),
      plain(""),
      plain("/en/search.json"),
      plain("/feed.xml"),
      plain("/index.html"),
      plain("/"),
      plain("/en/"),
      plain("/en/about.html"),
    ],
    { languages: LANGS },
  );
  assert.deepEqual(entries.map((e) => e.url), ["/en/", "/en/about.html"]);
});

test("sitemapEntries pairs article translations with x-default", () => {
  const entries = sitemapEntries(
    [article("en", 3, "hello"), article("mk", 3, "zdravo")],
    { languages: LANGS },
  );
  const expected = [
    { lang: "en", url: "/en/articles/hello.html" },
    { lang: "mk", url: "/mk/articles/zdravo.html" },
    { lang: "x-default", url: "/en/articles/hello.html" },
  ];
  assert.equal(entries.length, 2);
  for (const e of entries) assert.deepEqual(e.alternates, expected);
});

test("sitemapEntries x-default needs the default language's URL", () => {
  const entries = sitemapEntries(
    [article("mk", 3, "zdravo"), article("de", 3, "hallo")],
    { languages: [...LANGS, { code: "de" }] },
  );
  for (const e of entries) {
    assert.deepEqual(e.alternates.map((a) => a.lang), ["mk", "de"]);
  }
});

test("sitemapEntries pairs prefixed pages only to built URLs", () => {
  const entries = sitemapEntries(
    [
      plain("/en/contact/"),
      plain("/mk/contact/"),
      plain("/en/articles/"),
      plain("/en/"),
      plain("/mk/"),
      plain("/mk/cart.html", { sitemap: false }),
      plain("/en/cart.html"),
    ],
    { languages: LANGS },
  );
  const byUrl = Object.fromEntries(entries.map((e) => [e.url, e]));
  assert.deepEqual(byUrl["/mk/contact/"].alternates, [
    { lang: "en", url: "/en/contact/" },
    { lang: "mk", url: "/mk/contact/" },
    { lang: "x-default", url: "/en/contact/" },
  ]);
  assert.deepEqual(byUrl["/en/"].alternates.map((a) => a.url), ["/en/", "/mk/", "/en/"]);
  assert.equal(byUrl["/en/articles/"].alternates, undefined);
  assert.equal(byUrl["/en/cart.html"].alternates, undefined);
});

test("sitemapEntries lists a fallback article once per built URL", () => {
  // articles.js renders an untranslated article in mk from the en content:
  // same id, en slug, under /mk/.
  const entries = sitemapEntries(
    [
      article("en", 3, "hello"),
      article("mk", 3, "hello"),
      article("en", 3, "hello"), // the same URL twice
    ],
    { languages: LANGS },
  );
  assert.deepEqual(entries.map((e) => e.url), ["/en/articles/hello.html", "/mk/articles/hello.html"]);
  assert.deepEqual(entries[1].alternates, [
    { lang: "en", url: "/en/articles/hello.html" },
    { lang: "mk", url: "/mk/articles/hello.html" },
    { lang: "x-default", url: "/en/articles/hello.html" },
  ]);
});

test("sitemapEntries single-language site has no alternates", () => {
  const entries = sitemapEntries(
    [plain("/en/"), article("en", 1, "a")],
    { languages: [{ code: "en", default: true }] },
  );
  assert.equal(entries.length, 2);
  for (const e of entries) assert.equal(e.alternates, undefined);
  const xml = sitemapXml(entries, "https://x.com");
  assert.doesNotMatch(xml, /xhtml:link/);
});

test("sitemapEntries takes lastmod from the item's updated_at", () => {
  const entries = sitemapEntries(
    [
      article("en", 1, "a", { updated_at: "2026-11-02T08:00:00Z" }),
      { url: "/en/about/", data: { item: { lang: { code: "en" }, page: { id: 2, updated_at: "2026-10-01T00:00:00Z" } } } },
      { url: "/en/products/p.html", data: { item: { lang: { code: "en" }, product: { id: 4, updated_at: "2026-09-09T00:00:00Z" } } } },
      { url: "/en/products/category/c/", data: { item: { lang: { code: "en" }, category: { id: 5 } } } },
    ],
    { languages: LANGS },
  );
  assert.deepEqual(entries.map((e) => e.lastmod), [
    "2026-11-02T08:00:00Z",
    "2026-10-01T00:00:00Z",
    "2026-09-09T00:00:00Z",
    undefined,
  ]);
});
