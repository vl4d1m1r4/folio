/**
 * Shop config: { catalog, commerce, selling, currency, default_vat_rate_bp }.
 * selling (cart, checkout and orders on the site) implies catalog and commerce.
 * Falls back to a disabled catalog with MKD on any failure, and to MKD when
 * the currency is not a 3-letter ISO code (Intl would throw on every price).
 * The fetch is memoised: products.js and product_categories.js reuse it.
 */
const BACKEND_URL = process.env.BACKEND_URL ?? "http://localhost:8080";
const CURRENCY_RE = /^[A-Z]{3}$/;

let cached;

export default function () {
  cached ??= load();
  return cached;
}

async function load() {
  const fallback = {
    catalog: false,
    commerce: false,
    selling: false,
    currency: "MKD",
    default_vat_rate_bp: 1800,
  };
  try {
    const res = await fetch(`${BACKEND_URL}/api/v1/config/shop`);
    if (!res.ok) return fallback;
    const data = await res.json();
    return {
      catalog: data?.catalog === true,
      commerce: data?.commerce === true,
      selling: data?.selling === true,
      currency:
        typeof data?.currency === "string" && CURRENCY_RE.test(data.currency)
          ? data.currency
          : fallback.currency,
      default_vat_rate_bp: Number.isFinite(data?.default_vat_rate_bp)
        ? data.default_vat_rate_bp
        : fallback.default_vat_rate_bp,
    };
  } catch {
    console.warn("[folio] Could not fetch shop config — catalog disabled.");
    return fallback;
  }
}
