/**
 * Shared block-editor primitives used by both PageBlockBuilder (custom pages)
 * and HomeBuilderPage (home page).
 *
 * Everything here is layout-only — no translatable text fields — so it works
 * regardless of whether the parent block uses PageBlock or HomeBlock.
 */
import {
  type ReactNode,
  useRef,
  useState,
  useEffect,
  useCallback,
} from "react";
import { createPortal } from "react-dom";
import { ColorRow } from "./wysiwyg/InspectorShared";
import { MediaPickerModal } from "./MediaPickerModal";
import type { BlockType } from "../../api/types";

// ── Block labels ──────────────────────────────────────────────────────────────

export const BLOCK_LABELS: Record<BlockType, string> = {
  hero: "Hero",
  gallery: "Gallery",
  "featured-articles": "Featured Articles",
  "latest-articles": "Latest Articles",
  "cta-band": "CTA Band",
  "rich-text": "Rich Text",
  "image-text": "Image + Text",
  testimonials: "Testimonials",
  newsletter: "Newsletter Subscribe",
  "contact-form": "Contact Form",
  container: "Container",
  slideshow: "Slideshow",
  text: "Text",
  image: "Image",
  video: "Video",
  button: "Button",
  "nav-links": "Navigation",
  "subnav-links": "Sub-navigation",
  "single-nav-item": "Nav Item",
  "social-links": "Social Links",
  "single-social-link": "Social Link",
  "preset-nav": "Header Preset",
  "preset-footer": "Footer Preset",
  "article-grid": "Article Grid",
  "article-card": "Article Card",
  "article-image": "Article Image",
  "article-title": "Article Title",
  "article-excerpt": "Article Excerpt",
  "article-date": "Article Date",
  "article-tag": "Article Tag",
  "article-body": "Article Body",
  "product-grid": "Product Grid",
  "product-card": "Product Card",
  "product-image": "Product Image",
  "product-title": "Product Title",
  "product-price": "Product Price",
  "product-excerpt": "Product Excerpt",
  "product-category": "Product Category",
  "product-sku": "Product SKU",
  "product-duration": "Product Duration",
  "product-gallery": "Product Gallery",
  "product-description": "Product Description",
  "product-buy": "Buy Box",
  booking: "Booking",
  "cart-icon": "Cart Icon",
  search: "Search",
};

export function applyGalleryDefaults(config: Record<string, unknown>): void {
  config.items = [];
  config.columns = 3;
  config.imageHeight = 280;
  config.lightbox = true;
  config.elementId = null;
  config.customStyle = null;
}

// ── Default configs ───────────────────────────────────────────────────────────

export function applyTextDefaults(config: Record<string, unknown>): void {
  config.tag = "p";
  config.content = "";
  config.fontSize = null;
  config.fontWeight = "normal";
  config.textAlign = "left";
  config.color = null;
  config.italic = false;
  config.letterSpacing = 0; // 1/100 em units (0 = normal, 10 = 0.10em)
  config.lineHeight = null; // null = CSS default
  config.textTransform = "none";
  config.textDecoration = "none";
  config.bgColor = null;
  config.paddingTop = 0;
  config.paddingBottom = 0;
  config.paddingLeft = 0;
  config.paddingRight = 0;
  config.marginTop = 0;
  config.marginBottom = 0;
  config.marginLeft = 0;
  config.marginRight = 0;
  config.maxWidth = "";
  config.minHeight = 0;
  config.elementId = "";
  config.customStyle = "";
  applyAnimationDefaults(config);
}

export function applyButtonDefaults(config: Record<string, unknown>): void {
  config.label = "Click Me";
  config.href = "";
  config.target = "_self";
  config.variant = "filled"; // "filled" | "outline" | "ghost"
  config.size = "md"; // "sm" | "md" | "lg"
  config.align = "left"; // "left" | "center" | "right"
  config.bgColor = null; // null = theme accent
  config.textColor = null; // null = auto
  config.borderColor = null; // null = auto
  config.borderRadius = 6;
  config.fontWeight = "semibold";
  config.paddingTop = 0;
  config.paddingBottom = 0;
  config.paddingLeft = 0;
  config.paddingRight = 0;
  config.marginTop = 0;
  config.marginBottom = 0;
  config.marginLeft = 0;
  config.marginRight = 0;
  config.elementId = "";
  config.customStyle = "";
  applyAnimationDefaults(config);
}

export function applyImageDefaults(config: Record<string, unknown>): void {
  config.src = null;
  config.alt = "";
  config.width = "w-full";
  config.height = "h-auto";
  config.objectFit = "cover";
  config.aspectRatio = "auto";
  config.borderRadius = 0;
  config.paddingTop = 0;
  config.paddingBottom = 0;
  config.paddingLeft = 0;
  config.paddingRight = 0;
  config.marginTop = 0;
  config.marginBottom = 0;
  config.marginLeft = 0;
  config.marginRight = 0;
  config.elementId = "";
  config.customStyle = "";
  applyAnimationDefaults(config);
}

export function applyVideoDefaults(config: Record<string, unknown>): void {
  config.url = "";
  config.title = "";
  config.caption = "";
  config.aspectRatio = "16 / 9";
  config.autoplay = false;
  config.controls = true;
  config.elementId = "";
  config.customStyle = "";
}

export function applyContactFormDefaults(
  config: Record<string, unknown>,
): void {
  config.columns = 1;
  config.showLastName = true;
  config.showCompany = true;
  config.showPhone = true;
  config.messageRows = 5;
  config.elementId = null;
  config.customStyle = null;
}

