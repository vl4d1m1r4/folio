import type {
  HomeBlock,
  PageBlock,
  NavLink,
  SocialLink,
  BlockType,
} from "../../../api/types";
import { useRef, useState } from "react";
import { BLOCK_LABELS } from "../blockShared";
import { SavePatternForm } from "./SavePatternForm";
import { ContainerInspector } from "./ContainerInspector";
import { sharedFieldView, translatedField, usesTranslations } from "./blockText";
import type { SharedFields } from "./blockText";
import { SlideshowInspector } from "./SlideshowInspector";
import { TextInspector } from "./TextInspector";
import { ImageInspector } from "./ImageInspector";
import { ButtonInspector } from "./ButtonInspector";
import { TemplateInspector } from "./TemplateInspector";
import { ArticlesInspector } from "./ArticlesInspector";
import { ArticleFieldInspector } from "./ArticleFieldInspector";
import { ArticleCardInspector } from "./ArticleCardInspector";
import { ArticleBodyInspector } from "./ArticleBodyInspector";
import { ContactFormInspector } from "./ContactFormInspector";
import {
  ProductFieldInspector,
  PRODUCT_FIELD_TYPES,
  type ProductFieldType,
} from "./ProductFieldInspector";
import {
  ProductGridInspector,
  ProductCardInspector,
} from "./ProductGridInspector";
import { ProductBuyInspector } from "./ProductBuyInspector";
import { BookingInspector } from "./BookingInspector";
import { CartIconInspector } from "./CartIconInspector";
import { SearchInspector } from "./SearchInspector";

interface InspectorPanelProps {
  block: HomeBlock | PageBlock | null;
  mode: "home" | "page" | "article" | "product";
  activeLang: string;
  onConfigChange: (id: string, key: string, value: unknown) => void;
  onTransChange: (id: string, key: string, value: string) => void;
  /** Sets a link or alt text: shared value or per-language override. */
  onSharedChange: (id: string, key: string, value: string) => void;
  defaultLang: string;
  langLabels: Record<string, string>;
  themeColors?: Record<string, string>;
  navSnapshot?: NavLink[];
  footerSnapshot?: NavLink[];
  socialSnapshot?: SocialLink[];
  onRename: (id: string, name: string) => void;
  onSavePattern: (block: HomeBlock | PageBlock, name: string) => Promise<void>;
  onAddChild?: (
    parentId: string,
    type: BlockType,
    opts?: { prepend?: boolean; keepParentSelected?: boolean },
  ) => void;
}

