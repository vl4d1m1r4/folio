import { useEffect, useState } from "react";
import { Link, useNavigate, useParams } from "react-router-dom";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { adminApi } from "../../api/client";
import type { Language, Staff } from "../../api/types";
import { MediaPickerModal } from "../../components/admin/MediaPickerModal";
import { WarningNotice } from "../../components/admin/shopShared";

const inputCls =
  "border border-(--color-border) rounded px-3 py-2 w-full text-sm bg-(--color-bg) text-(--color-text) focus:outline-none focus:ring-2 focus:ring-(--color-accent)";

export default function StaffEditPage() {
  const { id } = useParams<{ id: string }>();
  const isNew = id === "new";
  const { data: languages } = useQuery({
    queryKey: ["languages"],
    queryFn: adminApi.getLanguages,
  });
  const { data: existing, isLoading } = useQuery({
    queryKey: ["admin", "staff", Number(id)],
    queryFn: () => adminApi.getStaff(Number(id)),
    enabled: !isNew,
    staleTime: 0,
    gcTime: 0,
    refetchOnWindowFocus: false,
  });
  if (!languages || (!isNew && isLoading)) {
    return <div className="p-6 text-(--color-muted)">Loading…</div>;
  }
  return <StaffForm key={existing?.id ?? "new"} languages={languages} existing={existing ?? null} />;
}

