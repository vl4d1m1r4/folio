import { test } from "node:test";
import assert from "node:assert/strict";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import { assetUrl } from "./assetUrl.js";

function tmpDir() {
  return fs.mkdtempSync(path.join(os.tmpdir(), "folio-asset-"));
}

test("assetUrl appends a content hash", () => {
  const dir = tmpDir();
  fs.writeFileSync(path.join(dir, "a.css"), "body{}");
  const url = assetUrl("/site-assets/a.css", dir);
  assert.match(url, /^\/site-assets\/a\.css\?v=[0-9a-f]{10}$/);
});

test("assetUrl changes only when the content changes", () => {
  const dir = tmpDir();
  const file = path.join(dir, "a.js");
  fs.writeFileSync(file, "one");
  const first = assetUrl("/site-assets/a.js", dir);
  assert.equal(assetUrl("/site-assets/a.js", dir), first);
  fs.writeFileSync(file, "two");
  assert.notEqual(assetUrl("/site-assets/a.js", dir), first);
});

test("assetUrl leaves a missing file's URL unchanged", () => {
  assert.equal(assetUrl("/site-assets/missing.js", tmpDir()), "/site-assets/missing.js");
});
