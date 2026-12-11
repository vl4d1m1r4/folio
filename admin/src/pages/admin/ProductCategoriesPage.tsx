import { useEffect, useMemo, useRef, useState } from "react";
import { Link } from "react-router-dom";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { adminApi } from "../../api/client";
import type { Language, ProductCategory } from "../../api/types";
import { ProductsTabs } from "../../components/admin/ProductsTabs";
import { WarningNotice } from "../../components/admin/shopShared";
import { randomId } from "../../utils/randomId";

const QUERY_KEY = ["admin", "product-categories"];

// Cyrillic letters (Macedonian, Serbian, Russian…) in Latin, written the
// way the imported slugs are ("Чевларници" → "cevlarnici").
const CYRILLIC: Record<string, string> = {
  а: "a", б: "b", в: "v", г: "g", д: "d", ѓ: "gj", ђ: "dj", е: "e", ё: "e",
  ж: "z", з: "z", ѕ: "dz", и: "i", й: "j", ј: "j", к: "k", л: "l", љ: "lj",
  м: "m", н: "n", њ: "nj", о: "o", п: "p", р: "r", с: "s", т: "t", ќ: "kj",
  ћ: "c", у: "u", ў: "u", ф: "f", х: "h", ц: "c", ч: "c", џ: "dz", ш: "s",
  щ: "sht", ъ: "", ы: "y", ь: "", э: "e", ю: "ju", я: "ja", і: "i", ї: "ji",
  є: "je", ґ: "g",
};

function slugify(s: string) {
  return s
    .toLowerCase()
    .replace(/[\u0400-\u04ff]/g, (ch) => CYRILLIC[ch] ?? "")
    .normalize("NFD")
    .replace(/\p{M}/gu, "")
    .replace(/[^a-z0-9]+/g, "-")
    .replace(/(^-|-$)/g, "");
}

/** Lowercase without accents, for the search box. */
function fold(s: string) {
  return s.toLowerCase().normalize("NFD").replace(/\p{M}/gu, "");
}

function nameIn(c: ProductCategory, lang: string, fallback: string) {
  return (
    c.translations.find((t) => t.lang_code === lang)?.name ||
    c.translations.find((t) => t.lang_code === fallback)?.name ||
    c.translations[0]?.name ||
    `#${c.id}`
  );
}

/**
 * Shop → Categories: one line per category (name, missing translations,
 * slug, product count), a search box, drag (or the handle's arrow keys) to
 * set the order the site lists them in, and a side panel to add or edit one.
 */
