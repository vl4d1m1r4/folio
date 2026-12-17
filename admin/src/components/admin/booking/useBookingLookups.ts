import { useQuery } from "@tanstack/react-query";
import { adminApi } from "../../../api/client";
import type { Product } from "../../../api/types";
import { personName } from "./appointments";

/** Every product page (100 a page), for the bookable-service pickers. */
async function allProducts(): Promise<Product[]> {
  const out: Product[] = [];
  for (let page = 1; page <= 50; page++) {
    const r = await adminApi.listProducts(page, 100);
    out.push(...r.items);
    if (out.length >= r.total || r.items.length === 0) break;
  }
  return out;
}

/** Names the appointment pages need: services (bookable products), persons and calendars. */
export function useBookingLookups() {
  const { data: languages = [] } = useQuery({
    queryKey: ["languages"],
    queryFn: adminApi.getLanguages,
  });
  const lang = languages.find((l) => l.default)?.code ?? languages[0]?.code ?? "en";
  const { data: staff = [] } = useQuery({
    queryKey: ["admin", "staff"],
    queryFn: adminApi.listStaff,
  });
  const { data: calendars = [] } = useQuery({
    queryKey: ["admin", "shop", "calendars"],
    queryFn: adminApi.listCalendars,
  });
  const { data: products = [] } = useQuery({
    queryKey: ["admin", "products", "all"],
    queryFn: allProducts,
    select: (ps) => ps.filter((p) => p.booking !== null),
  });
  const productName = (p: Product | undefined, id: number) =>
    p?.translations.find((t) => t.lang_code === lang && t.title)?.title ||
    p?.translations.find((t) => t.title)?.title ||
    `#${id}`;
  return {
    lang,
    staff,
    calendars,
    /** Bookable products only. */
    services: products,
    person: (calendarId: number) => personName(calendarId, staff, calendars, lang),
    serviceName: (id: number) => productName(products.find((p) => p.id === id), id),
    calendarTz: (calendarId: number) => calendars.find((c) => c.id === calendarId)?.time_zone,
  };
}
