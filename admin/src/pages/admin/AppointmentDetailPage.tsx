import { useState } from "react";
import { Link, useParams } from "react-router-dom";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { ApiError, adminApi } from "../../api/client";
import type { AppointmentDetail, BookingSlot } from "../../api/types";
import {
  AppointmentStatusBadge,
  PaymentBadge,
  StatusBadge,
  useShopConfig,
} from "../../components/admin/shopShared";
import {
  appointmentActions,
  formatInstant,
  formatSlot,
  localDate,
} from "../../components/admin/booking/appointments";
import { useBookingLookups } from "../../components/admin/booking/useBookingLookups";
import SlotPicker, { availabilityKey } from "../../components/admin/booking/SlotPicker";
import { formatPrice } from "../../utils/price";

const inputCls =
  "border border-(--color-border) rounded px-3 py-2 w-full text-sm bg-(--color-bg) text-(--color-text) focus:outline-none focus:ring-2 focus:ring-(--color-accent)";
const sectionCls =
  "bg-(--color-bg-surface) border border-(--color-border) rounded-lg p-4 space-y-3";

export default function AppointmentDetailPage() {
  const { id } = useParams<{ id: string }>();
  const apptId = Number(id);
  const { data, isLoading, error } = useQuery({
    queryKey: ["admin", "shop", "appointments", "detail", apptId],
    queryFn: () => adminApi.shop.getAppointment(apptId),
    enabled: Number.isInteger(apptId) && apptId > 0,
  });

  if (isLoading) return <div className="p-6 text-(--color-muted)">Loading…</div>;
  if (error || !data)
    return (
      <div className="space-y-4">
        <Link to="/admin/appointments" className="text-sm text-(--color-accent)">
          ← Appointments
        </Link>
        <p className="text-(--color-destructive) text-sm">
          {error?.message ?? "Appointment not found"}
        </p>
      </div>
    );
  return <AppointmentView key={data.id} a={data} />;
}

