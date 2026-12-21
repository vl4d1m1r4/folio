import { test } from "node:test";
import assert from "node:assert/strict";
import { localPath, readConfigScript } from "../src/site-assets/page-config.js";

test("localPath keeps paths on this site", () => {
  assert.equal(localPath("/en/cart.html"), "/en/cart.html");
  assert.equal(localPath("/en/search/?q=a"), "/en/search/?q=a");
  assert.equal(localPath("/"), "/");
});

test("localPath refuses other schemes, origins and tricks", () => {
  for (const u of [
    "javascript:alert(1)",
    " /en/",
    "//evil.example/x",
    "/\\evil.example",
    "/\t/evil.example",
    "/\n/evil.example",
    "https://evil.example/",
    "en/cart.html",
    "",
    null,
    undefined,
    42,
    { toString: () => "/x" },
  ]) {
    assert.equal(localPath(u), null, String(u));
  }
});

/** A minimal document whose querySelector understands the one selector shape used. */
function fakeDoc(elements) {
  return {
    querySelector(sel) {
      const m = /^script\[type="application\/json"\]#(.+)$/.exec(sel);
      assert.ok(m, sel);
      return elements.find((e) => e.tag === "script" && e.type === "application/json" && e.id === m[1]) ?? null;
    },
  };
}

test("readConfigScript ignores a non-script element with the same id", () => {
  const doc = fakeDoc([
    { tag: "div", id: "folio-shop", textContent: '{"urls":{"checkout":"javascript:x"}}' },
    { tag: "script", type: "application/json", id: "folio-shop", textContent: '{"lang":"en"}' },
  ]);
  assert.deepEqual(readConfigScript(doc, "folio-shop"), { lang: "en" });
});

test("readConfigScript returns null when missing or invalid", () => {
  assert.equal(readConfigScript(fakeDoc([]), "folio-shop"), null);
  const bad = fakeDoc([{ tag: "script", type: "application/json", id: "folio-shop", textContent: "{" }]);
  assert.equal(readConfigScript(bad, "folio-shop"), null);
});
