import { test } from "node:test";
import assert from "node:assert/strict";
import {
  addDays,
  groupByDaypart,
  initialZone,
  monthGrid,
  monthOf,
  selectionAfterHold,
  shiftMonth,
  slotLabel,
  totalPrice,
} from "../src/site-assets/booking-core.js";
import { bookingData, calendarNames } from "./shopData.js";

test("monthGrid: Monday-first weeks with null padding", () => {
  const g = monthGrid("2026-12");
  assert.equal(g.length, 5);
  assert.deepEqual(
    g[0].map((c) => c.date),
    [null, "2026-12-01", "2026-12-02", "2026-12-03", "2026-12-04", "2026-12-05", "2026-12-06"],
  );
  assert.deepEqual(
    g[4].map((c) => c.date),
    ["2026-12-28", "2026-12-29", "2026-12-30", "2026-12-31", null, null, null],
  );
  for (const w of g) assert.equal(w.length, 7);
  // February 2027 starts on a Monday: no leading padding, 4 weeks.
  const feb = monthGrid("2027-02");
  assert.equal(feb.length, 4);
  assert.equal(feb[0][0].date, "2027-02-01");
  assert.equal(feb[3][6].date, "2027-02-28");
  // Sunday the 1st: six leading blanks.
  assert.equal(monthGrid("2026-11")[0][6].date, "2026-11-01");
  assert.equal(monthGrid("2026-11").length, 6);
});

test("shiftMonth crosses years both ways", () => {
  assert.equal(shiftMonth("2026-12", 1), "2027-01");
  assert.equal(shiftMonth("2027-01", -1), "2026-12");
  assert.equal(shiftMonth("2026-05", 0), "2026-05");
  assert.equal(shiftMonth("2026-05", -17), "2024-12");
});

test("monthOf and addDays", () => {
  assert.equal(monthOf("2026-12-16"), "2026-12");
  assert.equal(addDays("2026-12-31", 1), "2027-01-01");
  assert.equal(addDays("2026-12-03", -7), "2026-11-26");
  assert.equal(addDays("2027-03-28", 1), "2027-03-29");
});

const slot = (start, local, end, daypart, offset = "+01:00") => ({
  start_utc: start,
  local_start: local,
  local_end: end,
  offset,
  daypart,
});

test("groupByDaypart keeps server order and the server's daypart", () => {
  const a = slot("2026-12-16T08:00:00Z", "09:00", "09:30", "morning");
  const b = slot("2026-12-16T12:00:00Z", "13:00", "13:30", "afternoon");
  const c = slot("2026-12-16T16:00:00Z", "17:00", "17:30", "evening");
  const d = slot("2026-12-16T16:30:00Z", "17:30", "18:00", "evening");
  const e = slot("2026-12-16T09:00:00Z", "10:00", "10:30", "morning");
  assert.deepEqual(groupByDaypart([a, b, c, d, e]), {
    morning: [a, e],
    afternoon: [b],
    evening: [c, d],
  });
  assert.deepEqual(groupByDaypart([]), { morning: [], afternoon: [], evening: [] });
  assert.deepEqual(groupByDaypart(null), { morning: [], afternoon: [], evening: [] });
});

test("slotLabel adds the offset only for a repeated local start", () => {
  const plain = slot("2026-12-16T12:30:00Z", "13:30", "14:00", "afternoon");
  assert.equal(slotLabel(plain, [plain]), "13:30–14:00");
  assert.equal(slotLabel(plain), "13:30–14:00");
  // The autumn change: 02:30 happens twice.
  const first = slot("2027-10-30T23:30:00Z", "02:30", "03:00", "morning", "+02:00");
  const second = slot("2027-10-31T00:30:00Z", "02:30", "03:00", "morning", "+01:00");
  const list = [first, second, plain];
  assert.equal(slotLabel(first, list), "02:30–03:00 (+02:00)");
  assert.equal(slotLabel(second, list), "02:30–03:00 (+01:00)");
  assert.equal(slotLabel(plain, list), "13:30–14:00");
});

test("totalPrice", () => {
  assert.equal(totalPrice(120000, 30000), 150000);
  assert.equal(totalPrice(120000, 0), 120000);
  assert.equal(totalPrice(120000, undefined), 120000);
});

test("initialZone: a valid saved zone, else the fallback", () => {
  assert.equal(initialZone("Mars/Base", "Europe/Skopje"), "Europe/Skopje");
  assert.equal(initialZone("America/New_York", "Europe/Skopje"), "America/New_York");
  assert.equal(initialZone("", "Europe/Skopje"), "Europe/Skopje");
  assert.equal(initialZone(null, undefined), undefined);
  assert.equal(initialZone("Local", "Europe/Skopje"), "Europe/Skopje");
});

test("bookingData: base price, people and the single calendar's fee", () => {
  const variants = [{ id: 7, price_minor: 150000, sale_price_minor: 120000, value_keys: [] }];
  const people = [
    { calendar_id: 3, staff_id: 1, name: "A", description: "x", image: null, fee_minor: 30000 },
    { calendar_id: 4, staff_id: 2, name: "B", description: "", image: null, fee_minor: 0 },
  ];
  assert.deepEqual(
    bookingData({
      id: 9,
      variants,
      price_min_minor: 120000,
      booking: { duration_min: 50, choose_person: true, people },
    }),
    {
      product: 9,
      duration_min: 50,
      choose_person: true,
      calendar_id: null,
      people: [
        { calendar_id: 3, name: "A", fee_minor: 30000 },
        { calendar_id: 4, name: "B", fee_minor: 0 },
      ],
      base_minor: 120000,
      fee_minor: 0,
    },
  );
  // Without the person step the summary price already includes the fee.
  const single = bookingData({
    id: 9,
    variants,
    price_min_minor: 125000,
    booking: { duration_min: 30, choose_person: false, calendar_id: 5, people: [] },
  });
  assert.equal(single.calendar_id, 5);
  assert.equal(single.base_minor, 120000);
  assert.equal(single.fee_minor, 5000);
  assert.equal(bookingData({ id: 1, variants: [] , booking: null }), null);
});

test("calendarNames: Monday-first weekdays and month names in lang", () => {
  const en = calendarNames("en");
  assert.equal(en.months[11], "December");
  assert.equal(en.weekdays[0], "Mon");
  assert.equal(en.weekdays_long[6], "Sunday");
  assert.equal(calendarNames("not a locale!").months[0], "January");
});

test("selectionAfterHold: the held time is no longer selected", () => {
  assert.equal(selectionAfterHold({ calendar: 1, selected: "a" }, 1, "a"), null);
  // The buyer moved on while the hold was in flight: keep their new choice.
  assert.equal(selectionAfterHold({ calendar: 1, selected: "b" }, 1, "a"), "b");
  assert.equal(selectionAfterHold({ calendar: 2, selected: "a" }, 1, "a"), "a");
  assert.equal(selectionAfterHold({ calendar: 1, selected: null }, 1, "a"), null);
});
