/**
 * Fetches all published products for every configured language.
 *
 * Exports:
 *   products.byLang — { [langCode]: PublicProduct[] }
 *   products.pages  — Array<{ lang: Language, product: PublicProduct }>  (for product.njk pagination)
 * Empty when the catalog is disabled. The result is memoised so
 * product_categories.js reuses it instead of fetching the catalog again.
 */
import shopData from "./shop.js";

import { dropReserved, isReservedItemSlug } from "../../lib/reservedSlugs.js";

const BACKEND_URL = process.env.BACKEND_URL ?? "http://localhost:8080";
const LIMIT = 200;

let cached;

export default function () {
  cached ??= load();
  return cached;
}

async function load() {
  let languages = [{ code: "en", label: "English", dir: "ltr", default: true }];

  try {
    const langRes = await fetch(`${BACKEND_URL}/api/v1/config/languages`);
    if (langRes.ok) languages = await langRes.json();
  } catch {
    console.warn("[folio] Could not fetch language config for products data");
  }

  const byLang = {};
  const pages = [];
  const shop = await shopData();

  for (const lang of languages) {
    byLang[lang.code] = [];
  }
  if (!shop.catalog) return { byLang, pages };

  for (const lang of languages) {
    let items = [];
    try {
      let page = 1;
      while (true) {
        const res = await fetch(
          `${BACKEND_URL}/api/v1/products?lang=${lang.code}&limit=${LIMIT}&page=${page}`,
        );
        if (!res.ok) break;
        const data = await res.json();
        items = items.concat(data.items ?? []);
        if (items.length >= data.total || (data.items ?? []).length === 0)
          break;
        page++;
      }
    } catch {
      console.warn(`[folio] Could not fetch products for lang: ${lang.code}`);
    }

    // "index" would overwrite the listing page and fail the whole build.
    items = dropReserved(items, isReservedItemSlug, (x) =>
      console.warn(
        `[folio] Skipping product "${x.slug}" (${lang.code}): its slug is reserved for the listing page`,
      ),
    );
    byLang[lang.code] = items;
    for (const product of items) {
      pages.push({ lang, product });
    }
  }

  // Fallback: non-default languages get default-language content for
  // products that have no translation there.
  const defaultLang = languages.find((l) => l.default) ?? languages[0];
  const defaultProducts = byLang[defaultLang.code] ?? [];

  for (const lang of languages) {
    if (lang.code === defaultLang.code) continue;
    const existingIds = new Set((byLang[lang.code] ?? []).map((p) => p.id));
    const fallbacks = defaultProducts.filter((p) => !existingIds.has(p.id));
    if (fallbacks.length === 0) continue;
    console.log(
      `[folio] Falling back ${fallbacks.length} product(s) to "${defaultLang.code}" for lang "${lang.code}"`,
    );
    byLang[lang.code] = [...(byLang[lang.code] ?? []), ...fallbacks];
    for (const product of fallbacks) {
      pages.push({ lang, product });
    }
  }

  return { byLang, pages };
}
