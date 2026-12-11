import { useState } from "react";
import { useNavigate, useLocation, useSearchParams } from "react-router-dom";
import { useQuery, useMutation, useQueryClient } from "@tanstack/react-query";
import {
  WarningNotice,
  useShopConfig,
} from "../../components/admin/shopShared";
import { ProductStockCell } from "../../components/admin/ProductStockCell";
import { ProductsTabs } from "../../components/admin/ProductsTabs";
import { adminApi } from "../../api/client";
import { formatPrice } from "../../utils/price";
import type { Product, StockRow } from "../../api/types";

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
  // ?category=<id> (from the Categories page's counts) keeps one category.
  const [params, setParams] = useSearchParams();
  const categoryId = Number(params.get("category")) || 0;
  function setCategory(id: number) {
    setPage(1);
    setParams(id ? { category: String(id) } : {}, { replace: true });
  }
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

  const { data: categories = [] } = useQuery({
    queryKey: ["admin", "product-categories"],
    queryFn: adminApi.listProductCategories,
  });
  const categoryName = (id: number) => {
    const c = categories.find((x) => x.id === id);
    return (
      c?.translations.find((t) => t.lang_code === defaultLang)?.name ||
      c?.translations[0]?.name ||
      `#${id}`
    );
  };

  const { data, isLoading } = useQuery({
    queryKey: ["admin", "products", page, categoryId],
    queryFn: () => adminApi.listProducts(page, 20, categoryId || undefined),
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
        <div className="flex justify-between items-center mb-4">
          <h1 className="text-2xl font-bold">Products</h1>
          <button
            onClick={() => navigate("/admin/products/new")}
            className="btn-accent px-4 py-2 rounded text-sm"
          >
            + New product
          </button>
        </div>
        <ProductsTabs />

        {categories.length > 0 && (
          <div className="flex items-center gap-3 mb-4">
            <label htmlFor="product-category-filter" className="text-sm text-(--color-muted)">
              Category
            </label>
            <select
              id="product-category-filter"
              value={categoryId}
              onChange={(e) => setCategory(Number(e.target.value))}
              className="px-3 py-1.5 border border-(--color-border) rounded text-sm bg-(--color-bg) focus:outline-none focus:ring-2 focus:ring-(--color-accent)"
            >
              <option value={0}>All products</option>
              {categories.map((c) => (
                <option key={c.id} value={c.id}>
                  {categoryName(c.id)} ({c.product_count ?? 0})
                </option>
              ))}
            </select>
            {categoryId > 0 && (
              <button
                type="button"
                onClick={() => setCategory(0)}
                className="text-sm text-(--color-muted) hover:text-(--color-text) hover:underline"
              >
                Clear
              </button>
            )}
            {data && (
              <span className="text-sm text-(--color-muted) ml-auto">
                {data.total === 1 ? "1 product" : `${data.total} products`}
              </span>
            )}
          </div>
        )}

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
                    {categoryId
                      ? `No products in ${categoryName(categoryId)}.`
                      : 'No products yet. Click "+ New product" to create one.'}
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
    </div>
  );
}
