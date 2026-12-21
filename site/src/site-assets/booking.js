/**
 * booking.js — the booking block on a bookable product's page: person, time
 * zone, a month calendar of free days, the free times of a day, then "Book",
 * which holds the time as a cart line and opens the cart drawer.
 * Loaded (as a module) only while the shop is selling, on the page of a
 * bookable product. Strings, currency and the money format come from the
 * #folio-shop config (shop.js); the cart and the drawer are shop.js's.
 * Talks to the commerce booking API through Folio's /shop/api proxy. The
 * server decides availability, the price and the time-of-day groups.
 */
import { api, holdBooking, openDrawer, shopConfig } from "/site-assets/shop.js";
import { createSequencer, formatMoney } from "/site-assets/shop-core.js";
import {
  addDays,
  groupByDaypart,
  initialZone,
  monthGrid,
  monthOf,
  selectionAfterHold,
  shiftMonth,
  slotLabel,
  totalPrice,
  validZone,
} from "/site-assets/booking-core.js";

const TZ_KEY = "folio_booking_tz";
const DAYPARTS = ["morning", "afternoon", "evening"];

function savedZone() {
  try {
    return localStorage.getItem(TZ_KEY);
  } catch {
    return null;
  }
}

function saveZone(zone) {
  try {
    localStorage.setItem(TZ_KEY, zone);
  } catch {
    // storage blocked: the choice lasts for this page only
  }
}

function zoneList() {
  try {
    return Intl.supportedValuesOf("timeZone");
  } catch {
    return [];
  }
}

/** The local date ("2026-12-16") of an instant in zone (the browser's when empty). */
function localDate(instant, zone) {
  const parts = new Intl.DateTimeFormat("en-CA", {
    timeZone: zone || undefined,
    year: "numeric",
    month: "2-digit",
    day: "2-digit",
  }).formatToParts(new Date(instant));
  const get = (type) => parts.find((p) => p.type === type).value;
  return `${get("year")}-${get("month")}-${get("day")}`;
}

function newKey() {
  if (crypto.randomUUID) return crypto.randomUUID();
  const bytes = crypto.getRandomValues(new Uint8Array(16));
  return [...bytes].map((b) => b.toString(16).padStart(2, "0")).join("");
}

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

let uid = 0;

