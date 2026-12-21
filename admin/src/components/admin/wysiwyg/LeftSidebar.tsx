import { useEffect, useRef, useState, type ReactNode } from "react";
import type {
  BlockType,
  HomeBlock,
  PageBlock,
  Language,
  BlockPattern,
} from "../../../api/types";
import { BLOCK_LABELS } from "../blockShared";
import { isPatternUsable } from "./blockTree";
import { SavePatternForm } from "./SavePatternForm";
import { PatternPreview, type PatternPreviewInputs } from "./PatternPreview";

type AnyBlock = (HomeBlock | PageBlock) & { children?: AnyBlock[] };

interface LeftSidebarProps {
  mode: "home" | "page" | "article" | "product";
  blocks: AnyBlock[];
  selectedBlockId: string | null;
  languages: Language[];
  activeLang: string;
  onActiveLangChange: (code: string) => void;
  /** Called when user wants to copy blocks/layers from another language into the active one */
  onCopyBlocksFrom?: (fromLang: string) => void;
  activeTab: "add" | "layers" | "page";
  onTabChange: (tab: "add" | "layers" | "page") => void;
  onSelect: (id: string) => void;
  onRemoveBlock: (id: string) => void;
  onToggleVisibility: (id: string) => void;
  onRename: (id: string, name: string) => void;
  onDuplicate: (id: string) => void;
  onReorder: (fromId: string, toId: string, before: boolean) => void;
  onStartDrag: (type: BlockType) => void;
  onEndDrag: () => void;
  /** Called when user clicks a palette tile (non-drag add) */
  onAddBlock: (type: BlockType) => void;
  /** Page-mode only: metadata form rendered in the "page" tab */
  pageSettingsNode?: ReactNode;
  /** Shows the Products palette group (product grid/card) */
  catalogEnabled?: boolean;
  /** Shows the Shop palette group (cart icon); commerce needs the catalog */
  commerceEnabled?: boolean;
  /** Block types this builder never offers (palette and saved patterns) */
  excludeTypes?: readonly string[];
  collapsedIds: Set<string>;
  onToggleCollapsed: (id: string) => void;
  /** Saved block patterns (all of them; the Add tab filters to the usable ones) */
  patterns: BlockPattern[];
  onInsertPattern: (pattern: BlockPattern) => void;
  onRenamePattern: (id: string, name: string) => Promise<void>;
  onDeletePattern: (id: string) => Promise<void>;
  onSavePattern: (block: AnyBlock, name: string) => Promise<void>;
  /** What the hover preview of a saved pattern needs to render it */
  patternPreview?: PatternPreviewInputs;
}

// ── Palette groups ────────────────────────────────────────────────────────────

const PALETTE: {
  label: string;
  types: BlockType[];
  icons: Record<string, ReactNode>;
  articleOnly?: boolean;
  productOnly?: boolean;
  /** Shown only when the shop catalog is enabled */
  catalogOnly?: boolean;
  /** Shown only when the catalog and commerce are both enabled */
  commerceOnly?: boolean;
}[] = [
  {
    label: "Layout",
    types: ["container", "slideshow"],
    icons: { container: <ContainerIcon />, slideshow: <SlideshowIcon /> },
  },
  {
    label: "Content",
    types: ["text", "image", "video", "button"],
    icons: {
      text: <TextIcon />,
      image: <ImageIcon />,
      video: <VideoIcon />,
      button: <ButtonIcon />,
    },
  },
  {
    label: "Templates",
    types: [
      "hero",
      "gallery",
      "featured-articles",
      "latest-articles",
      "cta-band",
      "rich-text",
      "image-text",
      "testimonials",
      "newsletter",
      "contact-form",
    ] as BlockType[],
    icons: {
      hero: <HeroIcon />,
      gallery: <GalleryIcon />,
      "featured-articles": <ArticlesIcon />,
      "latest-articles": <ArticlesIcon />,
      "cta-band": <CtaIcon />,
      "rich-text": <RichTextIcon />,
      "image-text": <ImageTextIcon />,
      testimonials: <TestimonialsIcon />,
      newsletter: <NewsletterIcon />,
      "contact-form": <ContactFormIcon />,
    },
  },
  {
    label: "Articles",
    types: ["article-grid", "article-card"] as BlockType[],
    icons: {
      "article-grid": <ArticleGridIcon />,
      "article-card": <ArticleCardIcon />,
    },
  },
  {
    label: "Products",
    types: ["product-grid", "product-card", "search"] as BlockType[],
    icons: {
      "product-grid": <ArticleGridIcon />,
      "product-card": <ProductCardIcon />,
      search: <SearchIcon />,
    },
    catalogOnly: true,
  },
  {
    label: "Shop",
    types: ["cart-icon"] as BlockType[],
    icons: { "cart-icon": <CartIcon /> },
    commerceOnly: true,
  },
  {
    label: "Navigation",
    types: [
      "nav-links",
      "subnav-links",
      "single-nav-item",
      "social-links",
      "single-social-link",
    ] as BlockType[],
    icons: {
      "nav-links": <NavLinksIcon />,
      "subnav-links": <SubnavIcon />,
      "single-nav-item": <SingleNavIcon />,
      "social-links": <SocialLinksIcon />,
      "single-social-link": <SingleSocialIcon />,
    },
  },
  {
    label: "Presets",
    types: ["preset-nav", "preset-footer"] as BlockType[],
    icons: {
      "preset-nav": <PresetNavIcon />,
      "preset-footer": <PresetFooterIcon />,
    },
  },
  {
    label: "Article",
    types: [
      "article-image",
      "article-title",
      "article-excerpt",
      "article-date",
      "article-tag",
      "article-body",
    ] as BlockType[],
    icons: {
      "article-image": <ArticleImageIcon />,
      "article-title": <ArticleTitleIcon />,
      "article-excerpt": <ArticleExcerptIcon />,
      "article-date": <ArticleDateIcon />,
      "article-tag": <ArticleTagIcon />,
      "article-body": <ArticleBodyIcon />,
    },
    articleOnly: true,
  },
  {
    label: "Product",
    types: [
      "product-image",
      "product-title",
      "product-price",
      "product-excerpt",
      "product-category",
      "product-sku",
      "product-duration",
      "product-gallery",
      "product-description",
      "product-buy",
      "booking",
    ] as BlockType[],
    icons: {
      "product-image": <ArticleImageIcon />,
      "product-title": <ArticleTitleIcon />,
      "product-price": <ProductPriceIcon />,
      "product-excerpt": <ArticleExcerptIcon />,
      "product-category": <ArticleTagIcon />,
      "product-sku": <ProductSkuIcon />,
      "product-duration": <ClockIcon />,
      "product-gallery": <GalleryIcon />,
      "product-description": <ArticleBodyIcon />,
      "product-buy": <CartIcon />,
      booking: <CalendarIcon />,
    },
    productOnly: true,
  },
];

type PaletteCtx = {
  mode: "home" | "page" | "article" | "product";
  catalogEnabled: boolean;
  commerceEnabled: boolean;
  excludeTypes?: readonly string[];
};

function groupVisible(g: (typeof PALETTE)[number], ctx: PaletteCtx): boolean {
  return g.articleOnly
    ? ctx.mode === "article"
    : g.productOnly
      ? ctx.mode === "product"
      : g.commerceOnly
        ? ctx.catalogEnabled && ctx.commerceEnabled
        : g.catalogOnly
          ? ctx.catalogEnabled
          : true;
}

