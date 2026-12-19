import { useEffect, useState, type MutableRefObject } from "react";
import type {
  Language,
  ProductOption,
  ProductVariant,
  StockRow,
} from "../../api/types";
import { parsePriceInput, priceToInput, VAT_OPTIONS } from "../../utils/price";
import { randomId } from "../../utils/randomId";

interface Props {
  languages: Language[];
  activeLang: string;
  defaultVatBp: number;
  options: ProductOption[];
  variants: ProductVariant[];
  onChange: (options: ProductOption[], variants: ProductVariant[]) => void;
  /** Filled with a message per price input whose text cannot be parsed. */
  invalidRef: MutableRefObject<Map<string, string>>;
  /** The stock column; only passed when the shop service (commerce) is on. */
  stock?: StockColumn;
}

export interface StockEdit {
  track_stock: boolean;
  on_hand: number;
}

export interface StockColumn {
  /** Stock from the shop service by variant id; missing ids read as untracked. */
  rows: Record<number, StockRow>;
  /** Unsaved changes by variant id. */
  edits: Record<number, StockEdit>;
  /** The last save error by variant id. */
  errors: Record<number, string>;
  /** Set when the stock could not be loaded. */
  loadError: string | null;
  loading: boolean;
  onChange: (variantId: number, edit: StockEdit) => void;
}

function StockCell({ id, stock }: { id: number; stock: StockColumn }) {
  if (id === 0)
    return (
      <span className="text-xs text-(--color-muted)">
        Save the product first
      </span>
    );
  if (stock.loadError)
    return (
      <span className="text-xs text-(--color-destructive)" title={stock.loadError}>
        Stock unavailable
      </span>
    );
  if (stock.loading)
    return <span className="text-xs text-(--color-muted)">…</span>;
  const row = stock.rows[id];
  const cur: StockEdit = stock.edits[id] ?? {
    track_stock: row?.track_stock ?? false,
    on_hand: row?.on_hand ?? 0,
  };
  const reserved = row?.reserved ?? 0;
  const error = stock.errors[id];
  return (
    <div className="space-y-1">
      <div className="flex items-center gap-2">
        <label className="flex items-center gap-1 text-xs">
          <input
            type="checkbox"
            aria-label="Track stock"
            checked={cur.track_stock}
            onChange={(e) =>
              stock.onChange(id, { ...cur, track_stock: e.target.checked })
            }
            className="h-4 w-4 accent-(--color-accent)"
          />
          Track
        </label>
        <input
          type="number"
          min={0}
          step={1}
          aria-label="On hand"
          value={cur.on_hand}
          disabled={!cur.track_stock}
          onChange={(e) =>
            stock.onChange(id, {
              ...cur,
              on_hand: Math.max(0, Math.trunc(Number(e.target.value)) || 0),
            })
          }
          className={`${inputCls} w-20 disabled:opacity-50`}
        />
      </div>
      {reserved > 0 && (
        <p className="text-xs text-(--color-muted)">Reserved: {reserved}</p>
      )}
      {error && (
        <p role="alert" className="text-xs text-(--color-destructive)">
          {error}
        </p>
      )}
    </div>
  );
}

const inputCls =
  "border border-(--color-border) rounded px-2 py-1.5 text-sm bg-(--color-bg) text-(--color-text) focus:outline-none focus:ring-2 focus:ring-(--color-accent)";

/** Cartesian product of the options' value keys, in option order. */
function combinations(options: ProductOption[]): string[][] {
  const usable = options.filter((o) => o.values.length > 0);
  return usable.reduce<string[][]>(
    (acc, o) => acc.flatMap((combo) => o.values.map((v) => [...combo, v.key])),
    [[]],
  );
}

/**
 * Rebuilds the variant rows for the given options: one row per combination.
 * Existing rows (id, SKU, prices, VAT, enabled) are carried over so their ids
 * survive structure changes (stage 2 keys stock and carts by variant id):
 *  1. a row whose keys equal a combination keeps it;
 *  2. an option was added: a row moves to the first free combination that
 *     contains all its keys;
 *  3. an option was removed: a row moves to the first free combination whose
 *     keys are all among its keys (with no options left, the first row by
 *     sort becomes the single variant).
 * Rows are matched in sort order, so the first wins. Combinations left over
 * are new rows: disabled, no SKU, no price, so they can't go live at 0.
 */
