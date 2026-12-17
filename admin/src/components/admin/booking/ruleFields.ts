import type { CalendarRule, RuleType } from "../../../api/types";

export const RULE_TYPE_LABELS: Record<RuleType, string> = {
  date_range: "Date range",
  datetime_range: "Date range with time",
  months: "Range of months",
  weeks: "Range of weeks",
  weekdays: "Range of days",
  time_all_week: "Recurring time, all week",
  time_date_range: "Recurring time, date range",
  weekday_time: "Individual weekday",
};

const FIELDS: Record<RuleType, (keyof CalendarRule)[]> = {
  date_range: ["from_date", "to_date"],
  datetime_range: ["from_datetime", "to_datetime"],
  months: ["from_month", "to_month"],
  weeks: ["from_week", "to_week"],
  weekdays: ["from_weekday", "to_weekday"],
  time_all_week: ["from_time", "to_time"],
  time_date_range: ["from_date", "to_date", "from_time", "to_time"],
  weekday_time: ["weekday", "from_time", "to_time"],
};

/** The inputs a rule of this type uses. */
export function ruleFields(type: RuleType): (keyof CalendarRule)[] {
  return [...FIELDS[type]];
}

export const DEFAULT_PRIORITY = 10;

/** The priority typed into the input; blank or not a number is the default. */
export function parsePriority(raw: string): number {
  const n = Number(raw);
  return raw.trim() === "" || !Number.isFinite(n) ? DEFAULT_PRIORITY : Math.trunc(n);
}

export function blankRule(type: RuleType, position: number): CalendarRule {
  return { position, type, title: "", priority: DEFAULT_PRIORITY, available: true };
}

const ALL_FIELDS = Array.from(new Set(Object.values(FIELDS).flat()));

/** Switches a rule's type, dropping the values the new type does not use. */
export function changeRuleType(r: CalendarRule, type: RuleType): CalendarRule {
  const next: CalendarRule = { ...r, type };
  for (const f of ALL_FIELDS) {
    if (!FIELDS[type].includes(f)) delete next[f];
  }
  return next;
}
