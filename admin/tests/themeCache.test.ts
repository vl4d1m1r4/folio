import { test } from "node:test";
import assert from "node:assert/strict";
import { isUsableTheme, parseCachedTheme } from "../src/utils/themeCache.ts";

test("isUsableTheme needs a colors object", () => {
  assert.equal(isUsableTheme({ colors: { accent: "#123" } }), true);
  assert.equal(isUsableTheme({ colors: [] }), false);
  assert.equal(isUsableTheme({ preset: "dark" }), false);
  assert.equal(isUsableTheme(null), false);
  assert.equal(isUsableTheme("x"), false);
});

test("parseCachedTheme ignores missing, broken or unusable values", () => {
  assert.deepEqual(parseCachedTheme('{"colors":{"accent":"#123"}}'), { colors: { accent: "#123" } });
  assert.equal(parseCachedTheme(null), null);
  assert.equal(parseCachedTheme("{oops"), null);
  assert.equal(parseCachedTheme("null"), null);
  assert.equal(parseCachedTheme('{"colors":"red"}'), null);
});
