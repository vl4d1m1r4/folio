import { test } from "node:test";
import assert from "node:assert/strict";
import { adminRedirectTarget } from "../src/utils/adminRedirect.ts";

test("keeps admin paths with their query and hash", () => {
  const consent =
    "/admin/oauth/authorize?response_type=code&client_id=fc_x&redirect_uri=https%3A%2F%2Fclaude.ai%2Fcb&state=a%2Bb&scope=content%20design";
  assert.equal(adminRedirectTarget(consent), consent);
  assert.equal(adminRedirectTarget("/admin"), "/admin");
  assert.equal(adminRedirectTarget("/admin/articles/3"), "/admin/articles/3");
  assert.equal(adminRedirectTarget("/admin?x=1"), "/admin?x=1");
  assert.equal(adminRedirectTarget("/admin#top"), "/admin#top");
});

test("falls back to /admin for anything else", () => {
  for (const bad of [
    null,
    "",
    "https://evil.example/admin",
    "//evil.example/admin",
    "/\\evil.example",
    "/admin\\..\\evil",
    "/adminevil",
    "/admin.evil.example",
    "admin/articles",
    "/site/page",
    "javascript:alert(1)",
    " /admin",
    "/admin/\nfoo",
  ]) {
    assert.equal(adminRedirectTarget(bad), "/admin", String(bad));
  }
});
