import React, { useState, useEffect, useRef } from "react";
import { createPortal } from "react-dom";
import { useQuery, useMutation, useQueryClient } from "@tanstack/react-query";
import {
  WarningNotice,
  useShopConfig,
} from "../../components/admin/shopShared";
import { adminApi, api } from "../../api/client";
import { MediaPickerModal } from "../../components/admin/MediaPickerModal";
import { LinkField } from "../../components/admin/LinkField";
import SiteUrlAgentNote from "../../components/admin/SiteUrlAgentNote";
import { applyThemeToDocument } from "../../utils/theme";
import { normalizeCustomCode } from "../../utils/customCode";
import { VAT_OPTIONS } from "../../utils/price";
import type {
  AllSettings,
  CustomCode,
  Language,
  NavLink,
  ShopSettings,
  SocialLink,
  ThemeSettings,
} from "../../api/types";

// ── Preset themes (must match backend themes/ folder names) ──────────────────
const PRESETS = ["default", "dark", "minimal", "warm"] as const;

// ── Google Fonts curated list ─────────────────────────────────────────────────
const GOOGLE_FONTS = [
  "Inter",
  "Roboto",
  "Open Sans",
  "Lato",
  "Poppins",
  "Montserrat",
  "Nunito",
  "Raleway",
  "DM Sans",
  "Geist",
  "Source Sans 3",
  "Playfair Display",
  "Merriweather",
  "Lora",
  "EB Garamond",
] as const;

/** Dropdown + optional free-text override + font file upload for a single font setting. */
function FontPicker({
  label,
  value,
  fontUrl,
  onChange,
}: {
  label: string;
  value: string;
  /** Existing uploaded font file URL, e.g. /uploads/myfont.woff2 */
  fontUrl?: string;
  onChange: (name: string, url?: string) => void;
}) {
  const isCustom = !GOOGLE_FONTS.includes(
    value as (typeof GOOGLE_FONTS)[number],
  );
  const [custom, setCustom] = useState(isCustom ? value : "");
  const [uploading, setUploading] = useState(false);
  const [uploadError, setUploadError] = useState<string | null>(null);
  const fileInputRef = useRef<HTMLInputElement>(null);

  function handleSelect(v: string) {
    if (v === "__custom__") {
      onChange(custom || "");
    } else {
      // Switching to a Google Font clears any uploaded file
      onChange(v, undefined);
    }
  }

  async function handleFileChange(e: React.ChangeEvent<HTMLInputElement>) {
    const file = e.target.files?.[0];
    if (!file) return;
    setUploadError(null);
    setUploading(true);
    try {
      const result = await adminApi.uploadMedia(file);
      const url = `/uploads/${result.filename}`;
      // Derive a font family name from the file name if not already set
      const derivedName =
        custom || file.name.replace(/\.[^.]+$/, "").replace(/[-_]/g, " ");
      setCustom(derivedName);
      onChange(derivedName, url);
    } catch (err) {
      setUploadError(err instanceof Error ? err.message : "Upload failed");
    } finally {
      setUploading(false);
      // Reset so re-selecting the same file fires the event again
      if (fileInputRef.current) fileInputRef.current.value = "";
    }
  }

  const selectVal = isCustom ? "__custom__" : value;

  return (
    <div>
      <label className="block text-xs font-medium mb-1">{label}</label>
      <select
        value={selectVal}
        onChange={(e) => handleSelect(e.target.value)}
        className="w-full px-2 py-1.5 border border-(--color-border) rounded text-sm bg-(--color-bg)"
      >
        {GOOGLE_FONTS.map((f) => (
          <option key={f} value={f}>
            {f}
          </option>
        ))}
        <option value="__custom__">Custom…</option>
      </select>
      {isCustom && (
        <div className="mt-1 space-y-1">
          <input
            type="text"
            placeholder="Font family name (e.g. MyFont)"
            value={custom}
            onChange={(e) => {
              setCustom(e.target.value);
              onChange(e.target.value, fontUrl);
            }}
            className="w-full px-2 py-1.5 border border-(--color-border) rounded text-sm bg-(--color-bg) font-mono"
          />
          <div className="flex items-center gap-2">
            <button
              type="button"
              disabled={uploading}
              onClick={() => fileInputRef.current?.click()}
              className="px-2 py-1 text-xs border border-(--color-border) rounded hover:bg-(--color-bg-surface) disabled:opacity-50"
            >
              {uploading
                ? "Uploading…"
                : fontUrl
                  ? "Replace file"
                  : "Upload font file"}
            </button>
            {fontUrl && (
              <>
                <span
                  className="text-xs text-(--color-muted) truncate max-w-36"
                  title={fontUrl}
                >
                  {fontUrl.split("/").pop()}
                </span>
                <button
                  type="button"
                  onClick={() => onChange(custom, undefined)}
                  className="text-xs text-(--color-destructive) hover:opacity-70"
                  title="Remove uploaded file"
                >
                  ✕
                </button>
              </>
            )}
            <input
              ref={fileInputRef}
              type="file"
              accept=".woff2,.woff,.ttf,.otf"
              className="hidden"
              onChange={handleFileChange}
            />
          </div>
          {!fontUrl && (
            <p className="text-xs text-(--color-muted)">
              Accepts .woff2, .woff, .ttf, .otf — or leave blank to use the name
              as-is (system font).
            </p>
          )}
          {uploadError && (
            <p className="text-xs text-(--color-destructive)">{uploadError}</p>
          )}
        </div>
      )}
    </div>
  );
}

const PRESET_DATA: Record<string, ThemeSettings> = {
  default: {
    preset: "default",
    colors: {
      accent: "#1a56db",
      "accent-hover": "#1747c4",
      "accent-dark": "#1345b7",
      cta: "#7e3af2",
      "cta-hover": "#6c2bd9",
      "nav-from": "#1a56db",
      "nav-to": "#1747c4",
      bg: "#ffffff",
      "bg-surface": "#f9fafb",
      text: "#111827",
      muted: "#6b7280",
      border: "#e5e7eb",
      success: "#0e9f6e",
      warning: "#ff9800",
      destructive: "#e02424",
    },
    fonts: {
      body: "Inter",
      heading: "Inter",
      fallback: "system-ui, sans-serif",
    },
    radius: { button: "8px", card: "12px", input: "6px" },
  },
  dark: {
    preset: "dark",
    colors: {
      accent: "#10b981",
      "accent-hover": "#059669",
      "accent-dark": "#047857",
      cta: "#6366f1",
      "cta-hover": "#4f46e5",
      "nav-from": "#1e1e2e",
      "nav-to": "#181825",
      bg: "#0f0f1a",
      "bg-surface": "#1e1e2e",
      text: "#e2e8f0",
      muted: "#94a3b8",
      border: "#2d2d44",
      success: "#10b981",
      warning: "#f59e0b",
      destructive: "#f43f5e",
    },
    fonts: {
      body: "Inter",
      heading: "Inter",
      fallback: "system-ui, sans-serif",
    },
    radius: { button: "6px", card: "10px", input: "4px" },
  },
  minimal: {
    preset: "minimal",
    colors: {
      accent: "#111827",
      "accent-hover": "#1f2937",
      "accent-dark": "#030712",
      cta: "#374151",
      "cta-hover": "#4b5563",
      "nav-from": "#111827",
      "nav-to": "#1f2937",
      bg: "#ffffff",
      "bg-surface": "#f9fafb",
      text: "#111827",
      muted: "#6b7280",
      border: "#e5e7eb",
      success: "#059669",
      warning: "#d97706",
      destructive: "#dc2626",
    },
    fonts: { body: "Georgia", heading: "Playfair Display", fallback: "serif" },
    radius: { button: "2px", card: "2px", input: "2px" },
  },
  warm: {
    preset: "warm",
    colors: {
      accent: "#c2410c",
      "accent-hover": "#9a3412",
      "accent-dark": "#7c2d12",
      cta: "#b45309",
      "cta-hover": "#92400e",
      "nav-from": "#c2410c",
      "nav-to": "#b45309",
      bg: "#fffbf5",
      "bg-surface": "#fef3e2",
      text: "#1c1917",
      muted: "#78716c",
      border: "#e7e5e4",
      success: "#15803d",
      warning: "#d97706",
      destructive: "#b91c1c",
    },
    fonts: {
      body: "Merriweather",
      heading: "Playfair Display",
      fallback: "Georgia, serif",
    },
    radius: { button: "12px", card: "16px", input: "8px" },
  },
};

const COLOR_LABELS: Record<string, string> = {
  accent: "Accent",
  "accent-hover": "Accent hover",
  "accent-dark": "Accent dark",
  cta: "CTA",
  "cta-hover": "CTA hover",
  "nav-from": "Nav gradient from",
  "nav-to": "Nav gradient to",
  bg: "Background",
  "bg-surface": "Surface background",
  text: "Text",
  muted: "Muted text",
  border: "Border",
  success: "Success",
  warning: "Warning",
  destructive: "Destructive",
};

// ── Tab bar ───────────────────────────────────────────────────────────────────
const TABS = [
  "General",
  "Shop",
  "Navigation",
  "Footer & Social",
  "Theme",
  "Languages",
  "Translations",
  "Email",
  "Custom Code",
  "Search Engines",
] as const;
type Tab = (typeof TABS)[number];

