import { test } from "node:test";
import assert from "node:assert/strict";
import { showUpdatedDate } from "./articleDates.js";

test("showUpdatedDate is false without an updated date", () => {
  assert.equal(showUpdatedDate("2019-03-14T09:30:00Z", null), false);
  assert.equal(showUpdatedDate("2019-03-14T09:30:00Z", undefined), false);
});

test("showUpdatedDate is false on the publish day", () => {
  assert.equal(
    showUpdatedDate("2019-03-14T09:30:00Z", "2019-03-14T18:00:00Z"),
    false,
  );
});

test("showUpdatedDate is true on a later day", () => {
  assert.equal(
    showUpdatedDate("2019-03-14T09:30:00Z", "2019-03-15T00:10:00Z"),
    true,
  );
});

test("showUpdatedDate is false for an unpublished article", () => {
  assert.equal(showUpdatedDate(null, "2019-03-15T00:10:00Z"), false);
});
