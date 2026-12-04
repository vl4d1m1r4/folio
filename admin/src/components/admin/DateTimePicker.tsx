import { useEffect, useRef, useState } from "react";
import type { KeyboardEvent } from "react";
import { Calendar, ChevronLeft, ChevronRight } from "lucide-react";

/**
 * Date + time picker that looks and behaves the same in every browser
 * (native date inputs differ per engine). Edits in the browser's local time
 * zone and emits UTC ISO strings.
 */
interface Props {
  /** ISO timestamp, or null when unset (the picker then starts from now). */
  value: string | null;
  onChange: (iso: string) => void;
}

const WEEKDAYS = ["Mo", "Tu", "We", "Th", "Fr", "Sa", "Su"];

const pad = (n: number) => String(n).padStart(2, "0");
const clamp = (n: number, min: number, max: number) =>
  Math.min(max, Math.max(min, n));
const sameDay = (a: Date, b: Date) =>
  a.getFullYear() === b.getFullYear() &&
  a.getMonth() === b.getMonth() &&
  a.getDate() === b.getDate();

function parse(value: string | null): Date | null {
  if (!value) return null;
  const d = new Date(value);
  return isNaN(d.getTime()) ? null : d;
}

export function formatDateTime(d: Date): string {
  return `${d.toLocaleDateString(undefined, {
    month: "short",
    day: "numeric",
    year: "numeric",
  })} · ${pad(d.getHours())}:${pad(d.getMinutes())}`;
}

