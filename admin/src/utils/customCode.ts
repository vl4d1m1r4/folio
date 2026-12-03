import type { CustomCode } from "../api/types";

/**
 * Coerce a stored custom_code value (raw JSON from settings) into three
 * strings, so a partial or wrong-typed value can't crash the editors.
 */
export function normalizeCustomCode(v: unknown): CustomCode {
  const o =
    v !== null && typeof v === "object" ? (v as Record<string, unknown>) : {};
  const str = (x: unknown) => (typeof x === "string" ? x : "");
  return { css: str(o.css), js: str(o.js), site_html: str(o.site_html) };
}
