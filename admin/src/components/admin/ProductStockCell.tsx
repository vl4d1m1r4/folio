import { useEffect, useLayoutEffect, useRef, useState, type RefObject } from "react";
import { adminApi } from "../../api/client";
import type { Product, StockRow } from "../../api/types";

/**
 * The products list's Stock cell, always one line high.
 *
 * A product without options gets its Track checkbox and on-hand box right
 * in the cell. A product with variants gets a summary ("3 variants · 33 in
 * stock") that opens a panel with one line per variant. A quantity saves on
 * Enter or when the box loses focus; Enter also moves to the next stock box
 * (in the table, or in the panel), Escape puts the saved value back.
 * Typing a quantity for an untracked variant starts tracking it.
 */
export function ProductStockCell({
  product,
  rows,
  lang,
  onSaved,
}: {
  product: Product;
  /** This product's stock rows (missing: not synced to the shop yet). */
  rows: StockRow[];
  lang: string;
  onSaved: (row: StockRow) => void;
}) {
  if (rows.length === 0)
    return (
      <span
        className="text-xs text-(--color-muted)"
        title="The shop service doesn't have this product yet. Save it, or use Resync catalog in Shop settings."
      >
        —
      </span>
    );
  if (rows.length === 1)
    return <StockLine row={rows[0]} label={null} onSaved={onSaved} />;
  return (
    <VariantStock product={product} rows={rows} lang={lang} onSaved={onSaved} />
  );
}

/** The summary of a product's variants' stock and the panel it opens. */
function VariantStock({
  product,
  rows,
  lang,
  onSaved,
}: {
  product: Product;
  rows: StockRow[];
  lang: string;
  onSaved: (row: StockRow) => void;
}) {
  const [open, setOpen] = useState(false);
  const [pos, setPos] = useState<{ top: number; left: number } | null>(null);
  const button = useRef<HTMLButtonElement>(null);
  const panel = useRef<HTMLDivElement>(null);

  // The table clips overflow, so the panel is fixed to the viewport, under
  // the button (above it when there is no room below).
  function place() {
    const r = button.current?.getBoundingClientRect();
    if (!r) return;
    const h = panel.current?.offsetHeight ?? 0;
    const below = r.bottom + 4;
    const top =
      below + h > window.innerHeight - 8 && r.top - h - 4 > 8
        ? r.top - h - 4
        : below;
    const w = panel.current?.offsetWidth ?? 320;
    setPos({ top, left: Math.max(8, Math.min(r.left, window.innerWidth - w - 8)) });
  }
  useLayoutEffect(() => {
    if (!open) return;
    place();
    // Focus the first quantity box, ready for counting.
    panel.current?.querySelector<HTMLInputElement>("input[data-stock-input]")?.focus();
    // A box being typed in saves on blur: blur it before the panel goes.
    const close = () => {
      const a = document.activeElement;
      if (a instanceof HTMLElement && panel.current?.contains(a)) a.blur();
      setOpen(false);
    };
    const onDown = (e: MouseEvent) => {
      const t = e.target as Node;
      if (!panel.current?.contains(t) && !button.current?.contains(t)) close();
    };
    // Escape in a box first puts its saved value back (its own handler), so
    // closing here loses nothing.
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape") {
        close();
        button.current?.focus();
      }
    };
    document.addEventListener("mousedown", onDown);
    document.addEventListener("keydown", onKey);
    window.addEventListener("scroll", place, true);
    window.addEventListener("resize", place);
    return () => {
      document.removeEventListener("mousedown", onDown);
      document.removeEventListener("keydown", onKey);
      window.removeEventListener("scroll", place, true);
      window.removeEventListener("resize", place);
    };
  }, [open]);

  const s = summarize(rows);
  return (
    <>
      <button
        ref={button}
        type="button"
        aria-expanded={open}
        aria-haspopup="dialog"
        onClick={() => {
          if (open) {
            const a = document.activeElement;
            if (a instanceof HTMLElement && panel.current?.contains(a)) a.blur();
          }
          setOpen((o) => !o);
        }}
        title={s.title}
        className="inline-flex items-center gap-1.5 max-w-80 h-8 border border-(--color-border) rounded px-2 text-xs bg-(--color-bg) hover:border-(--color-accent) focus:outline-none focus:ring-2 focus:ring-(--color-accent)"
      >
        <span className="text-(--color-muted) shrink-0">{rows.length} variants</span>
        <span aria-hidden="true" className="text-(--color-muted)">·</span>
        <span className={`truncate ${s.tone}`}>{s.text}</span>
        <svg aria-hidden="true" viewBox="0 0 20 20" className="w-3 h-3 shrink-0 text-(--color-muted)" fill="currentColor">
          <path d="M5.5 7.5 10 12l4.5-4.5z" />
        </svg>
      </button>
      {open && (
        <div
          ref={panel}
          role="dialog"
          aria-label={`Stock: ${productTitle(product, lang)}`}
          style={{ top: pos?.top ?? -9999, left: pos?.left ?? -9999 }}
          className="fixed z-50 w-80 max-h-80 overflow-y-auto rounded-lg border border-(--color-border) bg-(--color-bg-surface) shadow-lg p-3"
        >
          <div className="flex items-center text-[11px] uppercase text-(--color-muted) mb-2">
            <span className="flex-1">Variant</span>
            <span className="w-[6.5rem]">Track · on hand</span>
          </div>
          <div className="space-y-1.5">
            {rows.map((row) => (
              <StockLine
                key={row.variant_id}
                row={row}
                label={variantLabel(product, row.variant_id, lang)}
                onSaved={onSaved}
                scope={panel}
              />
            ))}
          </div>
        </div>
      )}
    </>
  );
}

