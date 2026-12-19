/**
 * shop.js — buy blocks, cart icons, the cart drawer and the cart, checkout
 * and order pages.
 * Loaded (as a module) only while the shop is selling; reads its
 * config and ui strings from <script id="folio-shop">. Talks to the commerce
 * API through Folio's same-origin /shop/api proxy.
 */
import {
  awaitsCard,
  awaitsTransfer,
  buildPayForm,
  bookingSummary,
  checkoutFields,
  checkoutTotals,
  createSequencer,
  findVariant,
  formatMoney,
  keepCountry,
  lineKey,
  optionStates,
  orderPayBy,
  regionName,
  replaceNumber,
  unitPrice,
  zonedDateTime,
  zoneFor,
} from "/site-assets/shop-core.js";
import { localPath, readConfigScript } from "/site-assets/page-config.js";

const API = "/shop/api";
const MAX_QTY = 99;

let cfg = null;
let cart = null;
let stockPromise = null;
let drawer = null;
/** The cart page's [data-shop-cart] container, when on that page. */
let cartPage = null;
/** Checkout page state, when on that page. */
let checkout = null;
let lastFocus = null;
let cartMsg = "";
/** Orders cart responses: a slow older one never overwrites a newer one. */
const cartSeq = createSequencer();
/** Cart mutations in flight; the drawer's line buttons stay locked meanwhile. */
let pending = 0;

/**
 * The shop config, or null when it is missing or forged: its links must be
 * paths on this site (see page-config.js), and booking links that aren't
 * are dropped.
 */
function readConfig() {
  const c = readConfigScript(document, "folio-shop");
  if (!c || typeof c !== "object" || !c.urls) return null;
  for (const k of ["cart", "checkout", "order"]) {
    if (!localPath(c.urls[k])) return null;
  }
  if (c.bookingUrls && typeof c.bookingUrls === "object") {
    for (const [id, u] of Object.entries(c.bookingUrls)) {
      if (!localPath(u)) delete c.bookingUrls[id];
    }
  }
  return c;
}

const t = (key) => (cfg && cfg.strings && cfg.strings[key]) || "";

/**
 * Sends the buyer to the card gateway: a hidden form built with DOM APIs
 * (values set as properties, never markup), posted to the gateway's url.
 */
function submitPayForm(payment) {
  const { action, fields } = buildPayForm(payment);
  const form = document.createElement("form");
  form.method = "post";
  form.action = action;
  form.hidden = true;
  for (const [name, value] of fields) {
    const input = document.createElement("input");
    input.type = "hidden";
    input.name = name;
    input.value = value;
    form.append(input);
  }
  document.body.append(form);
  form.submit();
}

function errorText(code) {
  return t(`shop_error_${code}`) || t("shop_error_generic");
}

function money(minor, currency = cfg.currency) {
  try {
    const fmt = currency === cfg.currency ? cfg.money : null;
    return formatMoney(minor, currency, cfg.lang, fmt);
  } catch {
    return formatMoney(minor, currency || "MKD", "en");
  }
}

/** The shop config from #folio-shop (lang, currency, money, strings), or null. */
export function shopConfig() {
  cfg ??= readConfig();
  return cfg;
}

/**
 * Calls the shop API; rejects with {code, status, data} on an error.
 * Exported for booking.js.
 */
export async function api(method, path, body, extraHeaders) {
  shopConfig();
  const sep = path.includes("?") ? "&" : "?";
  const res = await fetch(`${API}${path}${sep}lang=${encodeURIComponent(cfg.lang)}`, {
    method,
    credentials: "same-origin",
    headers: { ...(body ? { "Content-Type": "application/json" } : {}), ...extraHeaders },
    body: body ? JSON.stringify(body) : undefined,
  });
  let data = null;
  try {
    data = await res.json();
  } catch {
    // no body
  }
  if (!res.ok) {
    const err = new Error((data && data.error) || res.statusText);
    err.code = (data && data.code) || "generic";
    err.status = res.status;
    err.data = data;
    throw err;
  }
  return data;
}

// ── Cart state ────────────────────────────────────────────────────────────────

function setCart(next) {
  cart = next;
  const count = cart ? cart.count : 0;
  document.querySelectorAll("[data-cart-count]").forEach((el) => {
    el.textContent = count > 99 ? "99+" : String(count);
    el.hidden = count === 0;
  });
  if (cart && cart.changed) cartMsg = t("cart_changed");
  renderViews();
}

/** Re-renders every cart view on the page: drawer, cart page, checkout summary. */
function renderViews() {
  if (drawer && !drawer.hidden) renderDrawer();
  renderCartPage();
  renderCheckoutSummary();
}

/**
 * Runs one cart change (POST/PATCH/DELETE) and applies its response unless a
 * later change has started. Errors are rethrown to the caller.
 */
async function cartRequest(method, path, body) {
  const ticket = cartSeq.begin(true);
  let next;
  try {
    next = await api(method, path, body);
  } finally {
    // An error still ends the write; the caller reloads the cart.
    if (cartSeq.end(ticket, true, !next)) setCart(next);
    // Overlapping writes where the newest failed: no response was applied,
    // so fetch the cart once they have all ended.
    else if (cartSeq.stale()) loadCart();
  }
  return next;
}

/**
 * Holds a booking start as a cart line (POST /booking/hold, booking.js) and
 * applies the cart it returns like any other cart change. Resolves with the
 * hold response; errors (409 slot_taken carries fresh slots) are rethrown.
 */
