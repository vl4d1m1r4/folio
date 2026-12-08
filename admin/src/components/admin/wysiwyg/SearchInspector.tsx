import { BLOCK_LABELS } from "../blockShared";
import { CustomClassSection, ElementIdSection } from "./InspectorShared";

interface SearchInspectorProps {
  config: Record<string, unknown>;
  onConfigChange: (key: string, value: unknown) => void;
}

const SIZES = [
  { v: "sm", label: "Narrow" },
  { v: "md", label: "Medium" },
  { v: "lg", label: "Wide" },
] as const;

/** Inspector for search: box width, id and classes. */
export function SearchInspector({
  config: c,
  onConfigChange,
}: SearchInspectorProps) {
  const size = c.size === "sm" || c.size === "lg" ? c.size : "md";
  return (
    <div>
      <div className="px-4 py-3 border-b border-(--color-border) bg-(--color-bg-surface)">
        <p className="text-xs font-semibold uppercase tracking-wide text-(--color-muted)">
          {BLOCK_LABELS.search}
        </p>
        <p className="text-xs text-(--color-muted) mt-1">
          Searches the products as visitors type and shows the best matches
          in a dropdown. Enter opens the search page with all results. The
          texts are in Settings → Translations → Product search.
        </p>
      </div>

      <div className="px-4 py-3 border-b border-(--color-border)">
        <p className="text-xs font-medium text-(--color-muted) mb-1.5">
          Width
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

      <div className="px-4 border-b border-(--color-border)">
        <ElementIdSection config={c} onChange={onConfigChange} />
        <CustomClassSection config={c} onChange={onConfigChange} />
      </div>
    </div>
  );
}
