import { test } from "node:test";
import assert from "node:assert/strict";
import {
  findVariant,
  optionStates,
  formatMoney,
  replaceNumber,
} from "../src/site-assets/shop-core.js";
import { formatPrice } from "./price.js";

const OPTIONS = [
  {
    key: "size",
    name: "Size",
    values: [
      { key: "s", label: "S" },
      { key: "m", label: "M" },
    ],
  },
  {
    key: "colour",
    name: "Colour",
    values: [
      { key: "red", label: "Red" },
      { key: "blue", label: "Blue" },
    ],
  },
];
// S·Red, S·Blue and M·Red only (M·Blue is disabled, so absent).
const VARIANTS = [
  { id: 1, value_keys: ["s", "red"] },
  { id: 2, value_keys: ["s", "blue"] },
  { id: 3, value_keys: ["m", "red"] },
];

test("findVariant: a product without options returns its single variant", () => {
  const only = { id: 9, value_keys: [] };
  assert.equal(findVariant([only], {}), only);
  assert.equal(findVariant([only], {}, []), only);
});

test("findVariant: a complete selection matches its variant", () => {
  assert.equal(findVariant(VARIANTS, { size: "s", colour: "blue" }, OPTIONS), VARIANTS[1]);
  assert.equal(findVariant(VARIANTS, { size: "m", colour: "red" }, OPTIONS), VARIANTS[2]);
  // Selection order does not matter when the options are given.
  assert.equal(findVariant(VARIANTS, { colour: "red", size: "s" }, OPTIONS), VARIANTS[0]);
  // Without options the selection is read in its own order.
  assert.equal(findVariant(VARIANTS, { size: "s", colour: "red" }), VARIANTS[0]);
});

test("findVariant: a partial selection is null", () => {
  assert.equal(findVariant(VARIANTS, { size: "s" }, OPTIONS), null);
  assert.equal(findVariant(VARIANTS, {}, OPTIONS), null);
});

test("findVariant: a disabled (absent) combination is null", () => {
  assert.equal(findVariant(VARIANTS, { size: "m", colour: "blue" }, OPTIONS), null);
});

test("optionStates: none, soldout and available", () => {
  const stock = {
    1: { available: true, qty: null },
    2: { available: true, qty: 4 },
    3: { available: false, qty: 0 },
  };
  const st = optionStates(OPTIONS, VARIANTS, { size: "m" }, stock);
  assert.deepEqual(st.colour, { red: "soldout", blue: "none" });
  // The size option itself ignores its own selection.
  assert.deepEqual(st.size, { s: "available", m: "soldout" });
});

test("optionStates: no selection and unknown stock count as available", () => {
  const st = optionStates(OPTIONS, VARIANTS, {}, {});
  assert.deepEqual(st, {
    size: { s: "available", m: "available" },
    colour: { red: "available", blue: "available" },
  });
});

test("formatMoney matches formatPrice", () => {
  for (const [minor, cur, lang] of [
    [120000, "MKD", "en"],
    [1999, "EUR", "en"],
    [120000, "MKD", "mk"],
  ]) {
    assert.equal(formatMoney(minor, cur, lang), formatPrice(minor, cur, lang));
  }
});

test("replaceNumber fills {number}", () => {
  assert.equal(replaceNumber("Order #{number}", 1001), "Order #1001");
  assert.equal(replaceNumber("No placeholder", 5), "No placeholder");
});