export default function SettingsPage() {
  const [activeTab, setActiveTab] = useState<Tab>("General");
  const [saved, setSaved] = useState(false);
  const [serverError, setServerError] = useState<string | null>(null);
  // Settings saved, but the shop resync failed.
  const [commerceWarning, setCommerceWarning] = useState<string | null>(null);

  const { data: settings, isLoading } = useQuery({
    queryKey: ["admin", "settings"],
    queryFn: adminApi.getSettings,
  });

  const { data: pages = [] } = useQuery({
    queryKey: ["admin", "pages", 1],
    queryFn: () => adminApi.listPages(1, 100),
    select: (d) => d.items,
  });

  const { data: languages = [] } = useQuery({
    queryKey: ["languages"],
    queryFn: adminApi.getLanguages,
  });
  const defaultLang =
    languages.find((l) => l.default)?.code ?? languages[0]?.code ?? "en";

  const qc = useQueryClient();

  const saveMutation = useMutation({
    mutationFn: adminApi.saveSettings,
    onSuccess: (res) => {
      if (res?.commerce_warning) setCommerceWarning(res.commerce_warning);
      setSaved(true);
      setTimeout(() => setSaved(false), 3000);
      qc.invalidateQueries({ queryKey: ["languages"] });
      qc.invalidateQueries({ queryKey: ["admin", "settings"] });
      qc.invalidateQueries({ queryKey: ["shopConfig"] });
      qc.invalidateQueries({ queryKey: ["robots"] });
      qc.invalidateQueries({ queryKey: ["siteConfig"] });
      qc.invalidateQueries({ queryKey: ["siteTheme"] });
      adminApi.triggerRebuild().catch(() => {});
    },
    onError: (e: Error) => setServerError(e.message),
  });

  // Local state — typed pieces of AllSettings
  const [site, setSite] = useState(settings?.site ?? null);
  const [navLinks, setNavLinks] = useState<NavLink[]>(
    settings?.nav_links ?? [],
  );
  const [footerLinks, setFooterLinks] = useState<NavLink[]>(
    settings?.footer_links ?? [],
  );
  const [socialLinks, setSocialLinks] = useState<SocialLink[]>(
    settings?.social_links ?? [],
  );
  const [theme, setTheme] = useState<ThemeSettings | null>(
    settings?.theme ?? null,
  );
  const [langs, setLangs] = useState<Language[]>(settings?.languages ?? []);
  const [uiStrings, setUiStrings] = useState<
    Record<string, Record<string, string>>
  >(settings?.ui_strings ?? {});
  const [shop, setShop] = useState<ShopSettings>(
    settings?.shop ?? DEFAULT_SHOP,
  );
  const [customCode, setCustomCode] = useState<CustomCode>(
    normalizeCustomCode(settings?.custom_code),
  );
  const [robotsTxt, setRobotsTxt] = useState<string>(
    settings?.robots_txt ?? "",
  );

  // Sync once loaded
  useEffect(() => {
    if (!settings) return;
    if (settings.site) setSite(settings.site);
    if (settings.nav_links) setNavLinks(settings.nav_links);
    if (settings.footer_links) setFooterLinks(settings.footer_links);
    if (settings.social_links) setSocialLinks(settings.social_links);
    if (settings.theme) setTheme(settings.theme);
    if (settings.languages) setLangs(settings.languages);
    if (settings.ui_strings) setUiStrings(settings.ui_strings);
    if (settings.shop) setShop(settings.shop);
    if (settings.custom_code)
      setCustomCode(normalizeCustomCode(settings.custom_code));
    setRobotsTxt(settings.robots_txt ?? "");
  }, [settings]);

  // Apply theme CSS variables and load Google Fonts as soon as theme is available,
  // not just when the Theme tab is opened.
  useEffect(() => {
    if (!theme) return;
    applyThemeToDocument(theme);
  }, [theme]);

  const currencyValid = isValidCurrency(shop.currency);

  function handleSave() {
    setServerError(null);
    setCommerceWarning(null);
    if (!currencyValid) {
      setServerError("Currency must be a 3-letter ISO code (Shop tab).");
      return;
    }
    saveMutation.mutate({
      site: site ?? undefined,
      theme: theme ?? undefined,
      nav_links: navLinks,
      footer_links: footerLinks,
      social_links: socialLinks,
      languages: langs,
      ui_strings: uiStrings,
      custom_code: customCode,
      robots_txt: robotsTxt,
      shop,
      settings_updated_at: settings?.settings_updated_at,
    } as Partial<AllSettings>);
  }

  if (isLoading)
    return <div className="p-6 text-(--color-muted)">Loading…</div>;

  return (
    <div>
      <div className="flex items-center justify-between mb-6">
        <h1 className="text-2xl font-bold">Settings</h1>
        <div className="flex items-center gap-3">
          {saved && (
            <span className="text-sm text-(--color-success)">Saved ✓</span>
          )}
          <button
            onClick={handleSave}
            disabled={saveMutation.isPending || !currencyValid}
            title={
              currencyValid
                ? undefined
                : "Currency must be a 3-letter ISO code (Shop tab)"
            }
            className="px-4 py-2 text-sm text-white rounded disabled:opacity-50"
            style={{ background: "var(--color-accent)" }}
          >
            {saveMutation.isPending ? "Saving…" : "Save & Rebuild"}
          </button>
        </div>
      </div>

      {serverError && (
        <div className="mb-4 p-3 rounded border border-(--color-destructive) text-(--color-destructive) text-sm">
          {serverError}
        </div>
      )}

      {commerceWarning && (
        <div className="mb-4">
          <WarningNotice
            message={commerceWarning}
            onDismiss={() => setCommerceWarning(null)}
          />
        </div>
      )}

      {/* Tab bar */}
      <div className="flex gap-1 border-b border-(--color-border) mb-6">
        {TABS.map((tab) => (
          <button
            key={tab}
            onClick={() => setActiveTab(tab)}
            className={`px-4 py-2 text-sm font-medium rounded-t border-b-2 -mb-px transition-colors ${
              activeTab === tab
                ? "border-(--color-accent) text-(--color-accent)"
                : "border-transparent text-(--color-muted) hover:text-(--color-text)"
            }`}
          >
            {tab}
          </button>
        ))}
      </div>

      {activeTab === "General" && site && (
        <GeneralTab site={site} onChange={setSite} />
      )}
      {activeTab === "Shop" && <ShopTab shop={shop} onChange={setShop} />}
      {activeTab === "Navigation" && (
        <LinksTab
          label="Navigation links"
          links={navLinks}
          onChange={setNavLinks}
          pages={pages}
          defaultLang={defaultLang}
          langs={langs}
        />
      )}
      {activeTab === "Footer & Social" && (
        <FooterSocialTab
          footerLinks={footerLinks}
          socialLinks={socialLinks}
          onFooterChange={setFooterLinks}
          onSocialChange={setSocialLinks}
          pages={pages}
          defaultLang={defaultLang}
          langs={langs}
        />
      )}
      {activeTab === "Theme" && theme && (
        <ThemeTab theme={theme} onChange={setTheme} />
      )}
      {activeTab === "Languages" && (
        <LanguagesTab langs={langs} onChange={setLangs} />
      )}
      {activeTab === "Translations" && (
        <TranslationsTab
          langs={langs}
          strings={uiStrings}
          onChange={setUiStrings}
        />
      )}
      {activeTab === "Email" && site && (
        <EmailTab
          emailStatus={settings?.email_status ?? null}
          site={site}
          onChange={setSite}
          savedContactEmail={settings?.site?.contactEmail ?? ""}
        />
      )}
      {activeTab === "Custom Code" && (
        <CustomCodeTab value={customCode} onChange={setCustomCode} />
      )}
      {activeTab === "Search Engines" && (
        <SearchEnginesTab value={robotsTxt} onChange={setRobotsTxt} />
      )}
    </div>
  );
}

// ── General tab ───────────────────────────────────────────────────────────────

/** Same rule as the backend: an uppercase 3-letter ISO 4217 code. */
function isValidCurrency(code: string): boolean {
  return /^[A-Z]{3}$/.test(code);
}

/** Same rule as the backend: empty, or the placeholder config.yaml seeds. */
function isPlaceholderSiteUrl(url: string | undefined): boolean {
  const u = (url ?? "").trim().replace(/\/+$/, "").toLowerCase();
  return u === "" || u === "https://yourblog.com";
}

const DEFAULT_SHOP: ShopSettings = {
  catalog_enabled: false,
  currency: "MKD",
  default_vat_rate_bp: 1800,
};

function GeneralTab({
  site,
  onChange,
}: {
  site: NonNullable<AllSettings["site"]>;
  onChange: (s: NonNullable<AllSettings["site"]>) => void;
}) {
  // Local raw string so intermediate empty lines (while typing new tags) are preserved
  const [tagsText, setTagsText] = useState(() => (site.tags ?? []).join("\n"));
  const [mediaPicker, setMediaPicker] = useState<"favicon" | "logo" | null>(
    null,
  );
  // While the saved and the edited URL are both still the placeholder, the
  // public site uses the URL the host sets ($SITE_URL), if there is one.
  const { data: savedSettings } = useQuery({
    queryKey: ["admin", "settings"],
    queryFn: adminApi.getSettings,
  });
  const { data: publicSite } = useQuery({
    queryKey: ["siteConfig"],
    queryFn: api.getSiteConfig,
  });
  const hostUrl =
    isPlaceholderSiteUrl(savedSettings?.site?.url) &&
    isPlaceholderSiteUrl(site.url) &&
    !isPlaceholderSiteUrl(publicSite?.url)
      ? publicSite?.url
      : undefined;

  function field(key: keyof typeof site) {
    return (
      <div>
        <label className="block text-sm font-medium mb-1 capitalize">
          {key.replace(/([A-Z])/g, " $1")}
        </label>
        <input
          type="text"
          value={(site[key] as string) ?? ""}
          onChange={(e) => onChange({ ...site, [key]: e.target.value })}
          className="w-full px-3 py-2 border border-(--color-border) rounded text-sm bg-(--color-bg) focus:outline-none focus:ring-2 focus:ring-(--color-accent)"
        />
      </div>
    );
  }

  return (
    <div className="space-y-4">
      <p className="text-sm text-(--color-muted)">
        Core identity for your blog. Changes take effect after saving and
        rebuilding. The favicon and logo are displayed in the browser tab and
        navigation bar respectively.
      </p>
      {field("name")}
      {field("tagline")}
      {field("url")}
      {hostUrl && (
        <p className="-mt-3 text-xs text-(--color-muted)">
          Set by your host: <span className="font-mono">{hostUrl}</span>.
          Enter your own URL above to override it.
        </p>
      )}
      <SiteUrlAgentNote />
      {field("bookingUrl")}

      <div>
        <label className="block text-sm font-medium mb-1">
          Tags (one per line)
        </label>
        <textarea
          rows={5}
          value={tagsText}
          onChange={(e) => {
            setTagsText(e.target.value);
            onChange({
              ...site,
              tags: e.target.value
                .split("\n")
                .map((s) => s.trim())
                .filter(Boolean),
            });
          }}
          className="w-full px-3 py-2 border border-(--color-border) rounded text-sm bg-(--color-bg) font-mono focus:outline-none focus:ring-2 focus:ring-(--color-accent) resize-none"
        />
      </div>

      {/* Favicon */}
      <div>
        <label className="block text-sm font-medium mb-1">Favicon</label>
        <div className="flex gap-3 items-center">
          {site.favicon ? (
            <img
              src={site.favicon}
              alt="favicon"
              className="w-8 h-8 object-contain rounded border border-(--color-border)"
            />
          ) : (
            <div className="w-8 h-8 rounded border border-(--color-border) flex items-center justify-center text-xs text-(--color-muted)">
              ?
            </div>
          )}
          <button
            type="button"
            onClick={() => setMediaPicker("favicon")}
            className="px-3 py-1.5 text-sm border border-(--color-border) rounded hover:bg-(--color-bg-surface)"
          >
            {site.favicon ? "Change" : "Pick image"}
          </button>
          {site.favicon && (
            <button
              type="button"
              onClick={() => onChange({ ...site, favicon: "" })}
              className="text-xs text-(--color-destructive)"
            >
              Remove
            </button>
          )}
        </div>
      </div>

      {/* Logo */}
      <div>
        <label className="block text-sm font-medium mb-1">
          Header logo{" "}
          <span className="text-(--color-muted) font-normal text-xs">
            (replaces site name in nav)
          </span>
        </label>
        <div className="flex gap-3 items-center">
          {site.logo ? (
            <img
              src={site.logo}
              alt="logo"
              className="h-10 max-w-40 object-contain rounded border border-(--color-border) p-1"
            />
          ) : (
            <div className="h-10 w-20 rounded border border-(--color-border) flex items-center justify-center text-xs text-(--color-muted)">
              none
            </div>
          )}
          <button
            type="button"
            onClick={() => setMediaPicker("logo")}
            className="px-3 py-1.5 text-sm border border-(--color-border) rounded hover:bg-(--color-bg-surface)"
          >
            {site.logo ? "Change" : "Pick image"}
          </button>
          {site.logo && (
            <button
              type="button"
              onClick={() => onChange({ ...site, logo: "" })}
              className="text-xs text-(--color-destructive)"
            >
              Remove
            </button>
          )}
        </div>
      </div>

      {mediaPicker && (
        <MediaPickerModal
          onSelect={(file) => {
            onChange({ ...site, [mediaPicker]: `/uploads/${file.filename}` });
            setMediaPicker(null);
          }}
          onClose={() => setMediaPicker(null)}
        />
      )}
    </div>
  );
}

