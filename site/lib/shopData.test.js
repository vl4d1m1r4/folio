import { test } from "node:test";
import assert from "node:assert/strict";
import { bookingUrls, jsonScript, productBuyData, regionNames, shopStrings, staffNames } from "./shopData.js";

test("shopStrings keeps only the shop keys", () => {
  assert.deepEqual(
    shopStrings({
      cart_title: "Cart",
      checkout_title: "Checkout",
      order_title: "Order",
      shop_error_generic: "Oops",
      product_sold_out: "Sold out",
      product_choose_options: "Choose",
      product_back: "Back",
      booking_book: "Book",
      contact_title: "Contact",
    }),
    {
      cart_title: "Cart",
      checkout_title: "Checkout",
      order_title: "Order",
      shop_error_generic: "Oops",
      product_sold_out: "Sold out",
      product_choose_options: "Choose",
      booking_book: "Book",
    },
  );
  assert.deepEqual(shopStrings(undefined), {});
});

test("jsonScript cannot close its script tag", () => {
  const s = jsonScript({ t: "</script><b>&\u2028" });
  assert.ok(!s.includes("<") && !s.includes(">") && !s.includes("&"));
  assert.ok(!s.includes("\u2028"));
  assert.deepEqual(JSON.parse(s), { t: "</script><b>&\u2028" });
});

test("productBuyData keeps options and variant prices only", () => {
  const data = productBuyData({
    title: "Tee",
    options: [{ key: "size", name: "Size", values: [{ key: "s", label: "S", extra: 1 }] }],
    variants: [
      { id: 4, sku: "X", price_minor: 1000, sale_price_minor: null, vat_rate_bp: 1800, value_keys: ["s"] },
    ],
  });
  assert.deepEqual(data, {
    options: [{ key: "size", name: "Size", values: [{ key: "s", label: "S" }] }],
    variants: [{ id: 4, value_keys: ["s"], price_minor: 1000, sale_price_minor: null }],
  });
});

test("regionNames: country names by code in the build's language", () => {
  const mk = regionNames("mk");
  assert.equal(mk.MK, "Северна Македонија");
  assert.equal(mk.DE, "Германија");
  assert.ok(Object.keys(mk).length > 200);
  assert.ok(!("ZZ" in mk) && !("AA" in mk));
  assert.deepEqual(regionNames("not a locale!"), {});
});

test("staffNames maps calendar ids to public names", () => {
  assert.deepEqual(
    staffNames([
      { id: 1, calendar_id: 4, name: "Ana" },
      { id: 2, calendar_id: null, name: "No calendar" },
      { id: 3, calendar_id: 5, name: "" },
    ]),
    { 4: "Ana" },
  );
  assert.deepEqual(staffNames(undefined), {});
});

test("bookingUrls maps bookable product ids to their pages", () => {
  assert.deepEqual(
    bookingUrls(
      [
        { id: 3, slug: "session", booking: { duration_min: 50 } },
        { id: 4, slug: "shirt", booking: null },
        { id: 5, slug: "short", booking: { duration_min: 30 } },
      ],
      "mk",
    ),
    { 3: "/mk/products/session.html", 5: "/mk/products/short.html" },
  );
  assert.deepEqual(bookingUrls(undefined, "en"), {});
});