function wire(root) {
  const cfg = shopConfig();
  let data;
  try {
    data = JSON.parse(root.querySelector('script[type="application/json"][data-booking-data]').textContent);
  } catch {
    return;
  }
  if (!cfg || !data || !data.booking) return;
  const bd = data.booking;
  const names = data.names || {};
  const id = `folio-booking-${++uid}`;

  const t = (key) => (cfg.strings && cfg.strings[key]) || "";
  const errorText = (code) => t(`shop_error_${code}`) || t("shop_error_generic");
  const money = (minor, currency = cfg.currency) => {
    try {
      return formatMoney(minor, currency, cfg.lang, currency === cfg.currency ? cfg.money : null);
    } catch {
      return formatMoney(minor, "MKD", "en");
    }
  };

  const personSel = root.querySelector("[data-booking-person]");
  const tzSel = root.querySelector("[data-booking-tz]");
  const calEl = root.querySelector("[data-booking-calendar]");
  const timesEl = root.querySelector("[data-booking-times]");
  const priceEl = root.querySelector("[data-booking-price]");
  const bookBtn = root.querySelector("[data-booking-book]");
  const statusEl = root.querySelector("[data-booking-status]");
  const initialPrice = priceEl ? priceEl.innerHTML : "";

  const tz0 = initialZone(savedZone(), null);
  const state = {
    calendar: bd.choose_person ? null : bd.calendar_id,
    fee: bd.choose_person ? 0 : bd.fee_minor || 0,
    // null until known: the request then omits tz and commerce answers in
    // its display zone, which is adopted from the answer.
    tz: tz0,
    month: monthOf(localDate(Date.now(), tz0)),
    days: null, // Set of free dates in month, null while loading
    daysMsg: "",
    date: null,
    slots: null, // null while loading
    timesMsg: "",
    price: null, // the server's price for the current calendar
    selected: null, // start_utc
    holding: false,
    key: null,
    keyFor: "",
    focusDate: null,
    refocus: false,
    unbookable: false,
  };
  // Input generations: an answer to an older query is dropped.
  let daysGen = 0;
  let timesGen = 0;
  const daysSeq = createSequencer();
  const timesSeq = createSequencer();

  const say = (text, isError) => {
    statusEl.textContent = text;
    statusEl.toggleAttribute("data-error", !!isError);
  };

  const query = (path, params) => {
    const q = new URLSearchParams({ product: String(bd.product), calendar: String(state.calendar), ...params });
    if (state.tz) q.set("tz", state.tz);
    return `/booking/${path}?${q}`;
  };

  // ── Time zone ───────────────────────────────────────────────────────────────

  function fillZones() {
    const zones = zoneList();
    if (state.tz && !zones.includes(state.tz)) zones.unshift(state.tz);
    const opts = zones.map((z) => el("option", { value: z, text: z.replace(/_/g, " ") }));
    if (!state.tz) opts.unshift(el("option", { value: "", text: "—" }));
    tzSel.replaceChildren(...opts);
    tzSel.value = state.tz || "";
  }

  /** Takes the zone commerce answered in while none was chosen. */
  function adoptZone(zone) {
    if (state.tz || !validZone(zone)) return;
    state.tz = zone;
    fillZones();
  }

  tzSel.addEventListener("change", () => {
    const zone = tzSel.value;
    if (!validZone(zone) || zone === state.tz) return;
    state.tz = zone;
    saveZone(zone);
    tzSel.querySelector('option[value=""]')?.remove();
    // The selected instant keeps its place: show it on its date in the new zone.
    if (state.selected) state.date = localDate(state.selected, zone);
    if (state.date) state.month = monthOf(state.date);
    say("");
    if (!state.calendar) return;
    loadDays();
    if (state.date) loadTimes();
  });

  // ── Person ──────────────────────────────────────────────────────────────────

  if (personSel) {
    personSel.addEventListener("change", () => {
      const cal = Number(personSel.value) || null;
      const person = (bd.people || []).find((p) => p.calendar_id === cal);
      state.calendar = person ? cal : null;
      state.fee = person ? person.fee_minor || 0 : 0;
      state.date = null;
      state.selected = null;
      state.slots = null;
      state.price = null;
      state.days = null;
      state.unbookable = false;
      daysGen++;
      timesGen++;
      say("");
      render();
      if (state.calendar) loadDays();
    });
  }

  // ── Days ────────────────────────────────────────────────────────────────────

  async function loadDays() {
    const gen = ++daysGen;
    state.days = null;
    state.daysMsg = "";
    renderCalendar();
    const ticket = daysSeq.begin();
    let res = null;
    let err = null;
    try {
      res = await api("GET", query("days", { month: state.month }));
    } catch (e) {
      err = e;
    }
    if (!daysSeq.end(ticket) || gen !== daysGen) return;
    if (err) {
      state.days = new Set();
      if (err.code === "not_bookable") state.unbookable = true;
      state.daysMsg = err.code === "not_bookable" ? t("booking_error") : errorText(err.code);
    } else {
      adoptZone(res.tz);
      state.days = new Set(res.days || []);
      state.daysMsg = state.days.size ? "" : t("booking_no_days");
    }
    renderCalendar();
  }

  function currentMonth() {
    return monthOf(localDate(Date.now(), state.tz));
  }

  function goMonth(month, focusDate) {
    if (month < currentMonth()) return false;
    state.month = month;
    state.focusDate = focusDate || null;
    loadDays();
    return true;
  }

  function dayLabel(date) {
    const [y, m, d] = date.split("-").map(Number);
    const wd = (new Date(Date.UTC(y, m - 1, d)).getUTCDay() + 6) % 7;
    const long = names.weekdays_long ? names.weekdays_long[wd] : "";
    const month = names.months ? names.months[m - 1] : "";
    return `${long ? long + ", " : ""}${d} ${month} ${y}`.trim();
  }

  function monthTitle(month) {
    const [y, m] = month.split("-").map(Number);
    return `${names.months ? names.months[m - 1] : month} ${y}`;
  }

  function renderCalendar() {
    if (!state.calendar || state.unbookable) {
      calEl.replaceChildren(
        state.unbookable ? el("p", { class: "folio-booking-msg", "data-error": true, text: state.daysMsg }) : "",
      );
      calEl.removeAttribute("aria-busy");
      return;
    }
    // Re-rendering replaces the buttons: keep the keyboard focus in place.
    const active = document.activeElement;
    const navFocus = active && calEl.contains(active) ? active.dataset.bookingMonth : undefined;
    const dayFocus = !!(active && calEl.contains(active) && active.dataset.date);
    const title = monthTitle(state.month);
    const prev = el("button", {
      type: "button",
      class: "folio-booking-nav",
      "data-booking-month": "-1",
      "aria-label": t("booking_prev_month"),
      disabled: state.month <= currentMonth(),
      text: "‹",
    });
    const next = el("button", {
      type: "button",
      class: "folio-booking-nav",
      "data-booking-month": "1",
      "aria-label": t("booking_next_month"),
      text: "›",
    });
    const head = el(
      "div",
      { class: "folio-booking-cal-head" },
      prev,
      el("p", { class: "folio-booking-month", id: `${id}-month`, "aria-live": "polite", text: title }),
      next,
    );
    const weeks = monthGrid(state.month);
    const inMonth = (d) => d && monthOf(d) === state.month;
    const free = (d) => state.days && state.days.has(d);
    const firstFree = weeks.flat().find((c) => c.date && free(c.date));
    const focusDate =
      (inMonth(state.focusDate) && state.focusDate) ||
      (inMonth(state.date) && state.date) ||
      (firstFree && firstFree.date) ||
      `${state.month}-01`;
    const thead = el(
      "thead",
      null,
      el(
        "tr",
        { role: "row" },
        ...(names.weekdays || ["Mo", "Tu", "We", "Th", "Fr", "Sa", "Su"]).map((w, i) =>
          el("th", {
            role: "columnheader",
            scope: "col",
            abbr: names.weekdays_long ? names.weekdays_long[i] : null,
            text: w,
          }),
        ),
      ),
    );
    const tbody = el("tbody");
    for (const week of weeks) {
      const tr = el("tr", { role: "row" });
      for (const cell of week) {
        if (!cell.date) {
          tr.append(el("td", { role: "gridcell" }));
          continue;
        }
        const ok = free(cell.date);
        const btn = el("button", {
          type: "button",
          class: "folio-booking-day",
          "data-date": cell.date,
          "aria-label": dayLabel(cell.date),
          "aria-disabled": ok ? null : "true",
          "aria-pressed": cell.date === state.date ? "true" : "false",
          tabindex: cell.date === focusDate ? "0" : "-1",
          text: String(Number(cell.date.slice(8))),
        });
        tr.append(el("td", { role: "gridcell" }, btn));
      }
      tbody.append(tr);
    }
    const grid = el(
      "table",
      { class: "folio-booking-grid", role: "grid", "aria-labelledby": `${id}-month` },
      thead,
      tbody,
    );
    const msg =
      state.days === null
        ? el("p", { class: "folio-booking-msg", text: t("booking_loading") })
        : state.daysMsg
          ? el("p", { class: "folio-booking-msg", text: state.daysMsg })
          : null;
    calEl.replaceChildren(head, grid, msg || "");
    calEl.toggleAttribute("aria-busy", state.days === null);
    if (state.refocus || dayFocus) {
      state.refocus = false;
      const b = calEl.querySelector(`[data-date="${focusDate}"]`);
      if (b) b.focus();
    } else if (navFocus) {
      const b = calEl.querySelector(`[data-booking-month="${navFocus}"]`);
      (b && !b.disabled ? b : calEl.querySelector(`[data-date="${focusDate}"]`))?.focus();
    }
  }

  calEl.addEventListener("click", (e) => {
    const target = e.target instanceof Element ? e.target : null;
    if (!target) return;
    const nav = target.closest("[data-booking-month]");
    if (nav && !nav.disabled) {
      goMonth(shiftMonth(state.month, Number(nav.dataset.bookingMonth)));
      return;
    }
    const day = target.closest("[data-date]");
    if (!day || day.getAttribute("aria-disabled") === "true") return;
    selectDate(day.dataset.date);
  });

  // Roving tabindex: the focused (or last focused) day is the grid's tab stop.
  calEl.addEventListener("focusin", (e) => {
    const day = e.target instanceof Element ? e.target.closest("[data-date]") : null;
    if (!day) return;
    state.focusDate = day.dataset.date;
    calEl.querySelectorAll("[data-date]").forEach((b) => (b.tabIndex = b === day ? 0 : -1));
  });

  calEl.addEventListener("keydown", (e) => {
    const day = e.target instanceof Element ? e.target.closest("[data-date]") : null;
    if (!day) return;
    const step = { ArrowLeft: -1, ArrowRight: 1, ArrowUp: -7, ArrowDown: 7 }[e.key];
    if (!step) return;
    e.preventDefault();
    const to = addDays(day.dataset.date, step);
    if (monthOf(to) !== state.month) {
      state.refocus = true;
      if (!goMonth(monthOf(to), to)) state.refocus = false;
      return;
    }
    calEl.querySelector(`[data-date="${to}"]`)?.focus();
  });

  // ── Times ───────────────────────────────────────────────────────────────────

  function selectDate(date) {
    state.date = date;
    state.focusDate = date;
    state.selected = null;
    say("");
    calEl.querySelectorAll("[data-date]").forEach((b) => {
      b.setAttribute("aria-pressed", b.dataset.date === date ? "true" : "false");
    });
    loadTimes();
  }

  async function loadTimes() {
    const gen = ++timesGen;
    state.slots = null;
    state.timesMsg = "";
    renderTimes();
    updateBook();
    const ticket = timesSeq.begin();
    let res = null;
    let err = null;
    try {
      res = await api("GET", query("times", { date: state.date }));
    } catch (e) {
      err = e;
    }
    if (!timesSeq.end(ticket) || gen !== timesGen) return;
    if (err) {
      state.slots = [];
      state.timesMsg = err.code === "not_bookable" ? t("booking_error") : errorText(err.code);
    } else {
      adoptZone(res.tz);
      state.slots = res.slots || [];
      if (res.price && res.currency === cfg.currency) state.price = res.price.total_minor;
      state.timesMsg = state.slots.length ? "" : t("booking_no_times");
    }
    if (state.selected && !state.slots.some((s) => s.start_utc === state.selected)) state.selected = null;
    renderTimes();
    updatePrice();
    updateBook();
  }

  function renderTimes() {
    if (!state.calendar || !state.date) {
      timesEl.replaceChildren();
      timesEl.removeAttribute("aria-busy");
      return;
    }
    timesEl.toggleAttribute("aria-busy", state.slots === null);
    if (state.slots === null) {
      timesEl.replaceChildren(el("p", { class: "folio-booking-msg", text: t("booking_loading") }));
      return;
    }
    const groups = groupByDaypart(state.slots);
    const parts = [];
    for (const part of DAYPARTS) {
      if (!groups[part].length) continue;
      const titleId = `${id}-${part}`;
      parts.push(
        el(
          "div",
          { class: "folio-booking-daypart", role: "group", "aria-labelledby": titleId },
          el("p", { class: "folio-booking-daypart-title", id: titleId, text: t(`booking_${part}`) }),
          el(
            "div",
            { class: "folio-booking-slots" },
            ...groups[part].map((s) =>
              el("button", {
                type: "button",
                class: "folio-booking-slot",
                "data-start": s.start_utc,
                "aria-pressed": s.start_utc === state.selected ? "true" : "false",
                text: slotLabel(s, state.slots),
              }),
            ),
          ),
        ),
      );
    }
    timesEl.replaceChildren(
      ...parts,
      state.timesMsg ? el("p", { class: "folio-booking-msg", text: state.timesMsg }) : "",
    );
  }

  timesEl.addEventListener("click", (e) => {
    const btn = e.target instanceof Element ? e.target.closest("[data-start]") : null;
    if (!btn) return;
    state.selected = btn.dataset.start;
    timesEl.querySelectorAll("[data-start]").forEach((b) => {
      b.setAttribute("aria-pressed", b === btn ? "true" : "false");
    });
    say("");
    updateBook();
  });

  // ── Price and Book ──────────────────────────────────────────────────────────

  function updatePrice() {
    if (!priceEl) return;
    if (!state.calendar) {
      priceEl.innerHTML = initialPrice;
      return;
    }
    priceEl.textContent = money(state.price ?? totalPrice(bd.base_minor, state.fee));
  }

  function updateBook() {
    bookBtn.disabled = state.holding || !state.calendar || !state.selected;
    root.toggleAttribute("aria-busy", state.holding);
  }

  /**
   * The client key for a hold of `selection`: a retry after a network error
   * or a 5xx reuses it (the same hold if the first request did land); any
   * answer from the server spends it (see forgetKey).
   */
  function keyFor(selection) {
    if (state.keyFor !== selection) {
      state.key = newKey();
      state.keyFor = selection;
    }
    return state.key;
  }

  function forgetKey() {
    state.key = null;
    state.keyFor = "";
  }

  async function hold(cal, start) {
    const body = () => ({
      product: bd.product,
      calendar: cal,
      start_utc: start,
      tz: state.tz || "",
      client_key: keyFor(`${cal}|${start}`),
    });
    try {
      return await holdBooking(body());
    } catch (err) {
      // A key whose line is gone (removed in the drawer, or swept) is spent:
      // try once more with a fresh one.
      if (err.status === 422 && err.data && err.data.field === "client_key") {
        forgetKey();
        return await holdBooking(body());
      }
      throw err;
    }
  }

  bookBtn.addEventListener("click", async () => {
    if (state.holding || !state.calendar || !state.selected) return;
    const cal = state.calendar;
    const start = state.selected;
    state.holding = true;
    updateBook();
    say(t("booking_loading"));
    try {
      const res = await hold(cal, start);
      forgetKey();
      let until = "";
      try {
        until = new Intl.DateTimeFormat(cfg.lang, {
          hour: "2-digit",
          minute: "2-digit",
          hourCycle: "h23", // as the slot labels
          timeZone: state.tz || undefined,
        }).format(new Date(res.expires_at));
      } catch {
        until = "";
      }
      say(until ? t("booking_hold_expires").split("{time}").join(until) : "");
      // The held time is no longer free: drop it and show the day afresh.
      state.selected = selectionAfterHold(state, cal, start);
      if (state.date) loadTimes();
      await openDrawer(bookBtn);
    } catch (err) {
      // Keep the key only for a retry that may hit a hold that did land.
      if (err.status && err.status < 500) forgetKey();
      if (err.code === "slot_taken") {
        // The buyer moved on (another person or time) meanwhile: the answer
        // is about a selection that is gone.
        if (state.calendar !== cal || state.selected !== start) return;
        const fresh = err.data && Array.isArray(err.data.slots) ? err.data.slots : null;
        state.selected = null;
        if (fresh && err.data.date === state.date) {
          state.slots = fresh;
          state.timesMsg = fresh.length ? "" : t("booking_no_times");
          if (!fresh.length && state.days) {
            state.days.delete(state.date);
            renderCalendar();
          }
          renderTimes();
        } else if (state.date) {
          loadTimes();
        }
        say(t("booking_slot_taken"), true);
        const first = timesEl.querySelector("[data-start]");
        if (first) first.focus();
      } else {
        say(err.code === "not_bookable" ? t("booking_error") : errorText(err.code), true);
      }
    } finally {
      state.holding = false;
      updateBook();
    }
  });

  // ── Start ───────────────────────────────────────────────────────────────────

  function render() {
    renderCalendar();
    renderTimes();
    updatePrice();
    updateBook();
  }

  fillZones();
  render();
  if (state.calendar) loadDays();
}

function onRender() {
  document.querySelectorAll("[data-booking]").forEach((root) => {
    if (root.dataset.bookingWired || !root.querySelector('script[type="application/json"][data-booking-data]')) return;
    root.dataset.bookingWired = "1";
    wire(root);
  });
}

document.addEventListener("folio:render", onRender);
