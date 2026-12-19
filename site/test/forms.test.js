import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import test from "node:test";
import vm from "node:vm";

function statusElement() {
  const classes = new Set(["hidden"]);
  return {
    textContent: "",
    classList: {
      add: (name) => classes.add(name),
      remove: (name) => classes.delete(name),
      contains: (name) => classes.has(name),
    },
  };
}

function contactFixture(name) {
  const success = statusElement();
  const error = statusElement();
  const submit = { disabled: false };
  const handlers = {};
  const attributes = new Map();
  const wrapper = {
    querySelector(selector) {
      if (selector === "[data-contact-success]") return success;
      if (selector === "[data-contact-error]") return error;
      return null;
    },
  };
  const form = {
    name,
    dataset: { error: `${name} fallback error` },
    parentElement: wrapper,
    style: {},
    closest: () => wrapper,
    querySelector: (selector) =>
      selector === 'button[type="submit"]' ? submit : null,
    addEventListener: (event, handler) => {
      handlers[event] = handler;
    },
    setAttribute: (key, value) => attributes.set(key, value),
    removeAttribute: (key) => attributes.delete(key),
    reset() {},
  };
  return { form, success, error, submit, handlers, attributes };
}

test("contact forms submit and report status within their own block", async () => {
  const source = await readFile(
    new URL("../src/site-assets/forms.js", import.meta.url),
    "utf8",
  );
  const first = contactFixture("first");
  const second = contactFixture("second");
  let ready;
  let requestCount = 0;

  const document = {
    addEventListener(event, handler) {
      if (event === "DOMContentLoaded") ready = handler;
    },
    querySelectorAll(selector) {
      return selector === "[data-contact-form]"
        ? [first.form, second.form]
        : [];
    },
    getElementById() {
      return null;
    },
  };

  class FakeFormData {
    constructor(form) {
      this.form = form;
    }
    entries() {
      return [
        ["first_name", this.form.name],
        ["email", `${this.form.name}@example.com`],
        ["message", "Hello"],
      ];
    }
  }

  vm.runInNewContext(source, {
    document,
    FormData: FakeFormData,
    // The honeypot's minimum fill wait: no real delay in tests.
    setTimeout: (fn) => fn(),
    fetch: async () => {
      requestCount += 1;
      return requestCount === 1
        ? { ok: true }
        : { ok: false, json: async () => ({ error: "Rejected" }) };
    },
  });
  ready();

  const event = { preventDefault() {} };
  await first.handlers.submit(event);
  assert.equal(first.form.style.display, "none");
  assert.equal(first.success.classList.contains("hidden"), false);
  assert.equal(second.success.classList.contains("hidden"), true);
  assert.equal(first.submit.disabled, false);
  assert.equal(first.attributes.has("aria-busy"), false);

  await second.handlers.submit(event);
  assert.equal(second.form.style.display, undefined);
  assert.equal(second.error.textContent, "Rejected");
  assert.equal(second.error.classList.contains("hidden"), false);
  assert.equal(first.error.classList.contains("hidden"), true);
  assert.equal(second.submit.disabled, false);
  assert.equal(second.attributes.has("aria-busy"), false);
});

// ── Honeypot (X-Folio-Form) ─────────────────────────────────────────────────

function newsletterFixture() {
  const success = statusElement();
  const error = statusElement();
  const submit = { disabled: false };
  const trap = { value: "" };
  const email = { value: "reader@example.com" };
  const handlers = {};
  const wrapper = {
    querySelector(selector) {
      if (selector === ".newsletter-subscribe-success") return success;
      if (selector === ".newsletter-subscribe-error") return error;
      return null;
    },
  };
  const form = {
    parentElement: wrapper,
    style: {},
    closest: () => wrapper,
    querySelector(selector) {
      if (selector === 'button[type="submit"]') return submit;
      if (selector === 'input[name="email"]') return email;
      if (selector === "[data-folio-hp]") return trap;
      return null;
    },
    addEventListener: (event, handler) => {
      handlers[event] = handler;
    },
  };
  return { form, success, error, submit, trap, handlers };
}