// ── Shop tab ──────────────────────────────────────────────────────────────────

function ShopTab({
  shop,
  onChange,
}: {
  shop: ShopSettings;
  onChange: (s: ShopSettings) => void;
}) {
  // The shop service is a deployment setting (COMMERCE_ENABLED), not a
  // switch here; without it, "Sell online" can't be turned on.
  const { data: shopConfig } = useShopConfig();
  const commerce = !!shopConfig?.commerce;
  const sellingAvailable = commerce && shop.catalog_enabled;
  const inputClass =
    "w-full px-3 py-2 border rounded text-sm bg-(--color-bg) focus:outline-none focus:ring-2 focus:ring-(--color-accent)";

  return (
    <div className="space-y-6">
      <p className="text-sm text-(--color-muted)">
        Show products on your site and, with Sell online, let visitors order
        them. Changes take effect after saving and rebuilding.
      </p>

      <div className="space-y-4">
        <label className="flex items-start gap-3 cursor-pointer">
          <input
            type="checkbox"
            checked={shop.catalog_enabled}
            onChange={(e) =>
              onChange({ ...shop, catalog_enabled: e.target.checked })
            }
            className="mt-0.5 h-4 w-4 rounded border-(--color-border) accent-(--color-accent)"
          />
          <span>
            <span className="block text-sm font-medium">
              Enable product catalog
            </span>
            <span className="block text-xs text-(--color-muted)">
              Adds product pages and the Products and Product Layout pages
              here.
            </span>
          </span>
        </label>

        <label
          className={`flex items-start gap-3 ${
            sellingAvailable ? "cursor-pointer" : "opacity-60"
          }`}
        >
          <input
            type="checkbox"
            checked={sellingAvailable && !!shop.selling_enabled}
            disabled={!sellingAvailable}
            onChange={(e) =>
              onChange({ ...shop, selling_enabled: e.target.checked })
            }
            className="mt-0.5 h-4 w-4 rounded border-(--color-border) accent-(--color-accent)"
          />
          <span>
            <span className="block text-sm font-medium">Sell online</span>
            <span className="block text-xs text-(--color-muted)">
              {!commerce
                ? "Needs the shop service, which this server doesn't run (COMMERCE_ENABLED)."
                : !shop.catalog_enabled
                  ? "Needs the product catalog."
                  : "Adds Add to cart, the cart, checkout and order pages, and the Orders and Shop settings pages here. Turned off, existing orders stay in Orders."}
            </span>
          </span>
        </label>
      </div>

      <div className="grid grid-cols-2 gap-3 max-w-xl">
        <div>
          <label className="block text-sm font-medium mb-1">Currency</label>
          <input
            type="text"
            maxLength={3}
            value={shop.currency}
            onChange={(e) =>
              onChange({
                ...shop,
                currency: e.target.value.toUpperCase().replace(/[^A-Z]/g, ""),
              })
            }
            placeholder="MKD"
            aria-invalid={!isValidCurrency(shop.currency)}
            className={`${inputClass} font-mono ${
              isValidCurrency(shop.currency)
                ? "border-(--color-border)"
                : "border-(--color-destructive)"
            }`}
          />
          {!isValidCurrency(shop.currency) && (
            <p className="mt-1 text-xs text-(--color-destructive)">
              Enter a 3-letter ISO code, e.g. MKD or EUR.
            </p>
          )}
        </div>
        <div>
          <label className="block text-sm font-medium mb-1">
            Default VAT rate
          </label>
          <select
            value={shop.default_vat_rate_bp}
            onChange={(e) =>
              onChange({ ...shop, default_vat_rate_bp: Number(e.target.value) })
            }
            className={`${inputClass} border-(--color-border)`}
          >
            {VAT_OPTIONS.map((o) => (
              <option key={o.bp} value={o.bp}>
                {o.label}
              </option>
            ))}
          </select>
        </div>
      </div>
    </div>
  );
}

// ── Link list editor (used for nav + footer) ──────────────────────────────────

const BUILTIN_OPTIONS = [
  { label: "Home", url: "/" },
  { label: "Articles", url: "/articles/" },
  { label: "Contact", url: "/contact/" },
  { label: "Unsubscribe", url: "/unsubscribe/" },
];

/** The shop's pages; offered while the catalog is on. */
const CATALOG_OPTIONS = [
  { label: "Products", url: "/products/" },
  { label: "Search", url: "/search/" },
  { label: "On sale", url: "/search/?sale=1" },
];

function LinkTargetFields({
  link,
  onUpdate,
  pages,
  defaultLang,
  sizeClass,
}: {
  link: NavLink;
  onUpdate: (patch: Partial<NavLink>) => void;
  pages: import("../../api/types").Page[];
  defaultLang: string;
  sizeClass: string;
}) {
  const { data: settings } = useQuery({
    queryKey: ["admin", "settings"],
    queryFn: adminApi.getSettings,
  });
  // Keep the shop's pages listed for a link that already points at one.
  const builtinOptions =
    settings?.shop?.catalog_enabled ||
    CATALOG_OPTIONS.some((o) => o.url === link.url)
      ? [...BUILTIN_OPTIONS, ...CATALOG_OPTIONS]
      : BUILTIN_OPTIONS;
  return (
    <>
      <select
        value={link.type}
        onChange={(e) => {
          const type = e.target.value as NavLink["type"];
          if (type === "builtin")
            onUpdate({ type, url: "/", label: "Home", page_id: undefined });
          else if (type === "page")
            onUpdate({ type, page_id: pages[0]?.id, url: "", label: "" });
          else if (type === "group")
            onUpdate({ type, url: "", page_id: undefined });
          else
            onUpdate({ type, url: "https://", label: "", page_id: undefined });
        }}
        className={`${sizeClass} px-2 py-1.5 border border-(--color-border) rounded text-sm bg-(--color-bg)`}
      >
        <option value="builtin">Built-in page</option>
        <option value="page">Custom page</option>
        <option value="external">URL or link</option>
        <option value="group">Group (label only)</option>
      </select>

      {link.type === "builtin" && (
        <select
          value={link.url}
          onChange={(e) => {
            const opt = builtinOptions.find((o) => o.url === e.target.value);
            onUpdate({ url: e.target.value, label: opt?.label ?? link.label });
          }}
          className={`${sizeClass} px-2 py-1.5 border border-(--color-border) rounded text-sm bg-(--color-bg)`}
        >
          {builtinOptions.map((o) => (
            <option key={o.url} value={o.url}>
              {o.label}
            </option>
          ))}
        </select>
      )}
      {link.type === "page" && (
        <select
          value={link.page_id ?? ""}
          onChange={(e) => {
            const p = pages.find((pg) => pg.id === Number(e.target.value));
            const slug =
              p?.translations.find((t) => t.lang_code === defaultLang)?.slug ??
              p?.translations[0]?.slug ??
              "";
            const title =
              p?.translations.find((t) => t.lang_code === defaultLang)?.title ??
              p?.translations[0]?.title ??
              "";
            onUpdate({
              page_id: Number(e.target.value),
              url: `/${slug}/`,
              label: link.label || title,
            });
          }}
          className={`${sizeClass} px-2 py-1.5 border border-(--color-border) rounded text-sm bg-(--color-bg)`}
        >
          <option value="">— pick a page —</option>
          {pages.map((p) => {
            const title =
              p.translations.find((t) => t.lang_code === defaultLang)?.title ??
              p.translations[0]?.title ??
              `Page ${p.id}`;
            return (
              <option key={p.id} value={p.id}>
                {title}
              </option>
            );
          })}
        </select>
      )}
      {link.type === "external" && (
        // A URL (opens in a new tab), or a picked article, product, page or
        // file: a reference (folio:article/7) opens in the same tab, in the
        // visitor's language.
        <LinkField
          value={link.url}
          onChange={(url) => onUpdate({ url })}
          placeholder="https://… or pick"
          className={sizeClass}
          inputClassName="w-full min-w-0 px-2 py-1.5 border border-(--color-border) rounded text-sm bg-(--color-bg)"
          aria-label="Link"
        />
      )}
    </>
  );
}

// ── Portalled language-label popover ─────────────────────────────────────────

