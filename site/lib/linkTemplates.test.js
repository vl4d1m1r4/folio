// The block templates resolve link references (folio:page/3, …) per
// language and drop the link when the target is gone.
import test from "node:test";
import assert from "node:assert";
import path from "node:path";
import { fileURLToPath } from "node:url";
import nunjucks from "nunjucks";
import { addLinkFilters } from "./linkFilters.js";
import { buttonHref } from "./productLinks.js";
import { subnavGap, subnavTextStyle } from "./subnavStyle.js";

const __dirname = path.dirname(fileURLToPath(import.meta.url));

const env = new nunjucks.Environment(
  new nunjucks.FileSystemLoader(path.join(__dirname, "../src/_includes")),
  { autoescape: true },
);
addLinkFilters(env);
env.addFilter("buttonHref", buttonHref);
env.addFilter("subnavGap", subnavGap);
env.addFilter("subnavTextStyle", subnavTextStyle);
env.addFilter("langSwitchUrl", (code) => `/${code}/`);

const data = {
  config: { languages: [{ code: "en", default: true }, { code: "mk" }] },
  pages: {
    byLang: {
      en: [{ id: 3, lang_code: "en", slug: "about" }],
      mk: [{ id: 3, lang_code: "mk", slug: "za-nas" }],
    },
  },
  articles: { byLang: { en: [{ id: 7, lang_code: "en", slug: "hello" }], mk: [{ id: 7, lang_code: "en", slug: "hello" }] } },
  products: { byLang: { en: [], mk: [] } },
  site: { name: "S" },
};
const render = (file, config, lang = "en", extra = {}) =>
  env.render(`partials/blocks/${file}`, { ...data, ...extra, lang, b: { config } });

test("button.njk resolves a reference per language", () => {
  assert.match(render("button.njk", { label: "Go", href: "folio:page/3#team" }, "mk"), /<a[^>]* href="\/mk\/za-nas\/#team"/);
  assert.match(render("button.njk", { label: "Go", href: "folio:page/3" }, "en"), /href="\/en\/about\/"/);
  assert.match(render("button.njk", { label: "Go", href: "folio:article/7" }, "mk"), /href="\/en\/articles\/hello.html"/);
});

test("button.njk renders a dangling reference as a span without a link", () => {
  const html = render("button.njk", { label: "Go", href: "folio:page/99", target: "_blank", elementId: "x" });
  assert.match(html, /<span id="x"[^>]*>Go<\/span>/);
  assert.doesNotMatch(html, /href=|target=|<a/);
});

test("button.njk keeps plain URLs and files", () => {
  assert.match(render("button.njk", { label: "Menu", href: "/uploads/menu.pdf", target: "_blank" }), /href="\/uploads\/menu.pdf"\s+target="_blank"/);
  assert.match(render("button.njk", { label: "Go" }), /href="#"/);
});

test("image.njk links by reference and drops a dangling link", () => {
  const cfg = { src: "/uploads/a.webp", alt: "A" };
  assert.match(render("image.njk", { ...cfg, linkUrl: "folio:page/3" }, "mk"), /<a href="\/mk\/za-nas\/"><img/);
  const gone = render("image.njk", { ...cfg, linkUrl: "folio:product/1" });
  assert.doesNotMatch(gone, /<a /);
  assert.match(gone, /<img/);
  assert.match(render("image.njk", { ...cfg, linkUrl: "https://x.test/" }), /<a href="https:\/\/x.test\/">/);
});

test("hero.njk and cta-band.njk resolve cta_url", () => {
  assert.match(render("hero.njk", { cta_url: "folio:page/3", cta_label: "More" }, "mk"), /<a href="\/mk\/za-nas\/"/);
  const heroGone = render("hero.njk", { cta_url: "folio:page/99", cta_label: "More" });
  assert.match(heroGone, /<span\s+class="inline-block[^>]*>\s*More\s*<\/span>/);
  assert.match(render("cta-band.njk", { cta_url: "folio:page/3" }, "en"), /<a href="\/en\/about\/"/);
  const bandGone = render("cta-band.njk", { cta_url: "folio:page/99", cta_label: "Book" });
  assert.doesNotMatch(bandGone, /<a /);
  assert.match(bandGone, /<span\s+class="px-6[^>]*>\s*Book\s*<\/span>/);
});

test("nav links resolve references and drop dangling ones", () => {
  const nav = {
    byLang: {
      mk: [
        { type: "external", label: "Za nas", url: "folio:page/3", order: 0 },
        { type: "external", label: "Gone", url: "folio:product/5", order: 1 },
        { type: "external", label: "Ext", url: "https://x.test/", order: 2 },
      ],
    },
  };
  const html = env.render("partials/blocks/nav-links.njk", { ...data, nav, lang: "mk", block: { config: {} }, collections: { all: [] } });
  assert.match(html, /<a href="\/mk\/za-nas\/" style=/);
  assert.match(html, /<span style="[^"]*" class="transition-colors">Gone<\/span>/);
  assert.match(html, /<a href="https:\/\/x.test\/" target="_blank"/);
  const item = env.render("partials/blocks/single-nav-item.njk", { ...data, nav, lang: "mk", block: { config: { link_key: "Za nas" } } });
  assert.match(item, /href="\/mk\/za-nas\/"/);
  assert.doesNotMatch(item, /target=/);
  const sub = env.render("partials/blocks/subnav-links.njk", { ...data, nav, lang: "mk", page: { url: "/mk/" }, block: { config: {} } });
  assert.match(sub, /href="\/mk\/za-nas\/"/);
  assert.doesNotMatch(sub, /folio:/);
});

test("a hostile reference fragment is escaped everywhere", () => {
  const evil = 'folio:page/3#"><script>alert(1)</script>';
  const outputs = [
    render("button.njk", { label: "Go", href: evil }),
    render("image.njk", { src: "/uploads/a.webp", alt: "A", linkUrl: evil }),
    render("hero.njk", { cta_url: evil }),
    render("cta-band.njk", { cta_url: evil }),
    env.render("partials/blocks/nav-links.njk", {
      ...data, lang: "en", block: { config: {} }, collections: { all: [] },
      nav: { byLang: { en: [{ type: "external", label: "X", url: evil, order: 0 }] } },
    }),
  ];
  for (const html of outputs) {
    assert.doesNotMatch(html, /<script>/);
    assert.match(html, /href="\/en\/about\/#&quot;&gt;&lt;script&gt;/);
  }
});

test("linkData is shared by contexts that share the build's arrays", async () => {
  const { linkData } = await import("./linkFilters.js");
  const items = [];
  const a = linkData({ pages: { items, byLang: {} } });
  const b = linkData({ pages: { items, byLang: {} } }); // a per-template copy
  assert.strictEqual(a, b);
  assert.notStrictEqual(a, linkData({ pages: { items: [], byLang: {} } }));
});
