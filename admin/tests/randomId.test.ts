import { test } from "node:test";
import assert from "node:assert/strict";
import { randomId } from "../src/utils/randomId.ts";

test("randomId has the requested length and is hex", () => {
  for (const n of [1, 7, 8, 12, 36]) {
    const id = randomId(n);
    assert.equal(id.length, n);
    assert.match(id, /^[0-9a-f]+$/);
  }
});

test("randomId does not repeat", () => {
  const seen = new Set(Array.from({ length: 500 }, () => randomId(12)));
  assert.equal(seen.size, 500);
});
