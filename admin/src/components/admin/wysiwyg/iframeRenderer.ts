/**
 * Converts block data into iframe-ready HTML strings.
 * Pure functions — no React imports.
 */
import type { BlockType, CustomCode } from "../../../api/types";
import { videoEmbedUrl } from "./videoEmbed";
import { translatedConfig, translatedField } from "./blockText";
import { intrinsicSizeAttrs } from "./imageSize";
import type { BuilderMode } from "./blockText";
import { canvasThemeCss } from "../../../utils/theme";
import { formatPrice } from "../../../utils/price";
import { buttonHref, durationText } from "../../../utils/productLinks";
import { canvasHref, isLinkRef } from "../../../utils/linkRefs";

// ── Spacing class helper ──────────────────────────────────────────────────────
// Converts a stored spacing value to a Tailwind class string.
// Integer → "pt-4", "[10px]" string → "pt-[10px]"
function spClass(
  val: unknown,
  prefix: string,
  def: number | string = 0,
): string {
  if (typeof val === "number") return `${prefix}-${val}`;
  if (typeof val === "string" && /^\[\d+(?:\.\d+)?px\]$/.test(val))
    return `${prefix}-${val}`;
  return `${prefix}-${def}`;
}

// ── Loose block interface for rendering (both HomeBlock + PageBlock) ────────────

export interface RenderBlock {
  id: string;
  type: string;
  name?: string;
  visible?: boolean;
  order?: number;
  config: Record<string, unknown>;
  children?: RenderBlock[];
  /** Only present on HomeBlock */
  translations?: Record<string, Record<string, unknown>>;
}

export interface NavSnapLink {
  type?: string;
  label: string;
  labels?: Record<string, string>;
  url: string;
  order?: number;
  children?: NavSnapLink[];
}

export interface NavSnapshot {
  navLinks?: Array<{
    type?: string;
    label: string;
    url: string;
    labels?: Record<string, string>;
    order?: number;
    children?: NavSnapLink[];
  }>;
  footerLinks?: NavSnapLink[];
  socialLinks?: Array<{ platform: string; url: string }>;
}

// ── Public API ────────────────────────────────────────────────────────────────

/** Build the full srcdoc HTML for the WYSIWYG iframe. */
export function buildSrcdoc(
  blocks: RenderBlock[],
  themeVars: Record<string, string>,
  activeLang = "en",
  mode: "home" | "page" | "article" | "product" = "page",
  navSnapshot: NavSnapshot = {},
  articleCtx?: ArticleCtx,
  customCode?: CustomCode,
  productCtx?: ProductCtx,
  shopCurrency?: string,
  categoryNames?: Record<number, string>,
): string {
  const themeStyle = canvasThemeCss(themeVars);
  const customCss = canvasCustomCss(customCode?.css ?? "");
  const customJs = (customCode?.js ?? "").trim()
    ? escapeScriptContent(customCode!.js)
    : "";
  const blocksHtml = renderBlocksHtml(
    blocks,
    activeLang,
    mode,
    navSnapshot,
    articleCtx,
    productCtx,
    shopCurrency,
    categoryNames,
  );

  return `<!DOCTYPE html>
<html lang="${esc(activeLang)}" data-folio-canvas>
<head>
  <meta charset="UTF-8">
  <meta name="viewport" content="width=device-width, initial-scale=1.0">
  <link rel="stylesheet" href="${location.origin}/site-assets/tailwind.css">
  <script src="${location.origin}/site-assets/animations.js" defer></script>
  <script src="${location.origin}/site-assets/slideshow.js" defer></script>
  <style id="wysiwyg-site-mirror">
    ${themeStyle}
    body { margin: 0; padding: 0; font-family: var(--font-body, var(--font-fallback, system-ui)); color: var(--color-text, #111); background-color: var(--color-bg, #fff); }
    h1, h2, h3, h4, h5, h6 { font-family: var(--font-heading, var(--font-body, var(--font-fallback, system-ui))); }
    .contact-form-preview-grid { display:grid; grid-template-columns:repeat(var(--contact-columns,1),minmax(0,1fr)); gap:1rem; }
    @media (max-width:639px) { .contact-form-preview-grid { grid-template-columns:1fr; } }
    .prose p { margin-bottom: .875em; line-height: 1.75; }
    .prose h1,.prose h2,.prose h3,.prose h4 { font-weight: 700; line-height: 1.25; margin-bottom: .5em; margin-top: 1em; }
    .prose h1 { font-size: 2em; } .prose h2 { font-size: 1.5em; } .prose h3 { font-size: 1.25em; }
    .prose ul { padding-left: 1.5em; margin-bottom: .875em; list-style-type: disc; }
    .prose ol { padding-left: 1.5em; margin-bottom: .875em; list-style-type: decimal; }
    .prose li { margin-bottom: .25em; }
    .prose blockquote { border-left: 4px solid #e5e7eb; padding-left: 1em; color: #6b7280; font-style: italic; margin: 1em 0; }
    .prose code { background: #f3f4f6; padding: .1em .3em; border-radius: 4px; font-size: .875em; }
    .prose pre { background: #1f2937; color: #f9fafb; padding: 1em; border-radius: 8px; overflow-x: auto; }
    .prose a { color: var(--color-accent, #3b82f6); text-decoration: underline; }
    /* Editor mode: keep animation children fully visible; only hide them during preview */
    body:not([data-anim-preview]) .anim-child { opacity: 1 !important; animation: none !important; }
    /* The iframe grows to fit its content, so 100vh in here would be the whole
       canvas. Viewport heights use --folio-vh instead: one hundredth of the
       editor's visible area, sent by the editor ("viewport" message). */
    :root { --folio-vh: 9px; }
    .h-screen { height: calc(100 * var(--folio-vh)) !important; }
    .min-h-screen { min-height: calc(100 * var(--folio-vh)) !important; }
    .max-h-screen { max-height: calc(100 * var(--folio-vh)) !important; }
    /* Slideshow — embedded so the admin never depends on tailwind.css being rebuilt */
    .slideshow-slide { position:absolute; inset:0; width:100%; height:100%; opacity:0; pointer-events:none; transition-property:opacity,transform; transition-duration:500ms; transition-timing-function:ease-in-out; }
    .slideshow-slide.slide-active { opacity:1; transform:none; pointer-events:auto; }
    .slideshow-slide.slide-enter-right  { transform:translateX(100%);  opacity:0; }
    .slideshow-slide.slide-enter-left   { transform:translateX(-100%); opacity:0; }
    .slideshow-slide.slide-enter-bottom { transform:translateY(100%);  opacity:0; }
    .slideshow-slide.slide-enter-top    { transform:translateY(-100%); opacity:0; }
    .slideshow-slide.slide-enter-fade   { opacity:0; transform:none; }
    .slideshow-slide.slide-enter-scale  { opacity:0; transform:scale(0.85); }
    .slideshow-slide.slide-exit-right   { transform:translateX(100%);  opacity:0; }
    .slideshow-slide.slide-exit-left    { transform:translateX(-100%); opacity:0; }
    .slideshow-slide.slide-exit-bottom  { transform:translateY(100%);  opacity:0; }
    .slideshow-slide.slide-exit-top     { transform:translateY(-100%); opacity:0; }
    .slideshow-slide.slide-exit-fade    { opacity:0; transform:none; }
    .slideshow-slide.slide-exit-scale   { opacity:0; transform:scale(1.15); }
    .slideshow-arrow { position:absolute; z-index:10; background:rgba(0,0,0,.35); color:#fff; border:none; border-radius:50%; width:2.5rem; height:2.5rem; cursor:pointer; font-size:1.25rem; display:flex; align-items:center; justify-content:center; line-height:1; }
    .slideshow-arrow:hover { background:rgba(0,0,0,.6); }
    .slideshow-prev { left:.75rem;  top:50%; transform:translateY(-50%); }
    .slideshow-next { right:.75rem; top:50%; transform:translateY(-50%); }
    [data-slideshow-direction="vertical"] .slideshow-prev { left:50%; top:.75rem;    right:auto; transform:translateX(-50%); }
    [data-slideshow-direction="vertical"] .slideshow-next { left:50%; bottom:.75rem; top:auto;  right:auto; transform:translateX(-50%); }
    .slideshow-dots { position:absolute; bottom:.75rem; left:50%; transform:translateX(-50%); display:flex; gap:.4rem; z-index:10; }
    .slideshow-dots--vertical { flex-direction:column; bottom:auto; left:auto; right:.75rem; top:50%; transform:translateY(-50%); }
    .slideshow-dot { width:.5rem; height:.5rem; border-radius:50%; background:rgba(255,255,255,.5); border:none; cursor:pointer; padding:0; }
    .slideshow-dot.active { background:#fff; }
    .gallery-preview-grid { display:grid; grid-template-columns:repeat(var(--gallery-columns,3),minmax(0,1fr)); gap:1rem; }
    @media (max-width:767px) { .gallery-preview-grid { grid-template-columns:repeat(2,minmax(0,1fr)); } }
    @media (max-width:479px) { .gallery-preview-grid { grid-template-columns:1fr; } }
    .gallery-preview-grid[data-columns="1"] { grid-template-columns:1fr; }
  </style>
  <style id="folio-custom-css">${customCss}</style>
  <style id="wysiwyg-chrome">
    /* Editor chrome: after client CSS so it cannot be hidden by it */
    /* The iframe is sized to its content and the editor scrolls it, so the
       page must never become a (nearly empty) scroller that catches the wheel. */
    html { overflow: hidden !important; }
    [data-wysiwyg-id] { position: relative; cursor: pointer; transition: outline 80ms; }
    [data-wysiwyg-id]:hover:not(.wysiwyg-selected) { outline: 1px dashed rgba(59,130,246,0.45); outline-offset: 1px; }
    .wysiwyg-selected { outline: 2px solid #3b82f6 !important; outline-offset: 1px; }
    .wysiwyg-selected > .wysiwyg-label { display: flex; }
    .wysiwyg-label { display: none; position: absolute; top: -22px; left: -2px; background: #3b82f6; color: #fff; font-size: 10px; font-weight: 600; padding: 2px 7px; border-radius: 4px 4px 0 0; white-space: nowrap; z-index: 9; pointer-events: none; align-items: center; gap: 4px; }
    .wysiwyg-drop-before { border-top: 3px solid #3b82f6 !important; }
    .wysiwyg-drop-after  { border-bottom: 3px solid #3b82f6 !important; }
    .wysiwyg-drop-left   { border-left: 3px solid #3b82f6 !important; }
    .wysiwyg-drop-right  { border-right: 3px solid #3b82f6 !important; }
    .wysiwyg-drop-inside { outline: 2px dashed #3b82f6 !important; background: rgba(59,130,246,0.04) !important; }
    [contenteditable="false"] { cursor: inherit; user-select: none; }
    [contenteditable="true"] { outline: none; cursor: text; }
    [contenteditable="true"]:focus { outline: 2px solid #3b82f6; outline-offset: 1px; }
    [data-wysiwyg-content-id]:empty::before { content: attr(data-placeholder); color: #9ca3af; pointer-events: none; }
    #wysiwyg-root-dropzone { display:none; min-height:52px; margin:6px; border-radius:8px; border:2px dashed #d1d5db; align-items:center; justify-content:center; font-size:12px; color:#9ca3af; gap:6px; }
    #wysiwyg-root-dropzone.dz-visible { display:flex; }
    #wysiwyg-root-dropzone.dz-active { border-color:#3b82f6; background:rgba(59,130,246,0.05); color:#3b82f6; }
    .block-placeholder { display: flex; flex-direction: column; align-items: center; justify-content: center; min-height: 80px; border: 2px dashed #d1d5db; border-radius: 8px; gap: 8px; padding: 20px; background: #f9fafb; color: #6b7280; font-size: 13px; text-align: center; }
    .block-placeholder .bp-label { font-weight: 600; color: #374151; font-size: 12px; letter-spacing: 0.03em; text-transform: uppercase; }
    a:not([data-wysiwyg-id]), button:not([data-wysiwyg-id]) { pointer-events: none; }
    button.folio-subnav-toggle:not([data-wysiwyg-id]), button.folio-subnav-burger:not([data-wysiwyg-id]) { pointer-events: auto; }
    .folio-subnav-children[hidden], .folio-subnav-toggle[hidden] { display: none !important; }
    .slideshow-arrow, .slideshow-dot { pointer-events: auto !important; }
  </style>
</head>
<body>
  <div id="wysiwyg-root">${blocksHtml}</div>
  <script>${buildInteractionScript()}</script>
  ${customJs ? `<script id="folio-custom-js">${customJs}</script>` : ""}
  <script>window.__folioFireRender&&window.__folioFireRender();</script>
</body>
</html>`;
}

/** Render only the block HTML (used for postMessage updateBlocks). */
export function renderBlocksHtml(
  blocks: RenderBlock[],
  activeLang = "en",
  mode: "home" | "page" | "article" | "product" = "page",
  navSnapshot: NavSnapshot = {},
  articleCtx?: ArticleCtx,
  productCtx?: ProductCtx,
  shopCurrency?: string,
  categoryNames?: Record<number, string>,
): string {
  // Rendering is synchronous, so the mock prices and the grid badge read these.
  renderCurrency = shopCurrency || "MKD";
  renderCategoryNames = categoryNames ?? {};
  renderHasBooking = hasVisibleType(blocks, "booking");
  const html = [...blocks]
    .filter((b) => b.visible !== false)
    .sort((a, b) => (a.order ?? 0) - (b.order ?? 0))
    .map((b) =>
      blockToHtml(b, activeLang, mode, navSnapshot, articleCtx, productCtx),
    )
    .join("\n");
  return canvasViewportUnitsInHtml(html);
}

// ── Viewport height in the canvas ────────────────────────────────────────────
// The canvas iframe is as tall as its content, so inside it 100vh is the whole
// canvas: a block sized in vh grows the iframe, which grows the block, without
// end. In the canvas, vh (and svh, lvh, dvh) refer to --folio-vh instead, one
// hundredth of the editor's visible area, so a 100vh slide fills one screen of
// the editor as it fills one screen of the site.

const VH_UNIT = /(^|[^\w.-])(-?(?:\d+\.?\d*|\.\d+))[sld]?vh(?![\w-])/g;

/** Rewrites viewport-height units in CSS text to use --folio-vh. */
export function canvasViewportUnits(css: string): string {
  if (!css.includes("vh")) return css;
  return css.replace(
    VH_UNIT,
    (_m, before: string, n: string) => `${before}calc(${n} * var(--folio-vh))`,
  );
}

/** Settings → Custom Code CSS as the canvas gets it. */
export function canvasCustomCss(css: string): string {
  return escapeStyleContent(canvasViewportUnits(css));
}

/** Rewrites viewport-height units in style attributes and style elements. */
function canvasViewportUnitsInHtml(html: string): string {
  if (!html.includes("vh")) return html;
  return html
    .replace(/(\sstyle=")([^"]*)(")/g, (_m, a: string, v: string, b: string) => a + canvasViewportUnits(v) + b)
    .replace(/(\sstyle=')([^']*)(')/g, (_m, a: string, v: string, b: string) => a + canvasViewportUnits(v) + b)
    .replace(/(<style\b[^>]*>)([\s\S]*?)(<\/style>)/gi, (_m, a: string, v: string, b: string) => a + canvasViewportUnits(v) + b);
}

// ── Article ctx ──────────────────────────────────────────────────────────────

/** Article context passed from the admin builder for live preview rendering. */
export interface ArticleCtx {
  title: string;
  excerpt: string;
  tag: string;
  date: string;
  cover: string;
  body?: string;
  /** Formatted content-updated date, only when it should show (later day than published). */
  updated?: string;
}

// ── Article grid mock data ────────────────────────────────────────────────────

interface MockArticle {
  title: string;
  excerpt: string;
  tag: string;
  date: string;
  cover: string;
}

const MOCK_ARTICLES: MockArticle[] = [
  {
    title: "Getting started with the new features",
    excerpt:
      "A quick walkthrough of all the new capabilities introduced in the latest release and how to make the most of them.",
    tag: "Updates",
    date: "Jun 12, 2025",
    cover: "",
  },
  {
    title: "Design tips for better readability",
    excerpt:
      "Typography and spacing choices that make a big difference to how readers engage with your content.",
    tag: "Design",
    date: "May 29, 2025",
    cover: "",
  },
  {
    title: "Behind the scenes: building in public",
    excerpt:
      "Why we chose to share our progress openly and what we've learned from the community along the way.",
    tag: "Story",
    date: "May 14, 2025",
    cover: "",
  },
];

// ── Per-block animation helpers ───────────────────────────────────────────────

/**
 * Returns extra class string, style string, and data-attribute string for
 * a block that has an animation configured directly in its config.
 */
function animAttrs(c: Record<string, unknown>): {
  cls: string;
  style: string;
  data: string;
} {
  const anim = c.animation as string | null | undefined;
  if (!anim || anim === "none") return { cls: "", style: "", data: "" };
  const trigger = (c.animTrigger as string) ?? "scroll";
  const duration = (c.animDuration as number) ?? 600;
  const easing = (c.animEasing as string) ?? "ease-out";
  const delay = (c.animDelay as number) ?? 0;
  const once = (c.animOnce as boolean) ?? true;
  return {
    cls: `anim-child animate-${anim}`,
    style: `--anim-duration:${duration}ms;--anim-easing:${easing};--anim-delay:${delay}ms;`,
    data: `data-anim-trigger="${escAttr(trigger)}" data-anim-once="${once}"`,
  };
}

// ── Block renderers ───────────────────────────────────────────────────────────

function blockToHtml(
  block: RenderBlock,
  activeLang: string,
  mode: "home" | "page" | "article" | "product",
  navSnapshot: NavSnapshot = {},
  articleCtx?: MockArticle | ArticleCtx,
  productCtx?: ProductCtx,
): string {
  if (block.visible === false) return "";
  const html = blockToHtmlInner(
    block,
    activeLang,
    mode,
    navSnapshot,
    articleCtx,
    productCtx,
  );
  // Text-like blocks, buttons and images put elementId/customClass on their
  // inner element themselves (where the site puts them); everything else on
  // the root, as the site templates do.
  const named = withBlockName(html, block.name);
  return INNER_CLASS_TYPES.has(block.type)
    ? named
    : withRootAttrs(
        named,
        typeof block.config.elementId === "string"
          ? block.config.elementId.trim()
          : "",
        customClassOf(block.config),
      );
}

const VOID_TAGS = new Set([
  "area", "base", "br", "col", "embed", "hr", "img", "input", "link",
  "meta", "source", "track", "wbr",
]);

/**
 * Show a block's editor name in its canvas label. The label is the block's
 * own `.wysiwyg-label`, a direct child of the root element (most renderers
 * emit it first, the container last, so "first in the string" is wrong:
 * descendants' labels can come before it).
 */
function withBlockName(html: string, name: string | undefined): string {
  const n = name?.trim();
  if (!n) return html;
  const tagRe = /<!--[\s\S]*?-->|<(\/?)([a-zA-Z][\w-]*)\b[^>]*?(\/?)>/g;
  let depth = 0;
  let start = -1;
  let m: RegExpExecArray | null;
  while ((m = tagRe.exec(html))) {
    if (m[0].startsWith("<!--")) continue;
    const closing = m[1] === "/";
    const tag = m[2].toLowerCase();
    if (!closing && (tag === "script" || tag === "style")) {
      const end = html.toLowerCase().indexOf(`</${tag}`, tagRe.lastIndex);
      if (end === -1) break;
      tagRe.lastIndex = end;
      continue;
    }
    if (closing) {
      depth--;
      if (start !== -1 && depth === 1) {
        return `${html.slice(0, start)}<span class="wysiwyg-label">${esc(n)}</span>${html.slice(m.index + m[0].length)}`;
      }
      continue;
    }
    if (
      start === -1 &&
      depth === 1 &&
      tag === "span" &&
      m[0].startsWith('<span class="wysiwyg-label">')
    ) {
      start = m.index;
    }
    if (!VOID_TAGS.has(tag) && m[3] !== "/") depth++;
  }
  return html;
}

/** Block types whose renderer applies customClass to an inner element. */
const INNER_CLASS_TYPES = new Set<string>([
  "text",
  "button",
  "image",
  "article-title",
  "article-excerpt",
  "article-date",
  "article-tag",
  "article-image",
  "subnav-links",
  "single-nav-item",
  "single-social-link",
  "article-card",
  "product-title",
  "product-price",
  "product-excerpt",
  "product-category",
  "product-sku",
  "product-duration",
  "product-image",
]);

/** Trimmed "CSS classes" field of a block (Settings → Custom Code classes). */
function customClassOf(c: Record<string, unknown>): string {
  return typeof c.customClass === "string" ? c.customClass.trim() : "";
}

/**
 * Add the block's elementId (when the root tag has no id yet) and append its
 * customClass to the first tag in `html`, mirroring the site templates.
 */
function withRootAttrs(html: string, id: string, cls: string): string {
  if (!id && !cls) return html;
  const start = html.indexOf("<");
  const end = html.indexOf(">", start);
  if (start === -1 || end === -1) return html;
  let tag = html.slice(start, end + 1);
  if (cls) {
    const escaped = escAttr(cls);
    tag = / class="/.test(tag)
      ? tag.replace(
          / class="([^"]*)"/,
          (_m, v: string) => ` class="${v ? v + " " : ""}${escaped}"`,
        )
      : tag.replace(/\s*\/?>$/, (m) => ` class="${escaped}"${m}`);
  }
  if (id && !/\sid="/.test(tag)) {
    tag = tag.replace(/^<[a-zA-Z0-9-]+/, (m) => `${m} id="${escAttr(id)}"`);
  }
  return html.slice(0, start) + tag + html.slice(end + 1);
}

