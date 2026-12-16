import { test } from "node:test";
import assert from "node:assert/strict";
import {
  defaultBooking,
  needsPersonStep,
  calendarsMissingStaff,
  moveCalendar,
} from "../src/components/admin/booking/bookingProduct.ts";

const staff = (calendar_id: number) => ({
  id: calendar_id,
  calendar_id,
  active: true,
  image: "",
  sort: 0,
  translations: [],
});

test("defaultBooking", () => {
  assert.deepEqual(defaultBooking(), {
    duration_min: 30,
    interval_min: 30,
    buffer_after_min: 0,
    choose_person: false,
    calendars: [],
  });
});

test("needsPersonStep", () => {
  const b = defaultBooking();
  assert.equal(needsPersonStep(b), false);
  assert.equal(needsPersonStep({ ...b, calendars: [{ calendar_id: 1, fee_minor: 0 }] }), false);
  assert.equal(needsPersonStep({ ...b, choose_person: true }), true);
  assert.equal(
    needsPersonStep({
      ...b,
      calendars: [
        { calendar_id: 1, fee_minor: 0 },
        { calendar_id: 2, fee_minor: 0 },
      ],
    }),
    true,
  );
});

test("calendarsMissingStaff", () => {
  const b = {
    ...defaultBooking(),
    calendars: [
      { calendar_id: 1, fee_minor: 0 },
      { calendar_id: 2, fee_minor: 0 },
    ],
  };
  assert.deepEqual(calendarsMissingStaff(b, [staff(1)]), [2]);
  assert.deepEqual(calendarsMissingStaff(b, [staff(1), staff(2)]), []);
});

test("moveCalendar swaps neighbours and ignores the edges", () => {
  const cals = [1, 2, 3].map((calendar_id) => ({ calendar_id, fee_minor: 0 }));
  assert.deepEqual(moveCalendar(cals, 0, 1).map((c) => c.calendar_id), [2, 1, 3]);
  assert.deepEqual(moveCalendar(cals, 0, -1).map((c) => c.calendar_id), [1, 2, 3]);
  assert.deepEqual(moveCalendar(cals, 2, 1).map((c) => c.calendar_id), [1, 2, 3]);
});
