import { test } from "node:test";
import assert from "node:assert/strict";
import {
  intrinsicSizeAttrs,
  parseIntrinsicSize,
} from "../src/components/admin/wysiwyg/imageSize.ts";

test("intrinsicSizeAttrs: as image.njk, both positive integers or nothing", () => {
  assert.equal(intrinsicSizeAttrs({ imgWidth: 1200, imgHeight: 800 }), ' width="1200" height="800"');
  assert.equal(intrinsicSizeAttrs({ imgWidth: "924", imgHeight: 224 }), ' width="924" height="224"');
  assert.equal(intrinsicSizeAttrs({ imgWidth: 12.7, imgHeight: 8 }), ' width="12" height="8"');
  assert.equal(intrinsicSizeAttrs({ imgWidth: 1200 }), "");
  assert.equal(intrinsicSizeAttrs({ imgWidth: 0, imgHeight: 800 }), "");
  assert.equal(intrinsicSizeAttrs({ imgWidth: -5, imgHeight: 800 }), "");
  assert.equal(intrinsicSizeAttrs({ imgWidth: '1" onerror="x', imgHeight: 2 }), ' width="1" height="2"');
  assert.equal(intrinsicSizeAttrs({ imgWidth: "abc", imgHeight: 2 }), "");
  assert.equal(intrinsicSizeAttrs({}), "");
});

test("parseIntrinsicSize: a positive integer, or undefined to clear the field", () => {
  assert.equal(parseIntrinsicSize("1200"), 1200);
  assert.equal(parseIntrinsicSize(" 64 "), 64);
  assert.equal(parseIntrinsicSize(""), undefined);
  assert.equal(parseIntrinsicSize("0"), undefined);
  assert.equal(parseIntrinsicSize("-3"), undefined);
  assert.equal(parseIntrinsicSize("12.5"), undefined);
  assert.equal(parseIntrinsicSize("abc"), undefined);
});
