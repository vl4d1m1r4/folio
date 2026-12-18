import { useRef, useState } from "react";
import type { CalendarRule, RuleType } from "../../../api/types";
import {
  RULE_TYPE_LABELS,
  blankRule,
  changeRuleType,
  parsePriority,
  ruleFields,
} from "./ruleFields";

const inputCls =
  "border border-(--color-border) rounded px-2 py-1.5 text-sm bg-(--color-bg) text-(--color-text) focus:outline-none focus:ring-2 focus:ring-(--color-accent)";

const WEEKDAYS = ["Monday", "Tuesday", "Wednesday", "Thursday", "Friday", "Saturday", "Sunday"];
const MONTHS = [
  "January", "February", "March", "April", "May", "June",
  "July", "August", "September", "October", "November", "December",
];

const FIELD_LABELS: Record<string, string> = {
  from_date: "From date",
  to_date: "To date",
  from_datetime: "From",
  to_datetime: "To",
  from_time: "From time",
  to_time: "To time",
  from_month: "From month",
  to_month: "To month",
  from_week: "From week",
  to_week: "To week",
  from_weekday: "From day",
  to_weekday: "To day",
  weekday: "Day",
};

/**
 * Priority as typed: a cleared input saves the default (parsePriority) but
 * stays empty until it loses focus, so the owner can type a new number.
 */
function PriorityInput({ value, onChange }: { value: number; onChange: (v: number) => void }) {
  const [draft, setDraft] = useState<string | null>(null);
  return (
    <input
      type="number"
      aria-label="Priority"
      className={`${inputCls} w-20`}
      value={draft ?? value}
      onChange={(e) => {
        setDraft(e.target.value);
        onChange(parsePriority(e.target.value));
      }}
      onBlur={() => setDraft(null)}
    />
  );
}

export interface RuleError {
  index: number;
  field?: string;
  message: string;
}

function FieldInput({
  name,
  rule,
  onChange,
  invalid,
}: {
  name: keyof CalendarRule;
  rule: CalendarRule;
  onChange: (patch: Partial<CalendarRule>) => void;
  invalid: boolean;
}) {
  const label = FIELD_LABELS[name] ?? name;
  const cls = `${inputCls} ${invalid ? "border-(--color-destructive)" : ""}`;
  const value = rule[name];
  const common = { "aria-label": label, "aria-invalid": invalid || undefined, className: cls };
  let input;
  if (name === "from_date" || name === "to_date") {
    input = (
      <input type="date" {...common} value={(value as string) ?? ""}
        onChange={(e) => onChange({ [name]: e.target.value })} />
    );
  } else if (name === "from_datetime" || name === "to_datetime") {
    input = (
      <input type="datetime-local" {...common} value={(value as string) ?? ""}
        onChange={(e) => onChange({ [name]: e.target.value })} />
    );
  } else if (name === "from_time" || name === "to_time") {
    // Text, not type=time: the end of a range may be 24:00.
    input = (
      <input type="text" inputMode="numeric" placeholder="HH:MM" maxLength={5}
        {...common} className={`${cls} w-24`} value={(value as string) ?? ""}
        onChange={(e) => onChange({ [name]: e.target.value })} />
    );
  } else {
    let options: { v: number; t: string }[];
    if (name === "from_month" || name === "to_month")
      options = MONTHS.map((t, i) => ({ v: i + 1, t }));
    else if (name === "from_week" || name === "to_week")
      options = Array.from({ length: 53 }, (_, i) => ({ v: i + 1, t: `Week ${i + 1}` }));
    else options = WEEKDAYS.map((t, i) => ({ v: i + 1, t }));
    input = (
      <select {...common} value={(value as number | undefined) ?? ""}
        onChange={(e) => onChange({ [name]: e.target.value ? Number(e.target.value) : undefined })}>
        <option value="">Select…</option>
        {options.map((o) => (
          <option key={o.v} value={o.v}>{o.t}</option>
        ))}
      </select>
    );
  }
  return (
    <label className="text-xs text-(--color-muted) flex flex-col gap-1">
      {label}
      {input}
    </label>
  );
}

