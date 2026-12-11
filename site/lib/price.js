// Prices are integer minor units (1/100 of the currency unit).
export function formatPrice(minor, currency, lang) {
  const whole = minor % 100 === 0;
  return new Intl.NumberFormat(lang, {
    style: "currency",
    currency,
    minimumFractionDigits: whole ? 0 : 2,
    maximumFractionDigits: whole ? 0 : 2,
  }).format(minor / 100);
}

/**
 * The money format of one currency and language, taken from this (build)
 * process's Intl, for shop.js: browsers may lack a locale's data (Chrome
 * has none for "mk") and would format prices differently from the pages.
 * tpl holds "{n}" where the number goes.
 */
export function moneyFormat(currency, lang) {
  const parts = new Intl.NumberFormat(lang, {
    style: "currency",
    currency,
    minimumFractionDigits: 2,
    maximumFractionDigits: 2,
  }).formatToParts(1234567.89);
  const number = new Set(["integer", "group", "decimal", "fraction"]);
  let tpl = "";
  for (const p of parts) {
    if (!number.has(p.type)) tpl += p.value;
    else if (!tpl.endsWith("{n}")) tpl += "{n}";
  }
  // Some languages leave 4-digit amounts ungrouped (1200, but 12 000).
  const group4 = new Intl.NumberFormat(lang, { style: "currency", currency })
    .formatToParts(1000)
    .some((p) => p.type === "group");
  return {
    tpl,
    group: parts.find((p) => p.type === "group")?.value ?? "",
    group4,
    decimal: parts.find((p) => p.type === "decimal")?.value ?? ".",
  };
}

export function productPrice(product, currency, lang) {
  // The search page's card template (lib/searchIndex.js SEARCH_CARD_PRODUCT).
  if (product && product.__tpl) {
    return { current: "__fprice__", regular: "__fregular__", from: true };
  }
  const from = product.price_min_minor !== product.price_max_minor;
  return {
    current: formatPrice(product.price_min_minor, currency, lang),
    regular:
      !from && product.on_sale
        ? formatPrice(product.regular_min_minor, currency, lang)
        : null,
    from,
  };
}
