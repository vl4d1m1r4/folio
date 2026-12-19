import { useEffect, useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { Navigate, Outlet, Link, NavLink, useLocation } from "react-router-dom";
import { useAuth } from "../contexts/AuthContext";
import { adminApi } from "../api/client";
import { applyThemeToDocument } from "../utils/theme";
import { useShopConfig } from "../components/admin/shopShared";
import { useSiteIdentity } from "../hooks/useSiteIdentity";

/** Fetches the saved theme from the DB and applies it to the document on mount. */
function useThemeSync() {
  useEffect(() => {
    adminApi
      .getSettings()
      .then((settings) => {
        const theme = settings?.theme;
        if (!theme?.colors) return;
        applyThemeToDocument(theme);
      })
      .catch(() => {
        /* ignore — fallback to CSS defaults */
      });
  }, []);
}

type NavItem = {
  label: string;
  to: string | null;
  section: boolean;
};

const links: readonly NavItem[] = [
  { label: "Dashboard", to: "/admin", section: false },
  { label: "Content", to: null, section: true },
  { label: "Articles", to: "/admin/articles", section: false },
  { label: "Pages", to: "/admin/pages", section: false },
  { label: "Media", to: "/admin/media", section: false },
  { label: "Data", to: null, section: true },
  { label: "Contacts", to: "/admin/contacts", section: false },
  { label: "Newsletter", to: "/admin/newsletter", section: false },
  { label: "Customization", to: null, section: true },
  { label: "Home Layout", to: "/admin/home-builder", section: false },
  { label: "Header Layout", to: "/admin/header-builder", section: false },
  { label: "Footer Layout", to: "/admin/footer-builder", section: false },
  { label: "Article Layout", to: "/admin/article-builder", section: false },
  { label: "Settings", to: "/admin/settings", section: false },
  { label: "Agents", to: "/admin/agents", section: false },
];

const shopSection: NavItem = { label: "Shop", to: null, section: true };
const catalogLinks: readonly NavItem[] = [
  { label: "Products", to: "/admin/products", section: false },
  { label: "Categories", to: "/admin/product-categories", section: false },
  { label: "Product Layout", to: "/admin/product-builder", section: false },
  { label: "Product Card", to: "/admin/product-card-builder", section: false },
];
const ordersLink: NavItem = { label: "Orders", to: "/admin/orders", section: false };
const appointmentsLink: NavItem = {
  label: "Appointments",
  to: "/admin/appointments",
  section: false,
};
const calendarsLink: NavItem = {
  label: "Calendars",
  to: "/admin/calendars",
  section: false,
};
const staffLink: NavItem = { label: "Staff", to: "/admin/staff", section: false };
const shopSettingsLink: NavItem = {
  label: "Shop settings",
  to: "/admin/shop-settings",
  section: false,
};

/** Nav entries: the Shop section goes before Customization. It lists the
 *  catalog pages when the catalog is on, and Orders, the booking pages and Shop
 *  settings while the shop is selling. With selling off, Orders and
 *  Appointments stay while the shop service has any order or appointment, so
 *  existing ones can still be managed. */
function useNavLinks(): readonly NavItem[] {
  // The layout renders while GET /auth/me is still answering. A logged-out
  // 401 on an admin query never settles (client.ts), which would leave the
  // query stuck for every page that reads it after login.
  const signedIn = useAuth().status === "in";
  const { data: settings } = useQuery({
    queryKey: ["admin", "settings"],
    queryFn: adminApi.getSettings,
    enabled: signedIn,
  });
  const { data: shopConfig } = useShopConfig();
  const selling = !!shopConfig?.selling;
  const { data: hasOrders = false } = useQuery({
    queryKey: ["admin", "shop", "has-orders"],
    queryFn: () => adminApi.shop.listOrders({ page: 1 }),
    select: (d) => d.total > 0,
    enabled: signedIn && !!shopConfig?.commerce && !selling,
    retry: false,
  });
  const { data: hasAppointments = false } = useQuery({
    queryKey: ["admin", "shop", "has-appointments"],
    queryFn: () => adminApi.shop.listAppointments({ page: 1 }),
    select: (d) => d.total > 0,
    enabled: signedIn && !!shopConfig?.commerce && !selling,
    retry: false,
  });
  const commerce = !!shopConfig?.commerce;
  const shop = [
    ...(settings?.shop?.catalog_enabled ? catalogLinks : []),
    ...(selling || (commerce && hasOrders) ? [ordersLink] : []),
    ...(selling || (commerce && hasAppointments) ? [appointmentsLink] : []),
    ...(selling ? [calendarsLink, staffLink, shopSettingsLink] : []),
  ];
  if (shop.length === 0) return links;
  const i = links.findIndex((l) => l.label === "Customization");
  return [...links.slice(0, i), shopSection, ...shop, ...links.slice(i)];
}

/** Grouped navigation (Content / Data / Customization) shared by the desktop
 *  sidebar and the mobile drawer. */
function SidebarNav({ onNavigate }: { onNavigate?: () => void }) {
  const links = useNavLinks();
  return (
    <nav className="flex-1 overflow-y-auto py-4 px-2 space-y-1">
      {links.map((item, i) => {
        if (item.section) {
          return (
            <p
              key={i}
              className="px-2 pt-4 pb-1 text-xs font-semibold text-white/40 uppercase tracking-wider"
            >
              {item.label}
            </p>
          );
        }
        return (
          <NavLink
            key={item.to}
            to={item.to!}
            end={item.to === "/admin"}
            onClick={onNavigate}
            className={({ isActive }) =>
              `block px-3 py-2 rounded text-sm transition-colors ${
                isActive
                  ? "bg-white/20 text-white font-medium"
                  : "text-white/70 hover:bg-white/10 hover:text-white"
              }`
            }
          >
            {item.label}
          </NavLink>
        );
      })}
    </nav>
  );
}

/** Account link and logout, at the bottom of the desktop sidebar and the mobile drawer. */
function LogoutButton({
  onLogout,
  onNavigate,
}: {
  onLogout: () => void;
  onNavigate?: () => void;
}) {
  return (
    <div className="p-4 border-t border-white/10 space-y-1">
      <NavLink
        to="/admin/account"
        onClick={onNavigate}
        className={({ isActive }) =>
          `block px-3 py-2 rounded text-sm transition-colors ${
            isActive
              ? "bg-white/20 text-white font-medium"
              : "text-white/70 hover:bg-white/10 hover:text-white"
          }`
        }
      >
        Account
      </NavLink>
      <button
        onClick={onLogout}
        className="w-full px-3 py-2 text-sm text-white/70 hover:bg-white/10 hover:text-white rounded text-left transition-colors"
      >
        Logout
      </button>
    </div>
  );
}

/** Label of the nav entry matching the current route, shown in the mobile top bar. */
function currentPageLabel(pathname: string, links: readonly NavItem[]): string {
  let best: string = "Dashboard";
  let bestLen = 0;
  for (const item of links) {
    if (!item.to) continue;
    const match =
      item.to === "/admin"
        ? pathname === "/admin" || pathname === "/admin/"
        : pathname === item.to || pathname.startsWith(item.to + "/");
    if (match && item.to.length > bestLen) {
      best = item.label;
      bestLen = item.to.length;
    }
  }
  if (pathname === "/admin/account" || pathname.startsWith("/admin/account/"))
    return "Account";
  return best;
}

export default function AdminLayout() {
  const { status, logout } = useAuth();
  const location = useLocation();
  const [menuOpen, setMenuOpen] = useState(false);
  useThemeSync();
  const brand = useSiteIdentity();
  const navLinks = useNavLinks();

  // Close the mobile menu on route change (covers browser back/forward too)
  useEffect(() => {
    setMenuOpen(false);
  }, [location.pathname]);

  // While the mobile menu is open: Escape closes it and the page behind doesn't scroll
  useEffect(() => {
    if (!menuOpen) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape") setMenuOpen(false);
    };
    document.addEventListener("keydown", onKey);
    const prevOverflow = document.body.style.overflow;
    document.body.style.overflow = "hidden";
    return () => {
      document.removeEventListener("keydown", onKey);
      document.body.style.overflow = prevOverflow;
    };
  }, [menuOpen]);

  // Waiting for GET /auth/me: the HttpOnly session cookie is invisible to JS.
  if (status === "checking") {
    return (
      <div className="min-h-screen flex items-center justify-center text-(--color-muted)">
        Loading…
      </div>
    );
  }

  if (status === "out") {
    const redirect = location.pathname + location.search;
    return (
      <Navigate
        to={`/admin/login?redirect=${encodeURIComponent(redirect)}`}
        replace
      />
    );
  }

  return (
    <div className="min-h-screen flex flex-col md:flex-row">
      {/* ── Mobile top bar (below md) ── */}
      <header
        className="md:hidden sticky top-0 z-40 h-14 shrink-0 flex items-center gap-3 px-3 text-white"
        style={{ background: "var(--color-nav-from)" }}
      >
        <button
          type="button"
          onClick={() => setMenuOpen(true)}
          className="p-2 -ml-1 rounded hover:bg-white/10 transition-colors"
          aria-label="Open menu"
          aria-expanded={menuOpen}
          aria-controls="admin-mobile-menu"
        >
          <svg
            className="w-6 h-6"
            fill="none"
            stroke="currentColor"
            viewBox="0 0 24 24"
          >
            <path
              strokeLinecap="round"
              strokeLinejoin="round"
              strokeWidth={2}
              d="M4 6h16M4 12h16M4 18h16"
            />
          </svg>
        </button>
        <Link to="/admin" className="font-bold tracking-tight">
          {brand}
        </Link>
        <span className="ml-auto text-sm text-white/70 truncate">
          {currentPageLabel(location.pathname, navLinks)}
        </span>
      </header>

      {/* ── Mobile drawer ── */}
      {menuOpen && (
        <div className="md:hidden fixed inset-0 z-50 flex">
          <div
            className="absolute inset-0 bg-black/50"
            onClick={() => setMenuOpen(false)}
            aria-hidden="true"
          />
          <aside
            id="admin-mobile-menu"
            role="dialog"
            aria-modal="true"
            aria-label="Admin menu"
            className="relative w-64 max-w-[80vw] h-full text-white flex flex-col shadow-xl"
            style={{ background: "var(--color-nav-from)" }}
          >
            <div className="h-14 flex items-center justify-between px-4 border-b border-white/10">
              <span className="font-bold text-lg tracking-tight">
                {brand}
              </span>
              <button
                type="button"
                onClick={() => setMenuOpen(false)}
                className="p-2 -mr-2 rounded hover:bg-white/10 transition-colors"
                aria-label="Close menu"
              >
                <svg
                  className="w-5 h-5"
                  fill="none"
                  stroke="currentColor"
                  viewBox="0 0 24 24"
                >
                  <path
                    strokeLinecap="round"
                    strokeLinejoin="round"
                    strokeWidth={2}
                    d="M6 18L18 6M6 6l12 12"
                  />
                </svg>
              </button>
            </div>
            <SidebarNav onNavigate={() => setMenuOpen(false)} />
            <LogoutButton
              onLogout={logout}
              onNavigate={() => setMenuOpen(false)}
            />
          </aside>
        </div>
      )}

      {/* ── Desktop sidebar (md and up) ── */}
      <aside
        className="hidden md:flex w-56 text-white flex-col shrink-0"
        style={{ background: "var(--color-nav-from)" }}
      >
        <div className="h-16 flex items-center px-4 border-b border-white/10">
          <Link to="/admin" className="font-bold text-lg tracking-tight">
            {brand}
          </Link>
        </div>

        <SidebarNav />
        <LogoutButton onLogout={logout} />
      </aside>

      <div className="flex-1 flex flex-col min-w-0 bg-(--color-bg)">
        <main className="flex-1 p-6 overflow-auto">
          <Outlet />
        </main>
      </div>
    </div>
  );
}
