import { useState } from "react";
import { createPortal } from "react-dom";
import { useQuery } from "@tanstack/react-query";
import { adminApi } from "../../api/client";
import type { Paginated } from "../../api/types";
import { filterByTitle, isUnpublished, makeLinkRef, titleFor } from "../../utils/linkRefs";
import type { LinkRefKind } from "../../utils/linkRefs";

type Tab = LinkRefKind | "file";

interface Props {
  /** Language whose titles the lists show. */
  lang: string;
  defaultLang: string;
  /** Called with the reference (folio:page/3) or the file URL (/uploads/…). */
  onPick: (value: string) => void;
  onClose: () => void;
}

interface Row {
  id: number;
  title: string;
  detail: string;
  draft: boolean;
}

type Translated = {
  id: number;
  translations: Array<{ lang_code: string; title: string; slug: string }>;
};

/** Every item of a paginated admin list (100 at a time). */
async function fetchAll<T>(
  fetchPage: (page: number, limit: number) => Promise<Paginated<T>>,
): Promise<T[]> {
  const out: T[] = [];
  for (let page = 1; page <= 100; page++) {
    const res = await fetchPage(page, 100);
    const items = res.items ?? [];
    out.push(...items);
    if (items.length === 0 || out.length >= res.total) break;
  }
  return out;
}

function rows<T extends Translated>(
  items: T[],
  lang: string,
  defaultLang: string,
  draft: (item: T) => boolean,
  label: string,
): Row[] {
  return items.map((item) => {
    const own = item.translations.find((t) => t.lang_code === lang);
    const fallback = item.translations.find((t) => t.lang_code === defaultLang) ?? item.translations[0];
    return {
      id: item.id,
      title: titleFor(item.translations, lang, defaultLang) || `${label} #${item.id}`,
      detail: (own ?? fallback)?.slug ?? "",
      draft: draft(item),
    };
  });
}

const TAB_LABELS: Record<Tab, string> = {
  page: "Pages",
  article: "Articles",
  product: "Products",
  file: "Files",
};

/**
 * Picks a link target: a page, article or product (stored as a reference
 * that the site resolves per language) or a media file (its /uploads URL).
 */
