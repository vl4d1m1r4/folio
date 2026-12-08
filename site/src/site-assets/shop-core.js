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

/** Same rules as site/lib/price.js formatPrice: whole amounts drop decimals. */
export function formatMoney(minor, currency, locale) {
  const whole = minor % 100 === 0;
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