export default function ProductCategoriesPage() {
  const qc = useQueryClient();
  const { data: languages = [] } = useQuery({
    queryKey: ["languages"],
    queryFn: adminApi.getLanguages,
  });
  const defaultLang =
    languages.find((l) => l.default)?.code ?? languages[0]?.code ?? "en";
  const { data: categories = [], isLoading } = useQuery({
    queryKey: QUERY_KEY,
    queryFn: adminApi.listProductCategories,
  });

  const [query, setQuery] = useState("");
  const [editing, setEditing] = useState<ProductCategory | "new" | null>(null);
  const [warning, setWarning] = useState<string | null>(null);

  // The order shown: the server's until the owner drags.
  const [order, setOrder] = useState<number[] | null>(null);
  const byId = useMemo(
    () => new Map(categories.map((c) => [c.id, c])),
    [categories],
  );
  const ordered = (order ?? categories.map((c) => c.id))
    .map((id) => byId.get(id))
    .filter((c): c is ProductCategory => !!c);

  const reorder = useMutation({
    mutationFn: (ids: number[]) => adminApi.reorderProductCategories(ids),
    onSuccess: (res) => {
      if (res?.rebuild_warning) setWarning(res.rebuild_warning);
    },
    onError: (e: Error) => {
      setWarning(`The order was not saved: ${e.message}`);
      setOrder(null);
    },
    onSettled: async () => {
      await qc.invalidateQueries({ queryKey: QUERY_KEY });
      setOrder(null);
    },
  });

  // Keyboard moves save after a pause, so a few presses make one save.
  const saveTimer = useRef<number | undefined>(undefined);
  useEffect(() => () => window.clearTimeout(saveTimer.current), []);
  function saveOrder(ids: number[], delay = 0) {
    window.clearTimeout(saveTimer.current);
    saveTimer.current = window.setTimeout(() => reorder.mutate(ids), delay);
  }

  function move(ids: number[], id: number, to: number) {
    const from = ids.indexOf(id);
    if (from < 0 || to < 0 || to >= ids.length || from === to) return ids;
    const next = ids.slice();
    next.splice(from, 1);
    next.splice(to, 0, id);
    return next;
  }

  // Drag and drop: the row follows the pointer; dropping saves.
  const dragId = useRef<number | null>(null);
  const dragStart = useRef<string>("");
  const [dragging, setDragging] = useState<number | null>(null);

  const q = fold(query.trim());
  const shown = q
    ? ordered.filter((c) => c.translations.some((t) => fold(t.name).includes(q)))
    : ordered;
  const canDrag = !q && !reorder.isPending;

  return (
    <div className="space-y-4">
      <div className="flex justify-between items-center">
        <h1 className="text-2xl font-bold">Products</h1>
        <button
          onClick={() => setEditing("new")}
          className="btn-accent px-4 py-2 rounded text-sm"
        >
          + New category
        </button>
      </div>
      <ProductsTabs />

      {warning && (
        <WarningNotice message={warning} onDismiss={() => setWarning(null)} />
      )}

      <div className="flex flex-wrap items-center gap-3">
        <input
          type="search"
          value={query}
          onChange={(e) => setQuery(e.target.value)}
          placeholder="Search categories…"
          aria-label="Search categories"
          className="w-72 max-w-full px-3 py-2 border border-(--color-border) rounded text-sm bg-(--color-bg) focus:outline-none focus:ring-2 focus:ring-(--color-accent)"
        />
        <p className="text-xs text-(--color-muted)" aria-live="polite">
          {reorder.isPending
            ? "Saving the order…"
            : q
              ? `${shown.length} of ${categories.length} categories · clear the search to reorder`
              : `${categories.length} categories · drag ⠿ to set the order the site shows them in`}
        </p>
      </div>

      <div className="bg-(--color-bg-surface) rounded-lg shadow overflow-hidden border border-(--color-border)">
        <table className="min-w-full divide-y divide-(--color-border)">
          <thead className="bg-(--color-bg)">
            <tr>
              <th className="w-10" aria-label="Order" />
              <th className="px-4 py-3 text-left text-xs font-medium text-(--color-muted) uppercase">
                Name ({defaultLang.toUpperCase()})
              </th>
              <th className="px-4 py-3 text-left text-xs font-medium text-(--color-muted) uppercase">
                Slug
              </th>
              <th className="px-4 py-3 text-right text-xs font-medium text-(--color-muted) uppercase">
                Products
              </th>
              <th className="w-20" aria-label="Actions" />
            </tr>
          </thead>
          <tbody className="divide-y divide-(--color-border)">
            {isLoading && (
              <tr>
                <td colSpan={5} className="px-4 py-8 text-center text-sm text-(--color-muted)">
                  Loading…
                </td>
              </tr>
            )}
            {!isLoading && shown.length === 0 && (
              <tr>
                <td colSpan={5} className="px-4 py-8 text-center text-sm text-(--color-muted)">
                  {q
                    ? `No category matches “${query}”.`
                    : 'No categories yet. Click "+ New category" to add one.'}
                </td>
              </tr>
            )}
            {shown.map((c) => {
              const name = nameIn(c, defaultLang, defaultLang);
              const missing = languages.filter(
                (l) =>
                  l.code !== defaultLang &&
                  !c.translations.find((t) => t.lang_code === l.code)?.name,
              );
              const slug = c.translations.find((t) => t.lang_code === defaultLang)?.slug;
              const count = c.product_count ?? 0;
              return (
                <tr
                  key={c.id}
                  data-category-row={c.id}
                  draggable={canDrag}
                  onDragStart={(e) => {
                    // Only the handle starts a drag.
                    if (dragStart.current !== "handle") {
                      e.preventDefault();
                      return;
                    }
                    dragId.current = c.id;
                    setDragging(c.id);
                    e.dataTransfer.effectAllowed = "move";
                    e.dataTransfer.setData("text/plain", String(c.id));
                  }}
                  onDragOver={(e) => {
                    if (dragId.current === null) return;
                    e.preventDefault();
                    if (dragId.current === c.id) return;
                    const ids = order ?? categories.map((x) => x.id);
                    setOrder(move(ids, dragId.current, ids.indexOf(c.id)));
                  }}
                  onDrop={(e) => e.preventDefault()}
                  onDragEnd={() => {
                    const ids = order;
                    dragId.current = null;
                    dragStart.current = "";
                    setDragging(null);
                    const before = categories.map((x) => x.id);
                    if (ids && ids.join() !== before.join()) saveOrder(ids);
                    else setOrder(null);
                  }}
                  onClick={() => setEditing(c)}
                  className={`cursor-pointer hover:bg-(--color-bg) ${
                    dragging === c.id ? "opacity-40" : ""
                  }`}
                >
                  <td className="pl-3 py-2" onClick={(e) => e.stopPropagation()}>
                    {canDrag && (
                      <button
                        type="button"
                        data-drag-handle
                        onMouseDown={() => (dragStart.current = "handle")}
                        onMouseUp={() => (dragStart.current = "")}
                        onKeyDown={(e) => {
                          if (e.key !== "ArrowUp" && e.key !== "ArrowDown") return;
                          e.preventDefault();
                          const ids = order ?? categories.map((x) => x.id);
                          const to = ids.indexOf(c.id) + (e.key === "ArrowUp" ? -1 : 1);
                          const next = move(ids, c.id, to);
                          if (next === ids) return;
                          setOrder(next);
                          saveOrder(next, 800);
                          // Keep focus on the moved row's handle.
                          requestAnimationFrame(() =>
                            document
                              .querySelector<HTMLElement>(
                                `[data-category-row="${c.id}"] [data-drag-handle]`,
                              )
                              ?.focus(),
                          );
                        }}
                        aria-label={`Move ${name} (arrow keys)`}
                        title="Drag, or focus and use the arrow keys, to reorder"
                        className="cursor-grab active:cursor-grabbing px-1.5 py-1 rounded text-(--color-muted) hover:text-(--color-text) focus:outline-none focus:ring-2 focus:ring-(--color-accent)"
                      >
                        ⠿
                      </button>
                    )}
                  </td>
                  <td className="px-4 py-2 text-sm">
                    <span className="font-medium">{name}</span>
                    {missing.map((l) => (
                      <span
                        key={l.code}
                        title={`No ${l.label} name: the category is left out of the ${l.label} site`}
                        className="ml-2 text-[11px] px-1.5 py-0.5 rounded bg-amber-100 text-amber-800"
                      >
                        {l.code.toUpperCase()} missing
                      </span>
                    ))}
                  </td>
                  <td className="px-4 py-2 text-xs font-mono text-(--color-muted)">
                    {slug ?? "—"}
                  </td>
                  <td className="px-4 py-2 text-sm text-right" onClick={(e) => e.stopPropagation()}>
                    {count > 0 ? (
                      <Link
                        to={`/admin/products?category=${c.id}`}
                        className="text-(--color-accent) hover:underline"
                        title="Show these products"
                      >
                        {count}
                      </Link>
                    ) : (
                      <span className="text-(--color-muted)">0</span>
                    )}
                  </td>
                  <td className="px-4 py-2 text-sm text-right pr-4">
                    <button type="button" className="hover:underline">
                      Edit
                    </button>
                  </td>
                </tr>
              );
            })}
          </tbody>
        </table>
      </div>

      {editing && (
        <CategoryPanel
          key={editing === "new" ? "new" : editing.id}
          category={editing === "new" ? null : editing}
          languages={languages}
          defaultLang={defaultLang}
          onClose={() => setEditing(null)}
          onDone={(w) => {
            if (w) setWarning(w);
            setEditing(null);
            qc.invalidateQueries({ queryKey: QUERY_KEY });
          }}
        />
      )}
    </div>
  );
}

