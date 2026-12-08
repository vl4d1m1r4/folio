// Prices are integer minor units (1/100 of the currency unit).
// Same rules as site/lib/price.js.
export function formatPrice(
  minor: number,
  currency: string,
  lang: string,
): string {
  const whole = minor % 100 === 0;
  const format = (code: string) =>
    new Intl.NumberFormat(lang, {
      style: "currency",
      currency: code,
      minimumFractionDigits: whole ? 0 : 2,
      maximumFractionDigits: whole ? 0 : 2,
    }).format(minor / 100);
  try {
    return format(currency);
  } catch (e) {
    // An invalid stored currency code; the site falls back to MKD too.
    if (e instanceof RangeError && currency !== "MKD") return format("MKD");
    throw e;
  }
}

/**
 * Parses user input into minor units. Accepts "1.200" (thousands separator),
 * "1200,50" and "1200.50" (decimals). Returns null when invalid.
 */
export function parsePriceInput(text: string): number | null {
  let t = text.trim().replace(/\s/g, "");
  if (!t) return null;
  if (!/^\d[\d.,]*$/.test(t)) return null;
  const lastSep = Math.max(t.lastIndexOf("."), t.lastIndexOf(","));
  let intPart = t;
  let frac = "";
  if (lastSep >= 0) {
    const after = t.slice(lastSep + 1);
    const before = t.slice(0, lastSep);
    const sepChar = t[lastSep];
    // A separator followed by exactly 3 digits is a thousands separator.
    if (after.length === 3) {
      intPart = t.replace(/[.,]/g, "");
    } else if (after.length >= 1 && after.length <= 2) {
      if (/[.,]/.test(before) && before.includes(sepChar)) return null;
      intPart = before.replace(/[.,]/g, "");
      frac = after;
    } else {
      return null;
    }
  }
  t = intPart;
  if (!/^\d+$/.test(t)) return null;
  const minor = Number(t) * 100 + Number((frac + "00").slice(0, 2));
  return Number.isSafeInteger(minor) ? minor : null;
}

export const VAT_OPTIONS = [
  { bp: 1800, label: "18 %" },
  { bp: 1000, label: "10 %" },
  { bp: 500, label: "5 %" },
  { bp: 0, label: "0 %" },
];

/** Formats minor units for an editable input ("1.200" style is avoided: plain "1200" or "1200.50"). */
export function priceToInput(minor: number): string {
  const whole = Math.floor(minor / 100);
  const cents = minor % 100;
  return cents === 0
    ? String(whole)
    : `${whole}.${String(cents).padStart(2, "0")}`;
}
