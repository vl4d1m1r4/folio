/**
 * booking-core.js — pure helpers for the booking block (no DOM).
 * Imported by booking.js in the browser and by site/lib/bookingCore.test.js.
 * Dates are local calendar dates ("2026-12-16") and months ("2026-12"); the
 * arithmetic runs in UTC so the browser's own zone never shifts a date.
 */

const pad = (n) => String(n).padStart(2, "0");

function parseDate(date) {
  const [y, m, d] = String(date).split("-").map(Number);
  return new Date(Date.UTC(y, m - 1, d));
}

function formatDate(dt) {
  return `${dt.getUTCFullYear()}-${pad(dt.getUTCMonth() + 1)}-${pad(dt.getUTCDate())}`;
}

/** The month ("2026-12") of a date ("2026-12-16"). */
export function monthOf(date) {
  return String(date).slice(0, 7);
}

/** date + n days. */
export function addDays(date, n) {
  const dt = parseDate(date);
  dt.setUTCDate(dt.getUTCDate() + n);
  return formatDate(dt);
}

/** "2026-12", 1 → "2027-01". */
export function shiftMonth(month, delta) {
  const [y, m] = String(month).split("-").map(Number);
  const dt = new Date(Date.UTC(y, m - 1 + delta, 1));
  return `${dt.getUTCFullYear()}-${pad(dt.getUTCMonth() + 1)}`;
}

/**
 * The weeks of a month, Monday first; each cell is {date} with date null
 * outside the month. Only the weeks the month touches are returned.
 */
export function monthGrid(month) {
  const first = parseDate(`${month}-01`);
  const lead = (first.getUTCDay() + 6) % 7; // Monday = 0
  const days = new Date(Date.UTC(first.getUTCFullYear(), first.getUTCMonth() + 1, 0)).getUTCDate();
  const cells = [];
  for (let i = 0; i < lead; i++) cells.push({ date: null });
  for (let d = 1; d <= days; d++) cells.push({ date: `${month}-${pad(d)}` });
  while (cells.length % 7) cells.push({ date: null });
  const weeks = [];
  for (let i = 0; i < cells.length; i += 7) weeks.push(cells.slice(i, i + 7));
  return weeks;
}

/**
 * The slots by the server's daypart, each list in the server's order. A
 * daypart the client does not know falls into "morning" rather than vanish.
 */
export function groupByDaypart(slots) {
  const out = { morning: [], afternoon: [], evening: [] };
  for (const s of slots || []) (out[s.daypart] ?? out.morning).push(s);
  return out;
}

/**
 * "13:30–14:00"; " (+01:00)" is added when another slot in `slots` starts at
 * the same local time (the hour repeated when clocks go back).
 */
export function slotLabel(slot, slots = []) {
  const label = `${slot.local_start}–${slot.local_end}`;
  const repeated = (slots || []).some(
    (s) => s !== slot && s.start_utc !== slot.start_utc && s.local_start === slot.local_start,
  );
  return repeated ? `${label} (${slot.offset})` : label;
}

/** The appointment price: the service's price plus the person's fee. */
export function totalPrice(base, fee) {
  return (base || 0) + (fee || 0);
}

/** Whether the browser (or Node) knows `zone` as an IANA time zone. */
export function validZone(zone) {
  if (!zone || typeof zone !== "string" || zone === "Local") return false;
  try {
    new Intl.DateTimeFormat("en", { timeZone: zone });
    return true;
  } catch {
    return false;
  }
}

/** A valid saved IANA zone, else the fallback. */
export function initialZone(saved, fallback) {
  return validZone(saved) ? saved : fallback;
}

/**
 * The selected start after `start` on calendar `cal` was held: cleared when
 * it is still the held one (a second Book must not send it again), else the
 * buyer's newer choice.
 */
export function selectionAfterHold(state, cal, start) {
  return state.calendar === cal && state.selected === start ? null : state.selected;
}
