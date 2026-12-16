import { useQuery } from "@tanstack/react-query";
import { adminApi } from "../../../api/client";
import type { ProductBooking, ProductVariant } from "../../../api/types";
import { VAT_OPTIONS } from "../../../utils/price";
import { PriceInput } from "../ProductVariantsEditor";
import { calendarsMissingStaff, moveCalendar, needsPersonStep } from "./bookingProduct";
import type { MutableRefObject } from "react";

const inputCls =
  "border border-(--color-border) rounded px-2 py-1.5 text-sm bg-(--color-bg) text-(--color-text) focus:outline-none focus:ring-2 focus:ring-(--color-accent)";

function intInput(v: string): number {
  return Math.max(0, Math.trunc(Number(v)) || 0);
}

/** The "Appointment" section of the product editor. A bookable product has
 *  exactly one variant and no options, so its price is edited here. */
export function ProductBookingSection({
  booking,
  onChange,
  variant,
  onVariantChange,
  currency,
  invalidRef,
}: {
  booking: ProductBooking;
  onChange: (b: ProductBooking) => void;
  variant: ProductVariant;
  onVariantChange: (v: ProductVariant) => void;
  currency: string;
  invalidRef: MutableRefObject<Map<string, string>>;
}) {
  const { data: calendars = [], error: calError } = useQuery({
    queryKey: ["admin", "shop", "calendars"],
    queryFn: adminApi.listCalendars,
  });
  const { data: staff = [] } = useQuery({
    queryKey: ["admin", "staff"],
    queryFn: adminApi.listStaff,
  });
  const setInvalid = (id: string, msg: string) => (invalid: boolean) => {
    if (invalid) invalidRef.current.set(id, msg);
    else invalidRef.current.delete(id);
  };
  const set = (patch: Partial<ProductBooking>) => onChange({ ...booking, ...patch });
  const linked = new Set(booking.calendars.map((c) => c.calendar_id));
  const free = calendars.filter((c) => !linked.has(c.id));
  const calName = (id: number) => calendars.find((c) => c.id === id)?.name ?? `Calendar ${id}`;
  const missing = needsPersonStep(booking) ? calendarsMissingStaff(booking, staff) : [];
  const label = "block text-xs text-(--color-muted) mb-1";

  return (
    <div className="space-y-4" data-testid="booking-section">
      <h2 className="text-sm font-semibold text-(--color-text)">Appointment</h2>

      <div className="flex flex-wrap gap-4 items-end">
        <div>
          <label className={label}>SKU</label>
          <input aria-label="SKU" value={variant.sku}
            onChange={(e) => onVariantChange({ ...variant, sku: e.target.value })}
            className={`${inputCls} w-36 font-mono`} />
        </div>
        <div>
          <label className={label}>Price ({currency})</label>
          <PriceInput label="Price" value={variant.id === 0 && variant.price_minor === 0 ? null : variant.price_minor}
            onValidity={setInvalid("booking|price", "Invalid price")}
            onChange={(m) => onVariantChange({ ...variant, price_minor: m ?? 0 })} />
        </div>
        <div>
          <label className={label}>Sale price</label>
          <PriceInput label="Sale price" optional value={variant.sale_price_minor}
            onValidity={setInvalid("booking|sale", "Invalid sale price")}
            onChange={(m) => onVariantChange({ ...variant, sale_price_minor: m })} />
        </div>
        <div>
          <label className={label}>VAT</label>
          <select aria-label="VAT" value={variant.vat_rate_bp} className={inputCls}
            onChange={(e) => onVariantChange({ ...variant, vat_rate_bp: Number(e.target.value) })}>
            {VAT_OPTIONS.map((o) => (
              <option key={o.bp} value={o.bp}>{o.label}</option>
            ))}
          </select>
        </div>
      </div>

      <div className="flex flex-wrap gap-4">
        <div>
          <label className={label}>Duration (minutes)</label>
          <input type="number" min={1} aria-label="Duration (minutes)" value={booking.duration_min}
            onChange={(e) => set({ duration_min: intInput(e.target.value) })} className={`${inputCls} w-28`} />
        </div>
        <div>
          <label className={label}>Start every (minutes)</label>
          <input type="number" min={5} aria-label="Start interval (minutes)" value={booking.interval_min}
            onChange={(e) => set({ interval_min: intInput(e.target.value) })} className={`${inputCls} w-28`} />
        </div>
        <div>
          <label className={label}>Buffer after (minutes)</label>
          <input type="number" min={0} max={240} aria-label="Buffer after (minutes)" value={booking.buffer_after_min}
            onChange={(e) => set({ buffer_after_min: intInput(e.target.value) })} className={`${inputCls} w-28`} />
        </div>
      </div>

      <label className="flex items-center gap-2 text-sm">
        <input type="checkbox" checked={booking.choose_person}
          onChange={(e) => set({ choose_person: e.target.checked })}
          className="h-4 w-4 accent-(--color-accent)" />
        Always ask the customer to choose a person
      </label>

      <div className="space-y-2">
        <p className="text-sm font-medium text-(--color-muted)">Calendars</p>
        {calError && <p className="text-sm text-(--color-destructive)">{calError.message}</p>}
        {booking.calendars.length === 0 && (
          <p className="text-sm text-(--color-muted)">Link at least one calendar.</p>
        )}
        {booking.calendars.map((c, i) => (
          <div key={c.calendar_id} className="flex items-center gap-2" data-testid="booking-calendar">
            <span className="flex-1 text-sm">{calName(c.calendar_id)}</span>
            <label className="flex items-center gap-1 text-xs text-(--color-muted)">
              Fee ({currency})
              <PriceInput label={`Fee for ${calName(c.calendar_id)}`} value={c.fee_minor}
                onValidity={setInvalid(`booking|fee|${c.calendar_id}`, `Invalid fee for ${calName(c.calendar_id)}`)}
                onChange={(m) =>
                  set({ calendars: booking.calendars.map((x, j) => (j === i ? { ...x, fee_minor: m ?? 0 } : x)) })
                } />
            </label>
            <button type="button" aria-label="Move up" disabled={i === 0} className="px-1 disabled:opacity-30"
              onClick={() => set({ calendars: moveCalendar(booking.calendars, i, -1) })}>↑</button>
            <button type="button" aria-label="Move down" disabled={i === booking.calendars.length - 1}
              className="px-1 disabled:opacity-30"
              onClick={() => set({ calendars: moveCalendar(booking.calendars, i, 1) })}>↓</button>
            <button type="button" aria-label="Remove calendar" className="text-(--color-destructive) px-1"
              onClick={() => set({ calendars: booking.calendars.filter((_, j) => j !== i) })}>×</button>
          </div>
        ))}
        {free.length > 0 && (
          <select aria-label="Add calendar" value="" className={inputCls}
            onChange={(e) => {
              const id = Number(e.target.value);
              if (id) set({ calendars: [...booking.calendars, { calendar_id: id, fee_minor: 0 }] });
            }}>
            <option value="">+ Add calendar…</option>
            {free.map((c) => (
              <option key={c.id} value={c.id}>{c.name}</option>
            ))}
          </select>
        )}
      </div>

      {missing.length > 0 && (
        <p role="alert" className="text-sm text-(--color-destructive)">
          The customer will choose a person, so every calendar needs a staff profile. Missing for:{" "}
          {missing.map(calName).join(", ")}.
        </p>
      )}
    </div>
  );
}
