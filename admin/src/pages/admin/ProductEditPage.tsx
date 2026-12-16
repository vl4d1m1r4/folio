import { useEffect, useRef, useState } from "react";
import { useParams, useNavigate, useLocation } from "react-router-dom";
import { useQuery, useMutation, useQueryClient } from "@tanstack/react-query";
import { adminApi } from "../../api/client";
import type {
  Language,
  Product,
  ProductBooking,
  ProductOption,
  ProductTranslation,
  ProductVariant,
  StockRow,
} from "../../api/types";
import { RichTextEditor } from "../../components/admin/RichTextEditor";
import { MediaPickerModal } from "../../components/admin/MediaPickerModal";
import { CategoryMultiSelect } from "../../components/admin/CategoryMultiSelect";
import {
  ProductVariantsEditor,
  syncVariants,
  type StockEdit,
} from "../../components/admin/ProductVariantsEditor";
import { ProductBookingSection } from "../../components/admin/booking/ProductBookingSection";
import { defaultBooking } from "../../components/admin/booking/bookingProduct";
import {
  WarningNotice,
  useShopConfig,
} from "../../components/admin/shopShared";

function emptyTranslation(langCode: string): ProductTranslation {
  return {
    lang_code: langCode,
    slug: "",
    title: "",
    excerpt: "",
    description: "",
    meta_title: "",
    meta_description: "",
  };
}

function slugify(s: string) {
  return s
    .toLowerCase()
    .replace(/[^a-z0-9]+/g, "-")
    .replace(/(^-|-$)/g, "");
}

const inputCls =
  "border border-(--color-border) rounded px-3 py-2 w-full bg-(--color-bg) text-(--color-text) focus:outline-none focus:ring-2 focus:ring-(--color-accent)";

export default function ProductEditPage() {
  const { id } = useParams<{ id: string }>();
  const isNew = id === "new";
  const navigate = useNavigate();
  const location = useLocation();
  const qc = useQueryClient();
  // Carried over from a create whose shop sync failed (see onCreated).
  const initialWarning =
    (location.state as { shopWarning?: string } | null)?.shopWarning ?? null;

  const { data: languages = [], isLoading: langsLoading } = useQuery({
    queryKey: ["languages"],
    queryFn: adminApi.getLanguages,
  });
  const { data: categories = [] } = useQuery({
    queryKey: ["admin", "product-categories"],
    queryFn: adminApi.listProductCategories,
  });
  const { data: settings, isLoading: settingsLoading } = useQuery({
    queryKey: ["admin", "settings"],
    queryFn: adminApi.getSettings,
  });
  const { data: existing, isLoading: productLoading } = useQuery({
    queryKey: ["admin", "product", id],
    queryFn: () => adminApi.getProduct(Number(id)),
    enabled: !isNew,
    // always refetch so the concurrency stamp is current
    staleTime: 0,
    gcTime: 0,
    // a background refetch must never refresh the concurrency stamp
    refetchOnWindowFocus: false,
    refetchOnReconnect: false,
  });

  if (langsLoading || settingsLoading || (!isNew && productLoading)) {
    return <div className="p-6 text-(--color-muted)">Loading…</div>;
  }

  return (
    <ProductForm
      key={existing?.id ?? "new"}
      languages={languages}
      categories={categories}
      defaultVatBp={settings?.shop?.default_vat_rate_bp ?? 1800}
      existing={existing ?? null}
      isNew={isNew}
      initialWarning={initialWarning}
      onWarningShown={() =>
        navigate(location.pathname, { replace: true, state: null })
      }
      onSaved={(warning) => {
        qc.invalidateQueries({ queryKey: ["admin", "products"] });
        qc.invalidateQueries({ queryKey: ["admin", "product", id] });
        navigate("/admin/products", { state: { rebuildWarning: warning } });
      }}
      onCreated={(newId, warning) => {
        // Saved with a warning: continue on the new product's edit page so a
        // second Save updates it instead of creating a duplicate.
        qc.invalidateQueries({ queryKey: ["admin", "products"] });
        navigate(`/admin/products/${newId}`, {
          replace: true,
          state: { shopWarning: warning },
        });
      }}
      onCancel={() => navigate("/admin/products")}
    />
  );
}

