import { test } from "node:test";
import assert from "node:assert/strict";
import {
  cardFormPayload,
  notReadyText,
  type CardForm,
} from "../src/api/payments.ts";

const form: CardForm = {
  enabled: true,
  settings: {
    provider: "cpay",
    mode: "test",
    merchant_id: "m1",
    merchant_name: "Shop",
    checkout_url: "",
  },
  window_minutes: 30,
  secret: { password: "  hunter2 ", other: "" },
};

test("an untouched secret is sent as {}", () => {
  const p = cardFormPayload(form, false);
  assert.deepEqual(p.secret, {});
  assert.equal(p.window_minutes, 30);
  assert.equal(p.enabled, true);
});

test("a touched secret sends trimmed non-blank fields", () => {
  assert.deepEqual(cardFormPayload(form, true).secret, { password: "hunter2" });
});

test("not-ready reasons are readable", () => {
  assert.equal(notReadyText("secret_unreadable"), "Key unreadable, enter it again");
  assert.equal(notReadyText("weird"), "weird");
});

test("statusQueryWarning: halk without api credentials", async () => {
  const { statusQueryWarning } = await import("../src/api/payments.ts");
  assert.match(
    statusQueryWarning("halk", "test", false) ?? "",
    /Without API credentials, a payment is missed if the buyer doesn't return to the shop\./,
  );
  assert.equal(statusQueryWarning("halk", "test", true), null);
  assert.equal(statusQueryWarning("halk", "mock", false), null);
  assert.equal(statusQueryWarning("cpay", "test", false), null);
});