/** Rows keep a client-side key so drag and reorder do not remount inputs. */
export function RuleEditor({
  rules,
  keys,
  onChange,
  error,
}: {
  rules: CalendarRule[];
  keys: string[];
  onChange: (rules: CalendarRule[], keys: string[]) => void;
  error: RuleError | null;
}) {
  const dragFrom = useRef<number | null>(null);
  const [over, setOver] = useState<number | null>(null);

  const patch = (i: number, p: Partial<CalendarRule>) =>
    onChange(rules.map((r, j) => (j === i ? { ...r, ...p } : r)), keys);
  const move = (from: number, to: number) => {
    if (to < 0 || to >= rules.length || from === to) return;
    const r = [...rules];
    const k = [...keys];
    r.splice(to, 0, ...r.splice(from, 1));
    k.splice(to, 0, ...k.splice(from, 1));
    onChange(r, k);
  };
  const add = () =>
    onChange(
      [...rules, blankRule("weekday_time", rules.length)],
      [...keys, `new-${crypto.randomUUID()}`],
    );

  return (
    <div className="space-y-3">
      {rules.length === 0 && (
        <p className="text-sm text-(--color-muted)">
          No rules yet, so this calendar has no open hours.
        </p>
      )}
      {rules.map((r, i) => {
        const err = error?.index === i ? error : null;
        return (
          <div
            key={keys[i]}
            data-rule-row
            onDragOver={(e) => {
              e.preventDefault();
              setOver(i);
            }}
            onDrop={() => {
              if (dragFrom.current !== null) move(dragFrom.current, i);
              dragFrom.current = null;
              setOver(null);
            }}
            className={`border rounded-lg p-3 bg-(--color-bg-surface) space-y-2 ${
              over === i ? "border-(--color-accent)" : "border-(--color-border)"
            }`}
          >
            <div className="flex flex-wrap gap-3 items-end">
              <span
                draggable
                data-testid="rule-grip"
                onDragStart={(e) => {
                  dragFrom.current = i;
                  const row = e.currentTarget.closest("[data-rule-row]");
                  if (row) e.dataTransfer.setDragImage(row, 0, 0);
                }}
                onDragEnd={() => {
                  dragFrom.current = null;
                  setOver(null);
                }}
                className="cursor-grab text-(--color-muted) select-none pb-2"
                title="Drag to reorder"
                aria-hidden
              >
                ⠿
              </span>
              <label className="text-xs text-(--color-muted) flex flex-col gap-1">
                Type
                <select
                  aria-label="Rule type"
                  className={inputCls}
                  value={r.type}
                  onChange={(e) =>
                    onChange(
                      rules.map((x, j) => (j === i ? changeRuleType(x, e.target.value as RuleType) : x)),
                      keys,
                    )
                  }
                >
                  {(Object.keys(RULE_TYPE_LABELS) as RuleType[]).map((t) => (
                    <option key={t} value={t}>{RULE_TYPE_LABELS[t]}</option>
                  ))}
                </select>
              </label>
              {ruleFields(r.type).map((f) => (
                <FieldInput
                  key={f}
                  name={f}
                  rule={r}
                  onChange={(p) => patch(i, p)}
                  invalid={err?.field === f}
                />
              ))}
            </div>
            <div className="flex flex-wrap gap-3 items-end">
              <label className="text-xs text-(--color-muted) flex flex-col gap-1 grow max-w-xs">
                Private note
                <input
                  type="text"
                  aria-label="Private note"
                  className={inputCls}
                  value={r.title}
                  onChange={(e) => patch(i, { title: e.target.value })}
                  placeholder="Only visible here"
                />
              </label>
              <label className="text-xs text-(--color-muted) flex flex-col gap-1">
                Priority
                <PriorityInput
                  value={r.priority}
                  onChange={(priority) => patch(i, { priority })}
                />
              </label>
              <label className="text-xs text-(--color-muted) flex flex-col gap-1">
                Available
                <select
                  aria-label="Available"
                  className={inputCls}
                  value={r.available ? "yes" : "no"}
                  onChange={(e) => patch(i, { available: e.target.value === "yes" })}
                >
                  <option value="yes">Yes</option>
                  <option value="no">No</option>
                </select>
              </label>
              <div className="flex gap-1 ml-auto">
                <button type="button" aria-label="Move up" disabled={i === 0}
                  onClick={() => move(i, i - 1)}
                  className="px-2 py-1 rounded border border-(--color-border) text-sm disabled:opacity-40">↑</button>
                <button type="button" aria-label="Move down" disabled={i === rules.length - 1}
                  onClick={() => move(i, i + 1)}
                  className="px-2 py-1 rounded border border-(--color-border) text-sm disabled:opacity-40">↓</button>
                <button type="button" aria-label="Delete rule"
                  onClick={() =>
                    onChange(rules.filter((_, j) => j !== i), keys.filter((_, j) => j !== i))
                  }
                  className="px-2 py-1 rounded border border-(--color-border) text-sm text-(--color-destructive)">Delete</button>
              </div>
            </div>
            {err && (
              <p role="alert" className="text-sm text-(--color-destructive)">
                {err.field ? `${FIELD_LABELS[err.field] ?? err.field}: ` : ""}
                {err.message}
              </p>
            )}
          </div>
        );
      })}
      <button type="button" onClick={add}
        className="px-3 py-1.5 rounded text-sm border border-(--color-border) hover:bg-(--color-bg-surface)">
        Add rule
      </button>
    </div>
  );
}
