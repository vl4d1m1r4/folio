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

export function productPrice(product, currency, lang) {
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
