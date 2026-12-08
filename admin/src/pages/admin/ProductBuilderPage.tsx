import { useState, useEffect, useMemo } from "react";
import { useQuery, useMutation, useQueryClient } from "@tanstack/react-query";
import { adminApi } from "../../api/client";
import { canvasThemeVars } from "../../utils/theme";
import { formatPrice } from "../../utils/price";
import type {
  HomeBlock,
  Language,
  PaginatedProducts,
  Product,
  ProductCategory,
} from "../../api/types";
import type { ProductCtx } from "../../components/admin/wysiwyg/iframeRenderer";
import { WysiwygShell } from "../../components/admin/wysiwyg/WysiwygShell";
import { normalizeCustomCode } from "../../utils/customCode";

/**
 * Builds the canvas context for a product in one language, with the same
 * rules as the site: translation falls back to the default language, prices
 * come from enabled variants (site/lib/price.js productPrice), the SKU is the
 * first variant's and only shown without options, the category is the first
 * by category order.
 */
function buildProductCtx(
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

export default function ProductBuilderPage() {
  const [blocks, setBlocks] = useState<HomeBlock[]>([]);
  const [saved, setSaved] = useState(false);
  const [serverError, setServerError] = useState<string | null>(null);
  const [activeLang, setActiveLang] = useState("en");
  const [themeVars, setThemeVars] = useState<Record<string, string>>({});
  const [selectedProductId, setSelectedProductId] = useState<number | null>(
    null,
  );
  const qc = useQueryClient();

  const { data: settings, isLoading: settingsLoading } = useQuery({
    queryKey: ["admin", "settings"],
    queryFn: adminApi.getSettings,
  });

  const { data: languages = [] } = useQuery<Language[]>({
    queryKey: ["languages"],
    queryFn: adminApi.getLanguages,
  });

  const { data: productsData } = useQuery<PaginatedProducts>({
    queryKey: ["admin", "products", "all"],
    queryFn: () => adminApi.listProducts(1, 100),
    staleTime: 60_000,
  });

  const { data: selectedProduct } = useQuery<Product>({
    queryKey: ["admin", "product", selectedProductId],
    queryFn: () => adminApi.getProduct(selectedProductId!),
    enabled: selectedProductId !== null,
    staleTime: 30_000,
  });

  const { data: categories = [] } = useQuery<ProductCategory[]>({
    queryKey: ["admin", "product-categories"],
    queryFn: adminApi.listProductCategories,
    staleTime: 60_000,
  });

  // Seed blocks from settings
  useEffect(() => {
    if (settings?.product_sections) setBlocks(settings.product_sections);
  }, [settings]);

  const defaultLang =
    languages.find((l) => l.default)?.code ?? languages[0]?.code ?? "en";

  // Set default language
  useEffect(() => {
    if (languages.length > 0) setActiveLang(defaultLang);
  }, [languages, defaultLang]);

  // Auto-select first product
  useEffect(() => {
    if (productsData?.items?.length && selectedProductId === null) {
      setSelectedProductId(productsData.items[0].id);
    }
  }, [productsData, selectedProductId]);

  // Build theme CSS vars for the iframe canvas
  useEffect(() => {
    const theme = settings?.theme;
    if (!theme?.colors) return;
    setThemeVars(canvasThemeVars(theme));
  }, [settings]);

  const currency = settings?.shop?.currency || "MKD";
  const fromLabel =
    settings?.ui_strings?.[activeLang]?.product_price_from ||
    settings?.ui_strings?.en?.product_price_from ||
    "From";

  // Memoized: a new object on every render would re-render the canvas.
  const productCtx = useMemo(
    () =>
      selectedProduct
        ? buildProductCtx(
            selectedProduct,
            activeLang,
            defaultLang,
            currency,
            fromLabel,
            categories,
          )
        : null,
    [selectedProduct, activeLang, defaultLang, currency, fromLabel, categories],
  );

  const saveMutation = useMutation({
    mutationFn: (product_sections: HomeBlock[]) =>
      adminApi.saveSettings({
        product_sections,
        settings_updated_at: settings?.settings_updated_at,
      } as any),
    onSuccess: () => {
      setSaved(true);
      setServerError(null);
      setTimeout(() => setSaved(false), 3000);
      qc.invalidateQueries({ queryKey: ["admin", "settings"] });
      adminApi.triggerRebuild().catch(() => {});
    },
    onError: (e: Error) => setServerError(e.message),
  });

  const products = productsData?.items ?? [];

  function handleCopyBlocksFrom(fromLang: string) {
    setBlocks((prev) =>
      prev.map((block) => ({
        ...block,
        translations: {
          ...block.translations,
          [activeLang]: JSON.parse(
            JSON.stringify(
              block.translations?.[fromLang] ??
                block.translations?.[activeLang] ??
                {},
            ),
          ),
        },
      })),
    );
  }

  if (settingsLoading)
    return <div className="p-6 text-(--color-muted)">Loading…</div>;

  return (
    <WysiwygShell
      mode="product"
      title="Product Layout Builder"
      subtitle={
        products.length > 0 ? (
          <select
            aria-label="Sample product"
            value={selectedProductId ?? ""}
            onChange={(e) => setSelectedProductId(Number(e.target.value))}
            className="text-xs border border-(--color-border) rounded px-2 py-0.5 bg-(--color-bg) text-(--color-text) max-w-[220px]"
          >
            {products.map((p) => {
              const t = p.translations[0];
              return (
                <option key={p.id} value={p.id}>
                  {t?.title ?? `Product #${p.id}`}{" "}
                  {p.translations.length > 1
                    ? `(${p.translations.map((tr) => tr.lang_code).join(", ")})`
                    : `(${t?.lang_code ?? ""})`}
                </option>
              );
            })}
          </select>
        ) : (
          <span className="text-xs text-(--color-muted)">
            No products yet: the canvas shows sample data.
          </span>
        )
      }
      themeVars={themeVars}
      customCode={normalizeCustomCode(settings?.custom_code)}
      languages={languages}
      activeLang={activeLang}
      onActiveLangChange={setActiveLang}
      onCopyBlocksFrom={languages.length > 1 ? handleCopyBlocksFrom : undefined}
      blocks={blocks}
      onBlocksChange={(updated) => setBlocks(updated as HomeBlock[])}
      onSave={() => saveMutation.mutate(blocks)}
      saving={saveMutation.isPending}
      saved={saved}
      serverError={serverError}
      productCtx={productCtx}
      catalogEnabled={!!settings?.shop?.catalog_enabled}
      shopCurrency={currency}
    />
  );
}
