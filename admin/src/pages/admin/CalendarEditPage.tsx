import { useEffect, useState } from "react";
import { Link, useParams } from "react-router-dom";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { adminApi, ApiError } from "../../api/client";
import type { CalendarRule } from "../../api/types";
import { RuleEditor, type RuleError } from "../../components/admin/booking/RuleEditor";
import { timeZones } from "../../components/admin/booking/timeZones";

const inputCls =
  "border border-(--color-border) rounded px-3 py-2 text-sm bg-(--color-bg) text-(--color-text) focus:outline-none focus:ring-2 focus:ring-(--color-accent)";
const sectionCls =
  "bg-(--color-bg-surface) border border-(--color-border) rounded-lg p-5 space-y-4";

export default function CalendarEditPage() {
  const id = Number(useParams().id);
  const qc = useQueryClient();
  const { data: calendars } = useQuery({
    queryKey: ["admin", "shop", "calendars"],
    queryFn: adminApi.listCalendars,
  });
  const calendar = calendars?.find((c) => c.id === id);
  const { data: saved, isLoading } = useQuery({
    queryKey: ["admin", "shop", "calendars", id, "rules"],
    queryFn: () => adminApi.getCalendarRules(id),
  });

  const [name, setName] = useState("");
  const [zone, setZone] = useState("Europe/Skopje");
  useEffect(() => {
    if (calendar) {
      setName(calendar.name);
      setZone(calendar.time_zone);
    }
  }, [calendar?.name, calendar?.time_zone]); // eslint-disable-line react-hooks/exhaustive-deps

  const [rules, setRules] = useState<CalendarRule[]>([]);
  const [keys, setKeys] = useState<string[]>([]);
  useEffect(() => {
    if (saved) {
      setRules(saved);
      setKeys(saved.map((r, i) => `r${r.id ?? `i${i}`}`));
    }
  }, [saved]);

  const [ruleError, setRuleError] = useState<RuleError | null>(null);
  const [flagged, setFlagged] = useState<number[] | null>(null);
  const [ok, setOk] = useState(false);

  const save = useMutation({
    mutationFn: async () => {
      const cal = await adminApi.updateCalendar(id, { name: name.trim(), time_zone: zone });
      const res = await adminApi.putCalendarRules(
        id,
        rules.map((r, i) => ({ ...r, position: i, priority: r.priority ?? 10 })),
      );
      const zoneFlagged = (cal as unknown as { flagged?: number[] }).flagged ?? [];
      return { rules: res.rules, flagged: Array.from(new Set([...zoneFlagged, ...res.flagged])) };
    },
    onMutate: () => {
      setRuleError(null);
      setFlagged(null);
      setOk(false);
    },
    onSuccess: (res) => {
      setFlagged(res.flagged);
      setOk(true);
      setRules(res.rules);
      setKeys(res.rules.map((r, i) => `r${r.id ?? `i${i}`}`));
      qc.invalidateQueries({ queryKey: ["admin", "shop", "calendars"] });
      qc.setQueryData(["admin", "shop", "calendars", id, "rules"], res.rules);
    },
    onError: (e: Error) => {
      if (e instanceof ApiError) {
        const b = e.body as { code?: string; index?: number; field?: string };
        if (b.code === "invalid_rule" && typeof b.index === "number") {
          setRuleError({ index: b.index, field: b.field, message: e.message });
        }
      }
    },
  });

  if (isLoading || !calendars)
    return <div className="p-6 text-(--color-muted)">Loading…</div>;
  if (!calendar) return <div className="p-6">Calendar not found.</div>;

  const generalError = save.error && !ruleError ? save.error.message : null;

  return (
    <div className="max-w-4xl space-y-6">
      <div>
        <Link to="/admin/calendars" className="text-sm text-(--color-accent) hover:underline">
          ← Calendars
        </Link>
        <h1 className="text-2xl font-bold mt-1">{calendar.name}</h1>
      </div>
      <section className={sectionCls}>
        <div className="flex flex-wrap gap-3">
          <label className="text-xs text-(--color-muted) flex flex-col gap-1">
            Name
            <input value={name} onChange={(e) => setName(e.target.value)} className={`${inputCls} w-60`} />
          </label>
          <label className="text-xs text-(--color-muted) flex flex-col gap-1">
            Time zone
            <select value={zone} onChange={(e) => setZone(e.target.value)} className={inputCls}>
              {(timeZones().includes(zone) ? timeZones() : [zone, ...timeZones()]).map((z) => (
                <option key={z} value={z}>{z}</option>
              ))}
            </select>
          </label>
        </div>
      </section>
      <section className={sectionCls}>
        <div>
          <h2 className="font-semibold">Availability rules</h2>
          <p className="text-xs text-(--color-muted) mt-1">
            A time is open when the highest-priority matching rule is available. For equal
            priority, the rule nearer the top wins.
          </p>
        </div>
        <RuleEditor
          rules={rules}
          keys={keys}
          error={ruleError}
          onChange={(r, k) => {
            setRules(r);
            setKeys(k);
            setOk(false);
          }}
        />
      </section>
      {flagged && flagged.length > 0 && (
        <div role="alert" className="p-3 rounded border border-(--color-border) bg-(--color-bg-surface) text-sm">
          {flagged.length} existing appointment{flagged.length === 1 ? " is" : "s are"} now
          outside open hours and {flagged.length === 1 ? "is" : "are"} flagged for review.
        </div>
      )}
      {generalError && (
        <p role="alert" className="text-sm text-(--color-destructive)">{generalError}</p>
      )}
      <div className="flex items-center gap-3">
        <button type="button" onClick={() => save.mutate()}
          disabled={save.isPending || !name.trim()}
          className="px-4 py-2 rounded text-sm btn-accent disabled:opacity-50">
          {save.isPending ? "Saving…" : "Save"}
        </button>
        {ok && <span className="text-sm text-(--color-muted)">Saved.</span>}
      </div>
    </div>
  );
}