/**
 * Whether the palette offers `type` in this builder, i.e. whether a block of
 * that type may stand at the top level. Types outside every group (unknown or
 * legacy types) are allowed; the presets, which expand into trees, are not.
 */
export function allowedAtTop(type: string, ctx: PaletteCtx): boolean {
  if (type.startsWith("preset-")) return false;
  if (ctx.excludeTypes?.includes(type)) return false;
  // The buy box and booking need a running shop, like the Shop group.
  if (
    (type === "product-buy" || type === "booking") &&
    !(ctx.catalogEnabled && ctx.commerceEnabled)
  )
    return false;
  const groups = PALETTE.filter((g) => (g.types as string[]).includes(type));
  if (groups.length === 0) return true;
  return groups.some((g) => groupVisible(g, ctx));
}

const IS_MAC =
  typeof navigator !== "undefined" &&
  /Mac|iPhone|iPad/i.test(navigator.platform || navigator.userAgent);

// ── Component ─────────────────────────────────────────────────────────────────

export function LeftSidebar({
  mode,
  blocks,
  selectedBlockId,
  languages,
  activeLang,
  onActiveLangChange,
  onCopyBlocksFrom,
  activeTab,
  onTabChange,
  onSelect,
  onRemoveBlock,
  onToggleVisibility,
  onRename,
  onDuplicate,
  onReorder,
  onStartDrag,
  onEndDrag,
  onAddBlock,
  pageSettingsNode,
  catalogEnabled = false,
  commerceEnabled = false,
  excludeTypes,
  collapsedIds,
  onToggleCollapsed,
  patterns,
  onInsertPattern,
  onRenamePattern,
  onDeletePattern,
  onSavePattern,
  patternPreview,
}: LeftSidebarProps) {
  const tabs: { id: "add" | "layers" | "page"; label: string }[] = [
    { id: "add", label: "Add" },
    { id: "layers", label: "Layers" },
    ...(mode === "page" ? [{ id: "page" as const, label: "Page" }] : []),
  ];

  const rootRef = useRef<HTMLDivElement>(null);
  return (
    <div
      ref={rootRef}
      className="w-64 shrink-0 bg-(--color-bg) border-r border-(--color-border) flex flex-col overflow-hidden">
      {/* Language switcher (multi-lang) */}
      {languages.length > 1 && (
        <div className="flex flex-wrap gap-1 px-3 py-2 border-b border-(--color-border) bg-(--color-bg-surface)">
          {languages.map((l) => (
            <div key={l.code} className="relative group">
              <button
                onClick={() => onActiveLangChange(l.code)}
                className={`px-2 py-0.5 text-xs rounded font-medium border ${
                  activeLang === l.code
                    ? "bg-(--color-accent) text-white border-(--color-accent)"
                    : "border-(--color-border) text-(--color-muted) hover:text-(--color-text)"
                }`}
              >
                {l.label}
              </button>
              {onCopyBlocksFrom && activeLang !== l.code && (
                <button
                  title={`Copy layers from ${l.label} into current language — replaces this language's blocks`}
                  onClick={() => onCopyBlocksFrom(l.code)}
                  className="absolute -top-1 -right-1 w-4 h-4 rounded-full bg-(--color-bg-surface) border border-(--color-border) text-(--color-muted) hover:text-(--color-accent) hover:border-(--color-accent) flex items-center justify-center opacity-0 group-hover:opacity-100 transition-opacity"
                >
                  <svg
                    viewBox="0 0 12 12"
                    width={8}
                    height={8}
                    fill="none"
                    stroke="currentColor"
                    strokeWidth="1.5"
                  >
                    <rect x="1" y="3" width="7" height="8" rx="1" />
                    <path d="M4 3V2a1 1 0 0 1 1-1h5a1 1 0 0 1 1 1v7a1 1 0 0 1-1 1h-1" />
                  </svg>
                </button>
              )}
            </div>
          ))}
        </div>
      )}

      {/* Tabs */}
      <div className="flex border-b border-(--color-border) shrink-0">
        {tabs.map((tab) => (
          <button
            key={tab.id}
            onClick={() => onTabChange(tab.id)}
            className={`flex-1 py-2.5 text-xs font-semibold transition-colors ${
              activeTab === tab.id
                ? "text-(--color-accent) border-b-2 border-(--color-accent)"
                : "text-(--color-muted) hover:text-(--color-text)"
            }`}
          >
            {tab.label}
          </button>
        ))}
      </div>

      {/* Tab content */}
      <div className="flex-1 overflow-y-auto">
        {activeTab === "add" && (
          <AddTab
            mode={mode}
            catalogEnabled={catalogEnabled}
            commerceEnabled={commerceEnabled}
            excludeTypes={excludeTypes}
            onStartDrag={onStartDrag}
            onEndDrag={onEndDrag}
            onAddBlock={onAddBlock}
            patterns={patterns}
            onInsertPattern={onInsertPattern}
            onRenamePattern={onRenamePattern}
            onDeletePattern={onDeletePattern}
            previewInputs={patternPreview}
            // The canvas's visible height: this column spans the editor, and
            // the canvas pads 32px above and below its content.
            getViewportHeight={() =>
              Math.max((rootRef.current?.clientHeight ?? 900) - 64, 320)
            }
          />
        )}
        {activeTab === "layers" && (
          <LayersTab
            blocks={blocks}
            selectedBlockId={selectedBlockId}
            onSelect={onSelect}
            onRemove={onRemoveBlock}
            onToggleVisibility={onToggleVisibility}
            onRename={onRename}
            onDuplicate={onDuplicate}
            onReorder={onReorder}
            collapsedIds={collapsedIds}
            onToggleCollapsed={onToggleCollapsed}
            onSavePattern={onSavePattern}
            depth={0}
          />
        )}
        {activeTab === "page" && (
          <div className="p-4 space-y-4">{pageSettingsNode}</div>
        )}
      </div>
    </div>
  );
}

// ── Add tab (palette) ─────────────────────────────────────────────────────────

