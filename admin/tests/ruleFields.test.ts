import { test } from "node:test";
import assert from "node:assert/strict";
import {
  ruleFields,
  blankRule,
  RULE_TYPE_LABELS,
  parsePriority,
} from "../src/components/admin/booking/ruleFields.ts";

test("ruleFields lists the inputs of each type", () => {
  assert.deepEqual(ruleFields("weekday_time"), ["weekday", "from_time", "to_time"]);
  assert.deepEqual(ruleFields("date_range"), ["from_date", "to_date"]);
  assert.deepEqual(ruleFields("datetime_range"), ["from_datetime", "to_datetime"]);
  assert.deepEqual(ruleFields("time_date_range"), ["from_date", "to_date", "from_time", "to_time"]);
  assert.deepEqual(ruleFields("months"), ["from_month", "to_month"]);
  assert.deepEqual(ruleFields("weeks"), ["from_week", "to_week"]);
  assert.deepEqual(ruleFields("weekdays"), ["from_weekday", "to_weekday"]);
  assert.deepEqual(ruleFields("time_all_week"), ["from_time", "to_time"]);
});

test("blankRule", () => {
  const r = blankRule("months", 3);
  assert.equal(r.priority, 10);
  assert.equal(r.available, true);
  assert.equal(r.position, 3);
  assert.equal(r.type, "months");
  assert.equal(r.title, "");
});

test("labels cover every type", () => {
  assert.equal(RULE_TYPE_LABELS.weekdays, "Range of days");
  assert.equal(Object.keys(RULE_TYPE_LABELS).length, 8);
});

test("parsePriority: blank or invalid is the default 10", () => {
  assert.equal(parsePriority(""), 10);
  assert.equal(parsePriority("   "), 10);
  assert.equal(parsePriority("abc"), 10);
  assert.equal(parsePriority("0"), 0);
  assert.equal(parsePriority("3"), 3);
  assert.equal(parsePriority("-2"), -2);
});