export function syncVariants(
  options: ProductOption[],
  existing: ProductVariant[],
  defaultVatBp: number,
): ProductVariant[] {
  const combos = combinations(options);
  const contains = (outer: string[], inner: string[]) =>
    inner.every((k) => outer.includes(k));
  const sameSet = (a: string[], b: string[]) =>
    a.length === b.length && contains(a, b);

  const rows = [...existing].sort((a, b) => a.sort - b.sort || a.id - b.id);
  const assigned: (ProductVariant | undefined)[] = combos.map(() => undefined);
  const used = new Set<ProductVariant>();
  const place = (match: (v: ProductVariant, keys: string[]) => boolean) => {
    for (const v of rows) {
      if (used.has(v)) continue;
      const i = combos.findIndex((keys, j) => !assigned[j] && match(v, keys));
      if (i >= 0) {
        assigned[i] = v;
        used.add(v);
      }
    }
  };
  place((v, keys) => sameSet(v.value_keys, keys));
  place((v, keys) => contains(keys, v.value_keys));
  place((v, keys) => contains(v.value_keys, keys));

  return combos.map((keys, i) => {
    const found = assigned[i];
    return found
      ? { ...found, value_keys: keys, sort: i }
      : {
          id: 0,
          sku: "",
          price_minor: 0,
          sale_price_minor: null,
          vat_rate_bp: defaultVatBp,
          enabled: false,
          sort: i,
          value_keys: keys,
        };
  });
}