function AddTab({
  mode,
  catalogEnabled,
  commerceEnabled,
  excludeTypes,
  onStartDrag,
  onEndDrag,
  onAddBlock,
  patterns,
  onInsertPattern,
  onRenamePattern,
  onDeletePattern,
  previewInputs,
  getViewportHeight,
}: {
  previewInputs?: PatternPreviewInputs;
  getViewportHeight: () => number;
  mode: "home" | "page" | "article" | "product";
  catalogEnabled: boolean;
  commerceEnabled: boolean;
  excludeTypes?: readonly string[];
  onStartDrag: (type: BlockType) => void;
  onEndDrag: () => void;
  onAddBlock: (type: BlockType) => void;
  patterns: BlockPattern[];
  onInsertPattern: (pattern: BlockPattern) => void;
  onRenamePattern: (id: string, name: string) => Promise<void>;
  onDeletePattern: (id: string) => Promise<void>;
}) {
  const ctx: PaletteCtx = { mode, catalogEnabled, commerceEnabled, excludeTypes };
  // The hover preview: opens 250ms after hover or focus, at once when another
  // tile's preview is already showing; one at a time.
  const [preview, setPreview] = useState<{
    pattern: BlockPattern;
    rect: DOMRect;
  } | null>(null);
  const openRef = useRef(false);
  const timer = useRef<number>(0);
  openRef.current = preview !== null;
  const showPreview = (pattern: BlockPattern, rect: DOMRect) => {
    window.clearTimeout(timer.current);
    if (openRef.current) setPreview({ pattern, rect });
    else
      timer.current = window.setTimeout(
        () => setPreview({ pattern, rect }),
        250,
      );
  };
  const hidePreview = () => {
    window.clearTimeout(timer.current);
    setPreview(null);
  };
  useEffect(() => () => window.clearTimeout(timer.current), []);
  useEffect(() => {
    // A drag, a click or a pattern that vanished closes it.
    if (preview && !patterns.some((p) => p.id === preview.pattern.id))
      setPreview(null);
  }, [patterns, preview]);
  const visibleGroups = PALETTE.filter((g) => groupVisible(g, ctx));
  const usable = patterns.filter((p) =>
    isPatternUsable(p.block, (t) => allowedAtTop(t, ctx)),
  );
  return (
    <div className="p-3 space-y-5">
      {usable.length > 0 && (
        <div>
          <p className="text-[10px] font-semibold uppercase tracking-wider text-(--color-muted) mb-2">
            Saved
          </p>
          <div className="grid grid-cols-2 gap-2">
            {usable.map((p) => (
              <PatternTile
                key={p.id}
                pattern={p}
                onStartDrag={onStartDrag}
                onEndDrag={onEndDrag}
                onInsert={onInsertPattern}
                onRename={onRenamePattern}
                onDelete={onDeletePattern}
                onPreview={previewInputs ? showPreview : undefined}
                onPreviewEnd={hidePreview}
              />
            ))}
          </div>
        </div>
      )}
      {preview && previewInputs && (
        <PatternPreview
          pattern={preview.pattern}
          anchorRect={preview.rect}
          viewportHeight={getViewportHeight()}
          {...previewInputs}
        />
      )}
      {visibleGroups.map((group) => (
        <div key={group.label}>
          <p className="text-[10px] font-semibold uppercase tracking-wider text-(--color-muted) mb-2">
            {group.label}
          </p>
          <div className="grid grid-cols-2 gap-2">
            {group.types
              .filter(
                // The buy box and booking need a running shop, like the Shop group.
                (type) =>
                  !excludeTypes?.includes(type) &&
                  ((type !== "product-buy" && type !== "booking") ||
                    (catalogEnabled && commerceEnabled)),
              )
              .map((type) => (
              <PaletteItem
                key={type}
                type={type}
                icon={group.icons[type]}
                onStartDrag={onStartDrag}
                onEndDrag={onEndDrag}
                onAddBlock={onAddBlock}
              />
            ))}
          </div>
        </div>
      ))}
    </div>
  );
}

// ── Palette item ──────────────────────────────────────────────────────────────

/** Event the canvas listens for: a palette block released at a viewport point. */
export const PALETTE_DROP_EVENT = "folio:palette-drop";
/** Event the canvas listens for while a palette block moves (drop highlight). */
export const PALETTE_MOVE_EVENT = "folio:palette-move";
export type PalettePointDetail = {
  type: BlockType;
  x: number;
  y: number;
  /** Set when a saved pattern (not a plain block type) is being dragged */
  patternId?: string;
};

// Palette drags use pointer events with pointer capture, not native
// drag-and-drop: Chromium routes native drags unreliably between the page and
// the sandboxed (out-of-process) canvas iframe. Captured pointer events always
// come back to this element, wherever the cursor is.
function PaletteItem({
  type,
  icon,
  onStartDrag,
  onEndDrag,
  onAddBlock,
  patternId,
  label = BLOCK_LABELS[type],
}: {
  type: BlockType;
  icon: ReactNode;
  onStartDrag: (type: BlockType) => void;
  onEndDrag: () => void;
  onAddBlock: (type: BlockType) => void;
  /** Makes this a saved pattern tile: dropped on the canvas it inserts the pattern */
  patternId?: string;
  label?: string;
}) {
  const start = useRef<{ x: number; y: number } | null>(null);
  const dragging = useRef(false);
  const suppressClick = useRef(false);
  const [ghost, setGhost] = useState<{ x: number; y: number } | null>(null);

  function emit(name: string, x: number, y: number) {
    window.dispatchEvent(
      new CustomEvent<PalettePointDetail>(name, {
        detail: { type, x, y, patternId },
      }),
    );
  }

  function finish(e: React.PointerEvent<HTMLDivElement>, drop: boolean) {
    start.current = null;
    if (!dragging.current) return;
    dragging.current = false;
    suppressClick.current = true;
    setGhost(null);
    if (drop) emit(PALETTE_DROP_EVENT, e.clientX, e.clientY);
    onEndDrag();
  }

  return (
    <>
      <div
        onPointerDown={(e) => {
          // Mouse and pen only: touch keeps scrolling the palette (tap adds).
          if (e.pointerType === "touch" || e.button !== 0) return;
          start.current = { x: e.clientX, y: e.clientY };
          e.currentTarget.setPointerCapture(e.pointerId);
        }}
        onPointerMove={(e) => {
          if (!start.current) return;
          if (!dragging.current) {
            const dx = e.clientX - start.current.x;
            const dy = e.clientY - start.current.y;
            if (dx * dx + dy * dy < 25) return; // under 5px: still a click
            dragging.current = true;
            onStartDrag(type);
          }
          setGhost({ x: e.clientX, y: e.clientY });
          emit(PALETTE_MOVE_EVENT, e.clientX, e.clientY);
        }}
        onPointerUp={(e) => finish(e, true)}
        onPointerCancel={(e) => finish(e, false)}
        onClick={() => {
          if (suppressClick.current) {
            suppressClick.current = false;
            return;
          }
          onAddBlock(type);
        }}
        className="flex flex-col items-center gap-1.5 p-2.5 border border-(--color-border) rounded cursor-grab hover:border-(--color-accent) hover:bg-(--color-bg-surface) transition-colors select-none"
        title={`Drag or click to add ${label}`}
        {...(patternId
          ? {
              tabIndex: 0,
              onKeyDown: (e: React.KeyboardEvent) => {
                if (e.key === "Enter" || e.key === " ") {
                  e.preventDefault();
                  onAddBlock(type);
                }
              },
            }
          : {})}
      >
        <span className="text-(--color-muted)">{icon}</span>
        <span className="text-[11px] text-(--color-text) font-medium text-center leading-tight break-words max-w-full">
          {label}
        </span>
      </div>
      {ghost && (
        <div
          className="fixed z-50 pointer-events-none flex items-center gap-1.5 px-2.5 py-1.5 rounded border border-(--color-accent) bg-(--color-bg) shadow-lg text-[11px] font-medium"
          style={{ left: ghost.x + 12, top: ghost.y + 12 }}
        >
          <span className="text-(--color-muted)">{icon}</span>
          {label}
        </div>
      )}
    </>
  );
}

