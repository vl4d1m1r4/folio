// A container saved without a "children" key must render as empty. Nunjucks
// resolves an undefined variable from the enclosing scope, so without a guard
// such a container re-rendered its parent's children (itself included) without
// end, and the site build ran out of memory.
import test from "node:test";
import assert from "node:assert";
import path from "node:path";
import { fileURLToPath } from "node:url";
import nunjucks from "nunjucks";
import { addLinkFilters } from "./linkFilters.js";
import { buttonHref } from "./productLinks.js";

const __dirname = path.dirname(fileURLToPath(import.meta.url));

const env = new nunjucks.Environment(
  new nunjucks.FileSystemLoader(path.join(__dirname, "../src/_includes")),
  { autoescape: true },
);
addLinkFilters(env);
env.addFilter("buttonHref", buttonHref);

const product = { id: 5, slug: "session", name: "Session", lang_code: "en", variants: [] };
const data = {
  lang: "en",
  config: { languages: [{ code: "en", default: true }] },
  pages: { byLang: { en: [] } },
  articles: { byLang: { en: [] } },
  products: { byLang: { en: [product] } },
  site: { name: "S" },
};

const rule = { id: "rule", type: "container", visible: true, order: 0, name: "Rule", config: { height: "2px" } };
const text = { id: "t", type: "text", visible: true, order: 1, config: { content: "Hello", tag: "p" } };

const count = (html, re) => (html.match(re) || []).length;

test("container.njk renders a container without children as empty", () => {
  const outer = { id: "outer", type: "container", visible: true, order: 0, config: {}, children: [rule, text] };
  const html = env.render("partials/blocks/container.njk", { ...data, b: outer });
  assert.strictEqual(count(html, />Hello</g), 1);
  assert.strictEqual(count(html, /height:2px;/g), 1);
});

test("product-card.njk renders a child container without children as empty", () => {
  const card = {
    id: "card",
    type: "product-card",
    visible: true,
    order: 0,
    config: { productId: 5 },
    children: [rule, text],
  };
  const outer = { id: "outer", type: "container", visible: true, order: 0, config: {}, children: [card] };
  const html = env.render("partials/blocks/container.njk", { ...data, b: outer });
  assert.strictEqual(count(html, />Hello</g), 1);
  assert.strictEqual(count(html, /height:2px;/g), 1);
});

// Every block template copies b.config into a variable the same way, so a
// block without "config" took its parent container's settings.
test("a block without config does not take its parent's config", () => {
  const bare = { id: "bare", type: "text", visible: true, order: 0 };
  const outer = {
    id: "outer",
    type: "container",
    visible: true,
    order: 0,
    config: { customClass: "parent-only", elementId: "parent-id" },
    children: [bare],
  };
  const html = env.render("partials/blocks/container.njk", { ...data, b: outer });
  assert.strictEqual(count(html, /parent-only/g), 1);
  assert.strictEqual(count(html, /id="parent-id"/g), 1);
});
