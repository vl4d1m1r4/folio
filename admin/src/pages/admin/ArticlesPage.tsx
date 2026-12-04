import { useState } from "react";
import { useNavigate, useLocation } from "react-router-dom";
import { useQuery, useMutation, useQueryClient } from "@tanstack/react-query";
import {
  createColumnHelper,
  flexRender,
  getCoreRowModel,
  useReactTable,
} from "@tanstack/react-table";
import { adminApi } from "../../api/client";
import { formatDateTime } from "../../components/admin/DateTimePicker";
import type { Article } from "../../api/types";

const ch = createColumnHelper<Article>();

export default function ArticlesPage() {
  const qc = useQueryClient();
  const navigate = useNavigate();
  const location = useLocation();
  const [page, setPage] = useState(1);
  const [rebuildWarning, setRebuildWarning] = useState<string | null>(
    (location.state as { rebuildWarning?: string } | null)?.rebuildWarning ??
      null,
  );
  const [rebuildStatus, setRebuildStatus] = useState<
    "idle" | "pending" | "ok" | "error"
  >("idle");

  // Fetch configured languages so we can show the default lang title/slug
  const { data: languages = [] } = useQuery({
    queryKey: ["languages"],
    queryFn: adminApi.getLanguages,
  });
  const defaultLang =
    languages.find((l) => l.default)?.code ?? languages[0]?.code ?? "en";

  const { data, isLoading } = useQuery({
    queryKey: ["admin", "articles", page],
    queryFn: () => adminApi.listArticles(page),
  });
  const articles = data?.items ?? [];
  const totalPages = Math.ceil((data?.total ?? 0) / (data?.limit ?? 20));

  const deleteMutation = useMutation({
    mutationFn: adminApi.deleteArticle,
    onSuccess: () => qc.invalidateQueries({ queryKey: ["admin", "articles"] }),
  });

  const toggleMutation = useMutation({
    mutationFn: ({
      id,
      published_at,
      updated_at,
    }: {
      id: number;
      published_at: string | null;
      updated_at: string;
    }) => adminApi.setArticlePublished(id, published_at, updated_at),
    onError: (err: Error) => alert(err.message),
    onSettled: () => qc.invalidateQueries({ queryKey: ["admin", "articles"] }),
  });

  function getDefaultTranslation(a: Article) {
    return (
      a.translations.find((t) => t.lang_code === defaultLang) ??
      a.translations[0]
    );
  }

  const columns = [
    ch.display({
      id: "title",
      header: `Title (${defaultLang.toUpperCase()})`,
      cell: ({ row }) => {
        const t = getDefaultTranslation(row.original);
        return <span className="font-medium">{t?.title ?? "—"}</span>;
      },
    }),
    ch.display({
      id: "slug",
      header: "Slug",
      cell: ({ row }) => {
        const t = getDefaultTranslation(row.original);
        const otherSlugs = row.original.translations
          .filter((t2) => t2.lang_code !== defaultLang)
          .map((t2) => `${t2.lang_code}: ${t2.slug}`)
          .join("\n");
        return (
          <span
            title={otherSlugs || undefined}
            className="text-(--color-muted) text-xs font-mono"
          >
            {t?.slug ?? "—"}
          </span>
        );
      },
    }),
    ch.accessor("published_at", {
      header: "Status",
      cell: (info) => {
        const { id, updated_at } = info.row.original;
        const val = info.getValue();
        const scheduled = !!val && new Date(val) > new Date();
        return (
          <button
            onClick={(e) => {
              e.stopPropagation();
              toggleMutation.mutate({
                id,
                published_at: val ? null : new Date().toISOString(),
                updated_at,
              });
            }}
            title={val ? "Click to unpublish" : "Click to publish"}
            className={`text-xs px-2 py-1 rounded cursor-pointer select-none transition-colors ${
              scheduled
                ? "bg-amber-100 text-amber-700 hover:bg-amber-200"
                : val
                  ? "bg-green-100 text-green-700 hover:bg-green-200"
                  : "bg-(--color-bg) text-(--color-muted) hover:bg-(--color-border)"
            }`}
          >
            {scheduled ? "◷ Scheduled" : val ? "● Live" : "○ Draft"}
          </button>
        );
      },
    }),
    ch.accessor("published_at", {
      id: "published_date",
      header: "Published At",
      cell: (info) => {
        const v = info.getValue();
        if (!v) return "—";
        const d = new Date(v);
        return d > new Date() ? formatDateTime(d) : d.toLocaleDateString();
      },
    }),
    ch.display({
      id: "actions",
      header: "Actions",
      cell: ({ row }) => (
        <div className="flex gap-3" onClick={(e) => e.stopPropagation()}>
          <button
            className="text-accent hover:underline text-sm"
            onClick={() => navigate(`/admin/articles/${row.original.id}`)}
          >
            Edit
          </button>
          <button
            className="text-red-600 hover:text-red-800 text-sm"
            onClick={() => {
              if (confirm(`Delete this article?`))
                deleteMutation.mutate(row.original.id);
            }}
          >
            Delete
          </button>
        </div>
      ),
    }),
  ];

  const table = useReactTable({
    data: articles,
    columns,
    getCoreRowModel: getCoreRowModel(),
  });

  if (isLoading)
    return <div className="p-6 text-(--color-muted)">Loading…</div>;

  return (
    <div>
      {rebuildWarning && (
        <div className="mb-4 flex items-start gap-3 bg-amber-50 border border-amber-300 text-amber-800 rounded-lg px-4 py-3 text-sm">
          <span className="text-lg leading-none">⚠</span>
          <div className="flex-1">
            <p className="font-semibold">
              Article saved, but site regeneration failed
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

      <div className="flex justify-between items-center mb-6">
        <h1 className="text-2xl font-bold">Articles</h1>
        <div className="flex gap-3 items-center">
          {rebuildStatus === "ok" && (
            <span className="text-xs text-green-700 font-medium">
              ✓ Site rebuilt
            </span>
          )}
          {rebuildStatus === "error" && (
            <span className="text-xs text-red-600 font-medium">
              ✗ Rebuild failed
            </span>
          )}
          <button
            onClick={async () => {
              setRebuildStatus("pending");
              try {
                await adminApi.triggerRebuild();
                setRebuildStatus("ok");
              } catch {
                setRebuildStatus("error");
              }
            }}
            disabled={rebuildStatus === "pending"}
            className="px-4 py-2 border border-(--color-border) rounded text-sm text-(--color-muted) hover:bg-(--color-bg-surface) disabled:opacity-50"
          >
            {rebuildStatus === "pending" ? "Rebuilding…" : "↺ Regenerate Site"}
          </button>
          <button
            onClick={() => navigate("/admin/articles/new")}
            className="btn-accent px-4 py-2 rounded text-sm"
          >
            + New
          </button>
        </div>
      </div>

      <div className="bg-(--color-bg-surface) rounded-lg shadow overflow-hidden border border-(--color-border)">
        <table className="min-w-full divide-y divide-(--color-border)">
          <thead className="bg-(--color-bg)">
            {table.getHeaderGroups().map((hg) => (
              <tr key={hg.id}>
                {hg.headers.map((h) => (
                  <th
                    key={h.id}
                    className="px-4 py-3 text-left text-xs font-medium text-(--color-muted) uppercase"
                  >
                    {flexRender(h.column.columnDef.header, h.getContext())}
                  </th>
                ))}
              </tr>
            ))}
          </thead>
          <tbody className="divide-y divide-(--color-border)">
            {table.getRowModel().rows.length === 0 ? (
              <tr>
                <td
                  colSpan={columns.length}
                  className="px-4 py-8 text-center text-(--color-muted) text-sm"
                >
                  No articles yet. Click "+ New" to create one.
                </td>
              </tr>
            ) : (
              table.getRowModel().rows.map((row) => (
                <tr
                  key={row.id}
                  className="hover:bg-(--color-bg) cursor-pointer"
                  onClick={() => navigate(`/admin/articles/${row.original.id}`)}
                >
                  {row.getVisibleCells().map((cell) => (
                    <td
                      key={cell.id}
                      className="px-4 py-3 text-sm text-(--color-text)"
                    >
                      {flexRender(
                        cell.column.columnDef.cell,
                        cell.getContext(),
                      )}
                    </td>
                  ))}
                </tr>
              ))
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
  );
}