/** A saved pattern in the palette: click or drag to insert, hover to rename or delete. */
function PatternTile({
  pattern,
  onStartDrag,
  onEndDrag,
  onInsert,
  onRename,
  onDelete,
  onPreview,
  onPreviewEnd,
}: {
  onPreview?: (pattern: BlockPattern, rect: DOMRect) => void;
  onPreviewEnd: () => void;
  pattern: BlockPattern;
  onStartDrag: (type: BlockType) => void;
  onEndDrag: () => void;
  onInsert: (pattern: BlockPattern) => void;
  onRename: (id: string, name: string) => Promise<void>;
  onDelete: (id: string) => Promise<void>;
}) {
  const [editing, setEditing] = useState(false);
  const [draft, setDraft] = useState("");
  const [error, setError] = useState<string | null>(null);
  const done = useRef(false);

  async function finish(save: boolean) {
    if (done.current) return;
    done.current = true;
    const name = draft.trim();
    if (save && name && name !== pattern.name) {
      try {
        await onRename(pattern.id, name);
      } catch (e) {
        setError(e instanceof Error ? e.message : "Could not rename");
        // Keep the editor open so the name can be fixed.
        done.current = false;
        return;
      }
    }
    setEditing(false);
  }

  if (editing) {
    return (
      <div className="p-1.5 border border-(--color-accent) rounded">
        {error && <p className="mb-1 text-[11px] text-red-500">{error}</p>}
        <input
          autoFocus
          value={draft}
          onChange={(e) => setDraft(e.target.value)}
          onFocus={(e) => e.currentTarget.select()}
          onBlur={() => void finish(true)}
          onKeyDown={(e) => {
            e.stopPropagation();
            if (e.key === "Enter") void finish(true);
            else if (e.key === "Escape") void finish(false);
          }}
          className="w-full px-1 py-0.5 text-xs rounded border border-(--color-border) bg-(--color-bg) text-(--color-text)"
        />
      </div>
    );
  }

  const actionClass =
    "p-1 rounded bg-(--color-bg) border border-(--color-border) text-(--color-muted)";
  return (
    <div
      className="relative group"
      onMouseEnter={(e) => onPreview?.(pattern, e.currentTarget.getBoundingClientRect())}
      onMouseLeave={onPreviewEnd}
      onFocus={(e) => {
        // Keyboard focus only: a click focuses the tile, and must not reopen
        // the preview it just closed.
        if (e.target.matches(":focus-visible"))
          onPreview?.(pattern, e.currentTarget.getBoundingClientRect());
      }}
      onBlur={(e) => {
        if (!e.currentTarget.contains(e.relatedTarget as Node | null)) onPreviewEnd();
      }}
      onPointerDown={onPreviewEnd}
    >
      <PaletteItem
        type={pattern.block.type as BlockType}
        icon={<BlockTypeIcon type={pattern.block.type as BlockType} size={18} />}
        label={pattern.name}
        patternId={pattern.id}
        onStartDrag={onStartDrag}
        onEndDrag={onEndDrag}
        onAddBlock={() => onInsert(pattern)}
      />
      <div className="absolute top-1 right-1 flex gap-0.5 opacity-0 group-hover:opacity-100 group-focus-within:opacity-100 transition-opacity">
        <button
          type="button"
          title="Rename pattern"
          aria-label={`Rename pattern ${pattern.name}`}
          onPointerDown={(e) => e.stopPropagation()}
          onClick={(e) => {
            e.stopPropagation();
            onPreviewEnd();
            setDraft(pattern.name);
            setError(null);
            done.current = false;
            setEditing(true);
          }}
          className={`${actionClass} hover:text-(--color-accent)`}
        >
          <PencilIcon size={10} />
        </button>
        <button
          type="button"
          title="Delete pattern"
          aria-label={`Delete pattern ${pattern.name}`}
          onPointerDown={(e) => e.stopPropagation()}
          onClick={async (e) => {
            e.stopPropagation();
            onPreviewEnd();
            if (!confirm(`Delete the pattern "${pattern.name}"?`)) return;
            try {
              await onDelete(pattern.id);
            } catch (err) {
              setError(err instanceof Error ? err.message : "Could not delete");
            }
          }}
          className={`${actionClass} hover:text-red-500`}
        >
          <TrashIcon size={10} />
        </button>
      </div>
      {error && <p className="mt-0.5 px-1 text-[11px] text-red-500">{error}</p>}
    </div>
  );
}

// ── Layers tab (tree) ─────────────────────────────────────────────────────────

function LayersTab({
  blocks,
  selectedBlockId,
  onSelect,
  onRemove,
  onToggleVisibility,
  onRename,
  onDuplicate,
  onReorder,
  collapsedIds,
  onToggleCollapsed,
  onSavePattern,
  depth,
}: {
  blocks: AnyBlock[];
  selectedBlockId: string | null;
  onSelect: (id: string) => void;
  onRemove: (id: string) => void;
  onToggleVisibility: (id: string) => void;
  onRename: (id: string, name: string) => void;
  onDuplicate: (id: string) => void;
  onReorder: (fromId: string, toId: string, before: boolean) => void;
  collapsedIds: Set<string>;
  onToggleCollapsed: (id: string) => void;
  onSavePattern: (block: AnyBlock, name: string) => Promise<void>;
  depth: number;
}) {
  const sorted = [...blocks].sort((a, b) => (a.order ?? 0) - (b.order ?? 0));

  if (sorted.length === 0 && depth === 0) {
    return (
      <div className="p-6 text-center">
        <p className="text-sm text-(--color-muted)">No blocks yet.</p>
        <p className="text-xs text-(--color-muted) mt-1">
          Use the Add tab to place elements.
        </p>
      </div>
    );
  }

  return (
    <div>
      {sorted.map((block) => (
        <LayerRow
          key={block.id}
          block={block}
          depth={depth}
          isSelected={selectedBlockId === block.id}
          selectedBlockId={selectedBlockId}
          onSelect={onSelect}
          onRemove={onRemove}
          onToggleVisibility={onToggleVisibility}
          onRename={onRename}
          onDuplicate={onDuplicate}
          onReorder={onReorder}
          collapsedIds={collapsedIds}
          onToggleCollapsed={onToggleCollapsed}
          onSavePattern={onSavePattern}
        />
      ))}
    </div>
  );
}

