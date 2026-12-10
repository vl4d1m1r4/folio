/**
 * Pure block-tree helpers for duplicating blocks and saved patterns. Type
 * imports only, so Node can run this file directly in the admin tests.
 */
import type { BuilderMode } from "./blockText";

export interface TreeBlock {
  id: string;
  type: string;
  name?: string;
  visible?: boolean;
  order?: number;
  config: Record<string, unknown>;
  translations?: Record<string, Record<string, unknown>>;
  children?: TreeBlock[];
}

export type NewId = (type: string) => string;

/** Deep copy with a fresh id on every block; `config.elementId` is dropped unless `keepElementId` accepts it. */
export function cloneWithFreshIds<T extends TreeBlock>(
  block: T,
  newId: NewId,
  keepElementId?: (id: string) => boolean,
): T {
  const config: Record<string, unknown> = { ...block.config };
  const el = config.elementId;
  if (!(typeof el === "string" && keepElementId?.(el))) delete config.elementId;
  const copy: T = { ...block, id: newId(block.type), config };
  if (block.translations) {
    copy.translations = Object.fromEntries(
      Object.entries(block.translations).map(([l, v]) => [l, { ...v }]),
    );
  }
  if (block.children) {
    copy.children = block.children.map((c) =>
      cloneWithFreshIds(c, newId, keepElementId),
    );
  }
  return copy;
}

/** Inserts a copy right after the original, under the same parent. */
export function duplicateInTree<T extends TreeBlock>(
  blocks: T[],
  id: string,
  newId: NewId,
): { blocks: T[]; copyId: string } | null {
  const idx = blocks.findIndex((b) => b.id === id);
  if (idx >= 0) {
    const copy = cloneWithFreshIds(blocks[idx], newId);
    if (blocks[idx].name) copy.name = `${blocks[idx].name} copy`;
    else delete copy.name;
    const out = [...blocks.slice(0, idx + 1), copy, ...blocks.slice(idx + 1)];
    return {
      blocks: out.map((b, order) => ({ ...b, order })),
      copyId: copy.id,
    };
  }
  for (let i = 0; i < blocks.length; i++) {
    const kids = blocks[i].children as T[] | undefined;
    if (!kids) continue;
    const res = duplicateInTree(kids, id, newId);
    if (res) {
      const out = [...blocks];
      out[i] = { ...blocks[i], children: res.blocks };
      return { blocks: out, copyId: res.copyId };
    }
  }
  return null;
}

export function collectElementIds(blocks: TreeBlock[]): Set<string> {
  const ids = new Set<string>();
  const walk = (list: TreeBlock[]) => {
    for (const b of list) {
      const el = b.config?.elementId;
      if (typeof el === "string" && el) ids.add(el);
      if (b.children) walk(b.children);
    }
  };
  walk(blocks);
  return ids;
}

/** Page blocks keep text in `config`: merge one language's translation over it. */
export function toPageText<T extends TreeBlock>(
  block: T,
  lang: string,
  defaultLang: string,
): T {
  const tr = block.translations;
  const text = tr?.[lang] ?? tr?.[defaultLang] ?? (tr ? Object.values(tr)[0] : undefined);
  const out: T = { ...block, config: { ...block.config, ...(text ?? {}) } };
  delete out.translations;
  if (block.children) {
    out.children = block.children.map((c) => toPageText(c, lang, defaultLang));
  }
  return out;
}

export function prepareForInsert<T extends TreeBlock>(
  block: T,
  opts: {
    targetMode: BuilderMode;
    lang: string;
    defaultLang: string;
    existing: TreeBlock[];
    newId: NewId;
  },
): T {
  const used = collectElementIds(opts.existing);
  const copy = cloneWithFreshIds(block, opts.newId, (id) => !used.has(id));
  return opts.targetMode === "page"
    ? toPageText(copy, opts.lang, opts.defaultLang)
    : copy;
}

function childAllowed(parent: string, child: string): boolean {
  if (parent === "article-grid" || parent === "article-card")
    return child === "article-card" || child.startsWith("article-");
  if (parent === "product-grid" || parent === "product-card")
    return child === "product-card" || child.startsWith("product-");
  return false;
}

/** Whether a saved pattern can be inserted given the builder's palette rules. */
export function isPatternUsable(
  block: TreeBlock,
  allowedAtTop: (type: string) => boolean,
): boolean {
  if (!allowedAtTop(block.type)) return false;
  const check = (parent: TreeBlock): boolean =>
    (parent.children ?? []).every((c) => {
      const ok =
        parent.type === "container" || parent.type === "slideshow"
          ? allowedAtTop(c.type)
          : childAllowed(parent.type, c.type);
      return ok && check(c);
    });
  return check(block);
}
