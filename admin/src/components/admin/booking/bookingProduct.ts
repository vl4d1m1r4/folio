import type { ProductBooking, Staff } from "../../../api/types";

export function defaultBooking(): ProductBooking {
  return {
    duration_min: 30,
    interval_min: 30,
    buffer_after_min: 0,
    choose_person: false,
    calendars: [],
  };
}

/** The customer picks a person when asked to, or when two calendars are linked. */
export function needsPersonStep(b: ProductBooking): boolean {
  return b.choose_person || b.calendars.length > 1;
}

/** Linked calendars that have no staff profile (the person step needs one each). */
export function calendarsMissingStaff(b: ProductBooking, staff: Staff[]): number[] {
  const have = new Set(staff.map((s) => s.calendar_id));
  return b.calendars.map((c) => c.calendar_id).filter((id) => !have.has(id));
}

/** Moves item `i` by `dir` places; out-of-range moves return the list as is. */
export function moveCalendar<T>(list: T[], i: number, dir: -1 | 1): T[] {
  const j = i + dir;
  if (j < 0 || j >= list.length) return list;
  const next = [...list];
  [next[i], next[j]] = [next[j], next[i]];
  return next;
}