export function InspectorPanel({
  block,
  mode,
  activeLang,
  onConfigChange,
  onTransChange,
  onSharedChange,
  defaultLang,
  langLabels,
  themeColors,
  navSnapshot,
  footerSnapshot,
  socialSnapshot,
  onAddChild,
  onRename,
  onSavePattern,
}: InspectorPanelProps) {
  if (!block) {
    return (
      <div className="w-80 shrink-0 bg-(--color-bg) border-l border-(--color-border) flex flex-col">
        <div className="px-4 py-3 border-b border-(--color-border) bg-(--color-bg-surface)">
          <span className="text-xs font-semibold uppercase tracking-wider text-(--color-muted)">
            Inspector
          </span>
        </div>
        <div className="flex-1 flex flex-col items-center justify-center gap-3 p-6 text-center">
          <svg
            viewBox="0 0 24 24"
            width={36}
            height={36}
            fill="none"
            stroke="currentColor"
            strokeWidth="1.5"
            className="text-(--color-muted) opacity-40"
          >
            <path d="M15 3h6v6M9 21H3v-6M21 3l-7 7M3 21l7-7" />
          </svg>
          <p className="text-sm text-(--color-muted)">
            Select an element on the canvas to edit its properties.
          </p>
        </div>
      </div>
    );
  }

  const typeLabel = BLOCK_LABELS[block.type as BlockType] ?? block.type;
  const cfgChange = (key: string, value: unknown) =>
    onConfigChange(block.id, key, value);
  const transChange = (key: string, value: string) =>
    onTransChange(block.id, key, value);
  // Links and alt texts: shared by every language unless a language
  // overrides them.
  const shared: SharedFields = {
    view: (key: string) =>
      sharedFieldView(block as HomeBlock, mode, activeLang, defaultLang, key, langLabels),
    onChange: (key: string, value: string) => onSharedChange(block.id, key, value),
  };

  // Text content lives in translations (home/article) or config (page)
  const textContent =
    block.type === "text"
      ? ((translatedField(block as HomeBlock, mode, activeLang, "content") as
          | string
          | undefined) ?? "")
      : "";

  const handleTextContentChange = (html: string) => {
    if (usesTranslations(mode)) {
      onTransChange(block.id, "content", html);
    } else {
      onConfigChange(block.id, "content", html);
    }
  };

  return (
    <div className="w-80 shrink-0 bg-(--color-bg) border-l border-(--color-border) flex flex-col overflow-hidden">
      <div className="shrink-0 px-4 py-3 border-b border-(--color-border) bg-(--color-bg-surface)">
        <span className="text-xs font-semibold uppercase tracking-wider text-(--color-muted) block truncate">
          {block.name || typeLabel}
        </span>
      </div>
      <div className="flex-1 overflow-y-auto">
        <NameField
          key={block.id}
          name={block.name ?? ""}
          placeholder={typeLabel}
          onCommit={(n) => onRename(block.id, n)}
        />
        {block.type === "container" && (
          <ContainerInspector
            config={block.config}
            onConfigChange={cfgChange}
            themeColors={themeColors}
          />
        )}

        {block.type === "slideshow" && (
          <SlideshowInspector
            config={block.config}
            onConfigChange={cfgChange}
          />
        )}

        {block.type === "text" && (
          <TextInspector
            config={block.config}
            content={textContent}
            onConfigChange={cfgChange}
            onContentChange={handleTextContentChange}
            themeColors={themeColors}
          />
        )}

        {block.type === "image" && (
          <ImageInspector
            config={block.config}
            activeLang={activeLang}
            onConfigChange={cfgChange}
            shared={shared}
            themeColors={themeColors}
          />
        )}

        {block.type === "button" && (
          <ButtonInspector
            config={block.config}
            translations={(block as HomeBlock).translations}
            mode={mode}
            activeLang={activeLang}
            onConfigChange={cfgChange}
            onTransChange={transChange}
            shared={shared}
            themeColors={themeColors}
          />
        )}

        {block.type === "contact-form" && (
          <ContactFormInspector
            block={block}
            mode={mode}
            activeLang={activeLang}
            onConfigChange={cfgChange}
            onTransChange={transChange}
          />
        )}

        {block.type === "article-grid" && (
          <ArticlesInspector
            config={block.config}
            onConfigChange={cfgChange}
            themeColors={themeColors}
          />
        )}

        {block.type === "article-card" && (
          <ArticleCardInspector
            blockId={block.id}
            config={block.config}
            children={block.children as Array<{ type: string }> | undefined}
            onConfigChange={cfgChange}
            themeColors={themeColors}
            onAddField={
              onAddChild
                ? (type: BlockType) =>
                    onAddChild(block.id, type, { keepParentSelected: true })
                : undefined
            }
          />
        )}

        {(
          [
            "article-image",
            "article-title",
            "article-excerpt",
            "article-date",
            "article-tag",
          ] as string[]
        ).includes(block.type) && (
          <ArticleFieldInspector
            type={
              block.type as
                | "article-image"
                | "article-title"
                | "article-excerpt"
                | "article-date"
                | "article-tag"
            }
            config={block.config}
            onConfigChange={cfgChange}
            themeColors={themeColors}
          />
        )}

        {block.type === "article-body" && (
          <ArticleBodyInspector
            blockId={block.id}
            config={block.config}
            onConfigChange={cfgChange}
            themeColors={themeColors}
          />
        )}

        {block.type === "product-grid" && (
          <ProductGridInspector
            config={block.config}
            onConfigChange={cfgChange}
            themeColors={themeColors}
          />
        )}

        {block.type === "product-card" && (
          <ProductCardInspector
            config={block.config}
            children={block.children as Array<{ type: string }> | undefined}
            onConfigChange={cfgChange}
            themeColors={themeColors}
            onAddField={
              onAddChild
                ? (type: BlockType) =>
                    onAddChild(block.id, type, { keepParentSelected: true })
                : undefined
            }
          />
        )}

        {(PRODUCT_FIELD_TYPES as readonly string[]).includes(block.type) && (
          <ProductFieldInspector
            type={block.type as ProductFieldType}
            config={block.config}
            onConfigChange={cfgChange}
            themeColors={themeColors}
          />
        )}

        {block.type === "product-buy" && (
          <ProductBuyInspector
            config={block.config}
            onConfigChange={cfgChange}
          />
        )}

        {block.type === "booking" && (
          <BookingInspector
            config={block.config}
            onConfigChange={cfgChange}
          />
        )}

        {block.type === "cart-icon" && (
          <CartIconInspector
            config={block.config}
            onConfigChange={cfgChange}
            themeColors={themeColors}
          />
        )}

        {block.type === "search" && (
          <SearchInspector config={block.config} onConfigChange={cfgChange} />
        )}

        {![
          ...PRODUCT_FIELD_TYPES,
          "product-buy",
          "booking",
          "cart-icon",
          "search",
          "product-grid",
          "product-card",
          "container",
          "slideshow",
          "text",
          "image",
          "button",
          "contact-form",
          "article-grid",
          "article-card",
          "article-image",
          "article-title",
          "article-excerpt",
          "article-date",
          "article-tag",
          "article-body",
        ].includes(block.type) && (
          <TemplateInspector
            block={block}
            mode={mode}
            activeLang={activeLang}
            onConfigChange={cfgChange}
            onTransChange={transChange}
            shared={shared}
            themeColors={themeColors}
            navSnapshot={navSnapshot}
            footerSnapshot={footerSnapshot}
            socialSnapshot={socialSnapshot}
          />
        )}
      </div>

      <SavePatternSection
        key={block.id}
        defaultName={block.name || typeLabel}
        onSave={(name) => onSavePattern(block, name)}
      />

      {/* Block ID footer (for debugging / element ID feature) */}
      <div className="shrink-0 px-4 py-2 border-t border-(--color-border) bg-(--color-bg-surface)">
        <p className="text-[10px] text-(--color-muted) font-mono truncate">
          id: {block.id}
        </p>
      </div>
    </div>
  );
}

