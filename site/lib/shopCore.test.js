import { test } from "node:test";
import assert from "node:assert/strict";
import {
  createSequencer,
  findVariant,
  optionStates,
  formatMoney,
  replaceNumber,
  zoneFor,
  checkoutTotals,
  regionName,
  keepCountry,
  lineKey,
  bookingSummary,
  checkoutFields,
  orderPayBy,
  awaitsTransfer,
  buildPayForm,
  awaitsCard,
} from "../src/site-assets/shop-core.js";
import { formatPrice, moneyFormat } from "./price.js";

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
  // Selection order does not matter: options give the order.
  assert.equal(findVariant(VARIANTS, { colour: "red", size: "s" }, OPTIONS), VARIANTS[0]);
});

test("findVariant: no fallback to the first variant for a product with options", () => {
  assert.equal(findVariant(VARIANTS, {}, OPTIONS), null);
  // Several option-less variants are ambiguous only with options missing.
  assert.equal(findVariant(VARIANTS, { size: "s", colour: "red" }), null);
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

test("formatMoney with the build's moneyFormat matches formatPrice", () => {
  for (const lang of ["mk", "en", "de", "sq", "sr"]) {
    for (const cur of ["MKD", "EUR"]) {
      const fmt = moneyFormat(cur, lang);
      for (const minor of [0, 5, 120000, 2151000, 123456789, 1999]) {
        assert.equal(
          formatMoney(minor, cur, "xx-no-such-locale", fmt),
          formatPrice(minor, cur, lang),
          `${lang} ${cur} ${minor}`,
        );
      }
    }
  }
});

test("moneyFormat for mk is 21.510 ден.", () => {
  assert.equal(formatMoney(2151000, "MKD", "en", moneyFormat("MKD", "mk")), "21.510\u00a0ден.");
});

test("replaceNumber fills {number}", () => {
  assert.equal(replaceNumber("Order #{number}", 1001), "Order #1001");
  assert.equal(replaceNumber("No placeholder", 5), "No placeholder");
});

test("createSequencer: a GET that started before an add is dropped", () => {
  const seq = createSequencer();
  const get = seq.begin(); // page-load GET
  const add = seq.begin(true); // Add to cart, answered first
  assert.equal(seq.end(add, true), true);
  assert.equal(seq.end(get), false);
});

test("createSequencer: a GET answered while a write is in flight is dropped", () => {
  const seq = createSequencer();
  const patch = seq.begin(true);
  const get = seq.begin(); // e.g. pageshow refresh, served before the PATCH
  assert.equal(seq.end(get), false);
  assert.equal(seq.end(patch, true), true); // the write still applies
});

test("createSequencer: an older write loses to a later one; reads apply once", () => {
  const seq = createSequencer();
  const w1 = seq.begin(true);
  const w2 = seq.begin(true);
  assert.equal(seq.end(w2, true), true);
  assert.equal(seq.end(w1, true), false);
  const r1 = seq.begin();
  const r2 = seq.begin();
  assert.equal(seq.end(r2), true);
  assert.equal(seq.end(r1), false);
});

test("createSequencer: overlapping writes where the later one fails ask for a reload", () => {
  const seq = createSequencer();
  const w1 = seq.begin(true);
  const w2 = seq.begin(true);
  assert.equal(seq.end(w2, true, true), false); // later write fails
  assert.equal(seq.stale(), false); // w1 still in flight
  assert.equal(seq.end(w1, true), false); // older response is dropped
  assert.equal(seq.stale(), true); // nothing newer applied: reload
  const get = seq.begin();
  assert.equal(seq.end(get), true);
  assert.equal(seq.stale(), false);
});

test("createSequencer: an applied write leaves nothing stale", () => {
  const seq = createSequencer();
  const w = seq.begin(true);
  assert.equal(seq.end(w, true), true);
  assert.equal(seq.stale(), false);
});

// Task 5's numbers: one line of 360000, a 15000 flat rate, free over 300000.
const CART = { currency: "MKD", count: 2, subtotal_minor: 360000, items: [] };
const ZONES = [
  { id: 1, name: "North Macedonia", countries: ["MK"], rate_minor: 15000, free_over_minor: null },
  { id: 2, name: "Region", countries: ["RS", "MK", "AL"], rate_minor: 40000, free_over_minor: 300000 },
];

test("zoneFor: the first zone that lists the country, or null", () => {
  assert.equal(zoneFor(ZONES, "MK").id, 1);
  assert.equal(zoneFor(ZONES, "AL").id, 2);
  assert.equal(zoneFor(ZONES, "DE"), null);
  assert.equal(zoneFor(null, "MK"), null);
});

test("checkoutTotals: flat rate is added to the subtotal", () => {
  assert.deepEqual(checkoutTotals(CART, { rate_minor: 15000, free_over_minor: null }), {
    subtotal_minor: 360000,
    shipping_minor: 15000,
    total_minor: 375000,
  });
});

test("checkoutTotals: free at or over the threshold", () => {
  assert.deepEqual(checkoutTotals(CART, { rate_minor: 15000, free_over_minor: 300000 }), {
    subtotal_minor: 360000,
    shipping_minor: 0,
    total_minor: 360000,
  });
  assert.equal(checkoutTotals(CART, { rate_minor: 15000, free_over_minor: 360000 }).shipping_minor, 0);
  assert.equal(checkoutTotals(CART, { rate_minor: 15000, free_over_minor: 360001 }).shipping_minor, 15000);
});

test("checkoutTotals: no zone means no shipping figure and total = subtotal", () => {
  assert.deepEqual(checkoutTotals(CART, null), {
    subtotal_minor: 360000,
    shipping_minor: null,
    total_minor: 360000,
  });
  assert.deepEqual(checkoutTotals(null, null), {
    subtotal_minor: 0,
    shipping_minor: null,
    total_minor: 0,
  });
});

// After cart_changed the checkout re-fetches the zones: the expected total
// must follow the new rate / threshold, not the ones loaded with the page.
test("checkoutTotals: refreshed zones change the expected total", () => {
  const before = [{ id: 1, countries: ["MK"], rate_minor: 15000, free_over_minor: null }];
  const rateUp = [{ id: 1, countries: ["MK"], rate_minor: 25000, free_over_minor: null }];
  const freeNow = [{ id: 1, countries: ["MK"], rate_minor: 15000, free_over_minor: 300000 }];
  const freeGone = [{ id: 1, countries: ["MK"], rate_minor: 15000, free_over_minor: 400000 }];
  assert.equal(checkoutTotals(CART, zoneFor(before, "MK")).total_minor, 375000);
  assert.equal(checkoutTotals(CART, zoneFor(rateUp, "MK")).total_minor, 385000);
  assert.equal(checkoutTotals(CART, zoneFor(freeNow, "MK")).total_minor, 360000);
  assert.equal(checkoutTotals(CART, zoneFor(freeGone, "MK")).total_minor, 375000);
});

test("keepCountry: the current country while still offered; none once it is gone", () => {
  assert.equal(keepCountry(["MK", "AL"], "AL"), "AL");
  assert.equal(keepCountry(["MK", "AL"], "RS"), "");
  assert.equal(keepCountry(["MK"], ""), "MK");
  assert.equal(keepCountry([], "MK"), "");
  assert.equal(keepCountry(null, "MK"), "");
});

test("regionName: localised country name, code as fallback", () => {
  assert.equal(regionName("MK", "en"), "North Macedonia");
  assert.equal(regionName("DE", "de"), "Deutschland");
  assert.equal(regionName("MK", "not a locale!"), "North Macedonia");
});

const BOOKING_ITEM = {
  line_id: 7,
  variant_id: 3,
  title: "Therapy session",
  booking: {
    calendar_id: 4,
    start_utc: "2026-12-15T12:30:00Z",
    end_utc: "2026-12-15T13:00:00Z",
    calendar_tz: "Europe/Skopje",
    buyer_tz: "Europe/Skopje",
    expires_at: "2026-12-15T10:10:00Z",
    live: true,
  },
};

test("lineKey keys booking lines by line and the rest by variant", () => {
  assert.equal(lineKey(BOOKING_ITEM), "l7");
  assert.equal(lineKey({ line_id: 8, variant_id: 3, booking: null }), "v3");
  assert.equal(lineKey({ line_id: 8, variant_id: 3 }), "v3");
});

test("bookingSummary formats the appointment in the buyer's zone", () => {
  const s = bookingSummary(BOOKING_ITEM, { 4: "Ana" }, "mk");
  assert.equal(s.title, "Therapy session");
  assert.equal(s.person, "Ana");
  assert.equal(s.date, "15.12.2026");
  assert.equal(s.time, "13:30–14:00");
  assert.equal(s.zone, "Europe/Skopje");
  assert.equal(s.expires, "11:10");
});

test("bookingSummary: zone fallbacks, no person, expiry only while live", () => {
  const b = { ...BOOKING_ITEM.booking, buyer_tz: "", live: false };
  const s = bookingSummary({ ...BOOKING_ITEM, booking: b }, {}, "en", "America/New_York");
  assert.equal(s.person, "");
  assert.equal(s.time, "07:30–08:00");
  assert.equal(s.zone, "America/New_York");
  assert.equal(s.expires, "");
  const c = bookingSummary({ ...BOOKING_ITEM, booking: b }, null, "en");
  assert.equal(c.zone, "Europe/Skopje");
  assert.equal(c.time, "13:30–14:00");
});

test("bookingSummary builds dd.mm.yyyy and HH:MM whatever the locale", () => {
  for (const lang of ["en", "en-US", "de", "not a locale!"]) {
    const s = bookingSummary(BOOKING_ITEM, {}, lang);
    assert.equal(s.date, "15.12.2026", lang);
    assert.equal(s.time, "13:30–14:00", lang);
  }
  // Midnight is 00, not 24.
  const late = { ...BOOKING_ITEM.booking, start_utc: "2026-12-15T22:30:00Z", end_utc: "2026-12-15T23:00:00Z" };
  const s = bookingSummary({ ...BOOKING_ITEM, booking: late }, {}, "en");
  assert.equal(s.date, "15.12.2026");
  assert.equal(s.time, "23:30–00:00");
});

test("checkoutFields: the address only when the order ships", () => {
  assert.deepEqual(checkoutFields(false), ["name", "email", "phone"]);
  assert.deepEqual(checkoutFields(true), ["name", "email", "phone", "line1", "city", "postal_code", "country"]);
});

const BOOK_LINE = { line_id: 9, variant_id: 5, line_total_minor: 150000, booking: BOOKING_ITEM.booking };
const SHIP_LINE = { line_id: 10, variant_id: 6, line_total_minor: 200000, booking: null };

test("checkoutTotals: a booking-only cart has no shipping and needs no zone", () => {
  const cart = { subtotal_minor: 150000, items: [BOOK_LINE] };
  const zero = { subtotal_minor: 150000, shipping_minor: 0, total_minor: 150000 };
  assert.deepEqual(checkoutTotals(cart, null), zero);
  assert.deepEqual(checkoutTotals(cart, { rate_minor: 15000, free_over_minor: null }), zero);
});

// Commerce applies the free-over threshold to the shipped lines only: a
// booking line must not push a mixed cart over it.
test("checkoutTotals: a mixed cart ships on its non-booking lines only", () => {
  const cart = { subtotal_minor: 350000, items: [BOOK_LINE, SHIP_LINE] };
  assert.deepEqual(checkoutTotals(cart, { rate_minor: 15000, free_over_minor: 300000 }), {
    subtotal_minor: 350000,
    shipping_minor: 15000,
    total_minor: 365000,
  });
  assert.equal(checkoutTotals(cart, { rate_minor: 15000, free_over_minor: 200000 }).shipping_minor, 0);
  assert.equal(checkoutTotals(cart, null).shipping_minor, null);
});

const ORDER = {
  status: "awaiting_fulfillment",
  payment_method: "bank_transfer",
  paid_at: null,
  lines: [
    { title: "Shirt", appointment: null },
    {
      title: "Session",
      appointment: { buyer_tz: "Europe/Skopje", calendar_tz: "Europe/Skopje", pay_by: "2026-12-03T09:00:00Z" },
    },
    {
      title: "Session 2",
      appointment: { buyer_tz: "America/New_York", calendar_tz: "Europe/Skopje", pay_by: "2026-12-02T15:00:00Z" },
    },
  ],
};

test("orderPayBy: the earliest pay-by in that line's buyer zone", () => {
  assert.deepEqual(orderPayBy(ORDER), { date: "02.12.2026", time: "10:00", zone: "America/New_York" });
  const one = { ...ORDER, lines: ORDER.lines.slice(0, 2) };
  assert.deepEqual(orderPayBy(one), { date: "03.12.2026", time: "10:00", zone: "Europe/Skopje" });
});

test("orderPayBy: null once paid, cancelled, not a bank transfer or without a pay-by", () => {
  assert.equal(orderPayBy({ ...ORDER, paid_at: "2026-12-01T10:00:00Z" }), null);
  assert.equal(orderPayBy({ ...ORDER, status: "cancelled" }), null);
  assert.equal(orderPayBy({ ...ORDER, payment_method: "cod" }), null);
  assert.equal(orderPayBy({ ...ORDER, lines: ORDER.lines.slice(0, 1) }), null);
  assert.equal(orderPayBy(null), null);
});

test("awaitsTransfer: an unpaid, open bank-transfer order", () => {
  assert.equal(awaitsTransfer(ORDER), true);
  assert.equal(awaitsTransfer({ ...ORDER, lines: [] }), true);
  assert.equal(awaitsTransfer({ ...ORDER, paid_at: "2026-12-01T10:00:00Z" }), false);
  assert.equal(awaitsTransfer({ ...ORDER, status: "cancelled" }), false);
  assert.equal(awaitsTransfer({ ...ORDER, payment_method: "cod" }), false);
  assert.equal(awaitsTransfer(undefined), false);
});

test("buildPayForm returns the action and string field pairs", () => {
  const f = buildPayForm({ url: "https://pay.example/x", fields: { A: "1", B: '"><script>', C: 5 } });
  assert.equal(f.action, "https://pay.example/x");
  assert.deepEqual(f.fields, [["A", "1"], ["B", '"><script>'], ["C", "5"]]);
  assert.equal(buildPayForm({ url: "/shop/pay/mock", fields: {} }).action, "/shop/pay/mock");
  for (const url of ["javascript:alert(1)", "//evil.example", "", undefined, "data:text/html,x"]) {
    assert.throws(() => buildPayForm({ url, fields: {} }), /invalid payment url/);
  }
});

test("awaitsCard: unpaid card order before pay_by only", () => {
  const now = Date.parse("2026-12-17T12:00:00Z");
  const o = { payment_method: "card", status: "awaiting_fulfillment", paid_at: null, pay_by: "2026-12-17T12:30:00Z" };
  assert.equal(awaitsCard(o, now), true);
  assert.equal(awaitsCard({ ...o, pay_by: "2026-12-17T11:59:00Z" }, now), false);
  assert.equal(awaitsCard({ ...o, pay_by: null }, now), false);
  assert.equal(awaitsCard({ ...o, paid_at: "2026-12-17T12:01:00Z" }, now), false);
  assert.equal(awaitsCard({ ...o, status: "cancelled" }, now), false);
  assert.equal(awaitsCard({ ...o, payment_method: "cod" }, now), false);
  assert.equal(awaitsCard(null, now), false);
});