/** The summary text of a product's variants' stock. */
function summarize(rows: StockRow[]): { text: string; tone: string; title: string } {
  const tracked = rows.filter((r) => r.track_stock);
  const untracked = rows.length - tracked.length;
  const available = tracked.reduce((n, r) => n + Math.max(0, r.on_hand - r.reserved), 0);
  const soldOut = tracked.filter((r) => r.on_hand - r.reserved <= 0).length;
  if (tracked.length === 0)
    return { text: "Not tracked", tone: "text-(--color-muted)", title: "No variant's stock is tracked" };
  const parts = [`${available} in stock`];
  if (soldOut > 0) parts.push(`${soldOut} sold out`);
  if (untracked > 0) parts.push(`${untracked} not tracked`);
  const text = parts.join(" · ");
  return {
    text,
    tone:
      available === 0 && untracked === 0
        ? "text-(--color-destructive)"
        : soldOut > 0
          ? "text-amber-700"
          : "text-(--color-text)",
    title: text,
  };
}

function productTitle(product: Product, lang: string) {
  return (
    product.translations.find((t) => t.lang_code === lang)?.title ||
    product.translations[0]?.title ||
    `#${product.id}`
  );
}

/** "Red / L" from the variant's option values, else its SKU. */
function variantLabel(product: Product, variantId: number, lang: string) {
  const v = product.variants.find((x) => x.id === variantId);
  if (!v) return `#${variantId}`;
  const parts = v.value_keys.map((key, i) => {
    const val = product.options[i]?.values.find((x) => x.key === key);
    return val?.labels[lang] || Object.values(val?.labels ?? {})[0] || key;
  });
  return parts.filter(Boolean).join(" / ") || v.sku || `#${variantId}`;
}

type Status = { kind: "idle" | "saving" | "saved" } | { kind: "error"; msg: string };

