import { useEffect, useMemo, useRef } from "react";
import { createPortal } from "react-dom";
import type { BlockPattern, CustomCode } from "../../../api/types";
import {
  buildSrcdoc,
  type NavSnapshot,
  type RenderBlock,
} from "./iframeRenderer";

const PANEL_W = 420;
const PANEL_H = 320;
const FRAME_W = 1280;

/** What the preview needs to draw a pattern the way the canvas would. */
export interface PatternPreviewInputs {
  mode: "home" | "page" | "article" | "product";
  activeLang: string;
  themeVars: Record<string, string>;
  customCode?: CustomCode;
  navSnapshot?: NavSnapshot;
  shopCurrency?: string;
  categoryNames?: Record<number, string>;
  /** The block an insert would add (ids and text prepared as for the canvas). */
  prepare: (pattern: BlockPattern) => RenderBlock;
}

/**
 * A hover preview of a saved pattern: the pattern rendered by the canvas
 * renderer in a sandboxed 1280px iframe, scaled down into a small panel.
 */
export function PatternPreview({
  pattern,
  anchorRect,
  viewportHeight,
  mode,
  activeLang,
  themeVars,
  customCode,
  navSnapshot,
  shopCurrency,
  categoryNames,
  prepare,
}: {
  pattern: BlockPattern;
  anchorRect: DOMRect;
  /** The editor's visible height, so vh content previews as one screen. */
  viewportHeight: number;
} & PatternPreviewInputs) {
  const iframeRef = useRef<HTMLIFrameElement>(null);
  const srcdoc = useMemo(
    () =>
      buildSrcdoc(
        [prepare(pattern)],
        themeVars,
        activeLang,
        mode,
        navSnapshot,
        undefined,
        customCode,
        undefined,
        shopCurrency,
        categoryNames,
      ),
    // One build per shown pattern; the panel closes before inputs change.
    // eslint-disable-next-line react-hooks/exhaustive-deps
    [pattern.id],
  );
  const send = () =>
    iframeRef.current?.contentWindow?.postMessage(
      { type: "viewport", height: viewportHeight },
      "*",
    );
  useEffect(send, [viewportHeight]);

  const scale = PANEL_W / FRAME_W;
  const left = Math.min(anchorRect.right + 8, window.innerWidth - PANEL_W - 8);
  const top = Math.max(
    8,
    Math.min(anchorRect.top, window.innerHeight - PANEL_H - 8),
  );
  return createPortal(
    <div
      className="fixed z-50 overflow-hidden rounded-md border border-(--color-border) bg-white shadow-xl pointer-events-none"
      style={{ left, top, width: PANEL_W, height: PANEL_H }}
      role="img"
      aria-label={`Preview of ${pattern.name}`}
    >
      <iframe
        ref={iframeRef}
        srcDoc={srcdoc}
        // Never add allow-same-origin: client custom JS runs in here.
        sandbox="allow-scripts"
        title={`Preview of ${pattern.name}`}
        tabIndex={-1}
        onLoad={send}
        className="border-none block pointer-events-none"
        style={{
          width: FRAME_W,
          height: PANEL_H / scale,
          transform: `scale(${scale})`,
          transformOrigin: "top left",
        }}
      />
    </div>,
    document.body,
  );
}
