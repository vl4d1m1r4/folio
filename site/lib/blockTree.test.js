import { test } from "node:test";
import assert from "node:assert/strict";
import { hasBlockType } from "./blockTree.js";

test("hasBlockType finds visible blocks at any depth", () => {
  const tree = [
    { type: "container", children: [{ type: "text" }, { type: "container", children: [{ type: "booking" }] }] },
  ];
  assert.equal(hasBlockType(tree, "booking"), true);
  assert.equal(hasBlockType(tree, "product-buy"), false);
  assert.equal(hasBlockType([{ type: "booking", visible: false }], "booking"), false);
  assert.equal(
    hasBlockType([{ type: "container", visible: false, children: [{ type: "booking" }] }], "booking"),
    false,
  );
  assert.equal(hasBlockType(null, "booking"), false);
  assert.equal(hasBlockType([], "booking"), false);
});
