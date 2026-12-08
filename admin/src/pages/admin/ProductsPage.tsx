import { useState } from "react";
import { useNavigate, useLocation } from "react-router-dom";
import { useQuery, useMutation, useQueryClient } from "@tanstack/react-query";
import {
  WarningNotice,
  useShopConfig,
} from "../../components/admin/shopShared";
import { ProductStockCell } from "../../components/admin/ProductStockCell";
import { adminApi } from "../../api/client";
import { formatPrice } from "../../utils/price";
import type {
  Language,
  Product,
  ProductCategory,
  StockRow,
} from "../../api/types";

function slugify(s: string) {
  return s
    .toLowerCase()
    .replace(/[^a-z0-9]+/g, "-")
    .replace(/(^-|-$)/g, "");
}

/** Lowest effective price (sale if set) across enabled variants, or null. */
function minPrice(p: Product): number | null {
  const prices = p.variants
    .filter((v) => v.enabled)
    .map((v) => v.sale_price_minor ?? v.price_minor);
  return prices.length ? Math.min(...prices) : null;
}

export default function ProductsPage() {
  const qc = useQueryClient();
  const navigate = useNavigate();
  const location = useLocation();
  const [page, setPage] = useState(1);
  const [rebuildWarning, setRebuildWarning] = useState<string | null>(
    (location.state as { rebuildWarning?: string } | null)?.rebuildWarning ??
      null,
  );

  const { data: languages = [] } = useQuery({
    queryKey: ["languages"],
    queryFn: adminApi.getLanguages,
  });
  const defaultLang =
    languages.find((l) => l.default)?.code ?? languages[0]?.code ?? "en";

  const { data: settings } = useQuery({
    queryKey: ["admin", "settings"],
    queryFn: adminApi.getSettings,
  });
  const currency = settings?.shop?.currency || "MKD";

  const { data, isLoading } = useQuery({
    queryKey: ["admin", "products", page],
    queryFn: () => adminApi.listProducts(page),
  });
  const products = data?.items ?? [];
  const totalPages = Math.ceil((data?.total ?? 0) / (data?.limit ?? 20));

  // Stock column (while selling): one call for the page's products.
  const { data: shopConfig } = useShopConfig();
  const selling = !!shopConfig?.selling;
  const ids = products.map((p) => p.id);
  const stockKey = ["admin", "shop", "stock-list", ids.join(",")];
  const stockQuery = useQuery({
    queryKey: stockKey,
    queryFn: () => adminApi.shop.getStockFor(ids),
    enabled: selling && ids.length > 0,
    retry: false,
    refetchOnWindowFocus: false,
  });
  const stockByProduct = new Map<number, StockRow[]>();
  for (const r of stockQuery.data ?? []) {
    const list = stockByProduct.get(r.product_id ?? 0) ?? [];
    list.push(r);
    stockByProduct.set(r.product_id ?? 0, list);
  }
  function stockSaved(row: StockRow) {
    qc.setQueryData<StockRow[]>(stockKey, (old) =>
      old?.map((r) => (r.variant_id === row.variant_id ? row : r)),
    );
    // The product editor reads its own stock query.
    qc.invalidateQueries({
      queryKey: ["admin", "shop", "stock", row.product_id],
    });
  }
  const headers = [
    `Title (${defaultLang.toUpperCase()})`,
    "Price",
    ...(selling ? ["Stock"] : []),
    "Status",
    "Updated",
    "Actions",
  ];

  const deleteMutation = useMutation({
    mutationFn: adminApi.deleteProduct,
    onError: (err: Error) => alert(err.message),
    onSuccess: (res) => {
      // Deleted, but the shop could not be updated.
      if (res?.shop_warning) setShopWarning(res.shop_warning);
      qc.invalidateQueries({ queryKey: ["admin", "products"] });
    },
  });
  const [shopWarning, setShopWarning] = useState<string | null>(null);

  if (isLoading)
    return <div className="p-6 text-(--color-muted)">Loading…</div>;

  return (
    <div className="space-y-8">
      {shopWarning && (
        <WarningNotice
          message={shopWarning}
          onDismiss={() => setShopWarning(null)}
        />
      )}
      {rebuildWarning && (
        <div className="flex items-start gap-3 bg-amber-50 border border-amber-300 text-amber-800 rounded-lg px-4 py-3 text-sm">
          <div className="flex-1">
            <p className="font-semibold">
              Product saved, but site regeneration failed
            </p>
            <p className="text-xs mt-0.5 text-amber-700">{rebuildWarning}</p>
          </div>
          <button
            onClick={() => setRebuildWarning(null)}
            className="text-amber-500 hover:text-amber-700 text-lg leading-none"
          >
            ×
          </button>
        </div>
      )}

      <div>
        <div className="flex justify-between items-center mb-6">
          <h1 className="text-2xl font-bold">Products</h1>
          <button
            onClick={() => navigate("/admin/products/new")}
            className="btn-accent px-4 py-2 rounded text-sm"
          >
            + New product
          </button>
        </div>

        <div className="bg-(--color-bg-surface) rounded-lg shadow overflow-hidden border border-(--color-border)">
          <table className="min-w-full divide-y divide-(--color-border)">
            <thead className="bg-(--color-bg)">
              <tr>
                {headers.map((h) => (
                  <th
                    key={h}
                    className="px-4 py-3 text-left text-xs font-medium text-(--color-muted) uppercase"
                  >
                    {h}
                  </th>
                ))}
              </tr>
            </thead>
            <tbody className="divide-y divide-(--color-border)">
              {products.length === 0 ? (
                <tr>
                  <td
                    colSpan={headers.length}
                    className="px-4 py-8 text-center text-(--color-muted) text-sm"
                  >
                    No products yet. Click "+ New product" to create one.
                  </td>
                </tr>
              ) : (
                products.map((p) => {
                  const t =
                    p.translations.find((x) => x.lang_code === defaultLang) ??
                    p.translations[0];
                  const price = minPrice(p);
                  return (
                    <tr
                      key={p.id}
                      className="hover:bg-(--color-bg) cursor-pointer"
                      onClick={() => navigate(`/admin/products/${p.id}`)}
                    >
                      <td className="px-4 py-3 text-sm font-medium">
                        {t?.title ?? "—"}
                      </td>
                      <td className="px-4 py-3 text-sm">
                        {price === null
                          ? "—"
                          : formatPrice(price, currency, defaultLang)}
                      </td>
                      {selling && (
                        <td
                          className="px-4 py-3 text-sm cursor-default"
                          onClick={(e) => e.stopPropagation()}
                        >
                          {stockQuery.isLoading ? (
                            <span className="text-xs text-(--color-muted)">…</span>
                          ) : stockQuery.isError ? (
                            <span
                              className="text-xs text-(--color-destructive)"
                              title={(stockQuery.error as Error).message}
                            >
                              Stock unavailable
                            </span>
                          ) : (
                            <ProductStockCell
                              product={p}
                              rows={stockByProduct.get(p.id) ?? []}
                              lang={defaultLang}
                              onSaved={stockSaved}
                            />
                          )}
                        </td>
                      )}
                      <td className="px-4 py-3 text-sm">
                        <span
                          className={`text-xs px-2 py-1 rounded ${
                            p.published_at
                              ? "bg-green-100 text-green-700"
                              : "bg-(--color-bg) text-(--color-muted)"
                          }`}
                        >
                          {p.published_at ? "Published" : "Draft"}
                        </span>
                      </td>
                      <td className="px-4 py-3 text-sm text-(--color-muted)">
                        {new Date(p.updated_at).toLocaleDateString()}
                      </td>
                      <td
                        className="px-4 py-3 text-sm"
                        onClick={(e) => e.stopPropagation()}
                      >
                        <div className="flex gap-3">
                          <button
                            className="text-accent hover:underline"
                            onClick={() => navigate(`/admin/products/${p.id}`)}
                          >
                            Edit
                          </button>
                          <button
                            className="text-red-600 hover:text-red-800"
                            onClick={() => {
                              if (confirm("Delete this product?"))
                                deleteMutation.mutate(p.id);
                            }}
                          >
                            Delete
                          </button>
                        </div>
                      </td>
                    </tr>
                  );
                })
              )}
            </tbody>
          </table>
        </div>

        {totalPages > 1 && (
          <div className="flex justify-between items-center mt-4">
            <button
              disabled={page <= 1}
              onClick={() => setPage((p) => p - 1)}
              className="px-3 py-1 border rounded text-sm disabled:opacity-40"
            >
              ← Prev
            </button>
            <span className="text-sm text-(--color-muted)">
              Page {page} of {totalPages}
            </span>
            <button
              disabled={page >= totalPages}
              onClick={() => setPage((p) => p + 1)}
              className="px-3 py-1 border rounded text-sm disabled:opacity-40"
            >
              Next →
            </button>
          </div>
        )}
      </div>

      <CategoriesPanel languages={languages} defaultLang={defaultLang} />
    </div>
  );
}