function LayerRow({
  block,
  depth,
  isSelected,
  selectedBlockId,
  onSelect,
  onRemove,
  onToggleVisibility,
  onRename,
  onDuplicate,
  onReorder,
  collapsedIds,
  onToggleCollapsed,
  onSavePattern,
}: {
  block: AnyBlock;
  depth: number;
  isSelected: boolean;
  selectedBlockId: string | null;
  onSelect: (id: string) => void;
  onRemove: (id: string) => void;
  onToggleVisibility: (id: string) => void;
  onRename: (id: string, name: string) => void;
  onDuplicate: (id: string) => void;
  onReorder: (fromId: string, toId: string, before: boolean) => void;
  collapsedIds: Set<string>;
  onToggleCollapsed: (id: string) => void;
  onSavePattern: (block: AnyBlock, name: string) => Promise<void>;
}) {
  const [saving, setSaving] = useState(false);
  const [dropPos, setDropPos] = useState<"before" | "after" | null>(null);
  const collapsed = collapsedIds.has(block.id);
  const [editing, setEditing] = useState(false);
  const [draft, setDraft] = useState("");
  const renameDone = useRef(false);
  const typeLabel = BLOCK_LABELS[block.type as BlockType] ?? block.type;

  function finishRename(save: boolean) {
    if (renameDone.current) return;
    renameDone.current = true;
    setEditing(false);
    if (save) onRename(block.id, draft);
  }

  const hasChildren =
    (block.type === "container" ||
      block.type === "slideshow" ||
      block.type === "article-grid" ||
      block.type === "article-card" ||
      block.type === "product-grid" ||
      block.type === "product-card") &&
    (block.children?.length ?? 0) > 0;

  return (
    <div>
      <div className="relative">
        {/* Drop indicator – before */}
        {dropPos === "before" && (
          <div className="absolute top-0 inset-x-0 h-0.5 bg-(--color-accent) z-10 pointer-events-none" />
        )}

        <div
          draggable={!editing}
          className={`flex items-center group h-8 pr-1 cursor-pointer transition-colors ${
            isSelected
              ? "bg-(--color-accent) text-white"
              : "hover:bg-(--color-bg-surface)"
          }`}
          style={{ paddingLeft: `${8 + depth * 16}px` }}
          onClick={() => onSelect(block.id)}
          onDragStart={(e) => {
            e.dataTransfer.setData("text/plain", block.id);
            e.dataTransfer.effectAllowed = "move";
          }}
          onDragOver={(e) => {
            e.preventDefault();
            e.stopPropagation();
            e.dataTransfer.dropEffect = "move";
            const rect = e.currentTarget.getBoundingClientRect();
            setDropPos(
              e.clientY < rect.top + rect.height / 2 ? "before" : "after",
            );
          }}
          onDragLeave={(e) => {
            if (!e.currentTarget.contains(e.relatedTarget as Node)) {
              setDropPos(null);
            }
          }}
          onDrop={(e) => {
            e.preventDefault();
            e.stopPropagation();
            const fromId = e.dataTransfer.getData("text/plain");
            if (fromId && fromId !== block.id) {
              onReorder(fromId, block.id, dropPos === "before");
            }
            setDropPos(null);
          }}
          onDragEnd={() => setDropPos(null)}
        >
          {/* Collapse/expand chevron (only for blocks with children) */}
          <span className="shrink-0 w-4 flex items-center justify-center">
            {hasChildren ? (
              <button
                type="button"
                onClick={(e) => {
                  e.stopPropagation();
                  onToggleCollapsed(block.id);
                }}
                title={collapsed ? "Expand" : "Collapse"}
                className={`p-0.5 rounded transition-transform ${
                  isSelected ? "text-white/80" : "text-(--color-muted)"
                }`}
              >
                <svg
                  viewBox="0 0 10 10"
                  width={10}
                  height={10}
                  fill="none"
                  stroke="currentColor"
                  strokeWidth="1.8"
                  style={{
                    transform: collapsed ? "rotate(-90deg)" : "rotate(0deg)",
                    transition: "transform 150ms",
                  }}
                >
                  <path d="M2 3.5 5 6.5 8 3.5" />
                </svg>
              </button>
            ) : null}
          </span>

          {/* Drag grip */}
          <span
            className={`opacity-0 group-hover:opacity-50 shrink-0 mr-1 cursor-grab ${
              isSelected ? "text-white" : "text-(--color-muted)"
            }`}
          >
            <GripIcon size={10} />
          </span>

          {/* Type icon */}
          <span
            className={`shrink-0 mr-1.5 ${
              isSelected ? "text-white" : "text-(--color-muted)"
            }`}
          >
            <BlockTypeIcon type={block.type as BlockType} size={12} />
          </span>

          {/* Label (double-click to rename) */}
          {editing ? (
            <input
              autoFocus
              value={draft}
              onChange={(e) => setDraft(e.target.value)}
              onClick={(e) => e.stopPropagation()}
              onDoubleClick={(e) => e.stopPropagation()}
              onFocus={(e) => e.currentTarget.select()}
              onBlur={() => finishRename(true)}
              onKeyDown={(e) => {
                e.stopPropagation();
                if (e.key === "Enter") finishRename(true);
                else if (e.key === "Escape") finishRename(false);
              }}
              placeholder={typeLabel}
              className="flex-1 min-w-0 text-xs font-medium px-1 rounded border border-(--color-border) bg-(--color-bg) text-(--color-text)"
            />
          ) : (
            <span
              className="flex-1 text-xs truncate font-medium"
              title={typeLabel}
              onDoubleClick={(e) => {
                e.stopPropagation();
                setDraft(block.name ?? "");
                renameDone.current = false;
                setEditing(true);
              }}
            >
              {block.name || typeLabel}
            </span>
          )}

          {/* Visibility toggle */}
          <button
            type="button"
            onClick={(e) => {
              e.stopPropagation();
              onToggleVisibility(block.id);
            }}
            title={block.visible ? "Hide" : "Show"}
            className={`opacity-0 group-hover:opacity-100 p-1 rounded transition-opacity ${
              isSelected
                ? "text-white/80 hover:text-white"
                : "text-(--color-muted) hover:text-(--color-text)"
            } ${!block.visible ? "!opacity-100" : ""}`}
          >
            {block.visible ? <EyeIcon size={12} /> : <EyeOffIcon size={12} />}
          </button>

          {/* Duplicate */}
          <button
            type="button"
            onClick={(e) => {
              e.stopPropagation();
              onDuplicate(block.id);
            }}
            title={`Duplicate (${IS_MAC ? "\u2318D" : "Ctrl+D"})`}
            className={`opacity-0 group-hover:opacity-100 p-1 rounded transition-opacity ${
              isSelected
                ? "text-white/80 hover:text-white"
                : "text-(--color-muted) hover:text-(--color-text)"
            }`}
          >
            <DuplicateIcon size={12} />
          </button>

          {/* Save as pattern */}
          <button
            type="button"
            onClick={(e) => {
              e.stopPropagation();
              setSaving(true);
            }}
            title="Save as pattern"
            className={`opacity-0 group-hover:opacity-100 p-1 rounded transition-opacity ${
              isSelected
                ? "text-white/80 hover:text-white"
                : "text-(--color-muted) hover:text-(--color-text)"
            }`}
          >
            <PatternIcon size={12} />
          </button>

          {/* Delete */}
          <button
            type="button"
            onClick={(e) => {
              e.stopPropagation();
              if (
                confirm(
                  `Remove "${block.name || typeLabel}"?`,
                )
              ) {
                onRemove(block.id);
              }
            }}
            title="Remove"
            className={`opacity-0 group-hover:opacity-100 p-1 rounded transition-opacity ${
              isSelected
                ? "text-white/80 hover:text-white"
                : "text-(--color-muted) hover:text-red-500"
            }`}
          >
            <TrashIcon size={11} />
          </button>
        </div>

        {/* Drop indicator – after */}
        {dropPos === "after" && (
          <div className="absolute bottom-0 inset-x-0 h-0.5 bg-(--color-accent) z-10 pointer-events-none" />
        )}
      </div>

      {saving && (
        <SavePatternForm
          className="px-3 py-2 bg-(--color-bg-surface) border-b border-(--color-border)"
          initialName={block.name || typeLabel}
          onCancel={() => setSaving(false)}
          onSave={async (name) => {
            await onSavePattern(block, name);
            setSaving(false);
          }}
        />
      )}

      {/* Nested children */}
      {hasChildren && !collapsed && block.children && (
        <LayersTab
          blocks={block.children as AnyBlock[]}
          selectedBlockId={selectedBlockId}
          onSelect={onSelect}
          onRemove={onRemove}
          onToggleVisibility={onToggleVisibility}
          onRename={onRename}
          onDuplicate={onDuplicate}
          onReorder={onReorder}
          collapsedIds={collapsedIds}
          onToggleCollapsed={onToggleCollapsed}
          onSavePattern={onSavePattern}
          depth={depth + 1}
        />
      )}
    </div>
  );
}

