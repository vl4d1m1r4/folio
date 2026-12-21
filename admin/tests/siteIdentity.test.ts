import { test } from "node:test";
import assert from "node:assert/strict";
import { adminBrand, adminFavicon, adminTitle } from "../src/utils/siteIdentity.ts";

test("adminBrand uses the site name, else Folio Admin", () => {
  assert.equal(adminBrand("Radost"), "Radost");
  assert.equal(adminBrand("  DMA  "), "DMA");
  assert.equal(adminBrand(""), "Folio Admin");
  assert.equal(adminBrand(undefined), "Folio Admin");
  assert.equal(adminBrand(42), "Folio Admin");
});

test("adminTitle is '<name> · Admin', else Folio Admin", () => {
  assert.equal(adminTitle("Radost"), "Radost · Admin");
  assert.equal(adminTitle(" "), "Folio Admin");
  assert.equal(adminTitle(null), "Folio Admin");
});

test("adminFavicon keeps site paths and http(s) URLs only", () => {
  assert.equal(adminFavicon("/uploads/a.png"), "/uploads/a.png");
  assert.equal(adminFavicon("https://cdn.example/i.ico"), "https://cdn.example/i.ico");
  assert.equal(adminFavicon(""), null);
  assert.equal(adminFavicon(undefined), null);
  assert.equal(adminFavicon("//evil.example/x.png"), null);
  assert.equal(adminFavicon("javascript:alert(1)"), null);
  assert.equal(adminFavicon("data:image/svg+xml,<svg/>"), null);
});
