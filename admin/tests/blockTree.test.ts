import { test } from "node:test";
import assert from "node:assert/strict";
import {
  cloneWithFreshIds,
  duplicateInTree,
  toPageText,
  prepareForInsert,
  isPatternUsable,
  type TreeBlock,
} from "../src/components/admin/wysiwyg/blockTree.ts";

function counter() {
  let i = 0;
  return (t: string) => `${t}-n${++i}`;
}

const b = (
  id: string,
  type: string,
  extra: Partial<TreeBlock> = {},
): TreeBlock => ({ id, type, visible: true, order: 0, config: {}, ...extra });

function allIds(blocks: TreeBlock[]): string[] {
  return blocks.flatMap((x) => [x.id, ...allIds(x.children ?? [])]);
}
function anyElementId(blocks: TreeBlock[]): boolean {
  return blocks.some(
    (x) => "elementId" in x.config || anyElementId(x.children ?? []),
  );
}

test("cloneWithFreshIds gives every block a new id and drops elementId", () => {
  const src = b("c", "container", {
    config: { elementId: "arhitektura" },
    children: [
      b("t1", "text", { config: { content: "one" } }),
      b("t2", "text", { config: { content: "two" } }),
    ],
  });
  const copy = cloneWithFreshIds(src, counter());
  const ids = allIds([copy]);
  const orig = new Set(["c", "t1", "t2"]);
  assert.ok(ids.every((i) => !orig.has(i)));
  assert.equal(new Set(ids).size, 3);
  assert.ok(!anyElementId([copy]));
  assert.equal(copy.children?.length, 2);
  assert.equal(copy.children?.[0].config.content, "one");
  assert.equal(copy.children?.[1].config.content, "two");
  assert.equal(src.config.elementId, "arhitektura");
});

test("duplicateInTree inserts the copy after the original among its siblings", () => {
  const slides = ["a", "b", "c"].map((id, order) => b(id, "slide", { order }));
  const root = [b("s", "slideshow", { children: slides })];
  const res = duplicateInTree(root, "b", counter());
  assert.ok(res);
  assert.equal(res.blocks.length, 1);
  const kids = res.blocks[0].children!;
  assert.equal(kids.length, 4);
  assert.equal(kids[0].id, "a");
  assert.equal(kids[1].id, "b");
  assert.equal(kids[2].id, res.copyId);
  assert.equal(kids[3].id, "c");
  assert.deepEqual(kids.map((k) => k.order), [0, 1, 2, 3]);
  assert.equal(root[0].children!.length, 3);
});

test("duplicateInTree names copies", () => {
  const root = [
    b("x", "text", { name: "Slide Куќа R13" }),
    b("y", "text"),
  ];
  const r1 = duplicateInTree(root, "x", counter())!;
  assert.equal(r1.blocks[1].name, "Slide Куќа R13 copy");
  const r2 = duplicateInTree(root, "y", counter())!;
  assert.equal(r2.blocks[2].name, undefined);
  assert.ok(!("name" in r2.blocks[2]));
});

test("duplicateInTree returns null for an unknown id", () => {
  assert.equal(duplicateInTree([b("x", "text")], "nope", counter()), null);
});

test("toPageText moves the active language's text into config", () => {
  const blk = b("h", "heading", {
    config: { tag: "h2" },
    translations: { mk: { content: "Куќа R13" }, en: { content: "House" } },
  });
  const mk = toPageText(blk, "mk", "en");
  assert.deepEqual(mk.config, { tag: "h2", content: "Куќа R13" });
  assert.ok(!("translations" in mk));
  const de = toPageText(blk, "de", "en");
  assert.equal(de.config.content, "House");
});

test("prepareForInsert keeps an elementId only if it is unused", () => {
  const pattern = b("p", "container", { config: { elementId: "konkursi" } });
  const base = {
    targetMode: "page" as const,
    lang: "mk",
    defaultLang: "mk",
    newId: counter(),
  };
  const clash = prepareForInsert(pattern, {
    ...base,
    existing: [b("e", "text", { config: { elementId: "konkursi" } })],
  });
  assert.ok(!("elementId" in clash.config));
  const free = prepareForInsert(pattern, { ...base, existing: [] });
  assert.equal(free.config.elementId, "konkursi");
});

test("isPatternUsable follows the palette rules at the top and nesting inside grids", () => {
  const allowed = (t: string) =>
    !t.startsWith("product-") && !t.startsWith("article-");
  const allowAll = () => true;
  const grid = b("g", "product-grid", {
    children: [
      b("c", "product-card", { children: [b("t", "product-title")] }),
    ],
  });
  assert.equal(isPatternUsable(grid, allowAll), true);
  assert.equal(isPatternUsable(grid, allowed), false);
  const cont = b("k", "container", { children: [b("t", "product-title")] });
  assert.equal(isPatternUsable(cont, allowed), false);
  const okCont = b("k", "container", { children: [b("t", "text")] });
  assert.equal(isPatternUsable(okCont, allowed), true);
  const allowGrid = (t: string) => t === "product-grid" || allowed(t);
  assert.equal(isPatternUsable(grid, allowGrid), true);
});

test("isPatternUsable allows card containers inside a family and rejects nested grids", () => {
  const allowed = (t: string) =>
    !t.startsWith("product-") && !t.startsWith("article-");
  const allowGrids = (t: string) =>
    t === "product-grid" || t === "article-grid" || allowed(t);
  for (const f of ["product", "article"]) {
    const grid = b("g", `${f}-grid`, {
      children: [
        b("c", `${f}-card`, {
          children: [
            b("i", `${f}-image`),
            b("k", "container", { children: [b("t", `${f}-title`)] }),
          ],
        }),
      ],
    });
    assert.equal(isPatternUsable(grid, allowGrids), true);
  }
  const bad = b("c", "article-card", { children: [b("g", "article-grid")] });
  assert.equal(isPatternUsable(bad, (t) => t !== "x"), false);
});

test("isPatternUsable allows plain blocks inside cards and card containers", () => {
  const allowed = (t: string) =>
    !t.startsWith("product-") && !t.startsWith("article-");
  const card = b("c", "product-card", {
    children: [
      b("t", "text"),
      b("k", "container", { children: [b("x", "button")] }),
    ],
  });
  assert.equal(isPatternUsable(card, (t) => t === "product-card" || allowed(t)), true);
  // A type the palette hides at the top is still refused.
  assert.equal(
    isPatternUsable(card, (t) => t === "product-card" || (allowed(t) && t !== "button")),
    false,
  );
  const grid = b("g", "product-grid", { children: [card] });
  assert.equal(isPatternUsable(grid, () => true), true);
});

test("isPatternUsable keeps plain blocks out of a grid's direct children", () => {
  const grid = b("g", "product-grid", { children: [b("t", "text")] });
  assert.equal(isPatternUsable(grid, () => true), false);
});
