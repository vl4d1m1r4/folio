import { useEffect, useState } from "react";
import { Link } from "react-router-dom";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { adminApi, ApiError } from "../../api/client";
import type { BookingSettings, ShippingZone, ShopSettings } from "../../api/types";
import {
  formatPrice,
  parsePriceInput,
  priceToInput,
  VAT_OPTIONS,
} from "../../utils/price";
import { timeZones } from "../../components/admin/booking/timeZones";
import CardPaymentSettings from "../../components/admin/CardPaymentSettings";
import {
  EmailNotConfiguredBanner,
  WarningNotice,
} from "../../components/admin/shopShared";

const inputCls =
  "border border-(--color-border) rounded px-3 py-2 text-sm bg-(--color-bg) text-(--color-text) focus:outline-none focus:ring-2 focus:ring-(--color-accent)";
const sectionCls =
  "bg-(--color-bg-surface) border border-(--color-border) rounded-lg p-5 space-y-4";

const DEFAULT_SHOP: ShopSettings = {
  catalog_enabled: false,
  currency: "MKD",
  default_vat_rate_bp: 1800,
};

export default function ShopSettingsPage() {
  const { data: settings, isLoading } = useQuery({
    queryKey: ["admin", "settings"],
    queryFn: adminApi.getSettings,
  });
  const { data: shopSettings, error: shopError } = useQuery({
    queryKey: ["admin", "shop", "settings"],
    queryFn: adminApi.shop.getSettings,
  });

  if (isLoading)
    return <div className="p-6 text-(--color-muted)">Loading…</div>;

  const currency = shopSettings?.currency || settings?.shop?.currency || "MKD";

  return (
    <div className="max-w-3xl space-y-6">
      <h1 className="text-2xl font-bold">Shop settings</h1>
      <EmailNotConfiguredBanner />
      {!settings?.shop?.catalog_enabled && (
        <p className="text-sm rounded border border-(--color-border) px-4 py-3">
          The product catalog is off, so the site shows no products.{" "}
          <Link
            to="/admin/settings"
            className="text-(--color-accent) hover:underline"
          >
            Turn it on in Settings → Shop
          </Link>
          .
        </p>
      )}
      {shopError && (
        <div className="p-3 rounded border border-(--color-destructive) text-(--color-destructive) text-sm">
          {shopError.message}
        </div>
      )}
      <OwnerEmailSection />
      <CheckoutSection />
      <section className={sectionCls}>
        <h2 className="font-semibold">Card payments</h2>
        <CardPaymentSettings />
      </section>
      <BookingSection />
      <ZonesSection currency={currency} />
      <ResyncSection />
    </div>
  );
}

// ── Owner email (Folio setting shop.owner_email) ──────────────────────────────

function OwnerEmailSection() {
  const qc = useQueryClient();
  const { data: settings } = useQuery({
    queryKey: ["admin", "settings"],
    queryFn: adminApi.getSettings,
  });
  const saved = settings?.shop?.owner_email ?? "";
  const [email, setEmail] = useState(saved);
  useEffect(() => setEmail(saved), [saved]);
  const [warning, setWarning] = useState<string | null>(null);
  const [ok, setOk] = useState(false);

  const mutation = useMutation({
    mutationFn: () =>
      adminApi.saveSettings({
        shop: { ...(settings?.shop ?? DEFAULT_SHOP), owner_email: email.trim() },
        settings_updated_at: settings?.settings_updated_at,
      }),
    onMutate: () => {
      setWarning(null);
      setOk(false);
    },
    onSuccess: (res) => {
      // A commerce_warning still means the settings were saved.
      if (res.commerce_warning) setWarning(res.commerce_warning);
      setOk(true);
      qc.invalidateQueries({ queryKey: ["admin", "settings"] });
    },
  });

  return (
    <section className={sectionCls}>
      <div>
        <h2 className="font-semibold">Owner notification email</h2>
        <p className="text-xs text-(--color-muted) mt-1">
          New-order alerts go here. Leave empty to use the site's contact email.
        </p>
      </div>
      <div className="flex flex-wrap gap-2 items-center">
        <input
          type="email"
          aria-label="Owner notification email"
          value={email}
          onChange={(e) => {
            setEmail(e.target.value);
            setOk(false);
          }}
          placeholder="orders@example.com"
          className={`${inputCls} w-72`}
        />
        <button
          type="button"
          onClick={() => mutation.mutate()}
          disabled={mutation.isPending || !settings || email.trim() === saved}
          className="px-4 py-2 rounded text-sm btn-accent disabled:opacity-50"
        >
          {mutation.isPending ? "Saving…" : "Save"}
        </button>
        {ok && <span className="text-sm text-(--color-success)">Saved ✓</span>}
      </div>
      {mutation.error && (
        <p role="alert" className="text-sm text-(--color-destructive)">
          {mutation.error.message}
        </p>
      )}
      {warning && (
        <WarningNotice message={warning} onDismiss={() => setWarning(null)} />
      )}
    </section>
  );
}

