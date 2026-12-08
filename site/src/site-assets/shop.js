/**
 * shop.js — buy blocks, cart icons and the cart drawer.
 * Loaded (as a module) only while the catalog and commerce are on; reads its
 * config and ui strings from <script id="folio-shop">. Talks to the commerce
 * API through Folio's same-origin /shop/api proxy.
 */
import {
  createSequencer,
  findVariant,
  formatMoney,
  optionStates,
  unitPrice,
} from "/site-assets/shop-core.js";

const API = "/shop/api";
const MAX_QTY = 99;

let cfg = null;
let cart = null;
let stockPromise = null;
let drawer = null;
let lastFocus = null;
let cartMsg = "";
/** Orders cart responses: a slow older one never overwrites a newer one. */
const cartSeq = createSequencer();
/** Cart mutations in flight; the drawer's line buttons stay locked meanwhile. */
let pending = 0;

function readConfig() {
  const el = document.getElementById("folio-shop");
  if (!el) return null;
  try {
    return JSON.parse(el.textContent || "{}");
  } catch {
    return null;
  }
}

const t = (key) => (cfg && cfg.strings && cfg.strings[key]) || "";

function errorText(code) {
  return t(`shop_error_${code}`) || t("shop_error_generic");
}

function money(minor) {
  try {
    return formatMoney(minor, cfg.currency, cfg.lang);
  } catch {
    return formatMoney(minor, cfg.currency || "MKD", "en");
  }
}

/** Calls the shop API; rejects with {code, status, data} on an error. */
async function api(method, path, body) {
  const sep = path.includes("?") ? "&" : "?";
  const res = await fetch(`${API}${path}${sep}lang=${encodeURIComponent(cfg.lang)}`, {
    method,
    credentials: "same-origin",
    headers: body ? { "Content-Type": "application/json" } : {},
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
  if (drawer && !drawer.hidden) renderDrawer();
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

async function loadCart() {
  const ticket = cartSeq.begin();
  try {
    const next = await api("GET", "/cart");
    if (!cartSeq.end(ticket)) return;
    cartMsg = "";
    setCart(next);
  } catch (err) {
    if (!cartSeq.end(ticket)) return;
    // Keep the count as it is; an open drawer shows the error.
    cartMsg = errorText(err.code);
    renderDrawer();
  }
}

// ── Cart lines (drawer; shared with the cart page later) ─────────────────────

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
    const qty = el(
      "div",
      { class: "folio-cart-qty", role: "group", "aria-label": t("cart_qty") },
      el("button", {
        type: "button",
        "data-cart-action": "dec",
        "data-variant": line.variant_id,
        "aria-label": "−",
        disabled: !line.available || line.qty <= 1,
        text: "−",
      }),
      el("span", { class: "folio-cart-qty-n", text: String(line.qty) }),
      el("button", {
        type: "button",
        "data-cart-action": "inc",
        "data-variant": line.variant_id,
        "aria-label": "+",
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
            "data-variant": line.variant_id,
            text: t("cart_remove"),
          }),
        ),
      ),
    );
  }
  list.append(ul);
}

async function lineAction(action, variantId) {
  const line = cart && cart.items.find((l) => String(l.variant_id) === String(variantId));
  if (!line) return;
  pending++;
  cartMsg = "";
  renderDrawer();
  try {
    if (action === "remove") {
      await cartRequest("DELETE", `/cart/items/${line.variant_id}`);
    } else {
      const qty = line.qty + (action === "inc" ? 1 : -1);
      await cartRequest("PATCH", `/cart/items/${line.variant_id}`, { qty });
    }
  } catch (err) {
    await loadCart();
    cartMsg = errorText(err.code);
  } finally {
    pending--;
    renderDrawer();
    // Re-rendering replaced the clicked button: keep focus in the drawer.
    const again = drawer.querySelector(
      `[data-cart-action="${action}"][data-variant="${CSS.escape(String(variantId))}"]:not(:disabled)`,
    );
    (again || drawer.querySelector(".folio-drawer-close")).focus();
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
    if (btn && !btn.disabled) lineAction(btn.dataset.cartAction, btn.dataset.variant);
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
  drawer.toggleAttribute("aria-busy", pending > 0);
  if (pending > 0) {
    drawer.querySelectorAll("[data-cart-action]").forEach((b) => (b.disabled = true));
  }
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
    data = JSON.parse(root.querySelector("[data-product-buy-data]").textContent);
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
    if (document.querySelector("[data-cart-count]")) loadCart();
  }

  if (blocks.length) {
    const ids = [];
    for (const b of blocks) {
      try {
        const d = JSON.parse(b.querySelector("[data-product-buy-data]").textContent);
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
  if (e.persisted && cfg) loadCart();
});