export async function holdBooking(body) {
  shopConfig();
  const ticket = cartSeq.begin(true);
  let res;
  try {
    res = await api("POST", "/booking/hold", body);
  } finally {
    if (cartSeq.end(ticket, true, !res || !res.cart)) setCart(res.cart);
    else if (cartSeq.stale()) loadCart();
  }
  return res;
}

async function loadCart() {
  const ticket = cartSeq.begin();
  try {
    const next = await api("GET", "/cart");
    if (!cartSeq.end(ticket)) return;
    cartMsg = "";
    setCart(next);
  } catch (err) {
    if (!cartSeq.end(ticket)) return;
    // Keep the count as it is; the open views show the error.
    cartMsg = errorText(err.code);
    renderViews();
  }
}

// ── Cart lines (drawer and cart page) ─────────────────────────────────────────

function el(tag, attrs, ...children) {
  const node = document.createElement(tag);
  for (const [k, v] of Object.entries(attrs || {})) {
    if (v === false || v == null) continue;
    if (k === "class") node.className = v;
    else if (k === "text") node.textContent = v;
    else node.setAttribute(k, v === true ? "" : v);
  }
  for (const c of children) if (c) node.append(c);
  return node;
}

/** The detail rows of a booking line: person, date, time, zone, hold state. */
function bookingRows(line) {
  const b = bookingSummary(line, cfg.staff, cfg.lang);
  const row = (label, value) =>
    value ? el("p", { class: "folio-cart-line-detail", text: label ? `${label}: ${value}` : value }) : null;
  const hold = b.expires
    ? el("p", {
        class: "folio-cart-line-hold",
        text: t("booking_hold_expires").split("{time}").join(b.expires),
      })
    : el("p", { class: "folio-cart-line-hold is-expired", text: t("booking_hold_expired") });
  return [
    row(t("booking_person"), b.person),
    row(t("booking_date"), b.date),
    row(t("booking_time"), b.time),
    row(t("booking_time_zone"), b.zone),
    hold,
  ];
}

/** Fills `list` with one row per cart line. */
export function renderLines(list, c) {
  list.replaceChildren();
  if (!c || c.items.length === 0) {
    list.append(el("p", { class: "folio-cart-empty", text: t("cart_empty") }));
    return;
  }
  const ul = el("ul", { class: "folio-cart-lines" });
  for (const line of c.items) {
    const max = Math.min(MAX_QTY, line.max_qty ?? MAX_QTY);
    const qty = line.booking ? null : el(
      "div",
      { class: "folio-cart-qty", role: "group", "aria-label": t("cart_qty") },
      el("button", {
        type: "button",
        "data-cart-action": "dec",
        "data-line": lineKey(line),
        "aria-label": t("cart_decrease") || "−",
        disabled: !line.available || line.qty <= 1,
        text: "−",
      }),
      el("span", { class: "folio-cart-qty-n", text: String(line.qty) }),
      el("button", {
        type: "button",
        "data-cart-action": "inc",
        "data-line": lineKey(line),
        "aria-label": t("cart_increase") || "+",
        disabled: !line.available || line.qty >= max,
        text: "+",
      }),
    );
    const price = el("div", { class: "folio-cart-line-price" });
    if (line.available) {
      if (line.regular_price_minor > line.unit_price_minor) {
        price.append(el("s", { text: money(line.regular_price_minor) }), " ");
      }
      price.append(money(line.line_total_minor));
    } else {
      price.append(el("span", { class: "folio-cart-unavailable", text: t("cart_unavailable") }));
    }
    ul.append(
      el(
        "li",
        { class: `folio-cart-line${line.available ? "" : " is-unavailable"}` },
        el(
          "div",
          { class: "folio-cart-line-main" },
          el("p", { class: "folio-cart-line-title", text: line.title }),
          ...(line.booking ? bookingRows(line) : []),
          el("p", { class: "folio-cart-line-unit", text: money(line.unit_price_minor) }),
          line.available ? qty : null,
        ),
        el(
          "div",
          { class: "folio-cart-line-side" },
          price,
          el("button", {
            type: "button",
            class: "folio-cart-remove",
            "data-cart-action": "remove",
            "data-line": lineKey(line),
            text: t("cart_remove"),
          }),
        ),
      ),
    );
  }
  list.append(ul);
}

/** Runs a line button's change; `root` (drawer or cart page) keeps the focus. */
async function lineAction(action, key, root) {
  const line = cart && cart.items.find((l) => lineKey(l) === key);
  if (!line) return;
  pending++;
  cartMsg = "";
  renderViews();
  try {
    if (action === "remove") {
      await cartRequest(
        "DELETE",
        line.booking ? `/cart/lines/${line.line_id}` : `/cart/items/${line.variant_id}`,
      );
    } else {
      const qty = line.qty + (action === "inc" ? 1 : -1);
      await cartRequest("PATCH", `/cart/items/${line.variant_id}`, { qty });
    }
  } catch (err) {
    await loadCart();
    cartMsg = errorText(err.code);
  } finally {
    pending--;
    renderViews();
    // Re-rendering replaced the clicked button: keep focus in its view.
    const again = root.querySelector(
      `[data-cart-action="${action}"][data-line="${CSS.escape(key)}"]:not(:disabled)`,
    );
    // The cart page container has tabindex="-1" for this fallback.
    const fallback = root === drawer ? root.querySelector(".folio-drawer-close") : root;
    (again || fallback).focus();
  }
}