function LangLabelPopover({
  anchorRef,
  open,
  onClose,
  langs,
  defaultLang,
  value,
  labels,
  onChange,
}: {
  anchorRef: React.RefObject<HTMLButtonElement | null>;
  open: boolean;
  onClose: () => void;
  langs: Language[];
  defaultLang: string;
  value: string;
  labels: Record<string, string> | undefined;
  onChange: (langCode: string, val: string) => void;
}) {
  const [rect, setRect] = useState<DOMRect | null>(null);

  useEffect(() => {
    if (open && anchorRef.current) {
      setRect(anchorRef.current.getBoundingClientRect());
    }
  }, [open, anchorRef]);

  if (!open || !rect) return null;

  const sortedLangs = [
    ...langs.filter((l) => l.code === defaultLang),
    ...langs.filter((l) => l.code !== defaultLang),
  ];

  return createPortal(
    <>
      <div className="fixed inset-0 z-40" onClick={onClose} />
      <div
        className="fixed z-50 min-w-56 bg-(--color-bg) border border-(--color-border) rounded-lg shadow-lg p-3 space-y-2"
        style={{ top: rect.bottom + 6, right: window.innerWidth - rect.right }}
      >
        {sortedLangs.map((l) => {
          const isDefault = l.code === defaultLang;
          const val = isDefault ? value : (labels?.[l.code] ?? "");
          return (
            <div key={l.code} className="flex items-center gap-2">
              <span className="font-mono text-xs font-semibold uppercase w-8 shrink-0 text-(--color-muted)">
                {l.code}
              </span>
              <input
                type="text"
                placeholder={isDefault ? "Default label" : value || "Label"}
                value={val}
                onChange={(e) => onChange(l.code, e.target.value)}
                className="flex-1 px-2 py-1 border border-(--color-border) rounded text-sm bg-(--color-bg) focus:border-(--color-accent) outline-none"
                autoFocus={isDefault}
              />
            </div>
          );
        })}
      </div>
    </>,
    document.body,
  );
}

function LabelWithTranslations({
  value,
  labels,
  langs,
  defaultLang,
  placeholder,
  showCount,
  onLabelChange,
  onLabelsChange,
}: {
  value: string;
  labels: Record<string, string> | undefined;
  langs: Language[];
  defaultLang: string;
  placeholder?: string;
  showCount?: boolean;
  onLabelChange: (val: string) => void;
  onLabelsChange: (labels: Record<string, string>) => void;
}) {
  const [open, setOpen] = useState(false);
  const btnRef = useRef<HTMLButtonElement>(null);
  const filledLangs =
    (value ? 1 : 0) +
    langs.filter((l) => l.code !== defaultLang && labels?.[l.code]).length;

  return (
    <div className="relative flex gap-1 items-center flex-1 min-w-24">
      <input
        type="text"
        placeholder={placeholder ?? "Label"}
        value={value}
        onChange={(e) => onLabelChange(e.target.value)}
        className="flex-1 min-w-0 px-2 py-1.5 border border-(--color-border) rounded text-sm bg-(--color-bg)"
      />
      {langs.length > 1 && (
        <>
          <button
            ref={btnRef}
            onClick={() => setOpen((o) => !o)}
            title="Per-language labels"
            className={`flex items-center gap-1 px-2 py-1.5 rounded border text-xs shrink-0 transition-colors ${
              open
                ? "border-(--color-accent) bg-(--color-bg-surface) text-(--color-accent)"
                : "border-(--color-border) bg-(--color-bg) text-(--color-muted) hover:text-(--color-text)"
            }`}
          >
            <span>🌐</span>
            {showCount && (
              <span>
                {filledLangs}/{langs.length}
              </span>
            )}
          </button>
          <LangLabelPopover
            anchorRef={btnRef}
            open={open}
            onClose={() => setOpen(false)}
            langs={langs}
            defaultLang={defaultLang}
            value={value}
            labels={labels}
            onChange={(code, val) => {
              if (code === defaultLang) onLabelChange(val);
              else onLabelsChange({ ...(labels ?? {}), [code]: val });
            }}
          />
        </>
      )}
    </div>
  );
}

function ChildRow({
  child,
  idx,
  total,
  onUpdate,
  onRemove,
  onMoveUp,
  onMoveDown,
  pages,
  defaultLang,
  langs,
}: {
  child: NavLink;
  idx: number;
  total: number;
  onUpdate: (patch: Partial<NavLink>) => void;
  onRemove: () => void;
  onMoveUp: () => void;
  onMoveDown: () => void;
  pages: import("../../api/types").Page[];
  defaultLang: string;
  langs: Language[];
}) {
  if (child.type === "divider") {
    return (
      <div className="flex items-center gap-2">
        <div className="flex flex-col gap-0.5 shrink-0">
          <button
            onClick={onMoveUp}
            disabled={idx === 0}
            className="text-xs text-(--color-muted) disabled:opacity-30 hover:text-(--color-text)"
            title="Move up"
          >
            ▲
          </button>
          <button
            onClick={onMoveDown}
            disabled={idx === total - 1}
            className="text-xs text-(--color-muted) disabled:opacity-30 hover:text-(--color-text)"
            title="Move down"
          >
            ▼
          </button>
        </div>
        <div className="flex-1 flex items-center gap-2">
          <div className="flex-1 border-t border-dashed border-(--color-border)" />
          <span className="text-xs text-(--color-muted) italic px-1 shrink-0">
            Divider
          </span>
          <div className="flex-1 border-t border-dashed border-(--color-border)" />
        </div>
        <button
          onClick={onRemove}
          className="text-(--color-destructive) text-sm hover:opacity-70 shrink-0"
          title="Remove"
        >
          ✕
        </button>
      </div>
    );
  }

  return (
    <div className="flex gap-2 items-center flex-wrap">
      <div className="flex flex-col gap-0.5 shrink-0">
        <button
          onClick={onMoveUp}
          disabled={idx === 0}
          className="text-xs text-(--color-muted) disabled:opacity-30 hover:text-(--color-text)"
          title="Move up"
        >
          ▲
        </button>
        <button
          onClick={onMoveDown}
          disabled={idx === total - 1}
          className="text-xs text-(--color-muted) disabled:opacity-30 hover:text-(--color-text)"
          title="Move down"
        >
          ▼
        </button>
      </div>
      <LinkTargetFields
        link={child}
        onUpdate={onUpdate}
        pages={pages}
        defaultLang={defaultLang}
        sizeClass="shrink-0"
      />
      <LabelWithTranslations
        value={child.label}
        labels={child.labels}
        langs={langs}
        defaultLang={defaultLang}
        onLabelChange={(val) => onUpdate({ label: val })}
        onLabelsChange={(labels) => onUpdate({ labels })}
      />
      <button
        onClick={onRemove}
        className="text-(--color-destructive) text-sm hover:opacity-70 shrink-0"
        title="Remove"
      >
        ✕
      </button>
    </div>
  );
}