/** "Save as pattern" button that opens the inline name prompt. */
function SavePatternSection({
  defaultName,
  onSave,
}: {
  defaultName: string;
  onSave: (name: string) => Promise<void>;
}) {
  const [open, setOpen] = useState(false);
  const [done, setDone] = useState(false);
  return (
    <div className="shrink-0 px-4 py-2 border-t border-(--color-border)">
      {open ? (
        <SavePatternForm
          initialName={defaultName}
          onCancel={() => setOpen(false)}
          onSave={async (name) => {
            await onSave(name);
            setOpen(false);
            setDone(true);
          }}
        />
      ) : (
        <button
          type="button"
          onClick={() => {
            setDone(false);
            setOpen(true);
          }}
          className="w-full px-2 py-1.5 text-xs font-medium rounded border border-(--color-border) text-(--color-text) hover:border-(--color-accent) hover:text-(--color-accent)"
        >
          {done ? "Saved. Save as pattern again" : "Save as pattern"}
        </button>
      )}
    </div>
  );
}

/** Editor-only block name. Local draft so spaces survive; saved on blur/Enter. */
function NameField({
  name,
  placeholder,
  onCommit,
}: {
  name: string;
  placeholder: string;
  onCommit: (name: string) => void;
}) {
  const [draft, setDraft] = useState(name);
  const [seen, setSeen] = useState(name);
  const cancelled = useRef(false);
  if (name !== seen) {
    setSeen(name);
    setDraft(name);
  }
  return (
    <div className="px-4 pt-3 pb-1">
      <label className="block text-xs font-medium text-(--color-muted) mb-1">
        Name
      </label>
      <input
        type="text"
        value={draft}
        placeholder={placeholder}
        onChange={(e) => setDraft(e.target.value)}
        onBlur={() => {
          if (cancelled.current) cancelled.current = false;
          else onCommit(draft);
        }}
        onKeyDown={(e) => {
          if (e.key === "Enter") e.currentTarget.blur();
          else if (e.key === "Escape") {
            cancelled.current = true;
            setDraft(name);
            e.currentTarget.blur();
          }
        }}
        className="w-full px-2 py-1.5 text-sm rounded border border-(--color-border) bg-(--color-bg) text-(--color-text)"
      />
    </div>
  );
}
