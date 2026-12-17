import { CustomClassSection, ElementIdSection } from "./InspectorShared";
import { useQuery } from "@tanstack/react-query";
import { adminApi } from "../../../api/client";
import type {
  BlockType,
  Language,
  PaginatedProducts,
  ProductCategory,
} from "../../../api/types";
import { ContainerBlockEditor, BLOCK_LABELS } from "../blockShared";

const sel =
  "w-full px-2 py-1.5 border border-(--color-border) rounded text-sm bg-(--color-bg)";

interface ProductGridInspectorProps {
  config: Record<string, unknown>;
  onConfigChange: (key: string, value: unknown) => void;
  themeColors?: Record<string, string>;
}

/** Inspector for product-grid: source, count, columns, gap, padding, view-all. */
export function ProductGridInspector({
  config: c,
  onConfigChange,
}: ProductGridInspectorProps) {
  const source = (c.source as string) || "latest";

  const defaultLang = useDefaultLang();
  const { data: categories = [] } = useQuery<ProductCategory[]>({
    queryKey: ["admin", "product-categories"],
    queryFn: adminApi.listProductCategories,
    enabled: source === "category",
    staleTime: 60_000,
  });

  const num = (key: string, raw: string) => {
    const n = parseInt(raw, 10);
    onConfigChange(key, Number.isFinite(n) ? n : 0);
  };

  return (
    <div>
      <div className="px-4 py-3 border-b border-(--color-border) bg-(--color-bg-surface)">
        <span className="text-xs font-semibold uppercase tracking-wider text-(--color-muted)">
          Product Grid Settings
        </span>
        <p className="text-[11px] text-(--color-muted) mt-1">
          The <strong>Product Card</strong> child defines the card layout. The
          canvas shows sample products.
        </p>
      </div>
      <div className="p-3 space-y-3">
        <div>
          <label className="block text-xs font-medium mb-1">
            Product Source
          </label>
          <select
            value={source}
            onChange={(e) => onConfigChange("source", e.target.value)}
            className={sel}
          >
            <option value="latest">Latest products</option>
            <option value="featured">Featured products</option>
            <option value="category">By category</option>
          </select>
        </div>
        {source === "category" && (
          <div>
            <label className="block text-xs font-medium mb-1">Category</label>
            <select
              value={c.category_id != null ? String(c.category_id) : ""}
              onChange={(e) => {
                onConfigChange(
                  "category_id",
                  e.target.value ? Number(e.target.value) : null,
                );
                // Drop the legacy slug binding once an id is chosen
                if (c.category_slug) onConfigChange("category_slug", "");
              }}
              className={sel}
            >
              <option value="">
                {!c.category_id && c.category_slug
                  ? `Slug: ${c.category_slug as string}`
                  : "— Choose a category —"}
              </option>
              {categories.map((cat) => (
                <option key={cat.id} value={cat.id}>
                  {defaultName(cat.translations, defaultLang)?.name ??
                    `Category #${cat.id}`}
                </option>
              ))}
            </select>
          </div>
        )}
        <div>
          <label className="block text-xs font-medium mb-1">Max products</label>
          <input
            type="number"
            min={1}
            max={24}
            value={(c.max_count as number) ?? 6}
            onChange={(e) => num("max_count", e.target.value)}
            className={sel}
          />
        </div>
        <label className="flex items-center gap-2 cursor-pointer text-sm">
          <input
            type="checkbox"
            checked={!!(c.show_view_all ?? true)}
            onChange={(e) => onConfigChange("show_view_all", e.target.checked)}
            className="w-4 h-4 accent-(--color-accent)"
          />
          Show &ldquo;View all →&rdquo; link
        </label>
        <div>
          <label className="block text-xs font-medium mb-1">Grid columns</label>
          <div className="flex gap-1">
            {[1, 2, 3, 4].map((n) => (
              <button
                key={n}
                type="button"
                onClick={() => onConfigChange("grid_cols", n)}
                className={`flex-1 py-1 text-xs rounded border transition-colors ${
                  ((c.grid_cols as number) ?? 3) === n
                    ? "bg-(--color-accent) text-white border-(--color-accent)"
                    : "border-(--color-border) text-(--color-muted) hover:text-(--color-text)"
                }`}
              >
                {n}
              </button>
            ))}
          </div>
        </div>
        <div>
          <label className="block text-xs font-medium mb-1">
            Card gap (Tailwind units, 1 = 4px)
          </label>
          <input
            type="number"
            min={0}
            max={16}
            value={(c.gap as number) ?? 6}
            onChange={(e) => num("gap", e.target.value)}
            className={sel}
          />
        </div>
        <div className="grid grid-cols-2 gap-2">
          <div>
            <label className="block text-xs font-medium mb-1">
              Padding Top
            </label>
            <input
              type="number"
              min={0}
              max={32}
              value={(c.padding_top as number) ?? 10}
              onChange={(e) => num("padding_top", e.target.value)}
              className={sel}
            />
          </div>
          <div>
            <label className="block text-xs font-medium mb-1">
              Padding Bottom
            </label>
            <input
              type="number"
              min={0}
              max={32}
              value={(c.padding_bottom as number) ?? 10}
              onChange={(e) => num("padding_bottom", e.target.value)}
              className={sel}
            />
          </div>
        </div>
        <div className="pt-2 border-t border-(--color-border) divide-y divide-(--color-border)">
          <ElementIdSection config={c} onChange={onConfigChange} />
          <CustomClassSection config={c} onChange={onConfigChange} />
        </div>
      </div>
    </div>
  );
}

