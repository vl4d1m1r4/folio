import { useQuery } from "@tanstack/react-query";
import { adminApi, api } from "../../api/client";
import type { OrderStatus } from "../../api/types";
import { PAYMENT_STATE_LABELS, type PaymentState } from "./orderPayment";
import { APPOINTMENT_STATUS_LABELS } from "./booking/appointments";

/** Admin (English) labels of the order statuses, in lifecycle order. */
export const STATUS_LABELS: Record<OrderStatus, string> = {
  awaiting_fulfillment: "Awaiting fulfilment",
  shipped: "Shipped",
  completed: "Completed",
  cancelled: "Cancelled",
  refunded: "Refunded",
};

const STATUS_COLOR: Record<OrderStatus, string> = {
  awaiting_fulfillment: "var(--color-warning)",
  shipped: "var(--color-accent)",
  completed: "var(--color-success)",
  cancelled: "var(--color-muted)",
  refunded: "var(--color-destructive)",
};

export function StatusBadge({ status }: { status: OrderStatus }) {
  const color = STATUS_COLOR[status] ?? "var(--color-muted)";
  return (
    <span
      className="inline-block text-xs px-2 py-0.5 rounded-full border whitespace-nowrap"
      style={{ color, borderColor: color }}
    >
      {STATUS_LABELS[status] ?? status}
    </span>
  );
}

const PAYMENT_COLOR: Record<PaymentState, string> = {
  paid: "var(--color-success)",
  unpaid: "var(--color-warning)",
  review: "var(--color-destructive)",
  on_delivery: "var(--color-muted)",
  none: "var(--color-muted)",
};

export function PaymentBadge({ state }: { state: PaymentState }) {
  const color = PAYMENT_COLOR[state];
  return (
    <span
      className="inline-block text-xs px-2 py-0.5 rounded-full border whitespace-nowrap"
      style={{ color, borderColor: color }}
    >
      {PAYMENT_STATE_LABELS[state]}
    </span>
  );
}

export { paymentLabel } from "./orderPayment";

/** Public /config/shop, shared under the ["shopConfig"] key. */
export function useShopConfig() {
  return useQuery({ queryKey: ["shopConfig"], queryFn: api.getShopConfig });
}

/** Shown while email is not configured, so order emails are not sent. */
export function EmailNotConfiguredBanner() {
  const { data: settings } = useQuery({
    queryKey: ["admin", "settings"],
    queryFn: adminApi.getSettings,
  });
  if (!settings || settings.email_status?.configured) return null;
  return (
    <div
      role="status"
      className="mb-4 rounded border px-4 py-3 text-sm"
      style={{
        borderColor: "var(--color-warning)",
        color: "var(--color-text)",
        background: "color-mix(in srgb, var(--color-warning) 10%, transparent)",
      }}
    >
      Order emails are not being sent. Configure email (SMTP or Microsoft
      Graph) to send confirmations to buyers and new-order alerts to you.
    </div>
  );
}

/** Amber "saved, but…" notice with a dismiss button. */
export function WarningNotice({
  message,
  onDismiss,
}: {
  message: string;
  onDismiss?: () => void;
}) {
  return (
    <div
      role="alert"
      className="flex items-start gap-3 rounded border px-4 py-3 text-sm"
      style={{
        borderColor: "var(--color-warning)",
        color: "var(--color-text)",
        background: "color-mix(in srgb, var(--color-warning) 10%, transparent)",
      }}
    >
      <span className="flex-1">{message}</span>
      {onDismiss && (
        <button
          type="button"
          onClick={onDismiss}
          aria-label="Dismiss"
          className="text-(--color-muted) hover:text-(--color-text) leading-none"
        >
          ×
        </button>
      )}
    </div>
  );
}

const APPOINTMENT_COLOR: Record<string, string> = {
  held: "var(--color-muted)",
  pending: "var(--color-warning)",
  confirmed: "var(--color-accent)",
  completed: "var(--color-success)",
  cancelled: "var(--color-muted)",
  expired: "var(--color-muted)",
};

export function AppointmentStatusBadge({ status }: { status: string }) {
  const color = APPOINTMENT_COLOR[status] ?? "var(--color-muted)";
  return (
    <span
      className="inline-block text-xs px-2 py-0.5 rounded-full border whitespace-nowrap"
      style={{ color, borderColor: color }}
    >
      {APPOINTMENT_STATUS_LABELS[status] ?? status}
    </span>
  );
}