// ── Checkout (commerce settings) ──────────────────────────────────────────────

function CheckoutSection() {
  const qc = useQueryClient();
  const { data } = useQuery({
    queryKey: ["admin", "shop", "settings"],
    queryFn: adminApi.shop.getSettings,
  });
  const [vat, setVat] = useState(1800);
  const [cod, setCod] = useState(true);
  const [bank, setBank] = useState(false);
  useEffect(() => {
    if (!data) return;
    setVat(data.shipping_vat_rate_bp);
    setCod(data.cod_enabled);
    setBank(!!data.bank_transfer_enabled);
  }, [data]);
  const [ok, setOk] = useState(false);

  const mutation = useMutation({
    mutationFn: () =>
      adminApi.shop.putSettings({
        shipping_vat_rate_bp: vat,
        cod_enabled: cod,
        bank_transfer_enabled: bank,
      }),
    onMutate: () => setOk(false),
    onSuccess: (s) => {
      qc.setQueryData(["admin", "shop", "settings"], s);
      setOk(true);
    },
  });
  const dirty =
    !!data &&
    (vat !== data.shipping_vat_rate_bp ||
      cod !== data.cod_enabled ||
      bank !== !!data.bank_transfer_enabled);
  // A stored rate outside the presets still shows as an option.
  const vatOptions = VAT_OPTIONS.some((o) => o.bp === vat)
    ? VAT_OPTIONS
    : [...VAT_OPTIONS, { bp: vat, label: `${vat / 100} %` }];

  return (
    <section className={sectionCls}>
      <h2 className="font-semibold">Checkout</h2>
      <div className="grid sm:grid-cols-2 gap-4">
        <div>
          <label className="block text-sm font-medium mb-1" htmlFor="ship-vat">
            Shipping VAT rate
          </label>
          <select
            id="ship-vat"
            value={vat}
            disabled={!data}
            onChange={(e) => {
              setVat(Number(e.target.value));
              setOk(false);
            }}
            className={`${inputCls} w-full`}
          >
            {vatOptions.map((o) => (
              <option key={o.bp} value={o.bp}>
                {o.label}
              </option>
            ))}
          </select>
        </div>
        <div>
          <p className="block text-sm font-medium mb-1">Currency</p>
          <p className="text-sm py-2">
            <span className="font-mono">{data?.currency ?? "—"}</span>{" "}
            <Link
              to="/admin/settings"
              className="text-(--color-accent) hover:underline text-xs"
            >
              Change in Settings → Shop
            </Link>
          </p>
        </div>
      </div>
      <label className="flex items-center gap-3 cursor-pointer">
        <input
          type="checkbox"
          checked={cod}
          disabled={!data}
          onChange={(e) => {
            setCod(e.target.checked);
            setOk(false);
          }}
          className="h-4 w-4 rounded border-(--color-border) accent-(--color-accent)"
        />
        <span className="text-sm">Cash on delivery</span>
      </label>
      <label className="flex items-center gap-3 cursor-pointer">
        <input
          type="checkbox"
          checked={bank}
          disabled={!data}
          onChange={(e) => {
            setBank(e.target.checked);
            setOk(false);
          }}
          className="h-4 w-4 rounded border-(--color-border) accent-(--color-accent)"
        />
        <span className="text-sm">
          Bank transfer (the only method for appointments; you mark orders
          paid by hand)
        </span>
      </label>
      <div className="flex items-center gap-3">
        <button
          type="button"
          onClick={() => mutation.mutate()}
          disabled={!dirty || mutation.isPending}
          className="px-4 py-2 rounded text-sm btn-accent disabled:opacity-50"
        >
          {mutation.isPending ? "Saving…" : "Save"}
        </button>
        {ok && <span className="text-sm text-(--color-success)">Saved ✓</span>}
        {mutation.error && (
          <span role="alert" className="text-sm text-(--color-destructive)">
            {mutation.error.message}
          </span>
        )}
      </div>
    </section>
  );
}

// ── Booking settings (commerce) ───────────────────────────────────────────────

