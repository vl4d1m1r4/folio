# Appointment booking — design

Date: 2026-12-16. Status: draft for approval. Builds on the web shop
(`docs/superpowers/specs/2026-12-08-web-shop-design.md`), branch `feat/appointments` cut
from `feat/web-shop`.

Source briefs (client, not in the repo): "Appointment Booking — developer brief" (PDF, 4
pages) and "Build product-based appointment booking" (markdown). Both describe a therapy
practice moving off WordPress + WooCommerce + BookingWP. Their acceptance tests A1–A9 are
reproduced in [Acceptance tests](#acceptance-tests).

## Intent

Let a Folio shop sell **time**: a product can become a bookable appointment, and an
appointment can be tied to a specific staff member. It is a general Folio feature any
install can turn on, not a one-client module; the therapist practice is the first user.

The feature is built in layers, each adding behaviour to the one below, like wrappers:

1. **Product.** What exists: price, VAT, cart, checkout, order.
2. **+ Appointment.** The product is a time slot on a *calendar*: it gains a duration and
   a start interval, the buyer picks a date and a start time, the slot is held while in
   the cart and becomes an appointment record linked to its order line. No shipping.
3. **+ Staff.** The product draws on several calendars that carry a public profile
   (a person). The buyer picks the person first; each person–product pairing can add a
   fee.

**Calendar is the core concept, even for a solo practitioner.** A calendar is the thing
that gets booked: a time zone, availability rules and busy time. Every product that uses
a calendar shares its busy time, so a solo practitioner with a 30- and a 60-minute service
links both to one calendar and cannot be double-booked. A staff member is a calendar with
a profile, not a separate engine.

## Goals

- Per-product "Appointment" switch: duration (minutes), start interval (minutes), linked
  calendars, per-calendar extra fee. Ordinary products are unchanged.
- Calendars with the eight BookingWP-style rule types, priorities and row order, and one
  availability engine used by the calendar view, the time list, holding, checkout and
  admin moves.
- Product-page booking UI (person → date → time, time zone switch, live price), keyboard
  accessible, all labels translatable ui strings.
- Slot held for a configurable time (default 10 min) from "Book" until checkout; atomic,
  overlap-proof across products and carts.
- Each booked slot is its own cart and order line, linked to its own appointment.
- Checkout without shipping/address for an appointments-only cart.
- Offline payment first (unpaid order = booked, auto-released after a configurable limit);
  card payment (stage 3) later plugs into the same "payment confirmed" transition.
- Admin: calendars and rule editor, staff profiles, appointment list with filters, and
  actions (edit, move, cancel, complete).
- Booking emails (placed, confirmed/paid, released for non-payment, cancelled, moved).

## Non-goals (first release)

- Group bookings / capacity above one per slot; quantity above one per line.
- "Any available person" (the buyer always picks when a product has staff).
- Customer self-service reschedule or cancel; customer accounts.
- Staff logins, external calendar sync (Google/ICS), reminders, video-link generation.
- Importing BookingWP/WooCommerce data. Staff, rules and future bookings are entered by
  hand before cutover (consistent with the shop: no WooCommerce importer).
- Variants or options on bookable products (one price per product; see Product).
- Multi-session packages as credits. A package ("4 × 50 min") is an ordinary bookable
  product with the package price: the buyer books only the first session; later
  sessions are agreed between client and staff outside the site (staff may record them
  with "New appointment" so they block time).
- Clinical data of any kind.

## Anti-goals (failure even if it works)

- Two live holds or appointments overlapping on one calendar, under any race.
- A price, duration, start or person taken from the browser instead of recomputed.
- A booking silently moved to another person or time, or a confirmation sent for a slot
  that was released and re-sold.
- A schedule edit that deletes or silently invalidates an existing appointment.
- Public endpoints that leak customer data, rule titles or absence reasons.
- A blog-only or shop-without-booking install behaving differently from today.

## Constraints

- Follows the shop's process split: Folio (`backend/`) owns content and prices; commerce
  (`commerce/`, separate Go module, own SQLite DB) owns carts, orders and now time.
  Commerce must not import `folio/...` and vice versa; shared payloads are duplicated and
  pinned by test vectors.
- The site is static. Staff profiles can be built statically; availability must be
  fetched live from commerce through the existing `/shop/*` proxy.
- Booking is only offered while the shop is *selling* (commerce running,
  `catalog_enabled` and `selling_enabled` on), like `product-buy`.
- Docker image may lack system tzdata: commerce imports `time/tzdata`.
- SQLite: the hold is one `BEGIN IMMEDIATE` transaction, as stock reservation already is.

## Approaches considered

1. **Folio owns content, commerce owns time** — *chosen.* Staff profiles and product
   booking settings (duration, interval, calendar links, fees) live in Folio and travel in
   the catalog push; calendars, rules, the engine, holds and appointments live in commerce
   and are edited through the admin proxy. Matches the existing boundary (Folio: what is
   shown and priced; commerce: what is reserved), lets staff profiles use the media
   library, translations and static rendering, and keeps the atomic check-and-hold in one
   database. Cost: a person is split across two stores, joined by calendar id.
2. **Commerce owns everything.** Rejected: staff photos and translations would need a
   second media and i18n system, and staff cards could not be static or block-rendered.
3. **Folio owns calendars and rules too, synced to commerce.** Rejected: more sync
   surface, and a rule change could only be checked against bookings after the push
   lands, so the admin can't see the effect at save time.
4. **Booking in Folio's backend.** Ruled out early: holds must be atomic with commerce's
   carts, and a cross-process transaction is not available.

Payment, decided: **offline first, card later.** An order with appointments is placed
unpaid; its appointments are *booked immediately* and are released automatically if the
admin hasn't marked the order paid within a configurable limit. Rejected alternatives: an
admin-accepted request (slower for buyers, more admin work) and booked-with-manual-no-show
handling (time stays blocked by non-payers).

## Data model

### Folio (`backend/`, new migration `008_appointments.sql`)

- `products.booking` — nullable JSON, or columns: `booking_enabled` (bool),
  `duration_min` (int, >0), `interval_min` (int, >0), `buffer_after_min` (int, ≥0,
  default 0), `choose_person` (bool: show the person step; true when more than one
  calendar is linked, admin may force it on for one). *Builder's choice of shape.*
- `staff` — `id`, `calendar_id` (commerce calendar id, unique), `active`, `image`
  (media path), `sort`; `staff_translations` — `staff_id`, `lang_code`, `name`,
  `description`. Public: name, image, description only.
- `product_calendars` — `product_id`, `calendar_id`, `fee_minor` (int, default 0),
  `sort`; PK `(product_id, calendar_id)`. A product with booking on must have ≥1 link.

A bookable product has exactly one variant (its base price) and no options; the product
editor hides options and stock for it. Fees are gross amounts in minor units, taxed at
the product's VAT rate.

**Catalog push** gains, per product, `booking: {duration_min, interval_min,
buffer_after_min, calendars: [{calendar_id, fee_minor, active}]}`. Staff `active` travels
here so commerce can refuse new holds on an inactive person without a second sync
channel. Staff profile edits that change `active` trigger a resync of affected products.

**Public endpoints** (build-time `_data` and runtime): `/api/v1/staff` (active staff,
public fields, per language), and product payloads gain `booking` with linked staff ids,
fees and the "from" price (lowest base + fee).

### Commerce (`commerce/`, new migration `004_appointments.sql`)

- `calendars` — `id`, `name` (admin-only label), `time_zone` (IANA), `created_at`.
  Calendars are created in the admin (commerce side); Folio staff reference them.
- `calendar_rules` — `id`, `calendar_id`, `position` (row order), `type`, `title`
  (private), `priority` (int, default 10), `available` (bool), and type-specific fields
  (`from_date`, `to_date`, `from_time`, `to_time`, `from_month`, `to_month`,
  `from_week`, `to_week`, `weekday`, `from_weekday`, `to_weekday`; nulls where unused).
- `booking_settings` (in `settings`) — `hold_minutes` (10), `unpaid_limit_hours` (48),
  `min_notice_minutes` (0), `max_advance_days` (90), `daypart_afternoon_from` ("12:00"),
  `daypart_evening_from` ("17:00"), `display_time_zone` ("Europe/Skopje").
- `appointments` — `id`, `calendar_id`, `product_id`, `variant_id`, `start_utc`,
  `end_utc` (end includes nothing extra; see buffer below), `block_end_utc`
  (`end_utc + buffer_after`), `calendar_tz`, `buyer_tz`, `duration_min`,
  `base_price_minor`, `fee_minor`, `status`, `cart_id` + `cart_line_id` (while held),
  `order_id` + `order_line_id` (once ordered), `hold_expires_at`, `pay_by`,
  `needs_review` (bool + reason: schedule change, late payment), `source` (`site` or
  `admin`), `customer_name`, `customer_email`, `customer_phone` (only for admin-created
  appointments without an order; otherwise the order holds the buyer), `created_at`,
  `updated_at`. `order_id` is nullable: admin-created appointments may have no order.
- `orders` gains `paid_at` use beyond COD (set by "Mark paid") and a flag for an
  unresolved late payment (`payment_review`).
- `cart_items` changes from PK `(cart_id, variant_id)` to its own `id` so two slots of
  one product are two lines; an ordinary product keeps merging by variant (unique
  partial index on `(cart_id, variant_id) WHERE appointment_id IS NULL`). A line may
  carry `appointment_id`.
- `order_lines` gains `appointment_id`.

### Appointment states

`held` → `pending` (order placed, unpaid) → `confirmed` (paid) → `completed`;
`cancelled` from held/pending/confirmed; `expired` when a hold or an unpaid limit runs
out. Only `held`, `pending` and `confirmed` block time. Appointment status is
independent of order status and payment state (a `completed` appointment on a
`processing`/unpaid order is valid).

### Order status and payment

- Payment state is separate from status: an order is *unpaid* until `paid_at` is set.
  "Mark paid" is a new admin action on any order (offline methods); stage 3 card
  payments set it on verified payment. Marking paid confirms the order's `pending`
  appointments (idempotent).
- An order containing only appointments goes `awaiting_fulfillment` → `completed`
  (no `shipped`); a mixed order follows the physical path.
- Cancelling an order cancels its live appointments and frees their time.
- Cancelling a single appointment frees its time and leaves the order and its totals
  unchanged. Refunds are handled outside the platform.

## Availability engine (commerce, pure package `internal/booking`)

Input: calendar rules + time zone, product duration/interval/buffer, blocking intervals
(other live appointments on the calendar), settings, a clock, a query range and a display
zone. Output: start instants (UTC) grouped by local date in the display zone, each with
its daypart.

1. **Resolve rules** per calendar-local day into open minutes: start closed; for each
   minute the covering rule with the lowest priority number wins, ties go to the lower
   row (higher `position`); a rule's `available` sets open/closed. Rules apply in the
   calendar's zone. Month and week ranges repeat every year (BookingWP behaviour);
   ISO weeks. Wrap-around ranges (Nov–Feb, Sat–Mon) are allowed.
2. **Open windows** are maximal open runs. Starts are generated from each window's start
   at `interval_min`, and a start is kept only if `[start, start+duration)` fits in the
   window. The grid is fixed before conflicts are removed.
3. **Remove** starts in the past or earlier than `now + min_notice`, beyond
   `max_advance_days`, and any whose `[start, start+duration+buffer)` overlaps a
   blocking interval. Touching ends do not overlap.
4. **DST**: local wall times that don't exist are skipped; repeated wall times yield two
   distinct instants, shown with their offset.

The same function backs the public month view, the day's times, the hold, checkout
revalidation and admin moves.

## Public API (commerce, under `/shop/api`, via Folio's proxy)

- `GET /booking/days?product=&calendar=&month=YYYY-MM&tz=` → dates with ≥1 start.
- `GET /booking/times?product=&calendar=&date=YYYY-MM-DD&tz=` → starts grouped by
  daypart: `{start_utc, local_start, local_end, offset}`, plus the price breakdown.
- `POST /booking/hold {product, calendar, start_utc, client_key}` → creates/extends the
  cart, adds a line with a `held` appointment, returns line, expiry and price. A repeated
  `client_key` within the hold returns the same hold (double-click safe). Conflict →
  409 `slot_taken` with fresh times for that calendar/date.
- `POST /cart/add` with a bookable variant → 422 `booking_required` (A1: every route).
- Removing a line releases its hold. Public responses never include other buyers' data or
  rule titles; `tz` must be a valid IANA zone.

**Hold transaction:** `BEGIN IMMEDIATE`; load product booking config and calendar
(refuse inactive/unlinked); recompute the start on the engine; check no live appointment
on the calendar overlaps `[start, block_end)`; insert the `held` appointment and cart
line; commit. Holds tied to one cart line; a cart line's own hold doesn't conflict with
itself on revalidation.

## Cart and checkout

- Booking lines show product, person, local date and time range, zone and price
  (base + fee); quantity fixed at 1; the hold expiry is shown and the line greys out
  when expired.
- Checkout revalidates every booking line in the order transaction: a live hold for that
  line passes; an expired hold is re-checked on the engine and re-held if still free,
  otherwise 409 `slot_taken` for that line. Price drift → the existing `cart_changed`
  409 with the new total for approval.
- An appointments-only cart skips address and shipping; buyer name, email and phone
  remain required. Mixed carts ship the physical lines as today.
- Payment methods: a new offline method (e.g. `bank_transfer`, label and instructions as
  settings/ui strings) usable for any cart. **COD is not offered for any cart that
  contains an appointment** (refused on the server too). Card methods arrive with
  stage 3.
- On order: each appointment → `pending`, linked to its order line, `pay_by = min(now +
  unpaid_limit, start)`; snapshot duration, zones and price breakdown.

## Payment, expiry and late payment

- **Marked paid** (admin, offline) or verified card payment (stage 3): `pending` →
  `confirmed`, once; repeated signals are no-ops.
- **Sweeper** (with the existing cart sweep): `held` past `hold_expires_at` → `expired`
  (line stays, needs re-hold); an unpaid order whose `pay_by` has passed is
  **cancelled**: its appointments → `expired` (time released), any stock reserved for
  physical lines is released, and the "cancelled for non-payment" email is sent.
- **Late payment** (marked paid, or a card callback, on an order already cancelled for
  non-payment): nothing is re-booked; the order gets `payment_review`, its appointments
  `needs_review: late_payment`, no confirmation is sent, and any newer booking of that
  time is untouched. The admin resolves it (e.g. "New appointment" or an outside
  refund).

## Admin (Folio admin; commerce data through `/api/v1/admin/shop/*`)

- **Shop → Calendars:** list/create calendars (name, time zone); rule editor per
  calendar (add, edit, delete, drag-reorder; fields shown per type; validation of
  ranges). Saving reports appointments now outside open time; they are kept and flagged
  `needs_review: schedule_changed`.
- **Shop → Staff:** profile (name/description per language, image, active), linked
  calendar, sort. When a product shows the person step, every linked calendar must have
  an active staff profile (product editor validates); a calendar without a profile is
  only usable by a product with no person step. Deactivation hides the person on the site and refuses new holds.
- **Product editor:** "Appointment" section — on/off, duration, interval, buffer,
  linked calendars with fees, "always ask for a person".
- **Shop → Appointments:** list with ID, customer/guest, appointment status, order
  number + status, payment state, date, start, zone, duration, product, person, qty,
  review flag; filters by date range, product, person, status; date sort; pagination;
  links to order and appointment. Actions: edit note, move to another time with the
  same person (engine-checked, atomic; a failed move keeps the original; changing the
  person means cancel + new appointment, so a placed order's price never changes),
  cancel (frees time), mark completed. Refunds are handled outside the platform.
- **New appointment** (admin): product, person, a free time from the same engine
  (atomic, as a hold), customer name/email/phone, optional link to an existing order,
  internal note. Created `confirmed` with `source = admin`. Used for phone bookings,
  later package sessions and moving future bookings over before cutover.
- **Orders:** "Mark paid" action and payment state column; `payment_review` flag shown.
- **Settings → Shop → Booking:** the `booking_settings` above.
- Nav entries appear only while the shop is selling.

## Site

- New block `booking` (Product Layout palette, group "Product", shown while selling;
  three-place rule: `blockShared.tsx` + inspector, `iframeRenderer.ts` with mock staff and
  times, `partials/blocks/booking.njk`). It renders the person list statically (image,
  name, description, fee) and a mount for the calendar; `site-assets/booking.js` wires
  it: person → month calendar (Monday first, prev/next, past and empty days disabled) →
  times grouped Утро/Попладне/Вечер (24 h) → price → "Book" → hold → cart drawer.
  Changing person clears date and time; changing date clears time; changing zone redraws
  the same instants; stale responses are dropped (request sequence number).
- `product-buy` renders nothing for a bookable product; the product card and listings
  show "From …" when fees vary.
- All labels are `booking_*` ui strings (`defaultUIStrings`, `EN_DEFAULTS`,
  Translations tab), Macedonian translations supplied for the client.
- Order page and emails show the appointment details in the buyer's chosen zone.

## Emails and events

New outbox events: `appointment.expired`, `appointment.confirmed`,
`appointment.moved`, `appointment.cancelled`, `appointment.needs_review`. Folio renders
emails from `internal/emails` templates; text is `email_*` ui strings. `order.created`
emails include appointment lines.

## Privacy

Public endpoints return free starts and public staff fields only. Rule titles, admin
notes, customer data and review reasons stay admin-side. Logs never contain buyer
names, emails or appointment details beyond ids.

## Acceptance tests

Engine tests use a fixed clock before the example dates; integration tests drive the
commerce API.

| ID | Case | Expected |
| --- | --- | --- |
| A1 | Add a bookable product without person/time, with an unassigned person, via `/cart/add` or a crafted hold. | Rejected. Ordinary products still work. |
| A2 | Switch from a +300 person to a zero-fee person. | 1,500 → 1,200 ден; date and time cleared; a client-sent price is ignored. |
| A3 | Overlapping priority-10 rules, reordered; then a priority-5 closure. | Lower row wins; priority 5 wins in either position. |
| A4 | Wednesday 17:00–20:00, interval 30: 30-min and 50-min services; book 50 min at 17:30; close the date. | 30-min: 17:00…19:30; 50-min ends at 19:00; after booking the 30-min keeps 17:00, 18:30, 19:00, 19:30; closed date has no starts. |
| A5 | Two carts hold overlapping times on one calendar across two products, concurrently. | Exactly one succeeds; another calendar stays bookable. |
| A6 | Display zone across midnight; both DST transitions. | Same instants regroup by date and daypart; missing times absent; repeated times distinct. |
| A7 | Guest pays (marked paid twice). | One confirmed appointment on the right line; findable by date, product, person. |
| A8 | Unpaid order expires (cancelled), slot re-booked, first order marked paid late. | Newer booking intact; earlier order flagged `payment_review`, no confirmation sent. |
| A9 | Move into an occupied time, then cancel the original. | Move fails, original kept; cancellation frees only time the schedule still allows. |

Plus: catalog payload and booking fields pinned by shared test vectors in both modules;
a blog-only and a shop-without-booking install unchanged.

## Delivery stages (on `feat/appointments`)

1. **Engine + calendars:** `internal/booking`, rules storage, admin calendar/rule
   editor, A3, A4, A6.
2. **Product + staff config:** Folio migration, staff admin, product booking section,
   catalog push, public staff endpoint.
3. **Hold + cart:** booking API, hold transaction, cart line changes, `booking` block and
   `booking.js`, A1, A2, A5.
4. **Checkout + orders:** no-shipping checkout, offline method, pending/confirmed,
   sweeper, late payment, emails, A7, A8.
5. **Appointments admin:** list, filters, move/cancel/complete, A9.

## Calls made by the designer (check these)

- Hold 10 min, unpaid limit 48 h (capped at the start time), min notice 0, booking window
  90 days, buffer 0 — all settings.
- Dayparts: Утро before 12:00, Попладне 12:00–17:00, Вечер from 17:00 (settings).
- Month and week ranges repeat yearly; ISO weeks.
- Bookable products have one variant and no options; fee taxed at the product VAT rate.
- New offline payment method (`bank_transfer`) with instructions text as a setting.
- Expired holds can be revived at checkout if the time is still free.
- Admin moves stay with the same person; changing person is cancel + new appointment.
- The person step requires a staff profile on every linked calendar.
- Admin-created appointments are `confirmed` immediately and may have no order.

## Decided by the owner (2026-12-16)

- Layered feature: product → appointment → staff; a calendar is the bookable unit,
  even for a solo practitioner.
- Folio owns content and prices, commerce owns time.
- Offline payment first; unpaid orders are booked at once and cancelled after a
  configurable limit; "Mark paid" in the admin; card payment later.
- No COD for carts with appointments.
- Cancelling a single appointment leaves the order; refunds outside the platform.
- "New appointment" in the admin.
- Packages are ordinary bookable products; only the first session is booked.

## Psihomedika migration: gaps outside this design

Seen on psihomedika.com (2026-12-16) and not covered here; each is its own piece of
work before that site can move: gift therapy vouchers; the member discount for a
partner organisation (coupons/discounts); redirects from old URLs, including Cyrillic
product slugs; a cookie-consent banner with categories and the Facebook pixel; doctor
and therapist listing pages (custom pages by hand, or generated from staff profiles);
the WordPress customer login (registration closed; accounts are a non-goal); how video
links reach clients; the "No Preference" therapist option, which the brief removes.
The live checkout and payment methods could not be seen and must be confirmed with the
client.

## Left to the builder

Exact column shapes, endpoint names, the rule editor's UI, the cart drawer layout for
booking lines, email wording, and the split of the engine into functions.