function LinksTab({
  label,
  links,
  onChange,
  pages,
  defaultLang,
  langs,
}: {
  label: string;
  links: NavLink[];
  onChange: (l: NavLink[]) => void;
  pages: import("../../api/types").Page[];
  defaultLang: string;
  langs: Language[];
}) {
  const [openDropdowns, setOpenDropdowns] = useState<Set<number>>(new Set());

  function addLink() {
    onChange([
      ...links,
      { type: "builtin", label: "", url: "/", order: links.length },
    ]);
  }

  function removeLink(idx: number) {
    onChange(
      links.filter((_, i) => i !== idx).map((l, i) => ({ ...l, order: i })),
    );
  }

  function moveUp(idx: number) {
    if (idx === 0) return;
    const next = [...links];
    [next[idx - 1], next[idx]] = [next[idx], next[idx - 1]];
    onChange(next.map((l, i) => ({ ...l, order: i })));
  }

  function moveDown(idx: number) {
    if (idx === links.length - 1) return;
    const next = [...links];
    [next[idx], next[idx + 1]] = [next[idx + 1], next[idx]];
    onChange(next.map((l, i) => ({ ...l, order: i })));
  }

  function updateLink(idx: number, patch: Partial<NavLink>) {
    onChange(links.map((l, i) => (i === idx ? { ...l, ...patch } : l)));
  }

  function enableDropdown(idx: number) {
    updateLink(idx, { children: [] });
    setOpenDropdowns((s) => new Set(s).add(idx));
  }

  function toggleDropdownOpen(idx: number) {
    setOpenDropdowns((s) => {
      const next = new Set(s);
      if (next.has(idx)) next.delete(idx);
      else next.add(idx);
      return next;
    });
  }

  function addChild(linkIdx: number, type: "link" | "divider") {
    const children = links[linkIdx].children ?? [];
    const child: NavLink =
      type === "divider"
        ? { type: "divider", label: "", url: "", order: children.length }
        : { type: "builtin", label: "Home", url: "/", order: children.length };
    updateLink(linkIdx, { children: [...children, child] });
  }

  function removeChild(linkIdx: number, childIdx: number) {
    const children = (links[linkIdx].children ?? [])
      .filter((_, i) => i !== childIdx)
      .map((c, i) => ({ ...c, order: i }));
    updateLink(linkIdx, { children });
  }

  function updateChild(
    linkIdx: number,
    childIdx: number,
    patch: Partial<NavLink>,
  ) {
    const children = (links[linkIdx].children ?? []).map((c, i) =>
      i === childIdx ? { ...c, ...patch } : c,
    );
    updateLink(linkIdx, { children });
  }

  function moveChildUp(linkIdx: number, childIdx: number) {
    if (childIdx === 0) return;
    const children = [...(links[linkIdx].children ?? [])];
    [children[childIdx - 1], children[childIdx]] = [
      children[childIdx],
      children[childIdx - 1],
    ];
    updateLink(linkIdx, {
      children: children.map((c, i) => ({ ...c, order: i })),
    });
  }

  function moveChildDown(linkIdx: number, childIdx: number) {
    const children = links[linkIdx].children ?? [];
    if (childIdx === children.length - 1) return;
    const next = [...children];
    [next[childIdx], next[childIdx + 1]] = [next[childIdx + 1], next[childIdx]];
    updateLink(linkIdx, { children: next.map((c, i) => ({ ...c, order: i })) });
  }

  return (
    <div className="space-y-3">
      <p className="text-sm text-(--color-muted)">{label}</p>
      <p className="text-xs text-(--color-muted)">
        Use ▲▼ to reorder · 🌐 for per-language labels · circle+ to add a
        dropdown with nested links and dividers.
      </p>

      {links.map((link, idx) => {
        const hasChildren = link.children !== undefined;
        const isDropdownOpen = hasChildren && openDropdowns.has(idx);

        return (
          <div
            key={idx}
            className="rounded-lg border border-(--color-border) bg-(--color-bg-surface) overflow-hidden"
          >
            {/* Top-level row */}
            <div className="flex gap-2 items-start p-3">
              {/* Reorder */}
              <div className="flex flex-col gap-1 pt-1 shrink-0">
                <button
                  onClick={() => moveUp(idx)}
                  disabled={idx === 0}
                  className="text-xs text-(--color-muted) disabled:opacity-30 hover:text-(--color-text)"
                  title="Move up"
                >
                  ▲
                </button>
                <button
                  onClick={() => moveDown(idx)}
                  disabled={idx === links.length - 1}
                  className="text-xs text-(--color-muted) disabled:opacity-30 hover:text-(--color-text)"
                  title="Move down"
                >
                  ▼
                </button>
              </div>

              {/* Type + target + label */}
              <div className="flex-1 grid grid-cols-1 sm:grid-cols-3 gap-2">
                <LinkTargetFields
                  link={link}
                  onUpdate={(patch) => updateLink(idx, patch)}
                  pages={pages}
                  defaultLang={defaultLang}
                  sizeClass=""
                />

                {/* Label + translations popover */}
                <LabelWithTranslations
                  value={link.label}
                  labels={link.labels}
                  langs={langs}
                  defaultLang={defaultLang}
                  placeholder={hasChildren ? "Dropdown label" : "Label"}
                  showCount
                  onLabelChange={(val) => updateLink(idx, { label: val })}
                  onLabelsChange={(labels) => updateLink(idx, { labels })}
                />
              </div>

              {/* Actions */}
              <div className="flex items-center gap-2 pt-1 shrink-0">
                <button
                  onClick={() =>
                    hasChildren ? toggleDropdownOpen(idx) : enableDropdown(idx)
                  }
                  title={
                    isDropdownOpen
                      ? "Collapse dropdown"
                      : hasChildren
                        ? "Expand dropdown"
                        : "Turn into dropdown"
                  }
                  className="p-1.5 rounded border transition-colors border-(--color-accent) text-(--color-accent) bg-(--color-accent)/10 hover:bg-(--color-accent)/20"
                >
                  {isDropdownOpen ? (
                    <svg
                      className="w-4 h-4"
                      fill="none"
                      viewBox="0 0 24 24"
                      stroke="currentColor"
                      stroke-width="2"
                    >
                      <circle cx="12" cy="12" r="9" />
                      <path stroke-linecap="round" d="M8 12h8" />
                    </svg>
                  ) : (
                    <svg
                      className="w-4 h-4"
                      fill="none"
                      viewBox="0 0 24 24"
                      stroke="currentColor"
                      stroke-width="2"
                    >
                      <circle cx="12" cy="12" r="9" />
                      <path stroke-linecap="round" d="M12 8v8M8 12h8" />
                    </svg>
                  )}
                </button>
                <button
                  onClick={() => removeLink(idx)}
                  className="text-(--color-destructive) text-sm hover:opacity-70"
                  title="Remove"
                >
                  ✕
                </button>
              </div>
            </div>

            {/* Children panel */}
            {isDropdownOpen && (
              <div className="border-t border-(--color-border) bg-(--color-bg) px-4 py-3 space-y-2">
                <p className="text-xs font-medium text-(--color-muted)">
                  Dropdown items
                  {link.children!.length === 0 && (
                    <span className="italic font-normal">
                      {" "}
                      — add items below
                    </span>
                  )}
                </p>
                {link.children!.map((child, childIdx) => (
                  <ChildRow
                    key={childIdx}
                    child={child}
                    idx={childIdx}
                    total={link.children!.length}
                    onUpdate={(patch) => updateChild(idx, childIdx, patch)}
                    onRemove={() => removeChild(idx, childIdx)}
                    onMoveUp={() => moveChildUp(idx, childIdx)}
                    onMoveDown={() => moveChildDown(idx, childIdx)}
                    pages={pages}
                    defaultLang={defaultLang}
                    langs={langs}
                  />
                ))}
                <div className="flex gap-3 pt-1">
                  <button
                    onClick={() => addChild(idx, "link")}
                    className="text-xs text-(--color-accent) hover:underline"
                  >
                    + Child link
                  </button>
                  <button
                    onClick={() => addChild(idx, "divider")}
                    className="text-xs text-(--color-muted) hover:text-(--color-text) hover:underline"
                  >
                    + Divider
                  </button>
                </div>
              </div>
            )}
          </div>
        );
      })}

      <button
        onClick={addLink}
        className="text-sm text-(--color-accent) hover:underline"
      >
        + Add link
      </button>
    </div>
  );
}

// ── Footer & Social tab ───────────────────────────────────────────────────────

function FooterSocialTab({
  footerLinks,
  socialLinks,
  onFooterChange,
  onSocialChange,
  pages,
  defaultLang,
  langs,
}: {
  footerLinks: NavLink[];
  socialLinks: SocialLink[];
  onFooterChange: (l: NavLink[]) => void;
  onSocialChange: (l: SocialLink[]) => void;
  pages: import("../../api/types").Page[];
  defaultLang: string;
  langs: Language[];
}) {
  function addSocial() {
    onSocialChange([...socialLinks, { platform: "twitter", url: "" }]);
  }
  function removeSocial(idx: number) {
    onSocialChange(socialLinks.filter((_, i) => i !== idx));
  }
  function updateSocial(idx: number, patch: Partial<SocialLink>) {
    onSocialChange(
      socialLinks.map((l, i) => (i === idx ? { ...l, ...patch } : l)),
    );
  }

  return (
    <div className="space-y-8">
      <p className="text-sm text-(--color-muted)">
        Manage links shown in the site footer and your social media profile
        links. Footer links support the same per-language labels as navigation
        links.
      </p>
      <div>
        <h2 className="font-semibold mb-3">Footer links</h2>
        <LinksTab
          label="Links shown in the footer"
          links={footerLinks}
          onChange={onFooterChange}
          pages={pages}
          defaultLang={defaultLang}
          langs={langs}
        />
      </div>

      <div>
        <h2 className="font-semibold mb-3">Social links</h2>
        <div className="space-y-2">
          {socialLinks.map((s, idx) => (
            <div key={idx} className="flex gap-2 items-center">
              <input
                type="text"
                placeholder="Platform (twitter, linkedin, github, …)"
                value={s.platform}
                onChange={(e) =>
                  updateSocial(idx, { platform: e.target.value })
                }
                className="w-40 px-2 py-1.5 border border-(--color-border) rounded text-sm bg-(--color-bg)"
              />
              <input
                type="url"
                placeholder="https://…"
                value={s.url}
                onChange={(e) => updateSocial(idx, { url: e.target.value })}
                className="flex-1 px-2 py-1.5 border border-(--color-border) rounded text-sm bg-(--color-bg)"
              />
              <button
                onClick={() => removeSocial(idx)}
                className="text-(--color-destructive) text-sm hover:opacity-70"
              >
                ✕
              </button>
            </div>
          ))}
          <button
            onClick={addSocial}
            className="text-sm text-(--color-accent) hover:underline"
          >
            + Add social link
          </button>
        </div>
      </div>
    </div>
  );
}

// ── Theme tab ─────────────────────────────────────────────────────────────────

function ThemeTab({
  theme,
  onChange,
}: {
  theme: ThemeSettings;
  onChange: (t: ThemeSettings) => void;
}) {
  function setColor(key: string, value: string) {
    onChange({ ...theme, colors: { ...theme.colors, [key]: value } });
  }

  // Live preview: update the global #folio-theme tag so the whole admin reflects changes
  useEffect(() => {
    applyThemeToDocument(theme);
  }, [theme]);

  return (
    <div className="space-y-6">
      <p className="text-sm text-(--color-muted)">
        Customise your site's visual appearance. Picking a preset instantly
        applies a curated set of colours, fonts and border radii — you can then
        fine-tune individual values below. Changes are previewed live in the
        admin UI.
      </p>
      {/* Preset selector */}
      <div>
        <label className="block text-sm font-medium mb-1">Preset</label>
        <select
          value={theme.preset}
          onChange={(e) => {
            const preset = e.target.value;
            const presetData = PRESET_DATA[preset];
            if (presetData) {
              onChange(presetData);
            } else {
              onChange({ ...theme, preset });
            }
          }}
          className="px-3 py-2 border border-(--color-border) rounded text-sm bg-(--color-bg)"
        >
          {PRESETS.map((p) => (
            <option key={p} value={p}>
              {p}
            </option>
          ))}
        </select>
        <p className="text-xs text-(--color-muted) mt-1">
          Selecting a preset replaces all colours, fonts, and radius below.
        </p>
      </div>

      {/* Colour pickers */}
      <div>
        <h2 className="font-semibold mb-3">Colours</h2>
        <div className="grid grid-cols-2 sm:grid-cols-3 gap-4">
          {Object.entries(theme.colors).map(([key, value]) => (
            <div key={key} className="flex items-center gap-2">
              <input
                type="color"
                value={value}
                onChange={(e) => setColor(key, e.target.value)}
                className="w-9 h-9 rounded cursor-pointer border border-(--color-border) p-0.5 bg-(--color-bg)"
                title={key}
              />
              <div>
                <div className="text-xs font-medium leading-tight">
                  {COLOR_LABELS[key] ?? key}
                </div>
                <div className="text-xs text-(--color-muted) font-mono leading-tight">
                  {value}
                </div>
              </div>
            </div>
          ))}
        </div>
      </div>

      {/* Fonts */}
      <div>
        <h2 className="font-semibold mb-3">Fonts</h2>
        <div className="grid grid-cols-2 gap-4">
          <FontPicker
            label="Body font"
            value={theme.fonts.body}
            fontUrl={theme.fonts.body_url}
            onChange={(name, url) =>
              onChange({
                ...theme,
                fonts: { ...theme.fonts, body: name, body_url: url },
              })
            }
          />
          <FontPicker
            label="Heading font"
            value={theme.fonts.heading ?? theme.fonts.body}
            fontUrl={theme.fonts.heading_url}
            onChange={(name, url) =>
              onChange({
                ...theme,
                fonts: { ...theme.fonts, heading: name, heading_url: url },
              })
            }
          />
          <div className="col-span-2">
            <label className="block text-xs font-medium mb-1">
              Fallback stack{" "}
              <span className="font-normal text-(--color-muted)">
                (CSS font stack used when the above fonts are unavailable)
              </span>
            </label>
            <input
              type="text"
              value={theme.fonts.fallback}
              onChange={(e) =>
                onChange({
                  ...theme,
                  fonts: { ...theme.fonts, fallback: e.target.value },
                })
              }
              className="w-full px-2 py-1.5 border border-(--color-border) rounded text-sm bg-(--color-bg) font-mono"
            />
          </div>
        </div>
      </div>

      {/* Border radius */}
      <div>
        <h2 className="font-semibold mb-3">Border radius</h2>
        <div className="grid grid-cols-3 gap-4">
          {(["button", "card", "input"] as const).map((key) => (
            <div key={key}>
              <label className="block text-xs font-medium mb-1 capitalize">
                {key}
              </label>
              <input
                type="text"
                value={theme.radius[key]}
                onChange={(e) =>
                  onChange({
                    ...theme,
                    radius: { ...theme.radius, [key]: e.target.value },
                  })
                }
                className="w-full px-2 py-1.5 border border-(--color-border) rounded text-sm bg-(--color-bg) font-mono"
              />
            </div>
          ))}
        </div>
      </div>
    </div>
  );
}

