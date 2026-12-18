import test from "node:test";
import assert from "node:assert/strict";
import { subnavTextStyle, subnavGap } from "./subnavStyle.js";

test("unset settings give no style", () => {
  assert.equal(subnavTextStyle({}), "");
  assert.equal(subnavTextStyle({ font_size: null, text_transform: "none", letter_spacing: null, font_weight: null }), "");
  assert.equal(subnavTextStyle(undefined), "");
});

test("valid settings", () => {
  assert.equal(
    subnavTextStyle({ font_size: 15, text_transform: "uppercase", letter_spacing: 0.02, font_weight: "600" }),
    "font-size:15px;text-transform:uppercase;letter-spacing:0.02em;font-weight:600;",
  );
  assert.equal(subnavTextStyle({ letter_spacing: 0 }), "letter-spacing:0em;");
});

test("injection attempts are dropped", () => {
  assert.equal(subnavTextStyle({ font_size: "15px;background:red", text_transform: "uppercase;color:red", letter_spacing: "1em;x:y", font_weight: "bold;x:y" }), "");
});

test("gap is a non-negative integer or null", () => {
  assert.equal(subnavGap({}), null);
  assert.equal(subnavGap({ gap: null }), null);
  assert.equal(subnavGap({ gap: 0 }), 0);
  assert.equal(subnavGap({ gap: "6" }), 6);
  assert.equal(subnavGap({ gap: "6 x-evil" }), 0);
  assert.equal(subnavGap({ gap: -3 }), 0);
});
