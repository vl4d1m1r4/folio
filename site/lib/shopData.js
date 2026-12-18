/**
 * Build-time helpers for the shop UI (buy block data, the #folio-shop config).
 */

/** ui_strings keys shop.js needs in the browser. */
const SHOP_STRING_PREFIXES = ["cart_", "checkout_", "order_", "shop_error_", "booking_"];
const SHOP_STRING_KEYS = new Set(["product_sold_out", "product_choose_options"]);

/** The shop.js subset of one language's ui strings. */
export function shopStrings(strings) {
  const out = {};
  for (const [k, v] of Object.entries(strings ?? {})) {
    if (SHOP_STRING_KEYS.has(k) || SHOP_STRING_PREFIXES.some((p) => k.startsWith(p))) {
      out[k] = v;
    }
  }
  return out;
}

/**
 * JSON for a <script type="application/json"> body: `<`, `>`, `&` and the
 * JS line separators are \u-escaped, so the text can never close the tag.
 */
export function jsonScript(value) {
  return JSON.stringify(value ?? null)
    .replace(/</g, "\\u003c")
    .replace(/>/g, "\\u003e")
    .replace(/&/g, "\\u0026")
    .replace(/\u2028/g, "\\u2028")
    .replace(/\u2029/g, "\\u2029");
}

/**
 * Country names in lang by ISO code, from this (build) process's Intl, for
 * the checkout's country list: browsers may lack a locale's names (Chrome
 * has none for "mk").
 */
export function regionNames(lang) {
  let names;
  try {
    names = new Intl.DisplayNames([lang], { type: "region", fallback: "none" });
  } catch {
    return {};
  }
  const out = {};
  for (let a = 65; a <= 90; a++) {
    for (let b = 65; b <= 90; b++) {
      const code = String.fromCharCode(a, b);
      let name;
      try {
        name = names.of(code);
      } catch {
        continue;
      }
      if (name && name !== code && code !== "ZZ") out[code] = name; // ZZ: "Unknown region"
    }
  }
  return out;
}

/**
 * The booking block's data for a bookable product, or null. base_minor is the
 * service's price (the first enabled variant, sale price if set); the person
 * step adds each person's fee to it. Without the person step the product's
 * summary price already includes its one calendar's fee, so fee_minor is the
 * difference.
 */
export function bookingData(product) {
  const b = product?.booking;
  const v = product?.variants?.[0];
  if (!b || !v) return null;
  const base = v.sale_price_minor ?? v.price_minor;
  return {
    product: product.id,
    duration_min: b.duration_min,
    choose_person: !!b.choose_person,
    calendar_id: b.choose_person ? null : (b.calendar_id ?? null),
    people: (b.people ?? []).map((p) => ({
      calendar_id: p.calendar_id,
      name: p.name,
      fee_minor: p.fee_minor ?? 0,
    })),
    base_minor: base,
    fee_minor: b.choose_person ? 0 : Math.max(0, (product.price_min_minor ?? base) - base),
  };
}

/** The buy block's data for a public product: options and enabled variants. */
export function productBuyData(product) {
  return {
    options: (product?.options ?? []).map((o) => ({
      key: o.key,
      name: o.name,
      values: (o.values ?? []).map((v) => ({ key: v.key, label: v.label })),
    })),
    variants: (product?.variants ?? []).map((v) => ({
      id: v.id,
      value_keys: v.value_keys ?? [],
      price_minor: v.price_minor,
      sale_price_minor: v.sale_price_minor ?? null,
    })),
  };
}

/**
 * Month and weekday names in lang for the booking calendar, from this (build)
 * process's Intl: browsers may lack a locale's names (Chrome has none for
 * "mk"). Weekdays run Monday first.
 */
export function calendarNames(lang) {
  const fmt = (opts) => {
    try {
      return new Intl.DateTimeFormat(lang, { ...opts, timeZone: "UTC" });
    } catch {
      return new Intl.DateTimeFormat("en", { ...opts, timeZone: "UTC" });
    }
  };
  const month = fmt({ month: "long" });
  const short = fmt({ weekday: "short" });
  const long = fmt({ weekday: "long" });
  const months = [];
  for (let m = 0; m < 12; m++) months.push(month.format(new Date(Date.UTC(2026, m, 1))));
  const weekdays = [];
  const weekdaysLong = [];
  // 2024-01-01 was a Monday.
  for (let d = 0; d < 7; d++) {
    const dt = new Date(Date.UTC(2024, 0, 1 + d));
    weekdays.push(short.format(dt));
    weekdaysLong.push(long.format(dt));
  }
  return { months, weekdays, weekdays_long: weekdaysLong };
}

/** {calendar_id: name} from public staff profiles, for the cart's person row. */
export function staffNames(list) {
  const out = {};
  for (const p of list ?? []) {
    if (p && p.calendar_id != null && p.name) out[p.calendar_id] = p.name;
  }
  return out;
}

/**
 * {product_id: page URL} for the bookable products of one language, so the
 * checkout can link a booking line whose time was taken back to its product.
 */
export function bookingUrls(products, lang) {
  const out = {};
  for (const p of products ?? []) {
    if (p && p.booking && p.slug) out[p.id] = `/${lang}/products/${p.slug}.html`;
  }
  return out;
}