// ── Block type icons ──────────────────────────────────────────────────────────

function BlockTypeIcon({
  type,
  size = 14,
}: {
  type: BlockType;
  size?: number;
}) {
  switch (type) {
    case "container":
      return <ContainerIcon size={size} />;
    case "text":
      return <TextIcon size={size} />;
    case "image":
      return <ImageIcon size={size} />;
    case "video":
      return <VideoIcon size={size} />;
    case "button":
      return <ButtonIcon size={size} />;
    case "hero":
      return <HeroIcon size={size} />;
    case "gallery":
      return <GalleryIcon size={size} />;
    case "cta-band":
      return <CtaIcon size={size} />;
    case "rich-text":
      return <RichTextIcon size={size} />;
    case "image-text":
      return <ImageTextIcon size={size} />;
    case "testimonials":
      return <TestimonialsIcon size={size} />;
    case "newsletter":
      return <NewsletterIcon size={size} />;
    case "contact-form":
      return <ContactFormIcon size={size} />;
    case "article-grid":
      return <ArticleGridIcon size={size} />;
    case "article-card":
      return <ArticleCardIcon size={size} />;
    case "article-image":
      return <ArticleImageIcon size={size} />;
    case "article-title":
      return <ArticleTitleIcon size={size} />;
    case "article-excerpt":
      return <ArticleExcerptIcon size={size} />;
    case "article-date":
      return <ArticleDateIcon size={size} />;
    case "article-tag":
      return <ArticleTagIcon size={size} />;
    case "slideshow":
      return <SlideshowIcon size={size} />;
    case "article-body":
      return <ArticleBodyIcon size={size} />;
    case "product-grid":
      return <ArticleGridIcon size={size} />;
    case "product-card":
      return <ProductCardIcon size={size} />;
    case "product-image":
      return <ArticleImageIcon size={size} />;
    case "product-title":
      return <ArticleTitleIcon size={size} />;
    case "product-price":
      return <ProductPriceIcon size={size} />;
    case "product-excerpt":
      return <ArticleExcerptIcon size={size} />;
    case "product-category":
      return <ArticleTagIcon size={size} />;
    case "product-sku":
      return <ProductSkuIcon size={size} />;
    case "product-duration":
      return <ClockIcon size={size} />;
    case "product-gallery":
      return <GalleryIcon size={size} />;
    case "product-description":
      return <ArticleBodyIcon size={size} />;
    case "product-buy":
    case "cart-icon":
      return <CartIcon size={size} />;
    case "search":
      return <SearchIcon size={size} />;
    case "booking":
      return <CalendarIcon size={size} />;
    default:
      return <ArticlesIcon size={size} />;
  }
}

// ── SVG Icons ─────────────────────────────────────────────────────────────────

function CalendarIcon({ size = 18 }: { size?: number }) {
  return (
    <svg
      width={size}
      height={size}
      viewBox="0 0 24 24"
      fill="none"
      stroke="currentColor"
      strokeWidth="1.75"
      strokeLinecap="round"
      strokeLinejoin="round"
      aria-hidden="true"
    >
      <rect x="3.5" y="5" width="17" height="15" rx="2" />
      <path d="M3.5 10h17M8 3v4M16 3v4" />
    </svg>
  );
}

function SearchIcon({ size = 18 }: { size?: number }) {
  return (
    <svg
      viewBox="0 0 24 24"
      width={size}
      height={size}
      fill="none"
      stroke="currentColor"
      strokeWidth="1.75"
      strokeLinecap="round"
      strokeLinejoin="round"
    >
      <circle cx="11" cy="11" r="7" />
      <path d="m20 20-3.5-3.5" />
    </svg>
  );
}

function CartIcon({ size = 18 }: { size?: number }) {
  return (
    <svg
      viewBox="0 0 24 24"
      width={size}
      height={size}
      fill="none"
      stroke="currentColor"
      strokeWidth="1.75"
      strokeLinecap="round"
      strokeLinejoin="round"
    >
      <path d="M6 7h12l-1 13H7L6 7z" />
      <path d="M9 7a3 3 0 0 1 6 0" />
    </svg>
  );
}

function SlideshowIcon({ size = 18 }: { size?: number }) {
  return (
    <svg
      viewBox="0 0 16 16"
      width={size}
      height={size}
      fill="none"
      stroke="currentColor"
      strokeWidth="1.5"
    >
      <rect x="1" y="3" width="14" height="10" rx="1.5" />
      <line x1="5" y1="3" x2="5" y2="13" strokeWidth="1" />
      <line x1="11" y1="3" x2="11" y2="13" strokeWidth="1" />
      <polyline points="3,8 1.5,8" strokeWidth="1.5" />
      <polyline points="13,8 14.5,8" strokeWidth="1.5" />
    </svg>
  );
}

function ContainerIcon({ size = 18 }: { size?: number }) {
  return (
    <svg
      viewBox="0 0 16 16"
      width={size}
      height={size}
      fill="none"
      stroke="currentColor"
      strokeWidth="1.5"
    >
      <rect x="2" y="2" width="12" height="12" rx="2" />
    </svg>
  );
}
function TextIcon({ size = 18 }: { size?: number }) {
  return (
    <svg viewBox="0 0 16 16" width={size} height={size} fill="currentColor">
      <path d="M2 3h12v2H9v8H7V5H2V3z" />
    </svg>
  );
}
function ImageIcon({ size = 18 }: { size?: number }) {
  return (
    <svg
      viewBox="0 0 16 16"
      width={size}
      height={size}
      fill="none"
      stroke="currentColor"
      strokeWidth="1.5"
    >
      <rect x="2" y="2" width="12" height="12" rx="2" />
      <circle cx="5.5" cy="5.5" r="1" />
      <path d="M14 10l-3.5-3.5L6 12" />
    </svg>
  );
}