// ── Categories ────────────────────────────────────────────────────────────────

function CategoriesPanel({
  languages,
  defaultLang,
}: {
  languages: Language[];
  defaultLang: string;
}) {
  const qc = useQueryClient();
  const { data: categories = [] } = useQuery({
    queryKey: ["admin", "product-categories"],
    queryFn: adminApi.listProductCategories,
  });

  return (
    <div>
      <h2 className="text-lg font-semibold mb-3">Categories</h2>
      <div className="bg-(--color-bg-surface) rounded-lg border border-(--color-border) divide-y divide-(--color-border)">
        {categories.length === 0 && (
          <p className="px-4 py-4 text-sm text-(--color-muted)">
            No categories yet.
          </p>
        )}
        {categories.map((c) => (
          <CategoryRow
            key={c.id}
            category={c}
            languages={languages}
            defaultLang={defaultLang}
            onChanged={() =>
              qc.invalidateQueries({
                queryKey: ["admin", "product-categories"],
              })
            }
          />
        ))}
        <CategoryRow
          category={null}
          languages={languages}
          defaultLang={defaultLang}
          onChanged={() =>
            qc.invalidateQueries({ queryKey: ["admin", "product-categories"] })
          }
        />
      </div>
    </div>
  );
}

function CategoryRow({
  category,
  languages,
  defaultLang,
  onChanged,
}: {
  category: ProductCategory | null;
  languages: Language[];
  defaultLang: string;
  onChanged: () => void;
}) {
  const stored = (code: string) =>
    category?.translations.find((t) => t.lang_code === code);
  const initial = () =>
    Object.fromEntries(
      languages.map((l) => [
        l.code,
        { name: stored(l.code)?.name ?? "", slug: stored(l.code)?.slug ?? "" },
      ]),
    );
  const [fields, setFields] =
    useState<Record<string, { name: string; slug: string }>>(initial);
  const [error, setError] = useState<string | null>(null);
  const field = (code: string) => fields[code] ?? { name: "", slug: "" };

  function setName(code: string, name: string) {
    const cur = field(code);
    setFields({
      ...fields,
      [code]: {
        name,
        // auto-slug only while the slug is still derived from the name
        slug: cur.slug === slugify(cur.name) ? slugify(name) : cur.slug,
      },
    });
  }

  function setSlug(code: string, slug: string) {
    setFields({
      ...fields,
      [code]: {
        ...field(code),
        slug: slug.toLowerCase().replace(/[^a-z0-9-]/g, "-"),
      },
    });
  }

  const dirty =
    !category ||
    languages.some(
      (l) =>
        field(l.code).name !== (stored(l.code)?.name ?? "") ||
        field(l.code).slug !== (stored(l.code)?.slug ?? ""),
    );

  const save = useMutation({
    mutationFn: async () => {
      const translations = languages
        .filter((l) => field(l.code).name.trim())
        .map((l) => {
          const { name, slug } = field(l.code);
          return {
            lang_code: l.code,
            name: name.trim(),
            // a name with no Latin letters and no slug typed still saves
            slug:
              slug.replace(/(^-+|-+$)/g, "") ||
              slugify(name) ||
              `cat-${crypto.randomUUID().slice(0, 8)}`,
          };
        });
      if (category)
        return adminApi.updateProductCategory(category.id, {
          ...category,
          translations,
        });
      return adminApi.createProductCategory({
        sort: 0,
        translations,
      });
    },
    onSuccess: () => {
      setError(null);
      if (!category)
        setFields(
          Object.fromEntries(
            languages.map((l) => [l.code, { name: "", slug: "" }]),
          ),
        );
      onChanged();
    },
    onError: (e: Error) => setError(e.message),
  });

  const del = useMutation({
    mutationFn: () => adminApi.deleteProductCategory(category!.id),
    onSuccess: onChanged,
    onError: (e: Error) => setError(e.message),
  });

  const hasDefault = !!field(defaultLang).name.trim();

  return (
    <div className="px-4 py-3">
      <div className="flex flex-wrap gap-2 items-start">
        {languages.map((l) => (
          <div key={l.code} className="flex flex-col gap-1">
            <input
              type="text"
              value={field(l.code).name}
              onChange={(e) => setName(l.code, e.target.value)}
              placeholder={
                category ? `Name (${l.code})` : `New category (${l.code})`
              }
              aria-label={`Category name ${l.code}`}
              className="px-3 py-1.5 border border-(--color-border) rounded text-sm bg-(--color-bg) focus:outline-none focus:ring-2 focus:ring-(--color-accent)"
            />
            <input
              type="text"
              value={field(l.code).slug}
              onChange={(e) => setSlug(l.code, e.target.value)}
              placeholder={`slug (${l.code})`}
              aria-label={`Category slug ${l.code}`}
              className="px-3 py-1 border border-(--color-border) rounded text-xs font-mono text-(--color-muted) bg-(--color-bg) focus:outline-none focus:ring-2 focus:ring-(--color-accent)"
            />
          </div>
        ))}
        <button
          onClick={() => save.mutate()}
          disabled={!dirty || !hasDefault || save.isPending}
          className="btn-accent px-3 py-1.5 rounded text-sm disabled:opacity-40"
        >
          {category ? "Save" : "Add"}
        </button>
        {category && (
          <button
            onClick={() => {
              if (confirm("Delete this category?")) del.mutate();
            }}
            className="text-red-600 hover:text-red-800 text-sm"
          >
            Delete
          </button>
        )}
      </div>
      {error && <p className="text-xs text-red-600 mt-1">{error}</p>}
    </div>
  );
}
