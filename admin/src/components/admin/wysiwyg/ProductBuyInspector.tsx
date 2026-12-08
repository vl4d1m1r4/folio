import { BLOCK_LABELS } from "../blockShared";
import { CustomClassSection, ElementIdSection } from "./InspectorShared";

interface ProductBuyInspectorProps {
  config: Record<string, unknown>;
  onConfigChange: (key: string, value: unknown) => void;
}

/** Inspector for product-buy: button style, quantity box, id and classes. */
export function ProductBuyInspector({
  config: c,
  onConfigChange,
}: ProductBuyInspectorProps) {
  const style = c.buttonStyle === "outline" ? "outline" : "primary";
  return (
    <div>
      <div className="px-4 py-3 border-b border-(--color-border) bg-(--color-bg-surface)">
        <p className="text-xs font-semibold uppercase tracking-wide text-(--color-muted)">
          {BLOCK_LABELS["product-buy"]}
        </p>
        <p className="text-xs text-(--color-muted) mt-1">
          Option buttons, quantity and "Add to cart" for this product. Shown
          on the site only while the shop is taking orders.
        </p>
      </div>

      <div className="px-4 py-3 border-b border-(--color-border) space-y-3">
        <div>
          <p className="text-xs font-medium text-(--color-muted) mb-1.5">
            Button style
          </p>
          <div className="flex gap-1">
            {(["primary", "outline"] as const).map((v) => (
              <button
                key={v}
                type="button"
                onClick={() => onConfigChange("buttonStyle", v)}
                className={`flex-1 px-2 py-1.5 text-xs rounded border ${
                  style === v
                    ? "bg-(--color-accent) text-white border-(--color-accent)"
                    : "border-(--color-border) text-(--color-muted) hover:text-(--color-text)"
                }`}
              >
                {v === "primary" ? "Filled" : "Outline"}
              </button>
            ))}
          </div>
        </div>
        <label className="flex items-center gap-2 cursor-pointer select-none">
          <input
            type="checkbox"
            checked={c.showQuantity !== false}
            onChange={(e) => onConfigChange("showQuantity", e.target.checked)}
            className="rounded"
          />
          <span className="text-sm font-medium">Show quantity box</span>
        </label>
      </div>

      <div className="px-4 border-b border-(--color-border)">
        <ElementIdSection config={c} onChange={onConfigChange} />
        <CustomClassSection config={c} onChange={onConfigChange} />
      </div>
    </div>
  );
}