function ProductForm({
  languages,
  categories,
  defaultVatBp,
  existing,
  isNew,
  initialWarning,
  onWarningShown,
  onSaved,
  onCreated,
  onCancel,
}: {
  languages: Language[];
  categories: {
    id: number;
    translations: { lang_code: string; name: string }[];
  }[];
  defaultVatBp: number;
  existing: Product | null;
  isNew: boolean;
  initialWarning: string | null;
  onWarningShown: () => void;
  onSaved: (rebuildWarning?: string) => void;
  onCreated: (id: number, warning: string) => void;
  onCancel: () => void;
}) {
  const qc = useQueryClient();
  const defaultLang =
    languages.find((l) => l.default)?.code ?? languages[0]?.code ?? "en";

  const [activeLang, setActiveLang] = useState(defaultLang);
  const [isFeatured, setIsFeatured] = useState(existing?.is_featured ?? false);
  const [publishedAt, setPublishedAt] = useState<string | null>(
    existing?.published_at ?? null,
  );
  const [images, setImages] = useState<string[]>(existing?.images ?? []);
  const [categoryIds, setCategoryIds] = useState<number[]>(
    existing?.category_ids ?? [],
  );
  const [translations, setTranslations] = useState<
    Record<string, ProductTranslation>
  >(() =>
    Object.fromEntries(
      languages.map((l) => [
        l.code,
        existing?.translations.find((t) => t.lang_code === l.code) ??
          emptyTranslation(l.code),
      ]),
    ),
  );
  const [options, setOptions] = useState<ProductOption[]>(
    existing?.options ?? [],
  );
  const [variants, setVariants] = useState<ProductVariant[]>(() =>
    existing?.variants?.length
      ? existing.variants
      : // A new product's single variant starts enabled; only rows that
        // option changes add start disabled.
        syncVariants([], [], defaultVatBp).map((v) => ({ ...v, enabled: true })),
  );
  const [booking, setBooking] = useState<ProductBooking | null>(
    existing?.booking ?? null,
  );
  // Stamp captured together with the form state it belongs to; replaced by
  // the saved product's when a save with a warning keeps the editor open.
  const [knownUpdatedAt, setKnownUpdatedAt] = useState(existing?.updated_at);
  const invalidPrices = useRef(new Map<string, string>());
  const [error, setError] = useState<string | null>(null);
  // "Saved, but …": the product was stored; something after it failed.
  const [warning, setWarning] = useState<string | null>(initialWarning);
  const [showPicker, setShowPicker] = useState(false);
  useEffect(() => {
    if (initialWarning) onWarningShown();
    // once, on mount
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  // ── Stock (while selling only, saved variants only) ──
  const { data: shopConfig } = useShopConfig();
  const commerce = !!shopConfig?.selling;
  const productId = existing?.id ?? 0;
  const stockKey = ["admin", "shop", "stock", productId];
  const stockQuery = useQuery({
    queryKey: stockKey,
    queryFn: () => adminApi.shop.getStock(productId),
    enabled: commerce && productId > 0,
    retry: false,
    refetchOnWindowFocus: false,
  });
  const stockRows: Record<number, StockRow> = Object.fromEntries(
    (stockQuery.data ?? []).map((r) => [r.variant_id, r]),
  );
  const [stockEdits, setStockEdits] = useState<Record<number, StockEdit>>({});
  const [stockErrors, setStockErrors] = useState<Record<number, string>>({});

  /** PUTs the changed stock rows of variants the saved product still has.
   *  Returns whether any failed; failures stay as edits with their error. */
  async function saveStock(saved: Product): Promise<boolean> {
    const ids = new Set(saved.variants.map((v) => v.id));
    const changed = Object.entries(stockEdits)
      .map(([k, e]) => [Number(k), e] as const)
      .filter(([vid, e]) => {
        if (!ids.has(vid)) return false;
        const row = stockRows[vid];
        return (
          !row || row.track_stock !== e.track_stock || row.on_hand !== e.on_hand
        );
      });
    const results = await Promise.all(
      changed.map(async ([vid, e]) => {
        try {
          return [vid, await adminApi.shop.putStock(vid, e), null] as const;
        } catch (err) {
          return [vid, null, (err as Error).message] as const;
        }
      }),
    );
    const errors: Record<number, string> = {};
    const savedRows: StockRow[] = [];
    for (const [vid, row, msg] of results) {
      if (row) savedRows.push(row);
      else errors[vid] = msg ?? "Failed to save stock";
    }
    if (savedRows.length) {
      qc.setQueryData<StockRow[]>(stockKey, (old = []) => [
        ...old.filter((r) => !savedRows.some((s) => s.variant_id === r.variant_id)),
        ...savedRows,
      ]);
    }
    setStockEdits((prev) => {
      const next = { ...prev };
      for (const r of savedRows) delete next[r.variant_id];
      return next;
    });
    setStockErrors(errors);
    return Object.keys(errors).length > 0;
  }

  const preBooking = useRef<{
    options: ProductOption[];
    variants: ProductVariant[];
    stockEdits: Record<number, StockEdit>;
  } | null>(null);
  const mutation = useMutation({
    mutationFn: async (payload: Partial<Product>) => {
      const saved = isNew
        ? await adminApi.createProduct(
            payload as Parameters<typeof adminApi.createProduct>[0],
          )
        : await adminApi.updateProduct(existing!.id, payload);
      // The product is saved (also on a 502 with shop_warning): stock next.
      const stockFailed = commerce && !isNew ? await saveStock(saved) : false;
      return { saved, stockFailed };
    },
    onSuccess: ({ saved, stockFailed }) => {
      if (!saved.shop_warning && !stockFailed) {
        onSaved(saved.rebuild_warning);
        return;
      }
      const msg =
        [
          saved.shop_warning,
          stockFailed && "The product was saved, but some stock changes were not.",
          saved.rebuild_warning &&
            `Site regeneration failed: ${saved.rebuild_warning}`,
        ]
          .filter(Boolean)
          .join(" ") || null;
      if (isNew) {
        onCreated(saved.id, msg ?? "");
        return;
      }
      // Stay in the editor on the saved product: its stamp and variant ids.
      setWarning(msg);
      setKnownUpdatedAt(saved.updated_at);
      setOptions(saved.options);
      setVariants(saved.variants);
      setBooking(saved.booking ?? null);
      preBooking.current = null;
      qc.invalidateQueries({ queryKey: ["admin", "products"] });
    },
    onError: (err: Error) => setError(err.message),
  });

  function update(key: keyof ProductTranslation, value: string) {
    setTranslations((prev) => ({
      ...prev,
      [activeLang]: { ...prev[activeLang], [key]: value },
    }));
  }

  function handleTitleChange(value: string) {
    setTranslations((prev) => {
      const cur = prev[activeLang];
      return {
        ...prev,
        [activeLang]: {
          ...cur,
          title: value,
          // auto-slug only while the slug is still derived from the title
          ...(cur.slug === slugify(cur.title) ? { slug: slugify(value) } : {}),
        },
      };
    });
  }

  function moveImage(i: number, dir: -1 | 1) {
    const j = i + dir;
    if (j < 0 || j >= images.length) return;
    const next = [...images];
    [next[i], next[j]] = [next[j], next[i]];
    setImages(next);
  }

  function validate(): string | null {
    const def = translations[defaultLang];
    if (!def?.title.trim() || !def.slug.trim())
      return `Title and slug are required (${defaultLang.toUpperCase()})`;
    for (const l of languages) {
      const t = translations[l.code];
      if (t.title.trim() && !t.slug.trim())
        return `Slug is required (${l.code.toUpperCase()})`;
    }
    const badPrice = invalidPrices.current.values().next().value;
    if (badPrice) return badPrice;
    const skus = new Set<string>();
    for (const v of variants) {
      const sku = v.sku.trim();
      if (!sku) return "Every variant needs a SKU";
      if (skus.has(sku)) return `Duplicate SKU "${sku}"`;
      skus.add(sku);
    }
    return null;
  }

  function handleSave() {
    setError(null);
    setWarning(null);
    const problem = validate();
    if (problem) {
      setError(problem);
      return;
    }
    const payload: Partial<Product> = {
      is_featured: isFeatured,
      published_at: publishedAt,
      ...(knownUpdatedAt ? { updated_at: knownUpdatedAt } : {}),
      // languages the editor left empty are omitted
      translations: Object.values(translations).filter((t) => t.title.trim()),
      images,
      category_ids: categoryIds,
      options,
      variants: variants.map((v, i) => ({ ...v, sort: i, sku: v.sku.trim() })),
      booking,
    };
    mutation.mutate(payload);
  }

  const t = translations[activeLang] ?? emptyTranslation(activeLang);

  // An appointment service has exactly one variant and no options. The
  // previous structure is kept so switching Appointment off before saving
  // brings it back.
  function toggleBooking(on: boolean) {
    if (!on) {
      setBooking(null);
      if (preBooking.current) {
        setOptions(preBooking.current.options);
        setVariants(preBooking.current.variants);
        setStockEdits(preBooking.current.stockEdits);
        preBooking.current = null;
      }
      return;
    }
    const dropping = options.length > 0 || variants.length > 1;
    if (
      dropping &&
      !confirm(
        "Turning on Appointment removes this product's options and other variants.",
      )
    )
      return;
    if (dropping) preBooking.current = { options, variants, stockEdits };
    const first = [...variants].sort((a, b) => a.sort - b.sort || a.id - b.id)[0];
    const single: ProductVariant = first
      ? { ...first, value_keys: [], sort: 0, enabled: true }
      : { ...syncVariants([], [], defaultVatBp)[0], enabled: true };
    setBooking(defaultBooking());
    setOptions([]);
    setVariants([single]);
    setStockEdits((prev) => (single.id in prev ? { [single.id]: prev[single.id] } : {}));
  }

  return (
    <div className="flex flex-col min-h-screen bg-(--color-bg)">
      <header className="sticky top-0 z-10 bg-(--color-bg-surface) border-b border-(--color-border) px-8 py-4 flex items-center justify-between">
        <div>
          <h1 className="text-xl font-semibold text-(--color-text)">
            {isNew
              ? "New Product"
              : `Edit: ${translations[defaultLang]?.title || "Untitled"}`}
          </h1>
          <div className="flex gap-4 mt-1">
            {languages.map((l) => (
              <button
                key={l.code}
                onClick={() => setActiveLang(l.code)}
                className={`text-sm pb-0.5 border-b-2 transition-colors ${
                  activeLang === l.code
                    ? "border-(--color-accent) text-accent font-medium"
                    : "border-transparent text-(--color-muted)"
                }`}
              >
                {l.label}
              </button>
            ))}
          </div>
        </div>
        <div className="flex gap-3 items-center">
          {error && (
            <span role="alert" className="text-red-600 text-sm max-w-md">
              {error}
            </span>
          )}
          <button
            onClick={() =>
              setPublishedAt(publishedAt ? null : new Date().toISOString())
            }
            className="px-4 py-2 border border-(--color-border) rounded text-sm text-(--color-muted) hover:bg-(--color-bg)"
          >
            {publishedAt ? "Unpublish" : "Publish"}
          </button>
          <button
            onClick={onCancel}
            className="px-4 py-2 border border-(--color-border) rounded text-(--color-muted) text-sm hover:bg-(--color-bg)"
          >
            Cancel
          </button>
          <button
            onClick={handleSave}
            disabled={mutation.isPending}
            className="px-4 py-2 rounded text-sm btn-accent disabled:opacity-50"
          >
            {mutation.isPending ? "Saving…" : "Save"}
          </button>
        </div>
      </header>

      {warning && (
        <div className="px-8 pt-4">
          <WarningNotice message={warning} onDismiss={() => setWarning(null)} />
        </div>
      )}

      <div className="flex flex-1 min-h-0 divide-x divide-(--color-border)">
        <div className="flex-1 overflow-y-auto p-8 space-y-6">
          <div>
            <label className="block text-sm font-medium text-(--color-muted) mb-1">
              Title *
            </label>
            <input
              type="text"
              value={t.title}
              onChange={(e) => handleTitleChange(e.target.value)}
              className={inputCls}
              placeholder="Product title"
            />
          </div>
          <div>
            <label className="block text-sm font-medium text-(--color-muted) mb-1">
              Slug *
            </label>
            <input
              type="text"
              value={t.slug}
              onChange={(e) =>
                update(
                  "slug",
                  e.target.value.toLowerCase().replace(/[^a-z0-9-]/g, "-"),
                )
              }
              className={`${inputCls} font-mono text-sm`}
              placeholder="product-slug"
            />
          </div>
          <div>
            <label className="block text-sm font-medium text-(--color-muted) mb-1">
              Excerpt
            </label>
            <textarea
              value={t.excerpt}
              onChange={(e) => update("excerpt", e.target.value)}
              rows={2}
              className={inputCls}
              placeholder="Short summary shown in listings"
            />
          </div>
          <div>
            <label className="block text-sm font-medium text-(--color-muted) mb-1">
              Description
            </label>
            <RichTextEditor
              value={t.description}
              onChange={(html) => update("description", html)}
            />
          </div>

          {commerce && (
            <div className="pt-4 border-t border-(--color-border) space-y-4">
              <label className="flex items-center gap-3 cursor-pointer">
                <input
                  type="checkbox"
                  aria-label="Appointment"
                  checked={booking !== null}
                  onChange={(e) => toggleBooking(e.target.checked)}
                  className="h-4 w-4 rounded border-(--color-border) accent-(--color-accent)"
                />
                <span className="text-sm font-medium">
                  Appointment (customers book a time slot)
                </span>
              </label>
              {booking && variants[0] && (
                <ProductBookingSection
                  booking={booking}
                  onChange={setBooking}
                  variant={variants[0]}
                  onVariantChange={(v) => setVariants([v])}
                  currency={shopConfig?.currency ?? ""}
                  invalidRef={invalidPrices}
                />
              )}
            </div>
          )}

          {!booking && (
          <div className="pt-4 border-t border-(--color-border)">
            <ProductVariantsEditor
              languages={languages}
              activeLang={activeLang}
              defaultVatBp={defaultVatBp}
              options={options}
              variants={variants}
              invalidRef={invalidPrices}
              stock={
                commerce
                  ? {
                      rows: stockRows,
                      edits: stockEdits,
                      errors: stockErrors,
                      loadError: stockQuery.error?.message ?? null,
                      loading: productId > 0 && stockQuery.isLoading,
                      onChange: (vid, e) =>
                        setStockEdits((prev) => ({ ...prev, [vid]: e })),
                    }
                  : undefined
              }
              onChange={(o, v) => {
                setOptions(o);
                setVariants(v);
              }}
            />
          </div>
          )}
        </div>

        <div className="w-80 shrink-0 overflow-y-auto p-6 space-y-6 bg-(--color-bg-surface)">
          <div>
            <p className="text-sm font-semibold text-(--color-text) mb-2">
              Status
            </p>
            <p className="text-sm">
              {publishedAt ? "Published" : "Draft"}
              {publishedAt && (
                <span className="text-xs text-(--color-muted)">
                  {" "}
                  since {new Date(publishedAt).toLocaleString()}
                </span>
              )}
            </p>
            <label className="flex items-center gap-3 cursor-pointer mt-3">
              <input
                type="checkbox"
                checked={isFeatured}
                onChange={(e) => setIsFeatured(e.target.checked)}
                className="h-4 w-4 rounded border-(--color-border) accent-(--color-accent)"
              />
              <span className="text-sm">Featured product</span>
            </label>
          </div>

          <div>
            <p className="text-sm font-semibold text-(--color-text) mb-2">
              Images
            </p>
            <div className="space-y-2">
              {images.map((img, i) => (
                <div
                  key={`${img}-${i}`}
                  className="flex items-center gap-2"
                  data-testid="product-image"
                >
                  <img
                    src={`/uploads/${img}`}
                    alt=""
                    className="w-14 h-14 rounded object-cover"
                  />
                  <span className="flex-1 text-xs text-(--color-muted) truncate">
                    {i === 0 ? "Main image" : `Image ${i + 1}`}
                  </span>
                  <button
                    type="button"
                    disabled={i === 0}
                    onClick={() => moveImage(i, -1)}
                    aria-label="Move up"
                    className="px-1 disabled:opacity-30"
                  >
                    ↑
                  </button>
                  <button
                    type="button"
                    disabled={i === images.length - 1}
                    onClick={() => moveImage(i, 1)}
                    aria-label="Move down"
                    className="px-1 disabled:opacity-30"
                  >
                    ↓
                  </button>
                  <button
                    type="button"
                    onClick={() => setImages(images.filter((_, j) => j !== i))}
                    aria-label="Remove image"
                    className="text-red-600 px-1"
                  >
                    ×
                  </button>
                </div>
              ))}
              <button
                type="button"
                onClick={() => setShowPicker(true)}
                className="w-full rounded-lg py-3 text-sm"
                style={{
                  border: "2px dashed var(--color-border)",
                  color: "var(--color-muted)",
                }}
              >
                + Add image
              </button>
            </div>
          </div>

          <div>
            <p className="text-sm font-semibold text-(--color-text) mb-2">
              Categories
            </p>
            <CategoryMultiSelect
              categories={categories}
              value={categoryIds}
              onChange={setCategoryIds}
              lang={activeLang}
              defaultLang={defaultLang}
            />
          </div>

          <div className="space-y-3">
            <p className="text-sm font-semibold text-(--color-text)">
              SEO ({activeLang.toUpperCase()})
            </p>
            <div>
              <label className="block text-xs text-(--color-muted) mb-1">
                Meta title{" "}
                <span
                  className={t.meta_title.length > 60 ? "text-amber-500" : ""}
                >
                  {t.meta_title.length}/60
                </span>
              </label>
              <input
                type="text"
                value={t.meta_title}
                onChange={(e) => update("meta_title", e.target.value)}
                className={`${inputCls} text-sm`}
                placeholder="Leave blank to use product title"
              />
            </div>
            <div>
              <label className="block text-xs text-(--color-muted) mb-1">
                Meta description{" "}
                <span
                  className={
                    t.meta_description.length > 160 ? "text-amber-500" : ""
                  }
                >
                  {t.meta_description.length}/160
                </span>
              </label>
              <textarea
                value={t.meta_description}
                onChange={(e) => update("meta_description", e.target.value)}
                rows={3}
                className={`${inputCls} text-sm`}
                placeholder="Leave blank to use excerpt"
              />
            </div>
          </div>
        </div>
      </div>

      {showPicker && (
        <MediaPickerModal
          mode="image"
          onSelect={(file) => {
            setImages((prev) => [...prev, file.filename]);
            setShowPicker(false);
          }}
          onClose={() => setShowPicker(false)}
        />
      )}
    </div>
  );
}