// ── Languages tab ─────────────────────────────────────────────────────────────

function LanguagesTab({
  langs,
  onChange,
}: {
  langs: Language[];
  onChange: (langs: Language[]) => void;
}) {
  const [newCode, setNewCode] = useState("");
  const [newLabel, setNewLabel] = useState("");
  const [newDir, setNewDir] = useState<"ltr" | "rtl">("ltr");
  const [addError, setAddError] = useState("");

  function setDefault(code: string) {
    onChange(langs.map((l) => ({ ...l, default: l.code === code })));
  }

  function remove(code: string) {
    if (langs.length <= 1) return; // must keep at least one
    const next = langs.filter((l) => l.code !== code);
    // If the removed lang was default, promote the first remaining one
    if (!next.some((l) => l.default)) next[0].default = true;
    onChange(next);
  }

  function addLanguage() {
    setAddError("");
    const code = newCode.trim().toLowerCase();
    const label = newLabel.trim();
    if (!code) {
      setAddError("Code is required.");
      return;
    }
    if (!label) {
      setAddError("Label is required.");
      return;
    }
    if (!/^[a-z]{2,8}(-[a-zA-Z0-9]{1,8})*$/.test(code)) {
      setAddError("Use a valid language code (e.g. en, fr, zh-TW).");
      return;
    }
    if (langs.some((l) => l.code === code)) {
      setAddError(`Language "${code}" already exists.`);
      return;
    }
    onChange([
      ...langs,
      { code, label, dir: newDir, default: langs.length === 0 },
    ]);
    setNewCode("");
    setNewLabel("");
    setNewDir("ltr");
  }

  return (
    <div className="space-y-6">
      <p className="text-sm text-(--color-muted)">
        Manage the languages your blog supports. The default language is used as
        the primary locale for URLs and content fallback. Changes take effect
        after saving and rebuilding.
      </p>

      {/* Existing languages */}
      <div className="space-y-2">
        {langs.map((l) => (
          <div
            key={l.code}
            className="flex items-center gap-3 px-4 py-3 rounded border border-(--color-border) bg-(--color-bg-surface)"
          >
            <span className="font-mono text-sm font-semibold w-16 shrink-0">
              {l.code}
            </span>
            <span className="flex-1 text-sm">{l.label}</span>
            <span className="text-xs text-(--color-muted) w-8">{l.dir}</span>
            {l.default ? (
              <span
                className="text-xs px-2 py-0.5 rounded-full font-medium"
                style={{ background: "var(--color-accent)", color: "#fff" }}
              >
                Default
              </span>
            ) : (
              <button
                onClick={() => setDefault(l.code)}
                className="text-xs text-(--color-accent) hover:underline"
              >
                Set default
              </button>
            )}
            <button
              onClick={() => remove(l.code)}
              disabled={langs.length <= 1}
              className="text-xs text-(--color-destructive) hover:underline disabled:opacity-30"
            >
              Remove
            </button>
          </div>
        ))}
      </div>

      {/* Add new language */}
      <div className="p-4 rounded border border-(--color-border) space-y-3">
        <h3 className="text-sm font-semibold">Add language</h3>
        <div className="grid grid-cols-3 gap-3">
          <div>
            <label className="block text-xs font-medium mb-1">Code</label>
            <input
              type="text"
              placeholder="e.g. fr"
              value={newCode}
              onChange={(e) => setNewCode(e.target.value)}
              className="w-full px-2 py-1.5 border border-(--color-border) rounded text-sm bg-(--color-bg) font-mono"
            />
          </div>
          <div>
            <label className="block text-xs font-medium mb-1">Label</label>
            <input
              type="text"
              placeholder="e.g. Français"
              value={newLabel}
              onChange={(e) => setNewLabel(e.target.value)}
              className="w-full px-2 py-1.5 border border-(--color-border) rounded text-sm bg-(--color-bg)"
            />
          </div>
          <div>
            <label className="block text-xs font-medium mb-1">Direction</label>
            <select
              value={newDir}
              onChange={(e) => setNewDir(e.target.value as "ltr" | "rtl")}
              className="w-full px-2 py-1.5 border border-(--color-border) rounded text-sm bg-(--color-bg)"
            >
              <option value="ltr">LTR</option>
              <option value="rtl">RTL</option>
            </select>
          </div>
        </div>
        {addError && (
          <p className="text-xs text-(--color-destructive)">{addError}</p>
        )}
        <button
          type="button"
          onClick={addLanguage}
          className="px-3 py-1.5 text-sm text-white rounded"
          style={{ background: "var(--color-accent)" }}
        >
          Add language
        </button>
      </div>
    </div>
  );
}

// ── Translations tab ──────────────────────────────────────────────────────────

