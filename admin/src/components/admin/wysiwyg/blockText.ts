/**
 * Where a block keeps its text fields, per builder mode. No React imports:
 * used by the iframe renderer as well as the inspectors.
 */

export type BuilderMode = "home" | "page" | "article" | "product";

/**
 * Home, Article and Product layout blocks keep their text per language in
 * `translations[lang]`; page blocks keep it in `config`.
 */
export function usesTranslations(mode: BuilderMode): boolean {
  return mode === "home" || mode === "article" || mode === "product";
}

/**
 * A block's text field as the site shows it: the active language's
 * translation, falling back to `config` (the backend merges translations over
 * config the same way, and older layouts may only have the config value).
 */
export function translatedField(
  block: {
    config: Record<string, unknown>;
    translations?: Record<string, Record<string, unknown>>;
  },
  mode: BuilderMode,
  lang: string,
  key: string,
): unknown {
  if (usesTranslations(mode)) {
    const v = block.translations?.[lang]?.[key];
    if (v !== undefined) return v;
  }
  return block.config[key];
}