const BOOKING_FIELDS: {
  key: keyof BookingSettings;
  label: string;
  hint: string;
}[] = [
  { key: "hold_minutes", label: "Hold time (minutes)", hint: "How long a chosen time is kept while the buyer checks out." },
  { key: "unpaid_limit_hours", label: "Payment window (hours)", hint: "Unpaid bookings are cancelled after this, or at their start if sooner." },
  { key: "min_notice_minutes", label: "Minimum notice (minutes)", hint: "The earliest bookable time is this far from now." },
  { key: "max_advance_days", label: "Book at most (days ahead)", hint: "" },
];

function BookingSection() {
  const qc = useQueryClient();
  const { data } = useQuery({
    queryKey: ["admin", "shop", "booking-settings"],
    queryFn: adminApi.getBookingSettings,
  });
  const [draft, setDraft] = useState<BookingSettings | null>(null);
  useEffect(() => {
    if (data) setDraft(data);
  }, [data]);
  const [ok, setOk] = useState(false);

  const mutation = useMutation({
    mutationFn: (b: BookingSettings) => adminApi.putBookingSettings(b),
    onMutate: () => setOk(false),
    onSuccess: (s) => {
      qc.setQueryData(["admin", "shop", "booking-settings"], s);
      setOk(true);
    },
  });
  const err = mutation.error;
  const badField =
    err instanceof ApiError
      ? (err.body as { field?: string } | null)?.field
      : undefined;
  const set = (patch: Partial<BookingSettings>) => {
    setDraft((d) => (d ? { ...d, ...patch } : d));
    setOk(false);
  };
  const dirty = !!data && !!draft && JSON.stringify(data) !== JSON.stringify(draft);
  const zones = timeZones();
  const fieldCls = (k: string) =>
    `${inputCls} w-full ${badField === k ? "border-(--color-destructive)" : ""}`;

  return (
    <section className={sectionCls}>
      <div>
        <h2 className="font-semibold">Booking</h2>
        <p className="text-xs text-(--color-muted) mt-1">
          Settings for appointments sold through the shop.
        </p>
      </div>
      {draft && (
        <div className="grid sm:grid-cols-2 gap-4">
          {BOOKING_FIELDS.map((f) => (
            <div key={f.key}>
              <label className="block text-sm font-medium mb-1" htmlFor={`bk-${f.key}`}>
                {f.label}
              </label>
              <input
                id={`bk-${f.key}`}
                type="number"
                min={0}
                step={1}
                value={draft[f.key] as number}
                onChange={(e) =>
                  set({ [f.key]: e.target.value === "" ? 0 : Number(e.target.value) })
                }
                className={fieldCls(f.key)}
              />
              {f.hint && (
                <p className="text-xs text-(--color-muted) mt-1">{f.hint}</p>
              )}
            </div>
          ))}
          <div>
            <label className="block text-sm font-medium mb-1" htmlFor="bk-afternoon">
              Afternoon starts at
            </label>
            <input
              id="bk-afternoon"
              type="time"
              value={draft.afternoon_from}
              onChange={(e) => set({ afternoon_from: e.target.value })}
              className={fieldCls("afternoon_from")}
            />
          </div>
          <div>
            <label className="block text-sm font-medium mb-1" htmlFor="bk-evening">
              Evening starts at
            </label>
            <input
              id="bk-evening"
              type="time"
              value={draft.evening_from}
              onChange={(e) => set({ evening_from: e.target.value })}
              className={fieldCls("evening_from")}
            />
          </div>
          <div className="sm:col-span-2">
            <label className="block text-sm font-medium mb-1" htmlFor="bk-zone">
              Display time zone
            </label>
            <select
              id="bk-zone"
              value={draft.display_time_zone}
              onChange={(e) => set({ display_time_zone: e.target.value })}
              className={fieldCls("display_time_zone")}
            >
              {(zones.includes(draft.display_time_zone)
                ? zones
                : [draft.display_time_zone, ...zones]
              ).map((z) => (
                <option key={z} value={z}>
                  {z}
                </option>
              ))}
            </select>
            <p className="text-xs text-(--color-muted) mt-1">
              Shown to buyers until they pick their own.
            </p>
          </div>
        </div>
      )}
      <div className="flex items-center gap-3">
        <button
          type="button"
          onClick={() => draft && mutation.mutate(draft)}
          disabled={!dirty || mutation.isPending}
          className="px-4 py-2 rounded text-sm btn-accent disabled:opacity-50"
        >
          {mutation.isPending ? "Saving…" : "Save"}
        </button>
        {ok && <span className="text-sm text-(--color-success)">Saved ✓</span>}
        {err && (
          <span role="alert" className="text-sm text-(--color-destructive)">
            {err.message}
          </span>
        )}
      </div>
    </section>
  );
}

