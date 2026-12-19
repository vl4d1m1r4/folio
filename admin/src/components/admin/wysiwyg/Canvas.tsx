import { useRef, useEffect, useCallback, useState } from "react";
import type { BlockType, CustomCode } from "../../../api/types";
import {
  buildSrcdoc,
  canvasCustomCss,
  renderBlocksHtml,
  type RenderBlock,
  type NavSnapshot,
  type ArticleCtx,
  type ProductCtx,
} from "./iframeRenderer";
import { RichTextEditor } from "../RichTextEditor";
import { translatedField } from "./blockText";
import { canvasThemeCss } from "../../../utils/theme";

/** Padding around the page in the editing area, in px. */
const CANVAS_PADDING = 32;
import {
  PALETTE_DROP_EVENT,
  PALETTE_MOVE_EVENT,
  type PalettePointDetail,
} from "./LeftSidebar";

type ViewportMode = "desktop" | "tablet" | "mobile";

interface CanvasProps {
  blocks: RenderBlock[];
  selectedBlockId: string | null;
  activeLang: string;
  mode: "home" | "page" | "article" | "product";
  themeVars: Record<string, string>;
  viewportMode: ViewportMode;
  /** Desktop preview width; default the full width. */
  canvasWidth?: string;
  onSelect: (id: string | null) => void;
  onReorder: (fromId: string, toId: string, before: boolean) => void;
  onContentChange: (id: string, html: string) => void;
  onPaletteDrop: (
    type: BlockType,
    targetId: string | null,
    patternId?: string,
  ) => void;
  paletteDragType: BlockType | null;
  onDelete: () => void;
  onDuplicate: () => void;
  onMoveToContainer: (fromId: string, containerId: string) => void;
  onMoveToRoot: (fromId: string) => void;
  articleCtx?: ArticleCtx;
  productCtx?: ProductCtx;
  /** Shop currency for mock product prices (product grids / standalone cards). */
  shopCurrency?: string;
  /** Product category names by id (product-grid source badge). */
  categoryNames?: Record<number, string>;
  navSnapshot?: NavSnapshot;
  animating?: boolean;
  /** Settings → Custom Code: CSS + JS applied in the preview (site_html never is). */
  customCode?: CustomCode;
}