export function LinkPickerModal({ lang, defaultLang, onPick, onClose }: Props) {
  const [tab, setTab] = useState<Tab>("page");
  const [query, setQuery] = useState("");
  const [filePage, setFilePage] = useState(1);

  const { data: settings } = useQuery({
    queryKey: ["admin", "settings"],
    queryFn: adminApi.getSettings,
  });
  const catalog = settings?.shop?.catalog_enabled === true;
  const tabs: Tab[] = catalog ? ["page", "article", "product", "file"] : ["page", "article", "file"];

  const pages = useQuery({
    queryKey: ["admin", "link-picker", "pages"],
    staleTime: 60_000,
    queryFn: () => fetchAll(adminApi.listPages),
    enabled: tab === "page",
  });
  const articles = useQuery({
    queryKey: ["admin", "link-picker", "articles"],
    staleTime: 60_000,
    queryFn: () => fetchAll(adminApi.listArticles),
    enabled: tab === "article",
  });
  const products = useQuery({
    queryKey: ["admin", "link-picker", "products"],
    staleTime: 60_000,
    queryFn: () => fetchAll((p, l) => adminApi.listProducts(p, l)),
    enabled: tab === "product" && catalog,
  });
  const fileQuery = query.trim();
  const files = useQuery({
    queryKey: ["admin", "media", "link-picker", fileQuery, filePage],
    queryFn: () => adminApi.listMedia(filePage, fileQuery),
    staleTime: 60_000,
    enabled: tab === "file",
  });

  let list: Row[] = [];
  let loading = false;
  let failed = false;
  if (tab === "page") {
    list = rows(pages.data ?? [], lang, defaultLang, (p) => isUnpublished(p), "Page");
    loading = pages.isLoading;
    failed = pages.isError;
  } else if (tab === "article") {
    list = rows(articles.data ?? [], lang, defaultLang, (a) => isUnpublished(a), "Article");
    loading = articles.isLoading;
    failed = articles.isError;
  } else if (tab === "product") {
    list = rows(products.data ?? [], lang, defaultLang, (p) => isUnpublished(p), "Product");
    loading = products.isLoading;
    failed = products.isError;
  }
  const shown = filterByTitle(list, query);
  const fileTotalPages = Math.max(1, Math.ceil((files.data?.total ?? 0) / (files.data?.limit ?? 20)));

  return createPortal(
    <div
      className="fixed inset-0 z-50 flex items-center justify-center bg-black/50"
      onMouseDown={(e) => {
        if (e.target === e.currentTarget) onClose();
      }}
    >
      <div
        role="dialog"
        aria-label="Pick a link"
        className="bg-(--color-bg-surface) rounded-lg shadow-xl w-full max-w-lg flex flex-col max-h-[80vh] border border-(--color-border)"
      >
        <div className="flex items-center justify-between px-5 py-3 border-b border-(--color-border)">
          <h2 className="font-semibold">Link to…</h2>
          <button
            type="button"
            onClick={onClose}
            aria-label="Close"
            className="text-(--color-muted) hover:text-(--color-text) text-xl leading-none"
          >
            ×
          </button>
        </div>

        <div className="flex border-b border-(--color-border) px-5">
          {tabs.map((t) => (
            <button
              key={t}
              type="button"
              onClick={() => {
                setTab(t);
                setFilePage(1);
              }}
              className={`mr-5 py-2 text-sm border-b-2 transition-colors ${
                tab === t
                  ? "border-(--color-accent) text-(--color-accent) font-medium"
                  : "border-transparent text-(--color-muted)"
              }`}
            >
              {TAB_LABELS[t]}
            </button>
          ))}
        </div>

        <div className="px-5 pt-3">
          <input
            type="search"
            autoFocus
            value={query}
            onChange={(e) => {
              setQuery(e.target.value);
              setFilePage(1);
            }}
            placeholder={tab === "file" ? "Search by file name…" : "Search by title…"}
            className="w-full px-2 py-1.5 border border-(--color-border) rounded text-sm bg-(--color-bg) focus:outline-none focus:ring-2 focus:ring-(--color-accent)"
          />
        </div>

        <div className="flex-1 overflow-y-auto px-5 py-3">
          {tab !== "file" ? (
            loading ? (
              <p className="text-sm text-(--color-muted) text-center py-6">Loading…</p>
            ) : failed ? (
              <p className="text-sm text-(--color-destructive) text-center py-6">Could not load the list.</p>
            ) : shown.length === 0 ? (
              <p className="text-sm text-(--color-muted) text-center py-6">
                {list.length === 0 ? `No ${TAB_LABELS[tab].toLowerCase()} yet.` : "Nothing matches."}
              </p>
            ) : (
              <ul className="divide-y divide-(--color-border)">
                {shown.map((r) => (
                  <li key={r.id}>
                    <button
                      type="button"
                      onClick={() => onPick(makeLinkRef(tab, r.id))}
                      className="w-full text-left px-2 py-2 hover:bg-(--color-bg) rounded flex items-baseline gap-2"
                    >
                      <span className="text-sm truncate">{r.title}</span>
                      <span className="text-xs text-(--color-muted) font-mono truncate">{r.detail}</span>
                      {r.draft && (
                        <span className="ml-auto text-[10px] uppercase tracking-wider text-(--color-warning)">
                          Draft
                        </span>
                      )}
                    </button>
                  </li>
                ))}
              </ul>
            )
          ) : files.isLoading ? (
            <p className="text-sm text-(--color-muted) text-center py-6">Loading…</p>
          ) : files.isError ? (
            <p className="text-sm text-(--color-destructive) text-center py-6">Could not load the files.</p>
          ) : (files.data?.items ?? []).length === 0 ? (
            <p className="text-sm text-(--color-muted) text-center py-6">
              {fileQuery ? "Nothing matches." : "No files yet. Upload them under Media."}
            </p>
          ) : (
            <>
              <ul className="divide-y divide-(--color-border)">
                {(files.data?.items ?? []).map((f) => (
                  <li key={f.id}>
                    <button
                      type="button"
                      onClick={() => onPick(`/uploads/${f.filename}`)}
                      className="w-full text-left px-2 py-2 hover:bg-(--color-bg) rounded flex items-baseline gap-2"
                    >
                      <span className="text-sm truncate">{f.original_name || f.filename}</span>
                      <span className="ml-auto text-xs text-(--color-muted) shrink-0">{f.mime_type}</span>
                    </button>
                  </li>
                ))}
              </ul>
              {fileTotalPages > 1 && (
                <div className="flex items-center justify-between pt-3 text-xs text-(--color-muted)">
                  <button
                    type="button"
                    disabled={filePage <= 1}
                    onClick={() => setFilePage((p) => p - 1)}
                    className="px-2 py-1 border border-(--color-border) rounded disabled:opacity-40"
                  >
                    Previous
                  </button>
                  <span>
                    {filePage} / {fileTotalPages}
                  </span>
                  <button
                    type="button"
                    disabled={filePage >= fileTotalPages}
                    onClick={() => setFilePage((p) => p + 1)}
                    className="px-2 py-1 border border-(--color-border) rounded disabled:opacity-40"
                  >
                    Next
                  </button>
                </div>
              )}
            </>
          )}
        </div>
      </div>
    </div>,
    document.body,
  );
}
