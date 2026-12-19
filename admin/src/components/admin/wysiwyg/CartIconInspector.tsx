import { BLOCK_LABELS } from "../blockShared";
import {
  ColorRow,
  CustomClassSection,
  ElementIdSection,
} from "./InspectorShared";

interface CartIconInspectorProps {
  config: Record<string, unknown>;
  onConfigChange: (key: string, value: unknown) => void;
  themeColors?: Record<string, string>;
}

const SIZES = [
  { v: "sm", label: "Small" },
  { v: "md", label: "Medium" },
  { v: "lg", label: "Large" },
] as const;

/** Inspector for cart-icon: size, colour, id and classes. */
export function CartIconInspector({
  config: c,
  onConfigChange,
  themeColors,
}: CartIconInspectorProps) {
  const size = c.size === "sm" || c.size === "lg" ? c.size : "md";
  return (
    <div>
      <div className="px-4 py-3 border-b border-(--color-border) bg-(--color-bg-surface)">
        <p className="text-xs font-semibold uppercase tracking-wide text-(--color-muted)">
          {BLOCK_LABELS["cart-icon"]}
        </p>
        <p className="text-xs text-(--color-muted) mt-1">
          Opens the cart drawer and shows the number of items. Shown on the
          site only while the shop is taking orders.
        </p>
      </div>

      <div className="px-4 py-3 border-b border-(--color-border) space-y-3">
        <div>
          <p className="text-xs font-medium text-(--color-muted) mb-1.5">
            Size
          </p>
          <div className="flex gap-1">
            {SIZES.map((s) => (
              <button
                key={s.v}
                type="button"
                onClick={() => onConfigChange("size", s.v)}
                className={`flex-1 px-2 py-1.5 text-xs rounded border ${
                  size === s.v
                    ? "bg-(--color-accent) text-white border-(--color-accent)"
                    : "border-(--color-border) text-(--color-muted) hover:text-(--color-text)"
                }`}
              >
                {s.label}
              </button>
            ))}
          </div>
        </div>
        <ColorRow
          label="Colour"
          value={(c.color as string | null) ?? null}
          placeholder="Inherit"
          onChange={(v) => onConfigChange("color", v)}
          themeColors={themeColors}
        />
      </div>

      <div className="px-4 border-b border-(--color-border)">
        <ElementIdSection config={c} onChange={onConfigChange} />
        <CustomClassSection config={c} onChange={onConfigChange} />
      </div>
    </div>
  );
}
