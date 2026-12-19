import { useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { adminApi } from "../../../api/client";
import type { BookingSlot } from "../../../api/types";
import { localDate, monthGrid } from "./appointments";

const WEEKDAYS = ["Mon", "Tue", "Wed", "Thu", "Fri", "Sat", "Sun"];
const MONTHS = [
  "January", "February", "March", "April", "May", "June",
  "July", "August", "September", "October", "November", "December",
];

/** The query key prefix of the admin availability, for invalidation. */
export const availabilityKey = ["admin", "shop", "booking-availability"] as const;

/**
 * A month calendar and the free times of the clicked date, from the admin
 * availability in the calendar's zone. Days are fetched one at a time on
 * click (commerce has no admin month endpoint).
 */
export default function SlotPicker({
  productId,
  calendarId,
  tz,
  exclude,
  initialDate,
  selected,
  onSelect,
}: {
  productId: number;
  calendarId: number;
  tz: string;
  /** The appointment being moved: its own time counts as free. */
  exclude?: number;
  initialDate?: string;
  selected: BookingSlot | null;
  onSelect: (slot: BookingSlot | null) => void;
}) {
  const today = localDate(new Date(), tz);
  const start = initialDate && initialDate > today ? initialDate : today;
  const [month, setMonth] = useState(() => ({
    y: Number(start.slice(0, 4)),
    m: Number(start.slice(5, 7)),
  }));
  const [date, setDate] = useState<string | null>(initialDate ?? null);

  const { data: day, isFetching, error } = useQuery({
    queryKey: [...availabilityKey, productId, calendarId, date, tz, exclude ?? 0],
    queryFn: () =>
      adminApi.shop.adminAvailability({
        product: productId,
        calendar: calendarId,
        date: date!,
        tz,
        exclude,
      }),
    enabled: !!date,
    staleTime: 0,
  });

  const shift = (d: -1 | 1) =>
    setMonth(({ y, m }) => {
      const n = m + d;
      return n < 1 ? { y: y - 1, m: 12 } : n > 12 ? { y: y + 1, m: 1 } : { y, m: n };
    });
  const thisMonth = `${month.y}-${String(month.m).padStart(2, "0")}` <= today.slice(0, 7);

  return (
    <div className="grid gap-4 sm:grid-cols-2">
      <div>
        <div className="flex items-center justify-between mb-2">
          <button
            type="button"
            aria-label="Previous month"
            disabled={thisMonth}
            onClick={() => shift(-1)}
            className="px-2 py-1 rounded border border-(--color-border) text-sm disabled:opacity-40"
          >
            ‹
          </button>
          <span className="text-sm font-medium">
            {MONTHS[month.m - 1]} {month.y}
          </span>
          <button
            type="button"
            aria-label="Next month"
            onClick={() => shift(1)}
            className="px-2 py-1 rounded border border-(--color-border) text-sm"
          >
            ›
          </button>
        </div>
        <div className="grid grid-cols-7 gap-1 text-center text-xs">
          {WEEKDAYS.map((w) => (
            <span key={w} className="text-(--color-muted) py-1">
              {w}
            </span>
          ))}
          {monthGrid(month.y, month.m).map((d, i) =>
            d === null ? (
              <span key={i} />
            ) : (
              <button
                key={d}
                type="button"
                disabled={d < today}
                aria-pressed={d === date}
                onClick={() => {
                  setDate(d);
                  onSelect(null);
                }}
                className={`py-1.5 rounded text-sm disabled:opacity-30 ${
                  d === date
                    ? "btn-accent"
                    : "hover:bg-(--color-bg) border border-transparent hover:border-(--color-border)"
                }`}
              >
                {Number(d.slice(8))}
              </button>
            ),
          )}
        </div>
        <p className="text-xs text-(--color-muted) mt-2">Times in {tz}</p>
      </div>
      <div>
        {!date ? (
          <p className="text-sm text-(--color-muted)">Pick a date.</p>
        ) : isFetching ? (
          <p className="text-sm text-(--color-muted)">Loading…</p>
        ) : error ? (
          <p role="alert" className="text-sm text-(--color-destructive)">
            {error.message}
          </p>
        ) : !day?.slots.length ? (
          <p className="text-sm text-(--color-muted)">No free times on {date}.</p>
        ) : (
          <div className="flex flex-wrap gap-2" role="group" aria-label={`Free times on ${date}`}>
            {day.slots.map((s) => {
              const on = selected?.start_utc === s.start_utc;
              return (
                <button
                  key={s.start_utc}
                  type="button"
                  aria-pressed={on}
                  title={`UTC${s.offset}`}
                  onClick={() => onSelect(s)}
                  className={`px-3 py-1.5 rounded text-sm border ${
                    on
                      ? "btn-accent border-transparent"
                      : "border-(--color-border) hover:bg-(--color-bg)"
                  }`}
                >
                  {s.local_start}
                </button>
              );
            })}
          </div>
        )}
      </div>
    </div>
  );
}
