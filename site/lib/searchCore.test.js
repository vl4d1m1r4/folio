import { test } from "node:test";
import assert from "node:assert/strict";
import {
  skeleton,
  queryWords,
  search,
  resultCategories,
} from "../src/site-assets/search-core.js";
import { searchIndex, SEARCH_CARD_PRODUCT } from "./searchIndex.js";
import { productPrice } from "./price.js";

test("skeleton: Cyrillic, Latin, accents and digraphs meet", () => {
  for (const s of ["Кауч", "kauč", "KAUCH", "kauc"]) assert.equal(skeleton(s), "kauc");
  assert.equal(skeleton("Шкаф"), skeleton("skaf"));
  assert.equal(skeleton("Шкаф"), skeleton("shkaf"));
  assert.equal(skeleton("Ѓубре Љубов Њива Ќе Џеб Ѕвезда"), "gubre lubov niva ke zeb zvezda");
  assert.equal(skeleton("gjubre ljubov njiva kje"), "gubre lubov niva ke");
  assert.equal(skeleton("  Клуб-маса, 115×75цм!  "), "klub masa 115 75cm");
  assert.equal(skeleton(null), "");
});

test("queryWords drops duplicates and empty words", () => {
  assert.deepEqual(queryWords(" маса  masa  бари "), ["masa", "bari"]);
  // Five letters or more drop a final vowel: singular finds plural.
  assert.deepEqual(queryWords("столица столици кревет"), ["stolic", "krevet"]);
  assert.deepEqual(queryWords("  -- "), []);
});

const E = (n, extra = "", rest = {}) => ({ n, k: skeleton(`${n} ${extra}`), c: [], ...rest });

test("search: every word must match, in either script", () => {
  const entries = [E("Клуб маса Бари"), E("Трпезариска маса Рим"), E("Кауч Лука")];
  assert.deepEqual(search(entries, "маса бари").map((e) => e.n), ["Клуб маса Бари"]);
  assert.deepEqual(search(entries, "bari masa").map((e) => e.n), ["Клуб маса Бари"]);
  assert.deepEqual(search(entries, "kauc").map((e) => e.n), ["Кауч Лука"]);
  assert.deepEqual(search(entries, "столица"), []);
  assert.deepEqual(search([E("Стол Б", "Барски Столици")], "stolica bar").map((e) => e.n), ["Стол Б"]);
});

test("search: name start, then word starts, then name, then other keys", () => {
  const entries = [
    E("Комода Мара", "маси"), // only a category matches "мас"
    E("Помаса"), // "мас" in the middle of the name
    E("Клуб маса"), // a name word starts with it
    E("Маса Рим"), // the name starts with it
  ];
  assert.deepEqual(
    search(entries, "мас").map((e) => e.n),
    ["Маса Рим", "Клуб маса", "Помаса", "Комода Мара"],
  );
});

test("search: equal scores keep the catalog order; empty query lists all", () => {
  const entries = [E("Маса А"), E("Маса Б"), E("Маса В")];
  assert.deepEqual(search(entries, "маса").map((e) => e.n), ["Маса А", "Маса Б", "Маса В"]);
  assert.equal(search(entries, "").length, 3);
  assert.deepEqual(search(null, "x"), []);
});

test("search: sale and category filters", () => {
  const entries = [
    E("Маса А", "", { s: true, c: [1, 3] }),
    E("Маса Б", "", { s: false, c: [3] }),
    E("Кауч", "", { s: true, c: [2] }),
  ];
  assert.deepEqual(search(entries, "", { sale: true }).map((e) => e.n), ["Маса А", "Кауч"]);
  assert.deepEqual(search(entries, "маса", { category: "3" }).map((e) => e.n), ["Маса А", "Маса Б"]);
  assert.deepEqual(search(entries, "", { sale: true, category: 3 }).map((e) => e.n), ["Маса А"]);
  assert.equal(search(entries, "", { category: "" }).length, 3);
});

test("resultCategories counts and names the results' categories", () => {
  const results = [{ c: [1, 3] }, { c: [3] }, { c: [9] }];
  const cats = [
    { id: 1, name: "Дневна" },
    { id: 3, name: "Клуб маси" },
  ];
  assert.deepEqual(resultCategories(results, cats), [
    { id: 3, name: "Клуб маси", count: 2 },
    { id: 1, name: "Дневна", count: 1 },
  ]);
});

test("searchIndex: one entry per product, prices formatted by the build", () => {
  const products = [
    {
      id: 7,
      slug: "klub-masa",
      title: "Клуб маса",
      excerpt: "Кратко.",
      images: [{ src: "a.jpg", thumb: "a-thumb.jpg", width: 1200, height: 1200 }],
      categories: [{ id: 3, slug: "klub-masi", name: "Клуб маси" }],
      variants: [{ sku: "ED-1" }, { sku: "" }],
      price_min_minor: 1445000,
      price_max_minor: 1445000,
      regular_min_minor: 1605000,
      on_sale: true,
    },
    {
      id: 8,
      slug: "kauc",
      title: "Кауч",
      excerpt: "x ".repeat(200),
      images: [],
      categories: [],
      price_min_minor: 100,
      price_max_minor: 200,
      regular_min_minor: 100,
      on_sale: false,
      booking: { duration_min: 30 },
    },
  ];
  const idx = searchIndex(products, "mk", "MKD");
  assert.deepEqual(idx.cats, [{ id: 3, name: "Клуб маси", slug: "klub-masi" }]);
  const [a, b] = idx.items;
  assert.equal(a.u, "/mk/products/klub-masa.html");
  assert.equal(a.i, "/uploads/a-thumb.jpg");
  assert.equal(a.p, "14.450 ден.");
  assert.equal(a.r, "16.050 ден.");
  assert.equal(a.s, true);
  assert.equal(a.f, false);
  assert.deepEqual(a.c, [3]);
  assert.equal(a.k, "klub masa klub masi ed 1");
  assert.equal(a.g, "klub-masa");
  assert.deepEqual(a.im, ["a.jpg", "a-thumb.jpg", 1200, 1200]);
  assert.equal(a.sk, "ED-1"); // no options: the card shows the SKU
  assert.equal(b.im, undefined);
  assert.equal(b.sk, undefined);
  assert.equal(a.d, undefined); // no booking: no duration
  assert.equal(b.d, 30);
  assert.equal(b.i, "");
  assert.equal(b.f, true);
  assert.equal(b.r, "");
  assert.equal(b.e, "x ".repeat(200)); // the card shows it as the list does
});

test("the search card product prices as tokens", () => {
  assert.deepEqual(productPrice(SEARCH_CARD_PRODUCT, "MKD", "mk"), {
    current: "__fprice__",
    regular: "__fregular__",
    from: true,
  });
});