export function applyContainerDefaults(config: Record<string, unknown>): void {
  config.direction = "row";
  config.wrap = "nowrap";
  config.justify = "start";
  config.align = "start";
  config.width = "w-full";
  config.height = "h-auto";
  config.gapX = 4;
  config.gapY = 4;
  config.paddingTop = 6;
  config.paddingBottom = 6;
  config.paddingLeft = 6;
  config.paddingRight = 6;
  config.marginTop = 0;
  config.marginBottom = 0;
  config.marginLeft = 0;
  config.marginRight = 0;
  config.backgroundColor = null;
  config.backgroundImage = null;
  config.backgroundSize = "cover";
  config.backgroundPosition = "center";
  config.backgroundOverlay = null;
  config.borderRadius = 0;
  config.textColor = null;
  config.customStyle = null;
  config.elementId = null;
  applyAnimationDefaults(config);
}

export function applySlideshowDefaults(config: Record<string, unknown>): void {
  config.width = "w-full";
  config.height = "h-96";
  config.direction = "horizontal";
  config.transition = "slide";
  config.duration = 500;
  config.easing = "ease-in-out";
  config.autoAdvance = 0;
  config.loop = true;
  config.showArrows = true;
  config.showDots = true;
  config.swipe = true;
}

/** Adds per-block animation fields to any config object. */
export function applyAnimationDefaults(config: Record<string, unknown>): void {
  config.animation = null; // null | AnimationType  (null = disabled)
  config.animTrigger = "scroll"; // 'scroll' | 'load' | 'hover' | 'click'
  config.animDuration = 600;
  config.animEasing = "ease-out";
  config.animDelay = 0;
  config.animOnce = true;
}

/** All supported animation keyframe names (must match tailwind.config.js). */
export const ANIMATION_TYPES = [
  "none",
  "fade-in",
  "slide-up",
  "slide-down",
  "slide-left",
  "slide-right",
  "scale-in",
  "scale-out",
  "blur-in",
] as const;

export type AnimationType = (typeof ANIMATION_TYPES)[number];

export const EASING_OPTIONS = [
  "ease",
  "ease-in",
  "ease-out",
  "ease-in-out",
  "linear",
] as const;

export type EasingOption = (typeof EASING_OPTIONS)[number];

export function applyNavLinksDefaults(config: Record<string, unknown>): void {
  config.dropdown_style = "simple"; // "simple" | "mega"
  config.show_language_switcher = true;
  config.link_color = null;
  config.bg_color = null;
  config.sticky = true;
}

export function applySubnavLinksDefaults(
  config: Record<string, unknown>,
): void {
  config.source = "nav"; // "nav" | "footer"
  config.parent_key = "";
  config.layout = "vertical"; // "vertical" | "horizontal" | "grid"
  config.link_color = null;
  config.children = "hide"; // "hide" | "show" | "expand" | "dropdown"
  config.open_current = true; // expand: the current section starts open
  // Top-level link text; null keeps the defaults (text-sm, gap-4).
  config.font_size = null; // px
  config.text_transform = "none"; // "none" | "uppercase" | "capitalize"
  config.letter_spacing = null; // em
  config.font_weight = null; // 400 | 500 | 600 | 700
  config.gap = null; // Tailwind gap step
  config.elementId = "";
  config.customClass = "";
}

export function applySingleNavItemDefaults(
  config: Record<string, unknown>,
): void {
  config.source = "nav"; // "nav" | "footer"
  config.link_key = "";
  config.render_as = "link"; // "link" | "button"
  config.link_color = null;
}

export function applySocialLinksDefaults(
  config: Record<string, unknown>,
): void {
  config.show_icons = true;
  config.icon_style = "outline"; // "outline" | "filled"
  config.layout = "horizontal"; // "horizontal" | "vertical"
  config.link_color = null;
  config.hover_color = null;
}

export function applySingleSocialLinkDefaults(
  config: Record<string, unknown>,
): void {
  config.platform = "";
  config.show_icon = true;
  config.link_color = null;
  config.hover_color = null;
}

export function applyArticleGridDefaults(
  config: Record<string, unknown>,
): void {
  config.source = "latest"; // "latest" | "featured" | "tag"
  config.tag_filter = ""; // used when source="tag"
  config.max_count = 6;
  config.grid_cols = 3;
  config.gap = 6;
  config.show_view_all = true;
  config.padding_top = 10;
  config.padding_bottom = 10;
}

export function applyArticleCardDefaults(
  config: Record<string, unknown>,
): void {
  // Layout — same keys as ContainerInspector (camelCase)
  config.direction = "col";
  config.wrap = "nowrap";
  config.justify = "start";
  config.align = "start";
  config.width = "w-full";
  config.height = "h-auto";
  config.gapX = 0;
  config.gapY = 2;
  config.paddingTop = 2;
  config.paddingBottom = 2;
  config.paddingLeft = 2;
  config.paddingRight = 2;
  config.marginTop = 0;
  config.marginBottom = 0;
  config.marginLeft = 0;
  config.marginRight = 0;
  config.backgroundColor = null;
  config.borderRadius = 8;
  config.textColor = null;
  config.customStyle = null;
  config.elementId = null;
  // Standalone article binding — id of the article to show when not inside a
  // grid (older layouts may carry articleSlug instead; the site falls back to it)
  config.articleId = null;
}

export function applyArticleImageDefaults(
  config: Record<string, unknown>,
): void {
  // Extends image block config — same camelCase keys as ImageInspector
  config.aspectRatio = "16/9"; // "16/9" | "4/3" | "3/2" | "1/1"
  config.objectFit = "cover";
  config.borderRadius = 0;
  config.paddingTop = 0;
  config.paddingBottom = 0;
  config.paddingLeft = 0;
  config.paddingRight = 0;
  config.marginTop = 0;
  config.marginBottom = 0;
  config.marginLeft = 0;
  config.marginRight = 0;
}