function blockToHtmlInner(
  block: RenderBlock,
  activeLang: string,
  mode: "home" | "page" | "article" | "product",
  navSnapshot: NavSnapshot,
  articleCtx?: MockArticle | ArticleCtx,
  productCtx?: ProductCtx,
): string {
  switch (block.type) {
    case "container":
      return containerToHtml(
        block,
        activeLang,
        mode,
        navSnapshot,
        articleCtx,
        productCtx,
      );
    case "slideshow":
      return slideshowToHtml(
        block,
        activeLang,
        mode,
        navSnapshot,
        articleCtx,
        productCtx,
      );
    case "gallery":
      return galleryToHtml(block);
    case "text":
      return textToHtml(block, activeLang, mode);
    case "image":
      return imageToHtml(block, activeLang, mode);
    case "video":
      return videoToHtml(block, activeLang, mode);
    case "button":
      return buttonToHtml(block, activeLang, mode, productCtx);
    case "contact-form":
      return contactFormToHtml(block, activeLang, mode);
    case "rich-text":
      return richTextToHtml(block, activeLang, mode);
    case "nav-links":
    case "subnav-links":
    case "single-nav-item":
    case "social-links":
    case "single-social-link":
      return navBlockHtml(block, navSnapshot, activeLang);
    case "article-grid":
      return articleGridToHtml(block, activeLang, mode, navSnapshot);
    case "article-card":
      return articleCardToHtml(
        block,
        activeLang,
        mode,
        navSnapshot,
        articleCtx,
      );
    case "article-image":
      return articleImageHtml(block, articleCtx);
    case "article-title":
      return articleTitleHtml(block, articleCtx);
    case "article-excerpt":
      return articleExcerptHtml(block, articleCtx);
    case "article-date":
      return articleDateHtml(block, articleCtx);
    case "article-tag":
      return articleTagHtml(block, articleCtx);
    case "article-body":
      return articleBodyHtml(block, articleCtx);
    case "product-grid":
      return productGridToHtml(block, activeLang, mode, navSnapshot);
    case "product-card":
      return productCardToHtml(
        block,
        activeLang,
        mode,
        navSnapshot,
        productCtx,
      );
    case "product-image":
      return productImageHtml(block, productCtx);
    case "product-title":
    case "product-price":
    case "product-excerpt":
    case "product-category":
    case "product-sku":
    case "product-duration":
      return productTextHtml(block, productCtx);
    case "product-gallery":
      return productGalleryHtml(block, productCtx);
    case "product-description":
      return productDescriptionHtml(block, productCtx);
    case "product-buy":
      return productBuyHtml(block, productCtx);
    case "booking":
      return bookingHtml(block, productCtx);
    case "cart-icon":
      return cartIconHtml(block);
    case "search":
      return searchHtml(block);
    default:
      return templatePlaceholderHtml(block);
  }
}

function videoToHtml(
  block: RenderBlock,
  activeLang: string,
  mode: "home" | "page" | "article" | "product",
): string {
  const c = block.config;
  const title =
    (translatedField(block, mode, activeLang, "title") as string) || "";
  const caption =
    (translatedField(block, mode, activeLang, "caption") as string) || "";
  const url = (c.url as string) || "";
  const embedUrl = videoEmbedUrl(
    url,
    c.autoplay === true,
    c.controls !== false,
  );
  const allowedRatios = new Set([
    "16 / 9",
    "4 / 3",
    "1 / 1",
    "9 / 16",
    "21 / 9",
  ]);
  const ratio = allowedRatios.has(c.aspectRatio as string)
    ? (c.aspectRatio as string)
    : "16 / 9";
  const idAttr = c.elementId ? ` id="${escAttr(c.elementId as string)}"` : "";
  const customStyle = (c.customStyle as string) || "";
  const label = `<span class="wysiwyg-label">Video</span>`;

  if (!embedUrl) {
    const message = url
      ? "Enter a valid YouTube or Vimeo URL"
      : "Add a YouTube or Vimeo URL";
    return `<div data-wysiwyg-id="${escAttr(block.id)}" data-wysiwyg-type="video"${idAttr} class="block-placeholder" style="${escAttr(customStyle)}">${label}<span class="bp-label">Video</span><span>${message}</span></div>`;
  }

  return `<section data-wysiwyg-id="${escAttr(block.id)}" data-wysiwyg-type="video"${idAttr} style="position:relative;width:100%;max-width:64rem;margin:0 auto;padding:2.5rem 1.5rem;${escAttr(customStyle)}">${label}${title ? `<h2 style="margin:0 0 1rem;font-size:1.5rem;font-weight:700;">${escHtml(title)}</h2>` : ""}<div style="position:relative;width:100%;aspect-ratio:${ratio};background:#000;overflow:hidden;"><iframe src="${escAttr(embedUrl)}" title="${escAttr(title || "Embedded video")}" style="width:100%;height:100%;border:0;pointer-events:none;" allow="autoplay; encrypted-media; picture-in-picture" allowfullscreen></iframe><div style="position:absolute;inset:0;" aria-hidden="true"></div></div>${caption ? `<p style="margin:.75rem 0 0;color:var(--color-muted,#6b7280);font-size:.875rem;">${escHtml(caption)}</p>` : ""}</section>`;
}

// ── Gallery ──────────────────────────────────────────────────────────────────

function galleryToHtml(block: RenderBlock): string {
  const c = block.config;
  const columns = Math.min(4, Math.max(1, Number(c.columns) || 3));
  const imageHeight = Math.min(
    800,
    Math.max(120, Number(c.imageHeight) || 280),
  );
  const items = Array.isArray(c.items)
    ? (
        c.items as Array<{ src?: string; alt?: string; caption?: string }>
      ).filter((item) => item.src)
    : [];
  const label = `<span class="wysiwyg-label">▦ Gallery</span>`;
  const elementId = (c.elementId as string) || "";
  const idAttr = elementId ? ` id="${escAttr(elementId)}"` : "";
  const customStyle = (c.customStyle as string) || "";

  if (items.length === 0) {
    return `<div data-wysiwyg-id="${escAttr(block.id)}" data-wysiwyg-type="gallery"${idAttr} class="block-placeholder" style="${escAttr(customStyle)}">${label}<span class="bp-label">Gallery</span><span>Select this block to add images</span></div>`;
  }

  const images = items
    .map((item) => {
      const caption = item.caption
        ? `<figcaption style="padding-top:.5rem;font-size:.875rem;color:var(--color-muted,#6b7280);">${escHtml(item.caption)}</figcaption>`
        : "";
      return `<figure style="margin:0;min-width:0;"><img src="${escAttr(item.src ?? "")}" alt="${escAttr(item.alt ?? "")}" style="display:block;width:100%;height:${imageHeight}px;object-fit:cover;border-radius:var(--radius-card,8px);" />${caption}</figure>`;
    })
    .join("");

  return `<section data-wysiwyg-id="${escAttr(block.id)}" data-wysiwyg-type="gallery"${idAttr} style="position:relative;${escAttr(customStyle)}">${label}<div class="gallery-preview-grid" data-columns="${columns}" style="--gallery-columns:${columns};">${images}</div></section>`;
}

// ── Container ─────────────────────────────────────────────────────────────────

function containerToHtml(
  block: RenderBlock,
  activeLang: string,
  mode: "home" | "page" | "article" | "product",
  navSnapshot: NavSnapshot = {},
  articleCtx?: MockArticle,
  productCtx?: ProductCtx,
): string {
  const c = block.config;
  const baseCls = containerClassNames(c);
  const extraStyle = containerExtraStyle(c);
  const cls = baseCls;
  const customStyle = (c.customStyle as string) || "";
  const bgImg = (c.backgroundImage as string) || "";
  const bgSize = (c.backgroundSize as string) ?? "cover";
  const bgPos = (c.backgroundPosition as string) ?? "center";
  const overlayColor = (c.backgroundOverlay as string) || "";
  const hasOverlay = !!(overlayColor && bgImg);

  // Always render background-image as inline style (not Tailwind arbitrary class)
  const bgStyle = bgImg
    ? `background-image:url('${escAttr(bgImg)}');background-size:${bgSize};background-position:${bgPos};background-repeat:no-repeat;`
    : "";
  const cw = (c.width as string) ?? "w-full";
  const ch = (c.height as string) ?? "h-auto";
  const customWidthStyle = !cw.startsWith("w-") ? `width:${cw};` : "";
  const customHeightStyle = !ch.startsWith("h-") ? `height:${ch};` : "";
  const anim = animAttrs(c);
  const fullStyle = [
    anim.style,
    customWidthStyle,
    customHeightStyle,
    extraStyle,
    bgStyle,
    customStyle,
  ]
    .filter(Boolean)
    .join("");
  const styleAttr = fullStyle ? ` style="${escAttr(fullStyle)}"` : "";
  const fullCls = [cls, anim.cls].filter(Boolean).join(" ");
  const animData = anim.cls ? ` ${anim.data}` : "";
  const label = `<span class="wysiwyg-label">▣ Container</span>`;
  let inner = [...(block.children ?? [])]
    .filter((ch) => ch.visible !== false)
    .sort((a, b) => (a.order ?? 0) - (b.order ?? 0))
    .map((ch) =>
      blockToHtml(ch, activeLang, mode, navSnapshot, articleCtx, productCtx),
    )
    .join("\n");

  if (inner === "") {
    inner = `<div style="min-height:40px;width:100%;display:flex;align-items:center;justify-content:center;color:#9ca3af;font-size:12px;pointer-events:none;">Drop blocks here</div>`;
  }

  // Same DOM shape as container.njk — root > [overlay] > flex wrapper >
  // children — so custom CSS like `#id > div > div` matches in both. The
  // editor label goes last to keep :first-child selectors aligned.
  const overlay = hasOverlay
    ? `<div style="position:absolute;inset:0;background:${escAttr(overlayColor)};pointer-events:none;${c.borderRadius ? `border-radius:${Number(c.borderRadius)}px;` : ""}" aria-hidden="true"></div>`
    : "";
  const innerW = c.width === "w-auto" ? "auto" : "100%";
  const wrapper = `<div style="position:relative;display:flex;flex-direction:inherit;flex-wrap:inherit;justify-content:inherit;align-items:inherit;gap:inherit;width:${innerW};height:100%;min-width:0;">${inner}</div>`;
  return `<div data-wysiwyg-id="${escAttr(block.id)}" data-wysiwyg-type="container" class="${escAttr(fullCls)}"${styleAttr}${animData}>${overlay}${wrapper}${label}</div>`;
}

// ── Slideshow ─────────────────────────────────────────────────────────────────

function slideshowToHtml(
  block: RenderBlock,
  activeLang: string,
  mode: "home" | "page" | "article" | "product",
  navSnapshot: NavSnapshot = {},
  articleCtx?: MockArticle,
  productCtx?: ProductCtx,
): string {
  const c = block.config;
  const width = (c.width as string) ?? "w-full";
  const height = (c.height as string) ?? "h-96";
  const direction = (c.direction as string) ?? "horizontal";
  const transition = (c.transition as string) ?? "slide";
  const duration = (c.duration as number) ?? 500;
  const easing = (c.easing as string) ?? "ease-in-out";
  const autoAdvance = (c.autoAdvance as number) ?? 0;
  const loop = (c.loop as boolean) !== false;
  const showArrows = (c.showArrows as boolean) !== false;
  const showDots = (c.showDots as boolean) !== false;
  const swipe = (c.swipe as boolean) !== false;

  const widthMap: Record<string, string> = {
    "w-full": "100%",
    "w-1/2": "50%",
    "w-1/3": "33.333%",
    "w-1/4": "25%",
    "w-page": "min(64rem,100%)",
    "w-prose": "min(65ch,100%)",
    "w-screen": "100vw",
  };
  const heightMap: Record<string, string> = {
    "h-auto": "auto",
    "h-48": "12rem",
    "h-64": "16rem",
    "h-96": "24rem",
    "h-screen": "min(100vh,1080px)",
  };
  const touchAction = direction === "vertical" ? "pan-x" : "pan-y";
  const wStyle = widthMap[width] ?? width ?? "100%";
  const hStyle = heightMap[height] ?? height ?? "24rem";

  const slides = [...(block.children ?? [])]
    .filter((ch) => ch.visible !== false)
    .sort((a, b) => (a.order ?? 0) - (b.order ?? 0));

  let slidesHtml: string;
  if (slides.length === 0) {
    slidesHtml = `<div style="min-height:80px;display:flex;align-items:center;justify-content:center;color:#9ca3af;font-size:12px;pointer-events:none;">Add blocks as slides</div>`;
  } else {
    slidesHtml = slides
      .map((ch, i) => {
        const isActive = i === 0;
        const innerHtml = blockToHtml(
          ch,
          activeLang,
          mode,
          navSnapshot,
          articleCtx,
          productCtx,
        );
        return `<div data-slide-index="${i}" class="slideshow-slide${isActive ? " slide-active" : ""}" style="transition-duration:${duration}ms;transition-timing-function:${easing};" aria-hidden="${isActive ? "false" : "true"}">${innerHtml}</div>`;
      })
      .join("\n");
  }

  const arrowsHtml =
    showArrows && slides.length > 1
      ? direction === "vertical"
        ? `<button class="slideshow-arrow slideshow-prev" aria-label="Previous slide">↑</button>
<button class="slideshow-arrow slideshow-next" aria-label="Next slide">↓</button>`
        : `<button class="slideshow-arrow slideshow-prev" aria-label="Previous slide">←</button>
<button class="slideshow-arrow slideshow-next" aria-label="Next slide">→</button>`
      : "";

  const dotsHtml =
    showDots && slides.length > 1
      ? `<div class="slideshow-dots${direction === "vertical" ? " slideshow-dots--vertical" : ""}">${slides.map((_, i) => `<button class="slideshow-dot${i === 0 ? " active" : ""}" data-dot-index="${i}" aria-label="Go to slide ${i + 1}"></button>`).join("")}</div>`
      : "";

  const label = `<span class="wysiwyg-label">⧉ Slideshow</span>`;

  return `<div
  data-wysiwyg-id="${escAttr(block.id)}"
  data-wysiwyg-type="slideshow"
  data-slideshow=""
  data-slideshow-id="${escAttr(block.id)}"
  data-slideshow-direction="${escAttr(direction)}"
  data-slideshow-transition="${escAttr(transition)}"
  data-slideshow-duration="${duration}"
  data-slideshow-auto-advance="${autoAdvance}"
  data-slideshow-loop="${loop}"
  data-slideshow-swipe="${swipe}"
  style="position:relative;overflow:hidden;width:${wStyle};height:${hStyle};touch-action:${touchAction};"
>
${label}
${slidesHtml}
${arrowsHtml}
${dotsHtml}
</div>`;
}

// ── Article grid (canvas preview) ────────────────────────────────────────────

function articleCardToHtml(
  block: RenderBlock,
  activeLang: string,
  mode: "home" | "page" | "article" | "product",
  navSnapshot: NavSnapshot,
  articleCtx?: MockArticle,
): string {
  const c = block.config;
  const id = escAttr(block.id);
  // Standalone cards use the first mock article for preview
  const ctx = articleCtx ?? MOCK_ARTICLES[0];
  const baseCls = containerClassNames(c);
  const extraStyle = containerExtraStyle(c);
  const cls = baseCls;
  const label = `<span class="wysiwyg-label">⧫ Article Card</span>`;

  const children = [...(block.children ?? [])]
    .filter((ch) => ch.visible !== false)
    .sort((a, b) => (a.order ?? 0) - (b.order ?? 0));

  const inner = children.length
    ? children
        .map((ch) =>
          // Cards never show the updated date, so drop it from their context.
          blockToHtml(ch, activeLang, mode, navSnapshot, {
            ...ctx,
            updated: undefined,
          } as ArticleCtx),
        )
        .join("\n")
    : `<div style="min-height:60px;display:flex;align-items:center;justify-content:center;color:#9ca3af;font-size:12px;">Select this card in the inspector to add article fields</div>`;

  // Badge for standalone mode (no grid is supplying context)
  const standaloneBadge = !articleCtx
    ? `<span style="position:absolute;top:2px;right:2px;background:#8b5cf6;color:#fff;font-size:9px;padding:1px 5px;border-radius:3px;font-weight:600;pointer-events:none;">standalone</span>`
    : "";

  const cardStyle = `position:relative;${extraStyle}`;
  return `<div data-wysiwyg-id="${id}" data-wysiwyg-type="article-card" class="${escAttr(cls)}" style="${escAttr(cardStyle)}">${label}${standaloneBadge}${inner}</div>`;
}

