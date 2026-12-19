/** Pure helpers of the admin appointment pages (tested in tests/appointments.test.ts). */

export type AppointmentAction = "move" | "cancel" | "complete";

/** What the admin may do to an appointment; mirrors commerce's movableStatuses. */
export function appointmentActions(row: { status: string }): AppointmentAction[] {
  return row.status === "pending" || row.status === "confirmed"
    ? ["move", "cancel", "complete"]
    : [];
}

/** Numeric date and time parts of an instant in an IANA zone (no locale words). */
function parts(d: Date, tz: string) {
  const out: Record<string, string> = {};
  for (const p of new Intl.DateTimeFormat("en-GB", {
    timeZone: tz,
    year: "numeric",
    month: "2-digit",
    day: "2-digit",
    hour: "2-digit",
    minute: "2-digit",
    hourCycle: "h23",
    numberingSystem: "latn",
  }).formatToParts(d)) {
    out[p.type] = p.value;
  }
  return out;
}

/** "15.12.2026 13:30–14:00": the slot's local date and times in tz. */
export function formatSlot(startUtc: string, endUtc: string, tz: string): string {
  try {
    const s = parts(new Date(startUtc), tz);
    const e = parts(new Date(endUtc), tz);
    return `${s.day}.${s.month}.${s.year} ${s.hour}:${s.minute}–${e.hour}:${e.minute}`;
  } catch {
    return `${startUtc}–${endUtc}`;
  }
}

/** "15.12.2026 13:30": an instant's local date and time in tz. */
export function formatInstant(utc: string, tz: string): string {
  try {
    const p = parts(new Date(utc), tz);
    return `${p.day}.${p.month}.${p.year} ${p.hour}:${p.minute}`;
  } catch {
    return utc;
  }
}

/** "2026-12-16": the local date of an instant in tz. */
export function localDate(d: Date, tz: string): string {
  const p = parts(d, tz);
  return `${p.year}-${p.month}-${p.day}`;
}

const pad = (n: number) => String(n).padStart(2, "0");

/** The days of a month (1–12) as "YYYY-MM-DD", in Monday-first weeks padded with nulls. */
export function monthGrid(year: number, month: number): (string | null)[] {
  const first = new Date(Date.UTC(year, month - 1, 1));
  const days = new Date(Date.UTC(year, month, 0)).getUTCDate();
  const lead = (first.getUTCDay() + 6) % 7;
  const cells: (string | null)[] = Array(lead).fill(null);
  for (let d = 1; d <= days; d++) cells.push(`${year}-${pad(month)}-${pad(d)}`);
  while (cells.length % 7) cells.push(null);
  return cells;
}

interface StaffLike {
  calendar_id: number;
  translations: { lang_code: string; name: string }[];
}

/** The person of a calendar: the staff name (lang, then any), the calendar name, else "#id". */
export function personName(
  calendarId: number,
  staff: StaffLike[],
  calendars: { id: number; name: string }[],
  lang: string,
): string {
  const s = staff.find((x) => x.calendar_id === calendarId);
  return (
    s?.translations.find((t) => t.lang_code === lang && t.name)?.name ||
    s?.translations.find((t) => t.name)?.name ||
    calendars.find((c) => c.id === calendarId)?.name ||
    `#${calendarId}`
  );
}

export const APPOINTMENT_STATUS_LABELS: Record<string, string> = {
  held: "Held",
  pending: "Pending",
  confirmed: "Confirmed",
  completed: "Completed",
  cancelled: "Cancelled",
  expired: "Expired",
};
