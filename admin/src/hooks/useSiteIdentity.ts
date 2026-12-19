import { useEffect } from "react";
import { useQuery } from "@tanstack/react-query";
import { api } from "../api/client";
import { adminBrand, adminFavicon, adminTitle } from "../utils/siteIdentity";

/**
 * The site's name and favicon for the admin chrome. Reads the public site
 * config (no login needed, so the login page can use it too), keeps the tab
 * title and favicon in step, and returns the heading to show.
 */
export function useSiteIdentity(): string {
  const { data } = useQuery({
    queryKey: ["siteConfig"],
    queryFn: api.getSiteConfig,
    staleTime: 60_000,
  });
  const name = data?.name;
  const favicon = adminFavicon(data?.favicon);

  useEffect(() => {
    document.title = adminTitle(name);
  }, [name]);

  useEffect(() => {
    let link = document.querySelector<HTMLLinkElement>('link[rel="icon"]');
    if (!favicon) {
      link?.remove();
      return;
    }
    if (!link) {
      link = document.createElement("link");
      link.rel = "icon";
      document.head.appendChild(link);
    }
    link.href = favicon;
  }, [favicon]);

  return adminBrand(name);
}