function articleGridToHtml(
  block: RenderBlock,
  activeLang: string,
  mode: "home" | "page" | "article" | "product",
  navSnapshot: NavSnapshot,
): string {
  const c = block.config;
  const id = escAttr(block.id);
  const cols = (c.grid_cols as number) ?? 3;
  const gap = (c.gap as number) ?? 6;
  const pt = (c.padding_top as number) ?? 10;
  const pb = (c.padding_bottom as number) ?? 10;
  const showViewAll = c.show_view_all !== false;
  const source = (c.source as string) ?? "latest";
  const sourceBadge =
    source === "featured"
      ? "Featured"
      : source === "tag"
        ? `Tag: ${c.tag_filter ?? ""}`
        : "Latest";

  const gapPx = gap * 4;

  // Find article-card child (card template)
  const allChildren = [...(block.children ?? [])]
    .filter((ch) => ch.visible !== false)
    .sort((a, b) => (a.order ?? 0) - (b.order ?? 0));

  const cardTemplate = allChildren.find((ch) => ch.type === "article-card");

  // Render mock article cards
  const cards = MOCK_ARTICLES.map((article, i) => {
    const cardHtml = cardTemplate
      ? articleCardToHtml(cardTemplate, activeLang, mode, navSnapshot, article)
      : `<div style="padding:12px;font-size:13px;color:#9ca3af;border:1px dashed #d1d5db;border-radius:8px;">Add an <strong>Article Card</strong> child to define the card layout</div>`;
    const dimStyle = i > 0 ? "opacity:0.5;pointer-events:none;" : "";
    return `<div style="${dimStyle}">${cardHtml}</div>`;
  });

  return `<div data-wysiwyg-id="${id}" data-wysiwyg-type="article-grid" style="padding-top:${pt * 4}px;padding-bottom:${pb * 4}px;position:relative;">
    <span class="wysiwyg-label">◈ Article Grid <span style="background:#3b82f6;color:#fff;font-size:9px;padding:1px 5px;border-radius:3px;font-weight:600;vertical-align:middle;">${escHtml(sourceBadge)}</span></span>
    <div style="max-width:1280px;margin:0 auto;padding:0 24px;">
      <div style="display:grid;grid-template-columns:repeat(${cols},minmax(0,1fr));gap:${gapPx}px;">
        ${cards.join("\n")}
      </div>
      ${showViewAll ? `<div style="margin-top:${gapPx}px;text-align:right;"><a href="#" style="font-size:14px;color:var(--color-accent,#3b82f6);text-decoration:none;">View all →</a></div>` : ""}
    </div>
  </div>`;
}

// ── Article field blocks (used inside article-grid card template) ─────────────

function articleImageHtml(block: RenderBlock, ctx?: MockArticle): string {
  const c = block.config;
  const id = escAttr(block.id);
  // camelCase keys (matching ArticleFieldInspector / applyArticleImageDefaults)
  const ratio = (c.aspectRatio as string) ?? "16/9";
  const fit = (c.objectFit as string) ?? "cover";
  const br = (c.borderRadius as number) ?? 0;

  const ratioPctMap: Record<string, string> = {
    "16/9": "56.25",
    "4/3": "75",
    "3/2": "66.67",
    "1/1": "100",
  };
  const pct = ratioPctMap[ratio] ?? "56.25";

  const wrapCls = [
    spClass(c.paddingTop, "pt"),
    spClass(c.paddingBottom, "pb"),
    spClass(c.marginTop, "mt"),
    spClass(c.marginBottom, "mb"),
  ]
    .filter(Boolean)
    .join(" ");

  const anim = animAttrs(c);
  const elementId = (c.elementId as string) || "";
  const customStyle = (c.customStyle as string) || "";
  const idAttr = elementId ? ` id="${escAttr(elementId)}"` : "";
  const allWrapCls = [wrapCls, anim.cls].filter(Boolean).join(" ");
  const imgWrapStyle = `position:relative;width:100%;${anim.style}${customStyle}`;
  const animDataAttr = anim.data ? ` ${anim.data}` : "";

  if (ctx?.cover) {
    return `<div data-wysiwyg-id="${id}" data-wysiwyg-type="article-image"${idAttr} class="${escAttr(allWrapCls)}" style="${escAttr(imgWrapStyle)}"${animDataAttr}>
      <span class="wysiwyg-label">↗ Article Image</span>
      <div style="position:relative;width:100%;padding-bottom:${pct}%;overflow:hidden;border-radius:${br}px;">
        <img src="${escAttr(ctx.cover)}" alt=""${customClassOf(c) ? ` class="${escAttr(customClassOf(c))}"` : ""} style="position:absolute;inset:0;width:100%;height:100%;object-fit:${escAttr(fit)};" />
      </div>
    </div>`;
  }
  return `<div data-wysiwyg-id="${id}" data-wysiwyg-type="article-image"${idAttr} class="${escAttr(allWrapCls)}" style="${escAttr(imgWrapStyle)}"${animDataAttr}>
    <span class="wysiwyg-label">↗ Article Image</span>
    <div style="position:relative;width:100%;padding-bottom:${pct}%;overflow:hidden;background:#e5e7eb;border-radius:${br}px;">
      <div style="position:absolute;inset:0;display:flex;align-items:center;justify-content:center;color:#9ca3af;">
        <svg width="32" height="32" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.5"><rect x="3" y="3" width="18" height="18" rx="2"/><circle cx="8.5" cy="8.5" r="1.5"/><path d="M21 15l-5-5L5 21"/></svg>
      </div>
    </div>
  </div>`;
}

// Article text fields share the same config keys as the text block (camelCase)
// and use text-block-style Tailwind class building.

const twWeightMap: Record<string, string> = {
  normal: "font-normal",
  medium: "font-medium",
  semibold: "font-semibold",
  bold: "font-bold",
};
const twAlignMap: Record<string, string> = {
  left: "text-left",
  center: "text-center",
  right: "text-right",
  justify: "text-justify",
};

/**
 * Build a full Tailwind class list for a text-like article field block,
 * mirroring the property set that TextInspector exposes.
 */
function buildArticleTextCls(
  c: Record<string, unknown>,
  defaults: { fontSize?: string; fontWeight?: string; color?: string },
): { classAttr: string; styleAttr: string } {
  const fontSize = (c.fontSize as number | null) || null;
  const fontWeight =
    (c.fontWeight as string) || defaults.fontWeight || "normal";
  const textAlign = (c.textAlign as string) || "left";
  const color = (c.color as string) || defaults.color || null;
  const italic = !!c.italic;
  const letterSpacing = (c.letterSpacing as number) ?? 0;
  const lineHeight = (c.lineHeight as number) || null;
  const textTransform = (c.textTransform as string) || "none";
  const textDecoration = (c.textDecoration as string) || "none";
  const bgColor = (c.bgColor as string) || null;
  const maxWidth = (c.maxWidth as string) || "";
  const customStyle = (c.customStyle as string) || "";

  const cls: string[] = [];
  const dynStyle: string[] = [];
  if (fontSize) {
    dynStyle.push(`font-size:${fontSize}px;`);
  } else {
    cls.push(defaults.fontSize ?? "text-base");
  }
  cls.push(twWeightMap[fontWeight] ?? "font-normal");
  cls.push(twAlignMap[textAlign] ?? "text-left");
  if (italic) cls.push("italic");
  if (color) dynStyle.push(`color:${color};`);
  if (letterSpacing) dynStyle.push(`letter-spacing:${letterSpacing / 100}em;`);
  if (lineHeight) dynStyle.push(`line-height:${lineHeight};`);
  const twTransform: Record<string, string> = {
    uppercase: "uppercase",
    lowercase: "lowercase",
    capitalize: "capitalize",
  };
  if (textTransform && textTransform !== "none")
    cls.push(twTransform[textTransform] ?? "");
  if (textDecoration === "underline") cls.push("underline");
  else if (textDecoration === "line-through") cls.push("line-through");
  if (bgColor) dynStyle.push(`background-color:${bgColor};`);
  cls.push(spClass(c.paddingTop, "pt"));
  cls.push(spClass(c.paddingBottom, "pb"));
  cls.push(spClass(c.paddingLeft, "pl"));
  cls.push(spClass(c.paddingRight, "pr"));
  cls.push(spClass(c.marginTop, "mt"));
  cls.push(spClass(c.marginBottom, "mb"));
  cls.push(spClass(c.marginLeft, "ml"));
  cls.push(spClass(c.marginRight, "mr"));
  if (maxWidth) dynStyle.push(`max-width:${maxWidth};`);

  const allStyle = dynStyle.join("") + customStyle;
  return {
    classAttr: [...cls, customClassOf(c)].filter(Boolean).join(" "),
    styleAttr: allStyle ? ` style="${escAttr(allStyle)}"` : "",
  };
}

function articleTitleHtml(block: RenderBlock, ctx?: MockArticle): string {
  const c = block.config;
  const id = escAttr(block.id);
  const tag = (c.tag as string) ?? "h3";
  const safeTag = ["h2", "h3", "h4"].includes(tag) ? tag : "h3";
  const tagSizeMap: Record<string, string> = {
    h2: "text-2xl",
    h3: "text-xl",
    h4: "text-lg",
  };
  const { classAttr, styleAttr } = buildArticleTextCls(c, {
    fontSize: tagSizeMap[safeTag] ?? "text-xl",
    fontWeight: "bold",
    color: "var(--color-text,inherit)",
  });
  const title = ctx?.title ?? "Article title placeholder";
  // Merge margin:0 with any customStyle
  const headingStyle = styleAttr
    ? styleAttr.replace(' style="', ' style="margin:0;')
    : ' style="margin:0;"';
  const anim = animAttrs(c);
  const wrapClass = anim.cls ? ` class="${escAttr(anim.cls)}"` : "";
  const animDataAttr = anim.data ? ` ${anim.data}` : "";
  const titleWrapStyle = `position:relative;display:block;${anim.style}`;
  return `<div data-wysiwyg-id="${id}" data-wysiwyg-type="article-title"${wrapClass} style="${escAttr(titleWrapStyle)}"${animDataAttr}>
    <span class="wysiwyg-label">↗ Article Title</span>
    <${safeTag} class="${escAttr(classAttr)}"${headingStyle}><a href="#" style="color:inherit;text-decoration:none;">${escHtml(title)}</a></${safeTag}>
  </div>`;
}

function articleExcerptHtml(block: RenderBlock, ctx?: MockArticle): string {
  const c = block.config;
  const id = escAttr(block.id);
  const lineClamp = (c.lineClamp as number) ?? 3;
  const { classAttr, styleAttr } = buildArticleTextCls(c, {
    fontSize: "text-sm",
    fontWeight: "normal",
    color: "var(--color-muted,#6b7280)",
  });
  const clampStyle =
    lineClamp > 0
      ? `overflow:hidden;display:-webkit-box;-webkit-box-orient:vertical;-webkit-line-clamp:${lineClamp};`
      : "";
  const text =
    ctx?.excerpt ??
    "Article excerpt will appear here with a preview of the first few lines of the content…";
  // Merge clamp + margin:0 with any customStyle
  const baseStyle = `margin:0;${clampStyle}`;
  const pStyle = styleAttr
    ? styleAttr.replace(' style="', ` style="${baseStyle}`)
    : ` style="${baseStyle}"`;
  const anim = animAttrs(c);
  const wrapClass = anim.cls ? ` class="${escAttr(anim.cls)}"` : "";
  const animDataAttr = anim.data ? ` ${anim.data}` : "";
  const excerptWrapStyle = `position:relative;display:block;${anim.style}`;
  return `<div data-wysiwyg-id="${id}" data-wysiwyg-type="article-excerpt"${wrapClass} style="${escAttr(excerptWrapStyle)}"${animDataAttr}>
    <span class="wysiwyg-label">↗ Article Excerpt</span>
    <p class="${escAttr(classAttr)}"${pStyle}>${escHtml(text)}</p>
  </div>`;
}

function articleDateHtml(
  block: RenderBlock,
  ctx?: MockArticle | ArticleCtx,
): string {
  const c = block.config;
  const id = escAttr(block.id);
  const { classAttr, styleAttr } = buildArticleTextCls(c, {
    fontSize: "text-xs",
    fontWeight: "normal",
    color: "var(--color-muted,#6b7280)",
  });
  const updated = (ctx as ArticleCtx | undefined)?.updated;
  const date =
    (ctx?.date ?? "Jan 1, 2025") +
    (updated && c.showUpdated !== false ? ` · Updated ${updated}` : "");
  const anim = animAttrs(c);
  const wrapClass = anim.cls ? ` class="${escAttr(anim.cls)}"` : "";
  const animDataAttr = anim.data ? ` ${anim.data}` : "";
  const dateWrapStyle = `position:relative;display:inline-block;${anim.style}`;
  return `<div data-wysiwyg-id="${id}" data-wysiwyg-type="article-date"${wrapClass} style="${escAttr(dateWrapStyle)}"${animDataAttr}>
    <span class="wysiwyg-label">↗ Article Date</span>
    <time class="${escAttr(classAttr)}"${styleAttr}>${escHtml(date)}</time>
  </div>`;
}

function articleTagHtml(block: RenderBlock, ctx?: MockArticle): string {
  const c = block.config;
  const id = escAttr(block.id);
  const fgColor = (c.color as string) || "var(--color-accent,#1a56db)";
  const bgColor =
    (c.bgColor as string) || `color-mix(in srgb, ${fgColor} 10%, transparent)`;
  const fontSize = c.fontSize as number | null;
  const fontWeight = (c.fontWeight as string) || "semibold";
  const textAlign = (c.textAlign as string) || "left";
  const italic = !!c.italic;
  const letterSpacing = (c.letterSpacing as number) ?? 0;
  const textTransform = (c.textTransform as string) || "none";
  const textDecoration = (c.textDecoration as string) || "none";
  const customStyle = (c.customStyle as string) || "";

  const wrapCls = [
    twAlignMap[textAlign] ?? "text-left",
    spClass(c.paddingTop, "pt"),
    spClass(c.paddingBottom, "pb"),
    spClass(c.paddingLeft, "pl"),
    spClass(c.paddingRight, "pr"),
    spClass(c.marginTop, "mt"),
    spClass(c.marginBottom, "mb"),
    spClass(c.marginLeft, "ml"),
    spClass(c.marginRight, "mr"),
  ]
    .filter(Boolean)
    .join(" ");

  const anim = animAttrs(c);
  const allWrapCls = [wrapCls, anim.cls].filter(Boolean).join(" ");
  const tagWrapStyle = `position:relative;display:inline-block;${anim.style}`;
  const animDataAttr = anim.data ? ` ${anim.data}` : "";

  const fs = fontSize ? `${fontSize}px` : "11px";
  const fw =
    { normal: "400", medium: "500", semibold: "600", bold: "700" }[
      fontWeight
    ] ?? "600";
  const badgeStyle =
    [
      `display:inline-block`,
      `padding:2px 8px`,
      `border-radius:4px`,
      `font-size:${fs}`,
      `font-weight:${fw}`,
      `color:${fgColor}`,
      `background:${bgColor}`,
      italic ? `font-style:italic` : "",
      letterSpacing ? `letter-spacing:${letterSpacing / 100}em` : "",
      textTransform !== "none" ? `text-transform:${textTransform}` : "",
      textDecoration !== "none" ? `text-decoration:${textDecoration}` : "",
    ]
      .filter(Boolean)
      .join(";") +
    ";" +
    customStyle;
  // elementId, customClass and customStyle go on the badge itself, as in
  // article-tag.njk (the wrapper div is canvas-only chrome).
  const elementId =
    typeof c.elementId === "string" ? c.elementId.trim() : "";
  const badgeIdAttr = elementId ? ` id="${escAttr(elementId)}"` : "";
  const badgeCls = customClassOf(c);
  const badgeClsAttr = badgeCls ? ` class="${escAttr(badgeCls)}"` : "";

  const tag = ctx?.tag ?? "Tag";
  return `<div data-wysiwyg-id="${id}" data-wysiwyg-type="article-tag" class="${escAttr(allWrapCls)}" style="${escAttr(tagWrapStyle)}"${animDataAttr}>
    <span class="wysiwyg-label">↗ Article Tag</span>
    <span${badgeIdAttr}${badgeClsAttr} style="${escAttr(badgeStyle)}">${escHtml(tag)}</span>
  </div>`;
}

function articleBodyHtml(
  block: RenderBlock,
  ctx?: MockArticle | ArticleCtx,
): string {
  return proseBodyHtml(
    block,
    "article-body",
    "↗ Article Body",
    (ctx as ArticleCtx | undefined)?.body ??
      `<p style="color:#9ca3af;font-size:13px;text-align:center;padding:24px;">Article body will appear here</p>`,
  );
}

/**
 * Container-style div holding an HTML body (article-body.njk and
 * product-description.njk share this markup).
 */
function proseBodyHtml(
  block: RenderBlock,
  type: string,
  labelText: string,
  bodyHtml: string,
): string {
  const c = block.config;
  const id = escAttr(block.id);
  const baseCls = containerClassNames(c);
  const extraStyle = containerExtraStyle(c);
  const proseCls =
    c.prose !== false
      ? c.width === "w-prose"
        ? "prose"
        : "prose max-w-none"
      : "";
  const anim = animAttrs(c);
  const cls = [baseCls, anim.cls, proseCls].filter(Boolean).join(" ");
  const customStyle = (c.customStyle as string) || "";
  const cw = (c.width as string) ?? "w-full";
  const ch = (c.height as string) ?? "h-auto";
  const bgImg = (c.backgroundImage as string) || "";
  const bgSize = (c.backgroundSize as string) ?? "cover";
  const bgPos = (c.backgroundPosition as string) ?? "center";
  const bgStyle = bgImg
    ? `background-image:url('${escAttr(bgImg)}');background-size:${bgSize};background-position:${bgPos};background-repeat:no-repeat;`
    : "";
  const customWidthStyle = !cw.startsWith("w-") ? `width:${cw};` : "";
  const customHeightStyle = !ch.startsWith("h-") ? `height:${ch};` : "";
  const fullStyle = [
    anim.style,
    customWidthStyle,
    customHeightStyle,
    extraStyle,
    bgStyle,
    customStyle,
  ]
    .filter(Boolean)
    .join("");
  const styleAttr = fullStyle ? ` style="${escAttr(fullStyle)}"` : "";
  const animDataAttr = anim.data ? ` ${anim.data}` : "";
  const label = `<span class="wysiwyg-label">${escHtml(labelText)}</span>`;
  return `<div data-wysiwyg-id="${id}" data-wysiwyg-type="${escAttr(type)}" class="${escAttr(cls)}"${styleAttr}${animDataAttr}>
  ${label}
  ${bodyHtml}
</div>`;
}