/** Code of the site's default language. */
function useDefaultLang(): string {
  const { data: languages = [] } = useQuery<Language[]>({
    queryKey: ["languages"],
    queryFn: adminApi.getLanguages,
  });
  return languages.find((l) => l.default)?.code ?? languages[0]?.code ?? "en";
}

/** The default-language translation, else the first. */
function defaultName<T extends { lang_code: string }>(
  translations: T[],
  lang: string,
): T | undefined {
  return translations.find((t) => t.lang_code === lang) ?? translations[0];
}

// ── Product card ──────────────────────────────────────────────────────────────

// Product field types that can live inside a product-card
const CARD_FIELD_TYPES: { type: BlockType; label: string }[] = [
  { type: "product-image", label: "Image" },
  { type: "product-title", label: "Title" },
  { type: "product-price", label: "Price" },
  { type: "product-excerpt", label: "Excerpt" },
  { type: "product-category", label: "Category" },
  { type: "product-sku", label: "SKU" },
  { type: "product-duration", label: "Duration" },
];

interface ProductCardInspectorProps {
  config: Record<string, unknown>;
  children?: Array<{ type: string }>;
  onConfigChange: (key: string, value: unknown) => void;
  themeColors?: Record<string, string>;
  onAddField?: (type: BlockType) => void;
}

/** Inspector for product-card: standalone binding, field shortcuts, layout. */
export function ProductCardInspector({
  config: c,
  children,
  onConfigChange,
  themeColors,
  onAddField,
}: ProductCardInspectorProps) {
  const { data: productsData } = useQuery<PaginatedProducts>({
    queryKey: ["admin", "products", "all"],
    queryFn: () => adminApi.listProducts(1, 100),
    staleTime: 60_000,
  });

  const defaultLang = useDefaultLang();
  const products = productsData?.items ?? [];

  const existingFieldTypes = new Set((children ?? []).map((ch) => ch.type));

  return (
    <div>
      <div className="px-4 py-3 border-b border-(--color-border) bg-(--color-bg-surface)">
        <span className="text-xs font-semibold uppercase tracking-wider text-(--color-muted)">
          {BLOCK_LABELS["product-card"]}
        </span>
        <p className="text-[11px] text-(--color-muted) mt-1">
          Inside a <strong>Product Grid</strong> the data comes from the grid;
          on the product page from that product. Elsewhere, choose a product
          below.
        </p>
      </div>

      <div className="p-3 border-b border-(--color-border)">
        <label className="block text-xs font-medium mb-1">
          Standalone product
        </label>
        <select
          value={c.productId != null ? String(c.productId) : ""}
          onChange={(e) => {
            onConfigChange(
              "productId",
              e.target.value ? Number(e.target.value) : null,
            );
            // Drop the legacy slug binding once an id is chosen
            if (c.productSlug) onConfigChange("productSlug", null);
          }}
          className={sel}
        >
          <option value="">
            {!c.productId && c.productSlug
              ? `Slug: ${c.productSlug as string}`
              : "— None (use grid data) —"}
          </option>
          {products.map((p) => (
            <option key={p.id} value={p.id}>
              {defaultName(p.translations, defaultLang)?.title ??
                `Product #${p.id}`}
            </option>
          ))}
        </select>
      </div>

      <div className="p-3 border-b border-(--color-border)">
        <p className="text-xs font-medium mb-2">Product fields</p>
        <div className="grid grid-cols-2 gap-1.5">
          {CARD_FIELD_TYPES.map(({ type, label }) => {
            const exists = existingFieldTypes.has(type);
            return (
              <button
                key={type}
                type="button"
                disabled={!onAddField}
                onClick={() => onAddField?.(type)}
                className={`flex items-center gap-1.5 px-2 py-1.5 text-xs rounded border transition-colors text-left ${
                  exists
                    ? "border-(--color-border) text-(--color-muted) opacity-60 cursor-default"
                    : "border-dashed border-(--color-border) text-(--color-muted) hover:text-(--color-accent) hover:border-(--color-accent) cursor-pointer"
                }`}
                title={exists ? "Already added" : `Add ${label}`}
              >
                <svg
                  viewBox="0 0 10 10"
                  width={8}
                  height={8}
                  fill="none"
                  stroke="currentColor"
                  strokeWidth="1.5"
                >
                  {exists ? <path d="M2 5h6" /> : <path d="M5 1v8M1 5h8" />}
                </svg>
                {label}
              </button>
            );
          })}
        </div>
      </div>

      <div className="px-4 py-2 border-b border-(--color-border) bg-(--color-bg-surface)">
        <span className="text-xs font-semibold uppercase tracking-wider text-(--color-muted)">
          Layout
        </span>
      </div>
      <div className="p-3">
        <ContainerBlockEditor
          config={c}
          setConfig={onConfigChange}
          themeColors={themeColors}
        />
      </div>
    </div>
  );
}
