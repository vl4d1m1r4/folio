import { formatPrice } from "./price";
import type { Product, ProductCategory } from "../api/types";
import type { ProductCtx } from "../components/admin/wysiwyg/iframeRenderer";

/**
 * Builds the canvas context for a product in one language, with the same
 * rules as the site: translation falls back to the default language, prices
 * come from enabled variants (site/lib/price.js productPrice), the SKU is the
 * first variant's and only shown without options, the category is the first
 * by category order.
 */
export function buildProductCtx(
  product: Product,
  lang: string,
  defaultLang: string,
  currency: string,
  fromLabel: string,
  categories: ProductCategory[],
): ProductCtx | null {
  const t =
    product.translations.find((tr) => tr.lang_code === lang) ??
    product.translations.find((tr) => tr.lang_code === defaultLang) ??
    product.translations[0];
  if (!t) return null;

  const variants = product.variants
    .filter((v) => v.enabled)
    .sort((a, b) => a.sort - b.sort || a.id - b.id);
  let min = 0;
  let max = 0;
  let regularMin = 0;
  let onSale = false;
  variants.forEach((v, i) => {
    const eff = v.sale_price_minor ?? v.price_minor;
    if (v.sale_price_minor !== null) onSale = true;
    if (i === 0 || eff < min) min = eff;
    if (i === 0 || eff > max) max = eff;
    if (i === 0 || v.price_minor < regularMin) regularMin = v.price_minor;
  });
  const fmt = (minor: number) => {
    // formatPrice falls back to MKD for an invalid currency; this catch is
    // for a language tag Intl rejects.
    try {
      return formatPrice(minor, currency, lang);
    } catch {
      return formatPrice(minor, "MKD", "en");
    }
  };
  const from = min !== max;

  const cat = categories
    .filter((c) => product.category_ids.includes(c.id))
    .sort((a, b) => a.sort - b.sort || a.id - b.id)
    .map(
      (c) =>
        c.translations.find((ct) => ct.lang_code === lang) ??
        c.translations.find((ct) => ct.lang_code === defaultLang),
    )
    .find(Boolean);

  return {
    slug: t.slug,
    title: t.title,
    excerpt: t.excerpt,
    description: t.description,
    sku: product.options.length === 0 ? (variants[0]?.sku ?? "") : "",
    category: cat?.name ?? "",
    images: product.images.map(
      (img) => `${window.location.origin}/uploads/${img}`,
    ),
    price: fmt(min),
    regular: !from && onSale ? fmt(regularMin) : null,
    from,
    fromLabel,
    bookable: !!product.booking,
    durationMin: product.booking?.duration_min,
    options: [...product.options]
      .sort((a, b) => a.sort - b.sort)
      .map((o) => ({
        name: o.names[lang] || o.names[defaultLang] || o.key,
        values: [...o.values]
          .sort((a, b) => a.sort - b.sort)
          .map((v) => v.labels[lang] || v.labels[defaultLang] || v.key),
      })),
  };
}
