import type { OrderStatus } from "../../api/types";

export type PaymentState =
  | "paid"
  | "unpaid"
  | "review"
  | "on_delivery"
  | "none";

interface PaymentFields {
  paid_at: string | null;
  payment_review: boolean;
  payment_method: string;
  status: OrderStatus;
}

/** Review wins: a payment that came in after cancellation needs a look. */
export function paymentState(o: PaymentFields): PaymentState {
  if (o.payment_review) return "review";
  if (o.paid_at) return "paid";
  if (o.status === "cancelled") return "none";
  // Cash on delivery is paid at the door; commerce stamps paid_at on completion.
  if (o.payment_method === "cod") return "on_delivery";
  return "unpaid";
}

/**
 * A bank transfer that arrives after the order was cancelled (the sweeper
 * cancels unpaid bookings) can still be recorded: commerce keeps the order
 * cancelled, flags it for review and emails the owner.
 */
export function canRecordLatePayment(o: PaymentFields): boolean {
  return (
    o.status === "cancelled" &&
    o.payment_method === "bank_transfer" &&
    !o.paid_at &&
    !o.payment_review
  );
}

/** "Check with bank" is offered for an unpaid card order with an attempt. */
export function canCheckWithBank(
  o: PaymentFields & { attempts?: unknown[] | null },
): boolean {
  return o.payment_method === "card" && !o.paid_at && (o.attempts?.length ?? 0) > 0;
}

export const LATE_PAYMENT_CONFIRM =
  "Record a late payment? The order stays cancelled; it will be flagged for review and you will get an email.";

/**
 * Confirm text for "Mark paid". Past the earliest pending pay_by commerce
 * first cancels the order for non-payment, so the payment only flags it.
 */
export function markPaidConfirm(
  o: { lines: { appointment?: { status: string; pay_by: string | null } | null }[] },
  now: Date = new Date(),
): string {
  const due = o.lines.some((l) => {
    const a = l.appointment;
    return a?.status === "pending" && a.pay_by !== null && new Date(a.pay_by) <= now;
  });
  return due
    ? "Mark this order as paid? Its payment deadline has passed: the order will be cancelled for non-payment and flagged for review, and you will get an email."
    : "Mark this order as paid? The buyer is told that it is paid.";
}

export const PAYMENT_STATE_LABELS: Record<PaymentState, string> = {
  paid: "Paid",
  unpaid: "Unpaid",
  review: "Needs review",
  on_delivery: "On delivery",
  none: "—",
};

/** "cod" → "Cash on delivery"; other methods are shown as stored. */
export function paymentLabel(method: string): string {
  if (method === "cod") return "Cash on delivery";
  if (method === "bank_transfer") return "Bank transfer";
  if (method === "card") return "Card";
  return method;
}

/** Where an order may go from `status`; shipped vs completed follows needs_shipping. Mirrors commerce. */
export function nextStatuses(o: {
  status: OrderStatus;
  needs_shipping: boolean;
}): OrderStatus[] {
  switch (o.status) {
    case "awaiting_fulfillment":
      return [o.needs_shipping ? "shipped" : "completed", "cancelled"];
    case "shipped":
      return ["completed"];
    case "completed":
      return ["refunded"];
    default:
      return [];
  }
}

/** Commerce refuses shipped/completed while an appointment awaits payment. */
export function paymentRequired(o: {
  paid_at: string | null;
  lines: { appointment?: { status: string } | null }[];
}): boolean {
  return !o.paid_at && o.lines.some((l) => l.appointment?.status === "pending");
}

/** Local date and time of an instant in an IANA zone. */
export function appointmentWhen(utc: string, tz: string): string {
  try {
    return new Intl.DateTimeFormat("en-GB", {
      dateStyle: "medium",
      timeStyle: "short",
      timeZone: tz,
    }).format(new Date(utc));
  } catch {
    return new Date(utc).toLocaleString();
  }
}
