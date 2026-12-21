// Link references, as site/lib/links.js resolves them: a link field may hold
// folio:page/<id>, folio:article/<id> or folio:product/<id>, optionally with
// #fragment. The canvas can't resolve them (links don't navigate there), so
// it renders them as "#". Files are linked by their plain /uploads/<name> URL.

export type LinkRefKind = "page" | "article" | "product";

export interface LinkRef {
  kind: LinkRefKind;
  id: number;
  fragment: string;
}

const REF = /^folio:(page|article|product)\/([1-9][0-9]*)(#[\s\S]*)?$/;

/** The parsed reference, or null for anything else. */
export function parseLinkRef(value: unknown): LinkRef | null {
  if (typeof value !== "string") return null;
  const m = REF.exec(value);
  if (!m) return null;
  return { kind: m[1] as LinkRefKind, id: Number(m[2]), fragment: m[3] ?? "" };
}

/** Whether value is meant as a reference (starts with "folio:"). */
export function isLinkRef(value: unknown): boolean {
  return typeof value === "string" && value.startsWith("folio:");
}

/** folio:<kind>/<id> plus an optional fragment ("#top" or "top"). */
export function makeLinkRef(kind: LinkRefKind, id: number, fragment = ""): string {
  const f = fragment && !fragment.startsWith("#") ? `#${fragment}` : fragment;
  return `folio:${kind}/${id}${f}`;
}

/** The upload's stored file name of a /uploads/<name> link, else null. */
export function uploadFilename(value: unknown): string | null {
  if (typeof value !== "string") return null;
  const m = /^\/uploads\/([^/?#]+)(?:[?#].*)?$/.exec(value);
  return m ? m[1] : null;
}

/** The href the canvas shows for a link value: "#" for a reference. */
export function canvasHref(value: string): string {
  return isLinkRef(value) ? "#" : value;
}

/** "Page", "Article" or "Product". */
export function linkKindLabel(kind: LinkRefKind): string {
  return kind === "page" ? "Page" : kind === "article" ? "Article" : "Product";
}

/**
 * A title for the active language from an item's translations: that
 * language's, else the default language's, else the first one's.
 */
export function titleFor(
  translations: ReadonlyArray<{ lang_code: string; title: string }> | null | undefined,
  lang: string,
  defaultLang: string,
): string {
  const list = translations ?? [];
  return (
    list.find((t) => t.lang_code === lang)?.title ||
    list.find((t) => t.lang_code === defaultLang)?.title ||
    list[0]?.title ||
    ""
  );
}

/** Items whose title contains query (case-insensitive); all for an empty query. */
export function filterByTitle<T extends { title: string }>(items: T[], query: string): T[] {
  const q = query.trim().toLocaleLowerCase();
  if (!q) return items;
  return items.filter((i) => i.title.toLocaleLowerCase().includes(q));
}

/**
 * What LinkField shows for value: a chip for a reference or an /uploads link
 * while the field is not being edited, else the text input. Half-typed text
 * stays text until the field loses focus.
 */
export function linkFieldView(value: string, editing: boolean): "ref" | "file" | "text" {
  if (editing) return "text";
  if (parseLinkRef(value)) return "ref";
  if (uploadFilename(value)) return "file";
  return "text";
}

/**
 * Whether an item is not on the site yet: a page that isn't published, an
 * article or product without a publish date or with one in the future.
 */
export function isUnpublished(
  item: { is_published?: boolean; published_at?: string | null },
  now: Date = new Date(),
): boolean {
  if ("is_published" in item && item.is_published !== undefined) return !item.is_published;
  if (!item.published_at) return true;
  const t = Date.parse(item.published_at);
  return Number.isFinite(t) && t > now.getTime();
}
