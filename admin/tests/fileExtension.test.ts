import { test } from "node:test";
import assert from "node:assert/strict";
import { fileExtensionLabel } from "../src/utils/fileExtension.ts";

test("fileExtensionLabel is the upper-case extension", () => {
  assert.equal(fileExtensionLabel("3f2b8c1e.pdf"), "PDF");
  assert.equal(fileExtensionLabel("notes.v2.TXT"), "TXT");
  assert.equal(fileExtensionLabel("font.woff2"), "WOFF2");
});

test("fileExtensionLabel falls back to FILE", () => {
  assert.equal(fileExtensionLabel("README"), "FILE");
  assert.equal(fileExtensionLabel(".hidden"), "FILE");
  assert.equal(fileExtensionLabel("x."), "FILE");
  assert.equal(fileExtensionLabel(""), "FILE");
  assert.equal(fileExtensionLabel("archive.verylongext"), "FILE");
});
