/**
 * The product card design (Product Card builder), per language:
 * { byLang: { [langCode]: HomeBlock[] } }, visible root blocks in order with
 * their translations resolved. The product list, the category pages and the
 * search results draw every product with it; [] means the built-in card
 * (partials/product-card.njk).
 */
import shopData from "./shop.js";

const BACKEND_URL = process.env.BACKEND_URL ?? "http://localhost:8080";

export default async function () {
  const byLang = {};
  const shop = await shopData();
  if (!shop.catalog) return { byLang };

  let languages = [{ code: "en", label: "English", dir: "ltr", default: true }];
  try {
    const langRes = await fetch(`${BACKEND_URL}/api/v1/config/languages`);
    if (langRes.ok) languages = await langRes.json();
  } catch {
    console.warn("[folio] Could not fetch language config for product card data");
  }

  for (const lang of languages) {
    byLang[lang.code] = [];
    try {
      const res = await fetch(
        `${BACKEND_URL}/api/v1/config/product-card?lang=${lang.code}`,
      );
      if (!res.ok) continue;
      const raw = await res.json();
      if (Array.isArray(raw)) {
        byLang[lang.code] = raw
          .filter((b) => b.visible !== false)
          .sort((a, b) => (a.order ?? 0) - (b.order ?? 0));
      }
    } catch {
      console.warn(`[folio] Could not fetch the product card for lang ${lang.code}`);
    }
  }
  return { byLang };
}
