import { useEffect } from "react";
import { useQuery } from "@tanstack/react-query";
import { api } from "../api/client";
import { applyThemeToDocument } from "../utils/theme";
import { isUsableTheme, saveCachedTheme } from "../utils/themeCache";

/** Query key of the site's saved theme (public, no login needed). */
export const SITE_THEME_KEY = ["siteTheme"] as const;

/**
 * Applies the site's saved theme to every admin screen, the login and OAuth
 * consent pages included, and remembers it for the next reload.
 */
export function useSiteTheme(): void {
  const { data } = useQuery({
    queryKey: SITE_THEME_KEY,
    queryFn: api.getThemeConfig,
    staleTime: 60_000,
  });
  useEffect(() => {
    if (!isUsableTheme(data)) return;
    applyThemeToDocument(data);
    saveCachedTheme(data);
  }, [data]);
}
