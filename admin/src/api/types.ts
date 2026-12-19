import type { PaymentAttempt } from "./payments";

// ── Article ───────────────────────────────────────────────────────────────────

export interface ArticleTranslation {
  article_id: number;
  lang_code: string;
  slug: string;
  title: string;
  excerpt: string;
  body: string;
  tag: string;
  meta_title: string;
  meta_description: string;
}

/** Full article returned by admin endpoints (includes all translations). */
export interface Article {
  id: number;
  is_featured: boolean;
  cover_image_path: string;
  published_at: string | null;
  created_at: string;
  updated_at: string;
  /** Set when content changed while the article was live; null otherwise. */
  content_updated_at: string | null;
  translations: ArticleTranslation[];
  rebuild_warning?: string;
}

/** Flat single-language article returned by public endpoints. */
export interface PublicArticle {
  id: number;
  is_featured: boolean;
  cover_image_path: string;
  published_at: string | null;
  created_at: string;
  updated_at: string;
  /** Set when content changed while the article was live; null otherwise. */
  content_updated_at: string | null;
  lang_code: string;
  slug: string;
  title: string;
  excerpt: string;
  body: string;
  tag: string;
  meta_title: string;
  meta_description: string;
}

// ── Language config ───────────────────────────────────────────────────────────

export interface Language {
  code: string;
  label: string;
  dir: "ltr" | "rtl";
  default: boolean;
}

// ── Media ─────────────────────────────────────────────────────────────────────

export interface MediaFile {
  id: number;
  filename: string;
  original_name: string;
  mime_type: string;
  size_bytes: number;
  uploaded_at: string;
  /** Dimensions of the stored file; 0 when not a raster image. */
  width: number;
  height: number;
  /** Generated thumbnail / social preview in /uploads; "" when none. */
  thumb_filename: string;
  og_filename: string;
}

// ── Contact / Newsletter ──────────────────────────────────────────────────────

export interface ContactSubmission {
  id: number;
  first_name: string;
  last_name: string;
  company: string;
  email: string;
  phone: string;
  message: string;
  privacy_agreed: boolean;
  created_at: string;
}

export interface NewsletterSubscriber {
  id: number;
  email: string;
  subscribed_at: string;
  unsubscribed_at: string | null;
}

// ── Pagination ────────────────────────────────────────────────────────────────

export interface Paginated<T> {
  items: T[];
  total: number;
  page: number;
  limit: number;
}

export type PaginatedArticles = Paginated<Article>;
export type PaginatedPublicArticles = Paginated<PublicArticle>;
export type PaginatedMediaFiles = Paginated<MediaFile>;
export type PaginatedContacts = Paginated<ContactSubmission>;
export type PaginatedSubscribers = Paginated<NewsletterSubscriber>;

// ── Custom Pages ──────────────────────────────────────────────────────────────

export interface PageTranslation {
  page_id: number;
  lang_code: string;
  slug: string;
  title: string;
  body: string;
  sections: PageBlock[];
  meta_title: string;
  meta_description: string;
}

export interface Page {
  id: number;
  is_published: boolean;
  created_at: string;
  updated_at: string;
  translations: PageTranslation[];
}

export type PaginatedPages = Paginated<Page>;

// ── Settings ──────────────────────────────────────────────────────────────────

export interface NavLink {
  /** "builtin" | "page" | "external" | "divider" | "group" (label only, no URL) */
  type: "builtin" | "page" | "external" | "divider" | "group";
  label: string;
  /** Per-language label overrides. Falls back to `label` if not set. */
  labels?: Record<string, string>;
  /** Resolved URL (for builtin/external) */
  url: string;
  /** DB page id, only when type === "page" */
  page_id?: number;
  order: number;
  /** When present, this link renders as a dropdown containing these items. */
  children?: NavLink[];
}

export interface SocialLink {
  /** "twitter" | "linkedin" | "github" | custom label */
  platform: string;
  url: string;
}

export interface ThemeColors {
  accent: string;
  "accent-hover": string;
  "accent-dark": string;
  cta: string;
  "cta-hover": string;
  "nav-from": string;
  "nav-to": string;
  bg: string;
  "bg-surface": string;
  text: string;
  muted: string;
  border: string;
  success: string;
  warning: string;
  destructive: string;
  [key: string]: string;
}