/** Disables every line button in `root` while a cart change is in flight. */
function lockLines(root) {
  root.toggleAttribute("aria-busy", pending > 0);
  if (pending > 0) {
    root.querySelectorAll("[data-cart-action]").forEach((b) => (b.disabled = true));
  }
}

// ── Drawer ────────────────────────────────────────────────────────────────────

function buildDrawer() {
  const close = el("button", {
    type: "button",
    class: "folio-drawer-close",
    "data-drawer-close": true,
    "aria-label": t("cart_close"),
  });
  close.innerHTML =
    '<svg viewBox="0 0 24 24" width="20" height="20" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" aria-hidden="true" focusable="false"><path d="M6 6l12 12M18 6L6 18"/></svg>';
  const d = el(
    "div",
    {
      class: "folio-drawer",
      role: "dialog",
      "aria-modal": "true",
      "aria-labelledby": "folio-drawer-title",
      hidden: true,
    },
    el("div", { class: "folio-drawer-backdrop", "data-drawer-close": true }),
    el(
      "div",
      { class: "folio-drawer-panel" },
      el(
        "div",
        { class: "folio-drawer-head" },
        el("h2", { id: "folio-drawer-title", text: t("cart_title") }),
        close,
      ),
      el("p", { class: "folio-cart-notice", "data-cart-msg": true, "aria-live": "polite" }),
      el("div", { class: "folio-drawer-body", "data-cart-lines": true }),
      el(
        "div",
        { class: "folio-drawer-foot", "data-cart-foot": true },
        el(
          "p",
          { class: "folio-cart-subtotal" },
          el("span", { text: t("cart_subtotal") }),
          el("span", { "data-cart-subtotal": true }),
        ),
        el(
          "div",
          { class: "folio-cart-actions" },
          el("a", { class: "folio-btn folio-btn-outline", href: cfg.urls.cart, text: t("cart_view") }),
          el("a", { class: "folio-btn folio-btn-primary", href: cfg.urls.checkout, text: t("cart_checkout") }),
        ),
      ),
    ),
  );
  d.addEventListener("click", (e) => {
    const target = e.target instanceof Element ? e.target : null;
    if (!target) return;
    if (target.closest("[data-drawer-close]")) {
      closeDrawer();
      return;
    }
    const btn = target.closest("[data-cart-action]");
    if (btn && !btn.disabled) lineAction(btn.dataset.cartAction, btn.dataset.line, d);
  });
  // On the document, so Esc works even when focus has left the drawer.
  document.addEventListener("keydown", (e) => {
    if (d.hidden) return;
    if (e.key === "Escape") {
      e.preventDefault();
      closeDrawer();
    } else if (e.key === "Tab") {
      if (!d.contains(document.activeElement)) {
        e.preventDefault();
        d.querySelector(".folio-drawer-close").focus();
      } else {
        trapFocus(e);
      }
    }
  });
  document.body.append(d);
  return d;
}

function trapFocus(e) {
  const items = [...drawer.querySelectorAll("button, a[href], input, select, textarea")].filter(
    (n) => !n.disabled && n.offsetParent !== null,
  );
  if (items.length === 0) return;
  const first = items[0];
  const last = items[items.length - 1];
  if (e.shiftKey && document.activeElement === first) {
    e.preventDefault();
    last.focus();
  } else if (!e.shiftKey && document.activeElement === last) {
    e.preventDefault();
    first.focus();
  }
}

function renderDrawer() {
  if (!drawer) return;
  const list = drawer.querySelector("[data-cart-lines]");
  if (cart) {
    renderLines(list, cart);
  } else {
    // Not loaded yet (or the load failed): no "empty" claim, no footer.
    list.replaceChildren(
      cartMsg ? "" : el("div", { class: "folio-cart-loading", "aria-hidden": "true" }),
    );
  }
  list.toggleAttribute("aria-busy", !cart && !cartMsg);
  // A re-render must not re-enable +/− while a change is in flight.
  lockLines(drawer);
  const empty = !cart || cart.items.length === 0;
  drawer.querySelector("[data-cart-foot]").hidden = empty;
  drawer.querySelector("[data-cart-subtotal]").textContent = money(cart ? cart.subtotal_minor : 0);
  const msg = drawer.querySelector("[data-cart-msg]");
  msg.textContent = cartMsg;
  msg.hidden = !cartMsg;
}

/** Opens the drawer; focus returns to `opener` when it closes. */
export async function openDrawer(opener = document.activeElement) {
  drawer ??= buildDrawer();
  if (drawer.hidden) {
    lastFocus = opener;
    drawer.hidden = false;
    document.documentElement.classList.add("folio-drawer-open");
    renderDrawer();
    drawer.querySelector(".folio-drawer-close").focus();
  } else {
    renderDrawer();
  }
}

function closeDrawer() {
  if (!drawer || drawer.hidden) return;
  drawer.hidden = true;
  cartMsg = "";
  document.documentElement.classList.remove("folio-drawer-open");
  if (lastFocus && typeof lastFocus.focus === "function" && lastFocus.isConnected) lastFocus.focus();
  lastFocus = null;
}

async function onCartOpen(e) {
  await openDrawer(e.currentTarget);
  await loadCart();
}

// ── Cart page ─────────────────────────────────────────────────────────────────