export function applyArticleTitleDefaults(
  config: Record<string, unknown>,
): void {
  // Extends text block config — same camelCase keys as TextInspector
  config.tag = "h3";
  config.fontWeight = "bold";
  config.fontSize = null;
  config.textAlign = "left";
  config.color = null; // null = var(--color-text)
  config.paddingTop = 0;
  config.paddingBottom = 0;
  config.paddingLeft = 0;
  config.paddingRight = 0;
  config.marginTop = 0;
  config.marginBottom = 0;
  config.marginLeft = 0;
  config.marginRight = 0;
}

export function applyArticleExcerptDefaults(
  config: Record<string, unknown>,
): void {
  // Extends text block config + lineClamp
  config.tag = "p";
  config.fontWeight = "normal";
  config.fontSize = null;
  config.textAlign = "left";
  config.color = null; // null = var(--color-muted)
  config.lineClamp = 3; // 0 = no clamp
  config.paddingTop = 0;
  config.paddingBottom = 0;
  config.paddingLeft = 0;
  config.paddingRight = 0;
  config.marginTop = 0;
  config.marginBottom = 0;
  config.marginLeft = 0;
  config.marginRight = 0;
}

export function applyArticleDateDefaults(
  config: Record<string, unknown>,
): void {
  // Extends text block config
  config.tag = "p";
  config.fontWeight = "normal";
  config.fontSize = 12;
  config.textAlign = "left";
  config.color = null; // null = var(--color-muted)
  config.paddingTop = 0;
  config.paddingBottom = 0;
  config.paddingLeft = 0;
  config.paddingRight = 0;
  config.marginTop = 0;
  config.marginBottom = 0;
  config.marginLeft = 0;
  config.marginRight = 0;
}

export function applyArticleBodyDefaults(
  config: Record<string, unknown>,
): void {
  // Container-style layout for the article body content area
  config.direction = "col";
  config.wrap = "nowrap";
  config.justify = "start";
  config.align = "start";
  config.width = "w-full";
  config.height = "h-auto";
  config.gapX = 0;
  config.gapY = 0;
  config.paddingTop = 6;
  config.paddingBottom = 6;
  config.paddingLeft = 0;
  config.paddingRight = 0;
  config.marginTop = 0;
  config.marginBottom = 0;
  config.marginLeft = 0;
  config.marginRight = 0;
  config.backgroundColor = null;
  config.borderRadius = 0;
  config.textColor = null;
  config.customStyle = null;
  config.elementId = null;
  config.prose = true;
}

export function applyArticleTagDefaults(config: Record<string, unknown>): void {
  // Extends text block config + tag display style
  config.tag = "p";
  config.fontWeight = "semibold";
  config.fontSize = null;
  config.textAlign = "left";
  config.color = null; // null = var(--color-accent)
  config.bgColor = null; // null = color-mix(accent 10%, transparent)
  config.paddingTop = 0;
  config.paddingBottom = 0;
  config.paddingLeft = 0;
  config.paddingRight = 0;
  config.marginTop = 0;
  config.marginBottom = 0;
  config.marginLeft = 0;
  config.marginRight = 0;
}

// ── Product blocks (defaults match the site partials' fallbacks) ─────────────

export function applyProductGridDefaults(
  config: Record<string, unknown>,
): void {
  config.source = "latest"; // "latest" | "featured" | "category"
  // Used when source="category". An id, not a slug: slugs differ per language.
  // (Older layouts may carry category_slug instead; the site falls back to it.)
  config.category_id = null;
  config.max_count = 6;
  config.grid_cols = 3;
  config.gap = 6;
  config.show_view_all = true;
  config.padding_top = 10;
  config.padding_bottom = 10;
}

export function applyProductCardDefaults(
  config: Record<string, unknown>,
): void {
  // Same container layout as an article card
  applyArticleCardDefaults(config);
  delete config.articleId;
  // Standalone product binding — id of the product to show when not inside a
  // grid (older layouts may carry productSlug instead; the site falls back to it)
  config.productId = null;
}

export function applyProductImageDefaults(
  config: Record<string, unknown>,
): void {
  applyArticleImageDefaults(config);
  config.aspectRatio = "1/1";
}

/** Text-style product fields: the text block's config with a bound content. */
function applyProductTextDefaults(
  config: Record<string, unknown>,
  tag: string,
): void {
  applyTextDefaults(config);
  delete config.content;
  config.tag = tag;
}

export function applyProductTitleDefaults(
  config: Record<string, unknown>,
): void {
  applyProductTextDefaults(config, "h3");
  config.fontWeight = "bold";
}

export function applyProductPriceDefaults(
  config: Record<string, unknown>,
): void {
  applyProductTextDefaults(config, "p");
  config.fontWeight = "semibold";
}

export function applyProductExcerptDefaults(
  config: Record<string, unknown>,
): void {
  applyProductTextDefaults(config, "p");
  config.color = "var(--color-muted)";
  config.lineClamp = 3; // 0 = no clamp
}

export function applyProductCategoryDefaults(
  config: Record<string, unknown>,
): void {
  applyProductTextDefaults(config, "p");
  config.color = "var(--color-muted)";
}

export function applyProductSkuDefaults(
  config: Record<string, unknown>,
): void {
  applyProductTextDefaults(config, "p");
  config.color = "var(--color-muted)";
}

/** product-duration: the session length of a bookable product (booking_duration). */
export function applyProductDurationDefaults(
  config: Record<string, unknown>,
): void {
  applyProductTextDefaults(config, "p");
  config.color = "var(--color-muted)";
}