export function PriceInput({
  value,
  optional,
  onChange,
  label,
  onValidity,
}: {
  value: number | null;
  optional?: boolean;
  onChange: (minor: number | null) => void;
  label: string;
  onValidity: (invalid: boolean) => void;
}) {
  const [text, setText] = useState(value === null ? "" : priceToInput(value));
  const parsed = parsePriceInput(text);
  const invalid = text.trim() !== "" && parsed === null;
  useEffect(() => {
    onValidity(invalid);
    return () => onValidity(false);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [invalid]);
  return (
    <input
      type="text"
      inputMode="decimal"
      aria-label={label}
      value={text}
      placeholder={optional ? "—" : "0"}
      onChange={(e) => {
        const t = e.target.value;
        setText(t);
        if (t.trim() === "") {
          if (optional) onChange(null);
          else onChange(0);
          return;
        }
        const p = parsePriceInput(t);
        if (p !== null) onChange(p);
      }}
      className={`${inputCls} w-28 ${invalid ? "border-red-500" : ""}`}
    />
  );
}

export function ProductVariantsEditor({
  languages,
  activeLang,
  defaultVatBp,
  options,
  variants,
  onChange,
  invalidRef,
  stock,
}: Props) {
  const defaultLang =
    languages.find((l) => l.default)?.code ?? languages[0]?.code ?? "en";

  function apply(nextOptions: ProductOption[]) {
    const normalized = nextOptions.map((o, i) => ({
      ...o,
      sort: i,
      values: o.values.map((v, j) => ({ ...v, sort: j })),
    }));
    onChange(normalized, syncVariants(normalized, variants, defaultVatBp));
  }

  function updateOption(i: number, patch: Partial<ProductOption>) {
    apply(options.map((o, j) => (j === i ? { ...o, ...patch } : o)));
  }

  function addOption() {
    apply([
      ...options,
      { key: randomId(36), sort: options.length, names: {}, values: [] },
    ]);
  }

  function addValue(i: number) {
    const o = options[i];
    updateOption(i, {
      values: [
        ...o.values,
        { key: randomId(36), sort: o.values.length, labels: {} },
      ],
    });
  }

  function setValueLabel(i: number, j: number, label: string) {
    const o = options[i];
    updateOption(i, {
      values: o.values.map((v, k) =>
        k === j ? { ...v, labels: { ...v.labels, [activeLang]: label } } : v,
      ),
    });
  }

  function removeValue(i: number, j: number) {
    const o = options[i];
    updateOption(i, { values: o.values.filter((_, k) => k !== j) });
  }

  const setInvalid = (id: string, msg: string) => (invalid: boolean) => {
    if (invalid) invalidRef.current.set(id, msg);
    else invalidRef.current.delete(id);
  };

  function updateVariant(index: number, patch: Partial<ProductVariant>) {
    onChange(
      options,
      variants.map((v, i) => (i === index ? { ...v, ...patch } : v)),
    );
  }

  const valueLabel = (key: string): string => {
    for (const o of options) {
      const v = o.values.find((x) => x.key === key);
      if (v) return v.labels[activeLang] || v.labels[defaultLang] || "…";
    }
    return key;
  };

  return (
    <div className="space-y-6">
      <div className="space-y-4">
        <div className="flex items-center justify-between">
          <h2 className="text-sm font-semibold text-(--color-text)">
            Options ({activeLang.toUpperCase()})
          </h2>
          <button
            type="button"
            onClick={addOption}
            className="text-sm text-accent hover:underline"
          >
            + Add option
          </button>
        </div>
        {options.length === 0 && (
          <p className="text-xs text-(--color-muted)">
            No options: the product has a single variant. Add an option such as
            Size to sell several variants.
          </p>
        )}
        {options.map((o, i) => (
          <div
            key={o.key}
            className="border border-(--color-border) rounded p-3 space-y-2"
          >
            <div className="flex gap-2 items-center">
              <input
                type="text"
                aria-label="Option name"
                value={o.names[activeLang] ?? ""}
                onChange={(e) =>
                  updateOption(i, {
                    names: { ...o.names, [activeLang]: e.target.value },
                  })
                }
                placeholder="Option name (e.g. Size)"
                className={`${inputCls} flex-1`}
              />
              <button
                type="button"
                onClick={() => apply(options.filter((_, j) => j !== i))}
                className="text-red-600 hover:text-red-800 text-sm"
              >
                Remove option
              </button>
            </div>
            <div className="flex flex-wrap gap-2 items-center">
              {o.values.map((v, j) => (
                <span key={v.key} className="flex items-center gap-1">
                  <input
                    type="text"
                    aria-label="Option value"
                    value={v.labels[activeLang] ?? ""}
                    onChange={(e) => setValueLabel(i, j, e.target.value)}
                    placeholder="Value"
                    className={`${inputCls} w-28`}
                  />
                  <button
                    type="button"
                    onClick={() => removeValue(i, j)}
                    aria-label="Remove value"
                    className="text-(--color-muted) hover:text-red-600"
                  >
                    ×
                  </button>
                </span>
              ))}
              <button
                type="button"
                onClick={() => addValue(i)}
                className="text-sm text-accent hover:underline"
              >
                + Add value
              </button>
            </div>
          </div>
        ))}
      </div>

      <div>
        <h2 className="text-sm font-semibold text-(--color-text) mb-2">
          Variants
        </h2>
        <div className="overflow-x-auto border border-(--color-border) rounded">
          <table className="min-w-full text-sm">
            <thead className="bg-(--color-bg) text-xs uppercase text-(--color-muted)">
              <tr>
                {[
                  "Combination",
                  "SKU",
                  "Price",
                  "Sale price",
                  "VAT",
                  "On",
                  ...(stock ? ["Stock"] : []),
                ].map((h) => (
                    <th key={h} className="px-3 py-2 text-left font-medium">
                      {h}
                    </th>
                ))}
              </tr>
            </thead>
            <tbody className="divide-y divide-(--color-border)">
              {variants.map((v, i) => (
                <tr key={v.value_keys.join("|") || "single"}>
                  <td className="px-3 py-2">
                    {v.value_keys.length
                      ? v.value_keys.map(valueLabel).join(" / ")
                      : "Default"}
                  </td>
                  <td className="px-3 py-2">
                    <input
                      type="text"
                      aria-label="SKU"
                      value={v.sku}
                      onChange={(e) =>
                        updateVariant(i, { sku: e.target.value })
                      }
                      className={`${inputCls} w-32 font-mono`}
                    />
                  </td>
                  <td className="px-3 py-2">
                    <PriceInput
                      label="Price"
                      onValidity={setInvalid(
                        `${v.value_keys.join("|")}|price`,
                        `Invalid price for variant "${v.sku || (v.value_keys.length ? v.value_keys.map(valueLabel).join(" / ") : "Default")}"`,
                      )}
                      // A new row shows an empty price (placeholder 0) until set.
                      value={
                        v.id === 0 && v.price_minor === 0 ? null : v.price_minor
                      }
                      onChange={(m) =>
                        updateVariant(i, { price_minor: m ?? 0 })
                      }
                    />
                  </td>
                  <td className="px-3 py-2">
                    <PriceInput
                      label="Sale price"
                      onValidity={setInvalid(
                        `${v.value_keys.join("|")}|sale`,
                        `Invalid sale price for variant "${v.sku || (v.value_keys.length ? v.value_keys.map(valueLabel).join(" / ") : "Default")}"`,
                      )}
                      optional
                      value={v.sale_price_minor}
                      onChange={(m) =>
                        updateVariant(i, { sale_price_minor: m })
                      }
                    />
                  </td>
                  <td className="px-3 py-2">
                    <select
                      aria-label="VAT"
                      value={v.vat_rate_bp}
                      onChange={(e) =>
                        updateVariant(i, {
                          vat_rate_bp: Number(e.target.value),
                        })
                      }
                      className={inputCls}
                    >
                      {VAT_OPTIONS.map((o) => (
                        <option key={o.bp} value={o.bp}>
                          {o.label}
                        </option>
                      ))}
                    </select>
                  </td>
                  <td className="px-3 py-2">
                    <input
                      type="checkbox"
                      aria-label="Enabled"
                      checked={v.enabled}
                      onChange={(e) =>
                        updateVariant(i, { enabled: e.target.checked })
                      }
                      className="h-4 w-4 accent-(--color-accent)"
                    />
                  </td>
                  {stock && (
                    <td className="px-3 py-2">
                      <StockCell id={v.id} stock={stock} />
                    </td>
                  )}
                </tr>
              ))}
            </tbody>
          </table>
        </div>
        <p className="text-xs text-(--color-muted) mt-1">
          Prices accept 1.200, 1200,50 or 1200.50. Leave sale price empty when
          not on sale.
        </p>
      </div>
    </div>
  );
}
