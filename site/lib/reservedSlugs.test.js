import { test } from "node:test";
import assert from "node:assert/strict";
import { isReservedPageSlug, isReservedItemSlug, dropReserved } from "./reservedSlugs.js";

test("built-in page addresses are reserved for custom pages", () => {
  for (const s of ["articles", "contact", "unsubscribe", "products", "search", "Products", "/products/", "", "index"])
    assert.equal(isReservedPageSlug(s), true, s);
  for (const s of ["shop", "about", "products-sale"])
    assert.equal(isReservedPageSlug(s), false, s);
});

test("index is reserved for articles and products", () => {
  assert.equal(isReservedItemSlug("index"), true);
  assert.equal(isReservedItemSlug("Index"), true);
  assert.equal(isReservedItemSlug("products"), false);
});

test("dropReserved removes colliding items and reports them", () => {
  const warned = [];
  const kept = dropReserved(
    [{ slug: "shop" }, { slug: "products" }],
    isReservedPageSlug,
    (item) => warned.push(item.slug),
  );
  assert.deepEqual(kept, [{ slug: "shop" }]);
  assert.deepEqual(warned, ["products"]);
});
