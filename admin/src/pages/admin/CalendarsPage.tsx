import { useState } from "react";
import { Link } from "react-router-dom";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { adminApi } from "../../api/client";
import { timeZones } from "../../components/admin/booking/timeZones";

const inputCls =
  "border border-(--color-border) rounded px-3 py-2 text-sm bg-(--color-bg) text-(--color-text) focus:outline-none focus:ring-2 focus:ring-(--color-accent)";

export default function CalendarsPage() {
  const qc = useQueryClient();
  const { data: calendars, isLoading, error } = useQuery({
    queryKey: ["admin", "shop", "calendars"],
    queryFn: adminApi.listCalendars,
  });
  const [name, setName] = useState("");
  const [zone, setZone] = useState("Europe/Skopje");
  const [deleteError, setDeleteError] = useState<string | null>(null);

  const create = useMutation({
    mutationFn: () => adminApi.createCalendar({ name: name.trim(), time_zone: zone }),
    onSuccess: () => {
      setName("");
      qc.invalidateQueries({ queryKey: ["admin", "shop", "calendars"] });
    },
  });
  const remove = useMutation({
    mutationFn: (id: number) => adminApi.deleteCalendar(id),
    onMutate: () => setDeleteError(null),
    onSuccess: () => qc.invalidateQueries({ queryKey: ["admin", "shop", "calendars"] }),
    onError: (e: Error) => setDeleteError(e.message),
  });

  return (
    <div className="max-w-3xl space-y-6">
      <h1 className="text-2xl font-bold">Calendars</h1>
      {error && <p className="text-sm text-(--color-destructive)">{error.message}</p>}
      {deleteError && (
        <p role="alert" className="text-sm text-(--color-destructive)">{deleteError}</p>
      )}
      <section className="bg-(--color-bg-surface) border border-(--color-border) rounded-lg divide-y divide-(--color-border)">
        {isLoading && <p className="p-4 text-(--color-muted)">Loading…</p>}
        {calendars?.length === 0 && (
          <p className="p-4 text-sm text-(--color-muted)">No calendars yet.</p>
        )}
        {calendars?.map((c) => (
          <div key={c.id} className="p-4 flex flex-wrap items-center gap-3">
            <Link to={`/admin/calendars/${c.id}`} className="font-medium text-(--color-accent) hover:underline">
              {c.name}
            </Link>
            <span className="text-sm text-(--color-muted)">{c.time_zone}</span>
            <span className="text-sm text-(--color-muted)">
              {c.live_appointments} live appointment{c.live_appointments === 1 ? "" : "s"}
            </span>
            <button
              type="button"
              className="ml-auto text-sm text-(--color-destructive) hover:underline"
              onClick={() => {
                if (confirm(`Delete calendar "${c.name}"?`)) remove.mutate(c.id);
              }}
            >
              Delete
            </button>
          </div>
        ))}
      </section>
      <form
        className="bg-(--color-bg-surface) border border-(--color-border) rounded-lg p-5 space-y-3"
        onSubmit={(e) => {
          e.preventDefault();
          if (name.trim()) create.mutate();
        }}
      >
        <h2 className="font-semibold">New calendar</h2>
        <div className="flex flex-wrap gap-2">
          <input aria-label="Calendar name" placeholder="Name" value={name}
            onChange={(e) => setName(e.target.value)} className={`${inputCls} w-60`} />
          <select aria-label="Time zone" value={zone} onChange={(e) => setZone(e.target.value)}
            className={inputCls}>
            {timeZones().map((z) => (
              <option key={z} value={z}>{z}</option>
            ))}
          </select>
          <button type="submit" disabled={create.isPending || !name.trim()}
            className="px-4 py-2 rounded text-sm btn-accent disabled:opacity-50">
            {create.isPending ? "Creating…" : "Create"}
          </button>
        </div>
        {create.error && (
          <p role="alert" className="text-sm text-(--color-destructive)">{create.error.message}</p>
        )}
      </form>
    </div>
  );
}