export interface ThemeSettings {
  preset: string;
  colors: ThemeColors;
  fonts: {
    body: string;
    heading: string;
    fallback: string;
    body_url?: string;
    heading_url?: string;
  };
  radius: { button: string; card: string; input: string };
}

export interface SiteSettingsData {
  name: string;
  tagline: string;
  url: string;
  bookingUrl: string;
  contactEmail: string;
  /** Owner setting: send contact form visitors a short thank-you email (the owner's texts only, no copy of their message). */
  contactConfirmation?: { enabled: boolean };
  tags: string[];
  favicon: string;
  logo: string;
  social: { twitter: string; linkedin: string; github: string };
}

// ── Page Block Builder ────────────────────────────────────────────────────────

/** A block inside a custom page (text stored directly in config, no lang sub-object). */
export interface PageBlock {
  id: string;
  type: BlockType;
  /** Optional editor-only name shown in Layers and the inspector */
  name?: string;
  visible: boolean;
  order: number;
  config: Record<string, unknown>;
  children?: PageBlock[];
}

// ── Home Builder ──────────────────────────────────────────────────────────────

export type BlockType =
  | "hero"
  | "gallery"
  | "featured-articles"
  | "latest-articles"
  | "cta-band"
  | "rich-text"
  | "image-text"
  | "testimonials"
  | "newsletter"
  | "contact-form"
  | "container"
  | "slideshow"
  | "text"
  | "image"
  | "video"
  | "button"
  | "nav-links"
  | "subnav-links"
  | "single-nav-item"
  | "social-links"
  | "single-social-link"
  | "preset-nav"
  | "preset-footer"
  | "article-grid"
  | "article-card"
  | "article-image"
  | "article-title"
  | "article-excerpt"
  | "article-date"
  | "article-tag"
  | "article-body"
  | "product-grid"
  | "product-card"
  | "product-image"
  | "product-title"
  | "product-price"
  | "product-excerpt"
  | "product-category"
  | "product-sku"
  | "product-duration"
  | "product-gallery"
  | "product-description"
  | "product-buy"
  | "booking"
  | "cart-icon"
  | "search";

export interface HomeBlock {
  id: string;
  type: BlockType;
  /** Optional editor-only name shown in Layers and the inspector */
  name?: string;
  visible: boolean;
  order: number;
  /** Block-specific non-text config (counts, layout flags, etc.) */
  config: Record<string, unknown>;
  /** Text fields keyed by lang code */
  translations: Record<string, Record<string, string>>;
  /** For container blocks only — nested child blocks */
  children?: HomeBlock[];
}

/** Settings → Custom Code: global CSS/JS for the site and editor previews. */
export interface CustomCode {
  css: string;
  js: string;
  site_html: string;
}

export interface BlockPattern {
  id: string;
  name: string;
  mode: "home" | "page" | "article" | "product";
  created_at: string;
  block: HomeBlock | PageBlock;
}

export interface AllSettings {
  site: SiteSettingsData | null;
  theme: ThemeSettings | null;
  nav_links: NavLink[] | null;
  footer_links: NavLink[] | null;
  social_links: SocialLink[] | null;
  home_sections: HomeBlock[] | null;
  header_sections: HomeBlock[] | null;
  footer_sections: HomeBlock[] | null;
  article_sections: HomeBlock[] | null;
  shop: ShopSettings | null;
  product_sections: HomeBlock[] | null;
  /** Product Card builder: the listing and search card ([]/null = built-in). */
  product_card?: HomeBlock[] | null;
  languages: Language[] | null;
  ui_strings: Record<string, Record<string, string>> | null;
  custom_code: CustomCode | null;
  /** robots.txt override. Empty/absent = built-in default. */
  robots_txt?: string | null;
  email_status: { provider: string; configured: boolean } | null;
  /** Saved block patterns. Writes never move settings_updated_at. */
  block_patterns?: BlockPattern[] | null;
  /** Global version stamp for optimistic concurrency. Returned by GET, sent back on PUT. */
  settings_updated_at?: string;
}

// ── Shop ──────────────────────────────────────────────────────────────────────

