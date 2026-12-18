/**
 * shop-core.js — pure helpers for the buy block and the cart drawer (no DOM).
 * Imported by shop.js in the browser and by site/lib/shopCore.test.js.
 */

/**
 * The variant for a selection, or null when an option is unselected or the
 * combination has no enabled variant. `selected` is {optionKey: valueKey};
 * `options` (required for a product with options) gives the order of
 * value_keys. A product without options returns its single variant.
 */
export function findVariant(variants, selected, options) {
  if (!Array.isArray(variants) || variants.length === 0) return null;
  const keys = Array.isArray(options) ? options.map((o) => o.key) : [];
  if (keys.length === 0) {
    const plain = variants.filter((v) => !v.value_keys || v.value_keys.length === 0);
    return plain.length === 1 ? plain[0] : null;
  }
  const sel = selected || {};
  const wanted = keys.map((k) => sel[k]);
  if (wanted.some((v) => v == null || v === "")) return null;
  return (
    variants.find(
      (v) =>
        Array.isArray(v.value_keys) &&
        v.value_keys.length === wanted.length &&
        v.value_keys.every((vk, i) => vk === wanted[i]),
    ) ?? null
  );
}

/** A variant is available unless the stock response says it is not. */
function inStock(stock, id) {
  const e = stock ? stock[String(id)] : undefined;
  return !e || e.available !== false;
}

/**
 * {optionKey: {valueKey: "available"|"soldout"|"none"}} for the current
 * selection. A value is judged with the other options' current selections
 * (unselected options match anything): "none" when no enabled variant has
 * it, "soldout" when every such variant is out of stock.
 */
export function optionStates(options, variants, selected, stock) {
  const sel = selected || {};
  const out = {};
  (options || []).forEach((opt, idx) => {
    out[opt.key] = {};
    for (const val of opt.values || []) {
      const matches = (variants || []).filter((v) => {
        const vk = v.value_keys || [];
        if (vk[idx] !== val.key) return false;
        return (options || []).every(
          (o, j) => j === idx || !sel[o.key] || vk[j] === sel[o.key],
        );
      });
      out[opt.key][val.key] =
        matches.length === 0
          ? "none"
          : matches.some((v) => inStock(stock, v.id))
            ? "available"
            : "soldout";
    }
  });
  return out;
}

/**
 * Same rules as site/lib/price.js formatPrice: whole amounts drop decimals.
 * With fmt (moneyFormat from the build) the browser's Intl is not used, so a
 * locale the browser lacks still formats like the built pages.
 */
export function formatMoney(minor, currency, locale, fmt) {
  const whole = minor % 100 === 0;
  if (fmt && fmt.tpl && fmt.tpl.includes("{n}")) {
    const abs = Math.abs(minor);
    const digits = String(Math.floor(abs / 100));
    const units =
      digits.length < 5 && fmt.group4 === false
        ? digits
        : digits.replace(/\B(?=(\d{3})+(?!\d))/g, fmt.group);
    const num = whole ? units : units + fmt.decimal + String(abs % 100).padStart(2, "0");
    return (minor < 0 ? "-" : "") + fmt.tpl.replace("{n}", num);
  }
  return new Intl.NumberFormat(locale, {
    style: "currency",
    currency,
    minimumFractionDigits: whole ? 0 : 2,
    maximumFractionDigits: whole ? 0 : 2,
  }).format(minor / 100);
}

/** Replace every {number} in a ui string. */
export function replaceNumber(text, number) {
  return String(text ?? "").split("{number}").join(String(number));
}

/** Unit price of a variant: sale price if set, else the regular price. */
export function unitPrice(variant) {
  return variant.sale_price_minor ?? variant.price_minor;
}

/**
 * Orders cart responses so a stale one never overwrites a newer state.
 * begin(write) when a request starts, end(ticket, write) once it settles
 * (success or error); apply the response only when end() returns true.
 * - A write (add, change, remove) is applied unless a later write started.
 * - A read (GET) is applied only if no write started after it, none is still
 *   in flight, and no later response was applied.
 */