const UI_STRING_GROUPS: {
  label: string;
  keys: { key: string; label: string }[];
}[] = [
  {
    label: "Navigation",
    keys: [{ key: "nav_menu", label: "Sub-navigation menu button (phones)" }],
  },
  {
    label: "Contact page",
    keys: [
      { key: "contact_title", label: "Page title" },
      { key: "contact_intro", label: "Intro text" },
      { key: "contact_first_name", label: "First name label" },
      { key: "contact_last_name", label: "Last name label" },
      { key: "contact_company", label: "Company label" },
      { key: "contact_email", label: "Email label" },
      { key: "contact_phone", label: "Phone label" },
      { key: "contact_message", label: "Message label" },
      { key: "contact_submit", label: "Submit button" },
      { key: "contact_success", label: "Success message" },
      { key: "contact_error", label: "Error message" },
      {
        key: "form_verification_failed",
        label: "Spam check failed (contact & newsletter forms)",
      },
    ],
  },
  {
    label: "Unsubscribe page",
    keys: [
      { key: "unsubscribe_title", label: "Page title" },
      { key: "unsubscribe_intro", label: "Intro text" },
      { key: "unsubscribe_email_placeholder", label: "Email placeholder" },
      { key: "unsubscribe_submit", label: "Submit button" },
      { key: "unsubscribe_success", label: "Success message" },
    ],
  },
  {
    label: "Articles page",
    keys: [
      { key: "articles_title", label: "Page title" },
      { key: "articles_intro", label: "Intro text" },
      { key: "articles_all_filter", label: '"All" filter button' },
      { key: "articles_no_results", label: "No tag-filter results" },
      { key: "articles_no_articles", label: "No articles published" },
    ],
  },
  {
    label: "Products",
    keys: [
      { key: "products_title", label: "Page title" },
      { key: "products_intro", label: "Intro text" },
      { key: "products_all_filter", label: '"All" filter button' },
      { key: "products_no_products", label: "No products published" },
      { key: "product_price_from", label: '"From" price prefix' },
      { key: "product_back", label: "Back to Products (link)" },
      { key: "products_view_all", label: 'Product grid: "View all" link' },
      { key: "products_none_found", label: "Product grid: no products" },
    ],
  },
  {
    label: "Product search",
    keys: [
      { key: "search_title", label: "Page title, box label" },
      { key: "search_placeholder", label: "Search box placeholder" },
      { key: "search_see_all", label: "Dropdown: see all results" },
      { key: "search_no_results", label: "No results" },
      { key: "search_count", label: "Result count ({count} = number)" },
      { key: "search_loading", label: "Loading" },
      { key: "search_all_categories", label: "Category filter: all" },
      { key: "search_sale_filter", label: "On sale filter" },
      { key: "search_sale_title", label: "Page title when listing products on sale" },
      { key: "search_more", label: "Show more results (button)" },
      { key: "search_no_js", label: "Without JavaScript" },
      { key: "search_error", label: "Index failed to load" },
    ],
  },
  {
    label: "Order emails",
    keys: [
      {
        key: "email_order_confirmed_subject",
        label: "Confirmation: subject ({number} = order number)",
      },
      { key: "email_order_confirmed_intro", label: "Confirmation: intro" },
      {
        key: "email_owner_new_order_subject",
        label: "Owner notification: subject",
      },
      { key: "email_order_shipped_subject", label: "Shipped: subject" },
      { key: "email_order_shipped_intro", label: "Shipped: intro" },
      { key: "email_order_cancelled_subject", label: "Cancelled: subject" },
      { key: "email_order_cancelled_intro", label: "Cancelled: intro" },
      { key: "email_items", label: "Items heading" },
      { key: "email_shipping", label: "Shipping row" },
      { key: "email_total", label: "Total row" },
      { key: "email_vat_included", label: "VAT included row" },
      { key: "email_shipping_address", label: "Shipping address heading" },
      { key: "email_payment_cod", label: "Cash on delivery note" },
      { key: "email_payment_bank_transfer", label: "Bank transfer note" },
      {
        key: "email_order_received_subject",
        label: "Bank transfer order received: subject ({number})",
      },
      {
        key: "email_order_received_intro",
        label: "Bank transfer order received: intro ({pay_by} = pay-by time)",
      },
      { key: "email_booking_confirmed_subject", label: "Booking paid and confirmed: subject ({number})" },
      { key: "email_order_unpaid_subject", label: "Cancelled for non-payment: subject ({number})" },
      { key: "email_order_unpaid_intro", label: "Cancelled for non-payment: intro" },
      {
        key: "email_owner_payment_review_subject",
        label: "Owner: late payment on a cancelled order, subject ({number})",
      },
      { key: "email_appointment", label: "Appointment row label" },
      { key: "email_appointment_with", label: "Appointment with person ({name})" },
      { key: "email_appointment_moved_subject", label: "Appointment moved: subject" },
      { key: "email_appointment_cancelled_subject", label: "Appointment cancelled: subject" },
    ],
  },
  {
    label: "Contact and test emails",
    keys: [
      {
        key: "email_contact_subject",
        label: "Contact message: subject ({name} = sender)",
      },
      { key: "email_contact_name", label: "Contact message: Name" },
      { key: "email_contact_email", label: "Contact message: Email" },
      { key: "email_contact_company", label: "Contact message: Company" },
      { key: "email_contact_phone", label: "Contact message: Phone" },
      { key: "email_contact_message", label: "Contact message: Message" },
      {
        key: "email_contact_confirmation_subject",
        label: "Visitor confirmation: subject ({site} = site name)",
      },
      {
        key: "email_contact_confirmation_intro",
        label: "Visitor confirmation: text",
      },
      { key: "email_test_subject", label: "Test email: subject ({site} = site name)" },
      { key: "email_test_intro", label: "Test email: text" },
      { key: "email_test_success", label: "Test email: success line" },
    ],
  },
  {
    label: "Cart",
    keys: [
      { key: "cart_title", label: "Cart title (drawer, icon label)" },
      { key: "cart_empty", label: "Empty cart" },
      { key: "cart_add", label: "Add to cart (button)" },
      { key: "cart_added", label: "Added to cart (message)" },
      { key: "cart_view", label: "View cart (link)" },
      { key: "cart_checkout", label: "Checkout (button)" },
      { key: "cart_subtotal", label: "Subtotal" },
      { key: "cart_remove", label: "Remove (line)" },
      { key: "cart_qty", label: "Quantity" },
      { key: "cart_close", label: "Close (drawer)" },
      { key: "cart_decrease", label: "Decrease quantity (− button)" },
      { key: "cart_increase", label: "Increase quantity (+ button)" },
      { key: "cart_changed", label: "Prices or availability changed" },
      { key: "cart_unavailable", label: "Line no longer available" },
      { key: "product_sold_out", label: "Sold out" },
      { key: "product_choose_options", label: "Choose all options" },
      {
        key: "shop_error_insufficient_stock",
        label: "Error: not enough stock",
      },
      { key: "shop_error_unavailable", label: "Error: item unavailable" },
      {
        key: "shop_error_invalid_quantity",
        label: "Error: invalid quantity",
      },
      { key: "shop_error_generic", label: "Error: anything else" },
      { key: "shop_error_invalid_field", label: "Error: invalid field" },
      { key: "shop_error_cart_empty", label: "Error: cart empty" },
      { key: "shop_error_no_shipping", label: "Error: no shipping to country" },
      { key: "shop_error_shop_closed", label: "Error: shop closed" },
      {
        key: "shop_error_method_unavailable",
        label: "Error: payment method unavailable",
      },
      {
        key: "shop_error_cart_changed",
        label: "Error: cart changed at checkout",
      },
    ],
  },
  {
    label: "Booking",
    keys: [
      { key: "booking_instruction", label: "Booking instruction" },
      { key: "booking_person", label: "Person label" },
      { key: "booking_person_placeholder", label: "Person placeholder" },
      { key: "booking_date", label: "Date label" },
      { key: "booking_time", label: "Time label" },
      { key: "booking_time_zone", label: "Time zone label" },
      { key: "booking_morning", label: "Morning group" },
      { key: "booking_afternoon", label: "Afternoon group" },
      { key: "booking_evening", label: "Evening group" },
      { key: "booking_price", label: "Price label" },
      { key: "booking_book", label: "Book (button)" },
      { key: "booking_prev_month", label: "Previous month (button)" },
      { key: "booking_next_month", label: "Next month (button)" },
      { key: "booking_no_times", label: "No free times" },
      { key: "booking_no_days", label: "No free days" },
      { key: "booking_loading", label: "Loading" },
      { key: "booking_slot_taken", label: "Slot taken" },
      { key: "booking_hold_expires", label: "Reservation expiry ({time})" },
      { key: "booking_hold_expired", label: "Reservation expired" },
      { key: "booking_error", label: "Booking error" },
      { key: "booking_duration", label: "Duration ({minutes})" },
      { key: "booking_with", label: "With person ({name})" },
    ],
  },
  {
    label: "Checkout",
    keys: [
      { key: "checkout_title", label: "Page title" },
      { key: "checkout_contact", label: "Contact heading" },
      { key: "checkout_name", label: "Full name" },
      { key: "checkout_email", label: "Email" },
      { key: "checkout_phone", label: "Phone" },
      { key: "checkout_address", label: "Address heading" },
      { key: "checkout_line1", label: "Address line" },
      { key: "checkout_line2", label: "Address line 2" },
      { key: "checkout_city", label: "City" },
      { key: "checkout_postal", label: "Postal code" },
      { key: "checkout_country", label: "Country" },
      { key: "checkout_note", label: "Order note" },
      { key: "checkout_shipping", label: "Shipping row" },
      { key: "checkout_free", label: "Free shipping" },
      { key: "checkout_vat_included", label: "VAT included note" },
      { key: "checkout_total", label: "Total row" },
      { key: "checkout_payment", label: "Payment heading" },
      { key: "checkout_cod", label: "Cash on delivery option" },
      { key: "checkout_bank_transfer", label: "Bank transfer option" },
      {
        key: "checkout_bank_transfer_instructions",
        label: "Bank transfer instructions (account details; also in the order received email)",
      },
      { key: "checkout_pay_card", label: "Card option" },
      { key: "checkout_place_order", label: "Place order (button)" },
    ],
  },
  {
    label: "Order page",
    keys: [
      { key: "order_title", label: "Order page title" },
      {
        key: "order_thanks",
        label: "Thank-you message ({number} = order number)",
      },
      { key: "order_not_found", label: "Order not found" },
      { key: "order_awaiting_payment", label: "Awaiting payment (unpaid card order)" },
      { key: "order_pay_now", label: "Pay now (button)" },
      { key: "order_payment_failed", label: "Card payment failed" },
      { key: "order_payment_pending", label: "Card payment being confirmed" },
      { key: "order_pay_by", label: "Pay-by time of an unpaid bank transfer ({time}: date, time and zone)" },
      {
        key: "order_status_awaiting_fulfillment",
        label: "Status: awaiting fulfillment",
      },
      { key: "order_status_shipped", label: "Status: shipped" },
      { key: "order_status_completed", label: "Status: completed" },
      { key: "order_status_cancelled", label: "Status: cancelled" },
      { key: "order_status_refunded", label: "Status: refunded" },
    ],
  },
  {
    label: "Article page",
    keys: [
      { key: "article_home", label: "Breadcrumb: Home" },
      { key: "article_read_more", label: "Read more (card link)" },
      { key: "article_back", label: "Back to Articles (link)" },
      { key: "article_updated", label: "Updated date label" },
      { key: "reading_time_suffix", label: "Reading time suffix" },
    ],
  },
];

function TranslationsTab({
  langs,
  strings,
  onChange,
}: {
  langs: Language[];
  strings: Record<string, Record<string, string>>;
  onChange: (s: Record<string, Record<string, string>>) => void;
}) {
  const langCodes = langs.map((l) => l.code);
  const defaultLang =
    langs.find((l) => l.default)?.code ?? langCodes[0] ?? "en";
  const [activeLang, setActiveLang] = useState(defaultLang);

  // Ensure activeLang is valid when langs change
  const currentLang = langCodes.includes(activeLang)
    ? activeLang
    : (langCodes[0] ?? "en");

  function set(key: string, value: string) {
    onChange({
      ...strings,
      [currentLang]: { ...(strings[currentLang] ?? {}), [key]: value },
    });
  }

  // Each placeholder shows what the site uses for a blank field: the default
  // language's text, then English (as in site/src/_data/i18n.js). English
  // itself never falls back, so it shows its own text.
  function fallback(key: string): string {
    const en = strings["en"]?.[key] ?? "";
    if (currentLang === "en" || currentLang === defaultLang) return en;
    return strings[defaultLang]?.[key] || en;
  }
  const defaultLabel =
    langs.find((l) => l.code === defaultLang)?.label ?? defaultLang;

  return (
    <div className="space-y-6">
      <p className="text-sm text-(--color-muted)">
        Translate the built-in page labels, buttons, and messages for each
        language. A blank field uses the default language ({defaultLabel})
        text, shown greyed out, and English when that is blank too.
      </p>

      {/* Language tabs */}
      {langCodes.length > 1 && (
        <div className="flex gap-1 border-b border-(--color-border)">
          {langs.map((l) => (
            <button
              key={l.code}
              onClick={() => setActiveLang(l.code)}
              className={`px-4 py-2 text-sm font-medium rounded-t border-b-2 -mb-px transition-colors ${
                currentLang === l.code
                  ? "border-(--color-accent) text-(--color-accent)"
                  : "border-transparent text-(--color-muted) hover:text-(--color-text)"
              }`}
            >
              {l.label}
            </button>
          ))}
        </div>
      )}

      {/* String groups */}
      {UI_STRING_GROUPS.map((group) => (
        <div key={group.label}>
          <h3
            className="text-sm font-semibold mb-3 pb-1"
            style={{ borderBottom: "1px solid var(--color-border)" }}
          >
            {group.label}
          </h3>
          <div className="space-y-3">
            {group.keys.map(({ key, label }) => (
              <div key={key} className="grid grid-cols-3 gap-3 items-center">
                <label className="text-sm text-(--color-muted) col-span-1">
                  {label}
                </label>
                <input
                  type="text"
                  value={strings[currentLang]?.[key] ?? ""}
                  placeholder={fallback(key)}
                  onChange={(e) => set(key, e.target.value)}
                  className="col-span-2 px-3 py-2 border border-(--color-border) rounded text-sm bg-(--color-bg) focus:outline-none focus:ring-2 focus:ring-(--color-accent)"
                />
              </div>
            ))}
          </div>
        </div>
      ))}
    </div>
  );
}

