/**
 * Product categories per language, plus one page entry per (lang, category).
 *
 * Exports:
 *   product_categories.byLang — { [langCode]: PublicProductCategory[] }
 *   product_categories.pages  — Array<{ lang, category, products: PublicProduct[] }>
 * Categories missing in a language fall back to the default language entry.
 * Empty when the catalog is disabled.
 */
import shopData from "./shop.js";
import productsData from "./products.js";

const BACKEND_URL = process.env.BACKEND_URL ?? "http://localhost:8080";

export default async function () {
  let languages = [{ code: "en", label: "English", dir: "ltr", default: true }];

  try {
    const langRes = await fetch(`${BACKEND_URL}/api/v1/config/languages`);
    if (langRes.ok) languages = await langRes.json();
  } catch {
    console.warn("[folio] Could not fetch language config for categories data");
  }

  const byLang = {};
  const pages = [];
  for (const lang of languages) byLang[lang.code] = [];

  const shop = await shopData();
  if (!shop.catalog) return { byLang, pages };
  const products = await productsData();

  const defaultLang = languages.find((l) => l.default) ?? languages[0];

  for (const lang of languages) {
    try {
      const res = await fetch(
        `${BACKEND_URL}/api/v1/product-categories?lang=${lang.code}`,
      );
      if (res.ok) {
        const data = await res.json();
        byLang[lang.code] = Array.isArray(data) ? data : [];
      }
    } catch {
      console.warn(`[folio] Could not fetch product categories for lang: ${lang.code}`);
    }
  }

  // Fallback to the default language entry for categories absent in a language.
  const defaultCats = byLang[defaultLang.code] ?? [];
  for (const lang of languages) {
    if (lang.code === defaultLang.code) continue;
    const have = new Set(byLang[lang.code].map((c) => c.id));
    byLang[lang.code] = [
      ...byLang[lang.code],
      ...defaultCats.filter((c) => !have.has(c.id)),
    ];
  }

  for (const lang of languages) {
    const langProducts = products.byLang[lang.code] ?? [];
    for (const category of byLang[lang.code]) {
      pages.push({
        lang,
        category,
        products: langProducts.filter((p) =>
          (p.categories ?? []).some((c) => c.id === category.id),
        ),
      });
    }
  }

  return { byLang, pages };
}