function initCartPage(root) {
  cartPage = root;
  root.tabIndex = -1;
  root.replaceChildren(
    el("p", { class: "folio-cart-notice", "data-cart-msg": true, hidden: true }),
    el("div", { "data-cart-lines": true }),
    el(
      "div",
      { class: "folio-cart-page-foot", "data-cart-foot": true, hidden: true },
      el(
        "p",
        { class: "folio-cart-subtotal" },
        el("span", { text: t("cart_subtotal") }),
        el("span", { "data-cart-subtotal": true }),
      ),
      el("a", { class: "folio-btn folio-btn-primary", href: cfg.urls.checkout, text: t("cart_checkout") }),
    ),
  );
  root.addEventListener("click", (e) => {
    const btn = e.target instanceof Element ? e.target.closest("[data-cart-action]") : null;
    if (btn && !btn.disabled) lineAction(btn.dataset.cartAction, btn.dataset.line, root);
  });
  renderCartPage();
}

function renderCartPage() {
  if (!cartPage) return;
  const list = cartPage.querySelector("[data-cart-lines]");
  if (cart) renderLines(list, cart);
  else list.replaceChildren(cartMsg ? "" : el("div", { class: "folio-cart-loading", "aria-hidden": "true" }));
  lockLines(cartPage);
  cartPage.querySelector("[data-cart-foot]").hidden = !cart || cart.items.length === 0;
  cartPage.querySelector("[data-cart-subtotal]").textContent = money(cart ? cart.subtotal_minor : 0);
  const msg = cartPage.querySelector("[data-cart-msg]");
  msg.textContent = cartMsg;
  msg.hidden = !cartMsg;
}

// ── Checkout page ─────────────────────────────────────────────────────────────

/** Checkout field names (commerce's invalid_field values) that have an input. */
const CHECKOUT_FIELDS = ["name", "email", "phone", "line1", "line2", "city", "postal_code", "country", "note"];

/**
 * forms.js's honeypot for the checkout form. Without forms.js (a load-order
 * or blocking problem) a plain timer stands in, so a real buyer is never
 * rejected for it.
 */
function checkoutHoneypot(form) {
  const hp = globalThis.folioForms?.honeypotFor?.(form);
  if (hp) return hp;
  const start = Date.now();
  return {
    async ready() {
      const wait = 2000 - (Date.now() - start);
      if (wait > 0) await new Promise((r) => setTimeout(r, wait + 50));
    },
    header: () => `${Math.max(0, Date.now() - start)}:0`,
  };
}

async function initCheckout(form) {
  checkout = {
    form,
    summary: form.querySelector("[data-checkout-summary]"),
    country: form.querySelector("[data-checkout-country]"),
    submit: form.querySelector("[data-checkout-submit]"),
    msg: form.querySelector("[data-checkout-msg]"),
    address: form.querySelector("[data-checkout-address]"),
    options: null,
    submitting: false,
    /** The booking line whose time was taken (409 slot_taken), or null. */
    takenLine: null,
    /** The X-Folio-Form honeypot header; its fill timer starts here. */
    hp: checkoutHoneypot(form),
  };
  form.addEventListener("submit", onCheckoutSubmit);
  form.addEventListener("input", (e) => {
    if (e.target instanceof Element && e.target.getAttribute("aria-invalid") === "true") {
      e.target.removeAttribute("aria-invalid");
      e.target.removeAttribute("aria-describedby");
    }
  });
  checkout.country.addEventListener("change", renderCheckoutSummary);
  form.addEventListener("change", (e) => {
    if (e.target instanceof Element && e.target.matches('input[name="payment_method"]')) showPaymentNote();
  });
  renderCheckoutSummary();
  try {
    checkout.options = await api("GET", "/checkout/options");
  } catch (err) {
    checkoutMessage(errorText(err.code));
    checkout.summary.replaceChildren();
    return;
  }
  applyCheckoutOptions();
  renderCheckoutSummary();
}

/** Fills the country list and payment methods from checkout.options. */
function applyCheckoutOptions() {
  const countries = checkout.options.countries || [];
  const current = checkout.country.value;
  checkout.country.replaceChildren(
    ...countries.map((code) => el("option", { value: code, text: (cfg.regions && cfg.regions[code]) || regionName(code, cfg.lang) })),
  );
  const next = keepCountry(countries, current);
  if (next === "" && countries.length > 0) {
    // The chosen country is gone: show an empty choice so the order can't go
    // to a country the buyer did not pick (commerce rejects an empty one).
    checkout.country.prepend(el("option", { value: "", text: "—" }));
  }
  checkout.country.value = next;
  applyAddress(checkoutShips());
  applyPaymentMethods();
}

/**
 * Shows the payment methods checkout/options offers (never cash on delivery
 * while the cart has a booking line) and keeps one of them checked.
 */
function applyPaymentMethods() {
  if (!checkout.options) return;
  let methods = checkout.options.payment_methods || [];
  if (cart && cart.has_booking) methods = methods.filter((m) => m !== "cod");
  const radios = [...checkout.form.querySelectorAll('input[name="payment_method"]')];
  for (const r of radios) {
    const offered = methods.includes(r.value);
    r.disabled = !offered;
    if (!offered) r.checked = false;
    const label = r.closest("[data-payment-method]");
    if (label) label.hidden = !offered;
  }
  if (!radios.some((r) => r.checked)) {
    const first = radios.find((r) => !r.disabled);
    if (first) first.checked = true;
  }
  showPaymentNote();
}

