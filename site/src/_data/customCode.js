/**
 * Global custom code from Settings → Custom Code: { css, js, site_html }.
 * `js` is pre-escaped for inlining in a <script> tag; `css` is injected by the
 * "custom-css-inject" transform in eleventy.config.js (after the theme).
 */
import { escapeScriptContent, fetchCustomCode } from "../../lib/customCode.js";

const BACKEND_URL = process.env.BACKEND_URL ?? "http://localhost:8080";

export default async function () {
  const code = await fetchCustomCode(BACKEND_URL);
  return { ...code, js: escapeScriptContent(code.js) };
}
