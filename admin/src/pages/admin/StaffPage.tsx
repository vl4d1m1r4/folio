import { useState } from "react";
import { Link } from "react-router-dom";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { adminApi } from "../../api/client";

export default function StaffPage() {
  const qc = useQueryClient();
  const { data: staff, isLoading, error } = useQuery({
    queryKey: ["admin", "staff"],
    queryFn: adminApi.listStaff,
  });
  const { data: languages = [] } = useQuery({
    queryKey: ["languages"],
    queryFn: adminApi.getLanguages,
  });
  const { data: calendars = [] } = useQuery({
    queryKey: ["admin", "shop", "calendars"],
    queryFn: adminApi.listCalendars,
  });
  const [deleteError, setDeleteError] = useState<string | null>(null);
  const defaultLang = languages.find((l) => l.default)?.code ?? languages[0]?.code ?? "en";

  const remove = useMutation({
    mutationFn: (id: number) => adminApi.deleteStaff(id),
    onMutate: () => setDeleteError(null),
    onSuccess: () => qc.invalidateQueries({ queryKey: ["admin", "staff"] }),
    onError: (e: Error) => setDeleteError(e.message),
  });

  return (
    <div className="max-w-3xl space-y-6">
      <div className="flex items-center justify-between">
        <h1 className="text-2xl font-bold">Staff</h1>
        <Link to="/admin/staff/new" className="px-4 py-2 rounded text-sm btn-accent">
          New staff profile
        </Link>
      </div>
      {error && <p className="text-sm text-(--color-destructive)">{error.message}</p>}
      {deleteError && (
        <p role="alert" className="text-sm text-(--color-destructive)">{deleteError}</p>
      )}
      <section className="bg-(--color-bg-surface) border border-(--color-border) rounded-lg divide-y divide-(--color-border)">
        {isLoading && <p className="p-4 text-(--color-muted)">Loading…</p>}
        {staff?.length === 0 && (
          <p className="p-4 text-sm text-(--color-muted)">No staff profiles yet.</p>
        )}
        {staff?.map((s) => {
          const name =
            s.translations.find((t) => t.lang_code === defaultLang)?.name ||
            s.translations.find((t) => t.name)?.name ||
            "Unnamed";
          return (
            <div key={s.id} className="p-4 flex flex-wrap items-center gap-3">
              {s.image ? (
                <img src={`/uploads/${s.image}`} alt="" className="w-10 h-10 rounded-full object-cover" />
              ) : (
                <span className="w-10 h-10 rounded-full bg-(--color-bg) border border-(--color-border)" />
              )}
              <Link to={`/admin/staff/${s.id}`} className="font-medium text-(--color-accent) hover:underline">
                {name}
              </Link>
              <span className="text-sm text-(--color-muted)">
                {calendars.find((c) => c.id === s.calendar_id)?.name ?? `Calendar ${s.calendar_id}`}
              </span>
              <span className="text-sm text-(--color-muted)">{s.active ? "Active" : "Inactive"}</span>
              <button
                type="button"
                className="ml-auto text-sm text-(--color-destructive) hover:underline"
                onClick={() => {
                  if (confirm(`Delete staff profile "${name}"?`)) remove.mutate(s.id);
                }}
              >
                Delete
              </button>
            </div>
          );
        })}
      </section>
    </div>
  );
}