function VideoIcon({ size = 18 }: { size?: number }) {
  return (
    <svg
      width={size}
      height={size}
      viewBox="0 0 24 24"
      fill="none"
      stroke="currentColor"
      strokeWidth="1.8"
      aria-hidden="true"
    >
      <rect x="3" y="5" width="18" height="14" rx="2" />
      <path d="m10 9 5 3-5 3Z" />
    </svg>
  );
}
function HeroIcon({ size = 18 }: { size?: number }) {
  return (
    <svg
      viewBox="0 0 16 16"
      width={size}
      height={size}
      fill="none"
      stroke="currentColor"
      strokeWidth="1.5"
    >
      <rect x="1" y="2" width="14" height="9" rx="1.5" />
      <path d="M5 14h6M8 11v3" />
    </svg>
  );
}
function GalleryIcon({ size = 18 }: { size?: number }) {
  return (
    <svg
      viewBox="0 0 16 16"
      width={size}
      height={size}
      fill="none"
      stroke="currentColor"
      strokeWidth="1.5"
    >
      <rect x="2" y="2" width="5" height="5" rx="1" />
      <rect x="9" y="2" width="5" height="5" rx="1" />
      <rect x="2" y="9" width="5" height="5" rx="1" />
      <rect x="9" y="9" width="5" height="5" rx="1" />
    </svg>
  );
}
function ArticlesIcon({ size = 18 }: { size?: number }) {
  return (
    <svg
      viewBox="0 0 16 16"
      width={size}
      height={size}
      fill="none"
      stroke="currentColor"
      strokeWidth="1.5"
    >
      <rect x="2" y="2" width="12" height="12" rx="1.5" />
      <path d="M5 6h6M5 8.5h6M5 11h4" />
    </svg>
  );
}
function CtaIcon({ size = 18 }: { size?: number }) {
  return (
    <svg
      viewBox="0 0 16 16"
      width={size}
      height={size}
      fill="none"
      stroke="currentColor"
      strokeWidth="1.5"
    >
      <rect x="1" y="5" width="14" height="6" rx="1.5" />
      <path d="M6 8h4" />
    </svg>
  );
}
function RichTextIcon({ size = 18 }: { size?: number }) {
  return (
    <svg
      viewBox="0 0 16 16"
      width={size}
      height={size}
      fill="none"
      stroke="currentColor"
      strokeWidth="1.5"
    >
      <path d="M2 4h12M2 7h12M2 10h8M2 13h6" />
    </svg>
  );
}
function ImageTextIcon({ size = 18 }: { size?: number }) {
  return (
    <svg
      viewBox="0 0 16 16"
      width={size}
      height={size}
      fill="none"
      stroke="currentColor"
      strokeWidth="1.5"
    >
      <rect x="1" y="3" width="6" height="10" rx="1" />
      <path d="M10 5h4M10 8h4M10 11h4" />
    </svg>
  );
}
function TestimonialsIcon({ size = 18 }: { size?: number }) {
  return (
    <svg
      viewBox="0 0 16 16"
      width={size}
      height={size}
      fill="none"
      stroke="currentColor"
      strokeWidth="1.5"
    >
      <path d="M14 10a1 1 0 01-1 1H5l-3 3V3a1 1 0 011-1h10a1 1 0 011 1v7z" />
    </svg>
  );
}
function NewsletterIcon({ size = 18 }: { size?: number }) {
  return (
    <svg
      viewBox="0 0 16 16"
      width={size}
      height={size}
      fill="none"
      stroke="currentColor"
      strokeWidth="1.5"
    >
      <rect x="1" y="3" width="14" height="10" rx="1.5" />
      <path d="M1 5l7 5 7-5" />
    </svg>
  );
}

function ContactFormIcon({ size = 18 }: { size?: number }) {
  return (
    <svg
      viewBox="0 0 16 16"
      width={size}
      height={size}
      fill="none"
      stroke="currentColor"
      strokeWidth="1.5"
    >
      <rect x="2" y="1.5" width="12" height="13" rx="1.5" />
      <path d="M4.5 5h7M4.5 8h7M4.5 11h4" />
    </svg>
  );
}

function ButtonIcon({ size = 18 }: { size?: number }) {
  return (
    <svg
      viewBox="0 0 16 16"
      width={size}
      height={size}
      fill="none"
      stroke="currentColor"
      strokeWidth="1.5"
    >
      <rect x="1" y="5" width="14" height="6" rx="2" />
      <path d="M5.5 8h5" strokeLinecap="round" />
    </svg>
  );
}

function NavLinksIcon() {
  return (
    <svg
      viewBox="0 0 16 16"
      width={16}
      height={16}
      fill="none"
      stroke="currentColor"
      strokeWidth="1.5"
    >
      <rect x="1" y="3" width="14" height="10" rx="1.5" />
      <path d="M4 8h2M7 8h5M4 11h3" />
    </svg>
  );
}
function SubnavIcon() {
  return (
    <svg
      viewBox="0 0 16 16"
      width={16}
      height={16}
      fill="none"
      stroke="currentColor"
      strokeWidth="1.5"
    >
      <path d="M3 4h10M3 8h7M3 12h4" />
    </svg>
  );
}
function SingleNavIcon() {
  return (
    <svg
      viewBox="0 0 16 16"
      width={16}
      height={16}
      fill="none"
      stroke="currentColor"
      strokeWidth="1.5"
    >
      <path d="M3 8h10M10 5l3 3-3 3" />
    </svg>
  );
}
function SocialLinksIcon() {
  return (
    <svg
      viewBox="0 0 16 16"
      width={16}
      height={16}
      fill="none"
      stroke="currentColor"
      strokeWidth="1.5"
    >
      <circle cx="4" cy="8" r="2" />
      <circle cx="12" cy="4" r="2" />
      <circle cx="12" cy="12" r="2" />
      <path d="M6 7l4-2M6 9l4 2" />
    </svg>
  );
}
function SingleSocialIcon() {
  return (
    <svg
      viewBox="0 0 16 16"
      width={16}
      height={16}
      fill="none"
      stroke="currentColor"
      strokeWidth="1.5"
    >
      <circle cx="8" cy="8" r="5" />
      <path d="M8 5v6M5 8h6" />
    </svg>
  );
}

function PresetNavIcon() {
  return (
    <svg
      viewBox="0 0 16 16"
      width={16}
      height={16}
      fill="none"
      stroke="currentColor"
      strokeWidth="1.5"
    >
      <rect x="1" y="2" width="14" height="5" rx="1" />
      <circle cx="3.5" cy="4.5" r="1" fill="currentColor" stroke="none" />
      <path d="M6 4.5h6M13 4.5h.5" />
      <path d="M1 10h5M8 10h3M13 10h2" strokeOpacity="0.4" />
    </svg>
  );
}

function PresetFooterIcon() {
  return (
    <svg
      viewBox="0 0 16 16"
      width={16}
      height={16}
      fill="none"
      stroke="currentColor"
      strokeWidth="1.5"
    >
      <rect x="1" y="9" width="14" height="5" rx="1" />
      <path d="M1 6h5M8 6h3M13 6h2" strokeOpacity="0.4" />
      <path d="M3 11h3M7.5 11h2M11 11h2" />
    </svg>
  );
}

function ArticleGridIcon({ size = 16 }: { size?: number }) {
  return (
    <svg
      viewBox="0 0 16 16"
      width={size}
      height={size}
      fill="none"
      stroke="currentColor"
      strokeWidth="1.5"
    >
      <rect x="1" y="1" width="6" height="6" rx="1" />
      <rect x="9" y="1" width="6" height="6" rx="1" />
      <rect x="1" y="9" width="6" height="6" rx="1" />
      <rect x="9" y="9" width="6" height="6" rx="1" />
    </svg>
  );
}

function ArticleCardIcon({ size = 16 }: { size?: number }) {
  return (
    <svg
      viewBox="0 0 16 16"
      width={size}
      height={size}
      fill="none"
      stroke="currentColor"
      strokeWidth="1.5"
    >
      <rect x="1" y="1" width="14" height="14" rx="2" />
      <rect
        x="1"
        y="1"
        width="14"
        height="6"
        rx="2"
        fill="currentColor"
        fillOpacity="0.15"
      />
      <path d="M3 10h6M3 12.5h4" />
    </svg>
  );
}

function ArticleImageIcon({ size = 16 }: { size?: number }) {
  return (
    <svg
      viewBox="0 0 16 16"
      width={size}
      height={size}
      fill="none"
      stroke="currentColor"
      strokeWidth="1.5"
    >
      <rect x="1" y="2" width="14" height="10" rx="1" />
      <path d="M1 9l4-3 3 2.5 2-1.5 5 4" strokeOpacity="0.7" />
      <circle cx="5" cy="5.5" r="1" fill="currentColor" stroke="none" />
    </svg>
  );
}