export function createSequencer() {
  let issued = 0;
  let applied = 0;
  let lastWrite = 0;
  let writesInFlight = 0;
  return {
    begin(write = false) {
      const ticket = ++issued;
      if (write) {
        lastWrite = ticket;
        writesInFlight++;
      }
      return ticket;
    },
    // failed: the write got no cart back (an error), so nothing is applied.
    end(ticket, write = false, failed = false) {
      if (write) writesInFlight--;
      const ok = write
        ? !failed && ticket === lastWrite
        : writesInFlight === 0 && ticket > lastWrite && ticket > applied;
      if (ok) applied = Math.max(applied, ticket);
      return ok;
    },
    // True once every write has ended but none of them left the cart state
    // newer than the last write (each was dropped or failed): reload it.
    stale() {
      return writesInFlight === 0 && applied < lastWrite;
    },
  };
}

/**
 * The shipping zone for a country: the first zone that lists it (zones come
 * in the commerce sort order), or null when nothing ships there.
 */
export function zoneFor(zones, country) {
  if (!Array.isArray(zones)) return null;
  return zones.find((z) => Array.isArray(z.countries) && z.countries.includes(country)) ?? null;
}

/**
 * The checkout summary figures, as commerce computes them: booking lines are
 * not shipped, so shipping (the zone's flat rate, or 0 once the shipped
 * lines' subtotal reaches its free_over_minor, inclusive) uses the other
 * lines only, and a cart of booking lines alone has shipping 0 with no zone.
 * Otherwise, with no zone, shipping_minor is null and the total is the
 * subtotal (checkout then fails with no_shipping).
 */
export function checkoutTotals(cart, zone) {
  const subtotal = cart ? cart.subtotal_minor || 0 : 0;
  const items = (cart && Array.isArray(cart.items) && cart.items) || [];
  const booked = items.filter((i) => i && i.booking);
  if (items.length > 0 && booked.length === items.length) {
    return { subtotal_minor: subtotal, shipping_minor: 0, total_minor: subtotal };
  }
  if (!zone) return { subtotal_minor: subtotal, shipping_minor: null, total_minor: subtotal };
  const shipped = subtotal - booked.reduce((sum, i) => sum + (i.line_total_minor || 0), 0);
  const free = zone.free_over_minor != null && shipped >= zone.free_over_minor;
  const shipping = free ? 0 : zone.rate_minor || 0;
  return { subtotal_minor: subtotal, shipping_minor: shipping, total_minor: subtotal + shipping };
}

/** The required checkout fields: the address only when the order ships. */
export function checkoutFields(needsShipping) {
  const contact = ["name", "email", "phone"];
  return needsShipping ? [...contact, "line1", "city", "postal_code", "country"] : contact;
}

/**
 * The country to select after the checkout options are (re)loaded: the
 * current one while it is still offered, else the first, else "".
 */
export function keepCountry(countries, current) {
  if (!Array.isArray(countries) || countries.length === 0) return "";
  if (!current) return countries[0];
  // A country the buyer chose that is no longer offered is not swapped for
  // another one: the buyer has to pick again.
  return countries.includes(current) ? current : "";
}

/** A country's name in `lang` (Intl.DisplayNames), else in English, else the code. */
export function regionName(code, lang) {
  for (const locale of [lang, "en"]) {
    try {
      const name = new Intl.DisplayNames([locale], { type: "region" }).of(code);
      if (name) return name;
    } catch {
      // bad locale or code: try the next
    }
  }
  return code;
}

/** The DOM key of a cart line: booking lines by line id, the rest by variant. */
export function lineKey(item) {
  return item && item.booking ? `l${item.line_id}` : `v${item.variant_id}`;
}

/**
 * An instant's wall-clock date (dd.mm.yyyy) and time (HH:MM, 24 h) in `zone`,
 * built from numeric parts so a browser without the page's locale data still
 * shows the same text. Zone names that Intl rejects fall back to UTC.
 */
