import { test } from "node:test";
import assert from "node:assert/strict";
import { submitGuard } from "../src/utils/submitGuard.ts";

test("claims once until released", () => {
  const g = submitGuard();
  assert.equal(g.claim(), true);
  assert.equal(g.claim(), false, "a second click in flight is ignored");
  g.release();
  assert.equal(g.claim(), true, "after an error the user can try again");
});
