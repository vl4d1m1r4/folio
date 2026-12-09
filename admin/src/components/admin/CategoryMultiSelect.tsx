import { useEffect, useId, useMemo, useRef, useState } from "react";

/** The parts of a product category the picker needs. */
type Category = {
  id: number;
  translations: { lang_code: string; name: string }[];
};

/**
 * Picks a product's categories: the chosen ones as removable chips over a
 * search box whose list filters as you type (on the name in any language).
 * Arrow keys move through the list, Enter or a click toggles a category and
 * keeps the list open for the next one, Backspace in an empty box removes
 * the last chip, Escape closes the list.
 */
export function CategoryMultiSelect({
  categories,
  value,
  onChange,
  lang,
  defaultLang,
}: {
  categories: Category[];
  value: number[];
  onChange: (ids: number[]) => void;
  /** The editor's language, for the names shown. */
  lang: string;
  defaultLang: string;
}) {
  const [query, setQuery] = useState("");
  const [open, setOpen] = useState(false);
  const [active, setActive] = useState(0);
  const root = useRef<HTMLDivElement>(null);
  const input = useRef<HTMLInputElement>(null);
  const list = useRef<HTMLUListElement>(null);
  const listId = useId();

  const name = (c: Category) =>
    c.translations.find((x) => x.lang_code === lang)?.name ||
    c.translations.find((x) => x.lang_code === defaultLang)?.name ||
    c.translations[0]?.name ||
    `#${c.id}`;

  const selected = new Set(value);
  const chosen = categories.filter((c) => selected.has(c.id));
  const matches = useMemo(() => {
    const q = fold(query.trim());
    if (!q) return categories;
    return categories.filter((c) =>
      c.translations.some((t) => fold(t.name).includes(q)),
    );
  }, [categories, query]);

  useEffect(() => setActive(0), [query]);
  useEffect(() => {
    if (!open) return;
    const onDown = (e: MouseEvent) => {
      if (!root.current?.contains(e.target as Node)) setOpen(false);
    };
    document.addEventListener("mousedown", onDown);
    return () => document.removeEventListener("mousedown", onDown);
  }, [open]);
  useEffect(() => {
    list.current
      ?.querySelector<HTMLElement>(`[data-index="${active}"]`)
      ?.scrollIntoView({ block: "nearest" });
  }, [active, open]);

  function toggle(id: number) {
    onChange(selected.has(id) ? value.filter((x) => x !== id) : [...value, id]);
    input.current?.focus();
  }

  if (categories.length === 0)
    return (
      <p className="text-xs text-(--color-muted)">
        No categories yet. Add them on the Products page.
      </p>
    );

  return (
    <div ref={root} className="relative">
      <div
        className="flex flex-wrap items-center gap-1.5 min-h-10 rounded border border-(--color-border) bg-(--color-bg) px-2 py-1.5 cursor-text focus-within:ring-2 focus-within:ring-(--color-accent)"
        onMouseDown={(e) => {
          if (e.target === e.currentTarget) {
            e.preventDefault();
            input.current?.focus();
            setOpen(true);
          }
        }}
      >
        {chosen.map((c) => (
          <span
            key={c.id}
            className="inline-flex items-center gap-1 max-w-full rounded bg-(--color-bg-surface) border border-(--color-border) pl-2 pr-1 py-0.5 text-xs"
          >
            <span className="truncate">{name(c)}</span>
            <button
              type="button"
              aria-label={`Remove ${name(c)}`}
              onClick={() => toggle(c.id)}
              className="rounded px-1 text-(--color-muted) hover:text-(--color-destructive)"
            >
              ×
            </button>
          </span>
        ))}
        <input
          ref={input}
          type="text"
          role="combobox"
          aria-expanded={open}
          aria-controls={listId}
          aria-autocomplete="list"
          aria-activedescendant={
            open && matches[active] ? `${listId}-${matches[active].id}` : undefined
          }
          aria-label="Search categories"
          placeholder={chosen.length ? "Add more…" : "Search categories…"}
          value={query}
          onFocus={() => setOpen(true)}
          onChange={(e) => {
            setQuery(e.target.value);
            setOpen(true);
          }}
          onKeyDown={(e) => {
            if (e.key === "ArrowDown") {
              e.preventDefault();
              setOpen(true);
              setActive((i) => Math.min(i + 1, matches.length - 1));
            } else if (e.key === "ArrowUp") {
              e.preventDefault();
              setActive((i) => Math.max(i - 1, 0));
            } else if (e.key === "Enter") {
              // Never submit the product form from here.
              e.preventDefault();
              const c = matches[active];
              if (open && c) {
                toggle(c.id);
                setQuery("");
              }
            } else if (e.key === "Escape") {
              if (query) setQuery("");
              else setOpen(false);
            } else if (e.key === "Backspace" && query === "" && chosen.length) {
              toggle(chosen[chosen.length - 1].id);
            }
          }}
          className="flex-1 min-w-24 bg-transparent text-sm py-0.5 focus:outline-none"
        />
      </div>
      {open && (
        <ul
          ref={list}
          id={listId}
          role="listbox"
          aria-multiselectable="true"
          className="absolute z-30 mt-1 w-full max-h-64 overflow-y-auto rounded-lg border border-(--color-border) bg-(--color-bg-surface) shadow-lg py-1"
        >
          {matches.length === 0 && (
            <li className="px-3 py-2 text-sm text-(--color-muted)">
              No category matches “{query}”.
            </li>
          )}
          {matches.map((c, i) => {
            const on = selected.has(c.id);
            return (
              <li
                key={c.id}
                id={`${listId}-${c.id}`}
                data-index={i}
                role="option"
                aria-selected={on}
                onMouseDown={(e) => e.preventDefault()}
                onMouseEnter={() => setActive(i)}
                onClick={() => toggle(c.id)}
                className={`flex items-center gap-2 px-3 py-1.5 text-sm cursor-pointer ${
                  i === active ? "bg-(--color-accent)/10" : ""
                }`}
              >
                <span
                  aria-hidden="true"
                  className={`flex h-4 w-4 shrink-0 items-center justify-center rounded border text-[10px] ${
                    on
                      ? "bg-(--color-accent) border-(--color-accent) text-white"
                      : "border-(--color-border)"
                  }`}
                >
                  {on ? "✓" : ""}
                </span>
                <span className="truncate">{name(c)}</span>
              </li>
            );
          })}
        </ul>
      )}
      <p className="mt-1 text-xs text-(--color-muted)">
        {chosen.length === 0
          ? "Not in any category."
          : `${chosen.length} selected`}
      </p>
    </div>
  );
}

/** Lowercase without accents, so "cevlarnici" finds "čevlarnici". */
function fold(s: string) {
  return s.toLowerCase().normalize("NFD").replace(/\p{M}/gu, "");
}
