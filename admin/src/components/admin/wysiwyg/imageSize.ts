/**
 * An Image block's intrinsic size (config.imgWidth / imgHeight). No React
 * imports: used by the iframe renderer as well as the inspector.
 */

/** Nunjucks' `int` filter: parseInt, 0 when that is not a number. */
function toInt(v: unknown): number {
  const n = parseInt(String(v ?? ""), 10);
  return Number.isNaN(n) ? 0 : n;
}

/**
 * The width/height attributes image.njk adds to the <img>: both values as
 * integers when both are positive, else nothing.
 */
export function intrinsicSizeAttrs(config: Record<string, unknown>): string {
  const w = toInt(config.imgWidth);
  const h = toInt(config.imgHeight);
  return w > 0 && h > 0 ? ` width="${w}" height="${h}"` : "";
}

/**
 * An inspector input's value as a size to store: a positive whole number of
 * pixels, or undefined (the key is removed) for anything else.
 */
export function parseIntrinsicSize(input: string): number | undefined {
  const s = input.trim();
  if (!/^\d+$/.test(s)) return undefined;
  const n = Number(s);
  return n > 0 && Number.isSafeInteger(n) ? n : undefined;
}
