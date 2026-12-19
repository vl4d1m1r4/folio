import { test } from "node:test";
import assert from "node:assert/strict";
import { formatPrice, productPrice } from "./price.js";

test("formatPrice drops zero decimals", () => {
  assert.equal(
    formatPrice(120000, "MKD", "en"),
    new Intl.NumberFormat("en", { style: "currency", currency: "MKD", minimumFractionDigits: 0, maximumFractionDigits: 0 }).format(1200),
  );
});
test("formatPrice keeps cents", () => {
  assert.equal(formatPrice(1999, "EUR", "en"), "€19.99");
});
test("productPrice single sale variant shows regular", () => {
  assert.deepEqual(
    productPrice({ price_min_minor: 110000, price_max_minor: 110000, regular_min_minor: 130000, on_sale: true }, "EUR", "en"),
    { current: "€1,100", regular: "€1,300", from: false },
  );
});
test("productPrice range has no regular", () => {
  const p = productPrice({ price_min_minor: 1000, price_max_minor: 2000, regular_min_minor: 1000, on_sale: true }, "EUR", "en");
  assert.equal(p.regular, null);
  assert.equal(p.from, true);
});