/** product-buy: options, quantity and "Add to cart" (shop.js wires it). */
export function applyProductBuyDefaults(config: Record<string, unknown>): void {
  config.buttonStyle = "primary"; // "primary" | "outline"
  config.showQuantity = true;
  config.elementId = "";
  config.customClass = "";
}

/** booking: person, date, time and "Book" for a bookable product (booking.js). */
export function applyBookingDefaults(config: Record<string, unknown>): void {
  config.elementId = "";
  config.customClass = "";
}

/** cart-icon: opens the cart drawer, with the item count badge. */
export function applyCartIconDefaults(config: Record<string, unknown>): void {
  config.size = "md"; // "sm" | "md" | "lg"
  config.color = null; // null = inherit
  config.elementId = "";
  config.customClass = "";
}

/** search: a product search box with a dropdown of matches (search.js). */
export function applySearchDefaults(config: Record<string, unknown>): void {
  config.size = "md"; // "sm" | "md" | "lg": the box's width
  config.elementId = "";
  config.customClass = "";
}

export function applyProductGalleryDefaults(
  config: Record<string, unknown>,
): void {
  config.height = 480; // px
  config.thumbs = true;
  config.rounded = "xl"; // none | sm | md | lg | xl | 2xl | full
  config.elementId = null;
  config.customStyle = null;
}

export function applyProductDescriptionDefaults(
  config: Record<string, unknown>,
): void {
  // Same container layout as the article body; direction "col" matters: the
  // partial lays out as a row otherwise.
  applyArticleBodyDefaults(config);
}

// ── Icon toggle button (used inside ContainerBlockEditor) ───────────────────

function IconToggle({
  active,
  onClick,
  title,
  children,
}: {
  active: boolean;
  onClick: () => void;
  title: string;
  children: ReactNode;
}) {
  return (
    <button
      type="button"
      title={title}
      onClick={onClick}
      className={`flex-1 flex items-center justify-center p-2 transition-colors ${
        active
          ? "bg-(--color-accent) text-white"
          : "bg-(--color-bg) text-(--color-muted) hover:bg-(--color-bg-surface) hover:text-(--color-text)"
      }`}
    >
      {children}
    </button>
  );
}

// ── Container config popover ──────────────────────────────────────────────────

export function ContainerConfigPopover({
  config,
  setConfig,
  themeColors,
}: {
  config: Record<string, unknown>;
  setConfig: (key: string, value: unknown) => void;
  themeColors?: Record<string, string>;
}) {
  const [open, setOpen] = useState(false);
  const btnRef = useRef<HTMLButtonElement>(null);
  const panelRef = useRef<HTMLDivElement>(null);
  const [pos, setPos] = useState({ top: 0, left: 0, width: 320, maxH: 480 });

  const place = useCallback(() => {
    if (!btnRef.current) return;
    const r = btnRef.current.getBoundingClientRect();
    const panelW = 400;
    const panelMaxH = Math.min(900, window.innerHeight - 80);
    const vw = window.innerWidth;
    const vh = window.innerHeight;
    let left = r.right - panelW;
    if (left < 8) left = 8;
    if (left + panelW > vw - 8) left = vw - panelW - 8;
    // Flip above the button when there isn't enough space below
    const spaceBelow = vh - r.bottom - 8;
    const top =
      spaceBelow >= panelMaxH
        ? r.bottom + 6
        : Math.max(8, r.top - panelMaxH - 6);
    setPos({ top, left, width: panelW, maxH: panelMaxH });
  }, []);

  useEffect(() => {
    if (!open) return;
    place();
    window.addEventListener("scroll", place, true);
    window.addEventListener("resize", place);
    return () => {
      window.removeEventListener("scroll", place, true);
      window.removeEventListener("resize", place);
    };
  }, [open, place]);

  useEffect(() => {
    if (!open) return;
    function onDown(e: MouseEvent) {
      if (
        panelRef.current &&
        !panelRef.current.contains(e.target as Node) &&
        btnRef.current &&
        !btnRef.current.contains(e.target as Node)
      ) {
        setOpen(false);
      }
    }
    document.addEventListener("mousedown", onDown);
    return () => document.removeEventListener("mousedown", onDown);
  }, [open]);

  return (
    <>
      <button
        ref={btnRef}
        type="button"
        onClick={() => setOpen((v) => !v)}
        className={`text-xs hover:underline ${open ? "text-(--color-accent)" : "text-(--color-muted)"}`}
        title="Layout settings"
      >
        ⚙ Layout
      </button>
      {open &&
        createPortal(
          <div
            ref={panelRef}
            style={{
              position: "fixed",
              top: pos.top,
              left: pos.left,
              width: pos.width,
              zIndex: 9999,
              maxHeight: pos.maxH,
            }}
            className="rounded-lg border border-(--color-border) bg-(--color-bg-surface) shadow-xl overflow-y-auto"
          >
            <div className="flex items-center justify-between px-3 py-2 border-b border-(--color-border)">
              <span className="text-xs font-semibold uppercase tracking-wider text-(--color-muted)">
                Container Layout
              </span>
              <button
                type="button"
                onClick={() => setOpen(false)}
                className="text-(--color-muted) hover:text-(--color-text) text-base leading-none"
              >
                ✕
              </button>
            </div>
            <div
              className="p-3 overflow-y-auto"
              style={{ maxHeight: pos.maxH - 48 }}
            >
              <ContainerBlockEditor
                config={config}
                setConfig={setConfig}
                themeColors={themeColors}
              />
            </div>
          </div>,
          document.body,
        )}
    </>
  );
}

// ── Container block editor ────────────────────────────────────────────────────

