import type { OrderStatus } from "../../api/types";

export type PaymentState = "paid" | "unpaid" | "review";

interface PaymentFields {
  paid_at: string | null;
  payment_review: boolean;
}

/** Review wins: a payment that came in after cancellation needs a look. */
export function paymentState(o: PaymentFields): PaymentState {
  if (o.payment_review) return "review";
  return o.paid_at ? "paid" : "unpaid";
}

export const PAYMENT_STATE_LABELS: Record<PaymentState, string> = {
  paid: "Paid",
  unpaid: "Unpaid",
  review: "Needs review",
};

/** "cod" → "Cash on delivery"; other methods are shown as stored. */
export function paymentLabel(method: string): string {
  if (method === "cod") return "Cash on delivery";
  if (method === "bank_transfer") return "Bank transfer";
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
