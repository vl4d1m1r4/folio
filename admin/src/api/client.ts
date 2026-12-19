import type { CardPayments } from "./payments";
import type {
  Article,
  Language,
  MediaFile,
  Page,
  PaginatedArticles,
  PaginatedMediaFiles,
  PaginatedContacts,
  ContactEmailStatus,
  PaginatedSubscribers,
  PaginatedPages,
  AllSettings,
  Product,
  PaginatedProducts,
  ProductCategory,
  ShopConfig,
  PaginatedOrders,
  Order,
  OrderStatus,
  CommerceSettings,
  ShippingZone,
  StockRow,
  BookingCalendar,
  Staff,
  BookingSettings,
  CalendarRule,
  AppointmentDetail,
  AppointmentFilters,
  BookingDay,
  NewAppointmentInput,
  PaginatedAppointments,
  Account,
  TwoFactorSetup,
} from "./types";

const BASE_URL = "/api/v1";

// ── Auth ──────────────────────────────────────────────────────────────────────
// The session is an HttpOnly "folio_session" cookie set by /auth/login. JS never
// sees the token; same-origin fetches send the cookie automatically.

// ── Generic fetch wrapper ─────────────────────────────────────────────────────

/** A non-2xx response: the message is the body's `error`; `body` is the parsed JSON. */
export class ApiError extends Error {
  status: number;
  body: unknown;
  constructor(status: number, message: string, body: unknown) {
    super(message);
    this.status = status;
    this.body = body;
  }
}

export async function request<T>(
  path: string,
  options?: RequestInit & { auth?: boolean },
): Promise<T> {
  const isFormData = options?.body instanceof FormData;
  const headers: Record<string, string> = {
    ...(isFormData ? {} : { "Content-Type": "application/json" }),
    ...(options?.headers as Record<string, string>),
  };
  const res = await fetch(`${BASE_URL}${path}`, { ...options, headers });
  if (!res.ok) {
    if (res.status === 401 && options?.auth) {
      window.dispatchEvent(new CustomEvent("auth:unauthorized"));
      // Return a never-resolving promise so the caller never sees an error —
      // the redirect triggered above will unmount the component first.
      return new Promise<never>(() => {});
    }
    const err = await res.json().catch(() => ({ error: res.statusText }));
    throw new ApiError(
      res.status,
      (err as { error?: string }).error ?? res.statusText,
      err,
    );
  }
  if (res.status === 204) return undefined as unknown as T;
  return res.json() as Promise<T>;
}

/**
 * A product create/update answers 502 {error, product} when the product was
 * saved but the shop could not be updated. That is a save: return the product
 * with the message as `shop_warning`.
 */
async function productWrite(p: Promise<Product>): Promise<Product> {
  try {
    return await p;
  } catch (e) {
    const body = e instanceof ApiError ? (e.body as { product?: Product }) : null;
    if (e instanceof ApiError && e.status === 502 && body?.product) {
      return { ...body.product, shop_warning: e.message };
    }
    throw e;
  }
}

/** A staff write answers 502 {error, staff} when the profile was saved but the shop sync failed. */
async function staffWrite(p: Promise<Staff>): Promise<Staff> {
  try {
    return await p;
  } catch (e) {
    const body = e instanceof ApiError ? (e.body as { staff?: Staff }) : null;
    if (e instanceof ApiError && e.status === 502 && body?.staff) {
      return { ...body.staff, shop_warning: e.message };
    }
    throw e;
  }
}

const shopPath = (p: string) => `/admin/shop/${p}`;

// ── Public API ────────────────────────────────────────────────────────────────

export const api = {
  getLanguages: () => request<Language[]>("/config/languages"),
  getShopConfig: () => request<ShopConfig>("/config/shop"),
  /** Public site config; its url is the effective one (SITE_URL applied). */
  /** The saved site theme (public); null before one is saved. */
  getThemeConfig: () => request<unknown>("/config/theme"),
  getSiteConfig: () =>
    request<{ url?: string; name?: string; favicon?: string }>("/config/site"),
  getRobotsConfig: () =>
    request<{ content: string; is_default: boolean; default: string }>("/config/robots"),
};

// ── Admin API ─────────────────────────────────────────────────────────────────

