import { useEffect, useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { adminApi } from "../../api/client";
import {
  cardFormPayload,
  notReadyText,
  statusQueryWarning,
  type CardForm,
  type CardMode,
} from "../../api/payments";

const inputCls =
  "border border-(--color-border) rounded px-3 py-2 text-sm bg-(--color-bg) text-(--color-text) focus:outline-none focus:ring-2 focus:ring-(--color-accent)";
const KEY = ["admin", "shop", "payments"];

const MODE_LABELS: Record<string, string> = {
  mock: "Mock (testing, no real payments)",
  test: "Test",
  prod: "Live",
};

/** Card payments: the toggle and the provider details, saved on their own. */
export default function CardPaymentSettings() {
  const qc = useQueryClient();
  const { data, error } = useQuery({
    queryKey: KEY,
    queryFn: adminApi.shop.getPayments,
  });
  const [form, setForm] = useState<CardForm | null>(null);
  const [touched, setTouched] = useState(false);
  const [ok, setOk] = useState(false);

  useEffect(() => {
    if (!data) return;
    setForm({
      enabled: data.enabled,
      settings: data.settings,
      window_minutes: data.window_minutes,
      secret: {},
    });
    setTouched(false);
  }, [data]);

  const mutation = useMutation({
    mutationFn: (f: CardForm) =>
      adminApi.shop.putPayments(cardFormPayload(f, touched)),
    onMutate: () => setOk(false),
    onSuccess: (d) => {
      qc.setQueryData(KEY, d);
      setOk(true);
    },
  });

  if (error)
    return (
      <p role="alert" className="text-sm text-(--color-destructive)">
        {error.message}
      </p>
    );
  if (!data || !form) return null;

  const provider = data.providers.find((p) => p.id === form.settings.provider);
  const modes: CardMode[] = data.mock_available
    ? ["mock", "test", "prod"]
    : ["test", "prod"];
  function patch(next: Partial<CardForm>) {
    setForm({ ...form!, ...next });
    setOk(false);
  }
  function patchSettings(next: Partial<CardForm["settings"]>) {
    patch({ settings: { ...form!.settings, ...next } });
  }
  const showStatus = form.enabled || data.enabled;

  return (
    <div className="space-y-3">
      <label className="flex items-center gap-3 cursor-pointer">
        <input
          type="checkbox"
          checked={form.enabled}
          onChange={(e) => patch({ enabled: e.target.checked })}
          className="h-4 w-4 rounded border-(--color-border) accent-(--color-accent)"
        />
        <span className="text-sm">Card payments</span>
      </label>
      {form.enabled && (
        <div className="grid sm:grid-cols-2 gap-4 pl-7">
          <div>
            <label className="block text-sm font-medium mb-1" htmlFor="card-provider">
              Provider
            </label>
            <select
              id="card-provider"
              value={form.settings.provider}
              onChange={(e) => patchSettings({ provider: e.target.value })}
              className={`${inputCls} w-full`}
            >
              <option value="">Choose…</option>
              {data.providers.map((p) => (
                <option key={p.id} value={p.id}>
                  {p.id}
                </option>
              ))}
            </select>
          </div>
          <div>
            <label className="block text-sm font-medium mb-1" htmlFor="card-mode">
              Mode
            </label>
            <select
              id="card-mode"
              value={form.settings.mode}
              onChange={(e) =>
                patchSettings({ mode: e.target.value as CardMode })
              }
              className={`${inputCls} w-full`}
            >
              <option value="">Choose…</option>
              {modes.map((m) => (
                <option key={m} value={m}>
                  {MODE_LABELS[m]}
                </option>
              ))}
            </select>
          </div>
          <div>
            <label className="block text-sm font-medium mb-1" htmlFor="card-mid">
              Merchant ID
            </label>
            <input
              id="card-mid"
              value={form.settings.merchant_id}
              onChange={(e) => patchSettings({ merchant_id: e.target.value })}
              className={`${inputCls} w-full`}
            />
          </div>
          <div>
            <label className="block text-sm font-medium mb-1" htmlFor="card-mname">
              Merchant name
            </label>
            <input
              id="card-mname"
              value={form.settings.merchant_name}
              onChange={(e) => patchSettings({ merchant_name: e.target.value })}
              className={`${inputCls} w-full`}
            />
          </div>
          <div className="sm:col-span-2">
            <label className="block text-sm font-medium mb-1" htmlFor="card-url">
              Checkout URL override
            </label>
            <input
              id="card-url"
              value={form.settings.checkout_url}
              onChange={(e) => patchSettings({ checkout_url: e.target.value })}
              placeholder="Leave blank for the provider's default"
              className={`${inputCls} w-full`}
            />
          </div>
          {form.settings.provider === "halk" && (
            <div className="sm:col-span-2">
              <label className="block text-sm font-medium mb-1" htmlFor="card-api-url">
                Status API URL
              </label>
              <input
                id="card-api-url"
                value={form.settings.api_url ?? ""}
                onChange={(e) => patchSettings({ api_url: e.target.value })}
                placeholder="https://…/fim/api (blank: the test default; required for live)"
                className={`${inputCls} w-full`}
              />
            </div>
          )}
          {(provider?.secret_fields ?? []).map((f) => (
            <div key={f}>
              <label className="block text-sm font-medium mb-1" htmlFor={`card-secret-${f}`}>
                {f.replace(/_/g, " ")}
              </label>
              <input
                id={`card-secret-${f}`}
                type="password"
                autoComplete="new-password"
                value={form.secret[f] ?? ""}
                onChange={(e) => {
                  setTouched(true);
                  patch({ secret: { ...form.secret, [f]: e.target.value } });
                }}
                placeholder={
                  f.startsWith("api_")
                    ? "Optional, for the status query; blank keeps the saved value"
                    : data.secret_set
                      ? "Saved, leave blank to keep"
                      : ""
                }
                className={`${inputCls} w-full`}
              />
            </div>
          ))}
          <div>
            <label className="block text-sm font-medium mb-1" htmlFor="card-window">
              Payment window (minutes)
            </label>
            <input
              id="card-window"
              type="number"
              min={5}
              max={1440}
              value={form.window_minutes}
              onChange={(e) =>
                patch({ window_minutes: Number(e.target.value) })
              }
              className={`${inputCls} w-full`}
            />
          </div>
        </div>
      )}
      {form.enabled &&
        data.settings.provider === form.settings.provider &&
        statusQueryWarning(form.settings.provider, form.settings.mode, data.status_query) && (
          <p role="status" className="text-sm pl-7 text-(--color-warning)">
            {statusQueryWarning(form.settings.provider, form.settings.mode, data.status_query)}
          </p>
        )}
      {showStatus && (
        <p
          className={`text-sm pl-7 ${data.ready ? "text-(--color-success)" : "text-(--color-muted)"}`}
        >
          {data.ready
            ? "Ready: buyers can pay by card."
            : `Not ready: ${notReadyText(data.secret_unreadable ? "secret_unreadable" : data.not_ready_reason)}`}
        </p>
      )}
      <div className="flex items-center gap-3 pl-7">
        <button
          type="button"
          onClick={() => mutation.mutate(form)}
          disabled={mutation.isPending}
          className="px-4 py-2 rounded text-sm btn-accent disabled:opacity-50"
        >
          {mutation.isPending ? "Saving…" : "Save card settings"}
        </button>
        {ok && <span className="text-sm text-(--color-success)">Saved ✓</span>}
        {mutation.error && (
          <span role="alert" className="text-sm text-(--color-destructive)">
            {mutation.error.message}
          </span>
        )}
      </div>
    </div>
  );
}