export function DateTimePicker({ value, onChange }: Props) {
  const selected = parse(value);
  const base = selected ?? new Date();

  const [open, setOpen] = useState(false);
  const [view, setView] = useState<"days" | "years">("days");
  const [viewYear, setViewYear] = useState(base.getFullYear());
  const [viewMonth, setViewMonth] = useState(base.getMonth());
  const [focused, setFocused] = useState<Date>(base);
  const [hour, setHour] = useState(pad(base.getHours()));
  const [minute, setMinute] = useState(pad(base.getMinutes()));

  const rootRef = useRef<HTMLDivElement>(null);
  const gridRef = useRef<HTMLDivElement>(null);

  // Re-sync the view with the value each time the popover opens.
  useEffect(() => {
    if (!open) return;
    const d = parse(value) ?? new Date();
    setView("days");
    setViewYear(d.getFullYear());
    setViewMonth(d.getMonth());
    setFocused(d);
    setHour(pad(d.getHours()));
    setMinute(pad(d.getMinutes()));
    // Only on open: later value changes come from this picker itself.
  }, [open]);

  // Close on outside click.
  useEffect(() => {
    if (!open) return;
    const onDown = (e: MouseEvent) => {
      if (!rootRef.current?.contains(e.target as Node)) setOpen(false);
    };
    document.addEventListener("mousedown", onDown);
    return () => document.removeEventListener("mousedown", onDown);
  }, [open]);

  /** Emits the given calendar day combined with the given time. */
  const emit = (day: Date, h: number, m: number) => {
    const d = new Date(
      day.getFullYear(),
      day.getMonth(),
      day.getDate(),
      h,
      m,
      0,
      0,
    );
    if (isNaN(d.getTime())) return;
    onChange(d.toISOString());
  };

  const currentTime = (): [number, number] => {
    const h = parseInt(hour, 10);
    const m = parseInt(minute, 10);
    return [
      isNaN(h) ? base.getHours() : clamp(h, 0, 23),
      isNaN(m) ? base.getMinutes() : clamp(m, 0, 59),
    ];
  };

  const pickDay = (day: Date) => {
    setFocused(day);
    const [h, m] = currentTime();
    emit(day, h, m);
  };

  /** Commits a time field: clamps it, shows it padded, and emits. */
  const commitTime = (part: "h" | "m", raw: string, delta = 0) => {
    const max = part === "h" ? 23 : 59;
    const fallback = part === "h" ? base.getHours() : base.getMinutes();
    let n = parseInt(raw, 10);
    if (isNaN(n)) n = fallback;
    n = delta ? (n + delta + max + 1) % (max + 1) : clamp(n, 0, max);
    const [h, m] = currentTime();
    if (part === "h") {
      setHour(pad(n));
      emit(selected ?? focused, n, m);
    } else {
      setMinute(pad(n));
      emit(selected ?? focused, h, n);
    }
  };

  /**
   * Keeps the typed digits on screen and emits the (clamped) time right away,
   * so closing the popover by outside click, Escape or Save never drops it.
   * Blur and Enter then only re-pad the display.
   */
  const typeTime = (part: "h" | "m", raw: string) => {
    const digits = raw.replace(/\D/g, "");
    if (part === "h") setHour(digits);
    else setMinute(digits);
    const n = parseInt(digits, 10);
    if (isNaN(n)) return;
    const [h, m] = currentTime();
    if (part === "h") emit(selected ?? focused, clamp(n, 0, 23), m);
    else emit(selected ?? focused, h, clamp(n, 0, 59));
  };

  const timeKeys =
    (part: "h" | "m", raw: string) => (e: KeyboardEvent<HTMLInputElement>) => {
      if (e.key === "ArrowUp" || e.key === "ArrowDown") {
        e.preventDefault();
        commitTime(part, raw, e.key === "ArrowUp" ? 1 : -1);
      } else if (e.key === "Enter") {
        e.preventDefault();
        commitTime(part, raw);
      }
    };

  const shiftMonth = (delta: number) => {
    const d = new Date(viewYear, viewMonth + delta, 1);
    setViewYear(d.getFullYear());
    setViewMonth(d.getMonth());
  };

  const moveFocus = (days: number) => {
    const d = new Date(
      focused.getFullYear(),
      focused.getMonth(),
      focused.getDate() + days,
    );
    setFocused(d);
    setViewYear(d.getFullYear());
    setViewMonth(d.getMonth());
  };

  const onGridKey = (e: KeyboardEvent<HTMLDivElement>) => {
    const moves: Record<string, number> = {
      ArrowLeft: -1,
      ArrowRight: 1,
      ArrowUp: -7,
      ArrowDown: 7,
    };
    if (e.key in moves) {
      e.preventDefault();
      moveFocus(moves[e.key]);
    } else if (e.key === "Enter" || e.key === " ") {
      e.preventDefault();
      pickDay(focused);
    }
  };

  const onRootKey = (e: KeyboardEvent<HTMLDivElement>) => {
    if (e.key === "Escape" && open) {
      e.stopPropagation();
      setOpen(false);
    }
  };

  // Days grid: leading blanks so the 1st lands on its weekday (Monday first).
  const firstOffset = (new Date(viewYear, viewMonth, 1).getDay() + 6) % 7;
  const daysInMonth = new Date(viewYear, viewMonth + 1, 0).getDate();
  const cells: (Date | null)[] = [
    ...Array.from({ length: firstOffset }, () => null),
    ...Array.from(
      { length: daysInMonth },
      (_, i) => new Date(viewYear, viewMonth, i + 1),
    ),
  ];
  const yearStart = Math.floor(viewYear / 12) * 12;
  const today = new Date();

  const navBtn =
    "p-1 rounded hover:bg-(--color-bg) text-(--color-muted) hover:text-(--color-text)";

  return (
    <div ref={rootRef} className="relative" onKeyDown={onRootKey}>
      <button
        type="button"
        onClick={() => setOpen((o) => !o)}
        aria-haspopup="dialog"
        aria-expanded={open}
        className="w-full flex items-center gap-2 px-3 py-2 border border-(--color-border) rounded-md text-sm bg-(--color-bg) text-(--color-text) hover:border-(--color-accent) text-left"
      >
        <Calendar size={14} className="text-(--color-muted) shrink-0" />
        <span className="flex-1">
          {selected ? formatDateTime(selected) : "Pick a date"}
        </span>
      </button>

      {open && (
        <div
          role="dialog"
          aria-label="Choose publish date and time"
          className="absolute left-0 right-0 top-full mt-1 z-50 p-3 rounded-lg border border-(--color-border) bg-(--color-bg-surface) shadow-lg select-none"
        >
          <div className="flex items-center justify-between mb-2">
            <button
              type="button"
              className={navBtn}
              aria-label={view === "days" ? "Previous month" : "Previous years"}
              onClick={() =>
                view === "days" ? shiftMonth(-1) : setViewYear(viewYear - 12)
              }
            >
              <ChevronLeft size={16} />
            </button>
            <button
              type="button"
              className="text-sm font-semibold px-2 py-1 rounded hover:bg-(--color-bg) text-(--color-text)"
              onClick={() => setView(view === "days" ? "years" : "days")}
            >
              {view === "days"
                ? new Date(viewYear, viewMonth, 1).toLocaleDateString(
                    undefined,
                    { month: "long", year: "numeric" },
                  )
                : `${yearStart} – ${yearStart + 11}`}
            </button>
            <button
              type="button"
              className={navBtn}
              aria-label={view === "days" ? "Next month" : "Next years"}
              onClick={() =>
                view === "days" ? shiftMonth(1) : setViewYear(viewYear + 12)
              }
            >
              <ChevronRight size={16} />
            </button>
          </div>

          {view === "days" ? (
            <div
              ref={gridRef}
              tabIndex={0}
              onKeyDown={onGridKey}
              className="outline-none focus-visible:ring-2 focus-visible:ring-(--color-accent)/40 rounded"
            >
              <div className="grid grid-cols-7 mb-1">
                {WEEKDAYS.map((w) => (
                  <span
                    key={w}
                    className="text-[11px] text-center text-(--color-muted) py-1"
                  >
                    {w}
                  </span>
                ))}
              </div>
              <div className="grid grid-cols-7 gap-y-0.5">
                {cells.map((day, i) =>
                  day ? (
                    <button
                      key={i}
                      type="button"
                      tabIndex={-1}
                      onClick={() => pickDay(day)}
                      className={`h-8 text-sm rounded-md ${
                        selected && sameDay(day, selected)
                          ? "bg-(--color-accent) text-white font-semibold"
                          : sameDay(day, focused)
                            ? "ring-1 ring-(--color-accent) text-(--color-text)"
                            : "hover:bg-(--color-bg) text-(--color-text)"
                      } ${sameDay(day, today) ? "underline underline-offset-4" : ""}`}
                    >
                      {day.getDate()}
                    </button>
                  ) : (
                    <span key={i} />
                  ),
                )}
              </div>
            </div>
          ) : (
            <div className="grid grid-cols-3 gap-1">
              {Array.from({ length: 12 }, (_, i) => yearStart + i).map((y) => (
                <button
                  key={y}
                  type="button"
                  onClick={() => {
                    setViewYear(y);
                    setView("days");
                  }}
                  className={`h-9 text-sm rounded-md ${
                    y === viewYear
                      ? "bg-(--color-accent) text-white font-semibold"
                      : "hover:bg-(--color-bg) text-(--color-text)"
                  }`}
                >
                  {y}
                </button>
              ))}
            </div>
          )}

          <div className="flex items-center gap-2 mt-3 pt-3 border-t border-(--color-border)">
            <span className="text-xs text-(--color-muted)">Time</span>
            <input
              type="text"
              inputMode="numeric"
              maxLength={2}
              aria-label="Hour"
              value={hour}
              onChange={(e) => typeTime("h", e.target.value)}
              onBlur={() => commitTime("h", hour)}
              onKeyDown={timeKeys("h", hour)}
              className="w-10 px-1 py-1 text-center text-sm border border-(--color-border) rounded bg-(--color-bg) text-(--color-text)"
            />
            <span className="text-sm text-(--color-muted)">:</span>
            <input
              type="text"
              inputMode="numeric"
              maxLength={2}
              aria-label="Minute"
              value={minute}
              onChange={(e) => typeTime("m", e.target.value)}
              onBlur={() => commitTime("m", minute)}
              onKeyDown={timeKeys("m", minute)}
              className="w-10 px-1 py-1 text-center text-sm border border-(--color-border) rounded bg-(--color-bg) text-(--color-text)"
            />
          </div>

          <div className="flex items-center justify-between mt-3">
            <button
              type="button"
              onClick={() => {
                const now = new Date();
                setViewYear(now.getFullYear());
                setViewMonth(now.getMonth());
                setFocused(now);
                setHour(pad(now.getHours()));
                setMinute(pad(now.getMinutes()));
                emit(now, now.getHours(), now.getMinutes());
              }}
              className="text-xs px-2 py-1 rounded text-(--color-accent) hover:bg-(--color-bg)"
            >
              Now
            </button>
            <button
              type="button"
              onClick={() => setOpen(false)}
              className="text-xs px-3 py-1 rounded bg-(--color-accent) text-white"
            >
              Done
            </button>
          </div>
        </div>
      )}
    </div>
  );
}
