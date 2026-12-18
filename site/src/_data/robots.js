/**
 * Fetches the robots.txt text (Settings → SEO, or the built-in default) from
 * the backend. robots.11ty.js adds the Sitemap line.
 */
const BACKEND_URL = process.env.BACKEND_URL ?? "http://localhost:8080";

export default async function () {
  try {
    const res = await fetch(`${BACKEND_URL}/api/v1/config/robots`);
    if (res.ok) {
      const data = await res.json();
      if (typeof data?.content === "string") return { content: data.content };
    }
  } catch {
    // fall through
  }
  console.warn(
    "[folio] Could not reach backend for robots.txt — using fallback (allow all).",
  );
  return { content: "User-agent: *\nDisallow:\n" };
}
