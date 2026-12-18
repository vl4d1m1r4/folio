import { useState } from "react";
import { Link, useParams } from "react-router-dom";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { adminApi } from "../../api/client";
import type { Order, OrderLine, OrderStatus, Staff } from "../../api/types";
import { formatPrice } from "../../utils/price";
import {
  STATUS_LABELS,
  PaymentBadge,
  StatusBadge,
  paymentLabel,
} from "../../components/admin/shopShared";
import {
  LATE_PAYMENT_CONFIRM,
  appointmentWhen,
  canRecordLatePayment,
  canCheckWithBank,
  markPaidConfirm,
  nextStatuses,
  paymentRequired,
  paymentState,
} from "../../components/admin/orderPayment";

const ACTION_LABEL: Partial<Record<OrderStatus, string>> = {
  shipped: "Mark shipped",
  completed: "Complete",
  cancelled: "Cancel order",
  refunded: "Mark refunded",
};
const CONFIRM: Partial<Record<OrderStatus, string>> = {
  cancelled: "Cancel this order? Its reserved stock is released.",
  refunded: "Mark this order as refunded?",
};

const inputCls =
  "border border-(--color-border) rounded px-3 py-2 w-full text-sm bg-(--color-bg) text-(--color-text) focus:outline-none focus:ring-2 focus:ring-(--color-accent)";

const staffName = (s: Staff | undefined, lang: string) =>
  s?.translations.find((t) => t.lang_code === lang)?.name ||
  s?.translations.find((t) => t.name)?.name ||
  "";

const vatPercent = (bp: number) => `${bp / 100} %`;

export default function OrderDetailPage() {
  const { id } = useParams<{ id: string }>();
  const orderId = Number(id);
  const { data: order, isLoading, error } = useQuery({
    queryKey: ["admin", "shop", "order", orderId],
    queryFn: () => adminApi.shop.getOrder(orderId),
    enabled: Number.isInteger(orderId) && orderId > 0,
  });

  if (isLoading)
    return <div className="p-6 text-(--color-muted)">Loading…</div>;
  if (error || !order)
    return (
      <div className="space-y-4">
        <Link to="/admin/orders" className="text-sm text-(--color-accent)">
          ← Orders
        </Link>
        <p className="text-(--color-destructive) text-sm">
          {error?.message ?? "Order not found"}
        </p>
      </div>
    );
  return <OrderView key={order.id} order={order} />;
}

