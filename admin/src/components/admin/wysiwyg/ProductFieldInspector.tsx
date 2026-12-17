import { TextInspector } from "./TextInspector";
import {
  CustomClassSection,
  ElementIdSection,
  CustomStyleSection,
  sLabel,
} from "./InspectorShared";
import { AnimationSection } from "./AnimationSection";
import { ArticleImageSettings, ExcerptExtras } from "./ArticleFieldInspector";
import { ContainerBlockEditor, BLOCK_LABELS } from "../blockShared";

export type ProductFieldType =
  | "product-image"
  | "product-title"
  | "product-price"
  | "product-excerpt"
  | "product-category"
  | "product-sku"
  | "product-duration"
  | "product-gallery"
  | "product-description";

export const PRODUCT_FIELD_TYPES: readonly ProductFieldType[] = [
  "product-image",
  "product-title",
  "product-price",
  "product-excerpt",
  "product-category",
  "product-sku",
  "product-duration",
  "product-gallery",
  "product-description",
];

interface ProductFieldInspectorProps {
  type: ProductFieldType;
  config: Record<string, unknown>;
  onConfigChange: (key: string, value: unknown) => void;
  themeColors?: Record<string, string>;
}

const BINDING_LABEL: Record<ProductFieldType, string> = {
  "product-image": "First Image",
  "product-title": "Title",
  "product-price": "Price",
  "product-excerpt": "Excerpt",
  "product-category": "Category",
  "product-sku": "SKU",
  "product-duration": "Duration",
  "product-gallery": "Images",
  "product-description": "Description",
};

const sel =
  "w-full px-2 py-1.5 border border-(--color-border) rounded text-sm bg-(--color-bg)";

/** Inspector for the product-bound field blocks (data comes from the product). */
export function ProductFieldInspector({
  type,
  config: c,
  onConfigChange,
  themeColors,
}: ProductFieldInspectorProps) {
  const binding = BINDING_LABEL[type];

  if (type === "product-image") {
    return (
      <ArticleImageSettings
        binding={binding}
        config={c}
        onConfigChange={onConfigChange}
        defaultRatio="1/1"
      />
    );
  }

  if (type === "product-gallery") {
    return <GallerySettings config={c} onConfigChange={onConfigChange} />;
  }

  if (type === "product-description") {
    return (
      <DescriptionSettings
        config={c}
        onConfigChange={onConfigChange}
        themeColors={themeColors}
      />
    );
  }

  // Text-like fields extend TextInspector, read-only like the article fields
  return (
    <>
      <TextInspector
        config={c}
        content=""
        onConfigChange={onConfigChange}
        onContentChange={() => {}}
        themeColors={themeColors}
        readOnly
        binding={binding}
      />
      {type === "product-excerpt" && (
        <ExcerptExtras config={c} onConfigChange={onConfigChange} />
      )}
      {type === "product-sku" && (
        <p className="border-t border-(--color-border) p-3 text-xs text-(--color-muted)">
          Hidden for products with options: the SKU then depends on the chosen
          variant.
        </p>
      )}
      {type === "product-duration" && (
        <p className="border-t border-(--color-border) p-3 text-xs text-(--color-muted)">
          The session length of a bookable product, as the "Duration" text on
          the Translations tab. Hidden for other products.
        </p>
      )}
    </>
  );
}

// ── Gallery: height, thumbnails, rounding ────────────────────────────────────

function GallerySettings({
  config: c,
  onConfigChange,
}: {
  config: Record<string, unknown>;
  onConfigChange: (key: string, value: unknown) => void;
}) {
  return (
    <div>
      <div className="px-4 py-3 border-b border-(--color-border) bg-(--color-bg-surface)">
        <span className="text-xs font-semibold uppercase tracking-wider text-(--color-muted)">
          {BLOCK_LABELS["product-gallery"]}
        </span>
        <p className="text-[11px] text-(--color-muted) mt-1">
          Shows all product images in a swipeable strip, with thumbnails.
        </p>
      </div>
      <div className="p-3 divide-y divide-(--color-border)">
        <div className="py-3">
          <p className={sLabel}>Height (px)</p>
          <input
            type="number"
            min={120}
            max={1200}
            value={(c.height as number) || 480}
            onChange={(e) => {
              const n = parseInt(e.target.value, 10);
              onConfigChange("height", Number.isFinite(n) && n > 0 ? n : 480);
            }}
            className={sel}
          />
        </div>
        <div className="py-3">
          <label className="flex items-center gap-2 text-sm cursor-pointer">
            <input
              type="checkbox"
              checked={c.thumbs !== false}
              onChange={(e) => onConfigChange("thumbs", e.target.checked)}
              className="h-4 w-4 accent-(--color-accent)"
            />
            Show thumbnails
          </label>
          <p className="text-xs text-(--color-muted) mt-1">
            Only shown when the product has more than one image.
          </p>
        </div>
        <div className="py-3">
          <p className={sLabel}>Rounded corners</p>
          <select
            value={(c.rounded as string) || "xl"}
            onChange={(e) => onConfigChange("rounded", e.target.value)}
            className={sel}
          >
            <option value="none">None</option>
            <option value="sm">Small</option>
            <option value="md">Medium</option>
            <option value="lg">Large</option>
            <option value="xl">Extra large</option>
            <option value="2xl">2× large</option>
            <option value="full">Full</option>
          </select>
        </div>
        <ElementIdSection config={c} onChange={onConfigChange} />
        <CustomClassSection config={c} onChange={onConfigChange} />
        <CustomStyleSection config={c} onChange={onConfigChange} />
      </div>
    </div>
  );
}

// ── Description: prose toggle + container layout (as the article body) ───────

function DescriptionSettings({
  config: c,
  onConfigChange,
  themeColors,
}: {
  config: Record<string, unknown>;
  onConfigChange: (key: string, value: unknown) => void;
  themeColors?: Record<string, string>;
}) {
  return (
    <div>
      <div className="px-4 py-3 border-b border-(--color-border) bg-(--color-bg-surface)">
        <p className="text-xs font-semibold uppercase tracking-wide text-(--color-muted)">
          {BLOCK_LABELS["product-description"]}
        </p>
        <p className="text-xs text-(--color-muted) mt-1">
          Displays the product's HTML description.
        </p>
      </div>
      <div className="px-4 py-3 border-b border-(--color-border)">
        <label className="flex items-center gap-2 cursor-pointer select-none">
          <input
            type="checkbox"
            checked={c.prose !== false}
            onChange={(e) => onConfigChange("prose", e.target.checked)}
            className="rounded"
          />
          <span className="text-sm font-medium">Apply prose styles</span>
        </label>
        <p className="text-xs text-(--color-muted) mt-1 ml-6">
          Adds typographic styling to headings, paragraphs, lists, etc.
        </p>
      </div>
      <div className="p-3 overflow-y-auto">
        <ContainerBlockEditor
          config={c}
          setConfig={onConfigChange}
          themeColors={themeColors}
        />
      </div>
      <AnimationSection config={c} onConfigChange={onConfigChange} />
    </div>
  );
}