// ── Product blocks (canvas preview) ──────────────────────────────────────────
// Mirrors site/src/_includes/partials/blocks/product-*.njk. Grids and
// standalone cards show MOCK_PRODUCTS; the Product Layout builder passes the
// sample product as productCtx. Nothing here fetches data from the iframe.

/** Product context passed from the Product Layout builder for live preview. */
export interface ProductCtx {
  slug: string;
  title: string;
  excerpt: string;
  /** HTML */
  description: string;
  /** First variant's SKU; empty when the product has options (as the site). */
  sku: string;
  /** First category name; empty when none. */
  category: string;
  /** Absolute image URLs */
  images: string[];
  /** Formatted current (lowest) price */
  price: string;
  /** Formatted regular price, only for a single price on sale */
  regular: string | null;
  /** Variant prices differ: show the "From" prefix */
  from: boolean;
  fromLabel: string;
  /** Option names and value labels (buy box preview); none when absent. */
  options?: { name: string; values: string[] }[];
  /** An appointment product: the buy box books it (see productBuyHtml). */
  bookable?: boolean;
  /** Session length in minutes of a bookable product (product-duration). */
  durationMin?: number;
}

/** Shop currency for the mock prices; set by renderBlocksHtml. */
let renderCurrency = "MKD";
/** The tree being rendered has a visible booking block; set by renderBlocksHtml. */
let renderHasBooking = false;

function hasVisibleType(blocks: RenderBlock[] | undefined, type: string): boolean {
  return (blocks ?? []).some(
    (b) =>
      b.visible !== false &&
      (b.type === type || hasVisibleType(b.children as RenderBlock[], type)),
  );
}

/** Product category names by id (grid source badge); set by renderBlocksHtml. */
let renderCategoryNames: Record<number, string> = {};

const MOCK_PRODUCTS: {
  title: string;
  excerpt: string;
  category: string;
  sku: string;
  minor: number;
  regularMinor: number | null;
  from: boolean;
  options?: { name: string; values: string[] }[];
  /** Session length, so product-duration previews in grids and cards. */
  durationMin?: number;
}[] = [
  {
    title: "Classic cotton tee",
    excerpt:
      "A soft, everyday tee in heavyweight organic cotton with a relaxed fit.",
    category: "Apparel",
    sku: "TEE-001",
    minor: 90000,
    regularMinor: 120000,
    from: false,
    options: [
      { name: "Size", values: ["S", "M", "L"] },
      { name: "Colour", values: ["White", "Black"] },
    ],
    durationMin: 50,
  },
  {
    title: "Canvas tote bag",
    excerpt:
      "Sturdy canvas tote with reinforced handles and an inside pocket.",
    category: "Accessories",
    sku: "BAG-002",
    minor: 150000,
    regularMinor: null,
    from: false,
    durationMin: 30,
  },
  {
    title: "Ceramic mug",
    excerpt: "Hand-glazed stoneware mug, available in three colours.",
    category: "Home",
    sku: "",
    minor: 80000,
    regularMinor: null,
    from: true,
  },
];

/** MOCK_PRODUCTS as ProductCtx, prices formatted in the shop currency. */
function mockProducts(lang: string): ProductCtx[] {
  const fmt = (minor: number) => {
    try {
      return formatPrice(minor, renderCurrency, lang);
    } catch {
      return formatPrice(minor, "MKD", "en");
    }
  };
  return MOCK_PRODUCTS.map((m, i) => ({
    slug: `sample-product-${i + 1}`,
    title: m.title,
    excerpt: m.excerpt,
    description: "",
    sku: m.sku,
    category: m.category,
    images: [],
    price: fmt(m.minor),
    regular: m.regularMinor !== null ? fmt(m.regularMinor) : null,
    from: m.from,
    fromLabel: "From",
    options: m.options ?? [],
    durationMin: m.durationMin,
  }));
}

const PRODUCT_LABELS: Record<string, string> = {
  "product-title": "↗ Product Title",
  "product-price": "↗ Product Price",
  "product-excerpt": "↗ Product Excerpt",
  "product-category": "↗ Product Category",
  "product-sku": "↗ Product SKU",
  "product-duration": "↗ Product Duration",
};

/** Margin class as text.njk / image.njk build it (negative values: "-mt-N"). */
function marginClass(val: unknown, prefix: string): string {
  if (typeof val === "number" && val < 0) return `-${prefix}-${-val}`;
  return spClass(val, prefix);
}

/**
 * The element text.njk renders for a config + content: same tag, classes,
 * inline style and animation attributes.
 */
function siteTextElement(c: Record<string, unknown>, content: string): string {
  const tagCfg = c.tag as string;
  const tag = ["h1", "h2", "h3", "h4", "span", "div", "code", "time"].includes(tagCfg)
    ? tagCfg
    : "p";
  const cls: string[] = [];
  let dyn = "";
  const tagSize: Record<string, string> = {
    h1: "text-4xl",
    h2: "text-3xl",
    h3: "text-2xl",
    h4: "text-xl",
  };
  if (c.fontSize) dyn += `font-size:${c.fontSize}px;`;
  else cls.push(tagSize[tag] ?? "text-base");
  cls.push(twWeightMap[c.fontWeight as string] ?? "font-normal");
  cls.push(twAlignMap[c.textAlign as string] ?? "text-left");
  if (c.italic) cls.push("italic");
  if (c.color) dyn += `color:${c.color};`;
  if (c.letterSpacing) dyn += `letter-spacing:${Number(c.letterSpacing) / 100}em;`;
  if (c.lineHeight) dyn += `line-height:${c.lineHeight};`;
  const transform: Record<string, string> = {
    uppercase: "uppercase",
    lowercase: "lowercase",
    capitalize: "capitalize",
  };
  if (transform[c.textTransform as string])
    cls.push(transform[c.textTransform as string]);
  if (c.textDecoration === "underline") cls.push("underline");
  else if (c.textDecoration === "line-through") cls.push("line-through");
  if (c.bgColor) dyn += `background-color:${c.bgColor};`;
  if (c.maxWidth) dyn += `max-width:${c.maxWidth};`;
  if (Number(c.minHeight) > 0) dyn += `min-height:${c.minHeight}px;`;
  cls.push(spClass(c.paddingTop, "pt"));
  cls.push(spClass(c.paddingBottom, "pb"));
  cls.push(spClass(c.paddingLeft, "pl"));
  cls.push(spClass(c.paddingRight, "pr"));
  cls.push(marginClass(c.marginTop, "mt"));
  cls.push(marginClass(c.marginBottom, "mb"));
  cls.push(marginClass(c.marginLeft, "ml"));
  cls.push(marginClass(c.marginRight, "mr"));
  const anim = animAttrs(c);
  if (anim.cls) cls.push(anim.cls);
  const custom = customClassOf(c);
  if (custom) cls.push(custom);
  const style = anim.style + dyn + ((c.customStyle as string) || "");
  const elementId = typeof c.elementId === "string" ? c.elementId.trim() : "";
  return `<${tag}${elementId ? ` id="${escAttr(elementId)}"` : ""} class="${escAttr(cls.join(" "))}"${style ? ` style="${escAttr(style)}"` : ""}${anim.cls ? ` ${anim.data}` : ""}>${content}</${tag}>`;
}

/** Text-style product fields (title, price, excerpt, category, SKU). */
function productTextHtml(block: RenderBlock, ctx?: ProductCtx): string {
  const p = ctx ?? mockProducts("en")[0];
  const c = block.config;
  let content: string | null = null;
  let cfg: Record<string, unknown> = { ...c, tag: c.tag || "p" };
  let missing = "";
  switch (block.type) {
    case "product-title":
      content = `<a href="#" style="color:inherit;text-decoration:none;">${escHtml(p.title)}</a>`;
      cfg = { ...c, tag: c.tag || "h3" };
      break;
    case "product-price":
      content =
        (p.from
          ? `<span style="color:var(--color-muted);">${escHtml(p.fromLabel)}</span> `
          : "") +
        (p.regular
          ? `<s style="color:var(--color-muted);">${escHtml(p.regular)}</s> `
          : "") +
        escHtml(p.price);
      break;
    case "product-excerpt": {
      if (!p.excerpt) {
        missing = "This product has no excerpt";
        break;
      }
      // Same rule as product-excerpt.njk (null → 3, 0 → no clamp).
      const lc = c.lineClamp === null ? 3 : (c.lineClamp as number | undefined);
      const lcStyle =
        lc && lc > 0
          ? `overflow:hidden;display:-webkit-box;-webkit-box-orient:vertical;-webkit-line-clamp:${lc};`
          : "";
      content = escHtml(p.excerpt);
      cfg = {
        ...c,
        tag: "p",
        customStyle: lcStyle + ((c.customStyle as string) || ""),
      };
      break;
    }
    case "product-category":
      if (!p.category) {
        missing = "This product has no category";
        break;
      }
      content = `<a href="#" style="color:inherit;text-decoration:none;">${escHtml(p.category)}</a>`;
      break;
    case "product-sku":
      if (!p.sku) {
        missing = "No SKU shown (no SKU, or the product has options)";
        break;
      }
      content = escHtml(p.sku);
      break;
    case "product-duration": {
      // Same rule as product-duration.njk: nothing without a booking.
      const text = durationText(p.durationMin, BOOKING_STRINGS.duration);
      if (!text) {
        missing = "No duration (not a bookable product)";
        break;
      }
      content = escHtml(text);
      break;
    }
  }
  const label = `<span class="wysiwyg-label">${escHtml(PRODUCT_LABELS[block.type] ?? block.type)}</span>`;
  const inner =
    content !== null
      ? siteTextElement(cfg, content)
      : `<p style="margin:0;font-size:12px;font-style:italic;color:#9ca3af;">${escHtml(missing)}</p>`;
  return `<div data-wysiwyg-id="${escAttr(block.id)}" data-wysiwyg-type="${escAttr(block.type)}" style="position:relative">${label}${inner}</div>`;
}

/** product-image: first image, as image.njk renders it with an aspect ratio. */
function productImageHtml(block: RenderBlock, ctx?: ProductCtx): string {
  const p = ctx ?? mockProducts("en")[0];
  const c = block.config;
  const src = p.images[0] ?? "";
  const ratio = (c.aspectRatio as string) || "1/1";
  const br = Number(c.borderRadius) || 0;
  const fit: Record<string, string> = {
    contain: "object-contain",
    fill: "object-fill",
    none: "object-none",
  };
  const fitCls = fit[c.objectFit as string] ?? "object-cover";
  const anim = animAttrs(c);
  const wrapCls = [
    (c.width as string) || "w-full",
    (c.height as string) || "h-auto",
    spClass(c.paddingTop, "pt"),
    spClass(c.paddingBottom, "pb"),
    spClass(c.paddingLeft, "pl"),
    spClass(c.paddingRight, "pr"),
    marginClass(c.marginTop, "mt"),
    marginClass(c.marginBottom, "mb"),
    marginClass(c.marginLeft, "ml"),
    marginClass(c.marginRight, "mr"),
    anim.cls,
  ]
    .filter(Boolean)
    .join(" ");
  const elementId = typeof c.elementId === "string" ? c.elementId.trim() : "";
  const customStyle = (c.customStyle as string) || "";
  const img = src
    ? `<a href="#" tabindex="-1" aria-hidden="true"><img${elementId ? ` id="${escAttr(elementId)}"` : ""} src="${escAttr(src)}" alt="${escAttr(p.title)}" class="${escAttr(["w-full h-full block", fitCls, customClassOf(c)].filter(Boolean).join(" "))}"${customStyle ? ` style="${escAttr(customStyle)}"` : ""} /></a>`
    : `<div style="width:100%;height:100%;background:#e5e7eb;display:flex;align-items:center;justify-content:center;color:#9ca3af;"><svg width="32" height="32" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.5"><rect x="3" y="3" width="18" height="18" rx="2"/><circle cx="8.5" cy="8.5" r="1.5"/><path d="M21 15l-5-5L5 21"/></svg></div>`;
  return `<div data-wysiwyg-id="${escAttr(block.id)}" data-wysiwyg-type="product-image" class="${escAttr(wrapCls)}" style="position:relative;${escAttr(anim.style)}"${anim.cls ? ` ${anim.data}` : ""}><span class="wysiwyg-label">↗ Product Image</span><div style="aspect-ratio:${escAttr(ratio)};overflow:hidden;border-radius:${br}px;">${img}</div></div>`;
}

const GALLERY_ROUNDED: Record<string, string> = {
  none: "rounded-none",
  sm: "rounded-sm",
  md: "rounded-md",
  lg: "rounded-lg",
  xl: "rounded-xl",
  "2xl": "rounded-2xl",
  full: "rounded-full",
};

/** product-gallery: scroll-snap strip of all images + thumbnail links. */
function productGalleryHtml(block: RenderBlock, ctx?: ProductCtx): string {
  const p = ctx ?? mockProducts("en")[0];
  const c = block.config;
  const h = Number(c.height) || 480;
  const thumbs = c.thumbs !== false;
  const rounded = GALLERY_ROUNDED[(c.rounded as string) || "xl"] ?? "rounded-xl";
  const gid = `pg-${block.id || "x"}`;
  const customStyle = (c.customStyle as string) || "";
  const alt = escAttr(p.title);
  const slides = p.images.length
    ? p.images
        .map(
          (src, i) =>
            `<div id="${escAttr(`${gid}-${i + 1}`)}" class="flex-none w-full h-full snap-start"><img src="${escAttr(src)}" alt="${alt}" class="w-full h-full object-cover block" /></div>`,
        )
        .join("")
    : `<div class="flex-none w-full h-full" style="background:#e5e7eb;display:flex;align-items:center;justify-content:center;color:#9ca3af;font-size:12px;">Product images appear here</div>`;
  const thumbsHtml =
    thumbs && p.images.length > 1
      ? `<div class="flex flex-wrap gap-2 mt-3">${p.images
          .map(
            (src, i) =>
              `<a href="#${escAttr(`${gid}-${i + 1}`)}" class="block w-16 h-16 overflow-hidden rounded-lg" style="border:1px solid var(--color-border);"><img src="${escAttr(src)}" alt="${alt}" class="w-full h-full object-cover block" /></a>`,
          )
          .join("")}</div>`
      : "";
  // elementId and customClass are added to the root by withRootAttrs.
  return `<div data-wysiwyg-id="${escAttr(block.id)}" data-wysiwyg-type="product-gallery" class="w-full" style="position:relative;${escAttr(customStyle)}"><div class="flex overflow-x-auto snap-x snap-mandatory ${rounded}" style="height:${h}px;">${slides}</div>${thumbsHtml}<span class="wysiwyg-label">↗ Product Gallery</span></div>`;
}

/** product-description: the product's HTML description in a prose body div. */
function productDescriptionHtml(block: RenderBlock, ctx?: ProductCtx): string {
  return proseBodyHtml(
    block,
    "product-description",
    "↗ Product Description",
    ctx?.description ||
      `<p style="color:#9ca3af;font-size:13px;text-align:center;padding:24px;">Product description will appear here</p>`,
  );
}

/** English defaults of the ui_strings the buy box and cart icon show. */
const SHOP_STRINGS = {
  cartTitle: "Cart",
  cartAdd: "Add to cart",
  cartQty: "Quantity",
  searchTitle: "Search",
  searchPlaceholder: "Search products…",
  navMenu: "Menu",
};

/**
 * product-buy: mirrors product-buy.njk (same classes, from site/style.css),
 * with the options as disabled buttons and a disabled "Add to cart". The
 * site wires it with shop.js; the canvas never loads shop.js nor calls the
 * shop API. Disabled controls get pointer-events:none so a click selects the
 * block. elementId and customClass go on the root via withRootAttrs.
 */
function productBuyHtml(block: RenderBlock, ctx?: ProductCtx): string {
  // As product-buy.njk: an appointment product books through the buy box
  // unless the layout has a Booking block, which then does it instead.
  if (ctx?.bookable) {
    if (renderHasBooking) {
      return `<div data-wysiwyg-id="${escAttr(block.id)}" data-wysiwyg-type="product-buy" class="folio-buy" style="position:relative"><span class="wysiwyg-label">↗ Buy Box</span><p class="folio-buy-msg">Not shown for this appointment product: the Booking block books it.</p></div>`;
    }
    return bookingHtml(block, ctx)
      .replace('data-wysiwyg-type="booking"', 'data-wysiwyg-type="product-buy"')
      .replace('<span class="wysiwyg-label">Booking</span>', '<span class="wysiwyg-label">↗ Buy Box (booking)</span>');
  }
  const p = ctx ?? mockProducts("en")[0];
  const c = block.config;
  const btn = c.buttonStyle === "outline" ? "outline" : "primary";
  const off = ` disabled style="pointer-events:none"`;
  const options = (p.options ?? [])
    .map(
      (o, oi) =>
        `<fieldset class="folio-buy-option"><legend>${escHtml(o.name)}</legend><div class="folio-buy-values">${o.values
          .map(
            (v) =>
              `<label class="folio-buy-value"><input type="radio" name="opt-${oi}-${escAttr(block.id)}"${off} /><span>${escHtml(v)}</span></label>`,
          )
          .join("")}</div></fieldset>`,
    )
    .join("");
  const price =
    (p.from
      ? `<span class="folio-buy-from">${escHtml(p.fromLabel)}</span> `
      : "") +
    (p.regular ? `<s>${escHtml(p.regular)}</s> ` : "") +
    escHtml(p.price);
  const qty =
    c.showQuantity !== false
      ? `<label class="folio-buy-qty"><span class="sr-only">${escHtml(SHOP_STRINGS.cartQty)}</span><input type="number" value="1"${off} /></label>`
      : "";
  return `<div data-wysiwyg-id="${escAttr(block.id)}" data-wysiwyg-type="product-buy" class="folio-buy" style="position:relative"><span class="wysiwyg-label">↗ Buy Box</span>${options}<p class="folio-buy-price">${price}</p><div class="folio-buy-row">${qty}<button type="button" class="folio-btn folio-btn-${btn}"${off}>${escHtml(SHOP_STRINGS.cartAdd)}</button></div><p class="folio-buy-msg"></p></div>`;
}