function StaffForm({ languages, existing }: { languages: Language[]; existing: Staff | null }) {
  const navigate = useNavigate();
  const qc = useQueryClient();
  const defaultLang = languages.find((l) => l.default)?.code ?? languages[0]?.code ?? "en";
  const { data: calendars = [] } = useQuery({
    queryKey: ["admin", "shop", "calendars"],
    queryFn: adminApi.listCalendars,
  });
  const { data: allStaff = [] } = useQuery({
    queryKey: ["admin", "staff"],
    queryFn: adminApi.listStaff,
  });

  const [activeLang, setActiveLang] = useState(defaultLang);
  const [calendarId, setCalendarId] = useState(existing?.calendar_id ?? 0);
  const [active, setActive] = useState(existing?.active ?? true);
  const [image, setImage] = useState(existing?.image ?? "");
  const [sort, setSort] = useState(existing?.sort ?? 0);
  const [texts, setTexts] = useState<Record<string, { name: string; description: string }>>(() =>
    Object.fromEntries(
      languages.map((l) => {
        const t = existing?.translations.find((x) => x.lang_code === l.code);
        return [l.code, { name: t?.name ?? "", description: t?.description ?? "" }];
      }),
    ),
  );
  const [showPicker, setShowPicker] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [warning, setWarning] = useState<string | null>(null);

  // Calendars that already have a profile (other than this one) are taken.
  const taken = new Set(allStaff.filter((s) => s.id !== existing?.id).map((s) => s.calendar_id));
  useEffect(() => {
    if (!existing && calendarId === 0) {
      const free = calendars.find((c) => !taken.has(c.id));
      if (free) setCalendarId(free.id);
    }
  }, [calendars, allStaff]); // eslint-disable-line react-hooks/exhaustive-deps

  const save = useMutation({
    mutationFn: () => {
      const data = {
        calendar_id: calendarId,
        active,
        image,
        sort,
        translations: languages
          .map((l) => ({ lang_code: l.code, ...texts[l.code] }))
          .filter((t) => t.name.trim() || t.description.trim()),
      };
      return existing ? adminApi.updateStaff(existing.id, data) : adminApi.createStaff(data);
    },
    onMutate: () => {
      setError(null);
      setWarning(null);
    },
    onSuccess: (saved) => {
      qc.invalidateQueries({ queryKey: ["admin", "staff"] });
      if (saved.shop_warning) {
        setWarning(saved.shop_warning);
        if (!existing) navigate(`/admin/staff/${saved.id}`, { replace: true });
        return;
      }
      navigate("/admin/staff");
    },
    onError: (e: Error) => setError(e.message),
  });

  const t = texts[activeLang] ?? { name: "", description: "" };
  const setText = (patch: Partial<typeof t>) =>
    setTexts((prev) => ({ ...prev, [activeLang]: { ...prev[activeLang], ...patch } }));

  return (
    <div className="max-w-2xl space-y-6">
      <div className="flex items-center gap-3">
        <Link to="/admin/staff" className="text-sm text-(--color-muted) hover:underline">← Staff</Link>
        <h1 className="text-2xl font-bold">{existing ? "Edit staff profile" : "New staff profile"}</h1>
      </div>
      {warning && <WarningNotice message={warning} onDismiss={() => setWarning(null)} />}
      <div className="bg-(--color-bg-surface) border border-(--color-border) rounded-lg p-5 space-y-4">
        <div className="flex gap-4">
          {languages.map((l) => (
            <button
              key={l.code}
              type="button"
              onClick={() => setActiveLang(l.code)}
              className={`text-sm pb-0.5 border-b-2 ${
                activeLang === l.code
                  ? "border-(--color-accent) text-accent font-medium"
                  : "border-transparent text-(--color-muted)"
              }`}
            >
              {l.label}
            </button>
          ))}
        </div>
        <div>
          <label className="block text-sm font-medium text-(--color-muted) mb-1">
            Name{activeLang === defaultLang ? " *" : ""}
          </label>
          <input aria-label="Name" value={t.name} onChange={(e) => setText({ name: e.target.value })} className={inputCls} />
        </div>
        <div>
          <label className="block text-sm font-medium text-(--color-muted) mb-1">Description</label>
          <textarea aria-label="Description" rows={3} value={t.description}
            onChange={(e) => setText({ description: e.target.value })} className={inputCls} />
        </div>
      </div>

      <div className="bg-(--color-bg-surface) border border-(--color-border) rounded-lg p-5 space-y-4">
        <div>
          <label className="block text-sm font-medium text-(--color-muted) mb-1" htmlFor="staff-calendar">
            Calendar
          </label>
          <select id="staff-calendar" value={calendarId} onChange={(e) => setCalendarId(Number(e.target.value))}
            className={inputCls}>
            <option value={0} disabled>Choose a calendar…</option>
            {calendars.map((c) => (
              <option key={c.id} value={c.id} disabled={taken.has(c.id)}>
                {c.name}{taken.has(c.id) ? " (already has a profile)" : ""}
              </option>
            ))}
          </select>
        </div>
        <div>
          <p className="text-sm font-medium text-(--color-muted) mb-1">Photo</p>
          <div className="flex items-center gap-3">
            {image && <img src={`/uploads/${image}`} alt="" className="w-16 h-16 rounded-full object-cover" />}
            <button type="button" onClick={() => setShowPicker(true)}
              className="px-3 py-1.5 border border-(--color-border) rounded text-sm">
              {image ? "Change" : "Choose image"}
            </button>
            {image && (
              <button type="button" onClick={() => setImage("")} className="text-sm text-(--color-destructive)">
                Remove
              </button>
            )}
          </div>
        </div>
        <div className="flex items-center gap-6">
          <label className="flex items-center gap-2 text-sm">
            <input type="checkbox" checked={active} onChange={(e) => setActive(e.target.checked)}
              className="h-4 w-4 accent-(--color-accent)" />
            Active (offered to customers)
          </label>
          <label className="flex items-center gap-2 text-sm">
            Sort
            <input type="number" aria-label="Sort" value={sort}
              onChange={(e) => setSort(Math.trunc(Number(e.target.value)) || 0)}
              className={`${inputCls} w-20`} />
          </label>
        </div>
      </div>

      {error && <p role="alert" className="text-sm text-(--color-destructive)">{error}</p>}
      <button type="button" disabled={save.isPending} onClick={() => save.mutate()}
        className="px-4 py-2 rounded text-sm btn-accent disabled:opacity-50">
        {save.isPending ? "Saving…" : "Save"}
      </button>
      {showPicker && (
        <MediaPickerModal
          mode="image"
          onSelect={(file) => {
            setImage(file.filename);
            setShowPicker(false);
          }}
          onClose={() => setShowPicker(false)}
        />
      )}
    </div>
  );
}
