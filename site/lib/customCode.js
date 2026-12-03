/**
 * Global custom code (Settings → Custom Code): fetch + escaping helpers.
 * The admin canvas mirrors escapeStyleContent / escapeScriptContent in
 * admin/src/components/admin/wysiwyg/iframeRenderer.ts — keep them in sync.
 */

const EMPTY = { css: "", js: "", site_html: "" };

/** Stop CSS from closing its own <style> tag. */
export function escapeStyleContent(css) {
  return css.replace(/<\/style/gi, (m) => "<\\/" + m.slice(2));
}

/** Stop JS from closing its own <script> tag. */
export function escapeScriptContent(js) {
  return js.replace(/<\/script/gi, (m) => "<\\/" + m.slice(2));
}

/** Fetch {css, js, site_html} from the backend; empty strings on any failure. */
export async function fetchCustomCode(backendUrl) {
  try {
    const res = await fetch(`${backendUrl}/api/v1/config/custom-code`);
    if (res.ok) {
      const data = await res.json();
      const str = (v) => (typeof v === "string" ? v : "");
      return {
        css: str(data?.css),
        js: str(data?.js),
        site_html: str(data?.site_html),
      };
    }
  } catch {
    // fall through
  }
  console.warn("[folio] Could not fetch custom code — using empty fallback.");
  return { ...EMPTY };
}