export interface ProductTranslation {
  lang_code: string;
  slug: string;
  title: string;
  excerpt: string;
  description: string;
  meta_title: string;
  meta_description: string;
}
export interface ProductOptionValue {
  key: string;
  sort: number;
  labels: Record<string, string>;
}
export interface ProductOption {
  key: string;
  sort: number;
  names: Record<string, string>;
  values: ProductOptionValue[];
}
export interface ProductVariant {
  id: number;
  sku: string;
  price_minor: number;
  sale_price_minor: number | null;
  vat_rate_bp: number;
  enabled: boolean;
  sort: number;
  value_keys: string[];
}
export interface ProductBooking {
  duration_min: number;
  interval_min: number;
  buffer_after_min: number;
  choose_person: boolean;
  calendars: { calendar_id: number; fee_minor: number }[];
}
export interface Staff {
  id: number;
  calendar_id: number;
  active: boolean;
  image: string;
  sort: number;
  translations: { lang_code: string; name: string; description: string }[];
  /** Set by the client when the profile was saved but the shop sync failed. */
  shop_warning?: string;
}
export interface Product {
  id: number;
  is_featured: boolean;
  published_at: string | null;
  created_at: string;
  updated_at: string;
  translations: ProductTranslation[];
  images: string[];
  category_ids: number[];
  options: ProductOption[];
  variants: ProductVariant[];
  /** Set for an appointment service; null for an ordinary product. */
  booking: ProductBooking | null;
  /** Present on create/update responses when the site rebuild failed. */
  rebuild_warning?: string;
  /** Set by the client when the product was saved but the shop sync failed (502). */
  shop_warning?: string;
}
export interface PaginatedProducts {
  items: Product[];
  total: number;
  page: number;
  limit: number;
}
export interface ProductCategory {
  id: number;
  sort: number;
  translations: { lang_code: string; slug: string; name: string }[];
  /** Products in the category, drafts included (list responses only). */
  product_count?: number;
}
/** Public GET /config/shop. */
export interface ShopConfig {
  catalog: boolean;
  /** The commerce service runs (Orders, Shop settings). */
  commerce: boolean;
  /** Buyers can order: commerce, the catalog and "Sell online" are all on. */
  selling: boolean;
  currency: string;
  default_vat_rate_bp: number;
}
export interface ShopSettings {
  catalog_enabled: boolean;
  /** "Sell online": cart, checkout and orders on the site. Needs the
   *  catalog and the commerce service. */
  selling_enabled?: boolean;
  currency: string;
  default_vat_rate_bp: number;
  /** Receives new-order emails; empty falls back to the site's contact email. */
  owner_email?: string;
}

// ── Commerce (admin, proxied to the shop service) ─────────────────────────────

export type OrderStatus =
  | "awaiting_fulfillment"
  | "shipped"
  | "completed"
  | "cancelled"
  | "refunded";

export interface OrderSummary {
  id: number;
  number: number;
  status: OrderStatus;
  buyer_name: string;
  email: string;
  total_minor: number;
  currency: string;
  payment_method: string;
  created_at: string;
  paid_at: string | null;
  payment_review: boolean;
  /** A card order the gateway has not confirmed yet. */
  awaiting_payment: boolean;
}
export interface PaginatedOrders {
  items: OrderSummary[];
  total: number;
  page: number;
  limit: number;
}
export interface OrderLine {
  title: string;
  sku: string;
  qty: number;
  unit_price_minor: number;
  line_total_minor: number;
  vat_rate_bp: number;
  vat_minor: number;
  variant_id: number;
  product_id: number;
  appointment?: OrderAppointment | null;
}
export interface OrderAppointment {
  id: number;
  calendar_id: number;
  start_utc: string;
  end_utc: string;
  calendar_tz: string;
  buyer_tz: string;
  duration_min: number;
  base_minor: number;
  fee_minor: number;
  status: string;
  pay_by: string | null;
  needs_review: string;
}
export interface OrderEvent {
  from_status: OrderStatus | null;
  to_status: OrderStatus;
  note: string;
  created_at: string;
}
export interface Order {
  id: number;
  number: number;
  token: string;
  status: OrderStatus;
  lang: string;
  currency: string;
  payment_method: string;
  created_at: string;
  buyer: { name: string; email: string; phone: string };
  address: {
    line1: string;
    line2: string;
    city: string;
    postal_code: string;
    country: string;
  };
  note: string;
  shipping_zone: string;
  lines: OrderLine[];
  subtotal_minor: number;
  shipping_minor: number;
  shipping_vat_minor: number;
  vat_total_minor: number;
  total_minor: number;
  internal_note: string;
  paid_at: string | null;
  /** A payment came in after the order was cancelled. */
  payment_review: boolean;
  /** False for orders of bookings only: they go to completed, not shipped. */
  needs_shipping: boolean;
  events: OrderEvent[];
  attempts: PaymentAttempt[];
}
export interface CommerceSettings {
  shipping_vat_rate_bp: number;
  cod_enabled: boolean;
  bank_transfer_enabled: boolean;
  /** Read-only: comes from Folio's shop.currency. */
  currency: string;
}
export interface ShippingZone {
  id: number;
  name: string;
  countries: string[];
  rate_minor: number;
  free_over_minor: number | null;
  sort: number;
}
export interface StockRow {
  /** Set on reads; absent on a PUT response. */
  product_id?: number;
  variant_id: number;
  track_stock: boolean;
  on_hand: number;
  reserved: number;
}