/** English defaults of the booking_* ui strings the booking block shows. */
const BOOKING_STRINGS = {
  instruction: "Choose a person and book a time",
  person: "Therapist",
  personPlaceholder: "Choose…",
  timeZone: "Time zone",
  date: "Date",
  time: "Time",
  price: "Price",
  book: "Book appointment",
  prevMonth: "Previous month",
  nextMonth: "Next month",
  duration: "{minutes} min",
  dayparts: { morning: "Morning", afternoon: "Afternoon", evening: "Evening" },
};

/** The canvas sample: two people, a few free days, three times (no API). */
const MOCK_BOOKING = {
  durationMin: 50,
  people: [
    { name: "Therapist A", feeMinor: 30000 },
    { name: "Therapist B", feeMinor: 0 },
  ],
  zone: "Europe/Skopje",
  freeDays: [9, 16, 23],
  selectedDay: 16,
  slots: [
    { label: "09:00–09:50", daypart: "morning" },
    { label: "13:00–13:50", daypart: "afternoon" },
    { label: "17:30–18:20", daypart: "evening" },
  ] as const,
};

const MONTH_NAMES = [
  "January", "February", "March", "April", "May", "June", "July", "August",
  "September", "October", "November", "December",
];

/**
 * booking: mirrors booking.njk and the markup booking.js draws into it (same
 * classes, from site/style.css), filled from MOCK_BOOKING for the current
 * month. The canvas never loads booking.js nor calls the shop API; the
 * controls are inert (pointer-events:none so a click selects the block).
 * elementId and customClass go on the root via withRootAttrs.
 */
function bookingHtml(block: RenderBlock, ctx?: ProductCtx): string {
  const p = ctx ?? mockProducts("en")[0];
  const s = BOOKING_STRINGS;
  const m = MOCK_BOOKING;
  const inert = ` tabindex="-1" style="pointer-events:none"`;
  const fmt = (minor: number) => {
    try {
      return formatPrice(minor, renderCurrency, "en");
    } catch {
      return formatPrice(minor, "MKD", "en");
    }
  };
  const people = m.people
    .map(
      (pp) =>
        `<option>${escHtml(pp.name)}${pp.feeMinor > 0 ? ` (+${escHtml(fmt(pp.feeMinor))})` : ""}</option>`,
    )
    .join("");
  const now = new Date();
  const year = now.getFullYear();
  const month = now.getMonth();
  const days = new Date(year, month + 1, 0).getDate();
  const lead = (new Date(year, month, 1).getDay() + 6) % 7;
  const cells: (number | null)[] = [];
  for (let i = 0; i < lead; i++) cells.push(null);
  for (let d = 1; d <= days; d++) cells.push(d);
  while (cells.length % 7) cells.push(null);
  let rows = "";
  for (let i = 0; i < cells.length; i += 7) {
    rows += `<tr role="row">${cells
      .slice(i, i + 7)
      .map((d) => {
        if (d === null) return `<td role="gridcell"></td>`;
        const free = (m.freeDays as readonly number[]).includes(d);
        const pressed = d === m.selectedDay;
        return `<td role="gridcell"><button type="button" class="folio-booking-day"${free ? "" : ` aria-disabled="true"`} aria-pressed="${pressed}"${inert}>${d}</button></td>`;
      })
      .join("")}</tr>`;
  }
  const weekdays = ["Mon", "Tue", "Wed", "Thu", "Fri", "Sat", "Sun"]
    .map((w) => `<th role="columnheader" scope="col">${w}</th>`)
    .join("");
  const times = (["morning", "afternoon", "evening"] as const)
    .map((part) => {
      const slots = m.slots.filter((sl) => sl.daypart === part);
      if (!slots.length) return "";
      return `<div class="folio-booking-daypart" role="group"><p class="folio-booking-daypart-title">${escHtml(s.dayparts[part])}</p><div class="folio-booking-slots">${slots
        .map(
          (sl) =>
            `<button type="button" class="folio-booking-slot" aria-pressed="false"${inert}>${escHtml(sl.label)}</button>`,
        )
        .join("")}</div></div>`;
    })
    .join("");
  const price =
    (p.from ? `<span class="folio-buy-from">${escHtml(p.fromLabel)}</span> ` : "") +
    escHtml(p.price);
  const duration = s.duration.replace("{minutes}", String(m.durationMin));
  return `<div data-wysiwyg-id="${escAttr(block.id)}" data-wysiwyg-type="booking" class="folio-booking" style="position:relative"><span class="wysiwyg-label">Booking</span>`
    + `<p class="folio-booking-intro">${escHtml(s.instruction)}</p>`
    + `<div class="folio-booking-field"><label>${escHtml(s.person)}</label><select${inert}><option>${escHtml(s.personPlaceholder)}</option>${people}</select></div>`
    + `<div class="folio-booking-field"><label>${escHtml(s.timeZone)}</label><select${inert}><option>${escHtml(m.zone.replace(/_/g, " "))}</option></select></div>`
    + `<div class="folio-booking-step" role="group"><p class="folio-booking-label">${escHtml(s.date)}</p><div class="folio-booking-cal"><div class="folio-booking-cal-head"><button type="button" class="folio-booking-nav" aria-label="${escAttr(s.prevMonth)}" disabled${inert}>‹</button><p class="folio-booking-month">${escHtml(MONTH_NAMES[month])} ${year}</p><button type="button" class="folio-booking-nav" aria-label="${escAttr(s.nextMonth)}"${inert}>›</button></div><table class="folio-booking-grid" role="grid"><thead><tr role="row">${weekdays}</tr></thead><tbody>${rows}</tbody></table></div></div>`
    + `<div class="folio-booking-step" role="group"><p class="folio-booking-label">${escHtml(s.time)}</p><div class="folio-booking-times">${times}</div></div>`
    + `<p class="folio-booking-price"><span class="folio-booking-price-label">${escHtml(s.price)}</span> <span>${price}</span> <span class="folio-booking-duration">· ${escHtml(duration)}</span></p>`
    + `<button type="button" class="folio-btn folio-btn-primary" disabled${inert}>${escHtml(s.book)}</button>`
    + `<p class="folio-booking-status"></p></div>`;
}

/**
 * search: mirrors search.njk. The canvas never loads search.js, so the box
 * stays an inert input.
 */
function searchHtml(block: RenderBlock): string {
  const c = block.config;
  const size = c.size === "sm" || c.size === "lg" ? c.size : "md";
  const id =
    typeof c.elementId === "string" && c.elementId
      ? ` id="${escAttr(c.elementId)}"`
      : "";
  const cls =
    typeof c.customClass === "string" && c.customClass
      ? ` ${escAttr(c.customClass)}`
      : "";
  return `<form role="search"${id} data-wysiwyg-id="${escAttr(block.id)}" data-wysiwyg-type="search" class="folio-search folio-search-${size}${cls}" onsubmit="return false"><svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.75" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true" focusable="false"><circle cx="11" cy="11" r="7"/><path d="m20 20-3.5-3.5"/></svg><input type="search" name="q" placeholder="${escAttr(SHOP_STRINGS.searchPlaceholder)}" aria-label="${escAttr(SHOP_STRINGS.searchTitle)}" tabindex="-1" readonly /><span class="wysiwyg-label">Search</span></form>`;
}

/** cart-icon: mirrors cart-icon.njk, with a 0 badge (no cart in the canvas). */
function cartIconHtml(block: RenderBlock): string {
  const c = block.config;
  const size = c.size === "sm" || c.size === "lg" ? c.size : "md";
  const color =
    typeof c.color === "string" && c.color ? `color:${c.color};` : "";
  return `<button type="button" data-wysiwyg-id="${escAttr(block.id)}" data-wysiwyg-type="cart-icon" class="folio-cart-icon folio-cart-icon-${size}" style="position:relative;${escAttr(color)}" aria-label="${escAttr(SHOP_STRINGS.cartTitle)}"><svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.75" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true" focusable="false"><path d="M6 7h12l-1 13H7L6 7z"/><path d="M9 7a3 3 0 0 1 6 0"/></svg><span class="folio-cart-count">0</span><span class="wysiwyg-label">Cart Icon</span></button>`;
}

/**
 * product-card: rendered exactly like a container (product-card.njk includes
 * container.njk) with the product in context for its fields.
 */
function productCardToHtml(
  block: RenderBlock,
  activeLang: string,
  mode: "home" | "page" | "article" | "product",
  navSnapshot: NavSnapshot,
  productCtx?: ProductCtx,
): string {
  const ctx = productCtx ?? mockProducts(activeLang)[0];
  let html = containerToHtml(
    block,
    activeLang,
    mode,
    navSnapshot,
    undefined,
    ctx,
  );
  html = html.replace(
    'data-wysiwyg-type="container"',
    'data-wysiwyg-type="product-card"',
  );
  // The card's own label is the last one (children come before it).
  const containerLabel = `<span class="wysiwyg-label">▣ Container</span>`;
  const at = html.lastIndexOf(containerLabel);
  if (at !== -1) {
    const badge = productCtx
      ? ""
      : `<span style="position:absolute;top:2px;right:2px;background:#8b5cf6;color:#fff;font-size:9px;padding:1px 5px;border-radius:3px;font-weight:600;pointer-events:none;z-index:1;">standalone</span>`;
    html =
      html.slice(0, at) +
      badge +
      `<span class="wysiwyg-label">⧫ Product Card</span>` +
      html.slice(at + containerLabel.length);
  }
  return html;
}

/** English defaults of the ui_strings product-grid.njk uses
 *  (products_view_all / products_none_found); the canvas shows these. */
const PRODUCT_GRID_STRINGS = {
  viewAll: "View all →",
  noneFound: "No products found.",
};