function OrderView({ order }: { order: Order }) {
  const qc = useQueryClient();
  const money = (minor: number) => formatPrice(minor, order.currency, order.lang || "en");
  const [statusNote, setStatusNote] = useState("");
  const [actionError, setActionError] = useState<string | null>(null);
  const [note, setNote] = useState(order.internal_note);
  const [noteSaved, setNoteSaved] = useState(false);

  const adopt = (o: Order) => {
    qc.setQueryData(["admin", "shop", "order", o.id], o);
    qc.invalidateQueries({ queryKey: ["admin", "shop", "orders"] });
  };

  const statusMutation = useMutation({
    mutationFn: (to: OrderStatus) =>
      adminApi.shop.setOrderStatus(order.id, to, statusNote),
    onMutate: () => setActionError(null),
    onSuccess: (o) => {
      adopt(o);
      setStatusNote("");
      // shipping and cancelling move stock
      qc.invalidateQueries({ queryKey: ["admin", "shop", "stock"] });
    },
    onError: (e: Error) => {
      setActionError(e.message);
      // e.g. a 422: the order changed elsewhere; show its current state
      qc.invalidateQueries({ queryKey: ["admin", "shop", "order", order.id] });
    },
  });

  const noteMutation = useMutation({
    mutationFn: () => adminApi.shop.setOrderNote(order.id, note),
    onMutate: () => setNoteSaved(false),
    onSuccess: (o) => {
      adopt(o);
      setNote(o.internal_note);
      setNoteSaved(true);
    },
  });

  const paidMutation = useMutation({
    mutationFn: () => adminApi.shop.markOrderPaid(order.id),
    onMutate: () => setActionError(null),
    onSuccess: (o) => {
      adopt(o);
      qc.invalidateQueries({ queryKey: ["admin", "shop", "appointments"] });
    },
    onError: (e: Error) => setActionError(e.message),
  });

  const [checkNote, setCheckNote] = useState<string | null>(null);
  const checkMutation = useMutation({
    mutationFn: () => adminApi.shop.checkOrderPayment(order.id),
    onMutate: () => {
      setActionError(null);
      setCheckNote(null);
    },
    onSuccess: (o) => {
      adopt(o);
      setCheckNote(o.paid_at ? "The bank confirmed the payment." : "The bank has no payment for this order yet.");
      qc.invalidateQueries({ queryKey: ["admin", "shop", "appointments"] });
    },
    onError: (e: Error) => setActionError(e.message),
  });

  const { data: staff = [] } = useQuery({
    queryKey: ["admin", "staff"],
    queryFn: adminApi.listStaff,
    enabled: order.lines.some((l) => l.appointment),
  });
  const { data: calendars = [] } = useQuery({
    queryKey: ["admin", "shop", "calendars"],
    queryFn: adminApi.listCalendars,
    enabled: order.lines.some((l) => l.appointment),
  });
  /** Person of an appointment: staff name, else the calendar name, else #id. */
  const personOf = (calendarId: number) =>
    staffName(staff.find((s) => s.calendar_id === calendarId), order.lang) ||
    calendars.find((c) => c.id === calendarId)?.name ||
    `#${calendarId}`;

  const state = paymentState(order);
  const blocked = paymentRequired(order);
  const next = nextStatuses(order);
  const a = order.address;
  const markPaid = () => {
    if (confirm(markPaidConfirm(order))) paidMutation.mutate();
  };
  const latePayment = canRecordLatePayment(order);
  const recordLatePayment = () => {
    if (confirm(LATE_PAYMENT_CONFIRM)) paidMutation.mutate();
  };

  return (
    <div className="max-w-5xl space-y-6">
      <div>
        <Link to="/admin/orders" className="text-sm text-(--color-accent)">
          ← Orders
        </Link>
        <div className="flex flex-wrap items-center gap-3 mt-2">
          <h1 className="text-2xl font-bold">Order #{order.number}</h1>
          <StatusBadge status={order.status} />
          <PaymentBadge state={state} />
          <span className="text-sm text-(--color-muted)">
            {new Date(order.created_at).toLocaleString()}
          </span>
        </div>
      </div>

      {state === "review" && (
        <div
          role="alert"
          className="rounded border px-4 py-3 text-sm"
          style={{
            borderColor: "var(--color-destructive)",
            background:
              "color-mix(in srgb, var(--color-destructive) 10%, transparent)",
          }}
        >
          A payment was recorded after this order was cancelled. Check it and
          refund the buyer if needed.
        </div>
      )}
      {state === "unpaid" && order.status !== "cancelled" && (
        <div
          role="status"
          className="rounded border px-4 py-3 text-sm flex flex-wrap items-center gap-3"
          style={{
            borderColor: "var(--color-warning)",
            background:
              "color-mix(in srgb, var(--color-warning) 10%, transparent)",
          }}
        >
          <span>
            This order is not paid yet
            {blocked ? "; it cannot be completed or shipped until it is" : ""}.
          </span>
          <button
            type="button"
            onClick={markPaid}
            disabled={paidMutation.isPending}
            className="px-4 py-2 rounded text-sm btn-accent disabled:opacity-50"
          >
            {paidMutation.isPending ? "Saving…" : "Mark paid"}
          </button>
        </div>
      )}

      <div className="grid gap-6 lg:grid-cols-3">
        <div className="lg:col-span-2 space-y-6">
          <section className="bg-(--color-bg-surface) border border-(--color-border) rounded-lg overflow-x-auto">
            <table className="min-w-full text-sm">
              <thead className="bg-(--color-bg) text-xs uppercase text-(--color-muted)">
                <tr>
                  <th className="px-4 py-2 text-left font-medium">Item</th>
                  <th className="px-4 py-2 text-right font-medium">Qty</th>
                  <th className="px-4 py-2 text-right font-medium">Unit price</th>
                  <th className="px-4 py-2 text-right font-medium">VAT</th>
                  <th className="px-4 py-2 text-right font-medium">Total</th>
                </tr>
              </thead>
              <tbody className="divide-y divide-(--color-border)">
                {order.lines.map((l, i) => (
                  <tr key={i}>
                    <td className="px-4 py-2">
                      <div>{l.title}</div>
                      <div className="text-xs text-(--color-muted) font-mono">
                        {l.sku}
                      </div>
                      {l.appointment && (
                        <AppointmentRow l={l} person={personOf(l.appointment.calendar_id)} />
                      )}
                    </td>
                    <td className="px-4 py-2 text-right">{l.qty}</td>
                    <td className="px-4 py-2 text-right whitespace-nowrap">
                      {money(l.unit_price_minor)}
                    </td>
                    <td className="px-4 py-2 text-right whitespace-nowrap">
                      {money(l.vat_minor)}{" "}
                      <span className="text-xs text-(--color-muted)">
                        ({vatPercent(l.vat_rate_bp)})
                      </span>
                    </td>
                    <td className="px-4 py-2 text-right whitespace-nowrap">
                      {money(l.line_total_minor)}
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
            <dl className="border-t border-(--color-border) px-4 py-3 text-sm space-y-1">
              <div className="flex justify-between">
                <dt>Subtotal</dt>
                <dd>{money(order.subtotal_minor)}</dd>
              </div>
              <div className="flex justify-between">
                <dt>
                  Shipping
                  {order.shipping_zone && (
                    <span className="text-(--color-muted)">
                      {" "}
                      ({order.shipping_zone})
                    </span>
                  )}
                </dt>
                <dd>
                  {money(order.shipping_minor)}{" "}
                  <span className="text-xs text-(--color-muted)">
                    (VAT {money(order.shipping_vat_minor)})
                  </span>
                </dd>
              </div>
              <div className="flex justify-between text-(--color-muted)">
                <dt>VAT included</dt>
                <dd>{money(order.vat_total_minor)}</dd>
              </div>
              <div className="flex justify-between font-semibold text-base pt-1">
                <dt>Total</dt>
                <dd>{money(order.total_minor)}</dd>
              </div>
            </dl>
          </section>

          <section className="bg-(--color-bg-surface) border border-(--color-border) rounded-lg p-4 space-y-3">
            <h2 className="text-sm font-semibold">Status</h2>
            {next.length === 0 ? (
              <p className="text-sm text-(--color-muted)">
                {STATUS_LABELS[order.status]} is final; no further changes.
              </p>
            ) : (
              <>
                <input
                  type="text"
                  aria-label="Status note"
                  value={statusNote}
                  onChange={(e) => setStatusNote(e.target.value)}
                  placeholder="Note for the history (optional)"
                  className={inputCls}
                />
                <div className="flex flex-wrap gap-2">
                  {next.map((to) => {
                    const danger = to === "cancelled" || to === "refunded";
                    const needsPayment =
                      blocked && (to === "shipped" || to === "completed");
                    return (
                      <button
                        key={to}
                        type="button"
                        disabled={statusMutation.isPending || needsPayment}
                        title={needsPayment ? "Mark the order paid first" : undefined}
                        onClick={() => {
                          let q = CONFIRM[to];
                          if (to === "refunded" && order.lines.some((l) => l.appointment))
                            q = "Mark this order as refunded? Its appointments that have not started yet are cancelled.";
                          if (q && !confirm(q)) return;
                          statusMutation.mutate(to);
                        }}
                        className={
                          danger
                            ? "px-4 py-2 rounded text-sm border border-(--color-destructive) text-(--color-destructive) disabled:opacity-50"
                            : "px-4 py-2 rounded text-sm btn-accent disabled:opacity-50"
                        }
                      >
                        {ACTION_LABEL[to] ?? STATUS_LABELS[to]}
                      </button>
                    );
                  })}
                </div>
              </>
            )}
            {actionError && (
              <p role="alert" className="text-sm text-(--color-destructive)">
                {actionError}
              </p>
            )}
            <h3 className="text-sm font-semibold pt-2">History</h3>
            <ol className="text-sm space-y-1">
              {order.events.map((e, i) => (
                <li key={i} className="flex flex-wrap gap-x-2">
                  <span className="text-(--color-muted) whitespace-nowrap">
                    {new Date(e.created_at).toLocaleString()}
                  </span>
                  <span>
                    {e.from_status
                      ? `${STATUS_LABELS[e.from_status] ?? e.from_status} → ${STATUS_LABELS[e.to_status] ?? e.to_status}`
                      : `Placed: ${STATUS_LABELS[e.to_status] ?? e.to_status}`}
                  </span>
                  {e.note && (
                    <span className="text-(--color-muted)">— {e.note}</span>
                  )}
                </li>
              ))}
            </ol>
            {order.attempts?.length > 0 && (
              <>
                <h3 className="text-sm font-semibold pt-2">Payment attempts</h3>
                <table className="w-full text-sm">
                  <thead>
                    <tr className="text-left text-xs text-(--color-muted)">
                      <th className="pr-3 font-medium">Time</th>
                      <th className="pr-3 font-medium">Provider</th>
                      <th className="pr-3 font-medium">Mode</th>
                      <th className="pr-3 font-medium">Status</th>
                      <th className="font-medium">Bank ref</th>
                    </tr>
                  </thead>
                  <tbody>
                    {order.attempts.map((a) => (
                      <tr key={a.id}>
                        <td className="pr-3 whitespace-nowrap">
                          {new Date(a.created_at).toLocaleString()}
                        </td>
                        <td className="pr-3">{a.provider}</td>
                        <td className="pr-3">{a.mode}</td>
                        <td className="pr-3">{a.status}</td>
                        <td className="font-mono">{a.bank_ref || "—"}</td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </>
            )}
          </section>
        </div>

        <div className="space-y-6">
          <section className="bg-(--color-bg-surface) border border-(--color-border) rounded-lg p-4 text-sm space-y-3">
            <div>
              <h2 className="font-semibold mb-1">Buyer</h2>
              <p>{order.buyer.name}</p>
              <p>
                <a
                  href={`mailto:${order.buyer.email}`}
                  className="text-(--color-accent) hover:underline"
                >
                  {order.buyer.email}
                </a>
              </p>
              {order.buyer.phone && <p>{order.buyer.phone}</p>}
            </div>
            {(order.needs_shipping || a.line1) && (
            <div>
              <h2 className="font-semibold mb-1">Address</h2>
              <p>{a.line1}</p>
              {a.line2 && <p>{a.line2}</p>}
              <p>
                {[a.postal_code, a.city].filter(Boolean).join(" ")}
              </p>
              <p>{a.country}</p>
            </div>
            )}
            <div>
              <h2 className="font-semibold mb-1">Payment</h2>
              <p>{paymentLabel(order.payment_method)}</p>
              {canCheckWithBank(order) && (
                <div className="mt-2">
                  <button
                    type="button"
                    onClick={() => checkMutation.mutate()}
                    disabled={checkMutation.isPending}
                    className="px-3 py-1 rounded text-xs border border-(--color-border) hover:bg-(--color-bg) disabled:opacity-50"
                  >
                    {checkMutation.isPending ? "Checking…" : "Check with bank"}
                  </button>
                  {checkNote && (
                    <p role="status" className="text-xs text-(--color-muted) mt-1">
                      {checkNote}
                    </p>
                  )}
                </div>
              )}
              {order.paid_at ? (
                <p className="text-(--color-muted)">
                  Paid {new Date(order.paid_at).toLocaleString()}
                </p>
              ) : (
                (state === "unpaid" || latePayment) && (
                  <button
                    type="button"
                    onClick={latePayment ? recordLatePayment : markPaid}
                    disabled={paidMutation.isPending}
                    className="mt-2 px-3 py-1 rounded text-xs border border-(--color-border) hover:bg-(--color-bg) disabled:opacity-50"
                  >
                    {latePayment ? "Record late payment" : "Mark paid"}
                  </button>
                )
              )}
            </div>
            {order.note && (
              <div>
                <h2 className="font-semibold mb-1">Buyer's note</h2>
                <p className="whitespace-pre-wrap">{order.note}</p>
              </div>
            )}
          </section>

          <section className="bg-(--color-bg-surface) border border-(--color-border) rounded-lg p-4 space-y-2">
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
                onClick={() => noteMutation.mutate()}
                disabled={noteMutation.isPending || note === order.internal_note}
                className="px-4 py-2 rounded text-sm btn-accent disabled:opacity-50"
              >
                {noteMutation.isPending ? "Saving…" : "Save"}
              </button>
              {noteSaved && (
                <span className="text-sm text-(--color-success)">Saved ✓</span>
              )}
              {noteMutation.error && (
                <span role="alert" className="text-sm text-(--color-destructive)">
                  {noteMutation.error.message}
                </span>
              )}
            </div>
          </section>
        </div>
      </div>
    </div>
  );
}

/** The booked time of a line: person, local time, zone, status. */
function AppointmentRow({ l, person }: { l: OrderLine; person: string }) {
  const ap = l.appointment!;
  return (
    <div className="mt-1 text-xs">
      <Link
        to={`/admin/appointments/${ap.id}`}
        className="text-(--color-accent) hover:underline"
      >
        {person} · {appointmentWhen(ap.start_utc, ap.calendar_tz)} (
        {ap.calendar_tz})
      </Link>{" "}
      <span className="text-(--color-muted)">
        {ap.duration_min} min · {ap.status}
        {ap.needs_review ? " · needs review" : ""}
      </span>
    </div>
  );
}