/** The chosen method's note (the bank-transfer instructions). */
function showPaymentNote() {
  const chosen = checkout.form.querySelector('input[name="payment_method"]:checked');
  checkout.form.querySelectorAll("[data-payment-note]").forEach((n) => {
    n.hidden = !chosen || n.getAttribute("data-payment-note") !== chosen.value;
  });
}

/** Whether the order ships: the cart has a line that is not a booking. */
function checkoutShips() {
  if (cart) return cart.needs_shipping !== false;
  return !checkout.options || checkout.options.needs_shipping !== false;
}

/**
 * Shows the address only while the order ships; hidden, its fields are not
 * required (and nothing from them is sent).
 */
function applyAddress(ships) {
  if (!checkout.address) return;
  checkout.address.hidden = !ships;
  checkout.address.disabled = !ships;
  const required = checkoutFields(ships);
  for (const name of checkoutFields(true)) {
    const field = checkout.form.elements[name];
    if (field instanceof Element && checkout.address.contains(field)) {
      field.required = required.includes(name);
    }
  }
}

/**
 * Re-fetches the checkout options. The expected total is computed from the
 * zones, so after cart_changed (which may be a shipping change, not a cart
 * change) the page must use the current ones or every retry fails the same
 * way. A failed refresh keeps the old options.
 */
async function refreshCheckoutOptions() {
  try {
    checkout.options = await api("GET", "/checkout/options");
  } catch {
    return;
  }
  applyCheckoutOptions();
}

function checkoutMessage(text) {
  checkout.msg.textContent = text;
  checkout.msg.hidden = !text;
}

function summaryRow(cls, label, value) {
  return el("p", { class: cls }, el("span", { text: label }), el("span", { text: value }));
}

function renderCheckoutSummary() {
  if (!checkout) return;
  const { summary, submit, options } = checkout;
  let ready = false;
  if (!options || (!cart && !cartMsg)) {
    // Options or cart still loading (a failure shows the message instead).
    if (!summary.querySelector(".folio-cart-loading") && !checkout.msg.textContent) {
      summary.replaceChildren(el("div", { class: "folio-cart-loading", "aria-hidden": "true" }));
    }
  } else if (!cart) {
    summary.replaceChildren(el("p", { class: "folio-cart-notice", text: cartMsg }));
  } else if (cart.items.length === 0) {
    summary.replaceChildren(el("p", { class: "folio-cart-empty", text: t("shop_error_cart_empty") }));
  } else {
    const ships = checkoutShips();
    applyAddress(ships);
    applyPaymentMethods();
    const zone = ships ? zoneFor(options.zones, checkout.country.value) : null;
    const totals = checkoutTotals(cart, zone);
    const lines = el("ul", { class: "folio-summary-lines" });
    for (const line of cart.items) lines.append(summaryLine(line));
    const shipping =
      totals.shipping_minor == null
        ? t("shop_error_no_shipping")
        : totals.shipping_minor === 0
          ? t("checkout_free")
          : money(totals.shipping_minor);
    summary.replaceChildren(
      lines,
      ...[
        summaryRow("folio-summary-row", t("cart_subtotal"), money(totals.subtotal_minor)),
        ships ? summaryRow("folio-summary-row", t("checkout_shipping"), shipping) : null,
        summaryRow("folio-summary-row folio-summary-total", t("checkout_total"), money(totals.total_minor)),
        el("p", { class: "folio-summary-row folio-summary-vat", text: t("checkout_vat_included") }),
      ].filter(Boolean),
    );
    const method = checkout.form.querySelector('input[name="payment_method"]:checked:not(:disabled)');
    ready = (!ships || zone != null) && method != null;
  }
  submit.disabled = checkout.submitting || !ready || pending > 0;
  checkout.form.toggleAttribute("aria-busy", checkout.submitting);
}

/**
 * One checkout summary line; a booking line also shows its person, date and
 * time, and, after 409 slot_taken, that the time is gone with a link back to
 * its product to choose another.
 */
function summaryLine(line) {
  const label = `${line.title} × ${line.qty}`;
  const taken = line.booking && checkout.takenLine === line.line_id;
  // Divs, not spans: the row's last span (the price) does not wrap.
  let title = el("span", { text: label });
  if (line.booking) {
    const b = bookingSummary(line, cfg.staff, cfg.lang);
    const url = cfg.bookingUrls && cfg.bookingUrls[line.product_id];
    title = el(
      "div",
      { class: "folio-summary-line-main" },
      label,
      el("div", { class: "folio-summary-line-detail", text: [b.person, b.date, b.time].filter(Boolean).join(" · ") }),
      taken
        ? el(
            "div",
            { class: "folio-summary-line-detail folio-summary-line-taken" },
            url ? el("a", { href: url, text: t("booking_slot_taken") }) : t("booking_slot_taken"),
          )
        : null,
    );
  }
  return el(
    "li",
    { class: `folio-summary-line${taken ? " is-taken" : ""}` },
    title,
    el("span", { text: line.available ? money(line.line_total_minor) : t("cart_unavailable") }),
  );
}

function clearFieldErrors(form) {
  form.querySelectorAll('[aria-invalid="true"]').forEach((f) => {
    f.removeAttribute("aria-invalid");
    f.removeAttribute("aria-describedby");
  });
}

