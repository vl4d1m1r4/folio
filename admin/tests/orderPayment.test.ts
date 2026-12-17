import { test } from "node:test";
import assert from "node:assert/strict";
import {
  paymentState,
  paymentLabel,
  nextStatuses,
  paymentRequired,
  appointmentWhen,
  canRecordLatePayment,
  markPaidConfirm,
} from "../src/components/admin/orderPayment.ts";

const base = {
  status: "awaiting_fulfillment" as const,
  paid_at: null,
  payment_review: false,
  payment_method: "bank_transfer",
  needs_shipping: true,
  lines: [] as { appointment?: { status: string } | null }[],
};

test("paymentState", () => {
  assert.equal(paymentState({ ...base }), "unpaid");
  assert.equal(paymentState({ ...base, paid_at: "2026-12-16T10:00:00Z" }), "paid");
  assert.equal(
    paymentState({ ...base, paid_at: "2026-12-16T10:00:00Z", payment_review: true }),
    "review",
  );
  assert.equal(paymentState({ ...base, payment_review: true }), "review");
});

test("paymentState: cash on delivery is on delivery, not unpaid", () => {
  const cod = { ...base, payment_method: "cod" };
  assert.equal(paymentState(cod), "on_delivery");
  assert.equal(paymentState({ ...cod, paid_at: "2026-12-16T10:00:00Z" }), "paid");
  assert.equal(paymentState({ ...cod, payment_review: true }), "review");
});

test("paymentState: a cancelled order never paid shows none", () => {
  assert.equal(paymentState({ ...base, status: "cancelled" }), "none");
  assert.equal(paymentState({ ...base, status: "cancelled", payment_review: true }), "review");
  assert.equal(
    paymentState({ ...base, status: "cancelled", paid_at: "2026-12-16T10:00:00Z" }),
    "paid",
  );
});

test("paymentLabel", () => {
  assert.equal(paymentLabel("cod"), "Cash on delivery");
  assert.equal(paymentLabel("bank_transfer"), "Bank transfer");
  assert.equal(paymentLabel("x"), "x");
});

test("nextStatuses follows needs_shipping", () => {
  assert.deepEqual(nextStatuses({ ...base }), ["shipped", "cancelled"]);
  assert.deepEqual(nextStatuses({ ...base, needs_shipping: false }), [
    "completed",
    "cancelled",
  ]);
  assert.deepEqual(nextStatuses({ ...base, status: "shipped" }), ["completed"]);
  assert.deepEqual(nextStatuses({ ...base, status: "cancelled" }), []);
});

test("paymentRequired only for unpaid orders with a pending appointment", () => {
  const pending = { ...base, lines: [{ appointment: { status: "pending" } }] };
  assert.equal(paymentRequired(pending), true);
  assert.equal(paymentRequired({ ...pending, paid_at: "2026-12-16T10:00:00Z" }), false);
  assert.equal(paymentRequired({ ...base, lines: [{ appointment: null }] }), false);
});

test("appointmentWhen shows local time in the calendar zone", () => {
  const w = appointmentWhen("2026-12-16T16:30:00Z", "Europe/Skopje");
  assert.match(w, /17:30/);
  assert.match(w, /2026/);
});

test("canRecordLatePayment: a cancelled, unpaid bank transfer not in review", () => {
  const cancelled = { ...base, status: "cancelled" as const };
  assert.equal(canRecordLatePayment(cancelled), true);
  assert.equal(canRecordLatePayment({ ...base }), false);
  assert.equal(canRecordLatePayment({ ...cancelled, paid_at: "2026-12-16T10:00:00Z" }), false);
  assert.equal(canRecordLatePayment({ ...cancelled, payment_review: true }), false);
  assert.equal(canRecordLatePayment({ ...cancelled, payment_method: "cod" }), false);
});

test("markPaidConfirm: past pay_by warns of the cancellation", () => {
  const now = new Date("2026-12-10T12:00:00Z");
  const appt = (status: string, pay_by: string | null) => ({ appointment: { status, pay_by } });
  assert.match(markPaidConfirm({ lines: [] }, now), /buyer is told that it is paid/);
  assert.match(
    markPaidConfirm({ lines: [appt("pending", "2026-12-11T00:00:00Z")] }, now),
    /buyer is told that it is paid/,
  );
  const late = markPaidConfirm(
    { lines: [appt("pending", "2026-12-12T00:00:00Z"), appt("pending", "2026-12-10T11:00:00Z")] },
    now,
  );
  assert.match(late, /cancelled for non-payment/);
  assert.match(late, /flagged for review/);
  assert.doesNotMatch(late, /buyer is told that it is paid/);
  // Only pending appointments count.
  assert.match(
    markPaidConfirm({ lines: [appt("confirmed", "2026-12-01T00:00:00Z")] }, now),
    /buyer is told that it is paid/,
  );
});

test("canCheckWithBank: unpaid card orders with an attempt", async () => {
  const { canCheckWithBank } = await import("../src/components/admin/orderPayment.ts");
  const card = { ...base, payment_method: "card", attempts: [{ id: 1 }] };
  assert.equal(canCheckWithBank(card), true);
  assert.equal(canCheckWithBank({ ...card, status: "cancelled" as const }), true);
  assert.equal(canCheckWithBank({ ...card, paid_at: "2026-12-16T10:00:00Z" }), false);
  assert.equal(canCheckWithBank({ ...card, attempts: [] }), false);
  assert.equal(canCheckWithBank({ ...base, attempts: [{ id: 1 }] }), false);
});