// ── Shipping zones ────────────────────────────────────────────────────────────

/** The zone being edited, as typed: countries and prices are text. */
interface ZoneDraft {
  id: number; // 0 = new
  name: string;
  countries: string;
  rate: string;
  freeOver: string;
  sort: number;
}

function toDraft(z: ShippingZone): ZoneDraft {
  return {
    id: z.id,
    name: z.name,
    countries: z.countries.join(", "),
    rate: priceToInput(z.rate_minor),
    freeOver: z.free_over_minor === null ? "" : priceToInput(z.free_over_minor),
    sort: z.sort,
  };
}

/** Parses a draft, or returns the first problem. */
function fromDraft(d: ZoneDraft): Omit<ShippingZone, "id"> | string {
  const name = d.name.trim();
  if (!name) return "Name is required";
  const countries = d.countries
    .split(",")
    .map((c) => c.trim().toUpperCase())
    .filter(Boolean);
  if (countries.length === 0) return "Enter at least one country code";
  const bad = countries.find((c) => !/^[A-Z]{2}$/.test(c));
  if (bad) return `"${bad}" is not a 2-letter country code`;
  const rate = d.rate.trim() === "" ? 0 : parsePriceInput(d.rate);
  if (rate === null) return "Invalid rate";
  let freeOver: number | null = null;
  if (d.freeOver.trim() !== "") {
    freeOver = parsePriceInput(d.freeOver);
    if (freeOver === null) return "Invalid free-over amount";
  }
  return {
    name,
    countries,
    rate_minor: rate,
    free_over_minor: freeOver,
    sort: d.sort,
  };
}