async function onCheckoutSubmit(e) {
  e.preventDefault();
  const { form, options } = checkout;
  if (checkout.submitting || !options || !cart) return;
  clearFieldErrors(form);
  checkoutMessage("");
  checkout.submitting = true;
  renderCheckoutSummary();
  // forms.js renders the Turnstile widget and exposes its helpers.
  const ts = globalThis.folioForms?.turnstileFor(form) ?? null;
  let placed = false;
  try {
    // A fast (autofilled) submit waits out the minimum fill time; the
    // button stays disabled meanwhile (checkout.submitting).
    await checkout.hp.ready();
    const headers = { "X-Folio-Form": checkout.hp.header() };
    if (ts) {
      const token = await ts.waitToken();
      if (!token) {
        checkoutMessage(ts.errorText);
        return;
      }
      headers["X-Turnstile-Token"] = token;
    }
    const f = (name) => String(form.elements[name]?.value ?? "");
    const paid = form.querySelector('input[name="payment_method"]:checked');
    const ships = checkoutShips();
    const body = {
      lang: cfg.lang,
      buyer: { name: f("name"), email: f("email"), phone: f("phone") },
      note: f("note"),
      payment_method: paid ? paid.value : "",
      expected_total_minor: checkoutTotals(cart, ships ? zoneFor(options.zones, f("country")) : null).total_minor,
    };
    // A cart of bookings is not shipped: the hidden address is not sent.
    if (ships) {
      body.address = {
        line1: f("line1"),
        line2: f("line2"),
        city: f("city"),
        postal_code: f("postal_code"),
        country: f("country"),
      };
    }
    checkout.takenLine = null;
    // A checkout can return the cart (cart_changed): order it with the
    // other cart responses.
    const ticket = cartSeq.begin(true);
    let res;
    try {
      res = await api("POST", "/checkout", body, headers);
    } catch (err) {
      const fresh = err.code === "cart_changed" || err.code === "slot_taken";
      const next = fresh && err.data ? err.data.cart : null;
      // slot_taken: mark that booking line (the buyer's details stay).
      if (err.code === "slot_taken" && err.data) checkout.takenLine = err.data.line_id ?? null;
      if (cartSeq.end(ticket, true, !next)) {
        cartMsg = "";
        setCart(next);
      } else if (cartSeq.stale()) {
        loadCart();
      }
      // Shipping may have changed too: the summary and the next expected
      // total must use the current zones.
      if (fresh) await refreshCheckoutOptions();
      throw err;
    }
    cartSeq.end(ticket, true, true);
    // A card order goes to the bank; its cart stays until the payment lands.
    if (res.payment) {
      submitPayForm(res.payment);
      placed = true;
      return;
    }
    placed = true;
    location.assign(`${cfg.urls.order}?t=${encodeURIComponent(res.order.token)}`);
  } catch (err) {
    showCheckoutError(err, ts);
  } finally {
    if (!placed) {
      ts?.reset();
      checkout.submitting = false;
      renderCheckoutSummary();
    }
  }
}

function showCheckoutError(err, ts) {
  const { form } = checkout;
  if (err.code === "invalid_field" && err.data && CHECKOUT_FIELDS.includes(err.data.field)) {
    const field = form.elements[err.data.field];
    checkoutMessage(t("shop_error_invalid_field"));
    if (field) {
      field.setAttribute("aria-invalid", "true");
      field.setAttribute("aria-describedby", checkout.msg.id);
      field.focus();
    }
    return;
  }
  if (err.status === 403) {
    // Without Turnstile, a 403 is the honeypot check.
    checkoutMessage(ts ? ts.errorText : t("shop_error_generic"));
    return;
  }
  if (err.code === "slot_taken") {
    checkoutMessage(t("booking_slot_taken"));
    return;
  }
  // cart_changed → shop_error_cart_changed; the summary shows the new cart.
  checkoutMessage(errorText(err.code));
}

// ── Order page ────────────────────────────────────────────────────────────────