// ── Email tab ─────────────────────────────────────────────────────────────────

function EmailTab({
  emailStatus,
  site,
  onChange,
  savedContactEmail,
}: {
  emailStatus: AllSettings["email_status"];
  site: NonNullable<AllSettings["site"]>;
  onChange: (s: NonNullable<AllSettings["site"]>) => void;
  savedContactEmail: string;
}) {
  const [result, setResult] = useState<{ ok: boolean; message: string } | null>(
    null,
  );
  const [sending, setSending] = useState(false);

  const providerConfigured = emailStatus?.configured ?? false;
  const contactEmail = site.contactEmail ?? "";
  const savedEmailValid = savedContactEmail.includes("@");
  const configured = providerConfigured && savedEmailValid;
  const provider = emailStatus?.provider ?? "unknown";

  async function handleSend() {
    setSending(true);
    setResult(null);
    try {
      const res = await adminApi.sendTestEmail(savedContactEmail);
      setResult({ ok: true, message: res.message });
    } catch (err) {
      setResult({ ok: false, message: (err as Error).message });
    } finally {
      setSending(false);
    }
  }

  return (
    <div className="space-y-6">
      <p className="text-sm text-(--color-muted)">
        Email is used to notify you when the contact form is submitted.
        Configuration is done via environment variables — changes require a
        server restart.
      </p>

      {/* Contact email recipient */}
      <div>
        <label className="block text-sm font-medium mb-1">Contact email</label>
        <input
          type="email"
          placeholder="you@example.com"
          value={contactEmail}
          onChange={(e) => onChange({ ...site, contactEmail: e.target.value })}
          className="w-full px-3 py-2 border border-(--color-border) rounded text-sm bg-(--color-bg) focus:outline-none focus:ring-2 focus:ring-(--color-accent)"
        />
        <p className="mt-1 text-xs text-(--color-muted)">
          Recipient for contact form notification emails. Save &amp; Rebuild to
          apply.
        </p>
      </div>

      {/* Visitor confirmation */}
      <div>
        <label className="flex items-center gap-2 text-sm font-medium">
          <input
            type="checkbox"
            checked={site.contactConfirmation?.enabled ?? false}
            onChange={(e) =>
              onChange({
                ...site,
                contactConfirmation: { enabled: e.target.checked },
              })
            }
          />
          Send visitors a confirmation
        </label>
        <p className="mt-1 text-xs text-(--color-muted)">
          After a contact form message is saved, the visitor gets a short
          thank-you email (your texts and the site name only, nothing they
          typed) in the language of the page they wrote from. Edit its texts on
          the Translations tab (&ldquo;Visitor confirmation&rdquo;).
          Notifications to you always have the visitor&rsquo;s address as
          Reply-To.
        </p>
        <p className="mt-1 text-xs text-(--color-warning)">
          It goes to whatever address the visitor enters, so keep Turnstile on
          if spam is a concern.
        </p>
      </div>

      {/* Status card */}
      <div className="p-4 rounded border border-(--color-border) bg-(--color-bg-surface) space-y-3">
        <h2 className="text-sm font-semibold">Delivery status</h2>
        <div className="flex items-center gap-3">
          <span
            className="inline-block w-2.5 h-2.5 rounded-full flex-shrink-0"
            style={{
              background: configured
                ? "var(--color-success)"
                : "var(--color-muted)",
            }}
          />
          <div>
            <span className="font-mono text-xs uppercase tracking-wide text-(--color-muted) mr-2">
              {provider}
            </span>
            <span
              className={
                configured
                  ? "text-sm text-(--color-text)"
                  : "text-sm text-(--color-muted)"
              }
            >
              {!providerConfigured
                ? "Not configured — emails will be skipped"
                : !savedEmailValid
                  ? "Provider ready — save a contact email above to enable"
                  : "Configured and ready"}
            </span>
          </div>
        </div>
        <p className="text-xs text-(--color-muted)">
          Set <code className="text-xs">EMAIL_PROVIDER=smtp</code> (or{" "}
          <code className="text-xs">msgraph</code>) and the corresponding
          credentials in your environment file, then restart the server.
        </p>
      </div>

      {/* Test email — only shown when fully configured */}
      {configured && (
        <div className="p-4 rounded border border-(--color-border) space-y-3">
          <h2 className="text-sm font-semibold">Send a test email</h2>
          <p className="text-sm text-(--color-muted)">
            Sends a test message to <strong>{savedContactEmail}</strong>.
          </p>
          <div className="flex items-center gap-3">
            <button
              type="button"
              onClick={handleSend}
              disabled={sending}
              className="px-4 py-2 text-sm text-white rounded disabled:opacity-50"
              style={{ background: "var(--color-accent)" }}
            >
              {sending ? "Sending…" : "Send test"}
            </button>
          </div>

          {result && (
            <p
              className="text-sm"
              style={{
                color: result.ok
                  ? "var(--color-success)"
                  : "var(--color-destructive)",
              }}
            >
              {result.ok ? "✓ " : "✗ "}
              {result.message}
            </p>
          )}
        </div>
      )}
    </div>
  );
}

// ── Custom Code tab ───────────────────────────────────────────────────────────

const CUSTOM_CODE_WARNING =
  "Runs on your public site with full access to the page. Only paste code you trust.";

const JS_EXAMPLE = `document.addEventListener("folio:render", () => {
  document.querySelectorAll(".my-widget").forEach(init);
});`;

function CustomCodeTab({
  value,
  onChange,
}: {
  value: CustomCode;
  onChange: (v: CustomCode) => void;
}) {
  const textareaCls =
    "w-full px-3 py-2 border border-(--color-border) rounded text-sm bg-(--color-bg) font-mono focus:outline-none focus:ring-2 focus:ring-(--color-accent) resize-y";
  const help = "text-xs text-(--color-muted) mt-1";
  const warn = "text-xs text-(--color-destructive) mt-1";

  return (
    <div className="space-y-6">
      <p className="text-sm text-(--color-muted)">
        Global code shared by every page. Changes take effect on the site after
        saving and rebuilding.
      </p>

      <div>
        <label className="block text-sm font-medium mb-1">Global CSS</label>
        <textarea
          rows={12}
          spellCheck={false}
          value={value.css}
          onChange={(e) => onChange({ ...value, css: e.target.value })}
          placeholder=".card-soft { border-radius: var(--radius-lg); box-shadow: 0 4px 24px #0002; }"
          className={textareaCls}
        />
        <p className={help}>
          Applies to the site and every editor preview. Loaded after the theme,
          so it can override it and use variables like{" "}
          <code className="font-mono">var(--color-accent)</code>. Use these
          classes in raw HTML inside <strong>text</strong> blocks (rich-text
          blocks drop classes) or in a block's "CSS classes" field.
        </p>
      </div>

      <div>
        <label className="block text-sm font-medium mb-1">
          Global JavaScript
        </label>
        <textarea
          rows={12}
          spellCheck={false}
          value={value.js}
          onChange={(e) => onChange({ ...value, js: e.target.value })}
          className={textareaCls}
        />
        <p className={help}>
          Runs on the site and in editor previews. Initialise widgets on the{" "}
          <code className="font-mono">folio:render</code> event, which fires
          once on the site and after every change in the editor. In the editor
          widgets show their initial state (clicks select blocks).
        </p>
        <pre className="text-xs font-mono bg-(--color-bg-surface) border border-(--color-border) rounded p-2 mt-1 overflow-x-auto">
          {JS_EXAMPLE}
        </pre>
        <p className={warn}>{CUSTOM_CODE_WARNING}</p>
      </div>

      <div>
        <label className="block text-sm font-medium mb-1">Site-only HTML</label>
        <textarea
          rows={8}
          spellCheck={false}
          value={value.site_html}
          onChange={(e) => onChange({ ...value, site_html: e.target.value })}
          placeholder='<script async src="https://analytics.example.com/script.js"></script>'
          className={textareaCls}
        />
        <p className={help}>
          Analytics, tracking pixels, chat widgets. Pasted as-is before{" "}
          <code className="font-mono">&lt;/body&gt;</code> on every page. Never
          runs in the editor.
        </p>
        <p className={warn}>{CUSTOM_CODE_WARNING}</p>
      </div>
    </div>
  );
}

// ── Search Engines tab ────────────────────────────────────────────────────────

/** `value` is the stored override; "" means "use the built-in default". */
function SearchEnginesTab({
  value,
  onChange,
}: {
  value: string;
  onChange: (v: string) => void;
}) {
  const { data: robots } = useQuery({
    queryKey: ["robots"],
    queryFn: api.getRobotsConfig,
  });
  const defaultText = robots?.default;
  // Displayed text, kept locally so clearing the box stays empty. null until
  // the default has loaded.
  const [text, setText] = useState<string | null>(null);

  // The stored value: "" means "use the built-in default".
  function normalize(t: string): string {
    return t.trim() === "" || t === defaultText ? "" : t;
  }

  // Initialise once the default is known, and re-initialise when the parent
  // value changes from outside (e.g. re-sync after save).
  useEffect(() => {
    if (defaultText === undefined) return;
    if (text === null || normalize(text) !== value) {
      setText(value || defaultText);
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [value, defaultText]);

  return (
    <div className="space-y-4">
      <p className="text-sm text-(--color-muted)">
        Search engines like Google and Bing may index the site; AI crawlers and
        SEO scrapers are asked to stay out. A Sitemap line is added
        automatically. Changes take effect after saving and rebuilding.
      </p>
      <div>
        <div className="flex items-center justify-between mb-1">
          <label htmlFor="robots-txt" className="block text-sm font-medium">
            robots.txt
          </label>
          <button
            type="button"
            onClick={() => {
              if (defaultText === undefined) return;
              setText(defaultText);
              onChange("");
            }}
            disabled={text === null || text === defaultText}
            className="text-sm text-(--color-accent) disabled:opacity-50"
          >
            Reset to default
          </button>
        </div>
        <textarea
          id="robots-txt"
          rows={20}
          spellCheck={false}
          disabled={text === null}
          value={text ?? ""}
          onChange={(e) => {
            setText(e.target.value);
            onChange(normalize(e.target.value));
          }}
          className="w-full px-3 py-2 border border-(--color-border) rounded text-sm bg-(--color-bg) font-mono focus:outline-none focus:ring-2 focus:ring-(--color-accent) resize-y"
        />
      </div>
    </div>
  );
}
