/**
 * Shop config: { catalog, commerce, currency, default_vat_rate_bp }.
 * Falls back to a disabled catalog with MKD on any failure.
 */
const BACKEND_URL = process.env.BACKEND_URL ?? "http://localhost:8080";

export default async function () {
  const fallback = {
    catalog: false,
    commerce: false,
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
      currency:
        typeof data?.currency === "string" && data.currency.trim()
          ? data.currency.trim()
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