export function Canvas({
  blocks,
  selectedBlockId,
  activeLang,
  mode,
  themeVars,
  viewportMode,
  canvasWidth,
  onSelect,
  onReorder,
  onContentChange,
  onPaletteDrop,
  paletteDragType,
  onDelete,
  onDuplicate,
  onMoveToContainer,
  onMoveToRoot,
  articleCtx,
  productCtx,
  shopCurrency,
  categoryNames,
  navSnapshot = {},
  animating = false,
  customCode,
}: CanvasProps) {
  const iframeRef = useRef<HTMLIFrameElement>(null);
  const areaRef = useRef<HTMLDivElement>(null);
  // The pattern being dropped while the iframe answers the hit test.
  const pendingPatternRef = useRef<string | undefined>(undefined);
  const initialSrcdocRef = useRef<string | null>(null);
  const skipUpdateRef = useRef(false);
  const latestHtmlRef = useRef<string>("");
  const [iframeHeight, setIframeHeight] = useState(600);
  const [isDragOver, setIsDragOver] = useState(false);
  // Bumped to make React re-apply a rebuilt srcdoc (reloads the iframe).
  const [, setSrcdocVersion] = useState(0);
  // The custom JS baked into the current srcdoc; a change requires a reload.
  const srcdocJsRef = useRef<string>(customCode?.js ?? "");
  const customCss = customCode?.css ?? "";
  const customJs = customCode?.js ?? "";

  // State for the inline rich-text editor overlay
  type RichEditState = {
    id: string;
    content: string;
    /** Position relative to the viewport (fixed positioning) */
    top: number;
    left: number;
    width: number;
    minHeight: number;
  };
  const [richEdit, setRichEdit] = useState<RichEditState | null>(null);
  const richEditContentRef = useRef<string>("");

  /** Recursively find a block by id in the block tree. */
  function findRenderBlock(
    list: RenderBlock[],
    id: string,
  ): RenderBlock | null {
    for (const b of list) {
      if (b.id === id) return b;
      if (b.children) {
        const found = findRenderBlock(b.children, id);
        if (found) return found;
      }
    }
    return null;
  }

  /**
   * If `targetId` is a direct child of a slideshow block, return
   * { slideshowId, index } so the canvas can navigate to that slide.
   */
  function findSlideshowParent(
    list: RenderBlock[],
    targetId: string,
  ): { slideshowId: string; index: number } | null {
    for (const b of list) {
      if (b.type === "slideshow" && b.children) {
        const visible = b.children
          .filter((ch) => ch.visible !== false)
          .sort((a, d) => (a.order ?? 0) - (d.order ?? 0));
        const idx = visible.findIndex((ch) => ch.id === targetId);
        if (idx !== -1) return { slideshowId: b.id, index: idx };
      }
      if (b.children) {
        const found = findSlideshowParent(b.children, targetId);
        if (found) return found;
      }
    }
    return null;
  }

  /** Extract text content from a block given the current mode/lang. */
  function getRichTextContent(block: RenderBlock): string {
    return (
      (translatedField(block, mode, activeLang, "content") as string) ?? ""
    );
  }

  // Build srcdoc once on first render
  if (!initialSrcdocRef.current) {
    initialSrcdocRef.current = buildSrcdoc(
      blocks,
      themeVars,
      activeLang,
      mode,
      navSnapshot,
      articleCtx,
      customCode,
      productCtx,
      shopCurrency,
      categoryNames,
    );
  }

  // Custom JS changed: rebuild the srcdoc so the script runs from a clean page.
  useEffect(() => {
    if (customJs === srcdocJsRef.current) return;
    srcdocJsRef.current = customJs;
    initialSrcdocRef.current = buildSrcdoc(
      blocks,
      themeVars,
      activeLang,
      mode,
      navSnapshot,
      articleCtx,
      customCode,
      productCtx,
      shopCurrency,
      categoryNames,
    );
    setSrcdocVersion((v) => v + 1);
  }, [customJs]);

  // Custom CSS changed: swap the style tag in place.
  useEffect(() => {
    iframeRef.current?.contentWindow?.postMessage(
      { type: "updateCustomCss", css: canvasCustomCss(customCss) },
      "*",
    );
  }, [customCss]);

  // Send updated blocks to iframe whenever they change
  useEffect(() => {
    const html = renderBlocksHtml(
      blocks,
      activeLang,
      mode,
      navSnapshot,
      articleCtx,
      productCtx,
      shopCurrency,
      categoryNames,
    );
    // Always keep the latest HTML: a srcdoc reload (custom JS change) replays
    // it in handleLoad, even after an inline edit skipped the push below.
    latestHtmlRef.current = html;
    if (skipUpdateRef.current) {
      skipUpdateRef.current = false;
      return;
    }
    const iframe = iframeRef.current;
    if (!iframe?.contentWindow) return;
    iframe.contentWindow.postMessage({ type: "updateBlocks", html }, "*");
  }, [blocks, activeLang, mode, navSnapshot, articleCtx, productCtx, shopCurrency, categoryNames]);

  // Mirror selectedBlockId into iframe
  useEffect(() => {
    const iframe = iframeRef.current;
    if (!iframe?.contentWindow) return;
    iframe.contentWindow.postMessage(
      { type: "select", id: selectedBlockId },
      "*",
    );
    // If the selected block is inside a slideshow, navigate the slideshow to it
    if (selectedBlockId) {
      const parent = findSlideshowParent(blocks, selectedBlockId);
      if (parent) {
        iframe.contentWindow.postMessage(
          {
            type: "slideshow-goto",
            slideshowId: parent.slideshowId,
            index: parent.index,
          },
          "*",
        );
      }
    }
  }, [selectedBlockId]);

  // Send animation preview toggle to iframe
  useEffect(() => {
    const iframe = iframeRef.current;
    if (!iframe?.contentWindow) return;
    iframe.contentWindow.postMessage(
      { type: animating ? "anim-preview-start" : "anim-preview-stop" },
      "*",
    );
  }, [animating]);

  // Receive postMessages from iframe
  useEffect(() => {
    function onMessage(e: MessageEvent) {
      // Only trust messages from our own canvas iframe.
      if (e.source !== iframeRef.current?.contentWindow) return;
      const msg = e.data;
      if (!msg?.type) return;
      if (msg.type === "hitTestResult") {
        const patternId = pendingPatternRef.current;
        pendingPatternRef.current = undefined;
        onPaletteDrop(
          msg.dropType as BlockType,
          (msg.id as string) ?? null,
          patternId,
        );
        return;
      }
      if (msg.type === "select") onSelect(msg.id ?? null);
      if (msg.type === "reorder")
        onReorder(msg.fromId, msg.toId, msg.before ?? true);
      if (msg.type === "height") setIframeHeight(Math.max(msg.value, 400));
      if (msg.type === "content") {
        skipUpdateRef.current = true;
        onContentChange(msg.id, msg.html);
      }
      if (msg.type === "deleteSelected") onDelete();
      if (msg.type === "duplicateSelected") onDuplicate();
      if (msg.type === "moveToContainer")
        onMoveToContainer(msg.fromId, msg.containerId);
      if (msg.type === "moveToRoot") onMoveToRoot(msg.fromId);
      if (msg.type === "richTextEdit") {
        const block = findRenderBlock(blocks, msg.id as string);
        if (!block) return;
        const initialContent = getRichTextContent(block);
        richEditContentRef.current = initialContent;
        const iframeRect = iframeRef.current?.getBoundingClientRect();
        const blockRect = msg.rect as {
          top: number;
          left: number;
          width: number;
          height: number;
        };
        setRichEdit({
          id: msg.id as string,
          content: initialContent,
          top: (iframeRect?.top ?? 0) + blockRect.top,
          left: (iframeRect?.left ?? 0) + blockRect.left,
          width: blockRect.width,
          minHeight: Math.max(blockRect.height, 200),
        });
        onSelect(msg.id as string);
      }
    }
    window.addEventListener("message", onMessage);
    return () => window.removeEventListener("message", onMessage);
  }, [
    onSelect,
    onReorder,
    onContentChange,
    onDelete,
    onDuplicate,
    onMoveToContainer,
    onMoveToRoot,
    onPaletteDrop,
    blocks,
    activeLang,
    mode,
  ]);

  // Push updated theme vars into the iframe whenever they change
  useEffect(() => {
    const iframe = iframeRef.current;
    if (!iframe?.contentWindow) return;
    iframe.contentWindow.postMessage(
      { type: "updateTheme", css: canvasThemeCss(themeVars) },
      "*",
    );
  }, [themeVars]);

  // What vh means inside the canvas: the visible height of the editing area
  // (less its padding), the screen the page is previewed on. The iframe itself
  // is as tall as its content, so its own vh would grow with every block.
  const viewportHeight = useCallback(() => {
    const area = areaRef.current;
    return area ? Math.max(area.clientHeight - 2 * CANVAS_PADDING, 320) : 900;
  }, []);
  const sentViewportRef = useRef(0);
  const sendViewport = useCallback((force = false) => {
    const h = viewportHeight();
    if (!force && h === sentViewportRef.current) return;
    sentViewportRef.current = h;
    iframeRef.current?.contentWindow?.postMessage({ type: "viewport", height: h }, "*");
  }, [viewportHeight]);
  useEffect(() => {
    const area = areaRef.current;
    if (!area || typeof ResizeObserver !== "function") return;
    const ro = new ResizeObserver(() => sendViewport());
    ro.observe(area);
    return () => ro.disconnect();
  }, [sendViewport]);

  // After iframe loads, flush the latest blocks (may have arrived before the
  // iframe's message listener was ready) and send current selection state.
  const handleLoad = useCallback(() => {
    const iframe = iframeRef.current;
    if (!iframe?.contentWindow) return;
    sendViewport(true);
    iframe.contentWindow.postMessage(
      { type: "updateTheme", css: canvasThemeCss(themeVars) },
      "*",
    );
    iframe.contentWindow.postMessage(
      { type: "updateCustomCss", css: canvasCustomCss(customCss) },
      "*",
    );
    iframe.contentWindow.postMessage(
      { type: "updateBlocks", html: latestHtmlRef.current },
      "*",
    );
    iframe.contentWindow.postMessage(
      { type: "select", id: selectedBlockId },
      "*",
    );
  }, [selectedBlockId, themeVars, customCss, sendViewport]);

  // Palette drags (pointer-driven, see LeftSidebar's PaletteItem): highlight
  // the canvas while the pointer is over it, and on release ask the sandboxed
  // iframe which block is under the point. It answers with "hitTestResult".
  useEffect(() => {
    function inside(el: Element | null, x: number, y: number) {
      const r = el?.getBoundingClientRect();
      return !!r && x >= r.left && x <= r.right && y >= r.top && y <= r.bottom;
    }
    // The whole canvas area takes drops: below or beside the page appends
    // to the end, so a short page still has room to drop onto.
    function onMove(e: Event) {
      const { x, y } = (e as CustomEvent<PalettePointDetail>).detail;
      setIsDragOver(inside(areaRef.current, x, y));
    }
    function onDrop(e: Event) {
      const { type, x, y, patternId } = (e as CustomEvent<PalettePointDetail>)
        .detail;
      setIsDragOver(false);
      const iframe = iframeRef.current;
      if (!inside(areaRef.current, x, y)) return;
      if (!iframe?.contentWindow || !inside(iframe, x, y)) {
        onPaletteDrop(type, null, patternId);
        return;
      }
      pendingPatternRef.current = patternId;
      const rect = iframe.getBoundingClientRect();
      iframe.contentWindow.postMessage(
        { type: "hitTest", x: x - rect.left, y: y - rect.top, dropType: type },
        "*",
      );
    }
    window.addEventListener(PALETTE_MOVE_EVENT, onMove);
    window.addEventListener(PALETTE_DROP_EVENT, onDrop);
    return () => {
      window.removeEventListener(PALETTE_MOVE_EVENT, onMove);
      window.removeEventListener(PALETTE_DROP_EVENT, onDrop);
    };
  }, [onPaletteDrop]);

  const viewportWidth =
    viewportMode === "tablet"
      ? "768px"
      : viewportMode === "mobile"
        ? "390px"
        : (canvasWidth ?? "100%");

  function closeRichEdit() {
    if (!richEdit) return;
    const html = richEditContentRef.current;
    skipUpdateRef.current = true;
    onContentChange(richEdit.id, html);
    // Push updated content back into the iframe so it reflects the change immediately
    iframeRef.current?.contentWindow?.postMessage(
      { type: "setContent", id: richEdit.id, html },
      "*",
    );
    setRichEdit(null);
  }

  return (
    <div
      ref={areaRef}
      className="flex-1 overflow-auto relative bg-(--color-bg-surface) bg-[radial-gradient(var(--color-border)_1px,transparent_1px)] bg-size-[20px_20px]">
      <div className="flex justify-center min-h-full" style={{ padding: CANVAS_PADDING }}>
        <div
          className="shadow-xl min-h-full relative transition-all duration-200"
          style={{
            width: viewportWidth,
            maxWidth: "100%",
            background: themeVars["--color-bg"] ?? "#fff",
          }}
        >
          <iframe
            ref={iframeRef}
            srcDoc={initialSrcdocRef.current}
            // Never add allow-same-origin: client custom JS runs in here and
            // must not reach the admin's token or API.
            sandbox="allow-scripts"
            className="w-full border-none block"
            style={{
              height: `${iframeHeight}px`,
              minHeight: "400px",
              // No hover effects inside the canvas during a palette drag.
              pointerEvents: paletteDragType ? "none" : undefined,
            }}
            title="WYSIWYG Canvas"
            onLoad={handleLoad}
          />
          {/* Drop highlight while a palette block is dragged over the canvas */}
          {paletteDragType && (
            <div
              className="absolute inset-0 pointer-events-none"
              style={{
                zIndex: 10,
                background: isDragOver
                  ? "rgba(59,130,246,0.06)"
                  : "transparent",
                border: isDragOver
                  ? "2px dashed rgba(59,130,246,0.5)"
                  : "2px dashed transparent",
                transition: "all 0.1s",
              }}
            />
          )}
        </div>
      </div>

      {/* Rich-text inline editor overlay — rendered fixed over the block */}
      {richEdit && (
        <>
          {/* Scrim — click to save & close */}
          <div
            className="fixed inset-0"
            style={{ zIndex: 40, background: "rgba(0,0,0,0.25)" }}
            onMouseDown={(e) => {
              e.preventDefault();
              closeRichEdit();
            }}
          />
          {/* Editor panel */}
          <div
            className="fixed rounded-lg shadow-2xl overflow-hidden"
            style={{
              zIndex: 41,
              top: richEdit.top,
              left: richEdit.left,
              width: richEdit.width,
              minHeight: richEdit.minHeight,
              maxHeight: "80vh",
              display: "flex",
              flexDirection: "column",
              background: "var(--color-bg, #fff)",
              border: "2px solid var(--color-accent, #3b82f6)",
            }}
            onKeyDown={(e) => {
              if (e.key === "Escape") closeRichEdit();
            }}
          >
            {/* Done button */}
            <div
              className="flex items-center justify-between px-3 py-1.5 border-b"
              style={{
                borderColor: "var(--color-border,#e2e8f0)",
                background: "var(--color-bg-surface,#f8fafc)",
              }}
            >
              <span
                className="text-xs font-semibold"
                style={{ color: "var(--color-muted,#64748b)" }}
              >
                Rich Text — editing
              </span>
              <button
                type="button"
                className="text-xs px-3 py-1 rounded text-white"
                style={{ background: "var(--color-accent,#3b82f6)" }}
                onMouseDown={(e) => {
                  e.preventDefault();
                  closeRichEdit();
                }}
              >
                Done
              </button>
            </div>
            <div className="flex-1 overflow-y-auto">
              <RichTextEditor
                value={richEdit.content}
                onChange={(html) => {
                  richEditContentRef.current = html;
                }}
              />
            </div>
          </div>
        </>
      )}
    </div>
  );
}
