/**
 * shop-core.js — pure helpers for the buy block and the cart drawer (no DOM).
 * Imported by shop.js in the browser and by site/lib/shopCore.test.js.
 */

/**
 * The variant for a selection, or null when an option is unselected or the
 * combination has no enabled variant. `selected` is {optionKey: valueKey}.
 * With `options` the selection is read in option order (value_keys order);
 * without them, in the selection's own key order. A product without options
 * returns its single variant.
 */
export function findVariant(variants, selected, options) {
  if (!Array.isArray(variants) || variants.length === 0) return null;
  const sel = selected || {};
  const keys = Array.isArray(options)
    ? options.map((o) => o.key)
    : Object.keys(sel);
  if (keys.length === 0) {
    return variants.find((v) => !v.value_keys || v.value_keys.length === 0) ?? variants[0];
  }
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
