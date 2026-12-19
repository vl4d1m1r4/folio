import { test } from "node:test";
import assert from "node:assert/strict";
import {
  appointmentActions,
  formatInstant,
  formatSlot,
  localDate,
  monthGrid,
  personName,
} from "../src/components/admin/booking/appointments.ts";

test("appointmentActions: pending and confirmed can be moved, cancelled, completed", () => {
  for (const status of ["pending", "confirmed"]) {
    assert.deepEqual(appointmentActions({ status }), ["move", "cancel", "complete"]);
  }
});

test("appointmentActions: final and held statuses allow nothing", () => {
  for (const status of ["cancelled", "expired", "completed", "held"]) {
    assert.deepEqual(appointmentActions({ status }), []);
  }
});

test("formatSlot: dd.mm.yyyy HH:MM–HH:MM in the calendar zone", () => {
  assert.equal(
    formatSlot("2026-12-15T12:30:00Z", "2026-12-15T13:00:00Z", "Europe/Skopje"),
    "15.12.2026 13:30–14:00",
  );
  // summer time (UTC+2), and midnight is 00, not 24
  assert.equal(
    formatSlot("2027-06-30T22:00:00Z", "2027-06-30T22:50:00Z", "Europe/Skopje"),
    "01.07.2027 00:00–00:50",
  );
});

test("localDate: the date of an instant in a zone", () => {
  assert.equal(localDate(new Date("2026-12-15T23:30:00Z"), "Europe/Skopje"), "2026-12-16");
  assert.equal(localDate(new Date("2026-12-15T23:30:00Z"), "UTC"), "2026-12-15");
});

test("monthGrid: Monday-first weeks with blanks around the month", () => {
  const g = monthGrid(2026, 12); // 1 Dec 2026 is a Tuesday
  assert.equal(g.length % 7, 0);
  assert.equal(g[0], null);
  assert.equal(g[1], "2026-12-01");
  assert.equal(g.filter(Boolean).length, 31);
  assert.equal(g.filter(Boolean).at(-1), "2026-12-31");
  const feb = monthGrid(2027, 2); // 1 Feb 2027 is a Monday
  assert.equal(feb[0], "2027-02-01");
  assert.equal(feb.length, 28);
});

test("personName: staff name, then calendar name, then #id", () => {
  const staff = [
    {
      calendar_id: 1,
      translations: [
        { lang_code: "en", name: "Ana", description: "" },
        { lang_code: "mk", name: "Ана", description: "" },
      ],
    },
    { calendar_id: 4, translations: [{ lang_code: "en", name: "", description: "" }] },
  ];
  const calendars = [
    { id: 2, name: "Room B" },
    { id: 4, name: "Room D" },
  ];
  assert.equal(personName(1, staff, calendars, "mk"), "Ана");
  assert.equal(personName(1, staff, calendars, "de"), "Ana");
  assert.equal(personName(2, staff, calendars, "en"), "Room B");
  assert.equal(personName(4, staff, calendars, "en"), "Room D");
  assert.equal(personName(9, staff, calendars, "en"), "#9");
});

test("formatInstant: dd.mm.yyyy HH:MM in the zone", () => {
  assert.equal(formatInstant("2026-12-17T08:05:00Z", "Europe/Skopje"), "17.12.2026 09:05");
});