async function initOrder(root) {
  const token = new URLSearchParams(location.search).get("t") || "";
  // The language switcher links to /{lang}/order.html: keep the token.
  if (token) {
    document.querySelectorAll("a[href]").forEach((a) => {
      const url = new URL(a.href, location.href);
      if (url.origin === location.origin && /^\/[^/]+\/order\.html$/.test(url.pathname) && !url.search) {
        url.search = `?t=${encodeURIComponent(token)}`;
        a.href = url.pathname + url.search;
      }
    });
  }
  const notice = (text) => root.replaceChildren(el("p", { class: "folio-cart-notice", text }));
  if (!token) {
    notice(t("order_not_found"));
    return;
  }
  let order;
  try {
    order = await api("GET", `/orders/${encodeURIComponent(token)}`);
  } catch (err) {
    notice(err.status === 404 ? t("order_not_found") : errorText(err.code));
    return;
  }
  const m = (minor) => money(minor, order.currency);
  const lines = el("ul", { class: "folio-summary-lines folio-cart-lines" });
  for (const line of order.lines) {
    lines.append(
      el(
        "li",
        { class: "folio-summary-line" },
        el("span", { text: `${line.title} × ${line.qty}` }),
        el("span", { text: m(line.line_total_minor) }),
      ),
    );
  }
  // Each appointment: product, person, date, time range and zone.
  const booked = order.lines.filter((l) => l.appointment);
  const appointments = booked.length
    ? el(
        "ul",
        { class: "folio-order-appointments" },
        ...booked.map((line) => {
          const b = bookingSummary({ title: line.title, booking: line.appointment }, cfg.staff, cfg.lang);
          const row = (label, value) =>
            value ? el("p", { class: "folio-cart-line-detail", text: `${label}: ${value}` }) : null;
          return el(
            "li",
            { class: "folio-order-appointment" },
            el("p", { class: "folio-order-appointment-title", text: b.title }),
            row(t("booking_person"), b.person),
            row(t("booking_date"), b.date),
            row(t("booking_time"), b.time),
            row(t("booking_time_zone"), b.zone),
          );
        }),
      )
    : null;
  // An unpaid bank transfer: how to pay and, for bookings, by when.
  let payment = null;
  if (awaitsTransfer(order)) {
    const by = orderPayBy(order);
    payment = el(
      "div",
      { class: "folio-order-payment" },
      el("p", { text: t("checkout_bank_transfer_instructions") }),
      by
        ? el("p", {
            class: "folio-order-pay-by",
            text: t("order_pay_by").split("{time}").join(`${by.date} ${by.time} (${by.zone})`),
          })
        : null,
    );
  }
  // A card order: the payment result the bank sent the buyer back with, and
  // Pay now while the order can still be paid.
  const payResult = new URLSearchParams(location.search).get("pay");
  let cardPayment = null;
  if (order.payment_method === "card" && !order.paid_at) {
    const msg = el("p", { class: "folio-cart-notice", role: "alert", hidden: true });
    const say = (text) => {
      msg.textContent = text;
      msg.hidden = !text;
    };
    const parts = [];
    if (payResult === "failed") parts.push(el("p", { class: "folio-order-payment-failed", text: t("order_payment_failed") }));
    else if (payResult === "pending") parts.push(el("p", { class: "folio-order-payment-pending", text: t("order_payment_pending") }));
    if (awaitsCard(order)) {
      const button = el("button", { type: "button", class: "folio-btn folio-btn-primary", text: t("order_pay_now") });
      button.addEventListener("click", async () => {
        button.disabled = true;
        say("");
        try {
          const res = await api("POST", `/orders/${encodeURIComponent(token)}/pay`);
          submitPayForm(res.payment);
        } catch (err) {
          if (err.code === "already_paid" || err.code === "pay_expired") {
            location.assign(`${location.pathname}?t=${encodeURIComponent(token)}`);
            return;
          }
          button.disabled = false;
          say(errorText(err.code));
        }
      });
      const by = order.pay_by ? zonedDateTime(order.pay_by, Intl.DateTimeFormat().resolvedOptions().timeZone) : null;
      parts.unshift(el("p", { class: "folio-order-payment-awaiting", text: t("order_awaiting_payment") }));
      if (by) {
        parts.push(
          el("p", {
            class: "folio-order-pay-by",
            text: t("order_pay_by").split("{time}").join(`${by.date} ${by.time}`),
          }),
        );
      }
      parts.push(button, msg);
    }
    if (parts.length) cardPayment = el("div", { class: "folio-order-payment" }, ...parts);
  }
  root.replaceChildren(
    el("p", { class: "folio-order-thanks", text: replaceNumber(t("order_thanks"), order.number) }),
    // An unpaid card order says "awaiting payment" below instead.
    cardPayment && awaitsCard(order)
      ? null
      : el("p", {
          class: "folio-order-status",
          "data-order-status": order.status,
          text: t(`order_status_${order.status}`) || order.status,
        }),
    ...[payment, cardPayment, appointments].filter(Boolean),
    lines,
    el(
      "div",
      { class: "folio-order-totals" },
      summaryRow("folio-summary-row", t("cart_subtotal"), m(order.subtotal_minor)),
      order.needs_shipping === false
        ? null
        : summaryRow(
            "folio-summary-row",
            t("checkout_shipping"),
            order.shipping_minor === 0 ? t("checkout_free") : m(order.shipping_minor),
          ),
      summaryRow("folio-summary-row folio-summary-total", t("checkout_total"), m(order.total_minor)),
      summaryRow("folio-summary-row folio-summary-vat", t("checkout_vat_included"), m(order.vat_total_minor)),
      order.payment_method === "cod" || order.payment_method === "bank_transfer" || order.payment_method === "card"
        ? summaryRow(
            "folio-summary-row",
            t("checkout_payment"),
            t(order.payment_method === "card" ? "checkout_pay_card" : `checkout_${order.payment_method}`),
          )
        : null,
    ),
  );
}

// ── Buy block ─────────────────────────────────────────────────────────────────

/** Live stock for every buy block's variants: one request per page. */
function loadStock(ids) {
  stockPromise ??= (async () => {
    const out = {};
    const all = [...new Set(ids)];
    for (let i = 0; i < all.length; i += 100) {
      const chunk = all.slice(i, i + 100);
      try {
        Object.assign(out, await api("GET", `/stock?variants=${chunk.join(",")}`));
      } catch {
        // Unknown stock: treat as available; the server checks on add.
      }
    }
    return out;
  })();
  return stockPromise;
}