// ── Booking (commerce) ────────────────────────────────────────────────────────
export type RuleType =
  | "date_range"
  | "datetime_range"
  | "months"
  | "weeks"
  | "weekdays"
  | "time_all_week"
  | "time_date_range"
  | "weekday_time";
export interface CalendarRule {
  id?: number;
  position: number;
  type: RuleType;
  title: string;
  priority: number;
  available: boolean;
  from_date?: string;
  to_date?: string;
  from_datetime?: string;
  to_datetime?: string;
  from_time?: string;
  to_time?: string;
  from_month?: number;
  to_month?: number;
  from_week?: number;
  to_week?: number;
  from_weekday?: number;
  to_weekday?: number;
  weekday?: number;
}
export interface BookingCalendar {
  id: number;
  name: string;
  time_zone: string;
  live_appointments: number;
}
export interface BookingSettings {
  hold_minutes: number;
  unpaid_limit_hours: number;
  min_notice_minutes: number;
  max_advance_days: number;
  afternoon_from: string;
  evening_from: string;
  display_time_zone: string;
}
export type AppointmentStatus =
  | "held"
  | "pending"
  | "confirmed"
  | "completed"
  | "cancelled"
  | "expired";
/** One row of the admin appointment list (no contact details). */
export interface AppointmentRow {
  id: number;
  status: AppointmentStatus;
  /** Why it needs a look; "" when it does not. */
  needs_review: string;
  source: string;
  customer_name: string;
  guest: boolean;
  order_id: number | null;
  order_number: number | null;
  order_status: OrderStatus | null;
  payment_state: "paid" | "unpaid" | "review" | "none";
  start_utc: string;
  end_utc: string;
  calendar_tz: string;
  duration_min: number;
  product_id: number;
  product_title: string;
  calendar_id: number;
  qty: number;
}
export interface AppointmentDetail extends AppointmentRow {
  customer_email: string;
  customer_phone: string;
  note: string;
  base_minor: number;
  fee_minor: number;
  pay_by: string | null;
  created_at: string;
}
export interface PaginatedAppointments {
  items: AppointmentRow[];
  total: number;
  page: number;
  limit: number;
}
export interface AppointmentFilters {
  from?: string;
  to?: string;
  product_id?: number;
  calendar_id?: number;
  status?: AppointmentStatus | "";
  review?: boolean;
  sort?: "start_asc" | "start_desc";
  page?: number;
}
export interface NewAppointmentInput {
  product_id: number;
  calendar_id: number;
  start_utc: string;
  customer_name: string;
  customer_email: string;
  customer_phone: string;
  note: string;
  order_id: number | null;
}
/** A bookable start as commerce shows it in a zone. */
export interface BookingSlot {
  start_utc: string;
  end_utc: string;
  local_start: string;
  local_end: string;
  offset: string;
  daypart: string;
}
export interface BookingDay {
  date: string;
  slots: BookingSlot[];
}

/** GET /admin/account */
export interface Account {
  username: string;
  totp_enabled: boolean;
  recovery_codes_left: number;
}
/** POST /admin/account/2fa/setup */
export interface TwoFactorSetup {
  secret: string;
  otpauth_url: string;
  qr_png_base64: string;
}

/** GET /admin/contacts/email-status: can contact notifications be sent? */
export interface ContactEmailStatus {
  provider: string;
  /** The email provider has credentials. */
  configured: boolean;
  /** A contact address (Settings → Email or CONTACT_EMAIL) is set. */
  recipient_set: boolean;
}