const CONTAINER_PRESET_WIDTHS = [
  "w-full",
  "w-1/2",
  "w-1/3",
  "w-1/4",
  "w-page",
  "w-prose",
  "w-auto",
  "w-screen",
];
const CONTAINER_PRESET_HEIGHTS = ["h-auto", "h-full", "h-screen"];
function containerParsePx(v: string): number {
  return Math.max(1, parseInt(v.replace("px", ""), 10) || 400);
}

export function ContainerBlockEditor({
  config: c,
  setConfig,
  themeColors,
}: {
  config: Record<string, unknown>;
  setConfig: (key: string, value: unknown) => void;
  themeColors?: Record<string, string>;
}) {
  // Stored as Tailwind integer unit OR "[Npx]" string; shown/entered as pixels.
  const toPx = (val: unknown, def: number): number => {
    if (typeof val === "number") return val * 4;
    if (typeof val === "string") {
      const m = val.match(/^\[(\d+(?:\.\d+)?)px\]$/);
      if (m) return parseFloat(m[1]);
    }
    return def * 4;
  };
  const fromPx = (px: number): number | string => {
    const n = Math.max(0, px);
    if (n === 0) return 0;
    if (Number.isInteger(n) && n % 4 === 0) return n / 4;
    return `[${n}px]`;
  };

  const sLabel =
    "text-[10px] font-semibold uppercase tracking-wider text-(--color-muted) mb-2";
  const subLabel = "text-[11px] text-(--color-muted) mb-1.5";
  const numInput =
    "flex items-center gap-1.5 border border-(--color-border) rounded bg-(--color-bg) px-2 h-8";
  const btnGroup =
    "flex rounded border border-(--color-border) overflow-hidden divide-x divide-(--color-border)";
  const [bgPickerOpen, setBgPickerOpen] = useState(false);

  const cWidth = (c.width as string) ?? "w-full";
  const cHeight = (c.height as string) ?? "h-auto";
  const isCustomCWidth = !CONTAINER_PRESET_WIDTHS.includes(cWidth);
  const isCustomCHeight = !CONTAINER_PRESET_HEIGHTS.includes(cHeight);

  return (
    <div className="divide-y divide-(--color-border)">
      {/* ── SIZING ── */}
      <div className="py-3">
        <p className={sLabel}>Sizing</p>
        <div className="grid grid-cols-2 gap-2">
          <div>
            <label className="block text-[11px] text-(--color-muted) mb-1">
              Width (Fill)
            </label>
            <select
              value={isCustomCWidth ? "__custom__" : cWidth}
              onChange={(e) => {
                if (e.target.value === "__custom__")
                  setConfig("width", "400px");
                else setConfig("width", e.target.value);
              }}
              className="w-full px-2 py-1.5 border border-(--color-border) rounded text-sm bg-(--color-bg)"
            >
              <option value="w-full">Fill Container (100%)</option>
              <option value="w-1/2">Half Width (50%)</option>
              <option value="w-1/3">Third Width (33%)</option>
              <option value="w-1/4">Quarter Width (25%)</option>
              <option value="w-page">Page width (max-w-5xl)</option>
              <option value="w-prose">Reading width (max-w-prose)</option>
              <option value="w-auto">Hug Contents (Auto)</option>
              <option value="w-screen">Full Screen (100vw)</option>
              <option value="__custom__">Custom (px)…</option>
            </select>
            {isCustomCWidth && (
              <input
                type="number"
                min={1}
                step={10}
                placeholder="px"
                className="mt-1 w-full text-sm border border-(--color-border) rounded px-2 py-1.5 bg-(--color-bg)"
                value={containerParsePx(cWidth)}
                onChange={(e) => setConfig("width", `${e.target.value}px`)}
              />
            )}
          </div>
          <div>
            <label className="block text-[11px] text-(--color-muted) mb-1">
              Height
            </label>
            <select
              value={isCustomCHeight ? "__custom__" : cHeight}
              onChange={(e) => {
                if (e.target.value === "__custom__")
                  setConfig("height", "400px");
                else setConfig("height", e.target.value);
              }}
              className="w-full px-2 py-1.5 border border-(--color-border) rounded text-sm bg-(--color-bg)"
            >
              <option value="h-auto">Hug Contents (Auto)</option>
              <option value="h-full">Fill Container (100%)</option>
              <option value="h-screen">Full Screen (100vh)</option>
              <option value="__custom__">Custom (px)…</option>
            </select>
            {isCustomCHeight && (
              <input
                type="number"
                min={1}
                step={10}
                placeholder="px"
                className="mt-1 w-full text-sm border border-(--color-border) rounded px-2 py-1.5 bg-(--color-bg)"
                value={containerParsePx(cHeight)}
                onChange={(e) => setConfig("height", `${e.target.value}px`)}
              />
            )}
          </div>
        </div>
      </div>

      {/* ── LAYOUT (FLEX) ── */}
      <div className="py-3 space-y-3">
        <p className={sLabel}>Layout (Flex)</p>

        {/* Direction & Wrap — 4 icon buttons in one row */}
        <div>
          <p className={subLabel}>Direction & Wrap</p>
          <div className={btnGroup}>
            <IconToggle
              active={c.direction === "col"}
              onClick={() => setConfig("direction", "col")}
              title="Column (Vertical)"
            >
              <svg
                viewBox="0 0 16 16"
                width={16}
                height={16}
                fill="none"
                stroke="currentColor"
                strokeWidth="1.5"
              >
                <path d="M8 2v12M5 11l3 3 3-3" />
              </svg>
            </IconToggle>
            <IconToggle
              active={(c.direction ?? "row") === "row"}
              onClick={() => setConfig("direction", "row")}
              title="Row (Horizontal)"
            >
              <svg
                viewBox="0 0 16 16"
                width={16}
                height={16}
                fill="none"
                stroke="currentColor"
                strokeWidth="1.5"
              >
                <path d="M2 8h12M11 5l3 3-3 3" />
              </svg>
            </IconToggle>
            <IconToggle
              active={(c.wrap ?? "nowrap") === "nowrap"}
              onClick={() => setConfig("wrap", "nowrap")}
              title="Don't Wrap"
            >
              <svg
                viewBox="0 0 16 16"
                width={16}
                height={16}
                fill="none"
                stroke="currentColor"
                strokeWidth="1.5"
              >
                <path d="M2 8h12" />
              </svg>
            </IconToggle>
            <IconToggle
              active={c.wrap === "wrap"}
              onClick={() => setConfig("wrap", "wrap")}
              title="Wrap Children"
            >
              <svg
                viewBox="0 0 16 16"
                width={16}
                height={16}
                fill="none"
                stroke="currentColor"
                strokeWidth="1.5"
              >
                <path d="M2 5h10a3 3 0 010 6H8m2-2l-2 2 2 2" />
              </svg>
            </IconToggle>
          </div>
        </div>

        {/* Justify + Align side by side */}
        <div className="grid grid-cols-2 gap-2">
          <div>
            <p className={subLabel}>Justify (Distribution)</p>
            <div className={btnGroup}>
              {(["start", "center", "end", "between"] as const).map((val) => (
                <IconToggle
                  key={val}
                  active={(c.justify ?? "start") === val}
                  onClick={() => setConfig("justify", val)}
                  title={`Justify ${val}`}
                >
                  <svg
                    viewBox="0 0 16 16"
                    width={16}
                    height={16}
                    fill="currentColor"
                  >
                    {val === "start" && (
                      <>
                        <rect x="2" y="4" width="4" height="8" rx="1" />
                        <rect x="7" y="4" width="4" height="8" rx="1" />
                      </>
                    )}
                    {val === "center" && (
                      <>
                        <rect x="3.5" y="4" width="4" height="8" rx="1" />
                        <rect x="8.5" y="4" width="4" height="8" rx="1" />
                      </>
                    )}
                    {val === "end" && (
                      <>
                        <rect x="5" y="4" width="4" height="8" rx="1" />
                        <rect x="10" y="4" width="4" height="8" rx="1" />
                      </>
                    )}
                    {val === "between" && (
                      <>
                        <rect x="1" y="4" width="4" height="8" rx="1" />
                        <rect x="11" y="4" width="4" height="8" rx="1" />
                      </>
                    )}
                  </svg>
                </IconToggle>
              ))}
            </div>
          </div>
          <div>
            <p className={subLabel}>Align (Cross-axis)</p>
            <div className={btnGroup}>
              {(["start", "center", "end", "stretch"] as const).map((val) => (
                <IconToggle
                  key={val}
                  active={(c.align ?? "start") === val}
                  onClick={() => setConfig("align", val)}
                  title={`Align ${val}`}
                >
                  <svg
                    viewBox="0 0 16 16"
                    width={16}
                    height={16}
                    fill="currentColor"
                  >
                    {val === "start" && (
                      <>
                        <rect x="4" y="2" width="8" height="3" rx="1" />
                        <rect x="4" y="6" width="8" height="3" rx="1" />
                      </>
                    )}
                    {val === "center" && (
                      <>
                        <rect x="4" y="4.5" width="8" height="3" rx="1" />
                        <rect x="4" y="8.5" width="8" height="3" rx="1" />
                      </>
                    )}
                    {val === "end" && (
                      <>
                        <rect x="4" y="7" width="8" height="3" rx="1" />
                        <rect x="4" y="11" width="8" height="3" rx="1" />
                      </>
                    )}
                    {val === "stretch" && (
                      <>
                        <rect x="4" y="2" width="8" height="5" rx="1" />
                        <rect x="4" y="9" width="8" height="5" rx="1" />
                      </>
                    )}
                  </svg>
                </IconToggle>
              ))}
            </div>
          </div>
        </div>

        {/* Gap between children */}
        <div>
          <p className={subLabel}>Gap between children</p>
          <div className="grid grid-cols-2 gap-2">
            <div className={numInput}>
              <svg
                viewBox="0 0 16 16"
                width={14}
                height={14}
                fill="none"
                stroke="currentColor"
                strokeWidth="1.5"
                className="shrink-0 text-(--color-muted)"
              >
                <path d="M2 8h12M5 5v6m6-6v6" />
              </svg>
              <input
                type="number"
                min={0}
                max={384}
                value={toPx(c.gapX, 4)}
                onChange={(e) =>
                  setConfig("gapX", fromPx(Number(e.target.value)))
                }
                className="flex-1 min-w-0 bg-transparent border-none text-sm outline-none"
              />
              <span className="text-xs text-(--color-muted) shrink-0">px</span>
            </div>
            <div className={numInput}>
              <svg
                viewBox="0 0 16 16"
                width={14}
                height={14}
                fill="none"
                stroke="currentColor"
                strokeWidth="1.5"
                className="shrink-0 text-(--color-muted)"
              >
                <path d="M8 2v12M5 5h6m-6 6h6" />
              </svg>
              <input
                type="number"
                min={0}
                max={384}
                value={toPx(c.gapY, 4)}
                onChange={(e) =>
                  setConfig("gapY", fromPx(Number(e.target.value)))
                }
                className="flex-1 min-w-0 bg-transparent border-none text-sm outline-none"
              />
              <span className="text-xs text-(--color-muted) shrink-0">px</span>
            </div>
          </div>
        </div>
      </div>

      {/* ── INNER SPACING (PADDING) ── */}
      <div className="py-3">
        <p className={sLabel}>Inner Spacing (Padding)</p>
        <div className="grid grid-cols-2 gap-2 mb-2">
          {(["paddingTop", "paddingBottom"] as const).map((key) => (
            <div key={key} className={numInput}>
              <span className="text-xs text-(--color-muted) shrink-0 w-6">
                {key === "paddingTop" ? "Top" : "Btm"}
              </span>
              <input
                type="number"
                min={0}
                max={384}
                value={toPx(c[key], 6)}
                onChange={(e) => setConfig(key, fromPx(Number(e.target.value)))}
                className="flex-1 min-w-0 bg-transparent border-none text-sm outline-none"
              />
            </div>
          ))}
        </div>
        <div className="grid grid-cols-2 gap-2">
          {(["paddingLeft", "paddingRight"] as const).map((key) => (
            <div key={key} className={numInput}>
              <span className="text-xs text-(--color-muted) shrink-0 w-6">
                {key === "paddingLeft" ? "Left" : "Rgt"}
              </span>
              <input
                type="number"
                min={0}
                max={384}
                value={toPx(c[key], 6)}
                onChange={(e) => setConfig(key, fromPx(Number(e.target.value)))}
                className="flex-1 min-w-0 bg-transparent border-none text-sm outline-none"
              />
            </div>
          ))}
        </div>
      </div>

      {/* ── OUTER SPACING (MARGIN) ── */}
      <div className="py-3">
        <p className={sLabel}>Outer Spacing (Margin)</p>
        <div className="grid grid-cols-2 gap-2 mb-2">
          {(["marginTop", "marginBottom"] as const).map((key) => (
            <div key={key} className={numInput}>
              <span className="text-xs text-(--color-muted) shrink-0 w-6">
                {key === "marginTop" ? "Top" : "Btm"}
              </span>
              <input
                type="number"
                min={0}
                max={384}
                value={toPx(c[key], 0)}
                onChange={(e) => setConfig(key, fromPx(Number(e.target.value)))}
                className="flex-1 min-w-0 bg-transparent border-none text-sm outline-none"
              />
            </div>
          ))}
        </div>
        <div className="grid grid-cols-2 gap-2">
          {(["marginLeft", "marginRight"] as const).map((key) => (
            <div key={key} className={numInput}>
              <span className="text-xs text-(--color-muted) shrink-0 w-6">
                {key === "marginLeft" ? "Left" : "Rgt"}
              </span>
              <input
                type="number"
                min={0}
                max={384}
                value={toPx(c[key], 0)}
                onChange={(e) => setConfig(key, fromPx(Number(e.target.value)))}
                className="flex-1 min-w-0 bg-transparent border-none text-sm outline-none"
              />
            </div>
          ))}
        </div>
      </div>

      {/* ── BACKGROUND ── */}
      <div className="py-3 space-y-3">
        <p className={sLabel}>Background</p>

        {/* Color row */}
        <div>
          <ColorRow
            label="Background / Fill"
            value={(c.backgroundColor as string) ?? null}
            placeholder="None"
            onChange={(v) => setConfig("backgroundColor", v)}
            themeColors={themeColors}
          />
        </div>

        {/* Background image URL */}
        <div>
          <p className={subLabel}>Image</p>
          {!!(c.backgroundImage as string) && (
            <img
              src={c.backgroundImage as string}
              alt=""
              className="w-full rounded border border-(--color-border) mb-2 object-cover"
              style={{ maxHeight: 80 }}
            />
          )}
          <div className="flex gap-2">
            <button
              type="button"
              onClick={() => setBgPickerOpen(true)}
              className="flex-1 px-3 py-1.5 text-xs border border-(--color-border) rounded hover:bg-(--color-bg-surface) transition-colors"
            >
              {c.backgroundImage ? "Change image" : "Pick from library"}
            </button>
            {!!(c.backgroundImage as string) && (
              <button
                type="button"
                onClick={() => setConfig("backgroundImage", null)}
                className="px-2 py-1.5 text-xs text-(--color-destructive) border border-(--color-border) rounded hover:bg-(--color-bg-surface)"
              >
                Remove
              </button>
            )}
          </div>
          {bgPickerOpen && (
            <MediaPickerModal
              onSelect={(file) => {
                setConfig("backgroundImage", `/uploads/${file.filename}`);
                setBgPickerOpen(false);
              }}
              onClose={() => setBgPickerOpen(false)}
            />
          )}
        </div>

        {/* Size + Position (only shown when an image is set) */}
        {!!(c.backgroundImage as string) && (
          <div className="grid grid-cols-2 gap-2">
            <div>
              <p className={subLabel}>Size</p>
              <select
                value={(c.backgroundSize as string) ?? "cover"}
                onChange={(e) => setConfig("backgroundSize", e.target.value)}
                className="w-full px-2 py-1.5 border border-(--color-border) rounded text-sm bg-(--color-bg)"
              >
                <option value="cover">Cover</option>
                <option value="contain">Contain</option>
                <option value="auto">Auto</option>
                <option value="100% 100%">Stretch (100%)</option>
              </select>
            </div>
            <div>
              <p className={subLabel}>Position</p>
              <select
                value={(c.backgroundPosition as string) ?? "center"}
                onChange={(e) =>
                  setConfig("backgroundPosition", e.target.value)
                }
                className="w-full px-2 py-1.5 border border-(--color-border) rounded text-sm bg-(--color-bg)"
              >
                <option value="center">Center</option>
                <option value="top">Top</option>
                <option value="bottom">Bottom</option>
                <option value="left">Left</option>
                <option value="right">Right</option>
                <option value="top left">Top Left</option>
                <option value="top right">Top Right</option>
                <option value="bottom left">Bottom Left</option>
                <option value="bottom right">Bottom Right</option>
              </select>
            </div>
          </div>
        )}

        {/* Overlay colour (only shown when an image is set) */}
        {!!(c.backgroundImage as string) && (
          <div>
            <ColorRow
              label="Overlay (tint / scrim)"
              value={(c.backgroundOverlay as string) ?? null}
              placeholder="None  e.g. #00000080"
              onChange={(v) => setConfig("backgroundOverlay", v)}
              themeColors={themeColors}
            />
            <p className="text-[10px] text-(--color-muted) mt-1">
              Use 8-digit hex for opacity, e.g. <code>#00000080</code> = 50%
              black
            </p>
          </div>
        )}

        {/* Border radius */}
        <div>
          <p className={subLabel}>Border Radius (px)</p>
          <div className={numInput}>
            <input
              type="number"
              min={0}
              max={999}
              value={(c.borderRadius as number) ?? 0}
              onChange={(e) =>
                setConfig("borderRadius", Number(e.target.value))
              }
              className="flex-1 min-w-0 bg-transparent border-none text-sm outline-none"
            />
            <span className="text-xs text-(--color-muted) shrink-0">px</span>
          </div>
        </div>

        {/* Text color */}
        <div>
          <ColorRow
            label="Text Color"
            value={(c.textColor as string) ?? null}
            placeholder="Inherit"
            onChange={(v) => setConfig("textColor", v)}
            themeColors={themeColors}
          />
        </div>
      </div>

      {/* ── ADVANCED ── */}
      <div className="py-3 space-y-3">
        <p className={sLabel}>Advanced</p>

        {/* Element ID */}
        <div>
          <label className="block text-[11px] text-(--color-muted) mb-1">
            Element ID
          </label>
          <input
            type="text"
            placeholder="e.g. features, hero-section"
            value={(c.elementId as string) ?? ""}
            onChange={(e) => setConfig("elementId", e.target.value || null)}
            className="w-full px-2 py-1.5 border border-(--color-border) rounded text-sm bg-(--color-bg) font-mono"
          />
          <p className="text-[10px] text-(--color-muted) mt-1">
            Allows linking with <code>#id</code> anchors
          </p>
        </div>

        {/* CSS classes */}
        <div>
          <label className="block text-[11px] text-(--color-muted) mb-1">
            CSS classes
          </label>
          <input
            type="text"
            placeholder="e.g. card-soft highlight"
            value={(c.customClass as string) ?? ""}
            onChange={(e) => setConfig("customClass", e.target.value || null)}
            className="w-full px-2 py-1.5 border border-(--color-border) rounded text-sm bg-(--color-bg) font-mono"
            spellCheck={false}
          />
          <p className="text-[10px] text-(--color-muted) mt-1">
            Use classes defined in Settings → Custom Code.
          </p>
        </div>

        {/* Custom style */}
        <div>
          <label className="block text-[11px] text-(--color-muted) mb-1">
            Custom CSS (inline style)
          </label>
          <textarea
            rows={3}
            placeholder="e.g. box-shadow: 0 4px 24px #0004; min-height: 400px"
            value={(c.customStyle as string) ?? ""}
            onChange={(e) => setConfig("customStyle", e.target.value || null)}
            className="w-full px-2 py-1.5 border border-(--color-border) rounded text-sm bg-(--color-bg) font-mono resize-y"
          />
        </div>
      </div>
    </div>
  );
}