function wireBuy(root, stock) {
  let data;
  try {
    data = JSON.parse(root.querySelector('script[type="application/json"][data-product-buy-data]').textContent);
  } catch {
    return;
  }
  const options = data.options || [];
  const variants = data.variants || [];
  const priceEl = root.querySelector("[data-buy-price]");
  const qtyEl = root.querySelector("[data-buy-qty]");
  const addBtn = root.querySelector("[data-buy-add]");
  const msgEl = root.querySelector("[data-buy-msg]");
  const initialPrice = priceEl ? priceEl.innerHTML : "";
  let soldOutShown = false;

  const say = (text, isError) => {
    msgEl.textContent = text;
    msgEl.toggleAttribute("data-error", !!isError);
  };

  const selection = () => {
    const sel = {};
    for (const o of options) {
      const checked = root.querySelector(`input[data-option="${CSS.escape(o.key)}"]:checked`);
      if (checked) sel[o.key] = checked.value;
    }
    return sel;
  };

  const available = (v) => !stock[String(v.id)] || stock[String(v.id)].available !== false;

  function update() {
    const sel = selection();
    const states = optionStates(options, variants, sel, stock);
    for (const o of options) {
      root.querySelectorAll(`input[data-option="${CSS.escape(o.key)}"]`).forEach((input) => {
        const state = (states[o.key] || {})[input.value] || "none";
        input.disabled = state !== "available";
        const label = input.closest("label");
        if (label) {
          label.dataset.state = state;
          let sr = label.querySelector("[data-soldout-text]");
          if (state === "soldout") {
            label.title = t("product_sold_out");
            if (!sr) {
              sr = el("span", { class: "sr-only", "data-soldout-text": true });
              label.append(sr);
            }
            sr.textContent = ` (${t("product_sold_out")})`;
          } else {
            label.removeAttribute("title");
            if (sr) sr.remove();
          }
        }
      });
    }
    const v = findVariant(variants, sel, options);
    if (priceEl) {
      if (v) {
        const unit = unitPrice(v);
        priceEl.replaceChildren();
        if (v.sale_price_minor != null && v.sale_price_minor < v.price_minor) {
          priceEl.append(el("s", { text: money(v.price_minor) }), " ");
        }
        priceEl.append(money(unit));
      } else {
        priceEl.innerHTML = initialPrice;
      }
    }
    if (v && !available(v)) {
      addBtn.disabled = true;
      say(t("product_sold_out"));
      soldOutShown = true;
    } else {
      addBtn.disabled = false;
      if (soldOutShown) say("");
      soldOutShown = false;
    }
    if (qtyEl && v) {
      const s = stock[String(v.id)];
      const max = Math.max(1, Math.min(MAX_QTY, s && s.qty != null ? s.qty : MAX_QTY));
      qtyEl.max = String(max);
      if (Number(qtyEl.value) > max) qtyEl.value = String(max);
    }
    return v;
  }

  root.addEventListener("change", (e) => {
    if (e.target instanceof HTMLInputElement && e.target.type === "radio") {
      say("");
      update();
    }
  });

  addBtn.addEventListener("click", async () => {
    const v = update();
    if (!v) {
      say(t("product_choose_options"), true);
      return;
    }
    const qty = qtyEl ? Number(qtyEl.value) : 1;
    if (!Number.isInteger(qty) || qty < 1 || qty > MAX_QTY) {
      say(errorText("invalid_quantity"), true);
      qtyEl && qtyEl.focus();
      return;
    }
    addBtn.disabled = true;
    say("");
    try {
      await cartRequest("POST", "/cart/items", { variant_id: v.id, qty });
      say(t("cart_added"));
      await openDrawer(addBtn);
    } catch (err) {
      say(errorText(err.code), true);
    } finally {
      update();
    }
  });

  update();
}

// ── Init ──────────────────────────────────────────────────────────────────────

let started = false;

async function onRender() {
  cfg ??= readConfig();
  if (!cfg) return;

  document.querySelectorAll("[data-cart-open]").forEach((btn) => {
    if (btn.dataset.cartWired) return;
    btn.dataset.cartWired = "1";
    btn.addEventListener("click", onCartOpen);
  });

  const blocks = [...document.querySelectorAll("[data-product-buy]")].filter(
    (b) => !b.dataset.buyWired,
  );
  blocks.forEach((b) => (b.dataset.buyWired = "1"));

  if (!started) {
    started = true;
    const cartRoot = document.querySelector("[data-shop-cart]");
    const checkoutForm = document.querySelector("[data-shop-checkout]");
    const orderRoot = document.querySelector("[data-shop-order]");
    if (cartRoot) initCartPage(cartRoot);
    if (checkoutForm) initCheckout(checkoutForm);
    if (orderRoot) initOrder(orderRoot);
    if (document.querySelector("[data-cart-count]") || cartRoot || checkoutForm) loadCart();
  }

  if (blocks.length) {
    const ids = [];
    for (const b of blocks) {
      try {
        const d = JSON.parse(b.querySelector('script[type="application/json"][data-product-buy-data]').textContent);
        for (const v of d.variants || []) ids.push(v.id);
      } catch {
        // malformed block data: skipped in wireBuy
      }
    }
    const stock = await loadStock(ids);
    blocks.forEach((b) => wireBuy(b, stock));
  }
}

document.addEventListener("folio:render", onRender);
// Back/forward cache: the cart may have changed on another page.
window.addEventListener("pageshow", (e) => {
  if (!e.persisted || !cfg) return;
  // Back from the order page: the placed checkout must not stay locked.
  if (checkout && checkout.submitting) {
    checkout.submitting = false;
    // The Turnstile token went with the placed order: get a fresh one.
    globalThis.folioForms?.turnstileFor(checkout.form)?.reset();
    renderCheckoutSummary();
  }
  loadCart();
});
