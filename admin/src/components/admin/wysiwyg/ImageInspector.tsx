import { useState } from "react";
import { MediaPickerModal } from "../MediaPickerModal";
import {
  SpacingSection,
  CustomClassSection,
  ElementIdSection,
  CustomStyleSection,
} from "./InspectorShared";
import { AnimationSection } from "./AnimationSection";
import { LinkField } from "../LinkField";
import type { SharedFields } from "./blockText";
import { parseIntrinsicSize } from "./imageSize";

interface ImageInspectorProps {
  config: Record<string, unknown>;
  /** Language the link chip's title is shown in. */
  activeLang?: string;
  onConfigChange: (key: string, value: unknown) => void;
  /** Alt text and link: shared by every language unless one overrides them. */
  shared: SharedFields;
  themeColors?: Record<string, string>;
}

const sLabel =
  "text-[10px] font-semibold uppercase tracking-wider text-(--color-muted) mb-2";
const numInput =
  "flex items-center gap-1.5 border border-(--color-border) rounded bg-(--color-bg) px-2 h-8";

export function ImageInspector({
  config: c,
  activeLang,
  onConfigChange,
  shared,
}: ImageInspectorProps) {
  const [pickerOpen, setPickerOpen] = useState(false);
  const alt = shared.view("alt");
  const link = shared.view("linkUrl");

  return (
    <div>
      <div className="px-4 py-3 border-b border-(--color-border) bg-(--color-bg-surface)">
        <span className="text-xs font-semibold uppercase tracking-wider text-(--color-muted)">
          Image Settings
        </span>
      </div>

      <div className="p-3 divide-y divide-(--color-border)">
        {/* Source */}
        <div className="py-3">
          <p className={sLabel}>Image</p>
          {(c.src as string) && (
            <img
              src={c.src as string}
              alt=""
              className="w-full rounded border border-(--color-border) mb-2 object-cover"
              style={{ maxHeight: 120 }}
            />
          )}
          <div className="flex gap-2">
            <button
              type="button"
              onClick={() => setPickerOpen(true)}
              className="flex-1 px-3 py-1.5 text-xs border border-(--color-border) rounded hover:bg-(--color-bg-surface) transition-colors"
            >
              {c.src ? "Change image" : "Pick from library"}
            </button>
            {!!c.src && (
              <button
                type="button"
                onClick={() => onConfigChange("src", null)}
                className="px-2 py-1.5 text-xs text-(--color-destructive) border border-(--color-border) rounded hover:bg-(--color-bg-surface)"
              >
                Remove
              </button>
            )}
          </div>
        </div>

        {/* Alt text */}
        <div className="py-3">
          <p className={sLabel}>
            Alt Text
            {alt.hint && (
              <span className="ml-1 normal-case tracking-normal font-normal">
                {alt.hint}
              </span>
            )}
          </p>
          <input
            type="text"
            value={alt.value}
            onChange={(e) => shared.onChange("alt", e.target.value)}
            placeholder={alt.placeholder ?? "Describe the image…"}
            className="w-full px-2 py-1.5 border border-(--color-border) rounded text-sm bg-(--color-bg) focus:outline-none focus:ring-2 focus:ring-(--color-accent)"
          />
        </div>

        {/* Link */}
        <div className="py-3">
          <p className={sLabel}>
            Link (optional)
            {link.hint && (
              <span className="ml-1 normal-case tracking-normal font-normal">
                {link.hint}
              </span>
            )}
          </p>
          <LinkField
            value={link.value}
            onChange={(v) => shared.onChange("linkUrl", v)}
            placeholder={link.placeholder ?? "https://… or pick a page"}
            lang={activeLang}
            aria-label="Image link"
          />
          <p className="text-[11px] text-(--color-muted) mt-1">
            Makes the picture a link, named by its alt text.
          </p>
        </div>

        {/* Sizing */}
        <div className="py-3">
          <p className={sLabel}>Sizing</p>
          <div className="grid grid-cols-2 gap-2">
            <div>
              <label className="block text-[11px] text-(--color-muted) mb-1">
                Width
              </label>
              <select
                value={(c.width as string) ?? "w-full"}
                onChange={(e) => onConfigChange("width", e.target.value)}
                className="w-full px-2 py-1.5 border border-(--color-border) rounded text-sm bg-(--color-bg)"
              >
                <option value="w-full">Fill (100%)</option>
                <option value="w-1/2">Half (50%)</option>
                <option value="w-1/3">Third (33%)</option>
                <option value="w-auto">Auto</option>
              </select>
            </div>
            <div>
              <label className="block text-[11px] text-(--color-muted) mb-1">
                Height
              </label>
              <select
                value={(c.height as string) ?? "h-auto"}
                onChange={(e) => onConfigChange("height", e.target.value)}
                className="w-full px-2 py-1.5 border border-(--color-border) rounded text-sm bg-(--color-bg)"
              >
                <option value="h-auto">Auto</option>
                <option value="h-32">128px</option>
                <option value="h-48">192px</option>
                <option value="h-64">256px</option>
                <option value="h-80">320px</option>
                <option value="h-96">384px</option>
                <option value="h-screen">Full screen</option>
              </select>
            </div>
          </div>
        </div>

        {/* Intrinsic size */}
        <div className="py-3">
          <p className={sLabel}>Intrinsic Size</p>
          <div className="grid grid-cols-2 gap-2">
            {(
              [
                ["imgWidth", "Width (px)"],
                ["imgHeight", "Height (px)"],
              ] as const
            ).map(([key, label]) => (
              <div key={key}>
                <label className="block text-[11px] text-(--color-muted) mb-1">
                  {label}
                </label>
                <div className={numInput}>
                  <input
                    type="number"
                    min={1}
                    step={1}
                    value={typeof c[key] === "number" ? (c[key] as number) : ""}
                    onChange={(e) =>
                      onConfigChange(key, parseIntrinsicSize(e.target.value))
                    }
                    className="flex-1 min-w-0 bg-transparent border-none text-sm outline-none"
                  />
                </div>
              </div>
            ))}
          </div>
          <p className="text-[11px] text-(--color-muted) mt-1">
            Intrinsic size; reserves space while the image loads.
          </p>
        </div>

        {/* Object fit */}
        <div className="py-3">
          <p className={sLabel}>Object Fit</p>
          <select
            value={(c.objectFit as string) ?? "cover"}
            onChange={(e) => onConfigChange("objectFit", e.target.value)}
            className="w-full px-2 py-1.5 border border-(--color-border) rounded text-sm bg-(--color-bg)"
          >
            <option value="cover">Cover</option>
            <option value="contain">Contain</option>
            <option value="fill">Fill</option>
            <option value="none">None</option>
          </select>
        </div>

        {/* Border radius */}
        <div className="py-3">
          <p className={sLabel}>Border Radius</p>
          <div className={numInput}>
            <input
              type="number"
              min={0}
              max={200}
              value={(c.borderRadius as number) ?? 0}
              onChange={(e) =>
                onConfigChange("borderRadius", Number(e.target.value))
              }
              className="flex-1 min-w-0 bg-transparent border-none text-sm outline-none"
            />
            <span className="text-xs text-(--color-muted) shrink-0">px</span>
          </div>
        </div>

        {/* Spacing */}
        <SpacingSection config={c} onChange={onConfigChange} />

        {/* Element ID */}
        <ElementIdSection config={c} onChange={onConfigChange} />
        <CustomClassSection config={c} onChange={onConfigChange} />

        {/* Custom Style */}
        <CustomStyleSection config={c} onChange={onConfigChange} />
      </div>

      <AnimationSection config={c} onConfigChange={onConfigChange} />

      {pickerOpen && (
        <MediaPickerModal
          mode="image"
          onSelect={(file) => {
            onConfigChange("src", `/uploads/${file.filename}`);
            setPickerOpen(false);
          }}
          onClose={() => setPickerOpen(false)}
        />
      )}
    </div>
  );
}
