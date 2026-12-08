import { test } from "node:test";
import assert from "node:assert/strict";
import { mediaImage } from "./mediaImage.js";

test("mediaImage matches coverImage output for a cover with variants", () => {
  assert.deepEqual(
    mediaImage({ src: "a.webp", thumb: "a-t.webp", og: "a-og.jpg", width: 1600, height: 900 }),
    {
      src: "/uploads/a.webp",
      width: 1600,
      height: 900,
      thumb: "/uploads/a-t.webp",
      thumbWidth: 600,
      thumbHeight: 338,
      srcset: "/uploads/a-t.webp 600w, /uploads/a.webp 1600w",
      og: "/uploads/a-og.jpg",
    },
  );
});
test("mediaImage without variants falls back to main", () => {
  assert.deepEqual(mediaImage({ src: "a.png" }), {
    src: "/uploads/a.png", width: 0, height: 0, thumb: "/uploads/a.png",
    thumbWidth: 0, thumbHeight: 0, srcset: "", og: "",
  });
});
test("mediaImage returns null for empty src", () => {
  assert.equal(mediaImage({ src: "" }), null);
  assert.equal(mediaImage(null), null);
});