function AppointmentView({ a }: { a: AppointmentDetail }) {
  const qc = useQueryClient();
  const { person, serviceName, lang } = useBookingLookups();
  const { data: shop } = useShopConfig();
  const [moving, setMoving] = useState(false);
  const [slot, setSlot] = useState<BookingSlot | null>(null);
  const [cancelling, setCancelling] = useState(false);
  const [cancelNote, setCancelNote] = useState("");
  const [note, setNote] = useState(a.note);
  const [noteSaved, setNoteSaved] = useState(false);
  const [actionError, setActionError] = useState<string | null>(null);

  const actions = appointmentActions(a);
  const when = formatSlot(a.start_utc, a.end_utc, a.calendar_tz);

  /** Shows the updated appointment and refreshes everything that lists it. */
  const adopt = (next: AppointmentDetail) => {
    qc.setQueryData(["admin", "shop", "appointments", "detail", next.id], next);
    qc.invalidateQueries({
      queryKey: ["admin", "shop", "appointments"],
      predicate: (q) => q.queryKey[3] !== "detail",
    });
    qc.invalidateQueries({ queryKey: availabilityKey });
    if (next.order_id)
      qc.invalidateQueries({ queryKey: ["admin", "shop", "order", next.order_id] });
  };
  const onError = (e: Error) => {
    setActionError(e.message);
    // the appointment may have changed elsewhere; show its current state
    qc.invalidateQueries({ queryKey: ["admin", "shop", "appointments", "detail", a.id] });
  };

  const move = useMutation({
    mutationFn: (s: BookingSlot) => adminApi.shop.moveAppointment(a.id, s.start_utc),
    onMutate: () => setActionError(null),
    onSuccess: (next) => {
      adopt(next);
      setMoving(false);
      setSlot(null);
    },
    onError: (e: Error) => {
      // The original time is kept; offer the times as they are now.
      const code = e instanceof ApiError ? (e.body as { code?: string })?.code : "";
      setActionError(
        code === "slot_taken"
          ? "This time is not free any more. The appointment keeps its original time."
          : `${e.message}. The appointment keeps its original time.`,
      );
      setSlot(null);
      qc.invalidateQueries({ queryKey: availabilityKey });
      qc.invalidateQueries({ queryKey: ["admin", "shop", "appointments", "detail", a.id] });
    },
  });
  const cancel = useMutation({
    mutationFn: () => adminApi.shop.cancelAppointment(a.id, cancelNote),
    onMutate: () => setActionError(null),
    onSuccess: (next) => {
      adopt(next);
      setCancelling(false);
      setCancelNote("");
      setNote(next.note);
    },
    onError,
  });
  const complete = useMutation({
    mutationFn: () => adminApi.shop.completeAppointment(a.id),
    onMutate: () => setActionError(null),
    onSuccess: adopt,
    onError,
  });
  const saveNote = useMutation({
    mutationFn: () => adminApi.shop.setAppointmentNote(a.id, note),
    onMutate: () => setNoteSaved(false),
    onSuccess: (next) => {
      adopt(next);
      setNote(next.note);
      setNoteSaved(true);
    },
  });
  const clearReview = useMutation({
    mutationFn: () => adminApi.shop.clearAppointmentReview(a.id),
    onMutate: () => setActionError(null),
    onSuccess: adopt,
    onError,
  });

  const busy = move.isPending || cancel.isPending || complete.isPending;
  const money = (minor: number) => formatPrice(minor, shop?.currency ?? "MKD", lang);
  const date = localDate(new Date(a.start_utc), a.calendar_tz);

  return (
    <div className="max-w-5xl space-y-6">
      <div>
        <Link to="/admin/appointments" className="text-sm text-(--color-accent)">
          ← Appointments
        </Link>
        <div className="flex flex-wrap items-center gap-3 mt-2">
          <h1 className="text-2xl font-bold">Appointment #{a.id}</h1>
          <AppointmentStatusBadge status={a.status} />
          <PaymentBadge state={a.payment_state} />
        </div>
      </div>

      {a.needs_review && (
        <div
          role="alert"
          className="rounded border px-4 py-3 text-sm flex flex-wrap items-center gap-3"
          style={{
            borderColor: "var(--color-destructive)",
            background: "color-mix(in srgb, var(--color-destructive) 10%, transparent)",
          }}
        >
          <span className="flex-1">Needs review: {a.needs_review}</span>
          <button
            type="button"
            onClick={() => clearReview.mutate()}
            disabled={clearReview.isPending}
            className="px-3 py-1.5 rounded text-sm border border-(--color-border) bg-(--color-bg-surface) disabled:opacity-50"
          >
            {clearReview.isPending ? "Clearing…" : "Clear review"}
          </button>
        </div>
      )}

      <div className="grid gap-6 lg:grid-cols-3">
        <div className="lg:col-span-2 space-y-6">
          <section className={sectionCls}>
            <dl className="grid grid-cols-[max-content_1fr] gap-x-6 gap-y-2 text-sm">
              <dt className="text-(--color-muted)">When</dt>
              <dd>
                <strong>{when}</strong> <span className="text-(--color-muted)">({a.calendar_tz})</span>
              </dd>
              <dt className="text-(--color-muted)">Duration</dt>
              <dd>{a.duration_min} min</dd>
              <dt className="text-(--color-muted)">Service</dt>
              <dd>{a.product_title || serviceName(a.product_id)}</dd>
              <dt className="text-(--color-muted)">Person</dt>
              <dd>{person(a.calendar_id)}</dd>
              <dt className="text-(--color-muted)">Price</dt>
              <dd>
                {money(a.base_minor + a.fee_minor)}
                {a.fee_minor > 0 && (
                  <span className="text-(--color-muted)">
                    {" "}
                    ({money(a.base_minor)} + {money(a.fee_minor)} fee)
                  </span>
                )}
              </dd>
              <dt className="text-(--color-muted)">Order</dt>
              <dd>
                {a.order_id ? (
                  <>
                    <Link to={`/admin/orders/${a.order_id}`} className="text-(--color-accent) hover:underline">
                      #{a.order_number}
                    </Link>{" "}
                    {a.order_status && <StatusBadge status={a.order_status} />}
                  </>
                ) : (
                  <span className="text-(--color-muted)">None</span>
                )}
              </dd>
              {a.pay_by && a.status === "pending" && (
                <>
                  <dt className="text-(--color-muted)">Pay by</dt>
                  <dd>{formatInstant(a.pay_by, a.calendar_tz)}</dd>
                </>
              )}
              <dt className="text-(--color-muted)">Booked</dt>
              <dd>
                {formatInstant(a.created_at, a.calendar_tz)}
                <span className="text-(--color-muted)"> · {a.source === "admin" ? "by the admin" : a.source}</span>
              </dd>
            </dl>
          </section>

          <section className={sectionCls}>
            <h2 className="text-sm font-semibold">Actions</h2>
            {actions.length === 0 ? (
              <p className="text-sm text-(--color-muted)">
                This appointment is {a.status}; it cannot be changed.
              </p>
            ) : (
              <div className="flex flex-wrap gap-2">
                <button
                  type="button"
                  disabled={busy}
                  onClick={() => {
                    setMoving((m) => !m);
                    setCancelling(false);
                    setSlot(null);
                  }}
                  className="px-4 py-2 rounded text-sm btn-accent disabled:opacity-50"
                >
                  Move
                </button>
                <button
                  type="button"
                  disabled={busy}
                  onClick={() => {
                    if (confirm("Mark this appointment completed?")) complete.mutate();
                  }}
                  className="px-4 py-2 rounded text-sm border border-(--color-border) hover:bg-(--color-bg) disabled:opacity-50"
                >
                  Complete
                </button>
                <button
                  type="button"
                  disabled={busy}
                  onClick={() => {
                    setCancelling((c) => !c);
                    setMoving(false);
                  }}
                  className="px-4 py-2 rounded text-sm border border-(--color-destructive) text-(--color-destructive) disabled:opacity-50"
                >
                  Cancel appointment
                </button>
              </div>
            )}

            {moving && actions.includes("move") && (
              <div className="border border-(--color-border) rounded p-3 space-y-3">
                <p className="text-sm text-(--color-muted)">
                  Pick a new time with {person(a.calendar_id)} for the same service. To change the
                  person, cancel this appointment and book a new one.
                </p>
                <SlotPicker
                  productId={a.product_id}
                  calendarId={a.calendar_id}
                  tz={a.calendar_tz}
                  exclude={a.id}
                  initialDate={date}
                  selected={slot}
                  onSelect={setSlot}
                />
                <div className="flex flex-wrap items-center gap-3">
                  <button
                    type="button"
                    disabled={!slot || move.isPending}
                    onClick={() => slot && move.mutate(slot)}
                    className="px-4 py-2 rounded text-sm btn-accent disabled:opacity-50"
                  >
                    {move.isPending
                      ? "Moving…"
                      : slot
                        ? `Move to ${formatSlot(slot.start_utc, slot.end_utc, a.calendar_tz)}`
                        : "Move"}
                  </button>
                  <button
                    type="button"
                    onClick={() => setMoving(false)}
                    className="text-sm text-(--color-muted) hover:text-(--color-text)"
                  >
                    Close
                  </button>
                </div>
              </div>
            )}

            {cancelling && actions.includes("cancel") && (
              <div className="border border-(--color-border) rounded p-3 space-y-3">
                <p className="text-sm">
                  Cancel this appointment? Its time becomes free again. The order is not changed;
                  refund the buyer yourself if needed.
                </p>
                <textarea
                  aria-label="Cancellation note"
                  value={cancelNote}
                  onChange={(e) => setCancelNote(e.target.value)}
                  rows={2}
                  className={inputCls}
                  placeholder="Note (optional, added to the internal note)"
                />
                <div className="flex gap-3 items-center">
                  <button
                    type="button"
                    disabled={cancel.isPending}
                    onClick={() => cancel.mutate()}
                    className="px-4 py-2 rounded text-sm border border-(--color-destructive) text-(--color-destructive) disabled:opacity-50"
                  >
                    {cancel.isPending ? "Cancelling…" : "Yes, cancel it"}
                  </button>
                  <button
                    type="button"
                    onClick={() => setCancelling(false)}
                    className="text-sm text-(--color-muted) hover:text-(--color-text)"
                  >
                    Keep it
                  </button>
                </div>
              </div>
            )}

            {actionError && (
              <p role="alert" className="text-sm text-(--color-destructive)">
                {actionError}
              </p>
            )}
          </section>
        </div>

        <div className="space-y-6">
          <section className={`${sectionCls} text-sm`}>
            <h2 className="font-semibold">Customer</h2>
            <p>
              {a.customer_name || "—"}
              {a.guest && <span className="text-(--color-muted)"> · Guest</span>}
            </p>
            {a.customer_email && (
              <p>
                <a href={`mailto:${a.customer_email}`} className="text-(--color-accent) hover:underline">
                  {a.customer_email}
                </a>
              </p>
            )}
            {a.customer_phone && (
              <p>
                <a href={`tel:${a.customer_phone}`} className="text-(--color-accent) hover:underline">
                  {a.customer_phone}
                </a>
              </p>
            )}
          </section>

          <section className={sectionCls}>
            <h2 className="text-sm font-semibold">Internal note</h2>
            <textarea
              aria-label="Internal note"
              value={note}
              onChange={(e) => {
                setNote(e.target.value);
                setNoteSaved(false);
              }}
              rows={4}
              className={inputCls}
              placeholder="Only visible in the admin"
            />
            <div className="flex items-center gap-3">
              <button
                type="button"
                onClick={() => saveNote.mutate()}
                disabled={saveNote.isPending || note === a.note}
                className="px-4 py-2 rounded text-sm btn-accent disabled:opacity-50"
              >
                {saveNote.isPending ? "Saving…" : "Save"}
              </button>
              {noteSaved && <span className="text-sm text-(--color-success)">Saved ✓</span>}
              {saveNote.error && (
                <span role="alert" className="text-sm text-(--color-destructive)">
                  {saveNote.error.message}
                </span>
              )}
            </div>
          </section>
        </div>
      </div>
    </div>
  );
}