export const adminApi = {
  login: (username: string, password: string) =>
    request<{ expires_at?: string; mfa_required?: boolean }>("/auth/login", {
      method: "POST",
      body: JSON.stringify({ username, password }),
    }),
  /** Second login step: an authenticator code or a recovery code. */
  loginTwoFactor: (code: string) =>
    request<{ expires_at: string }>("/auth/login/2fa", {
      method: "POST",
      body: JSON.stringify({ code }),
    }),
  refresh: () =>
    request<{ expires_at: string }>("/auth/refresh", {
      method: "POST",
      auth: true,
    }),
  /** Session check. Not `auth`: a 401 here means "logged out", not a redirect. */
  me: () => request<{ username: string; expires_at: string }>("/auth/me"),
  logout: () => request<void>("/auth/logout", { method: "POST" }),

  // Languages (served from config)
  getLanguages: () => request<Language[]>("/config/languages"),

  // Articles
  listArticles: (page = 1, limit = 20) =>
    request<PaginatedArticles>(`/admin/articles?page=${page}&limit=${limit}`, {
      auth: true,
    }),
  getArticle: (id: number) =>
    request<Article>(`/admin/articles/${id}`, { auth: true }),
  createArticle: (
    data: Omit<
      Article,
      "id" | "created_at" | "updated_at" | "content_updated_at"
    >,
  ) =>
    request<Article>("/admin/articles", {
      method: "POST",
      body: JSON.stringify(data),
      auth: true,
    }),
  updateArticle: (id: number, data: Partial<Article>) =>
    request<Article>(`/admin/articles/${id}`, {
      method: "PUT",
      body: JSON.stringify(data),
      auth: true,
    }),
  /** Changes only the publish date (null = draft); `updated_at` is the concurrency stamp. */
  setArticlePublished: (
    id: number,
    published_at: string | null,
    updated_at: string,
  ) =>
    request<Article>(`/admin/articles/${id}/publish`, {
      method: "PUT",
      body: JSON.stringify({ published_at, updated_at }),
      auth: true,
    }),
  deleteArticle: (id: number) =>
    request<void>(`/admin/articles/${id}`, { method: "DELETE", auth: true }),

  // Products
  /** categoryId: only that category's products. */
  listProducts: (page = 1, limit = 20, categoryId?: number) =>
    request<PaginatedProducts>(
      `/admin/products?page=${page}&limit=${limit}${categoryId ? `&category=${categoryId}` : ""}`,
      { auth: true },
    ),
  getProduct: (id: number) =>
    request<Product>(`/admin/products/${id}`, { auth: true }),
  /** A 502 with the saved product resolves with `shop_warning` set. */
  createProduct: (data: Omit<Product, "id" | "created_at" | "updated_at">) =>
    productWrite(
      request<Product>("/admin/products", {
        method: "POST",
        body: JSON.stringify(data),
        auth: true,
      }),
    ),
  /** A 502 with the saved product resolves with `shop_warning` set. */
  updateProduct: (id: number, data: Partial<Product>) =>
    productWrite(
      request<Product>(`/admin/products/${id}`, {
        method: "PUT",
        body: JSON.stringify(data),
        auth: true,
      }),
    ),
  /** A 502 ("Deleted, but the shop could not be updated…") is a delete with a warning. */
  deleteProduct: async (
    id: number,
  ): Promise<{ shop_warning?: string } | undefined> => {
    try {
      await request<unknown>(`/admin/products/${id}`, {
        method: "DELETE",
        auth: true,
      });
      return undefined;
    } catch (e) {
      if (e instanceof ApiError && e.status === 502 && e.message.startsWith("Deleted,")) {
        return { shop_warning: e.message };
      }
      throw e;
    }
  },
  listProductCategories: () =>
    request<ProductCategory[]>("/admin/product-categories", { auth: true }),
  /** Every category's id, in the new order (409 when one was added or
   *  deleted meanwhile). */
  reorderProductCategories: (ids: number[]) =>
    request<{ rebuild_warning?: string } | undefined>(
      "/admin/product-categories/order",
      { method: "PUT", body: JSON.stringify({ ids }), auth: true },
    ),
  createProductCategory: (data: Omit<ProductCategory, "id">) =>
    request<ProductCategory>("/admin/product-categories", {
      method: "POST",
      body: JSON.stringify(data),
      auth: true,
    }),
  updateProductCategory: (id: number, data: ProductCategory) =>
    request<ProductCategory>(`/admin/product-categories/${id}`, {
      method: "PUT",
      body: JSON.stringify(data),
      auth: true,
    }),
  deleteProductCategory: (id: number) =>
    request<void>(`/admin/product-categories/${id}`, {
      method: "DELETE",
      auth: true,
    }),

  // Staff profiles (folio; linked to booking calendars)
  listStaff: () => request<Staff[]>("/admin/staff", { auth: true }),
  getStaff: (id: number) => request<Staff>(`/admin/staff/${id}`, { auth: true }),
  createStaff: (data: Omit<Staff, "id" | "shop_warning">) =>
    staffWrite(
      request<Staff>("/admin/staff", {
        method: "POST",
        body: JSON.stringify(data),
        auth: true,
      }),
    ),
  updateStaff: (id: number, data: Omit<Staff, "id" | "shop_warning">) =>
    staffWrite(
      request<Staff>(`/admin/staff/${id}`, {
        method: "PUT",
        body: JSON.stringify(data),
        auth: true,
      }),
    ),
  deleteStaff: (id: number) =>
    request<void>(`/admin/staff/${id}`, { method: "DELETE", auth: true }),

  getTags: () => request<string[]>("/admin/tags", { auth: true }),

  // Media
  /** q: keep files whose original or stored file name contains it. */
  listMedia: (page = 1, q = "") =>
    request<PaginatedMediaFiles>(
      `/admin/media?page=${page}${q ? `&q=${encodeURIComponent(q)}` : ""}`,
      { auth: true },
    ),
  uploadMedia: (file: File) => {
    const fd = new FormData();
    fd.append("file", file);
    return request<MediaFile>("/admin/media", {
      method: "POST",
      body: fd,
      headers: {},
      auth: true,
    });
  },
  deleteMedia: (id: number) =>
    request<void>(`/admin/media/${id}`, { method: "DELETE", auth: true }),

  // Contacts
  listContacts: (page = 1) =>
    request<PaginatedContacts>(`/admin/contacts?page=${page}`, { auth: true }),
  deleteContact: (id: number) =>
    request<void>(`/admin/contacts/${id}`, { method: "DELETE", auth: true }),
  contactEmailStatus: () =>
    request<ContactEmailStatus>("/admin/contacts/email-status", { auth: true }),

  // Newsletter
  listSubscribers: (page = 1) =>
    request<PaginatedSubscribers>(`/admin/newsletter?page=${page}`, {
      auth: true,
    }),

  // Settings
  getSettings: () => request<AllSettings>("/admin/settings", { auth: true }),
  /** `commerce_warning`: the settings were saved but the shop resync failed. */
  saveSettings: (data: Partial<AllSettings>) =>
    request<{ message: string; commerce_warning?: string }>("/admin/settings", {
      method: "PUT",
      body: JSON.stringify(data),
      auth: true,
    }),

  // Pages
  listPages: (page = 1, limit = 20) =>
    request<PaginatedPages>(`/admin/pages?page=${page}&limit=${limit}`, {
      auth: true,
    }),
  getPage: (id: number) => request<Page>(`/admin/pages/${id}`, { auth: true }),
  createPage: (data: Omit<Page, "id" | "created_at" | "updated_at">) =>
    request<Page>("/admin/pages", {
      method: "POST",
      body: JSON.stringify(data),
      auth: true,
    }),
  updatePage: (id: number, data: Partial<Page>) =>
    request<Page>(`/admin/pages/${id}`, {
      method: "PUT",
      body: JSON.stringify(data),
      auth: true,
    }),
  deletePage: (id: number) =>
    request<void>(`/admin/pages/${id}`, { method: "DELETE", auth: true }),

  triggerRebuild: () =>
    request<{ status: string }>("/admin/rebuild", {
      method: "POST",
      auth: true,
    }),

  // Booking calendars and settings (commerce, through the shop proxy).
  listCalendars: () =>
    request<BookingCalendar[]>(shopPath("booking/calendars"), { auth: true }),
  createCalendar: (b: { name: string; time_zone: string }) =>
    request<BookingCalendar>(shopPath("booking/calendars"), {
      method: "POST",
      body: JSON.stringify(b),
      auth: true,
    }),
  updateCalendar: (id: number, b: { name: string; time_zone: string }) =>
    request<BookingCalendar>(shopPath(`booking/calendars/${id}`), {
      method: "PUT",
      body: JSON.stringify(b),
      auth: true,
    }),
  deleteCalendar: (id: number) =>
    request<void>(shopPath(`booking/calendars/${id}`), {
      method: "DELETE",
      auth: true,
    }),
  getCalendarRules: async (id: number) =>
    (
      await request<{ rules: CalendarRule[] }>(
        shopPath(`booking/calendars/${id}/rules`),
        { auth: true },
      )
    ).rules,
  putCalendarRules: (id: number, rules: CalendarRule[]) =>
    request<{ rules: CalendarRule[]; flagged: number[] }>(
      shopPath(`booking/calendars/${id}/rules`),
      { method: "PUT", body: JSON.stringify({ rules }), auth: true },
    ),
  getBookingSettings: () =>
    request<BookingSettings>(shopPath("booking/settings"), { auth: true }),
  putBookingSettings: (b: BookingSettings) =>
    request<BookingSettings>(shopPath("booking/settings"), {
      method: "PUT",
      body: JSON.stringify(b),
      auth: true,
    }),
  // Shop (commerce): everything but resync is proxied to the shop service.
  shop: {
    listOrders: ({
      status,
      q,
      page = 1,
      awaitingPayment,
    }: {
      status?: OrderStatus | "";
      q?: string;
      page?: number;
      awaitingPayment?: boolean;
    }) => {
      const qs = new URLSearchParams({ page: String(page) });
      if (awaitingPayment) qs.set("awaiting_payment", "1");
      if (status) qs.set("status", status);
      if (q?.trim()) qs.set("q", q.trim());
      return request<PaginatedOrders>(shopPath(`orders?${qs}`), { auth: true });
    },
    getOrder: (id: number) =>
      request<Order>(shopPath(`orders/${id}`), { auth: true }),
    setOrderStatus: (id: number, status: OrderStatus, note = "") =>
      request<Order>(shopPath(`orders/${id}/status`), {
        method: "POST",
        body: JSON.stringify({ status, note }),
        auth: true,
      }),
    markOrderPaid: (id: number) =>
      request<Order>(shopPath(`orders/${id}/paid`), {
        method: "POST",
        auth: true,
      }),
    checkOrderPayment: (id: number) =>
      request<Order>(shopPath(`orders/${id}/check-payment`), {
        method: "POST",
        auth: true,
      }),
    setOrderNote: (id: number, note: string) =>
      request<Order>(shopPath(`orders/${id}/note`), {
        method: "PUT",
        body: JSON.stringify({ internal_note: note }),
        auth: true,
      }),
    getPayments: () =>
      request<CardPayments>(shopPath("payments"), { auth: true }),
    putPayments: (body: unknown) =>
      request<CardPayments>(shopPath("payments"), {
        method: "PUT",
        body: JSON.stringify(body),
        auth: true,
      }),
    getSettings: () =>
      request<CommerceSettings>(shopPath("settings"), { auth: true }),
    putSettings: (s: Pick<
        CommerceSettings,
        "shipping_vat_rate_bp" | "cod_enabled" | "bank_transfer_enabled"
      >) =>
      request<CommerceSettings>(shopPath("settings"), {
        method: "PUT",
        body: JSON.stringify(s),
        auth: true,
      }),
    listZones: () => request<ShippingZone[]>(shopPath("zones"), { auth: true }),
    createZone: (z: Omit<ShippingZone, "id">) =>
      request<ShippingZone>(shopPath("zones"), {
        method: "POST",
        body: JSON.stringify(z),
        auth: true,
      }),
    updateZone: (id: number, z: Omit<ShippingZone, "id">) =>
      request<ShippingZone>(shopPath(`zones/${id}`), {
        method: "PUT",
        body: JSON.stringify(z),
        auth: true,
      }),
    deleteZone: (id: number) =>
      request<void>(shopPath(`zones/${id}`), { method: "DELETE", auth: true }),
    getStock: (productId: number) =>
      request<StockRow[]>(shopPath(`stock?product_id=${productId}`), {
        auth: true,
      }),
    /** Stock of up to 100 products in one call (a page of the list). */
    getStockFor: (productIds: number[]) =>
      request<StockRow[]>(shopPath(`stock?product_ids=${productIds.join(",")}`), {
        auth: true,
      }),
    putStock: (
      variantId: number,
      s: { track_stock: boolean; on_hand: number },
    ) =>
      request<StockRow>(shopPath(`stock/${variantId}`), {
        method: "PUT",
        body: JSON.stringify(s),
        auth: true,
      }),
    listAppointments: (f: AppointmentFilters) => {
      const qs = new URLSearchParams({ page: String(f.page ?? 1) });
      if (f.from) qs.set("from", f.from);
      if (f.to) qs.set("to", f.to);
      if (f.product_id) qs.set("product_id", String(f.product_id));
      if (f.calendar_id) qs.set("calendar_id", String(f.calendar_id));
      if (f.status) qs.set("status", f.status);
      if (f.review) qs.set("review", "1");
      if (f.sort) qs.set("sort", f.sort);
      return request<PaginatedAppointments>(
        shopPath(`booking/appointments?${qs}`),
        { auth: true },
      );
    },
    getAppointment: (id: number) =>
      request<AppointmentDetail>(shopPath(`booking/appointments/${id}`), {
        auth: true,
      }),
    createAppointment: (b: NewAppointmentInput) =>
      request<AppointmentDetail>(shopPath("booking/appointments"), {
        method: "POST",
        body: JSON.stringify(b),
        auth: true,
      }),
    moveAppointment: (id: number, startUtc: string) =>
      request<AppointmentDetail>(shopPath(`booking/appointments/${id}/move`), {
        method: "POST",
        body: JSON.stringify({ start_utc: startUtc }),
        auth: true,
      }),
    cancelAppointment: (id: number, note: string) =>
      request<AppointmentDetail>(shopPath(`booking/appointments/${id}/cancel`), {
        method: "POST",
        body: JSON.stringify({ note }),
        auth: true,
      }),
    completeAppointment: (id: number) =>
      request<AppointmentDetail>(
        shopPath(`booking/appointments/${id}/complete`),
        { method: "POST", auth: true },
      ),
    setAppointmentNote: (id: number, note: string) =>
      request<AppointmentDetail>(shopPath(`booking/appointments/${id}/note`), {
        method: "PUT",
        body: JSON.stringify({ note }),
        auth: true,
      }),
    clearAppointmentReview: (id: number) =>
      request<AppointmentDetail>(
        shopPath(`booking/appointments/${id}/review/clear`),
        { method: "POST", auth: true },
      ),
    /** One date's free starts under the admin policy; exclude: the appointment being moved. */
    adminAvailability: (q: {
      product: number;
      calendar: number;
      date: string;
      tz: string;
      exclude?: number;
    }) => {
      const qs = new URLSearchParams({
        product: String(q.product),
        calendar: String(q.calendar),
        date: q.date,
        tz: q.tz,
      });
      if (q.exclude) qs.set("exclude", String(q.exclude));
      return request<BookingDay>(shopPath(`booking/availability?${qs}`), {
        auth: true,
      });
    },
    /** Pushes the whole catalog to the shop service (Folio endpoint). */
    resync: () =>
      request<{ products: number }>("/admin/shop-resync", {
        method: "POST",
        auth: true,
      }),
  },

  sendTestEmail: (to: string) =>
    request<{ message: string }>("/admin/settings/test-email", {
      method: "POST",
      body: JSON.stringify({ to }),
      auth: true,
    }),

  // Account. A wrong password or code answers 400, never 401, so a typo here
  // doesn't sign the admin out.
  getAccount: () => request<Account>("/admin/account", { auth: true }),
  /** 204; the server sets a new session cookie and signs out other sessions. */
  changePassword: (current_password: string, new_password: string) =>
    request<void>("/admin/account/password", {
      method: "PUT",
      body: JSON.stringify({ current_password, new_password }),
      auth: true,
    }),
  setupTwoFactor: () =>
    request<TwoFactorSetup>("/admin/account/2fa/setup", {
      method: "POST",
      auth: true,
    }),
  /** Needs the current password; also sets a new session cookie and signs out other sessions. */
  enableTwoFactor: (current_password: string, code: string) =>
    request<{ recovery_codes: string[] }>("/admin/account/2fa/enable", {
      method: "POST",
      body: JSON.stringify({ current_password, code }),
      auth: true,
    }),
  regenerateRecoveryCodes: (password: string, code: string) =>
    request<{ recovery_codes: string[] }>("/admin/account/2fa/recovery-codes", {
      method: "POST",
      body: JSON.stringify({ password, code }),
      auth: true,
    }),
  /** 204; the server sets a new session cookie and signs out other sessions. */
  disableTwoFactor: (password: string, code: string) =>
    request<void>("/admin/account/2fa/disable", {
      method: "POST",
      body: JSON.stringify({ password, code }),
      auth: true,
    }),
};
