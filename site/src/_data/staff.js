/**
 * Public staff profiles (people bookable through a calendar) per language.
 *
 * Exports:
 *   staff.byLang — { [langCode]: PublicStaff[] }  ({id, calendar_id, name, description, image})
 * The backend already falls back to the default language for blank text.
 * Empty when the catalog is disabled.
 */
import shopData from "./shop.js";

const BACKEND_URL = process.env.BACKEND_URL ?? "http://localhost:8080";

export default async function () {
  let languages = [{ code: "en", label: "English", dir: "ltr", default: true }];

  try {
    const langRes = await fetch(`${BACKEND_URL}/api/v1/config/languages`);
    if (langRes.ok) languages = await langRes.json();
  } catch {
    console.warn("[folio] Could not fetch language config for staff data");
  }

  const byLang = {};
  for (const lang of languages) byLang[lang.code] = [];

  const shop = await shopData();
  if (!shop.catalog) return { byLang };

  for (const lang of languages) {
    try {
      const res = await fetch(`${BACKEND_URL}/api/v1/staff?lang=${lang.code}`);
      if (res.ok) {
        const data = await res.json();
        byLang[lang.code] = Array.isArray(data) ? data : [];
      }
    } catch {
      console.warn(`[folio] Could not fetch staff for lang: ${lang.code}`);
    }
  }

  return { byLang };
}
