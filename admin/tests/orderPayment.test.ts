import { test } from "node:test";
import assert from "node:assert/strict";
import {
  paymentState,
  paymentLabel,
  nextStatuses,
  paymentRequired,
  appointmentWhen,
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
