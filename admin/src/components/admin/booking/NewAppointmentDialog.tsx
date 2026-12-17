import { useEffect, useRef, useState } from "react";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { ApiError, adminApi } from "../../../api/client";
import type { AppointmentDetail, BookingSlot } from "../../../api/types";
import SlotPicker, { availabilityKey } from "./SlotPicker";
import { formatSlot } from "./appointments";
import { useBookingLookups } from "./useBookingLookups";

const inputCls =
  "border border-(--color-border) rounded px-3 py-2 w-full text-sm bg-(--color-bg) text-(--color-text) focus:outline-none focus:ring-2 focus:ring-(--color-accent)";

/** Fields whose error is shown under the field itself. */
const INLINE_FIELDS = [
  "start_utc",
  "customer_name",
  "customer_email",
  "customer_phone",
  "order_number",
  "order_id",
  "note",
];

/** Finds the order with this number; null when there is none. */
async function orderIdByNumber(number: number): Promise<number | null> {
  const r = await adminApi.shop.listOrders({ q: String(number) });
  return r.items.find((o) => o.number === number)?.id ?? null;
}

/** "New appointment": service → person → free time → customer, booked as confirmed. */
export default function NewAppointmentDialog({
  onClose,
  onCreated,
}: {
  onClose: () => void;
  onCreated: (a: AppointmentDetail) => void;
}) {
  const qc = useQueryClient();
  const { services, person, serviceName, calendarTz } = useBookingLookups();
  const [productId, setProductId] = useState(0);
  const [calendarId, setCalendarId] = useState(0);
  const [slot, setSlot] = useState<BookingSlot | null>(null);
  const [name, setName] = useState("");
  const [email, setEmail] = useState("");
  const [phone, setPhone] = useState("");
  const [orderNumber, setOrderNumber] = useState("");
  const [note, setNote] = useState("");
  const [fieldError, setFieldError] = useState<{ field?: string; message: string } | null>(null);

  const dialogRef = useRef<HTMLFormElement>(null);
  const firstFieldRef = useRef<HTMLSelectElement>(null);
  // Focus the first field on open; give focus back to the opener on close.
  useEffect(() => {
    const opener = document.activeElement as HTMLElement | null;
    firstFieldRef.current?.focus();
    return () => opener?.focus?.();
  }, []);

  const product = services.find((p) => p.id === productId);
  const persons = product?.booking?.calendars.map((c) => c.calendar_id) ?? [];
  const tz = calendarTz(calendarId);

  const create = useMutation({
    mutationFn: async () => {
      let orderId: number | null = null;
      const num = orderNumber.trim();
      if (num) {
        const n = Number(num);
        orderId = Number.isInteger(n) && n > 0 ? await orderIdByNumber(n) : null;
        if (orderId === null) throw new FieldErr("order_number", `There is no order #${num}.`);
      }
      return adminApi.shop.createAppointment({
        product_id: productId,
        calendar_id: calendarId,
        start_utc: slot!.start_utc,
        customer_name: name.trim(),
        customer_email: email.trim(),
        customer_phone: phone.trim(),
        note: note.trim(),
        order_id: orderId,
      });
    },
    onMutate: () => setFieldError(null),
    onSuccess: (a) => {
      qc.invalidateQueries({ queryKey: ["admin", "shop", "appointments"] });
      qc.invalidateQueries({ queryKey: availabilityKey });
      if (a.order_id) qc.invalidateQueries({ queryKey: ["admin", "shop", "order", a.order_id] });
      onCreated(a);
    },
    onError: (e: Error) => {
      if (e instanceof FieldErr) return setFieldError({ field: e.field, message: e.message });
      const body = e instanceof ApiError ? (e.body as { code?: string; field?: string }) : null;
      if (body?.code === "slot_taken") {
        setSlot(null);
        qc.invalidateQueries({ queryKey: availabilityKey });
        return setFieldError({ message: "This time was just taken. Pick another time." });
      }
      setFieldError({ field: body?.field, message: e.message });
    },
  });

  /** Escape closes (not while booking); Tab stays inside the dialog. */
  const onKeyDown = (e: React.KeyboardEvent<HTMLFormElement>) => {
    if (e.key === "Escape") {
      e.preventDefault();
      if (!create.isPending) onClose();
      return;
    }
    if (e.key !== "Tab" || !dialogRef.current) return;
    const focusable = Array.from(
      dialogRef.current.querySelectorAll<HTMLElement>(
        'button, input, select, textarea, a[href], [tabindex]:not([tabindex="-1"])',
      ),
    ).filter((el) => !(el as HTMLButtonElement).disabled && el.offsetParent !== null);
    if (focusable.length === 0) return;
    const first = focusable[0];
    const last = focusable[focusable.length - 1];
    const active = document.activeElement;
    if (e.shiftKey && (active === first || !dialogRef.current.contains(active))) {
      e.preventDefault();
      last.focus();
    } else if (!e.shiftKey && (active === last || !dialogRef.current.contains(active))) {
      e.preventDefault();
      first.focus();
    }
  };
  const close = () => {
    if (!create.isPending) onClose();
  };

  const ready = productId > 0 && calendarId > 0 && !!slot && name.trim() !== "";
  const errFor = (f: string) =>
    fieldError?.field === f ? (
      <p role="alert" className="text-xs text-(--color-destructive) mt-1">
        {fieldError.message}
      </p>
    ) : null;

  return (
    <div className="fixed inset-0 z-50 flex items-center justify-center bg-black/50 p-4">
      <form
        ref={dialogRef}
        onKeyDown={onKeyDown}
        role="dialog"
        aria-modal="true"
        aria-label="New appointment"
        className="bg-(--color-bg-surface) border border-(--color-border) rounded-lg shadow-xl w-full max-w-3xl max-h-[90vh] overflow-y-auto p-5 space-y-4"
        onSubmit={(e) => {
          e.preventDefault();
          if (ready) create.mutate();
        }}
      >
        <div className="flex items-center justify-between">
          <h2 className="text-lg font-semibold">New appointment</h2>
          <button
            type="button"
            aria-label="Close"
            onClick={close}
            disabled={create.isPending}
            className="text-(--color-muted) hover:text-(--color-text) text-xl leading-none"
          >
            ×
          </button>
        </div>

        <div className="grid gap-3 sm:grid-cols-2">
          <label className="text-sm space-y-1">
            <span className="font-medium">Service</span>
            <select
              ref={firstFieldRef}
              value={productId}
              onChange={(e) => {
                const id = Number(e.target.value);
                setProductId(id);
                const cals = services.find((p) => p.id === id)?.booking?.calendars ?? [];
                setCalendarId(cals.length === 1 ? cals[0].calendar_id : 0);
                setSlot(null);
              }}
              className={inputCls}
            >
              <option value={0}>Choose a service…</option>
              {services.map((p) => (
                <option key={p.id} value={p.id}>
                  {serviceName(p.id)}
                </option>
              ))}
            </select>
            {services.length === 0 && (
              <span className="block text-xs text-(--color-muted)">
                No product takes bookings yet.
              </span>
            )}
          </label>
          <label className="text-sm space-y-1">
            <span className="font-medium">Person</span>
            <select
              value={calendarId}
              disabled={!product}
              onChange={(e) => {
                setCalendarId(Number(e.target.value));
                setSlot(null);
              }}
              className={inputCls}
            >
              <option value={0}>Choose a person…</option>
              {persons.map((id) => (
                <option key={id} value={id}>
                  {person(id)}
                </option>
              ))}
            </select>
          </label>
        </div>

        {productId > 0 && calendarId > 0 && tz && (
          <div className="border border-(--color-border) rounded p-3">
            <SlotPicker
              key={`${productId}-${calendarId}`}
              productId={productId}
              calendarId={calendarId}
              tz={tz}
              selected={slot}
              onSelect={setSlot}
            />
            {slot && (
              <p className="text-sm mt-3">
                Selected: <strong>{formatSlot(slot.start_utc, slot.end_utc, tz)}</strong> ({tz})
              </p>
            )}
            {errFor("start_utc")}
          </div>
        )}

        <div className="grid gap-3 sm:grid-cols-2">
          <label className="text-sm space-y-1">
            <span className="font-medium">Customer name</span>
            <input value={name} onChange={(e) => setName(e.target.value)} className={inputCls} required />
            {errFor("customer_name")}
          </label>
          <label className="text-sm space-y-1">
            <span className="font-medium">Email (optional)</span>
            <input type="email" value={email} onChange={(e) => setEmail(e.target.value)} className={inputCls} />
            {errFor("customer_email")}
          </label>
          <label className="text-sm space-y-1">
            <span className="font-medium">Phone (optional)</span>
            <input type="tel" value={phone} onChange={(e) => setPhone(e.target.value)} className={inputCls} />
            {errFor("customer_phone")}
          </label>
          <label className="text-sm space-y-1">
            <span className="font-medium">Order number (optional)</span>
            <input
              inputMode="numeric"
              value={orderNumber}
              onChange={(e) => setOrderNumber(e.target.value)}
              placeholder="e.g. 1001"
              className={inputCls}
            />
            {errFor("order_number")}
            {errFor("order_id")}
          </label>
        </div>
        <label className="block text-sm space-y-1">
          <span className="font-medium">Internal note (optional)</span>
          <textarea value={note} onChange={(e) => setNote(e.target.value)} rows={2} className={inputCls} />
          {errFor("note")}
        </label>

        {fieldError && !(fieldError.field && INLINE_FIELDS.includes(fieldError.field)) && (
          <p role="alert" className="text-sm text-(--color-destructive)">
            {fieldError.message}
          </p>
        )}

        <div className="flex justify-end gap-2">
          <button
            type="button"
            onClick={close}
            disabled={create.isPending}
            className="px-4 py-2 rounded text-sm border border-(--color-border) hover:bg-(--color-bg)"
          >
            Close
          </button>
          <button
            type="submit"
            disabled={!ready || create.isPending}
            className="px-4 py-2 rounded text-sm btn-accent disabled:opacity-50"
          >
            {create.isPending ? "Booking…" : "Book appointment"}
          </button>
        </div>
      </form>
    </div>
  );
}

class FieldErr extends Error {
  field: string;
  constructor(field: string, message: string) {
    super(message);
    this.field = field;
  }
}