export function zonedDateTime(iso, zone) {
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return { date: "", time: "" };
  for (const z of [zone || "UTC", "UTC"]) {
    let parts;
    try {
      parts = new Intl.DateTimeFormat("en-US", {
        timeZone: z,
        year: "numeric",
        month: "2-digit",
        day: "2-digit",
        hour: "2-digit",
        minute: "2-digit",
        hourCycle: "h23",
      }).formatToParts(d);
    } catch {
      continue; // try UTC
    }
    const p = Object.fromEntries(parts.map((x) => [x.type, x.value]));
    const two = (n) => String(n).padStart(2, "0");
    // Some engines write midnight as "24" even with h23.
    const hour = Number(p.hour) % 24;
    return {
      date: `${two(Number(p.day))}.${two(Number(p.month))}.${p.year}`,
      time: `${two(hour)}:${two(Number(p.minute))}`,
    };
  }
  return { date: "", time: "" };
}

/**
 * The display parts of a booking line: {title, person, date, time, zone,
 * expires}. Times show in `tz`, else the line's buyer zone, else the
 * calendar's. `expires` is the hold's local end time, only while it is live.
 * `lang` is kept for callers; dates and times use fixed formats.
 */
export function bookingSummary(item, staffNames, lang, tz) {
  const b = (item && item.booking) || {};
  const zone = tz || b.buyer_tz || b.calendar_tz || "UTC";
  const start = zonedDateTime(b.start_utc, zone);
  const end = zonedDateTime(b.end_utc, zone);
  return {
    title: (item && item.title) || "",
    person: (staffNames && staffNames[b.calendar_id]) || "",
    date: start.date,
    time: `${start.time}–${end.time}`,
    zone,
    expires: b.live && b.expires_at ? zonedDateTime(b.expires_at, zone).time : "",
  };
}

/** An order the buyer still has to pay by bank transfer (unpaid, not cancelled). */
export function awaitsTransfer(order) {
  return !!order && order.payment_method === "bank_transfer" && !order.paid_at && order.status !== "cancelled";
}

/**
 * The earliest pay-by time of an order awaiting a bank transfer, in that
 * appointment's buyer zone (else its calendar's): {date, time, zone}, or
 * null when the order is not awaiting one or has no pay-by time.
 */
export function orderPayBy(order) {
  if (!awaitsTransfer(order)) return null;
  let first = null;
  for (const line of order.lines || []) {
    const a = line && line.appointment;
    if (!a || !a.pay_by) continue;
    if (!first || Date.parse(a.pay_by) < Date.parse(first.pay_by)) first = a;
  }
  if (!first) return null;
  const zone = first.buyer_tz || first.calendar_tz || "UTC";
  return { ...zonedDateTime(first.pay_by, zone), zone };
}

/**
 * The gateway form of a card payment ({url, fields} from commerce): the
 * action and the fields as [name, value] string pairs, for the caller to
 * build with DOM APIs (never innerHTML). Throws on a missing or non-http(s)
 * and non-root-relative url.
 */
export function buildPayForm(payment) {
  const url = payment && typeof payment.url === "string" ? payment.url : "";
  if (!/^(https?:\/\/|\/(?![/\\]))/i.test(url)) throw new Error("invalid payment url");
  const fields = Object.entries((payment && payment.fields) || {}).map(([k, v]) => [String(k), String(v ?? "")]);
  return { action: url, fields };
}

/**
 * An unpaid card order the buyer can still pay: not paid, not cancelled and
 * before its pay_by time (now: ms, injectable for tests).
 */
export function awaitsCard(order, now = Date.now()) {
  if (!order || order.payment_method !== "card" || order.paid_at || order.status === "cancelled") return false;
  const by = order.pay_by ? Date.parse(order.pay_by) : NaN;
  return Number.isFinite(by) && by > now;
}
