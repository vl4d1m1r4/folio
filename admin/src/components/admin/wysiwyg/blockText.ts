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
 * Link fields: config holds the value every language shares and
 * translations[lang] overrides it; an empty override counts as none.
 * Mirrors sharedLinkKeys in backend/internal/api/handlers/public.go.
 */
export const SHARED_LINK_KEYS: ReadonlySet<string> = new Set(["href", "cta_url", "linkUrl"]);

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
    // An empty link override is no override (as the backend merges it).
    if (v !== undefined && !(SHARED_LINK_KEYS.has(key) && v === "")) return v;
  }
  return block.config[key];
}

/**
 * The block's config with the given keys taken from the active language, as
 * {@link translatedField} reads them. Used where a renderer reads several
 * fields from one config object (links and alt text, for example).
 */
export function translatedConfig(
  block: {
    config: Record<string, unknown>;
    translations?: Record<string, Record<string, unknown>>;
  },
  mode: BuilderMode,
  lang: string,
  keys: readonly string[],
): Record<string, unknown> {
  const out = { ...block.config };
  for (const k of keys) out[k] = translatedField(block, mode, lang, k);
  return out;
}

type FieldBlock = {
  config: Record<string, unknown>;
  translations?: Record<string, Record<string, unknown>>;
};

/**
 * Whether a link or alt-text field is edited as a per-language override:
 * in a translating builder, in any language but the site's default one.
 */
function isOverride(mode: BuilderMode, lang: string, defaultLang: string): boolean {
  return usesTranslations(mode) && lang !== defaultLang;
}

/**
 * Sets a field that is usually the same in every language (a link, an alt
 * text). `config` holds the shared value and `translations[lang]` an
 * override for one language:
 * - page trees, and the default language, write `config`; the default
 *   language's own override is removed so the edit shows;
 * - another language writes its override, and an empty value removes it,
 *   falling back to the shared value.
 * Returns the new config and translations; the block is not modified.
 */
export function setSharedField(
  block: FieldBlock,
  mode: BuilderMode,
  lang: string,
  defaultLang: string,
  key: string,
  value: string,
): { config: Record<string, unknown>; translations?: Record<string, Record<string, unknown>> } {
  if (!usesTranslations(mode)) {
    return { config: { ...block.config, [key]: value }, translations: block.translations };
  }
  const override = isOverride(mode, lang, defaultLang);
  const config = override ? block.config : { ...block.config, [key]: value };
  const translations = { ...(block.translations ?? {}) };
  const entry = { ...(translations[lang] ?? {}) };
  if (override && value !== "") {
    entry[key] = value;
  } else {
    delete entry[key];
  }
  if (Object.keys(entry).length > 0) {
    translations[lang] = entry;
  } else {
    delete translations[lang];
  }
  if (!block.translations && Object.keys(translations).length === 0) {
    return { config };
  }
  return { config, translations };
}

/**
 * What an inspector input for a shared field shows: the value, and in a
 * language that overrides it, the shared value as placeholder and a hint
 * naming the languages (`labels` maps codes to their names).
 */
export function sharedFieldView(
  block: FieldBlock,
  mode: BuilderMode,
  lang: string,
  defaultLang: string,
  key: string,
  labels: Record<string, string>,
): { value: string; placeholder?: string; hint?: string } {
  if (!isOverride(mode, lang, defaultLang)) {
    const v = translatedField(block, mode, lang, key);
    return { value: v == null ? "" : String(v), placeholder: undefined, hint: undefined };
  }
  const own = block.translations?.[lang]?.[key];
  const shared = block.config[key];
  return {
    value: own == null ? "" : String(own),
    placeholder: shared == null || shared === "" ? undefined : String(shared),
    hint: `(${labels[lang] ?? lang} only — leave empty to use the ${labels[defaultLang] ?? defaultLang} value)`,
  };
}

/** What InspectorPanel hands an inspector for its shared fields. */
export interface SharedFields {
  view: (key: string) => { value: string; placeholder?: string; hint?: string };
  onChange: (key: string, value: string) => void;
}