/** The side panel that adds or edits a category. */
function CategoryPanel({
  category,
  languages,
  defaultLang,
  onClose,
  onDone,
}: {
  category: ProductCategory | null;
  languages: Language[];
  defaultLang: string;
  onClose: () => void;
  /** Saved or deleted; w is a rebuild warning. */
  onDone: (w?: string) => void;
}) {
  // The default language first.
  const langs = [...languages].sort(
    (a, b) => Number(b.code === defaultLang) - Number(a.code === defaultLang),
  );
  const stored = (code: string) =>
    category?.translations.find((t) => t.lang_code === code);
  const [fields, setFields] = useState<Record<string, { name: string; slug: string }>>(() =>
    Object.fromEntries(
      langs.map((l) => [
        l.code,
        { name: stored(l.code)?.name ?? "", slug: stored(l.code)?.slug ?? "" },
      ]),
    ),
  );
  const [error, setError] = useState<string | null>(null);
  const field = (code: string) => fields[code] ?? { name: "", slug: "" };
  const firstInput = useRef<HTMLInputElement>(null);

  const dirty = langs.some(
    (l) =>
      field(l.code).name !== (stored(l.code)?.name ?? "") ||
      field(l.code).slug !== (stored(l.code)?.slug ?? ""),
  );
  const hasDefault = !!field(defaultLang).name.trim();

  function close() {
    if (dirty && !confirm("Discard your changes to this category?")) return;
    onClose();
  }

  useEffect(() => {
    firstInput.current?.focus();
  }, []);
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape") close();
    };
    document.addEventListener("keydown", onKey);
    return () => document.removeEventListener("keydown", onKey);
  });

  function setName(code: string, name: string) {
    const cur = field(code);
    setFields({
      ...fields,
      [code]: {
        name,
        // A new slug follows the name until it is edited by hand; a saved
        // one stays, so renaming never moves the category's address.
        slug:
          !stored(code)?.slug && cur.slug === slugify(cur.name)
            ? slugify(name)
            : cur.slug,
      },
    });
  }

  const save = useMutation({
    mutationFn: async () => {
      const translations = langs
        .filter((l) => field(l.code).name.trim())
        .map((l) => {
          const { name, slug } = field(l.code);
          return {
            lang_code: l.code,
            name: name.trim(),
            // A name with no Latin letters and no slug typed still saves.
            slug:
              slug.replace(/(^-+|-+$)/g, "") ||
              slugify(name) ||
              `cat-${randomId(8)}`,
          };
        });
      const res = category
        ? await adminApi.updateProductCategory(category.id, { ...category, translations })
        : await adminApi.createProductCategory({ sort: 0, translations });
      return (res as { rebuild_warning?: string }).rebuild_warning;
    },
    onSuccess: (w) => onDone(w),
    onError: (e: Error) => setError(e.message),
  });

  const count = category?.product_count ?? 0;
  const del = useMutation({
    mutationFn: async () => {
      const res = (await adminApi.deleteProductCategory(category!.id)) as
        | { rebuild_warning?: string }
        | undefined;
      return res?.rebuild_warning;
    },
    onSuccess: (w) => onDone(w),
    onError: (e: Error) => setError(e.message),
  });

  const busy = save.isPending || del.isPending;
  return (
    <div className="fixed inset-0 z-50 flex justify-end">
      <div className="absolute inset-0 bg-black/30" onClick={close} aria-hidden="true" />
      <form
        role="dialog"
        aria-modal="true"
        aria-label={category ? "Edit category" : "New category"}
        onSubmit={(e) => {
          e.preventDefault();
          if (dirty && hasDefault && !busy) save.mutate();
        }}
        className="relative w-[26rem] max-w-full h-full overflow-y-auto bg-(--color-bg-surface) border-l border-(--color-border) shadow-xl p-6 flex flex-col gap-5"
      >
        <div className="flex items-start justify-between">
          <div>
            <h2 className="text-lg font-semibold">
              {category ? "Edit category" : "New category"}
            </h2>
            {category && (
              <p className="text-xs text-(--color-muted) mt-0.5">
                {count === 1 ? "1 product" : `${count} products`}
              </p>
            )}
          </div>
          <button
            type="button"
            onClick={close}
            aria-label="Close"
            className="text-xl leading-none text-(--color-muted) hover:text-(--color-text)"
          >
            ×
          </button>
        </div>

        {langs.map((l, i) => (
          <div key={l.code} className="space-y-1">
            <label className="block text-sm font-medium" htmlFor={`cat-name-${l.code}`}>
              Name ({l.label}){l.code === defaultLang && <span className="text-(--color-muted)"> *</span>}
            </label>
            <input
              id={`cat-name-${l.code}`}
              ref={i === 0 ? firstInput : undefined}
              type="text"
              value={field(l.code).name}
              onChange={(e) => setName(l.code, e.target.value)}
              placeholder={l.code === defaultLang ? "" : "Not shown in this language while empty"}
              className="w-full px-3 py-2 border border-(--color-border) rounded text-sm bg-(--color-bg) focus:outline-none focus:ring-2 focus:ring-(--color-accent)"
            />
          </div>
        ))}

        <details className="rounded border border-(--color-border) px-3 py-2">
          <summary className="text-sm cursor-pointer select-none">
            Web addresses
          </summary>
          <p className="text-xs text-(--color-muted) mt-2">
            Filled in from the names. Changing one breaks links to the old
            address.
          </p>
          <div className="mt-3 space-y-3">
            {langs.map((l) => (
              <div key={l.code} className="space-y-1">
                <label className="block text-xs text-(--color-muted)" htmlFor={`cat-slug-${l.code}`}>
                  /{l.code}/products/category/…/
                </label>
                <input
                  id={`cat-slug-${l.code}`}
                  type="text"
                  value={field(l.code).slug}
                  onChange={(e) =>
                    setFields({
                      ...fields,
                      [l.code]: {
                        ...field(l.code),
                        slug: e.target.value.toLowerCase().replace(/[^a-z0-9-]/g, "-"),
                      },
                    })
                  }
                  placeholder={`slug (${l.code})`}
                  className="w-full px-3 py-1.5 border border-(--color-border) rounded text-xs font-mono bg-(--color-bg) focus:outline-none focus:ring-2 focus:ring-(--color-accent)"
                />
              </div>
            ))}
          </div>
        </details>

        {error && (
          <p role="alert" className="text-sm text-(--color-destructive)">
            {error}
          </p>
        )}

        <div className="mt-auto flex items-center gap-3 pt-4 border-t border-(--color-border)">
          <button
            type="submit"
            disabled={!dirty || !hasDefault || busy}
            className="btn-accent px-4 py-2 rounded text-sm disabled:opacity-40"
          >
            {save.isPending ? "Saving…" : category ? "Save" : "Add category"}
          </button>
          <button
            type="button"
            onClick={close}
            className="px-4 py-2 rounded text-sm border border-(--color-border)"
          >
            Cancel
          </button>
          {category && (
            <button
              type="button"
              disabled={busy}
              onClick={() => {
                const msg =
                  count > 0
                    ? `Delete this category? ${count === 1 ? "Its product stays" : `Its ${count} products stay`}, just without this category.`
                    : "Delete this category?";
                if (confirm(msg)) del.mutate();
              }}
              className="ml-auto text-sm text-(--color-destructive) hover:underline disabled:opacity-40"
            >
              {del.isPending ? "Deleting…" : "Delete"}
            </button>
          )}
        </div>
      </form>
    </div>
  );
}
