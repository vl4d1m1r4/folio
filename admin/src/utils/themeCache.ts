import type { ThemeSettings } from "../api/types";

/**
 * The site's last saved theme, kept in localStorage so a reload paints the
 * admin (login page included) in the site's colours before the theme request
 * returns, instead of flashing the theme baked into the admin build.
 */
const KEY = "folio.adminTheme";

/** A usable theme: an object whose colors are a plain object. */
export function isUsableTheme(v: unknown): v is ThemeSettings {
  if (!v || typeof v !== "object") return false;
  const colors = (v as { colors?: unknown }).colors;
  return !!colors && typeof colors === "object" && !Array.isArray(colors);
}

export function parseCachedTheme(raw: string | null): ThemeSettings | null {
  if (!raw) return null;
  try {
    const v: unknown = JSON.parse(raw);
    return isUsableTheme(v) ? v : null;
  } catch {
    return null;
  }
}

export function loadCachedTheme(): ThemeSettings | null {
  try {
    return parseCachedTheme(localStorage.getItem(KEY));
  } catch {
    return null;
  }
}

export function saveCachedTheme(theme: ThemeSettings): void {
  try {
    localStorage.setItem(KEY, JSON.stringify(theme));
  } catch {
    /* storage full or blocked: the theme still applies from the request */
  }
}
