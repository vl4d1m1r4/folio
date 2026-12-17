// Top-level link style of the Sub-navigation block. Numbers are coerced and
// the case whitelisted so config text can't inject CSS. Mirrored by
// subnavTextStyle in admin/src/components/admin/wysiwyg/iframeRenderer.ts.
export function subnavTextStyle(c) {
  const cfg = c || {};
  let st = "";
  const fs = Number(cfg.font_size);
  if (fs > 0) st += `font-size:${fs}px;`;
  if (cfg.text_transform === "uppercase" || cfg.text_transform === "capitalize")
    st += `text-transform:${cfg.text_transform};`;
  const ls = Number(cfg.letter_spacing);
  if ((cfg.letter_spacing || cfg.letter_spacing === 0) && cfg.letter_spacing !== "" && Number.isFinite(ls))
    st += `letter-spacing:${ls}em;`;
  const fw = Math.trunc(Number(cfg.font_weight));
  if (fw > 0) st += `font-weight:${fw};`;
  return st;
}

// Gap step as a non-negative integer, or null when unset.
export function subnavGap(c) {
  const g = c && c.gap;
  if (g !== 0 && !g) return null;
  return Math.max(0, Math.trunc(Number(g)) || 0);
}