/** product-grid: same section/grid markup as product-grid.njk, mock products. */
function productGridToHtml(
  block: RenderBlock,
  activeLang: string,
  mode: "home" | "page" | "article" | "product",
  navSnapshot: NavSnapshot,
): string {
  const c = block.config;
  const cols = (c.grid_cols as number) || 3;
  const gap = (c.gap as number) || 6;
  const pt = (c.padding_top as number) ?? 10;
  const pb = (c.padding_bottom as number) ?? 10;
  const max = (c.max_count as number) || 6;
  const showViewAll = c.show_view_all ?? true;
  const source = (c.source as string) || "latest";
  const sourceBadge =
    source === "featured"
      ? "Featured"
      : source === "category"
        ? `Category: ${
            c.category_id
              ? (renderCategoryNames[Number(c.category_id)] ??
                `#${c.category_id}`)
              : (c.category_slug ?? "")
          }`
        : "Latest";

  const cardTemplate = [...(block.children ?? [])]
    .filter((ch) => ch.visible !== false)
    .sort((a, b) => (a.order ?? 0) - (b.order ?? 0))
    .find((ch) => ch.type === "product-card");

  const products = mockProducts(activeLang).slice(0, max);
  // The first card is the editable template; copies are display-only
  // (display:contents keeps them direct grid items, as on the site).
  const cards = !products.length
    ? `<p class="text-sm col-span-${cols}" style="color:var(--color-muted);">${escHtml(PRODUCT_GRID_STRINGS.noneFound)}</p>`
    : cardTemplate
    ? products
        .map((p, i) => {
          // Root id/class as blockToHtml adds them (container.njk does too).
          const card = withRootAttrs(
            productCardToHtml(cardTemplate, activeLang, mode, navSnapshot, p),
            typeof cardTemplate.config.elementId === "string"
              ? cardTemplate.config.elementId.trim()
              : "",
            customClassOf(cardTemplate.config),
          );
          return i === 0
            ? card
            : `<div style="display:contents;pointer-events:none;">${card}</div>`;
        })
        .join("\n")
    : `<div style="padding:12px;font-size:13px;color:#9ca3af;border:1px dashed #d1d5db;border-radius:8px;">Add a <strong>Product Card</strong> child to define the card layout</div>`;

  const viewAll =
    showViewAll && products.length
      ? `<div class="flex justify-end mb-${gap}"><a href="#" class="text-sm" style="color:var(--color-accent);">${escHtml(PRODUCT_GRID_STRINGS.viewAll)}</a></div>`
      : "";

  return `<section data-wysiwyg-id="${escAttr(block.id)}" data-wysiwyg-type="product-grid" class="pt-${pt} pb-${pb}" style="position:relative;">
    <div class="max-w-5xl mx-auto px-6">${viewAll}<div class="grid grid-cols-1 md:grid-cols-${cols} gap-${gap}">${cards}</div></div>
    <span class="wysiwyg-label">◈ Product Grid <span style="background:#3b82f6;color:#fff;font-size:9px;padding:1px 5px;border-radius:3px;font-weight:600;vertical-align:middle;">${escHtml(sourceBadge)}</span></span>
  </section>`;
}

function containerClassNames(c: Record<string, unknown>): string {
  const cls: string[] = ["flex"];
  cls.push(c.direction === "col" ? "flex-col" : "flex-row");
  cls.push(c.wrap === "wrap" ? "flex-wrap" : "flex-nowrap");

  const justify = (c.justify as string) ?? "start";
  cls.push(
    justify === "center"
      ? "justify-center"
      : justify === "end"
        ? "justify-end"
        : justify === "between"
          ? "justify-between"
          : "justify-start",
  );

  const align = (c.align as string) ?? "start";
  cls.push(
    align === "center"
      ? "items-center"
      : align === "end"
        ? "items-end"
        : align === "stretch"
          ? "items-stretch"
          : "items-start",
  );

  const gapX = (c.gapX as number) ?? 4;
  const gapY = (c.gapY as number) ?? 4;
  if (gapX === gapY) cls.push(`gap-${gapX}`);
  else {
    cls.push(`gap-x-${gapX}`);
    cls.push(`gap-y-${gapY}`);
  }

  const pt = (c.paddingTop as number) ?? 6;
  const pb = (c.paddingBottom as number) ?? 6;
  const pl = (c.paddingLeft as number) ?? 6;
  const pr = (c.paddingRight as number) ?? 6;
  if (pt === pb && pl === pr && pt === pl) {
    cls.push(`p-${pt}`);
  } else {
    if (pt === pb) cls.push(`py-${pt}`);
    else {
      cls.push(`pt-${pt}`);
      cls.push(`pb-${pb}`);
    }
    if (pl === pr) cls.push(`px-${pl}`);
    else {
      cls.push(`pl-${pl}`);
      cls.push(`pr-${pr}`);
    }
  }

  const mt = (c.marginTop as number) ?? 0;
  const mb = (c.marginBottom as number) ?? 0;
  const ml = (c.marginLeft as number) ?? 0;
  const mr = (c.marginRight as number) ?? 0;
  if (mt > 0) cls.push(`mt-${mt}`);
  if (mb > 0) cls.push(`mb-${mb}`);
  if (ml > 0) cls.push(`ml-${ml}`);
  if (mr > 0) cls.push(`mr-${mr}`);

  const w = (c.width as string) ?? "w-full";
  if (w === "w-1/2") cls.push("w-1/2");
  else if (w === "w-1/3") cls.push("w-1/3");
  else if (w === "w-1/4") cls.push("w-1/4");
  else if (w === "w-page") {
    cls.push("w-full");
    cls.push("max-w-5xl");
    cls.push("mx-auto");
  } else if (w === "w-prose") {
    cls.push("w-full");
    cls.push("max-w-prose");
    cls.push("mx-auto");
  } else if (w === "w-auto") cls.push("w-auto");
  else if (w === "w-screen") cls.push("w-screen");
  else if (!w.startsWith("w-")) {
    /* custom px — handled via inline style */
  } else cls.push("w-full");

  const h = (c.height as string) ?? "h-auto";
  if (h === "h-full") cls.push("h-full");
  else if (h === "h-screen") cls.push("h-screen");
  // custom px heights handled via inline style

  return cls.join(" ");
}

function containerExtraStyle(c: Record<string, unknown>): string {
  const parts: string[] = [];
  if (c.backgroundColor) parts.push(`background-color:${c.backgroundColor};`);
  // background-image is rendered as inline style, not a Tailwind class
  if (c.borderRadius && (c.borderRadius as number) > 0)
    parts.push(`border-radius:${c.borderRadius}px;`);
  if (c.textColor) parts.push(`color:${c.textColor};`);
  return parts.join("");
}

// ── Text ──────────────────────────────────────────────────────────────────────

function textToHtml(
  block: RenderBlock,
  activeLang: string,
  mode: "home" | "page" | "article" | "product",
): string {
  const c = block.config;

  const content =
    (translatedField(block, mode, activeLang, "content") as string) ?? "";

  const tag = (c.tag as string) || "p";
  const safeTag = ["p", "h1", "h2", "h3", "h4", "span", "div", "code", "time"].includes(tag)
    ? tag
    : "p";
  const fontSize = (c.fontSize as number | null) || null;
  const fontWeight = (c.fontWeight as string) || "normal";
  const textAlign = (c.textAlign as string) || "left";
  const color = (c.color as string) || null;
  const italic = !!c.italic;
  const letterSpacing = (c.letterSpacing as number) ?? 0;
  const lineHeight = (c.lineHeight as number) || null;
  const textTransform = (c.textTransform as string) || "none";
  const textDecoration = (c.textDecoration as string) || "none";
  const bgColor = (c.bgColor as string) || null;
  const maxWidth = (c.maxWidth as string) || "";
  const elementId = (c.elementId as string) || "";
  const customStyle = (c.customStyle as string) || "";

  // ── Build Tailwind class list ──────────────────────────────────────────────
  const cls: string[] = [];
  const dynStyle: string[] = [];

  // Font size: explicit px OR tag-based heading class
  const tagSizeMap: Record<string, string> = {
    h1: "text-4xl",
    h2: "text-3xl",
    h3: "text-2xl",
    h4: "text-xl",
  };
  if (fontSize) {
    dynStyle.push(`font-size:${fontSize}px;`);
  } else {
    cls.push(tagSizeMap[safeTag] ?? "text-base");
  }

  const twWeight: Record<string, string> = {
    normal: "font-normal",
    medium: "font-medium",
    semibold: "font-semibold",
    bold: "font-bold",
  };
  cls.push(twWeight[fontWeight] ?? "font-normal");

  const twAlign: Record<string, string> = {
    left: "text-left",
    center: "text-center",
    right: "text-right",
    justify: "text-justify",
  };
  cls.push(twAlign[textAlign] ?? "text-left");

  if (italic) cls.push("italic");
  if (color) dynStyle.push(`color:${color};`);
  if (letterSpacing) dynStyle.push(`letter-spacing:${letterSpacing / 100}em;`);
  if (lineHeight) dynStyle.push(`line-height:${lineHeight};`);

  const twTransform: Record<string, string> = {
    uppercase: "uppercase",
    lowercase: "lowercase",
    capitalize: "capitalize",
  };
  if (textTransform && textTransform !== "none")
    cls.push(twTransform[textTransform] ?? "");

  if (textDecoration === "underline") cls.push("underline");
  else if (textDecoration === "line-through") cls.push("line-through");

  if (bgColor) dynStyle.push(`background-color:${bgColor};`);

  // Always set all 4 padding/margin sides to prevent browser default margins
  cls.push(spClass(c.paddingTop, "pt"));
  cls.push(spClass(c.paddingBottom, "pb"));
  cls.push(spClass(c.paddingLeft, "pl"));
  cls.push(spClass(c.paddingRight, "pr"));
  cls.push(spClass(c.marginTop, "mt"));
  cls.push(spClass(c.marginBottom, "mb"));
  cls.push(spClass(c.marginLeft, "ml"));
  cls.push(spClass(c.marginRight, "mr"));

  if (maxWidth) dynStyle.push(`max-width:${maxWidth};`);

  const classAttr = [...cls, customClassOf(c)].filter(Boolean).join(" ");
  const allStyle = dynStyle.join("") + customStyle;
  const styleAttr = allStyle ? ` style="${escAttr(allStyle)}"` : "";
  const idAttr = elementId ? ` id="${escAttr(elementId)}"` : "";
  const anim = animAttrs(c);
  const wrapStyle = anim.style
    ? ` style="position:relative;${anim.style}"`
    : ' style="position:relative"';
  const wrapCls = anim.cls ? ` class="${escAttr(anim.cls)}"` : "";
  const animData = anim.cls ? ` ${anim.data}` : "";

  const placeholder =
    safeTag === "p"
      ? "Double-click to edit text…"
      : `Double-click to edit ${safeTag.toUpperCase()}…`;
  const labelText = safeTag === "p" ? "T Text" : `T ${safeTag.toUpperCase()}`;

  return `<div data-wysiwyg-id="${escAttr(block.id)}" data-wysiwyg-type="text"${wrapCls}${wrapStyle}${animData}><span class="wysiwyg-label">${escHtml(labelText)}</span><${safeTag}${idAttr} contenteditable="false" data-wysiwyg-content-id="${escAttr(block.id)}" data-placeholder="${escAttr(placeholder)}" class="${escAttr(classAttr)}"${styleAttr}>${content}</${safeTag}></div>`;
}

// ── Button ─────────────────────────────────────────────────────────────────────

function buttonToHtml(
  block: RenderBlock,
  lang: string,
  mode: BuilderMode,
  productCtx?: ProductCtx,
): string {
  const c = block.config;
  const label = (translatedField(block, mode, lang, "label") as string) || "Button";
  // As button.njk: "Link to this product" inside a product context.
  // The link can differ per language, as the site merges translations[lang].
  // A reference (folio:page/3) shows as "#": links don't navigate here.
  const href = canvasHref(
    buttonHref(translatedConfig(block, mode, lang, ["href"]), productCtx, lang),
  );
  const target = (c.target as string) || "_self";
  const variant = (c.variant as string) || "filled";
  const size = (c.size as string) || "md";
  const align = (c.align as string) || "left";
  const bgColor = (c.bgColor as string) || null;
  const textColor = (c.textColor as string) || null;
  const borderColor = (c.borderColor as string) || null;
  const borderRadius = (c.borderRadius as number) ?? 6;
  const fontWeight = (c.fontWeight as string) || "semibold";
  const btnElementId = (c.elementId as string) || "";
  const btnCustomStyle = (c.customStyle as string) || "";

  // ── Button anchor classes ──────────────────────────────────────────────────
  const sizeMap: Record<string, { py: string; px: string; text: string }> = {
    sm: { py: "py-[6px]", px: "px-[14px]", text: "text-[13px]" },
    md: { py: "py-[10px]", px: "px-[22px]", text: "text-[15px]" },
    lg: { py: "py-[14px]", px: "px-[32px]", text: "text-[18px]" },
  };
  const sz = sizeMap[size] ?? sizeMap["md"];

  const twWeight: Record<string, string> = {
    normal: "font-normal",
    medium: "font-medium",
    semibold: "font-semibold",
    bold: "font-bold",
  };

  const btnCls: string[] = [
    "inline-block",
    sz.py,
    sz.px,
    sz.text,
    twWeight[fontWeight] ?? "font-semibold",
    "cursor-pointer",
    "no-underline",
    "leading-[1.25]",
    "transition-opacity",
    "duration-150",
    "border-2",
    "border-solid",
  ];

  // Exactly as button.njk writes it: custom CSS may select on this inline style
  const accent = "var(--color-accent)";
  const btnStyleParts: string[] = [`border-radius:${borderRadius}px;`];
  if (variant === "filled") {
    btnStyleParts.push(`background-color:${bgColor ?? accent};`);
    btnStyleParts.push(`color:${textColor ?? "#fff"};`);
    btnCls.push("border-transparent");
  } else if (variant === "outline") {
    btnCls.push("bg-transparent");
    btnStyleParts.push(`color:${textColor ?? bgColor ?? accent};`);
    btnStyleParts.push(`border-color:${borderColor ?? bgColor ?? accent};`);
  } else {
    // ghost
    btnCls.push("bg-transparent");
    btnStyleParts.push(`color:${textColor ?? bgColor ?? accent};`);
    btnCls.push("border-transparent");
  }

  const btnStyleAttr = ` style="${escAttr(btnStyleParts.join("") + btnCustomStyle)}"`;
  const btnIdAttr = btnElementId ? ` id="${escAttr(btnElementId)}"` : "";

  // ── Wrapper classes ────────────────────────────────────────────────────────
  const twAlign: Record<string, string> = {
    left: "text-left",
    center: "text-center",
    right: "text-right",
  };
  const wrapCls: string[] = ["relative", twAlign[align] ?? "text-left"];
  wrapCls.push(spClass(c.paddingTop, "pt"));
  wrapCls.push(spClass(c.paddingBottom, "pb"));
  wrapCls.push(spClass(c.paddingLeft, "pl"));
  wrapCls.push(spClass(c.paddingRight, "pr"));
  wrapCls.push(spClass(c.marginTop, "mt"));
  wrapCls.push(spClass(c.marginBottom, "mb"));
  wrapCls.push(spClass(c.marginLeft, "ml"));
  wrapCls.push(spClass(c.marginRight, "mr"));
  const anim = animAttrs(c);
  if (anim.cls) wrapCls.push(anim.cls);
  const animData = anim.cls ? ` ${anim.data}` : "";
  const wrapStyle = anim.style ? ` style="${escAttr(anim.style)}"` : "";

  return `<div data-wysiwyg-id="${escAttr(block.id)}" data-wysiwyg-type="button" class="${escAttr(wrapCls.join(" "))}"${wrapStyle}${animData}><span class="wysiwyg-label">⬤ Button</span><a${btnIdAttr} href="${escAttr(href)}" target="${escAttr(target)}" class="${escAttr([...btnCls, customClassOf(c)].filter(Boolean).join(" "))}"${btnStyleAttr}>${escHtml(label)}</a></div>`;
}

// ── Image ─────────────────────────────────────────────────────────────────────

function imageToHtml(
  block: RenderBlock,
  activeLang: string,
  mode: BuilderMode,
): string {
  // Alt text and link can differ per language, as on the site.
  const c = translatedConfig(block, mode, activeLang, ["alt", "linkUrl"]);
  const src = (c.src as string) || "";
  const alt = escAttr((c.alt as string) || "");
  const linkUrl = canvasHref((c.linkUrl as string) || "");
  const objectFit = (c.objectFit as string) || "cover";
  const borderRadius = (c.borderRadius as number) || 0;
  const width = (c.width as string) || "w-full";
  const height = (c.height as string) || "h-auto";
  const imgElementId = (c.elementId as string) || "";
  const imgCustomStyle = (c.customStyle as string) || "";
  const twFit: Record<string, string> = {
    cover: "object-cover",
    contain: "object-contain",
    fill: "object-fill",
    none: "object-none",
  };

  // ── Img classes ────────────────────────────────────────────────────────────
  const imgCls: string[] = [
    "w-full",
    "block",
    twFit[objectFit] ?? "object-cover",
    borderRadius ? `rounded-[${borderRadius}px]` : "",
  ].filter(Boolean);

  const imgStyleAttr = imgCustomStyle
    ? ` style="${escAttr(imgCustomStyle)}"`
    : "";
  const imgIdAttr = imgElementId ? ` id="${escAttr(imgElementId)}"` : "";

  // ── Wrapper classes ────────────────────────────────────────────────────────
  const wrapCls: string[] = ["relative", width, height];
  wrapCls.push(spClass(c.paddingTop, "pt"));
  wrapCls.push(spClass(c.paddingBottom, "pb"));
  wrapCls.push(spClass(c.paddingLeft, "pl"));
  wrapCls.push(spClass(c.paddingRight, "pr"));
  wrapCls.push(spClass(c.marginTop, "mt"));
  wrapCls.push(spClass(c.marginBottom, "mb"));
  wrapCls.push(spClass(c.marginLeft, "ml"));
  wrapCls.push(spClass(c.marginRight, "mr"));
  const anim = animAttrs(c);
  if (anim.cls) wrapCls.push(anim.cls);
  const animData = anim.cls ? ` ${anim.data}` : "";
  const animStyle = anim.style ? ` style="${escAttr(anim.style)}"` : "";

  if (!src) {
    return `<div data-wysiwyg-id="${escAttr(block.id)}" data-wysiwyg-type="image" class="block-placeholder ${escAttr(wrapCls.join(" "))}"><span class="wysiwyg-label">⬛ Image</span><svg xmlns="http://www.w3.org/2000/svg" width="32" height="32" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.5"><rect x="3" y="3" width="18" height="18" rx="2"/><circle cx="8.5" cy="8.5" r="1.5"/><path d="M21 15l-5-5L5 21"/></svg><span>Select an image in the inspector</span></div>`;
  }

  return `<div data-wysiwyg-id="${escAttr(block.id)}" data-wysiwyg-type="image" class="${escAttr(wrapCls.join(" "))}"${animStyle}${animData}><span class="wysiwyg-label">⬛ Image</span>${linkUrl ? `<a href="${escAttr(linkUrl)}">` : ""}<img${imgIdAttr} src="${escAttr(src)}" alt="${alt}"${intrinsicSizeAttrs(c)} class="${escAttr([...imgCls, customClassOf(c)].filter(Boolean).join(" "))}"${imgStyleAttr} />${linkUrl ? "</a>" : ""}</div>`;
}

// ── Rich text inline renderer ────────────────────────────────────────────────

function richTextToHtml(
  block: RenderBlock,
  activeLang: string,
  mode: "home" | "page" | "article" | "product",
): string {
  const c = block.config;
  const content =
    (translatedField(block, mode, activeLang, "content") as string) ?? "";
  const id = escAttr(block.id);
  const label = `<span class="wysiwyg-label">¶ Rich Text</span>`;
  const displayContent = content.trim()
    ? content
    : `<p style="color:#9ca3af;font-style:italic;">Double-click to edit rich text&hellip;</p>`;

  // Spacing / sizing classes from config
  const cls = [
    spClass(c.paddingTop, "pt"),
    spClass(c.paddingBottom, "pb"),
    spClass(c.paddingLeft, "pl"),
    spClass(c.paddingRight, "pr"),
    spClass(c.marginTop, "mt"),
    spClass(c.marginBottom, "mb"),
    spClass(c.marginLeft, "ml"),
    spClass(c.marginRight, "mr"),
  ]
    .filter(
      (v) =>
        v !== "pt-0" &&
        v !== "pb-0" &&
        v !== "pl-0" &&
        v !== "pr-0" &&
        v !== "mt-0" &&
        v !== "mb-0" &&
        v !== "ml-0" &&
        v !== "mr-0",
    )
    .join(" ");

  const customStyle = (c.customStyle as string) || "";
  const idAttr = (c.elementId as string)
    ? ` id="${escAttr(c.elementId as string)}"`
    : "";

  return `<div data-wysiwyg-id="${id}" data-wysiwyg-type="rich-text"${idAttr} class="w-full ${cls}" style="position:relative;cursor:pointer;${customStyle}" title="Double-click to edit">${label}<div class="prose max-w-none w-full" style="pointer-events:none;">${displayContent}</div></div>`;
}

// ── Contact form ─────────────────────────────────────────────────────────────

function contactFormToHtml(
  block: RenderBlock,
  activeLang: string,
  mode: "home" | "page" | "article" | "product",
): string {
  const c = block.config;
  const text = (key: string, fallback: string): string => {
    const raw = translatedField(block, mode, activeLang, key);
    return escHtml(String(raw || fallback));
  };
  const columns = Number(c.columns) === 2 ? 2 : 1;
  const rows = Math.min(12, Math.max(3, Number(c.messageRows) || 5));
  const showLastName = c.showLastName !== false;
  const showCompany = c.showCompany !== false;
  const showPhone = c.showPhone !== false;
  const idAttr = c.elementId ? ` id="${escAttr(String(c.elementId))}"` : "";
  const customStyle = (c.customStyle as string) || "";
  const field = (
    name: string,
    label: string,
    required = false,
    type = "text",
  ) => `<label style="display:flex;flex-direction:column;gap:6px;font-size:13px;font-weight:500;min-width:0;">
    <span>${label}${required ? ' <span style="color:var(--color-accent);">*</span>' : ""}</span>
    <input type="${type}" name="${name}" readonly style="width:100%;box-sizing:border-box;padding:10px 12px;border:1px solid var(--color-border);border-radius:var(--radius-input,6px);background:var(--color-bg-surface);color:var(--color-text);" />
  </label>`;

  return `<section data-wysiwyg-id="${escAttr(block.id)}" data-wysiwyg-type="contact-form"${idAttr} style="position:relative;width:100%;max-width:48rem;margin:0 auto;padding:2.5rem 1.5rem;${escAttr(customStyle)}">
    <span class="wysiwyg-label">Contact Form</span>
    <div style="margin-bottom:24px;">
      <h2 style="margin:0 0 8px;font-size:1.875rem;font-weight:700;">${text("title", "Contact us")}</h2>
      <p style="margin:0;color:var(--color-muted);">${text("intro", "Send us a message and we'll get back to you.")}</p>
    </div>
    <p style="margin:0 0 16px;font-size:12px;color:var(--color-muted);"><span style="color:var(--color-accent);">*</span> ${text("requiredLabel", "Required")}</p>
    <form class="contact-form-preview-grid" style="--contact-columns:${columns};" onsubmit="return false;">
      ${field("first_name", text("firstNameLabel", "First name"), true)}
      ${showLastName ? field("last_name", text("lastNameLabel", "Last name")) : ""}
      ${showCompany ? field("company", text("companyLabel", "Company")) : ""}
      ${field("email", text("emailLabel", "Email"), true, "email")}
      ${showPhone ? field("phone", text("phoneLabel", "Phone"), false, "tel") : ""}
      <label style="display:flex;flex-direction:column;gap:6px;font-size:13px;font-weight:500;min-width:0;grid-column:1/-1;">
        <span>${text("messageLabel", "Message")} <span style="color:var(--color-accent);">*</span></span>
        <textarea readonly rows="${rows}" style="width:100%;box-sizing:border-box;padding:10px 12px;border:1px solid var(--color-border);border-radius:var(--radius-input,6px);background:var(--color-bg-surface);color:var(--color-text);resize:vertical;"></textarea>
      </label>
      <button type="submit" style="grid-column:1/-1;padding:12px 20px;border:0;border-radius:var(--radius-button,6px);background:var(--color-accent);color:white;font-weight:600;">${text("submitLabel", "Send message")}</button>
    </form>
  </section>`;
}

// ── Template placeholders ─────────────────────────────────────────────────────

const TEMPLATE_ICONS: Partial<Record<BlockType, string>> = {
  hero: `<svg xmlns="http://www.w3.org/2000/svg" width="24" height="24" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.5"><rect x="2" y="3" width="20" height="14" rx="2"/><path d="M8 21h8M12 17v4"/></svg>`,
  "featured-articles": `<svg xmlns="http://www.w3.org/2000/svg" width="24" height="24" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.5"><path d="M14 2H6a2 2 0 00-2 2v16a2 2 0 002 2h12a2 2 0 002-2V8z"/><path d="M14 2v6h6M16 13H8M16 17H8M10 9H8"/></svg>`,
  "latest-articles": `<svg xmlns="http://www.w3.org/2000/svg" width="24" height="24" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.5"><path d="M14 2H6a2 2 0 00-2 2v16a2 2 0 002 2h12a2 2 0 002-2V8z"/><path d="M14 2v6h6M16 13H8M16 17H8M10 9H8"/></svg>`,
  "cta-band": `<svg xmlns="http://www.w3.org/2000/svg" width="24" height="24" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.5"><rect x="2" y="8" width="20" height="8" rx="2"/><path d="M8 12h8"/></svg>`,
  "rich-text": `<svg xmlns="http://www.w3.org/2000/svg" width="24" height="24" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.5"><path d="M4 6h16M4 10h16M4 14h10M4 18h8"/></svg>`,
  "image-text": `<svg xmlns="http://www.w3.org/2000/svg" width="24" height="24" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.5"><rect x="2" y="4" width="9" height="16" rx="1"/><path d="M15 8h5M15 12h5M15 16h5"/></svg>`,
  testimonials: `<svg xmlns="http://www.w3.org/2000/svg" width="24" height="24" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.5"><path d="M21 15a2 2 0 01-2 2H7l-4 4V5a2 2 0 012-2h14a2 2 0 012 2z"/></svg>`,
  newsletter: `<svg xmlns="http://www.w3.org/2000/svg" width="24" height="24" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.5"><path d="M4 4h16c1.1 0 2 .9 2 2v12c0 1.1-.9 2-2 2H4c-1.1 0-2-.9-2-2V6c0-1.1.9-2 2-2z"/><path d="M22 6l-10 7L2 6"/></svg>`,
  "contact-form": `<svg xmlns="http://www.w3.org/2000/svg" width="24" height="24" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.5"><rect x="4" y="2" width="16" height="20" rx="2"/><path d="M7 7h10M7 11h10M7 15h6"/></svg>`,
};

const TEMPLATE_DISPLAY: Partial<Record<BlockType, string>> = {
  hero: "Hero Section",
  "featured-articles": "Featured Articles",
  "latest-articles": "Latest Articles",
  "cta-band": "CTA Band",
  "rich-text": "Rich Text",
  "image-text": "Image + Text",
  testimonials: "Testimonials",
  newsletter: "Newsletter",
  "contact-form": "Contact Form",
};

