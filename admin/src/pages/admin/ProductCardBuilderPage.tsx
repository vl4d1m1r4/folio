import { useState, useEffect, useMemo } from "react";
import { useQuery, useMutation, useQueryClient } from "@tanstack/react-query";
import { adminApi } from "../../api/client";
import { canvasThemeVars } from "../../utils/theme";
import type {
  HomeBlock,
  Language,
  PaginatedProducts,
  Product,
  ProductCategory,
} from "../../api/types";
import { buildProductCtx } from "../../utils/productCtx";
import { WysiwygShell } from "../../components/admin/wysiwyg/WysiwygShell";
import { normalizeCustomCode } from "../../utils/customCode";
import { buildDefaultProductCard } from "../../components/admin/wysiwyg/blockUtils";

/**
 * Product Card builder: the card the product list, the category pages and
 * the search results draw every product with (the product_card setting,
 * served by /config/product-card). Unsaved, the site keeps its built-in
 * card; the builder starts from a design that looks like it.
 */

export default function ProductCardBuilderPage() {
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

  // Seed blocks from settings, or the default design.
  useEffect(() => {
    if (!settings) return;
    setBlocks(
      settings.product_card && settings.product_card.length
        ? settings.product_card
        : buildDefaultProductCard(),
    );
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
    mutationFn: (product_card: HomeBlock[]) =>
      adminApi.saveSettings({
        product_card,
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
      title="Product Card Builder"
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
      canvasWidth="360px"
      onLoadDefaultTemplate={() => setBlocks(buildDefaultProductCard())}
      catalogEnabled={!!settings?.shop?.catalog_enabled}
      shopCurrency={currency}
      // The booking form works on the product page only (booking.js).
      excludeTypes={["booking"]}
    />
  );
}