// ── Add-block modal ───────────────────────────────────────────────────────────

const PALETTE_GROUPS: { label: string; types: BlockType[] }[] = [
  { label: "Layout", types: ["container"] },
  { label: "Content", types: ["text", "image", "video"] },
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
    ],
  },
];

export function AddBlockModal({
  onSelect,
  onClose,
}: {
  onSelect: (type: BlockType) => void;
  onClose: () => void;
}) {
  return createPortal(
    <div className="fixed inset-0 bg-black/40 z-50 flex items-center justify-center p-4">
      <div className="bg-(--color-bg) rounded-xl shadow-xl w-full max-w-sm p-6">
        <h2 className="text-lg font-bold mb-4">Add block</h2>
        <div className="space-y-4">
          {PALETTE_GROUPS.map((group) => (
            <div key={group.label}>
              <p className="text-[10px] font-semibold uppercase tracking-wider text-(--color-muted) mb-2">
                {group.label}
              </p>
              <div className="grid grid-cols-2 gap-2">
                {group.types.map((t) => (
                  <button
                    key={t}
                    onClick={() => onSelect(t)}
                    className="px-3 py-2 rounded border border-(--color-border) text-sm text-left hover:bg-(--color-bg-surface) transition-colors"
                  >
                    {BLOCK_LABELS[t]}
                  </button>
                ))}
              </div>
            </div>
          ))}
        </div>
        <button
          onClick={onClose}
          className="mt-4 text-sm text-(--color-muted) hover:text-(--color-text)"
        >
          Cancel
        </button>
      </div>
    </div>,
    document.body,
  );
}

// ── Simple text field ─────────────────────────────────────────────────────────

export function Field({
  label,
  value,
  onChange,
}: {
  label: string;
  value: string;
  onChange: (v: string) => void;
}) {
  return (
    <div>
      <label className="block text-xs font-medium mb-1">{label}</label>
      <input
        type="text"
        value={value}
        onChange={(e) => onChange(e.target.value)}
        className="w-full px-2 py-1.5 border border-(--color-border) rounded text-sm bg-(--color-bg) focus:outline-none focus:ring-2 focus:ring-(--color-accent)"
      />
    </div>
  );
}