function templatePlaceholderHtml(block: RenderBlock): string {
  const icon =
    TEMPLATE_ICONS[block.type as BlockType] ??
    `<svg xmlns="http://www.w3.org/2000/svg" width="24" height="24" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.5"><rect x="2" y="2" width="20" height="20" rx="2"/></svg>`;
  const label = TEMPLATE_DISPLAY[block.type as BlockType] ?? block.type;
  return `<div data-wysiwyg-id="${escAttr(block.id)}" data-wysiwyg-type="template" class="block-placeholder"><span class="wysiwyg-label">◈ ${escHtml(label)}</span>${icon}<span class="bp-label">${escHtml(label)}</span><span style="font-size:11px;color:#9ca3af;">Select to edit in inspector →</span></div>`;
}

// ── Nav-aware blocks ──────────────────────────────────────────────────────────

// Top-level link text style and list spacing of the Sub-navigation block
// (mirrors the textStyle / layoutClass logic in subnav-links.njk).
function subnavTextStyle(c: Record<string, unknown>): string {
  // Numbers coerced and the case whitelisted, as in the template.
  let st = "";
  const fs = Number(c.font_size);
  if (fs > 0) st += `font-size:${fs}px;`;
  if (c.text_transform === "uppercase" || c.text_transform === "capitalize")
    st += `text-transform:${c.text_transform};`;
  const ls = Number(c.letter_spacing);
  if ((c.letter_spacing || c.letter_spacing === 0) && Number.isFinite(ls))
    st += `letter-spacing:${ls}em;`;
  const fw = Math.trunc(Number(c.font_weight));
  if (fw > 0) st += `font-weight:${fw};`;
  return st;
}

function subnavLayoutClass(c: Record<string, unknown>, mode: string): string {
  const layout = (c.layout as string) ?? "vertical";
  const hasGap = c.gap === 0 || !!c.gap;
  const gap = Math.max(0, Math.trunc(Number(c.gap)) || 0);
  if (layout === "horizontal" || mode === "dropdown")
    return `flex flex-wrap gap-${hasGap ? gap : 4}`;
  if (layout === "grid") return `grid grid-cols-2 gap-${hasGap ? gap : 2}`;
  return hasGap ? `flex flex-col gap-${gap}` : "space-y-2";
}

// Mirrors partials/blocks/subnav-links.njk (children = show | expand | dropdown). The
// canvas starts collapsed in expand mode, like nav.js does on the site; the
// canvas script toggles `.folio-subnav-toggle`. Nothing is "current" here.
function subnavTreeHtml(
  block: RenderBlock,
  links: NavSnapLink[],
  lang: string,
  id: string,
  label: string,
  mode: string,
): string {
  const c = block.config;
  const linkColor = (c.link_color as string) || "var(--color-muted)";
  const color = escAttr(linkColor);
  const layoutClass = subnavLayoutClass(c, mode);
  const textStyle = escAttr(subnavTextStyle(c));
  const toggledMode = mode === "expand" || mode === "dropdown";
  const chevron = `<svg data-chevron class="inline h-3 w-3" viewBox="0 0 20 20" fill="currentColor" aria-hidden="true"><path fill-rule="evenodd" d="M5.23 7.21a.75.75 0 011.06.02L10 11.17l3.71-3.94a.75.75 0 111.08 1.04l-4.25 4.5a.75.75 0 01-1.08 0l-4.25-4.5a.75.75 0 01.02-1.06z" clip-rule="evenodd"/></svg>`;
  const sorted = (list: NavSnapLink[] | undefined) =>
    (Array.isArray(list) ? list : [])
      .map((l, i) => [l, i] as const)
      .sort((a, b) => (a[0].order ?? 0) - (b[0].order ?? 0) || a[1] - b[1])
      .map(([l]) => l);
  const items = (
    list: NavSnapLink[] | undefined,
    prefix: string,
    top = false,
  ): string =>
    sorted(list)
      .map((l, i) => {
        if (l.type === "divider")
          return `<li class="folio-subnav-divider" role="separator"></li>`;
        const raw = (l.labels && l.labels[lang]) || l.label || "";
        const text = escHtml(raw);
        const kids = sorted(l.children).length;
        const kidsId = `${prefix}-${i + 1}`;
        const isLink =
          l.type !== "group" &&
          (l.type === "builtin" || l.type === "page" || l.type === "external") &&
          !!l.url;
        const expand = kids > 0 && toggledMode;
        const ts = top ? textStyle : "";
        let head: string;
        if (!isLink) {
          head = expand
            ? `<button type="button" class="folio-subnav-link folio-subnav-toggle folio-hover-link cursor-pointer bg-transparent p-0 text-left" style="color:${color};${ts}" aria-expanded="false" aria-controls="${escAttr(kidsId)}">${text}${mode === "dropdown" ? ` ${chevron}` : ""}</button>`
            : `<span class="folio-subnav-link" style="color:${color};${ts}">${text}</span>`;
        } else {
          // As the site: a reference (folio:article/7) opens in the same tab.
          const ext =
            l.type === "external" && !isLinkRef(l.url)
              ? ` target="_blank" rel="noopener noreferrer"`
              : "";
          head = `<a class="folio-subnav-link folio-hover-link" href="#"${ext} style="color:${color};${ts}">${text}</a>`;
          if (expand)
            head += `<button type="button" class="folio-subnav-toggle ml-1 cursor-pointer bg-transparent p-0" aria-label="${escAttr(raw)}" aria-expanded="false" aria-controls="${escAttr(kidsId)}" style="color:${color};">${chevron}</button>`;
        }
        const kidsHtml = kids
          ? `<ul class="folio-subnav-children space-y-2 pl-4 pt-2"${expand ? " hidden" : ""} id="${escAttr(kidsId)}">${items(l.children, kidsId)}</ul>`
          : "";
        return `<li class="folio-subnav-item${kids ? " has-children" : ""}">${head}${kidsHtml}</li>`;
      })
      .join("");
  const prefix = `subnav-${block.id || "x"}`;
  const body = items(links, prefix, true);
  const elId = c.elementId ? ` id="${escAttr(String(c.elementId))}"` : "";
  if (mode === "dropdown") {
    // Static desktop layout; the canvas script opens panels and the burger.
    if (!body)
      return `<div data-wysiwyg-id="${id}" data-wysiwyg-type="subnav-links" style="padding:12px;">${label}<span style="color:#9ca3af;font-size:12px;">No links configured</span></div>`;
    const wrapCls = ["folio-subnav--dropdown", "folio-subnav--js", c.customClass]
      .filter(Boolean)
      .join(" ");
    const burger = `<button type="button" class="folio-subnav-burger" aria-expanded="false" aria-controls="${escAttr(prefix)}-panel" aria-label="${escAttr(SHOP_STRINGS.navMenu)}" style="color:${color};"><svg viewBox="0 0 24 24" width="24" height="24" fill="none" stroke="currentColor" stroke-width="1.75" stroke-linecap="round" aria-hidden="true" focusable="false"><path d="M4 7h16M4 12h16M4 17h16"/></svg></button>`;
    return `<div data-wysiwyg-id="${id}" data-wysiwyg-type="subnav-links" style="padding:12px;">${label}<div class="${escAttr(wrapCls)}"${elId} data-subnav="dropdown">${burger}<ul class="${escAttr(`folio-subnav folio-subnav-panel ${layoutClass} items-center text-sm`)}" id="${escAttr(prefix)}-panel">${body}</ul></div></div>`;
  }
  const cls = [
    "folio-subnav",
    mode === "expand" ? "folio-subnav--js" : "",
    layoutClass,
    "text-sm",
    c.customClass,
  ]
    .filter(Boolean)
    .join(" ");
  const inner = body
    ? `<ul class="${escAttr(cls)}"${elId} data-subnav="${escAttr(mode)}">${body}</ul>`
    : `<span style="color:#9ca3af;font-size:12px;">No links configured</span>`;
  return `<div data-wysiwyg-id="${id}" data-wysiwyg-type="subnav-links" style="padding:12px;">${label}${inner}</div>`;
}

function navBlockHtml(
  block: RenderBlock,
  snap: NavSnapshot,
  lang = "en",
): string {
  const c = block.config;
  const id = escAttr(block.id);
  const labelText = navBlockLabel(block.type);
  const label = `<span class="wysiwyg-label">⬡ ${escHtml(labelText)}</span>`;

  switch (block.type) {
    case "nav-links": {
      const links = snap.navLinks ?? [];
      const bgColor = (c.bg_color as string) || "var(--color-bg-surface)";
      const linkColor = (c.link_color as string) || "var(--color-muted)";
      const linksHtml = links
        .map(
          (l) =>
            l.type === "group"
              ? `<span style="color:${escAttr(linkColor)};">${escHtml(l.label)}</span>`
              : `<a href="#" style="color:${escAttr(linkColor)};text-decoration:none;">${escHtml(l.label)}</a>`,
        )
        .join("\n");
      return `<nav data-wysiwyg-id="${id}" data-wysiwyg-type="nav-links"
        style="background:${escAttr(bgColor)};border-bottom:1px solid var(--color-border);padding:0 24px;"
        class="flex items-center justify-between h-16 gap-6 text-sm">
        ${label}
        <a href="#" style="color:var(--color-accent);font-weight:700;text-decoration:none;">Site Name</a>
        <div class="flex items-center gap-6">${linksHtml}</div>
      </nav>`;
    }

    case "subnav-links": {
      const source = (c.source as string) ?? "nav";
      const parentKey = (c.parent_key as string) ?? "";
      const links =
        source === "footer" ? (snap.footerLinks ?? []) : (snap.navLinks ?? []);
      const layout = (c.layout as string) ?? "vertical";
      const linkColor = (c.link_color as string) || "var(--color-muted)";
      const childrenMode = (c.children as string) ?? "hide";
      if (
        !parentKey &&
        (childrenMode === "show" ||
          childrenMode === "expand" ||
          childrenMode === "dropdown")
      ) {
        return subnavTreeHtml(block, links, lang, id, label, childrenMode);
      }
      const flexDir = layout === "vertical" ? "column" : "row";
      const flexWrap = layout === "grid" ? "wrap" : "nowrap";

      let renderLinks: Array<{ label: string; url: string }>;
      if (parentKey) {
        const parent = links.find((l) => l.label === parentKey);
        renderLinks = (parent as any)?.children ?? [];
      } else {
        // Empty parent_key → show all root links from the source directly
        renderLinks = links;
      }

      const childHtml = renderLinks.length
        ? renderLinks
            .filter((ch) => (ch as any).type !== "divider")
            .map((ch) => {
              const st = `color:${escAttr(linkColor)};text-decoration:none;${layout === "grid" ? "width:50%;" : ""}${escAttr(subnavTextStyle(c))}`;
              return (ch as any).type === "group"
                ? `<span style="${st}">${escHtml(ch.label)}</span>`
                : `<a href="#" class="folio-hover-link" style="${st}">${escHtml(ch.label)}</a>`;
            })
            .join("")
        : `<span style="color:#9ca3af;font-size:12px;">${parentKey ? "No children — select a parent link with dropdown children" : "No links configured"}</span>`;
      return `<div data-wysiwyg-id="${id}" data-wysiwyg-type="subnav-links"${c.elementId ? ` id="${escAttr(String(c.elementId))}"` : ""}${c.customClass ? ` class="${escAttr(String(c.customClass))}"` : ""}
        style="display:flex;flex-direction:${flexDir};flex-wrap:${flexWrap};gap:${c.gap === 0 || c.gap ? Math.max(0, Math.trunc(Number(c.gap)) || 0) * 4 : 8}px;padding:12px;">
        ${label}${childHtml}
      </div>`;
    }

    case "single-nav-item": {
      const source = (c.source as string) ?? "nav";
      const linkKey = (c.link_key as string) ?? "";
      const renderAs = (c.render_as as string) ?? "link";
      const links =
        source === "footer" ? (snap.footerLinks ?? []) : (snap.navLinks ?? []);
      const allLinks = links.flatMap((l) => [
        l,
        ...((l as any).children ?? []),
      ]);
      const found = allLinks.find((l) => l.label === linkKey);
      const rawColor = (c.link_color as string) || "";
      // Ensure CSS vars always carry a #hex fallback so they resolve in the iframe
      const safeColor =
        rawColor.startsWith("var(") && !rawColor.includes(",")
          ? rawColor.slice(0, -1) + ",#3b82f6)"
          : rawColor || "#3b82f6";
      const label2 = found?.label ?? (linkKey || "— select a link —");
      const hooks = linkHooks(c);
      const btnHtml =
        found?.type === "group"
          ? `<span${hooks} style="color:${escAttr(safeColor)};font-size:14px;">${escHtml(label2)}</span>`
          : renderAs === "button"
          ? `<a${hooks} href="#" style="display:inline-block;padding:6px 16px;font-size:13px;font-weight:600;border-radius:6px;background:${escAttr(safeColor)};color:#fff;text-decoration:none;line-height:1.4;border:2px solid transparent;">${escHtml(label2)}</a>`
          : `<a${hooks} href="#" style="color:${escAttr(safeColor)};text-decoration:none;font-size:14px;">${escHtml(label2)}</a>`;
      return `<div data-wysiwyg-id="${id}" data-wysiwyg-type="single-nav-item" style="display:inline-block;padding:4px;">
        ${label}
        ${btnHtml}
      </div>`;
    }

    case "social-links": {
      const socials = snap.socialLinks ?? [];
      const layout = (c.layout as string) ?? "horizontal";
      const linkColor = (c.link_color as string) || "var(--color-muted)";
      const hoverColor = (c.hover_color as string) || "var(--color-text)";
      const showIcons = c.show_icons !== false;
      const flexDir = layout === "vertical" ? "column" : "row";
      const items = socials.length
        ? socials
            .map(
              (s) =>
                `<a href="#" class="folio-hover-link" style="color:${escAttr(linkColor)};--folio-link-hover:${escAttr(hoverColor)};text-decoration:none;display:flex;align-items:center;gap:4px;">
                ${showIcons ? socialIconSvg(s.platform) : ""}${escHtml(s.platform)}</a>`,
            )
            .join("")
        : `<span style="color:#9ca3af;font-size:12px;">No social links configured</span>`;
      return `<div data-wysiwyg-id="${id}" data-wysiwyg-type="social-links"
        style="display:flex;flex-direction:${flexDir};gap:12px;padding:8px;flex-wrap:wrap;">
        ${label}${items}
      </div>`;
    }

    case "single-social-link": {
      const platform = (c.platform as string) ?? "";
      const found = snap.socialLinks?.find((s) => s.platform === platform);
      const linkColor = (c.link_color as string) || "var(--color-muted)";
      const hoverColor = (c.hover_color as string) || "var(--color-text)";
      const showIcon = c.show_icon !== false;
      const displayName =
        found?.platform ?? (platform || "— select a platform —");
      return `<div data-wysiwyg-id="${id}" data-wysiwyg-type="single-social-link" style="display:inline-block;padding:8px;">
        ${label}
        <a${linkHooks(c, "folio-hover-link")} href="#" style="color:${escAttr(linkColor)};--folio-link-hover:${escAttr(hoverColor)};text-decoration:none;display:flex;align-items:center;gap:4px;">
          ${showIcon ? socialIconSvg(displayName) : ""}${escHtml(displayName)}
        </a>
      </div>`;
    }

    default:
      return templatePlaceholderHtml(block);
  }
}

/** id/class attributes for the link a single nav item or social link renders
 *  (the site puts them on that element, not on a wrapper). */
function linkHooks(c: Record<string, unknown>, baseClass = ""): string {
  const id = typeof c.elementId === "string" ? c.elementId.trim() : "";
  const cls = [baseClass, customClassOf(c)].filter(Boolean).join(" ");
  return `${id ? ` id="${escAttr(id)}"` : ""}${cls ? ` class="${escAttr(cls)}"` : ""}`;
}

function navBlockLabel(type: string): string {
  const map: Record<string, string> = {
    "nav-links": "Navigation",
    "subnav-links": "Sub-navigation",
    "single-nav-item": "Nav Item",
    "social-links": "Social Links",
    "single-social-link": "Social Link",
  };
  return map[type] ?? type;
}

function socialIconSvg(platform: string): string {
  const p = platform.toLowerCase();
  if (p === "github")
    return `<svg width="14" height="14" viewBox="0 0 24 24" fill="currentColor"><path d="M12 2C6.477 2 2 6.484 2 12.017c0 4.425 2.865 8.18 6.839 9.504.5.092.682-.217.682-.483 0-.237-.008-.868-.013-1.703-2.782.605-3.369-1.343-3.369-1.343-.454-1.158-1.11-1.466-1.11-1.466-.908-.62.069-.608.069-.608 1.003.07 1.531 1.032 1.531 1.032.892 1.53 2.341 1.088 2.91.832.092-.647.35-1.088.636-1.338-2.22-.253-4.555-1.113-4.555-4.951 0-1.093.39-1.988 1.029-2.688-.103-.253-.446-1.272.098-2.65 0 0 .84-.27 2.75 1.026A9.564 9.564 0 0 1 12 6.844a9.59 9.59 0 0 1 2.504.337c1.909-1.296 2.747-1.027 2.747-1.027.546 1.379.202 2.398.1 2.651.64.7 1.028 1.595 1.028 2.688 0 3.848-2.339 4.695-4.566 4.943.359.309.678.92.678 1.855 0 1.338-.012 2.419-.012 2.747 0 .268.18.58.688.482A10.02 10.02 0 0 0 22 12.017C22 6.484 17.522 2 12 2z"/></svg>`;
  if (p === "twitter" || p === "x")
    return `<svg width="14" height="14" viewBox="0 0 24 24" fill="currentColor"><path d="M18.244 2.25h3.308l-7.227 8.26 8.502 11.24H16.17l-5.214-6.817L4.99 21.75H1.68l7.73-8.835L1.254 2.25H8.08l4.713 6.231zm-1.161 17.52h1.833L7.084 4.126H5.117z"/></svg>`;
  if (p === "linkedin")
    return `<svg width="14" height="14" viewBox="0 0 24 24" fill="currentColor"><path d="M20.447 20.452h-3.554v-5.569c0-1.328-.027-3.037-1.852-3.037-1.853 0-2.136 1.445-2.136 2.939v5.667H9.351V9h3.414v1.561h.046c.477-.9 1.637-1.85 3.37-1.85 3.601 0 4.267 2.37 4.267 5.455v6.286zM5.337 7.433a2.062 2.062 0 0 1-2.063-2.065 2.064 2.064 0 1 1 2.063 2.065zm1.782 13.019H3.555V9h3.564v11.452zM22.225 0H1.771C.792 0 0 .774 0 1.729v20.542C0 23.227.792 24 1.771 24h20.451C23.2 24 24 23.227 24 22.271V1.729C24 .774 23.2 0 22.222 0h.003z"/></svg>`;
  if (p === "instagram")
    return `<svg width="14" height="14" viewBox="0 0 24 24" fill="currentColor"><path d="M12 2.163c3.204 0 3.584.012 4.85.07 3.252.148 4.771 1.691 4.919 4.919.058 1.265.069 1.645.069 4.849 0 3.205-.012 3.584-.069 4.849-.149 3.225-1.664 4.771-4.919 4.919-1.266.058-1.644.07-4.85.07-3.204 0-3.584-.012-4.849-.07-3.26-.149-4.771-1.699-4.919-4.92-.058-1.265-.07-1.644-.07-4.849 0-3.204.013-3.583.07-4.849.149-3.227 1.664-4.771 4.919-4.919 1.266-.057 1.645-.069 4.849-.069zm0-2.163c-3.259 0-3.667.014-4.947.072-4.358.2-6.78 2.618-6.98 6.98-.059 1.281-.073 1.689-.073 4.948 0 3.259.014 3.668.072 4.948.2 4.358 2.618 6.78 6.98 6.98 1.281.058 1.689.072 4.948.072 3.259 0 3.668-.014 4.948-.072 4.354-.2 6.782-2.618 6.98-6.98.059-1.28.073-1.689.073-4.948 0-3.259-.014-3.667-.072-4.947-.196-4.354-2.617-6.78-6.979-6.98-1.281-.059-1.69-.073-4.949-.073zm0 5.838a6.162 6.162 0 1 0 0 12.324 6.162 6.162 0 0 0 0-12.324zM12 16a4 4 0 1 1 0-8 4 4 0 0 1 0 8zm6.406-11.845a1.44 1.44 0 1 0 0 2.881 1.44 1.44 0 0 0 0-2.881z"/></svg>`;
  return `<svg width="14" height="14" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2"><circle cx="12" cy="12" r="10"/></svg>`;
}

