import test from "node:test";
import assert from "node:assert/strict";
import { navItems } from "./navTree.js";

const links = [
  { type: "builtin", label: "Home", url: "/", order: 0 },
  {
    type: "group", label: "Stay", labels: { en: "Stay EN" }, url: "", order: 1,
    children: [
      { type: "page", label: "B", url: "/b/", order: 2 },
      { type: "page", label: "Stanbeni", labels: { mk: "Станбени", en: "" }, url: "/stanbeni/", order: 1 },
      { type: "divider", label: "", url: "", order: 3 },
    ],
  },
  { type: "group", label: "Other", url: "", order: 2, children: [{ type: "page", label: "O", url: "/o/", order: 0 }] },
  { type: "external", label: "Ext", url: "https://example.com/x", order: 3 },
];

test("navItems maps types to hrefs", () => {
  const items = navItems(links, "mk", "/mk/");
  assert.equal(items[0].href, "/mk/");
  assert.equal(items[1].href, null);
  assert.equal(items[1].isGroup, true);
  assert.equal(items[1].children[0].href, "/mk/stanbeni/");
  assert.equal(items[3].href, "https://example.com/x");
  assert.equal(items[3].external, true);
  const div = items[1].children[2];
  assert.equal(div.href, null);
  assert.equal(div.divider, true);
  assert.equal(div.isGroup, false);
});

test("navItems picks the language label", () => {
  const mk = navItems(links, "mk", "/mk/");
  const en = navItems(links, "en", "/en/");
  assert.equal(en[1].label, "Stay EN");
  assert.equal(mk[1].label, "Stay");
  assert.equal(mk[1].children[0].label, "Станбени");
  assert.equal(en[1].children[0].label, "Stanbeni");
});

test("navItems marks the current page and opens its parent", () => {
  for (const url of ["/mk/stanbeni/index.html", "/mk/stanbeni/", "/mk/stanbeni"]) {
    const items = navItems(links, "mk", url);
    assert.equal(items[1].children[0].current, true, url);
    assert.equal(items[1].open, true, url);
    assert.equal(items[1].current, false);
    assert.equal(items[2].open, false, url);
    assert.equal(items[0].current, false, url);
  }
});

test("navItems home link is current only on home", () => {
  assert.equal(navItems(links, "mk", "/mk/")[0].current, true);
  assert.equal(navItems(links, "mk", "/mk/index.html")[0].current, true);
  assert.equal(navItems(links, "mk", "/mk/stanbeni/")[0].current, false);
});

test("navItems keeps children order and skips nothing", () => {
  const kids = navItems(links, "mk", "/mk/")[1].children;
  assert.deepEqual(kids.map((k) => k.href), ["/mk/stanbeni/", "/mk/b/", null]);
});

test("navItems tolerates missing input", () => {
  assert.deepEqual(navItems(undefined, "mk", "/mk/"), []);
  assert.equal(navItems([{ type: "page", label: "x", url: "/x/" }], "mk", undefined)[0].current, false);
});

test("unresolved page link has no href and is never current", () => {
  const items = navItems(
    [{ type: "group", label: "G", children: [{ type: "page", label: "P", url: "" }] }],
    "mk",
    "/mk/",
  );
  assert.equal(items[0].children[0].href, null);
  assert.equal(items[0].children[0].current, false);
  assert.equal(items[0].open, false);
});

test("a current parent with children is open", () => {
  const items = navItems(
    [{ type: "page", label: "P", url: "/p/", children: [{ type: "page", label: "C", url: "/c/" }] },
     { type: "page", label: "Q", url: "/q/" }],
    "mk",
    "/mk/p/",
  );
  assert.equal(items[0].current, true);
  assert.equal(items[0].open, true);
  assert.equal(items[1].open, false);
});

test("openCurrent false starts every parent closed but keeps the trail", () => {
  const items = navItems(links, "mk", "/mk/stanbeni/", { openCurrent: false });
  assert.equal(items[1].open, false);
  assert.equal(items[1].trail, true);
  assert.equal(items[1].children[0].current, true);
  assert.equal(items[1].children[0].trail, true);
  assert.equal(items[2].trail, false);
  const own = navItems(
    [{ type: "page", label: "P", url: "/p/", children: [{ type: "page", label: "C", url: "/c/" }] }],
    "mk", "/mk/p/", { openCurrent: false },
  );
  assert.equal(own[0].current, true);
  assert.equal(own[0].open, false);
});

test("openCurrent defaults to true", () => {
  assert.equal(navItems(links, "mk", "/mk/stanbeni/", {}).at(1).open, true);
  assert.equal(navItems(links, "mk", "/mk/stanbeni/", { openCurrent: true })[1].open, true);
});
