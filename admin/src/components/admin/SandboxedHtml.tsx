import { useEffect, useMemo, useRef, useState } from "react";

/** The tallest the frame grows, so a bogus height message can't stretch the page forever. */
const MAX_HEIGHT = 20000;

/**
 * Stored HTML (an article body, which agents can write too) shown in a
 * sandboxed iframe instead of the admin's own document. In the admin's DOM a
 * fixed-position iframe or a stylesheet in the body could cover the admin
 * with a lookalike sign-in page or restyle it. In here it gets an opaque
 * origin (never add allow-same-origin: no cookies, no admin API), can't
 * submit forms, open popups or navigate the admin, and anything fixed stays
 * inside the frame. Scripts run only to report the content height.
 */
export function SandboxedHtml({
  html,
  title,
  className,
}: {
  html: string;
  title: string;
  className?: string;
}) {
  const ref = useRef<HTMLIFrameElement>(null);
  const [height, setHeight] = useState(200);

  const srcdoc = useMemo(() => {
    // The admin's current theme variables (kept in #folio-theme), so the
    // preview uses the site's colors and fonts.
    const theme = document.getElementById("folio-theme")?.textContent ?? "";
    return `<!DOCTYPE html>
<html><head><meta charset="UTF-8">
<base target="_blank">
<link rel="stylesheet" href="${location.origin}/site-assets/tailwind.css">
<style>${theme.replace(/<\/style/gi, "<\\/style")}
  html, body { margin: 0; padding: 0; overflow: hidden; background: transparent; }
  body { font-family: var(--font-body, system-ui); color: var(--color-text, #111); }
  h1, h2, h3, h4, h5, h6 { font-family: var(--font-heading, var(--font-body, system-ui)); }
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
  .prose img { max-width: 100%; height: auto; }
</style>
<script>
  function folioReportHeight() {
    parent.postMessage({ type: "folio-preview-height", value: document.documentElement.scrollHeight }, "*");
  }
  addEventListener("load", folioReportHeight);
  new ResizeObserver(folioReportHeight).observe(document.documentElement);
</script>
</head><body><div class="prose max-w-none">${html}</div></body></html>`;
  }, [html]);

  useEffect(() => {
    function onMessage(e: MessageEvent) {
      if (e.source !== ref.current?.contentWindow) return;
      if (e.data?.type === "folio-preview-height" && typeof e.data.value === "number") {
        setHeight(Math.min(Math.max(Math.ceil(e.data.value), 40), MAX_HEIGHT));
      }
    }
    window.addEventListener("message", onMessage);
    return () => window.removeEventListener("message", onMessage);
  }, []);

  return (
    <iframe
      ref={ref}
      title={title}
      srcDoc={srcdoc}
      // Never add allow-same-origin, allow-forms, allow-popups or
      // allow-top-navigation: see the comment above.
      sandbox="allow-scripts"
      className={className}
      style={{ width: "100%", height, border: 0, display: "block" }}
    />
  );
}