// Loads forms.js with the given forms and a controllable clock; returns the
// captured fetch calls and a function that advances the clock.
async function loadForms({ contact = [], newsletter = [], lang } = {}) {
  const source = await readFile(
    new URL("../src/site-assets/forms.js", import.meta.url),
    "utf8",
  );
  let ready;
  let clock = 1000;
  const calls = [];
  const timers = [];
  const document = {
    addEventListener(event, handler) {
      if (event === "DOMContentLoaded") ready = handler;
    },
    querySelectorAll(selector) {
      if (selector === "[data-contact-form]") return contact.map((f) => f.form);
      if (selector === ".newsletter-subscribe-form")
        return newsletter.map((f) => f.form);
      return [];
    },
    getElementById() {
      return null;
    },
    documentElement: lang === undefined ? undefined : { lang },
  };
  class FakeFormData {
    constructor(form) {
      this.form = form;
    }
    entries() {
      // Like the browser: an input without a name is not in the form data.
      return [
        ["first_name", "Ada"],
        ["email", "ada@example.com"],
        ["message", "Hello"],
      ];
    }
  }
  const context = {
    document,
    FormData: FakeFormData,
    performance: { now: () => clock },
    // A timer fires at once and moves the clock past its delay.
    setTimeout: (fn, ms = 0) => {
      timers.push(ms);
      clock += ms;
      fn();
    },
    fetch: async (url, init) => {
      calls.push({ url, init });
      return { ok: true };
    },
  };
  vm.runInNewContext(source, context);
  ready();
  return {
    calls,
    timers,
    context,
    advance: (ms) => {
      clock += ms;
    },
  };
}

function contactWithTrap(name, value = "") {
  const fx = contactFixture(name);
  const trap = { value };
  const base = fx.form.querySelector;
  fx.form.querySelector = (selector) =>
    selector === "[data-folio-hp]" ? trap : base(selector);
  return { ...fx, trap };
}

const submitEvent = { preventDefault() {} };

function folioHeader(call) {
  return call.init.headers["X-Folio-Form"];
}

test("contact submit sends X-Folio-Form", async () => {
  const fx = contactWithTrap("first");
  const { calls, advance } = await loadForms({ contact: [fx] });
  advance(3000);
  await fx.handlers.submit(submitEvent);
  assert.equal(calls.length, 1);
  const header = folioHeader(calls[0]);
  assert.match(header, /^\d+:0$/);
  assert.ok(Number(header.split(":")[0]) >= 3000, header);
});

test("filled trap sends :1", async () => {
  const fx = contactWithTrap("first", "x");
  const { calls, advance } = await loadForms({ contact: [fx] });
  advance(3000);
  await fx.handlers.submit(submitEvent);
  assert.match(folioHeader(calls[0]), /^\d+:1$/);
});

test("newsletter submit sends X-Folio-Form", async () => {
  const fx = newsletterFixture();
  const { calls, advance } = await loadForms({ newsletter: [fx] });
  advance(3000);
  await fx.handlers.submit(submitEvent);
  assert.equal(calls.length, 1);
  const header = folioHeader(calls[0]);
  assert.match(header, /^\d+:0$/);
  assert.ok(Number(header.split(":")[0]) >= 3000, header);
});

test("trap value is not in the posted body", async () => {
  const fx = contactWithTrap("first", "trap-value");
  const { calls, advance } = await loadForms({ contact: [fx] });
  advance(3000);
  await fx.handlers.submit(submitEvent);
  const body = JSON.parse(calls[0].init.body);
  assert.deepEqual(Object.keys(body).sort(), ["email", "first_name", "message"]);
  assert.ok(!Object.values(body).includes("trap-value"));
});

test("the contact form posts the page's language", async () => {
  const fx = contactWithTrap("first");
  const { calls, advance } = await loadForms({ contact: [fx], lang: "mk" });
  advance(3000);
  await fx.handlers.submit(submitEvent);
  assert.equal(JSON.parse(calls[0].init.body).lang, "mk");
});

test("each form has its own trap", async () => {
  const first = contactWithTrap("first", "x");
  const second = contactWithTrap("second");
  const { calls, advance } = await loadForms({ contact: [first, second] });
  advance(2500);
  await second.handlers.submit(submitEvent);
  await first.handlers.submit(submitEvent);
  assert.match(folioHeader(calls[0]), /^\d+:0$/);
  assert.match(folioHeader(calls[1]), /^\d+:1$/);
});

test("honeypotFor is exposed for shop.js", async () => {
  const { context, advance } = await loadForms({});
  const trap = { value: "" };
  const hp = context.folioForms.honeypotFor({
    querySelector: (s) => (s === "[data-folio-hp]" ? trap : null),
  });
  advance(4200);
  assert.equal(hp.header(), "4200:0");
  trap.value = "spam";
  assert.equal(hp.header(), "4200:1");
});

test("a fast submit waits for the minimum fill time", async () => {
  const fx = contactWithTrap("first");
  const { calls, timers, advance } = await loadForms({ contact: [fx] });
  advance(500);
  await fx.handlers.submit(submitEvent);
  assert.equal(calls.length, 1);
  assert.deepEqual(timers, [1550]);
  const header = folioHeader(calls[0]);
  assert.match(header, /^\d+:0$/);
  assert.ok(Number(header.split(":")[0]) >= 2000, header);
});

test("a slow submit does not wait", async () => {
  const fx = newsletterFixture();
  const { calls, timers, advance } = await loadForms({ newsletter: [fx] });
  advance(2500);
  await fx.handlers.submit(submitEvent);
  assert.equal(calls.length, 1);
  assert.deepEqual(timers, []);
});
