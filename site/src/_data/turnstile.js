/**
 * Cloudflare Turnstile site key ({ siteKey }), "" when Turnstile is off
 * (TURNSTILE_SITE_KEY / TURNSTILE_SECRET_KEY unset on the backend).
 */
const BACKEND_URL = process.env.BACKEND_URL ?? "http://localhost:8080";

export default async function () {
  try {
    const res = await fetch(`${BACKEND_URL}/api/v1/config/turnstile`);
    if (res.ok) {
      const data = await res.json();
      return { siteKey: typeof data?.site_key === "string" ? data.site_key : "" };
    }
  } catch {
    console.warn("[folio] Could not fetch Turnstile config — forms render without it.");
  }
  return { siteKey: "" };
}