function ZonesSection({ currency }: { currency: string }) {
  const qc = useQueryClient();
  const { data: zones = [], error } = useQuery({
    queryKey: ["admin", "shop", "zones"],
    queryFn: adminApi.shop.listZones,
  });
  const [draft, setDraft] = useState<ZoneDraft | null>(null);
  const [formError, setFormError] = useState<string | null>(null);
  const money = (minor: number) => formatPrice(minor, currency, "en");

  const save = useMutation({
    mutationFn: (d: ZoneDraft) => {
      const z = fromDraft(d);
      if (typeof z === "string") throw new Error(z);
      return d.id
        ? adminApi.shop.updateZone(d.id, z)
        : adminApi.shop.createZone(z);
    },
    onMutate: () => setFormError(null),
    onSuccess: () => {
      setDraft(null);
      qc.invalidateQueries({ queryKey: ["admin", "shop", "zones"] });
    },
    onError: (e: Error) => setFormError(e.message),
  });
  const remove = useMutation({
    mutationFn: adminApi.shop.deleteZone,
    onSuccess: () => qc.invalidateQueries({ queryKey: ["admin", "shop", "zones"] }),
    onError: (e: Error) => alert(e.message),
  });

  const edit = (d: ZoneDraft) => {
    setFormError(null);
    setDraft(d);
  };

  const draftRow = (d: ZoneDraft) => (
    <tr key={`draft-${d.id}`} className="align-top">
      <td className="px-3 py-2">
        <input
          aria-label="Zone name"
          value={d.name}
          onChange={(e) => setDraft({ ...d, name: e.target.value })}
          className={`${inputCls} w-full`}
          placeholder="Macedonia"
        />
      </td>
      <td className="px-3 py-2">
        <input
          aria-label="Countries"
          value={d.countries}
          onChange={(e) => setDraft({ ...d, countries: e.target.value })}
          className={`${inputCls} w-full font-mono`}
          placeholder="MK, AL"
        />
      </td>
      <td className="px-3 py-2">
        <input
          aria-label="Rate"
          inputMode="decimal"
          value={d.rate}
          onChange={(e) => setDraft({ ...d, rate: e.target.value })}
          className={`${inputCls} w-24`}
          placeholder="0"
        />
      </td>
      <td className="px-3 py-2">
        <input
          aria-label="Free over"
          inputMode="decimal"
          value={d.freeOver}
          onChange={(e) => setDraft({ ...d, freeOver: e.target.value })}
          className={`${inputCls} w-24`}
          placeholder="—"
        />
      </td>
      <td className="px-3 py-2 whitespace-nowrap space-x-2">
        <button
          type="button"
          onClick={() => save.mutate(d)}
          disabled={save.isPending}
          className="text-sm text-(--color-accent) hover:underline disabled:opacity-50"
        >
          {save.isPending ? "Saving…" : "Save"}
        </button>
        <button
          type="button"
          onClick={() => setDraft(null)}
          className="text-sm text-(--color-muted) hover:underline"
        >
          Cancel
        </button>
      </td>
    </tr>
  );

  return (
    <section className={sectionCls}>
      <div className="flex items-start justify-between gap-4">
        <div>
          <h2 className="font-semibold">Shipping zones</h2>
          <p className="text-xs text-(--color-muted) mt-1">
            Countries are 2-letter codes separated by commas. Prices include
            VAT. Leave "Free over" empty for no free shipping.
          </p>
        </div>
        <button
          type="button"
          disabled={!!draft}
          onClick={() =>
            edit({
              id: 0,
              name: "",
              countries: "",
              rate: "",
              freeOver: "",
              sort: zones.length,
            })
          }
          className="shrink-0 whitespace-nowrap text-sm text-(--color-accent) hover:underline disabled:opacity-40"
        >
          + Add zone
        </button>
      </div>
      {error && (
        <p className="text-sm text-(--color-destructive)">{error.message}</p>
      )}
      <div className="overflow-x-auto border border-(--color-border) rounded">
        <table className="min-w-full text-sm">
          <thead className="bg-(--color-bg) text-xs uppercase text-(--color-muted)">
            <tr>
              {["Name", "Countries", `Rate (${currency})`, `Free over (${currency})`, ""].map(
                (h, i) => (
                  <th key={i} className="px-3 py-2 text-left font-medium">
                    {h}
                  </th>
                ),
              )}
            </tr>
          </thead>
          <tbody className="divide-y divide-(--color-border)">
            {zones.length === 0 && !draft && (
              <tr>
                <td colSpan={5} className="px-3 py-4 text-center text-(--color-muted)">
                  No zones yet. Without a zone, checkout can't ship anywhere.
                </td>
              </tr>
            )}
            {zones.map((z) =>
              draft?.id === z.id ? (
                draftRow(draft)
              ) : (
                <tr key={z.id}>
                  <td className="px-3 py-2">{z.name}</td>
                  <td className="px-3 py-2 font-mono">{z.countries.join(", ")}</td>
                  <td className="px-3 py-2 whitespace-nowrap">{money(z.rate_minor)}</td>
                  <td className="px-3 py-2 whitespace-nowrap">
                    {z.free_over_minor === null ? "—" : money(z.free_over_minor)}
                  </td>
                  <td className="px-3 py-2 whitespace-nowrap space-x-3">
                    <button
                      type="button"
                      disabled={!!draft}
                      onClick={() => edit(toDraft(z))}
                      className="text-sm text-(--color-accent) hover:underline disabled:opacity-40"
                    >
                      Edit
                    </button>
                    <button
                      type="button"
                      disabled={!!draft || remove.isPending}
                      onClick={() => {
                        if (confirm(`Delete the zone "${z.name}"?`))
                          remove.mutate(z.id);
                      }}
                      className="text-sm text-(--color-destructive) hover:underline disabled:opacity-40"
                    >
                      Delete
                    </button>
                  </td>
                </tr>
              ),
            )}
            {draft?.id === 0 && draftRow(draft)}
          </tbody>
        </table>
      </div>
      {formError && (
        <p role="alert" className="text-sm text-(--color-destructive)">
          {formError}
        </p>
      )}
    </section>
  );
}

// ── Resync ────────────────────────────────────────────────────────────────────

function ResyncSection() {
  const mutation = useMutation({ mutationFn: adminApi.shop.resync });
  return (
    <section className={sectionCls}>
      <div>
        <h2 className="font-semibold">Catalog sync</h2>
        <p className="text-xs text-(--color-muted) mt-1">
          Product saves update the shop automatically. If a save reported that
          the shop could not be updated, push the whole catalog again.
        </p>
      </div>
      <div className="flex items-center gap-3">
        <button
          type="button"
          onClick={() => mutation.mutate()}
          disabled={mutation.isPending}
          className="px-4 py-2 border border-(--color-border) rounded text-sm hover:bg-(--color-bg) disabled:opacity-50"
        >
          {mutation.isPending ? "Resyncing…" : "Resync catalog"}
        </button>
        {mutation.data && (
          <span className="text-sm text-(--color-success)">
            Synced {mutation.data.products}{" "}
            {mutation.data.products === 1 ? "product" : "products"}
          </span>
        )}
        {mutation.error && (
          <span role="alert" className="text-sm text-(--color-destructive)">
            {mutation.error.message}
          </span>
        )}
      </div>
    </section>
  );
}