function StockLine({
  row,
  label,
  onSaved,
  scope,
}: {
  row: StockRow;
  label: string | null;
  onSaved: (row: StockRow) => void;
  /** Where Enter looks for the next stock box (default: the page). */
  scope?: RefObject<HTMLElement | null>;
}) {
  const saved = row.track_stock ? String(row.on_hand) : "";
  const [draft, setDraft] = useState(saved);
  const [status, setStatus] = useState<Status>({ kind: "idle" });
  // The quantity being saved: Enter saves and moves focus, and the blur that
  // follows must not save it again.
  const sending = useRef<string | null>(null);
  // A refetch (or a save from elsewhere) replaces an untouched draft.
  useEffect(() => setDraft(saved), [saved]);

  async function save(track: boolean, onHand: number) {
    setStatus({ kind: "saving" });
    try {
      const res = await adminApi.shop.putStock(row.variant_id, {
        track_stock: track,
        on_hand: onHand,
      });
      onSaved({ ...row, ...res, product_id: row.product_id });
      setStatus({ kind: "saved" });
      setTimeout(
        () => setStatus((s) => (s.kind === "saved" ? { kind: "idle" } : s)),
        1500,
      );
    } catch (e) {
      setStatus({ kind: "error", msg: (e as Error).message });
    }
  }

  /** Saves the typed quantity; returns false when it isn't a valid one. */
  function commit(): boolean {
    const text = draft.trim();
    if (text === saved || text === sending.current) return true;
    if (text === "") {
      // Clearing a tracked count only resets the box: untracking is the
      // checkbox, so a slip of the keyboard can't stop tracking.
      setDraft(saved);
      return true;
    }
    const n = Number(text);
    if (!Number.isInteger(n) || n < 0) {
      setStatus({ kind: "error", msg: "Enter a whole number, 0 or more." });
      return false;
    }
    sending.current = text;
    void save(true, n).finally(() => (sending.current = null));
    return true;
  }

  const available = row.on_hand - row.reserved;
  return (
    <div>
      <div className="flex items-center gap-2">
        {label && (
          <span className="text-sm flex-1 min-w-0 truncate" title={label}>
            {label}
          </span>
        )}
        <label className="flex items-center gap-1 text-xs" title="Track stock">
          <input
            type="checkbox"
            aria-label={label ? `Track stock: ${label}` : "Track stock"}
            checked={row.track_stock}
            disabled={status.kind === "saving"}
            onChange={(e) => void save(e.target.checked, row.on_hand)}
            className="h-4 w-4 accent-(--color-accent)"
          />
        </label>
        <input
          type="text"
          inputMode="numeric"
          data-stock-input
          aria-label={label ? `On hand: ${label}` : "On hand"}
          value={draft}
          placeholder="—"
          title={
            row.track_stock
              ? "On hand"
              : "Not tracked: type a quantity to start tracking"
          }
          onChange={(e) => {
            setDraft(e.target.value.replace(/[^0-9]/g, ""));
            if (status.kind === "error") setStatus({ kind: "idle" });
          }}
          onBlur={() => commit()}
          onKeyDown={(e) => {
            if (e.key === "Enter") {
              e.preventDefault();
              if (commit()) focusNext(e.currentTarget, scope?.current ?? document);
            } else if (e.key === "Escape") {
              setDraft(saved);
              setStatus({ kind: "idle" });
            }
          }}
          className={`w-16 h-8 border rounded px-2 text-sm bg-(--color-bg) text-(--color-text) focus:outline-none focus:ring-2 focus:ring-(--color-accent) ${
            status.kind === "error"
              ? "border-(--color-destructive)"
              : "border-(--color-border)"
          }`}
        />
        <span className="text-xs text-(--color-muted) w-4" aria-live="polite">
          {status.kind === "saving" ? "…" : status.kind === "saved" ? "✓" : ""}
        </span>
        {row.track_stock && row.reserved > 0 && (
          <span
            className="text-xs text-(--color-muted) whitespace-nowrap"
            title={`${row.reserved} reserved by unshipped orders, ${available} available`}
          >
            {row.reserved} reserved
          </span>
        )}
      </div>
      {status.kind === "error" && (
        <p role="alert" className="text-xs text-(--color-destructive)">
          {status.msg}
        </p>
      )}
    </div>
  );
}

/** Focuses the next stock box in scope, in document order, if any. */
function focusNext(from: HTMLInputElement, scope: ParentNode) {
  const all = Array.from(
    scope.querySelectorAll<HTMLInputElement>("input[data-stock-input]"),
  );
  const next = all[all.indexOf(from) + 1];
  if (next) {
    next.focus();
    next.select();
  } else {
    from.blur();
  }
}