function ArticleTitleIcon({ size = 16 }: { size?: number }) {
  return (
    <svg
      viewBox="0 0 16 16"
      width={size}
      height={size}
      fill="none"
      stroke="currentColor"
      strokeWidth="1.5"
    >
      <path d="M2 4h12M2 4v8" />
      <path d="M5 8h6" strokeOpacity="0.5" />
      <path d="M5 11h4" strokeOpacity="0.3" />
    </svg>
  );
}

function ArticleExcerptIcon({ size = 16 }: { size?: number }) {
  return (
    <svg
      viewBox="0 0 16 16"
      width={size}
      height={size}
      fill="none"
      stroke="currentColor"
      strokeWidth="1.5"
    >
      <path d="M2 4h12" />
      <path d="M2 7h12" />
      <path d="M2 10h8" />
    </svg>
  );
}

function ArticleDateIcon({ size = 16 }: { size?: number }) {
  return (
    <svg
      viewBox="0 0 16 16"
      width={size}
      height={size}
      fill="none"
      stroke="currentColor"
      strokeWidth="1.5"
    >
      <rect x="1" y="2" width="14" height="13" rx="1" />
      <path d="M1 6h14" />
      <path d="M5 1v3M11 1v3" />
      <path d="M4 9h2M7 9h2M10 9h2M4 12h2M7 12h2" strokeOpacity="0.7" />
    </svg>
  );
}

function ArticleTagIcon({ size = 16 }: { size?: number }) {
  return (
    <svg
      viewBox="0 0 16 16"
      width={size}
      height={size}
      fill="none"
      stroke="currentColor"
      strokeWidth="1.5"
    >
      <rect x="1" y="4" width="9" height="8" rx="2" />
      <path d="M10 6l4 2-4 2" />
    </svg>
  );
}

function ArticleBodyIcon({ size = 16 }: { size?: number }) {
  return (
    <svg
      viewBox="0 0 16 16"
      width={size}
      height={size}
      fill="none"
      stroke="currentColor"
      strokeWidth="1.5"
    >
      <rect x="1" y="2" width="14" height="12" rx="2" />
      <path d="M4 5h8M4 8h8M4 11h5" />
    </svg>
  );
}

function EyeIcon({ size = 14 }: { size?: number }) {
  return (
    <svg
      viewBox="0 0 16 16"
      width={size}
      height={size}
      fill="none"
      stroke="currentColor"
      strokeWidth="1.5"
    >
      <path d="M1 8s3-5 7-5 7 5 7 5-3 5-7 5-7-5-7-5z" />
      <circle cx="8" cy="8" r="1.5" />
    </svg>
  );
}
function EyeOffIcon({ size = 14 }: { size?: number }) {
  return (
    <svg
      viewBox="0 0 16 16"
      width={size}
      height={size}
      fill="none"
      stroke="currentColor"
      strokeWidth="1.5"
    >
      <path d="M2 2l12 12M6.5 6.5A2 2 0 0011 9.5M4 4.5C2.5 5.8 1 8 1 8s3 5 7 5c1.2 0 2.3-.3 3.3-.9M9 3.2C9.7 3.1 10.3 3 11 3c4 0 4 5 4 5s-.8 1.5-2 2.7" />
    </svg>
  );
}
function GripIcon({ size = 12 }: { size?: number }) {
  return (
    <svg viewBox="0 0 10 14" width={size} height={size} fill="currentColor">
      <circle cx="3" cy="2" r="1" />
      <circle cx="7" cy="2" r="1" />
      <circle cx="3" cy="6" r="1" />
      <circle cx="7" cy="6" r="1" />
      <circle cx="3" cy="10" r="1" />
      <circle cx="7" cy="10" r="1" />
    </svg>
  );
}

function DuplicateIcon({ size = 12 }: { size?: number }) {
  return (
    <svg
      viewBox="0 0 16 16"
      width={size}
      height={size}
      fill="none"
      stroke="currentColor"
      strokeWidth="1.5"
    >
      <rect x="5.5" y="5.5" width="8" height="8" rx="1.5" />
      <path d="M10.5 3.5v-1a1 1 0 0 0-1-1h-7a1 1 0 0 0-1 1v7a1 1 0 0 0 1 1h1" />
    </svg>
  );
}

function PencilIcon({ size = 12 }: { size?: number }) {
  return (
    <svg
      viewBox="0 0 16 16"
      width={size}
      height={size}
      fill="none"
      stroke="currentColor"
      strokeWidth="1.5"
    >
      <path d="M2.5 13.5l1-3.5 7.5-7.5 2.5 2.5L6 12.5z" />
    </svg>
  );
}

function PatternIcon({ size = 12 }: { size?: number }) {
  return (
    <svg
      viewBox="0 0 16 16"
      width={size}
      height={size}
      fill="none"
      stroke="currentColor"
      strokeWidth="1.5"
    >
      <path d="M4 1.5h8a.5.5 0 0 1 .5.5v12.5L8 11l-4.5 3.5V2a.5.5 0 0 1 .5-.5z" />
    </svg>
  );
}

function TrashIcon({ size = 12 }: { size?: number }) {
  return (
    <svg
      viewBox="0 0 16 16"
      width={size}
      height={size}
      fill="none"
      stroke="currentColor"
      strokeWidth="1.5"
    >
      <path d="M2 4h12M5 4V3h6v1M6 7v5M10 7v5M3 4l1 9h8l1-9" />
    </svg>
  );
}

function ProductCardIcon({ size = 16 }: { size?: number }) {
  return (
    <svg
      viewBox="0 0 16 16"
      width={size}
      height={size}
      fill="none"
      stroke="currentColor"
      strokeWidth="1.5"
    >
      <rect x="2" y="1" width="12" height="14" rx="2" />
      <rect
        x="4"
        y="3"
        width="8"
        height="6"
        rx="1"
        fill="currentColor"
        fillOpacity="0.15"
      />
      <path d="M4 11.5h5M4 13h3" />
    </svg>
  );
}

function ProductPriceIcon({ size = 16 }: { size?: number }) {
  return (
    <svg
      viewBox="0 0 16 16"
      width={size}
      height={size}
      fill="none"
      stroke="currentColor"
      strokeWidth="1.5"
    >
      <path d="M8.5 1.5H14.5V7.5L7.5 14.5L1.5 8.5Z" />
      <circle cx="11.5" cy="4.5" r="1" fill="currentColor" />
    </svg>
  );
}

function ClockIcon({ size = 16 }: { size?: number }) {
  return (
    <svg
      viewBox="0 0 16 16"
      width={size}
      height={size}
      fill="none"
      stroke="currentColor"
      strokeWidth="1.5"
    >
      <circle cx="8" cy="8" r="6.5" />
      <path d="M8 4.5V8l2.5 1.5" />
    </svg>
  );
}

function ProductSkuIcon({ size = 16 }: { size?: number }) {
  return (
    <svg
      viewBox="0 0 16 16"
      width={size}
      height={size}
      fill="none"
      stroke="currentColor"
      strokeWidth="1.5"
    >
      <path d="M2 3v10M4.5 3v10M7 3v10M10 3v10M12 3v10M14 3v10" />
    </svg>
  );
}
