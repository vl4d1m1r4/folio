import { useEffect, useRef, useState } from "react";
import { adminApi } from "../../api/client";
import type { Product, StockRow } from "../../api/types";

/**
 * The products list's Stock cell: one line per variant the shop service
 * knows, each with a Track checkbox and an on-hand box, for quick counts.
 * A quantity saves on Enter or when the box loses focus; Enter also moves
 * to the next stock box in the table, Escape puts the saved value back.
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
  const many = rows.length > 1;
  return (
    <div className="space-y-1.5">
      {rows.map((row) => (
        <StockLine
          key={row.variant_id}
          row={row}
          label={many ? variantLabel(product, row.variant_id, lang) : null}
          onSaved={onSaved}
        />
      ))}
    </div>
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
}: {
  row: StockRow;
  label: string | null;
  onSaved: (row: StockRow) => void;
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
          <span className="text-xs text-(--color-muted) w-24 truncate" title={label}>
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
              if (commit()) focusNext(e.currentTarget);
            } else if (e.key === "Escape") {
              setDraft(saved);
              setStatus({ kind: "idle" });
            }
          }}
          className={`w-16 border rounded px-2 py-1 text-sm bg-(--color-bg) text-(--color-text) focus:outline-none focus:ring-2 focus:ring-(--color-accent) ${
            status.kind === "error"
              ? "border-(--color-destructive)"
              : "border-(--color-border)"
          }`}
        />
        <span className="text-xs text-(--color-muted) w-4" aria-live="polite">
          {status.kind === "saving" ? "…" : status.kind === "saved" ? "✓" : ""}
        </span>
      </div>
      {row.track_stock && row.reserved > 0 && (
        <p className="text-xs text-(--color-muted)">
          {row.reserved} reserved, {available} available
        </p>
      )}
      {status.kind === "error" && (
        <p role="alert" className="text-xs text-(--color-destructive)">
          {status.msg}
        </p>
      )}
    </div>
  );
}

/** Focuses the next stock box in document order, if any. */
function focusNext(from: HTMLInputElement) {
  const all = Array.from(
    document.querySelectorAll<HTMLInputElement>("input[data-stock-input]"),
  );
  const next = all[all.indexOf(from) + 1];
  if (next) {
    next.focus();
    next.select();
  } else {
    from.blur();
  }
}