// ── Interaction script ────────────────────────────────────────────────────────

function buildInteractionScript(): string {
  return `(function(){
  var activeContentId=null,dragFromId=null,selectedId=null;
  // Settings → Custom Code: client scripts (re)initialise on this event.
  function fireRender(){
    try{document.dispatchEvent(new Event('folio:render'));}catch(err){console.error('[folio custom js]',err);}
  }
  window.__folioFireRender=fireRender;
  var lastHeight=0,resizeBudget=5;
  function reportHeightFresh(){resizeBudget=5;reportHeight();}
  function reportHeight(){
    // Measure where the blocks end, not the document: its scrollHeight never
    // drops below the iframe's own height, so the canvas could not shrink
    // after a delete. Round up: fractional heights would clip a pixel.
    var root=document.getElementById('wysiwyg-root');
    var h=Math.max(Math.ceil(root.getBoundingClientRect().bottom+window.scrollY),400);
    if(h===lastHeight) return;
    lastHeight=h;
    window.parent.postMessage({type:'height',value:h},'*');
  }
  // Returns true if targetEl is the same as or a DOM descendant of the element
  // currently being dragged. Used to prevent a block from being dropped into itself.
  function isDragAncestorOf(targetEl){
    if(!dragFromId) return false;
    var src=document.querySelector('[data-wysiwyg-id="'+dragFromId+'"]');
    if(!src) return false;
    return src===targetEl||src.contains(targetEl);
  }
  function getRootDropZone(){
    var dz=document.getElementById('wysiwyg-root-dropzone');
    if(!dz){
      dz=document.createElement('div');
      dz.id='wysiwyg-root-dropzone';
      dz.innerHTML='<svg viewBox="0 0 16 16" width="14" height="14" fill="none" stroke="currentColor" stroke-width="1.5"><path d="M8 3v10M3 8l5 5 5-5"/></svg> Drop here — move to root level';
      document.getElementById('wysiwyg-root').appendChild(dz);
      dz.addEventListener('dragover',function(e){e.preventDefault();e.stopPropagation();dz.classList.add('dz-active');});
      dz.addEventListener('dragleave',function(){dz.classList.remove('dz-active');});
      dz.addEventListener('drop',function(e){
        e.preventDefault();e.stopPropagation();
        dz.classList.remove('dz-active','dz-visible');
        var fromId=e.dataTransfer.getData('text/plain');
        if(fromId) window.parent.postMessage({type:'moveToRoot',fromId:fromId},'*');
      });
    }
    return dz;
  }
  function showRootDropZone(){getRootDropZone().classList.add('dz-visible');}
  function hideRootDropZone(){var dz=document.getElementById('wysiwyg-root-dropzone');if(dz)dz.classList.remove('dz-visible','dz-active');}
  // Returns true if the nearest ancestor container uses flex-row direction
  function isParentRow(el){
    var p=el.parentElement;
    while(p){
      if(p.dataset&&(p.dataset.wysiwygType==='container')){
        return window.getComputedStyle(p).flexDirection==='row';
      }
      p=p.parentElement;
    }
    return false;
  }
  function bindInteractions(){
    // Ensure the root drop zone element exists
    getRootDropZone();
    document.querySelectorAll('[data-wysiwyg-id]').forEach(function(el){
      el.addEventListener('click',function(e){
        e.stopPropagation();
        window.parent.postMessage({type:'select',id:el.dataset.wysiwygId},'*');
      });
      el.removeAttribute('draggable');
      el.addEventListener('mousedown',function(){
        // Suppress drag if a text child is actively being edited
        var contentEl=el.querySelector('[data-wysiwyg-content-id]');
        if(contentEl&&contentEl.getAttribute('contenteditable')==='true') return;
        el.setAttribute('draggable','true');
      });
      el.addEventListener('mouseup',function(){el.removeAttribute('draggable');});
      el.addEventListener('dragstart',function(e){
        if(!el.getAttribute('draggable')){e.preventDefault();return;}
        dragFromId=el.dataset.wysiwygId;
        e.dataTransfer.effectAllowed='move';
        e.dataTransfer.setData('text/plain',el.dataset.wysiwygId);
        e.stopPropagation();
        // Use a compact label ghost so the dragged element itself doesn't obscure drop targets
        var label=el.querySelector('.wysiwyg-label');
        var ghost=document.createElement('div');
        ghost.textContent=(label?label.textContent.trim():'Block')||'Block';
        ghost.style.cssText='position:fixed;top:-999px;left:-999px;padding:3px 10px;background:#3b82f6;color:#fff;font-size:11px;font-weight:600;border-radius:4px;font-family:system-ui,sans-serif;pointer-events:none;';
        document.body.appendChild(ghost);
        e.dataTransfer.setDragImage(ghost,0,0);
        setTimeout(function(){document.body.removeChild(ghost);},0);
        showRootDropZone();
      });
      el.addEventListener('dragend',function(){el.removeAttribute('draggable');clearDropHints();hideRootDropZone();});
      var isContainer=el.dataset.wysiwygType==='container'||el.dataset.wysiwygType==='slideshow';
      if(isContainer){
        el.addEventListener('dragover',function(e){
          e.preventDefault();e.stopPropagation();
          if(isDragAncestorOf(el)) return;
          clearDropHints();
          el.classList.add('wysiwyg-drop-inside');
        });
        el.addEventListener('dragleave',function(e){
          if(!el.contains(e.relatedTarget)) clearDropHints();
        });
        el.addEventListener('drop',function(e){
          e.preventDefault();e.stopPropagation();
          var fromId=e.dataTransfer.getData('text/plain');
          var toId=el.dataset.wysiwygId;
          clearDropHints();
          if(fromId&&fromId!==toId&&!isDragAncestorOf(el)) window.parent.postMessage({type:'moveToContainer',fromId:fromId,containerId:toId},'*');
        });
      } else {
        // Non-container: direction-aware before/after drop hints
        el.addEventListener('dragover',function(e){
          e.preventDefault();e.stopPropagation();
          if(isDragAncestorOf(el)) return;
          clearDropHints();
          var rect=el.getBoundingClientRect();
          if(isParentRow(el)){
            if(e.clientX<rect.left+rect.width/2) el.classList.add('wysiwyg-drop-left');
            else el.classList.add('wysiwyg-drop-right');
          } else {
            if(e.clientY<rect.top+rect.height/2) el.classList.add('wysiwyg-drop-before');
            else el.classList.add('wysiwyg-drop-after');
          }
        });
        el.addEventListener('dragleave',function(){clearDropHints();});
        el.addEventListener('drop',function(e){
          e.preventDefault();e.stopPropagation();
          var fromId=e.dataTransfer.getData('text/plain');
          var toId=el.dataset.wysiwygId;
          clearDropHints();
          if(isDragAncestorOf(el)) return;
          var rect=el.getBoundingClientRect();
          var before=isParentRow(el)?(e.clientX<rect.left+rect.width/2):(e.clientY<rect.top+rect.height/2);
          if(fromId&&fromId!==toId) window.parent.postMessage({type:'reorder',fromId:fromId,toId:toId,before:before},'*');
        });
      }
    });
    // Rich-text editing: double-click opens TipTap overlay in parent
    document.querySelectorAll('[data-wysiwyg-type="rich-text"]').forEach(function(el){
      el.addEventListener('dblclick',function(e){
        e.stopPropagation();
        var rect=el.getBoundingClientRect();
        window.parent.postMessage({type:'richTextEdit',id:el.dataset.wysiwygId,rect:{top:rect.top,left:rect.left,width:rect.width,height:rect.height}},'*');
      });
    });
    // Text editing: double-click to activate, blur to save, Escape to exit
    document.querySelectorAll('[data-wysiwyg-content-id]').forEach(function(el){
      // Clean rendered HTML, captured before client JS (folio:render) can mutate it
      el.__folioClean=el.innerHTML;
      el.addEventListener('dblclick',function(e){
        e.stopPropagation();
        // Drop client-JS DOM changes so only the user's edits get saved
        if(el.getAttribute('contenteditable')!=='true'&&el.__folioClean!=null&&el.innerHTML!==el.__folioClean) el.innerHTML=el.__folioClean;
        el.setAttribute('contenteditable','true');
        el.focus();
        // Place caret at the clicked position
        if(document.caretRangeFromPoint){
          var r=document.caretRangeFromPoint(e.clientX,e.clientY);
          if(r){var sel=window.getSelection();sel.removeAllRanges();sel.addRange(r);}
        }
      });
      el.addEventListener('focus',function(){activeContentId=el.dataset.wysiwygContentId;});
      el.addEventListener('blur',function(){
        // The saved content is the new clean baseline (no updateBlocks follows a content save)
        el.__folioClean=el.innerHTML;
        window.parent.postMessage({type:'content',id:el.dataset.wysiwygContentId,html:el.innerHTML},'*');
        el.setAttribute('contenteditable','false');
        activeContentId=null;
      });
      el.addEventListener('keydown',function(e){
        if(e.key==='Escape'){e.preventDefault();el.blur();}
      });
      // While in edit mode, prevent click from bubbling to the select handler
      el.addEventListener('click',function(e){
        if(el.getAttribute('contenteditable')==='true') e.stopPropagation();
      });
    });
  }
  function clearDropHints(){
    document.querySelectorAll('.wysiwyg-drop-before,.wysiwyg-drop-after,.wysiwyg-drop-inside,.wysiwyg-drop-left,.wysiwyg-drop-right').forEach(function(el){
      el.classList.remove('wysiwyg-drop-before','wysiwyg-drop-after','wysiwyg-drop-inside','wysiwyg-drop-left','wysiwyg-drop-right');
    });
  }
  // Delete/Backspace removes the selected block (when not editing text)
  document.addEventListener('keydown',function(e){
    if(e.key!=='Delete'&&e.key!=='Backspace')return;
    var ae=document.activeElement;
    if(ae&&ae.getAttribute('contenteditable')==='true')return;
    if(selectedId) window.parent.postMessage({type:'deleteSelected',id:selectedId},'*');
  });
  // Ctrl/Cmd+D duplicates the selected block (when not editing text)
  document.addEventListener('keydown',function(e){
    if(!(e.ctrlKey||e.metaKey)||e.altKey||e.shiftKey||(e.key!=='d'&&e.key!=='D'))return;
    var ae=document.activeElement;
    if(ae&&ae.getAttribute('contenteditable')==='true'){
      // Editing text: block only the browser bookmark shortcut (Cmd on Mac,
      // Ctrl elsewhere); Ctrl+D on a Mac is forward-delete.
      var mac=/Mac|iPhone|iPad/i.test(navigator.platform||'');
      if(mac?e.metaKey:e.ctrlKey)e.preventDefault();
      return;
    }
    e.preventDefault();
    if(selectedId) window.parent.postMessage({type:'duplicateSelected',id:selectedId},'*');
  });
  // Prevent links and buttons from navigating / submitting in the preview
  document.addEventListener('click',function(e){
    var t=e.target;
    while(t&&t!==document){
      if(t.tagName==='A'||t.tagName==='BUTTON'||t.tagName==='FORM'){e.preventDefault();break;}
      t=t.parentElement;
    }
  },true);
  // Sub-navigation dropdown mode: the burger opens the list below md
  document.addEventListener('click',function(e){
    var b=e.target&&e.target.closest?e.target.closest('.folio-subnav-burger'):null;
    if(!b)return;
    var root=b.closest('.folio-subnav--dropdown');if(!root)return;
    var open=!root.classList.contains('is-open');
    root.classList.toggle('is-open',open);
    b.setAttribute('aria-expanded',open?'true':'false');
  },true);
  // Sub-navigation expand / dropdown mode: toggle a group like nav.js does on the site
  document.addEventListener('click',function(e){
    var tg=e.target&&e.target.closest?e.target.closest('.folio-subnav-toggle'):null;
    if(!tg)return;
    var li=tg.closest('li.folio-subnav-item');
    var kids=li&&li.querySelector(':scope > .folio-subnav-children');
    if(!kids)return;
    var open=kids.hidden;
    kids.hidden=!open;
    li.classList.toggle('is-open',open);
    li.querySelectorAll(':scope > .folio-subnav-toggle').forEach(function(t){t.setAttribute('aria-expanded',open?'true':'false');});
    var ch=li.querySelector(':scope > .folio-subnav-toggle [data-chevron]');
    if(ch)ch.style.transform=open?'rotate(180deg)':'';
  },true);
  document.addEventListener('click',function(){window.parent.postMessage({type:'select',id:null},'*');});
  window.addEventListener('message',function(e){
    if(e.source!==window.parent)return;
    var msg=e.data;if(!msg||!msg.type)return;
    if(msg.type==='hitTest'){
      var hit=document.elementFromPoint(msg.x,msg.y);
      var hb=hit&&hit.closest?hit.closest('[data-wysiwyg-id]'):null;
      window.parent.postMessage({type:'hitTestResult',id:hb?hb.getAttribute('data-wysiwyg-id'):null,dropType:msg.dropType},'*');
    }
    if(msg.type==='updateTheme'){
      var ts=document.getElementById('wysiwyg-theme-vars');
      if(!ts){ts=document.createElement('style');ts.id='wysiwyg-theme-vars';document.head.insertBefore(ts,document.getElementById('folio-custom-css'));}
      ts.textContent=msg.css;
    }
    if(msg.type==='viewport'){
      // One hundredth of the editor's visible height: what vh means in here.
      document.documentElement.style.setProperty('--folio-vh',(msg.height/100)+'px');
      reportHeightFresh();
      return;
    }
    if(msg.type==='updateCustomCss'){
      var cs=document.getElementById('folio-custom-css');
      if(!cs){cs=document.createElement('style');cs.id='folio-custom-css';document.head.insertBefore(cs,document.getElementById('wysiwyg-chrome'));}
      cs.textContent=msg.css;
    }
    if(msg.type==='select'){
      selectedId=msg.id!=null?msg.id:null;
      document.querySelectorAll('.wysiwyg-selected').forEach(function(el){el.classList.remove('wysiwyg-selected');});
      if(msg.id){var el=document.querySelector('[data-wysiwyg-id="'+msg.id+'"]');if(el){el.classList.add('wysiwyg-selected');el.scrollIntoView({behavior:'smooth',block:'nearest'});}}
    }
    if(msg.type==='updateBlocks'){
      if(activeContentId)return;
      document.getElementById('wysiwyg-root').innerHTML=msg.html;
      bindInteractions();
      // Re-initialise animation triggers for newly inserted DOM nodes
      if(typeof window.__animInitBlocks === 'function') window.__animInitBlocks();
      if(typeof window.__slideshowInitAll === 'function') window.__slideshowInitAll();
      fireRender();
      reportHeightFresh();
    }
    if(msg.type==='setContent'){
      var inner=document.querySelector('[data-wysiwyg-content-id="'+msg.id+'"]');
      var target=inner||(document.querySelector('[data-wysiwyg-id="'+msg.id+'"]'));
      if(target&&document.activeElement!==target){target.innerHTML=msg.html;if(inner)inner.__folioClean=msg.html;}
    }
  });
  new MutationObserver(function(){reportHeightFresh();}).observe(document.body,{childList:true,subtree:true,attributes:false});
  // Content also grows without DOM mutations (images and fonts loading,
  // custom CSS/JS, animations). Report every size change, or the canvas
  // iframe ends up shorter than its content and shows its own scrollbar.
  // Content sized in vh grows with the iframe, which would loop forever, so
  // the observer may only grow the canvas a few times in a row. Any real
  // change (mutation, block update, load) resets the budget.
  if(typeof ResizeObserver==='function') new ResizeObserver(function(){
    if(resizeBudget<=0) return;
    var before=lastHeight;
    reportHeight();
    if(lastHeight>before) resizeBudget--;
  }).observe(document.body);
  window.addEventListener('load',reportHeightFresh);
  // Each image/iframe that finishes loading (load doesn't bubble; capture it).
  document.addEventListener('load',reportHeightFresh,true);
  if(document.fonts&&document.fonts.ready) document.fonts.ready.then(reportHeightFresh);
  bindInteractions();
  reportHeight();
})();`;
}

// ── Escape helpers ────────────────────────────────────────────────────────────

// Mirror of site/lib/customCode.js — keep in sync.
/** Stop CSS from closing its own <style> tag. */
export function escapeStyleContent(css: string): string {
  return css.replace(/<\/style/gi, (m) => "<\\/" + m.slice(2));
}

/** Stop JS from closing its own <script> tag. */
export function escapeScriptContent(js: string): string {
  return js.replace(/<\/script/gi, (m) => "<\\/" + m.slice(2));
}

function esc(s: string): string {
  return s.replace(/&/g, "&amp;").replace(/</g, "&lt;").replace(/>/g, "&gt;");
}

function escAttr(s: string): string {
  return s
    .replace(/&/g, "&amp;")
    .replace(/"/g, "&quot;")
    .replace(/</g, "&lt;")
    .replace(/>/g, "&gt;");
}

function escHtml(s: string): string {
  return s.replace(/&/g, "&amp;").replace(/</g, "&lt;").replace(/>/g, "&gt;");
}
