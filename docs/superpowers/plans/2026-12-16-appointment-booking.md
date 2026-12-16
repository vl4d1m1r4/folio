# Appointment Booking Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Let a Folio shop sell time: a product can be a bookable appointment on a calendar, optionally offered by several staff members, booked from the product page, held in the cart, paid offline, and managed in the admin.

**Architecture:** A pure scheduling package in commerce (`commerce/internal/booking`) turns a calendar's rules into open windows and bookable starts. Commerce stores calendars, rules, holds and appointments next to the cart, so a slot is checked and held in one `BEGIN IMMEDIATE` transaction. Folio stores staff profiles and each product's booking settings and pushes them to commerce in the existing catalog sync. The static site gets a `booking` block wired by `site-assets/booking.js` against new `/shop/api/booking/*` endpoints. The admin gets Calendars, Staff and Appointments pages through the existing `/api/v1/admin/shop/*` proxy.

**Tech Stack:** Go 1.25 / Echo v4 / SQLite (`modernc.org/sqlite`) in `backend/` and `commerce/`, React 19 + TanStack Query + Tailwind v4 (admin), Eleventy 3 + Nunjucks + Tailwind v3 (site), browser ES modules, `node --test`.

**Spec:** `docs/superpowers/specs/2026-12-16-appointment-booking-design.md`. Read it whole before starting. The shop it builds on is described in `docs/superpowers/specs/2026-12-08-web-shop-design.md` and in CLAUDE.md ("Product catalog", "Commerce").

## Global Constraints

- All work stays on branch `feat/appointments` (cut from `feat/web-shop`). Never merge or push to `main`.
- `commerce/` must not import `folio/...` and `backend/` must not import `folio-commerce/...`. The catalog payload's new `booking` object is duplicated in `backend/internal/commerce/client.go` and `commerce/internal/store/catalog.go` and pinned by the same JSON test vector in both modules (Task 5).
- Commerce conventions: raw SQL, embedded numbered migrations in `commerce/internal/db/migrations/`, JSON errors `{"error": "<message>", "code": "<code>"}`, every write transaction is `BEGIN IMMEDIATE` (the DSN already sets `_txlock=immediate`). Folio conventions: CLAUDE.md "Backend conventions".
- Times: commerce stores instants as RFC3339 UTC strings (`2026-12-16T16:30:00Z`). Calendar rules are wall-clock values in the calendar's IANA zone. Commerce imports `_ "time/tzdata"` in `cmd/commerce/main.go` so zones load in the Docker image.
- Money: integer minor units. A booking line's unit price = the variant's unit price (sale price if set) + the calendar's `fee_minor` for that product; VAT is computed on that total at the variant's VAT rate. Quantity of a booking line is always 1.
- **Never trust the browser:** start time, calendar, price, duration and availability are recomputed on the server on hold, on checkout and on every admin change. Client-sent prices are ignored.
- Rule resolution: start closed; for each moment the covering rule with the **lowest `priority` number** wins (default `10`); on equal priority the rule **lower in the list (higher `position`) wins**; the winner's `available` decides open or closed.
- Start grid: starts are counted from the beginning of each open window at the product's `interval_min`, in real elapsed time, before any conflict is removed; a start is kept only if `[start, start + duration)` fits inside the window. A start is removed if it is before `now + min_notice`, after `now + max_advance_days`, or if `[start, start + duration + buffer_after)` overlaps a blocking interval. Touching ends don't overlap.
- Blocking appointments: `status = 'pending' OR status = 'confirmed' OR (status = 'held' AND hold_expires_at > now)`, on the same calendar, any product. Different calendars never block each other.
- Appointment statuses: `held`, `pending`, `confirmed`, `completed`, `cancelled`, `expired`. Order payment state is `paid_at` (null = unpaid), independent of order status.
- Booking settings (commerce `settings` table, keys and defaults): `booking_hold_minutes` = `10`, `booking_unpaid_limit_hours` = `48`, `booking_min_notice_minutes` = `0`, `booking_max_advance_days` = `90`, `booking_afternoon_from` = `12:00`, `booking_evening_from` = `17:00`, `booking_display_time_zone` = `Europe/Skopje`, `bank_transfer_enabled` = `false`.
- `pay_by` for a pending appointment = the earlier of `order created_at + booking_unpaid_limit_hours` and the appointment's start.
- Cash on delivery is refused for any cart that contains a booking line (`422 method_unavailable`), on the server and hidden on the site.
- An order whose lines are all booking lines needs no address and no shipping zone; its shipping is 0 and its status path is `awaiting_fulfillment` → `completed` (`cancelled` from `awaiting_fulfillment`).
- Privacy: public endpoints return free starts and public staff fields only, never rule titles, customer data, notes or review reasons. Never log buyer names, emails or appointment times; log ids only.
- UI strings: every new visible site or email string is a ui string added to `defaultUIStrings` in `backend/cmd/server/main.go`, `EN_DEFAULTS` in `site/src/_data/i18n.js` and the admin Translations tab, with the English value given in this plan (email strings also go in `emails.Defaults`). The client's Macedonian wording is entered on the Translations tab, not in code.
- Block rules (CLAUDE.md "Block system"): the `booking` block lives in three places; the canvas never calls the API; `elementId` and `customClass` go on the same element in the template and in `iframeRenderer.ts`.
- Admin: API calls through `adminApi.*`, commerce data under query keys `["admin", "shop", ...]`, colors through CSS variables. The new nav entries (Calendars, Staff, Appointments) show only while `/config/shop` reports `selling`.
- Commits: Conventional Commits, scopes `backend`, `admin`, `site`, `commerce`; end every message with `Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>`.

## Fixtures used by many tests

- Test clock: `2026-12-01T09:00:00Z` unless a test says otherwise.
- Calendar zone `Europe/Skopje` (UTC+1 in winter, UTC+2 from 2027-03-28 03:00 local to 2027-10-31 03:00 local).
- "Wednesday shift": rule `{type: weekday_time, weekday: 3, from_time: "17:00", to_time: "20:00", priority: 10, available: true}`. Wednesday 2026-12-16 is the example date.
- Services: "30-min" = duration 30, interval 30; "50-min" = duration 50, interval 30; base price 120000 (1,200 ден), VAT 1800; Therapist A fee 30000, Therapist B fee 0.

## Local Instance Testing

Every task that changes something a person can see is checked on the local instance (`scripts/local-instance.sh start`, commerce on :18090), with throwaway Playwright scripts kept in the session scratchpad and never committed. The check steps below say what to look at. Email is unconfigured locally, so emails show up as `[email skipped] to=… subject=…` lines in `.local/server.log`.

## Review Focus

1. **Two buyers press "Book" on overlapping times with the same person at the same moment** (different products, different carts). Exactly one hold succeeds; the other gets 409 `slot_taken`; a second calendar stays bookable. Pinned in Task 10 (`TestHold_ConcurrentOverlapAcrossProducts`).
2. **A buyer double-clicks "Book", or retries after a network error.** One hold and one cart line, not two. Pinned in Task 10 (`TestHold_SameClientKeyReturnsSameHold`).
3. **The hold expires while the buyer fills in checkout, and someone else takes the time.** Checkout answers 409 `slot_taken` naming the line and places no order; if nobody took it, checkout re-holds and succeeds. Pinned in Task 14 (`TestPlaceOrder_ExpiredHoldTaken`, `TestPlaceOrder_ExpiredHoldStillFree`).
4. **The admin edits a schedule so that existing bookings fall outside open hours.** No appointment is deleted or moved; each affected future one is flagged `schedule_changed` and the save response lists them. Pinned in Task 3 (`TestReplaceRules_FlagsAffectedAppointments`).
5. **A visitor in another time zone, and both clock changes.** Days and dayparts follow the chosen zone for the same instants; the missing spring hour offers nothing; the repeated autumn hour offers two distinct starts with different offsets. Pinned in Task 2 (`TestGroup_DisplayZoneAcrossMidnight`, `TestStarts_SpringForward`, `TestStarts_FallBack`).

---

# Stage 1 — Engine and calendars

### Task 1: Rule model and open windows (`commerce/internal/booking`)

**Files:**
- Create: `commerce/internal/booking/rules.go`, `commerce/internal/booking/windows.go`
- Test: `commerce/internal/booking/rules_test.go`, `commerce/internal/booking/windows_test.go`

**Interfaces:**
- Produces:
  ```go
  package booking
  type RuleType string
  const (
      DateRange     RuleType = "date_range"      // FromDate..ToDate, whole days, inclusive
      DateTimeRange RuleType = "datetime_range"  // FromDateTime..ToDateTime ("2006-01-02T15:04"), one block
      Months        RuleType = "months"          // FromMonth..ToMonth (1-12), whole months, every year, may wrap
      Weeks         RuleType = "weeks"           // FromWeek..ToWeek (ISO 1-53), whole weeks, every year, may wrap
      Weekdays      RuleType = "weekdays"        // FromWeekday..ToWeekday (1=Mon..7=Sun), whole days, may wrap
      TimeAllWeek   RuleType = "time_all_week"   // FromTime..ToTime every day
      TimeDateRange RuleType = "time_date_range" // FromTime..ToTime on each day FromDate..ToDate
      WeekdayTime   RuleType = "weekday_time"    // FromTime..ToTime every Weekday
  )
  type Rule struct {
      ID        int64    `json:"id"`
      Position  int      `json:"position"`
      Type      RuleType `json:"type"`
      Title     string   `json:"title"`
      Priority  int      `json:"priority"`
      Available bool     `json:"available"`
      // One field per line in the code; JSON tag = snake_case name with omitempty
      // (from_date, to_date, from_datetime, to_datetime, from_time, to_time,
      // from_month, to_month, from_week, to_week, from_weekday, to_weekday, weekday).
      FromDate, ToDate         string // "2006-01-02"
      FromDateTime, ToDateTime string // "2006-01-02T15:04"
      FromTime, ToTime         string // "15:04"; "24:00" allowed as ToTime
      FromMonth, ToMonth       int    // 1-12
      FromWeek, ToWeek         int    // ISO 1-53
      FromWeekday, ToWeekday   int    // 1=Mon..7=Sun
      Weekday                  int
  }
  type Interval struct{ Start, End time.Time } // half-open [Start, End), UTC
  // ValidateRule returns "" or the name of the first invalid field
  // ("type", "priority", "from_date", "to_time", ...).
  func ValidateRule(r Rule) string
  // OpenWindows resolves rules (in loc) over [from, to) into maximal open
  // intervals, sorted, as UTC instants.
  func OpenWindows(rules []Rule, loc *time.Location, from, to time.Time) []Interval
  ```

- [ ] **Step 1: Write the failing tests**

`rules_test.go`, table test `TestValidateRule`: each type with its fields valid → `""`; `priority` < 0 → `"priority"`; `from_time` "25:00" → `"from_time"`; `to_time` ≤ `from_time` on `weekday_time` → `"to_time"`; `to_date` before `from_date` on `date_range` → `"to_date"`; `from_month` 13 → `"from_month"`; `weekday` 0 → `"weekday"`; `to_datetime` ≤ `from_datetime` → `"to_datetime"`; unknown type → `"type"`. Wrapping ranges (`months` 11→2, `weekdays` 6→1, `weeks` 50→3) are valid.

`windows_test.go` (loc = Europe/Skopje; `w(day, "17:00", "20:00")` builds the expected UTC interval):
- `TestOpenWindows_StartsClosed`: no rules → empty.
- `TestOpenWindows_WednesdayShift`: Wednesday shift over 2026-12-14..2026-12-21 → exactly `[2026-12-16T16:00Z, 2026-12-16T19:00Z)`.
- `TestOpenWindows_SplitShiftAndBreak`: `time_all_week` 09:00–17:00 (pos 0) + `time_all_week` 12:00–13:00 available=false (pos 1) → 09:00–12:00 and 13:00–17:00 each day.
- `TestOpenWindows_LowerRowWins` (A3): Wednesday shift at pos 0 + `date_range` 2026-12-16..2026-12-16 closed priority 10 at pos 1 → no window on 12-16; same rules with positions swapped → 17:00–20:00 window on 12-16.
- `TestOpenWindows_LowerPriorityNumberWins` (A3): the closure at priority 5 closes 12-16 in either position.
- `TestOpenWindows_MonthsWrap`: `months` 11→2 open all day + nothing else → open on 2026-12-31 and 2027-01-15, closed on 2027-03-01.
- `TestOpenWindows_WeeksISO`: `weeks` 53→53 open: 2026 has ISO week 53 (2026-12-28..2027-01-03) → open on 2027-01-02, closed on 2027-01-04.
- `TestOpenWindows_WeekdaysWrap`: `weekdays` 6→1 → open Sat, Sun, Mon; closed Tue.
- `TestOpenWindows_DateTimeRangeAcrossMidnight`: `datetime_range` 2026-12-16T22:00..2026-12-17T02:00 → one window `[21:00Z, 01:00Z)`.
- `TestOpenWindows_MergesAdjacent`: two touching rules 09–12 and 12–15 → one window 09–15.
- `TestOpenWindows_DSTDayLength`: `time_all_week` 00:00–24:00 on 2027-03-28 → window length 23 h; on 2027-10-31 → 25 h.

- [ ] **Step 2: Run the tests and see them fail**

Run: `cd commerce && go test ./internal/booking/`
Expected: FAIL (package has no Go files / undefined: OpenWindows).

- [ ] **Step 3: Implement `ValidateRule` and `OpenWindows`**

Approach for `OpenWindows`, which the tests don't fully determine:
```
for each calendar-local date d from the local date of `from` to the local date of `to`:
    segs = []
    for each rule r (any order):
        for each local [startMin, endMin) on d that r covers (0..1440; a datetime_range
            contributes the part of its span that falls on d):
            segs += (startMin, endMin, r.Priority, r.Position, r.Available)
    boundaries = sorted unique {0, 1440, every startMin/endMin}
    for each consecutive [a, b) of boundaries:
        winner = covering seg with min Priority, then max Position
        open if winner exists and winner.Available
    convert each open [a, b) to instants with time.Date(y, m, d, a/60, a%60, 0, 0, loc) and
        likewise for b (b = 1440 → next day 00:00); a wall time that doesn't exist is
        normalised forward by Go
merge touching/overlapping intervals, clip to [from, to), return in UTC
```
Day-of-week uses ISO numbering (Monday = 1); ISO weeks via `t.ISOWeek()`.

- [ ] **Step 4: Run the tests and see them pass**

Run: `cd commerce && go test ./internal/booking/`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add commerce/internal/booking
git commit -m "feat(commerce): resolve calendar rules into open windows"
```

### Task 2: Starts, conflicts and grouping by display zone

**Files:**
- Create: `commerce/internal/booking/starts.go`, `commerce/internal/booking/group.go`
- Test: `commerce/internal/booking/starts_test.go`, `commerce/internal/booking/group_test.go`

**Interfaces:**
- Consumes: `Interval`, `OpenWindows` (Task 1).
- Produces:
  ```go
  type Service struct{ Duration, Interval, BufferAfter time.Duration }
  type Policy struct {
      Now        time.Time
      MinNotice  time.Duration
      MaxAdvance time.Duration // 0 = unlimited
  }
  // Starts returns the bookable starts (UTC, ascending) for the service in the
  // windows, after removing busy intervals and the policy limits.
  func Starts(windows []Interval, svc Service, busy []Interval, p Policy) []time.Time
  // Fits reports whether [start, start+svc.Duration) lies inside one window and
  // start is on that window's grid. Used for checks of a requested start.
  func Fits(windows []Interval, svc Service, start time.Time) bool
  type Dayparts struct{ AfternoonFrom, EveningFrom int } // minutes after local midnight
  type Slot struct {
      Start      time.Time `json:"start_utc"`
      End        time.Time `json:"end_utc"`
      LocalStart string    `json:"local_start"` // "13:30"
      LocalEnd   string    `json:"local_end"`   // "14:00"
      Offset     string    `json:"offset"`      // "+01:00"
      Daypart    string    `json:"daypart"`     // "morning" | "afternoon" | "evening"
  }
  type Day struct {
      Date  string `json:"date"` // "2006-01-02" in the display zone
      Slots []Slot `json:"slots"`
  }
  // Group arranges starts by local date in display, in order.
  func Group(starts []time.Time, svc Service, display *time.Location, dp Dayparts) []Day
  ```

- [ ] **Step 1: Write the failing tests**

`starts_test.go` (Policy.Now = test clock, Europe/Skopje, windows from `OpenWindows` with the Wednesday shift on 2026-12-16):
- `TestStarts_WednesdayExample` (A4): 30-min → local 17:00, 17:30, 18:00, 18:30, 19:00, 19:30; 50-min → 17:00, 17:30, 18:00, 18:30, 19:00.
- `TestStarts_BookingKeepsGrid` (A4): busy `[17:30, 18:20)` local; 30-min → 17:00, 18:30, 19:00, 19:30.
- `TestStarts_TouchingEndsAllowed`: busy `[17:30, 18:00)`; 30-min keeps 17:00 and 18:00.
- `TestStarts_BufferAfter`: buffer 10 min, busy `[18:00, 18:30)`; 30-min removes 17:30 (17:30–18:10 overlaps) and keeps 17:00.
- `TestStarts_ClosedDate` (A4): windows with a priority-5 closure on 12-16 → no starts.
- `TestStarts_PastAndMinNotice`: Now = 2026-12-16T16:40Z (17:40 local), MinNotice 30 min → first start 18:30.
- `TestStarts_MaxAdvance`: Now = test clock, MaxAdvance 10 days → nothing on 12-16.
- `TestStarts_SpringForward`: `time_all_week` 00:00–06:00 on 2027-03-28, 30-min service, Policy.Now 2027-03-01 → starts at local 00:00, 00:30, 01:00, 01:30, 03:00, 03:30, …, 05:30 (no 02:xx).
- `TestStarts_FallBack`: same rule on 2027-10-31 → local 02:00 and 02:30 each appear twice, the two 02:00 instants are `00:00Z` and `01:00Z`.
- `TestFits`: 50-min at 19:00 → true; at 19:30 → false; at 17:10 → false (off grid).

`group_test.go`:
- `TestGroup_Dayparts`: Dayparts{720, 1020}; starts 11:30, 12:00, 16:30, 17:00 local → morning, afternoon, afternoon, evening; `LocalStart`/`LocalEnd` "13:30"/"14:00" for a 13:30 30-min start; `Offset` "+01:00".
- `TestGroup_DisplayZoneAcrossMidnight` (A6): a calendar start at 2026-12-16T00:30 Europe/Skopje (2026-12-15T23:30Z) displayed in `America/New_York` lands in Day "2026-12-15" at "18:30", daypart "evening"; displayed in Europe/Skopje lands in "2026-12-16" at "00:30", "morning".
- `TestGroup_RepeatedHourDistinct` (A6): the two fall-back 02:00 starts in Europe/Skopje give two slots with offsets "+02:00" and "+01:00".

- [ ] **Step 2: Run the tests and see them fail**

Run: `cd commerce && go test ./internal/booking/`
Expected: FAIL (undefined: Starts).

- [ ] **Step 3: Implement `Starts`, `Fits` and `Group`**

Generate candidates per window with `t := w.Start; t.Add(svc.Duration) <= w.End; t = t.Add(svc.Interval)` (instant arithmetic, which is what makes the DST tests pass), then filter by policy and by overlap with `busy` extended by `BufferAfter`. Daypart from the local minute of the start in the display zone.

- [ ] **Step 4: Run the tests and see them pass**

Run: `cd commerce && go test ./internal/booking/`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add commerce/internal/booking
git commit -m "feat(commerce): generate bookable starts and group them by display zone"
```

### Task 3: Calendars, rules and booking settings in the commerce store and admin API

**Files:**
- Create: `commerce/internal/db/migrations/004_calendars.sql`, `commerce/internal/store/calendars.go`, `commerce/internal/store/booking_settings.go`, `commerce/internal/api/admin_booking.go`
- Modify: `commerce/internal/api/admin.go` (register), `commerce/cmd/commerce/main.go` (`_ "time/tzdata"`)
- Test: `commerce/internal/store/calendars_test.go`, `commerce/internal/api/admin_booking_test.go`

**Interfaces:**
- Consumes: `booking.Rule`, `booking.ValidateRule`, `booking.OpenWindows`, `booking.Dayparts` (Tasks 1–2).
- Produces:
  ```go
  // migration 004_calendars.sql
  // calendars(id INTEGER PK, name TEXT NOT NULL, time_zone TEXT NOT NULL, created_at TEXT NOT NULL)
  // calendar_rules(id INTEGER PK, calendar_id INTEGER NOT NULL REFERENCES calendars(id) ON DELETE CASCADE,
  //   position INTEGER NOT NULL, type TEXT NOT NULL, title TEXT NOT NULL DEFAULT '', priority INTEGER NOT NULL DEFAULT 10,
  //   available INTEGER NOT NULL, from_date, to_date, from_datetime, to_datetime, from_time, to_time TEXT,
  //   from_month, to_month, from_week, to_week, from_weekday, to_weekday, weekday INTEGER)
  // appointments(id INTEGER PK, calendar_id INTEGER NOT NULL REFERENCES calendars(id), product_id INTEGER NOT NULL,
  //   variant_id INTEGER NOT NULL, start_utc TEXT NOT NULL, end_utc TEXT NOT NULL, block_end_utc TEXT NOT NULL,
  //   calendar_tz TEXT NOT NULL, buyer_tz TEXT NOT NULL DEFAULT '', duration_min INTEGER NOT NULL,
  //   base_price_minor INTEGER NOT NULL DEFAULT 0, fee_minor INTEGER NOT NULL DEFAULT 0, status TEXT NOT NULL,
  //   source TEXT NOT NULL DEFAULT 'site', client_key TEXT, cart_id INTEGER, hold_expires_at TEXT,
  //   order_id INTEGER, order_line_id INTEGER, pay_by TEXT, needs_review TEXT NOT NULL DEFAULT '',
  //   customer_name, customer_email, customer_phone TEXT NOT NULL DEFAULT '', note TEXT NOT NULL DEFAULT '',
  //   created_at TEXT NOT NULL, updated_at TEXT NOT NULL)
  // INDEX appointments(calendar_id, start_utc); INDEX appointments(order_id); UNIQUE(cart_id, client_key)
  // settings rows: the booking_* and bank_transfer_enabled defaults from Global Constraints

  type Calendar struct {
      ID       int64  `json:"id"`
      Name     string `json:"name"`
      TimeZone string `json:"time_zone"`
      LiveAppointments int `json:"live_appointments"` // filled by ListCalendars
  }
  func (s *Store) ListCalendars(ctx context.Context) ([]Calendar, error)
  func (s *Store) CreateCalendar(ctx context.Context, name, tz string) (Calendar, error)   // ErrInvalidTimeZone
  func (s *Store) UpdateCalendar(ctx context.Context, id int64, name, tz string) (Calendar, error)
  func (s *Store) DeleteCalendar(ctx context.Context, id int64) error // ErrCalendarInUse when it has live or future appointments
  func (s *Store) CalendarRules(ctx context.Context, calendarID int64) ([]booking.Rule, error) // by position
  // ReplaceRules replaces the calendar's whole rule list (positions = slice order)
  // and flags every live appointment starting after at that no longer fits an
  // open window, returning their ids.
  func (s *Store) ReplaceRules(ctx context.Context, calendarID int64, rules []booking.Rule, at time.Time) (flagged []int64, err error)
  // *RuleError{Index int; Field string} for an invalid rule

  type BookingSettings struct {
      HoldMinutes, UnpaidLimitHours, MinNoticeMinutes, MaxAdvanceDays int
      AfternoonFrom, EveningFrom string // "12:00", "17:00"
      DisplayTimeZone string
  }   // JSON keys: hold_minutes, unpaid_limit_hours, min_notice_minutes, max_advance_days, afternoon_from, evening_from, display_time_zone
  func (s *Store) BookingSettings(ctx context.Context) (BookingSettings, error)
  func (s *Store) UpdateBookingSettings(ctx context.Context, b BookingSettings) (BookingSettings, error) // *FieldError
  func (b BookingSettings) Dayparts() booking.Dayparts
  ```
  Admin routes (under `/internal/admin`, proxied as `/api/v1/admin/shop/...`):
  `GET /booking/calendars`, `POST /booking/calendars {name,time_zone}`, `PUT /booking/calendars/:id`, `DELETE /booking/calendars/:id` (409 `calendar_in_use`), `GET /booking/calendars/:id/rules` → `{"rules": [...]}`, `PUT /booking/calendars/:id/rules {"rules": [...]}` → `{"rules": [...], "flagged": [ids]}` (422 `invalid_rule` with `index`, `field`), `GET /booking/settings`, `PUT /booking/settings`.

- [ ] **Step 1: Write the failing tests**

`calendars_test.go`:
- `TestCreateCalendar_RejectsUnknownZone`: `"Mars/Base"` → `ErrInvalidTimeZone`.
- `TestReplaceRules_OrderAndRoundTrip`: save 3 rules, read back in the same order with positions 0,1,2 and every field intact.
- `TestReplaceRules_InvalidRuleChangesNothing`: second rule invalid → `*RuleError{Index: 1, Field: "to_time"}`, earlier rules unchanged.
- `TestReplaceRules_FlagsAffectedAppointments` (Review Focus 4): calendar with the Wednesday shift and a `confirmed` appointment 2026-12-16 17:30–18:20 (inserted directly); replace rules with a closure of 12-16 → returns its id, appointment status still `confirmed`, `needs_review = "schedule_changed"`; a past appointment and a `cancelled` one are not flagged.
- `TestDeleteCalendar_InUse`: calendar with a `pending` future appointment → `ErrCalendarInUse`.
- `TestBookingSettings_DefaultsAndValidation`: defaults equal Global Constraints; `evening_from` before `afternoon_from` → `*FieldError{"evening_from"}`; unknown zone → `display_time_zone`; `hold_minutes` 0 → `hold_minutes`.

`admin_booking_test.go` (with the internal auth helper the existing admin tests use): `TestAdminCalendars_CRUD`, `TestAdminRules_PutReturnsFlagged`, `TestAdminRules_InvalidRule422` (body has `code: "invalid_rule", index, field`), `TestAdminBookingSettings_RoundTrip`.

- [ ] **Step 2: Run and see them fail**

Run: `cd commerce && go test ./internal/store/ ./internal/api/ -run 'Calendar|Rules|BookingSettings'`
Expected: FAIL (undefined).

- [ ] **Step 3: Implement the migration, store and handlers**

"Fits an open window" for flagging uses `booking.OpenWindows` over the appointment's local day and checks `[start_utc, end_utc)` lies inside one window (the grid is not checked: an admin-placed time stays valid).

- [ ] **Step 4: Run and see them pass**

Run: `cd commerce && go vet ./... && go test -race ./...`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add commerce
git commit -m "feat(commerce): calendars, availability rules and booking settings"
```

### Task 4: Admin — Calendars page and rule editor

**Files:**
- Create: `admin/src/pages/admin/CalendarsPage.tsx`, `admin/src/pages/admin/CalendarEditPage.tsx`, `admin/src/components/admin/booking/RuleEditor.tsx`, `admin/src/components/admin/booking/ruleFields.ts`
- Modify: `admin/src/api/types.ts`, `admin/src/api/client.ts`, `admin/src/App.tsx` (routes `calendars`, `calendars/:id`), `admin/src/layouts/AdminLayout.tsx` (nav)
- Test: `admin/tests/ruleFields.test.ts`

**Interfaces:**
- Consumes: the Task 3 admin routes.
- Produces:
  ```ts
  // types.ts
  export type RuleType = "date_range" | "datetime_range" | "months" | "weeks" | "weekdays" | "time_all_week" | "time_date_range" | "weekday_time";
  export interface CalendarRule { id?: number; position: number; type: RuleType; title: string; priority: number; available: boolean;
    from_date?: string; to_date?: string; from_datetime?: string; to_datetime?: string; from_time?: string; to_time?: string;
    from_month?: number; to_month?: number; from_week?: number; to_week?: number; from_weekday?: number; to_weekday?: number; weekday?: number }
  export interface BookingCalendar { id: number; name: string; time_zone: string; live_appointments: number }
  export interface BookingSettings { hold_minutes: number; unpaid_limit_hours: number; min_notice_minutes: number; max_advance_days: number; afternoon_from: string; evening_from: string; display_time_zone: string }
  // client.ts (adminApi)
  listCalendars(): Promise<BookingCalendar[]>; createCalendar(b: {name: string; time_zone: string}): Promise<BookingCalendar>;
  updateCalendar(id: number, b: {name: string; time_zone: string}): Promise<BookingCalendar>; deleteCalendar(id: number): Promise<void>;
  getCalendarRules(id: number): Promise<CalendarRule[]>; putCalendarRules(id: number, rules: CalendarRule[]): Promise<{rules: CalendarRule[]; flagged: number[]}>;
  getBookingSettings(): Promise<BookingSettings>; putBookingSettings(b: BookingSettings): Promise<BookingSettings>;
  // ruleFields.ts
  export const RULE_TYPE_LABELS: Record<RuleType, string>; // "Date range", "Date range with time", "Range of months", "Range of weeks", "Range of days", "Recurring time, all week", "Recurring time, date range", "Individual weekday"
  export function ruleFields(type: RuleType): (keyof CalendarRule)[];
  export function blankRule(type: RuleType, position: number): CalendarRule; // priority 10, available true
  ```
  Query keys: `["admin","shop","calendars"]`, `["admin","shop","calendars",id,"rules"]`, `["admin","shop","booking-settings"]`.

- [ ] **Step 1: Write the failing test**

`ruleFields.test.ts`: `ruleFields("weekday_time")` deep-equals `["weekday","from_time","to_time"]`; `ruleFields("date_range")` → `["from_date","to_date"]`; `ruleFields("datetime_range")` → `["from_datetime","to_datetime"]`; `ruleFields("time_date_range")` → `["from_date","to_date","from_time","to_time"]`; `blankRule("months", 3)` has `priority: 10, available: true, position: 3`.

- [ ] **Step 2: Run and see it fail**

Run: `cd admin && npm test`
Expected: FAIL (cannot find module ruleFields).

- [ ] **Step 3: Implement the helpers, API calls and pages**

Calendars page: list (name, zone, live appointments), create form (zone `<select>` from `Intl.supportedValuesOf("timeZone")`, default `Europe/Skopje`), delete (shows the 409 message). Calendar edit page: name/zone, then `RuleEditor` — one row per rule with type select, only `ruleFields(type)` inputs, title, priority, Available Yes/No, up/down and drag reorder, delete, "Add rule"; one Save that PUTs the whole list; after save, when `flagged` is non-empty, a warning listing "N existing appointments are now outside open hours and are flagged for review". Rule titles are labelled "Private note". Nav: a "Calendars" link in the Shop section, shown only while `useShopConfig().data?.selling`.

- [ ] **Step 4: Run tests and type check**

Run: `cd admin && npm test && npm run build`
Expected: PASS, no type errors.

- [ ] **Step 5: Local check**

On the local instance with the shop selling: create calendar "Therapist A" (Europe/Skopje), add the Wednesday shift and a 12-16 closure at priority 10 below it, save, reload: rules persist in order; move the closure above, save; delete a rule; an invalid row (to before from) shows the field error and saves nothing.

- [ ] **Step 6: Commit**

```bash
git add admin
git commit -m "feat(admin): calendars and availability rule editor"
```

# Stage 2 — Staff and product booking settings

### Task 5: Booking settings in the catalog payload (commerce side)

**Files:**
- Create: `commerce/internal/db/migrations/005_catalog_booking.sql`, `commerce/internal/store/catalog_booking.go`
- Modify: `commerce/internal/store/catalog.go` (`CatalogProduct`, `PutProduct`, `PutCatalog`, `DeleteProduct`)
- Test: `commerce/internal/store/catalog_booking_test.go`, `commerce/internal/api/catalog_test.go`

**Interfaces:**
- Produces:
  ```go
  // 005: catalog_booking(product_id INTEGER PK, duration_min, interval_min, buffer_after_min INTEGER NOT NULL, choose_person INTEGER NOT NULL)
  //      catalog_booking_calendars(product_id INTEGER NOT NULL, calendar_id INTEGER NOT NULL, fee_minor INTEGER NOT NULL,
  //        active INTEGER NOT NULL, sort INTEGER NOT NULL, PRIMARY KEY(product_id, calendar_id))
  type CatalogBookingCalendar struct {
      CalendarID int64 `json:"calendar_id"`
      FeeMinor   int64 `json:"fee_minor"`
      Active     bool  `json:"active"`
  }
  type CatalogBooking struct {
      DurationMin    int                      `json:"duration_min"`
      IntervalMin    int                      `json:"interval_min"`
      BufferAfterMin int                      `json:"buffer_after_min"`
      ChoosePerson   bool                     `json:"choose_person"`
      Calendars      []CatalogBookingCalendar `json:"calendars"`
  }
  // CatalogProduct gains: Booking *CatalogBooking `json:"booking,omitempty"`
  type ProductBooking struct { ProductID int64; CatalogBooking }
  func (s *Store) ProductBooking(ctx context.Context, productID int64) (*ProductBooking, error)   // nil, nil when not bookable
  func productBookingTx(ctx context.Context, q rowsQueryer, productID int64) (*ProductBooking, error)
  // CalendarLink finds the link for (product, calendar); ok false when unlinked or inactive.
  func (p *ProductBooking) CalendarLink(calendarID int64) (CatalogBookingCalendar, bool)
  ```
  Shared test vector (both modules, byte-for-byte): `{"product_id":7,"variants":[{"variant_id":70,"sku":"S30","titles":{"mk":"Кратко советување"},"price_minor":120000,"sale_price_minor":null,"vat_rate_bp":1800,"enabled":true,"published_at":"2026-11-01T00:00:00Z"}],"booking":{"duration_min":30,"interval_min":30,"buffer_after_min":0,"choose_person":true,"calendars":[{"calendar_id":1,"fee_minor":30000,"active":true},{"calendar_id":2,"fee_minor":0,"active":true}]}}`

- [ ] **Step 1: Write the failing tests**

`TestCatalogBooking_VectorRoundTrip`: unmarshal the vector into `CatalogProduct`, `PutProduct`, `ProductBooking(7)` equals the vector's booking; `json.Marshal` of the decoded struct equals the vector. `TestCatalogBooking_RemovedWhenAbsent`: re-put product 7 without `booking` → `ProductBooking(7)` is nil. `TestCatalogBooking_PutCatalogReplacesAll` and `TestCatalogBooking_DeleteProduct`. API: `TestPutProduct_WithBooking` (PUT `/internal/catalog/products/7` with the vector → 204, stored); `TestPutProduct_BookingInvalid` (duration 0 → 422 `invalid_booking`).

- [ ] **Step 2: Run and see them fail**

Run: `cd commerce && go test ./internal/store/ ./internal/api/ -run Booking`
Expected: FAIL.

- [ ] **Step 3: Implement** — write the two booking tables inside the same transactions as the variants.

- [ ] **Step 4: Run and see them pass**

Run: `cd commerce && go vet ./... && go test -race ./...`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add commerce
git commit -m "feat(commerce): accept product booking settings in the catalog sync"
```

### Task 6: Staff profiles in Folio

**Files:**
- Create: `backend/internal/db/migrations/008_booking.sql`, `backend/internal/models/staff.go`, `backend/internal/models/repository_staff.go`, `backend/internal/api/handlers/staff.go`, `site/src/_data/staff.js`
- Modify: `backend/cmd/server/main.go` (routes)
- Test: `backend/internal/models/repository_staff_test.go`, `backend/internal/api/handlers/staff_test.go`

**Interfaces:**
- Produces:
  ```go
  // 008_booking.sql (also used by Task 7):
  // staff(id INTEGER PK AUTOINCREMENT, calendar_id INTEGER NOT NULL UNIQUE, active INTEGER NOT NULL DEFAULT 1,
  //   image TEXT NOT NULL DEFAULT '', sort INTEGER NOT NULL DEFAULT 0, created_at, updated_at DATETIME DEFAULT CURRENT_TIMESTAMP)
  // staff_translations(staff_id INTEGER NOT NULL REFERENCES staff(id) ON DELETE CASCADE, lang_code TEXT NOT NULL,
  //   name TEXT NOT NULL DEFAULT '', description TEXT NOT NULL DEFAULT '', PRIMARY KEY(staff_id, lang_code))
  // product_booking(product_id INTEGER PK REFERENCES products(id) ON DELETE CASCADE, duration_min, interval_min,
  //   buffer_after_min INTEGER NOT NULL, choose_person INTEGER NOT NULL DEFAULT 0)
  // product_calendars(product_id INTEGER NOT NULL REFERENCES products(id) ON DELETE CASCADE, calendar_id INTEGER NOT NULL,
  //   fee_minor INTEGER NOT NULL DEFAULT 0, sort INTEGER NOT NULL DEFAULT 0, PRIMARY KEY(product_id, calendar_id))
  type StaffTranslation struct { LangCode, Name, Description string } // json: lang_code, name, description
  type Staff struct {
      ID int64 `json:"id"`; CalendarID int64 `json:"calendar_id"`; Active bool `json:"active"`
      Image string `json:"image"`; Sort int `json:"sort"`; Translations []StaffTranslation `json:"translations"`
  }
  type PublicStaff struct {
      ID int64 `json:"id"`; CalendarID int64 `json:"calendar_id"`; Name string `json:"name"`
      Description string `json:"description"`; Image *CoverImage `json:"image"`
  }
  func (r *Repository) ListStaff(ctx context.Context) ([]Staff, error)            // by sort, id
  func (r *Repository) GetStaff(ctx context.Context, id int64) (*Staff, error)    // ErrNotFound
  func (r *Repository) StaffByCalendar(ctx context.Context) (map[int64]Staff, error)
  func (r *Repository) CreateStaff(ctx context.Context, s Staff) (int64, error)   // ErrDuplicate on calendar_id
  func (r *Repository) UpdateStaff(ctx context.Context, s Staff) error
  func (r *Repository) DeleteStaff(ctx context.Context, id int64) error
  func (r *Repository) ListPublicStaff(ctx context.Context, lang, fallbackLang string) ([]PublicStaff, error) // active only
  func (r *Repository) ProductIDsUsingCalendar(ctx context.Context, calendarID int64) ([]int64, error)
  ```
  Routes: admin `GET/POST /admin/staff`, `GET/PUT/DELETE /admin/staff/:id`; public `GET /api/v1/staff?lang=` (empty list while the catalog is off). A save or delete that changes `active` or `calendar_id` calls `syncProduct` for every product from `ProductIDsUsingCalendar` (old and new calendar) and triggers a site rebuild; a sync failure answers 502 with the existing resync message, like product saves.

- [ ] **Step 1: Write the failing tests**

Repository: `TestStaff_CRUDAndTranslations`, `TestStaff_DuplicateCalendar` (`ErrDuplicate`), `TestListPublicStaff_ActiveOnlyWithFallback` (inactive hidden; missing `sq` name falls back to the default language). Handlers: `TestCreateStaff_Validation` (calendar_id ≤ 0 → 422; no name in the default language → 422), `TestUpdateStaff_DeactivateResyncsProducts` (fake syncer records product ids linked to the calendar), `TestPublicStaff_CatalogOff` (empty `[]`), `TestPublicStaff_NoPrivateFields` (JSON has only id, calendar_id, name, description, image).

- [ ] **Step 2: Run and see them fail**

Run: `cd backend && go test ./internal/models/ ./internal/api/handlers/ -run Staff`
Expected: FAIL.

- [ ] **Step 3: Implement** — `staff.js` fetches `/api/v1/staff?lang=<lang>` for every language, keyed by language, like `products.js`.

- [ ] **Step 4: Run and see them pass**

Run: `cd backend && go vet ./... && go test ./...`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add backend site/src/_data/staff.js
git commit -m "feat(backend): staff profiles linked to booking calendars"
```

### Task 7: Product booking settings, validation, sync and public payload

**Files:**
- Modify: `backend/internal/models/products.go`, `backend/internal/models/repository_products.go`, `backend/internal/api/handlers/products.go` (`validateProduct`), `backend/internal/api/handlers/commerce_sync.go` (`buildCatalogProduct`), `backend/internal/commerce/client.go`
- Test: `backend/internal/models/repository_products_test.go`, `backend/internal/api/handlers/products_test.go`, `backend/internal/api/handlers/commerce_sync_test.go`, `backend/internal/commerce/client_test.go`

**Interfaces:**
- Consumes: Task 6 tables and `StaffByCalendar`; the Task 5 vector.
- Produces:
  ```go
  type ProductCalendar struct { CalendarID int64 `json:"calendar_id"`; FeeMinor int64 `json:"fee_minor"` }
  type ProductBooking struct {
      DurationMin int `json:"duration_min"`; IntervalMin int `json:"interval_min"`
      BufferAfterMin int `json:"buffer_after_min"`; ChoosePerson bool `json:"choose_person"`
      Calendars []ProductCalendar `json:"calendars"` // display order
  }
  // Product gains Booking *ProductBooking `json:"booking"` (nil = ordinary product)
  type PublicBookingPerson struct {
      CalendarID int64 `json:"calendar_id"`; StaffID int64 `json:"staff_id"`; Name string `json:"name"`
      Description string `json:"description"`; Image *CoverImage `json:"image"`; FeeMinor int64 `json:"fee_minor"`
  }
  type PublicBooking struct {
      DurationMin int `json:"duration_min"`; ChoosePerson bool `json:"choose_person"`
      CalendarID int64 `json:"calendar_id,omitempty"` // the single calendar when !ChoosePerson
      People []PublicBookingPerson `json:"people"`   // active staff only, link order
  }
  // PublicProduct gains Booking *PublicBooking `json:"booking"`; for a bookable product
  // PriceMinMinor/PriceMaxMinor include the lowest/highest fee among the shown people.
  // commerce.CatalogProduct gains Booking *CatalogBooking (same shape as Task 5).
  ```

- [ ] **Step 1: Write the failing tests**

- `TestProductBooking_RoundTrip` (repository): create/update/read a product with booking and two calendars in order; update with `Booking: nil` removes both tables' rows.
- `TestValidateProduct_Booking` table: duration 0 or > 1440 → `"booking.duration_min"`; interval < 5 → `"booking.interval_min"`; buffer > 240 → `"booking.buffer_after_min"`; no calendars → `"booking.calendars"`; duplicate calendar → `"booking.calendars"`; fee < 0 → `"booking.fee_minor"`; options present or more than one variant → `"booking.variants"`.
- `TestUpdateProduct_BookingPersonStepNeedsStaff`: `choose_person` true (or two calendars) and a linked calendar without a staff profile → 422 naming that calendar.
- `TestBuildCatalogProduct_Booking`: product 7 with Therapist A (calendar 1, fee 30000) and B (calendar 2, fee 0), both staff active → `json.Marshal(buildCatalogProduct(...))` equals the Task 5 vector byte-for-byte (`TestCatalogVector_Booking` in `client_test.go` pins the same string); with B's staff inactive → B's `active` false; `choose_person` is true whenever there are two or more calendars.
- `TestPublicProduct_BookingPeopleAndFromPrice`: the public product lists A and B with names in the requested language and fees; `price_min_minor` 120000, `price_max_minor` 150000; with A inactive, A is absent and both are 120000 (A2's 1,500 → 1,200 relies on these values).

- [ ] **Step 2: Run and see them fail**

Run: `cd backend && go test ./internal/... -run 'Booking|CatalogVector'`
Expected: FAIL.

- [ ] **Step 3: Implement**

- [ ] **Step 4: Run and see them pass**

Run: `cd backend && go vet ./... && go test ./...`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add backend
git commit -m "feat(backend): product booking settings, synced to commerce and published"
```

### Task 8: Admin — Staff pages and the product "Appointment" section

**Files:**
- Create: `admin/src/pages/admin/StaffPage.tsx`, `admin/src/pages/admin/StaffEditPage.tsx`, `admin/src/components/admin/booking/ProductBookingSection.tsx`, `admin/src/components/admin/booking/bookingProduct.ts`
- Modify: `admin/src/pages/admin/ProductEditPage.tsx`, `admin/src/api/types.ts`, `admin/src/api/client.ts`, `admin/src/App.tsx`, `admin/src/layouts/AdminLayout.tsx`
- Test: `admin/tests/bookingProduct.test.ts`

**Interfaces:**
- Consumes: Task 6 routes, Task 7 `Product.booking`, `adminApi.listCalendars` (Task 4).
- Produces:
  ```ts
  export interface Staff { id: number; calendar_id: number; active: boolean; image: string; sort: number; translations: {lang_code: string; name: string; description: string}[] }
  export interface ProductBooking { duration_min: number; interval_min: number; buffer_after_min: number; choose_person: boolean; calendars: {calendar_id: number; fee_minor: number}[] }
  // Product gains booking: ProductBooking | null
  adminApi.listStaff / getStaff / createStaff / updateStaff / deleteStaff
  // bookingProduct.ts
  export function defaultBooking(): ProductBooking; // {30, 30, 0, false, []}
  export function needsPersonStep(b: ProductBooking): boolean; // choose_person || calendars.length > 1
  export function calendarsMissingStaff(b: ProductBooking, staff: Staff[]): number[];
  ```
  Query keys: `["admin","staff"]`, `["admin","staff",id]`.

- [ ] **Step 1: Write the failing test** — `needsPersonStep` true for two calendars or `choose_person`; `calendarsMissingStaff` returns `[2]` when calendar 2 has no profile; `defaultBooking()` values as above.

- [ ] **Step 2: Run and see it fail** — `cd admin && npm test` → FAIL.

- [ ] **Step 3: Implement**

Staff list (image, name, calendar, active) and edit page (per-language name/description, image from the media picker, calendar select from `listCalendars`, active toggle, sort). Product editor: an "Appointment" switch; when on, the options/variants editor and stock are hidden, and the section shows duration, interval, buffer, "Always ask the customer to choose a person", and a list of linked calendars, each with a fee (in the shop currency) and up/down order; it warns inline when `calendarsMissingStaff` is non-empty and the person step is on. Nav: "Staff" under Shop, shown while selling.

- [ ] **Step 4: Tests and type check** — `cd admin && npm test && npm run build` → PASS.

- [ ] **Step 5: Local check** — create staff "Therapist A"/"Therapist B" on two calendars; make product "Кратко советување" bookable (30/30) with A (+300) and B (0); save → commerce has the booking (`scripts/local-instance.sh sql` or the commerce DB); the public product JSON shows both people and prices 1,200–1,500; deactivating B removes B from the public JSON after save.

- [ ] **Step 6: Commit**

```bash
git add admin
git commit -m "feat(admin): staff profiles and product appointment settings"
```

# Stage 3 — Holding a slot and the cart

### Task 9: Public availability endpoints

**Files:**
- Create: `commerce/internal/store/availability.go`, `commerce/internal/api/booking.go`
- Modify: `commerce/internal/api/server.go` (register)
- Test: `commerce/internal/store/availability_test.go`, `commerce/internal/api/booking_test.go`

**Interfaces:**
- Consumes: Tasks 1–3, 5.
- Produces:
  ```go
  type AvailabilityQuery struct {
      ProductID, CalendarID int64
      From, To              time.Time      // UTC range to search
      Display               *time.Location
      Now                   time.Time
      Admin                 bool           // admin: no min notice, no max advance
      ExcludeAppointmentID  int64          // a move ignores the appointment being moved
  }
  // Availability returns the grouped free slots; ErrNotBookable when the product
  // has no booking or the calendar is not an active link of it.
  func (s *Store) Availability(ctx context.Context, q AvailabilityQuery) ([]booking.Day, error)
  func availabilityTx(ctx context.Context, q rowsQueryer, aq AvailabilityQuery) ([]booking.Day, error) // shared with holds and moves
  func busyIntervals(ctx context.Context, q rowsQueryer, calendarID int64, from, to, now time.Time, excludeID int64) ([]booking.Interval, error)
  ```
  Public routes:
  - `GET /shop/api/booking/days?product=&calendar=&month=2026-12&tz=Europe/Skopje` → `{"month":"2026-12","tz":"…","days":["2026-12-16", …]}` (local dates in `tz` with at least one start).
  - `GET /shop/api/booking/times?product=&calendar=&date=2026-12-16&tz=` → `{"date":"…","tz":"…","slots":[Slot…],"price":{"base_minor":120000,"fee_minor":30000,"total_minor":150000},"currency":"MKD"}`.
  - Missing/invalid `tz` → 422 `invalid_time_zone`; unknown or unlinked product/calendar, inactive person or shop not selling → 404 `not_bookable`. Responses carry `Cache-Control: no-store`.

- [ ] **Step 1: Write the failing tests**

Store: `TestAvailability_WednesdayExample` (product 30-min and 50-min on one calendar, A4 values through the store); `TestAvailability_SharedCalendarAcrossProducts` (a `confirmed` 50-min appointment at 17:30 on product P2 removes 17:30 and 18:00 for product P1 on the same calendar; another calendar is unaffected); `TestAvailability_ExpiredHoldDoesNotBlock` (`held` with `hold_expires_at` in the past); `TestAvailability_InactiveLink` → `ErrNotBookable`.
API: `TestBookingDays_Month` (December 2026 with the Wednesday shift → every Wednesday from 12-02, none before the clock), `TestBookingTimes_PriceBreakdown` (calendar 1 → 150000, calendar 2 → 120000), `TestBookingTimes_InvalidTZ`, `TestBookingTimes_NoPrivateData` (response has no `title`, `customer_*`, `note`).

- [ ] **Step 2: Run and see them fail** — `cd commerce && go test ./... -run 'Availability|BookingDays|BookingTimes'` → FAIL.

- [ ] **Step 3: Implement** — search range for `days` is the month in `tz` widened by one day each side, then grouped and filtered to the month; policy from `BookingSettings`.

- [ ] **Step 4: Run and see them pass** — `cd commerce && go vet ./... && go test -race ./...` → PASS.

- [ ] **Step 5: Commit**

```bash
git add commerce
git commit -m "feat(commerce): public availability endpoints for booking"
```

### Task 10: Cart lines with holds

**Files:**
- Create: `commerce/internal/db/migrations/006_cart_lines.sql`, `commerce/internal/store/holds.go`
- Modify: `commerce/internal/store/cart.go`, `commerce/internal/api/cart.go`, `commerce/internal/api/booking.go`
- Test: `commerce/internal/store/holds_test.go`, `commerce/internal/api/cart_test.go`, `commerce/internal/api/booking_test.go`

**Interfaces:**
- Consumes: `availabilityTx`, `busyIntervals`, `booking.Fits`, `ProductBooking`.
- Produces:
  ```go
  // 006: rebuild cart_items as (id INTEGER PK, cart_id INTEGER NOT NULL REFERENCES carts(id) ON DELETE CASCADE,
  //   variant_id INTEGER NOT NULL, qty INTEGER NOT NULL, seen_price_minor INTEGER NOT NULL, seen_available INTEGER NOT NULL,
  //   added_at TEXT, appointment_id INTEGER REFERENCES appointments(id)), copying rows;
  //   CREATE UNIQUE INDEX cart_items_variant ON cart_items(cart_id, variant_id) WHERE appointment_id IS NULL;
  //   order_lines ADD COLUMN appointment_id INTEGER
  var (
      ErrBookingRequired = errors.New("product needs a booking")  // ordinary add of a bookable variant
      ErrNotBookable     = errors.New("not bookable")
  )
  type SlotTakenError struct{ LineID int64 } // LineID 0 on a hold
  type HoldInput struct {
      CartID    int64 // 0 = create a cart
      ProductID, CalendarID int64
      Start     time.Time
      BuyerTZ   string
      ClientKey string // 8..64 chars, from the browser, per attempt
      Now       time.Time
  }
  type Hold struct {
      CartID int64; CartToken string // token only when a cart was created
      LineID, AppointmentID int64
      Start, End, ExpiresAt time.Time
      BaseMinor, FeeMinor int64
  }
  func (s *Store) HoldSlot(ctx context.Context, in HoldInput) (Hold, error)
  func (s *Store) RemoveCartLine(ctx context.Context, cartID, lineID int64, at time.Time) error // deletes a held appointment; ErrNotInCart
  // CartLine gains: LineID int64; Booking *LineBooking
  type LineBooking struct {
      AppointmentID, CalendarID int64
      Start, End time.Time; CalendarTZ, BuyerTZ string; DurationMin int
      FeeMinor int64; Status string; ExpiresAt *time.Time
      Live bool // status held and not expired at the read time
  }
  // For booking lines UnitPriceMinor includes FeeMinor.
  ```
  Public routes: `POST /shop/api/booking/hold {product, calendar, start_utc, tz, client_key}` → 201 `{"line_id","appointment_id","start_utc","end_utc","expires_at","price":{…},"cart":CartResponse}`, sets the cart cookie when new; 409 `slot_taken` with `"slots"` = fresh times for that calendar and date in `tz`; 404 `not_bookable`. `DELETE /shop/api/cart/lines/:line_id` → the cart. `POST /cart/items` with a bookable variant → 422 `booking_required`; `PATCH/DELETE /cart/items/:variant_id` only touch non-booking lines. `CartLineJSON` gains `line_id` and `booking` (`{appointment_id, calendar_id, start_utc, end_utc, calendar_tz, buyer_tz, duration_min, fee_minor, expires_at, live}`); `CartResponse` gains `needs_shipping` (any non-booking line) and `has_booking`.

- [ ] **Step 1: Write the failing tests**

- `TestHold_CreatesHeldAppointment`: new cart, line qty 1, appointment `held`, `hold_expires_at` = now + 10 min, price 150000 for calendar 1.
- `TestHold_ConcurrentOverlapAcrossProducts` (A5, Review Focus 1): 20 goroutines, half holding P1 30-min 17:30 and half P2 50-min 17:00 on calendar 1, separate carts → exactly one success, the rest `*SlotTakenError`; a parallel hold on calendar 2 at 17:30 succeeds.
- `TestHold_SameClientKeyReturnsSameHold` (Review Focus 2): same cart + key twice → same `LineID`/`AppointmentID`, one cart line.
- `TestHold_RejectsOffGridPastInactiveUnlinked` (A1): an off-grid start (17:10), a past start, a calendar not linked to the product and an inactive link each → `ErrNotBookable`; a valid start that is busy → `*SlotTakenError`.
- `TestHold_TwoSlotsSameProductAreTwoLines`: two holds of P1 at 17:00 and 18:30 → two lines, two appointments.
- `TestAddToCart_BookableVariantRefused` (A1): `AddToCart` with P1's variant → `ErrBookingRequired`; an ordinary product still merges into one line.
- `TestRemoveCartLine_ReleasesHold`: after removal the time is offered again.
- `TestMigration006_KeepsExistingCartItems` (in `internal/db/migrate_internal_test.go` style): rows inserted under 005 survive with ids.
- API: `TestHoldEndpoint_SlotTakenReturnsFreshSlots`, `TestCartItems_BookingRequired422`, `TestCartResponse_BookingLineShape` (`needs_shipping` false for a booking-only cart; `booking.live` true).

- [ ] **Step 2: Run and see them fail** — `cd commerce && go test ./... -run 'Hold|BookableVariant|RemoveCartLine|Migration006|CartResponse'` → FAIL.

- [ ] **Step 3: Implement `HoldSlot`**

In one transaction: if `ClientKey` already has an appointment in this cart, return it; load `ProductBooking`, the link (`ErrNotBookable` if missing/inactive) and the calendar; build windows for the start's local day and check `booking.Fits` and the policy; check no blocking appointment overlaps `[start, start+duration+buffer)` (`*SlotTakenError` if one does); create the cart if needed; insert the `held` appointment (`block_end_utc` = end + buffer, prices snapshotted) and its cart line; touch the cart.

- [ ] **Step 4: Run and see them pass** — `cd commerce && go vet ./... && go test -race ./...` → PASS.

- [ ] **Step 5: Commit**

```bash
git add commerce
git commit -m "feat(commerce): hold booking slots as their own cart lines"
```

### Task 11: Folio proxy guard and booking ui strings

**Files:**
- Modify: `backend/internal/api/handlers/shop_proxy.go`, `backend/cmd/server/main.go` (`defaultUIStrings`), `site/src/_data/i18n.js` (`EN_DEFAULTS`), the admin Translations tab source (where the `cart_*` keys are listed), `site/lib/shopData.js` (`SHOP_STRING_PREFIXES` gains `"booking_"`)
- Test: `backend/internal/api/handlers/shop_proxy_test.go`, `site/lib/shopData.test.js`

**Interfaces:**
- Produces: `e.POST("/shop/api/booking/hold", shop, with(cartLimit)...)` (same 60/min per IP as cart adds). ui strings (English defaults):
  `booking_instruction` "Choose a person and book a time", `booking_person` "Therapist", `booking_person_placeholder` "Choose…", `booking_date` "Date", `booking_time` "Time", `booking_time_zone` "Time zone", `booking_morning` "Morning", `booking_afternoon` "Afternoon", `booking_evening` "Evening", `booking_price` "Price", `booking_book` "Book appointment", `booking_prev_month` "Previous month", `booking_next_month` "Next month", `booking_no_times` "No free times on this day.", `booking_no_days` "No free days this month.", `booking_loading` "Loading…", `booking_slot_taken` "This time is no longer available. Please choose another.", `booking_hold_expires` "Reserved until {time}", `booking_hold_expired` "Reservation expired — choose the time again.", `booking_error` "Booking is not available right now.", `booking_duration` "{minutes} min", `booking_with` "with {name}".

- [ ] **Step 1: Write the failing tests** — `TestShopProxy_HoldIsRateLimited` (61st POST from one IP in a minute → 429; `GET /shop/api/booking/times` not limited); `shopStrings` keeps a `booking_*` key.

- [ ] **Step 2: Run and see them fail** — `cd backend && go test ./internal/api/handlers/ -run Hold` and `cd site && npm test` → FAIL.

- [ ] **Step 3: Implement**

- [ ] **Step 4: Run and see them pass** — `cd backend && go test ./...`; `cd site && npm test` → PASS.

- [ ] **Step 5: Commit**

```bash
git add backend site admin
git commit -m "feat: rate-limit booking holds and add booking ui strings"
```

### Task 12: The `booking` block on the product page

**Files:**
- Create: `site/src/_includes/partials/blocks/booking.njk`, `site/src/site-assets/booking-core.js`, `site/src/site-assets/booking.js`, `admin/src/components/admin/wysiwyg/BookingInspector.tsx`
- Modify: `admin/src/components/admin/blockShared.tsx`, `admin/src/components/admin/wysiwyg/iframeRenderer.ts`, `site/src/product.njk` (dispatch, and the default layout at line ~212 renders `booking` instead of `product-buy` for a bookable product), `site/src/_includes/partials/blocks/product-buy.njk` (render nothing when `_productCtx.booking`), `site/src/_includes/layouts/base.njk` (load `booking.js` on pages that contain the block, via the import map), `site/tailwind.config.js` if new dynamic classes
- Test: `site/lib/bookingCore.test.js`

**Interfaces:**
- Consumes: Task 7 `product.booking`, Task 9/10 endpoints, Task 11 strings, `createSequencer` and `formatMoney` from `shop-core.js`.
- Produces:
  ```js
  // booking-core.js (pure)
  export function monthGrid(month /* "2026-12" */) // → array of weeks, Monday first; each cell {date: "2026-12-01"|null}
  export function shiftMonth(month, delta)         // "2026-12", 1 → "2027-01"
  export function groupByDaypart(slots)            // → {morning: [...], afternoon: [...], evening: [...]} keeping order
  export function slotLabel(slot)                  // "13:30–14:00", plus " (+01:00)" when another slot in the list has the same local_start
  export function totalPrice(base, fee)            // base + fee
  export function initialZone(saved, fallback)     // a valid saved IANA zone, else fallback
  ```
  Block config: `{elementId, customClass}`; palette group "Product" in the Product Layout builder, shown only while selling (like `product-buy`). The rendered block carries `data-booking` JSON: product id, duration, `choose_person`, single `calendar_id`, people (id, name, fee), base price, currency, display zone default from `/config/shop` (add `booking_display_time_zone` to the `/config/shop` response in this task), strings.

- [ ] **Step 1: Write the failing test** — `monthGrid("2026-12")`: first week is `[null, "2026-12-01", …, "2026-12-06"]` (1 Dec 2026 is a Tuesday), 5 weeks; `shiftMonth("2026-12", 1)` → `"2027-01"`; `groupByDaypart` keeps order; `slotLabel` adds the offset only for repeated local times; `initialZone("Mars/Base","Europe/Skopje")` → `"Europe/Skopje"`.

- [ ] **Step 2: Run and see it fail** — `cd site && npm test` → FAIL.

- [ ] **Step 3: Implement**

Template: instruction line, person `<select>` with an empty first option and "Name (+300 ден)" labels (omitted when `choose_person` is false), a time-zone `<select>` (filled by JS from `Intl.supportedValuesOf("timeZone")`, saved in `localStorage` key `folio_booking_tz`), a calendar container, a times container, price line and the Book button (disabled), with `aria-live` status text. `booking.js`: person change → clear date/time, fetch `days` for the month, update price; month nav; date click → fetch `times`; time click → select (`aria-pressed`); zone change → refetch the current month/date and keep the selected instant if it still exists; every fetch goes through a sequencer so stale answers are dropped; Book → `POST hold` with a fresh `client_key` per selection (reused on retry of the same selection) → open the cart drawer (call the existing `shop.js` drawer API); 409 → keep the person, show `booking_slot_taken`, redraw times from `slots`. Keyboard: calendar days are buttons in a grid with arrow-key movement; times are buttons. Canvas: `iframeRenderer.ts` draws the same markup from a mock (two people, one month with a few free days, three slots), with no network calls.

- [ ] **Step 4: Run tests and builds** — `cd site && npm test`; `cd admin && npm run build`; site build against the local instance → PASS, no build errors.

- [ ] **Step 5: Local check** (A2 and the journey): on the product page pick Therapist A → price 1,500 ден; pick a Wednesday → times grouped Morning/Afternoon/Evening; switch to Therapist B → date and time cleared, price 1,200; change zone to America/New_York → the same instants move to their New York dates; Book → drawer shows the line; tab through the whole form by keyboard; in the Product Layout builder the block appears in the "Product" group and the canvas shows the mock.

- [ ] **Step 6: Commit**

```bash
git add site admin
git commit -m "feat(site): booking block with person, calendar, times and time zone"
```

### Task 13: Booking lines in the cart drawer and cart page

**Files:**
- Modify: `site/src/site-assets/shop.js`, `site/src/site-assets/shop-core.js`, `site/src/cart.njk` if it holds markup
- Test: `site/lib/shopCore.test.js`

**Interfaces:**
- Consumes: Task 10 `CartLineJSON.line_id`/`booking`, `DELETE /cart/lines/:id`.
- Produces: `export function lineKey(item)` (`"l" + line_id` for booking lines, `"v" + variant_id` otherwise) and `export function bookingSummary(item, staffNames, lang, tz)` → `{title, person, date, time, zone, expires}` in `shop-core.js`.

- [ ] **Step 1: Write the failing test** — `lineKey` for both kinds; `bookingSummary` formats 2026-12-15T12:30Z in Europe/Skopje as date "15.12.2026" (`mk` locale) and time "13:30–14:00", and returns `expires` only while `live`.

- [ ] **Step 2: Run and see it fail** — `cd site && npm test` → FAIL.

- [ ] **Step 3: Implement** — booking lines show product, person, date, time range, zone and price; no quantity controls; Remove calls `DELETE /cart/lines/:id`; a live hold shows `booking_hold_expires` with the local expiry time; an expired one shows `booking_hold_expired` (the line stays, checkout will re-check it).

- [ ] **Step 4: Run** — `cd site && npm test` → PASS.

- [ ] **Step 5: Local check** — two holds of the same product at different times show as two lines; removing one frees its time on the product page; after waiting out a 1-minute hold (set `booking_hold_minutes` to 1 on the local instance) the line shows the expired message.

- [ ] **Step 6: Commit**

```bash
git add site
git commit -m "feat(site): show booking lines in the cart"
```

# Stage 4 — Checkout, orders and payment

### Task 14: Checkout with booking lines, bank transfer and no shipping

**Files:**
- Create: `commerce/internal/db/migrations/007_orders_booking.sql`
- Modify: `commerce/internal/store/orders.go` (`PlaceOrder`, `OrderLine`, `Order`), `commerce/internal/store/settings.go`, `commerce/internal/store/orders_admin.go` (`transitions`), `commerce/internal/api/checkout.go`
- Test: `commerce/internal/store/orders_test.go`, `commerce/internal/api/checkout_test.go`

**Interfaces:**
- Produces:
  ```go
  // 007: orders ADD COLUMN payment_review INTEGER NOT NULL DEFAULT 0
  const PaymentMethodBankTransfer = "bank_transfer"
  // ShopSettings gains BankTransferEnabled bool `json:"bank_transfer_enabled"`;
  // PaymentMethods() lists "cod" then "bank_transfer" when enabled;
  // UpdateSettings takes it too (PUT /internal/admin/settings gains bank_transfer_enabled).
  // OrderLine gains Appointment *OrderAppointment `json:"appointment,omitempty"`
  type OrderAppointment struct {
      ID int64 `json:"id"`; CalendarID int64 `json:"calendar_id"`
      Start string `json:"start_utc"`; End string `json:"end_utc"`
      CalendarTZ string `json:"calendar_tz"`; BuyerTZ string `json:"buyer_tz"`
      DurationMin int `json:"duration_min"`; BaseMinor int64 `json:"base_minor"`; FeeMinor int64 `json:"fee_minor"`
      Status string `json:"status"`; PayBy *string `json:"pay_by"`; NeedsReview string `json:"needs_review"`
  }
  // Order gains PaymentReview bool `json:"payment_review"`; NeedsShipping bool `json:"needs_shipping"`.
  // PlaceOrder: COD with any booking line → ErrMethodUnavailable; address/zone only
  // required when a non-booking line exists (else zone "" and shipping 0); each booking
  // line is revalidated (own live hold passes; expired hold is re-checked and re-held,
  // else *SlotTakenError{LineID}); appointments become pending with order_id,
  // order_line_id and pay_by; the cart lines are deleted as today.
  // transitions: awaiting_fulfillment → completed is allowed only when !NeedsShipping.
  ```
  Checkout API: `validate(needsShipping bool)`; the handler loads the cart first to decide. 409 `slot_taken` body `{"code":"slot_taken","line_id":…,"cart":…}`. `GET /shop/api/checkout/options` gains `"methods"` filtered (no `cod` when the cart has a booking line) and `"needs_shipping"`.

- [ ] **Step 1: Write the failing tests**

- `TestPlaceOrder_BookingOnlyNoAddress`: booking-only cart, empty address, `bank_transfer` → order with `shipping_minor` 0, `shipping_zone` "", appointment `pending` with `order_line_id` set and `pay_by` = created + 48 h.
- `TestPlaceOrder_PayByCappedAtStart`: appointment starting in 5 h → `pay_by` = its start.
- `TestPlaceOrder_CODRefusedWithBooking`: → `ErrMethodUnavailable`; COD still works for an ordinary cart.
- `TestPlaceOrder_ExpiredHoldStillFree` / `TestPlaceOrder_ExpiredHoldTaken` (Review Focus 3).
- `TestPlaceOrder_MixedCartShipsPhysical`: address required, shipping charged, booking line has no shipping effect.
- `TestPlaceOrder_TwoSlotsTwoLines`: two booking lines of one product → two order lines, each with its own appointment.
- `TestPlaceOrder_PriceDriftCartChanged`: fee changed by a catalog push after the hold → `ErrCartChanged` with the new total (the line price uses the current fee; the appointment's snapshot is updated on success).
- `TestChangeStatus_BookingOnlyCompletesWithoutShipping`.
- API: `TestCheckout_BookingOnlyAddressOptional`, `TestCheckout_SlotTaken409`, `TestCheckoutOptions_NoCODWithBooking`.

- [ ] **Step 2: Run and see them fail** — `cd commerce && go test ./... -run 'PlaceOrder|Checkout|BookingOnly'` → FAIL.

- [ ] **Step 3: Implement**

- [ ] **Step 4: Run and see them pass** — `cd commerce && go vet ./... && go test -race ./...` → PASS.

- [ ] **Step 5: Commit**

```bash
git add commerce
git commit -m "feat(commerce): check out booking lines with bank transfer and no shipping"
```

### Task 15: Mark paid, unpaid expiry, cancellations and late payment

**Files:**
- Create: `commerce/internal/store/payments.go`, `commerce/internal/store/booking_sweep.go`
- Modify: `commerce/internal/store/orders_admin.go` (`ChangeStatus` cancels live appointments), `commerce/internal/store/outbox.go` (`Event` gains `Reason`), `commerce/internal/api/admin.go` (route), `commerce/cmd/commerce/main.go` (start the sweeper)
- Test: `commerce/internal/store/payments_test.go`, `commerce/internal/store/booking_sweep_test.go`, `commerce/internal/api/admin_test.go`

**Interfaces:**
- Produces:
  ```go
  // MarkPaid sets paid_at (idempotent: an already paid order is returned unchanged,
  // no event). Pending appointments become confirmed. If any pending appointment's
  // pay_by has passed, the order is first cancelled for non-payment (as the sweeper
  // would). On a cancelled order it sets payment_review, flags its appointments
  // needs_review "late_payment", confirms nothing and enqueues "order.payment_review".
  // Otherwise it enqueues "order.paid".
  func (s *Store) MarkPaid(ctx context.Context, orderID int64, at time.Time) (Order, error)
  // ExpireBooking: held appointments past hold_expires_at → expired; every unpaid,
  // not-cancelled order with a pending appointment whose pay_by <= now → cancelled
  // with note "unpaid" (its appointments expired, stock released) and an
  // "order.cancelled" event with Reason "unpaid". Returns counts.
  func (s *Store) ExpireBooking(ctx context.Context, now time.Time) (holds, orders int, err error)
  type BookingSweeper struct { Store *Store; Now func() time.Time; Interval time.Duration /* 0 = 1 min */; After func() }
  func (w *BookingSweeper) Run(ctx context.Context)
  func (w *BookingSweeper) RunOnce(ctx context.Context)
  // Event gains Reason string `json:"reason,omitempty"`.
  ```
  Admin route: `POST /internal/admin/orders/:id/paid` → the order. `ChangeStatus(... cancelled)` sets every `held`/`pending`/`confirmed` appointment of the order to `cancelled`.

- [ ] **Step 1: Write the failing tests**

- `TestMarkPaid_ConfirmsOnce` (A7): mark paid twice → one `order.paid` event, appointment `confirmed`, `paid_at` unchanged by the second call.
- `TestExpireBooking_CancelsUnpaidOrder`: clock past `pay_by` → order `cancelled` (event note "unpaid", `Reason` "unpaid"), appointment `expired`, its time offered again; a paid order and a COD order without booking are untouched; a mixed order's reserved stock is released.
- `TestExpireBooking_HoldsOnly`: an expired `held` appointment becomes `expired`, its cart line remains.
- `TestMarkPaid_LateAfterRebook` (A8): order 1 expires and is cancelled, cart 2 books the same time and places order 2, order 1 is marked paid → order 1 `payment_review` true, its appointment `needs_review` "late_payment", status still `expired`; order 2's appointment untouched; event `order.payment_review`; no `order.paid`.
- `TestMarkPaid_PastPayByBeforeSweep`: same as above without running the sweeper first → same outcome.
- `TestChangeStatus_CancelReleasesAppointments`.
- `TestBookingSweeper_RunOnce` (like `TestCartSweeper`).
- API: `TestAdminMarkPaid`.

- [ ] **Step 2: Run and see them fail** — `cd commerce && go test ./... -run 'MarkPaid|ExpireBooking|CancelReleases|BookingSweeper'` → FAIL.

- [ ] **Step 3: Implement**

- [ ] **Step 4: Run and see them pass** — `cd commerce && go vet ./... && go test -race ./...` → PASS.

- [ ] **Step 5: Commit**

```bash
git add commerce
git commit -m "feat(commerce): mark orders paid, expire unpaid bookings, flag late payments"
```

### Task 16: Booking emails and events in Folio

**Files:**
- Create: `backend/internal/emails/templates/appointment.html` (the appointment rows partial used by `order.html`)
- Modify: `backend/internal/commerce/events.go`, `backend/internal/api/handlers/commerce_events.go` (`emailsFor`), `backend/internal/emails/emails.go` (`Defaults`, `orderData`), `backend/internal/emails/templates/order.html`, `backend/cmd/server/main.go` (`defaultUIStrings`), `site/src/_data/i18n.js`, the Translations tab
- Test: `backend/internal/api/handlers/commerce_events_test.go`, `backend/internal/emails/emails_test.go`

**Interfaces:**
- Consumes: Task 14 `OrderAppointment`, Task 15 events and `Reason`, `StaffByCalendar` (Task 6) for names.
- Produces: event constants `EventOrderPaymentReview = "order.payment_review"`; `commerce.Event.Reason`; `commerce.OrderLine.Appointment` (Task 14 shape); `commerce.PaymentBankTransfer = "bank_transfer"`. Emails:
  - `order.created` with `bank_transfer` → buyer "order received" with the transfer instructions and "pay by" time, plus the owner email.
  - `order.paid` → buyer "booking confirmed" (existing paid path; appointment rows included).
  - `order.cancelled` with `Reason` "unpaid" → buyer "cancelled for non-payment"; otherwise the existing cancelled email.
  - `order.payment_review` → owner only.
  New strings (English): `email_order_received_subject` "Order #{number} received", `email_order_received_intro` "Thank you. Your order is reserved until {pay_by}. Please pay by bank transfer:", `checkout_bank_transfer_instructions` "Pay by bank transfer to account … (set this text on the Translations tab)", `email_payment_bank_transfer` "Payment: bank transfer", `email_booking_confirmed_subject` "Booking #{number} confirmed", `email_order_unpaid_subject` "Order #{number} cancelled — not paid", `email_order_unpaid_intro` "We did not receive payment in time, so your booking was released.", `email_owner_payment_review_subject` "Late payment on cancelled order #{number}", `email_appointment` "Appointment", `email_appointment_with` "with {name}", `checkout_bank_transfer` "Bank transfer".
  Appointment rows: product title, person name (from `StaffByCalendar` in the email language), date and time range in `buyer_tz` (fallback `calendar_tz`), zone id, duration.

- [ ] **Step 1: Write the failing tests** — `TestCommerceEvents_BankTransferCreatedSendsReceived` (subject and the instructions text present), `TestCommerceEvents_PaidSendsConfirmedOnce` (duplicate event id → one email), `TestCommerceEvents_UnpaidCancellation`, `TestCommerceEvents_PaymentReviewOwnerOnly`, `TestRender_AppointmentRows` (2026-12-15T12:30Z, buyer tz Europe/Skopje → "15.12.2026", "13:30–14:00", "Europe/Skopje", "with Therapist A"), `TestDefaultUIStringsMatchEmailDefaults` (existing test keeps passing).

- [ ] **Step 2: Run and see them fail** — `cd backend && go test ./internal/... -run 'CommerceEvents|Render_Appointment'` → FAIL.

- [ ] **Step 3: Implement**

- [ ] **Step 4: Run and see them pass** — `cd backend && go vet ./... && go test ./...` → PASS.

- [ ] **Step 5: Commit**

```bash
git add backend site admin
git commit -m "feat(backend): booking emails for bank transfer, payment and non-payment"
```

### Task 17: Site checkout and order page for bookings

**Files:**
- Modify: `site/src/site-assets/shop.js` (checkout and order views), `site/src/checkout.njk`, `site/src/order.njk`
- Test: `site/lib/shopCore.test.js`

**Interfaces:**
- Consumes: Task 14 `needs_shipping`, filtered methods, `slot_taken` 409; Task 13 `bookingSummary`; Task 16 strings.
- Produces: `export function checkoutFields(needsShipping)` in `shop-core.js` → the list of required field names (`["name","email","phone"]` plus the address fields when shipping).

- [ ] **Step 1: Write the failing test** — `checkoutFields(false)` → `["name","email","phone"]`; `checkoutFields(true)` adds `line1, city, postal_code, country`.

- [ ] **Step 2: Run and see it fail** — `cd site && npm test` → FAIL.

- [ ] **Step 3: Implement** — the address section and shipping row are hidden when `needs_shipping` is false; payment methods come from options (bank transfer shows `checkout_bank_transfer_instructions`); a 409 `slot_taken` marks that cart line with `booking_slot_taken` and links back to the product; the order page lists appointments (person, date, time, zone) and, for an unpaid bank-transfer order, the instructions and the pay-by time.

- [ ] **Step 4: Run** — `cd site && npm test` → PASS.

- [ ] **Step 5: Local check** — booking-only cart: checkout has no address, COD absent, bank transfer present; place order → order page shows the appointment and instructions; `.local/server.log` has `[email skipped] … subject=Order #… received`; a mixed cart asks for the address and still has no COD.

- [ ] **Step 6: Commit**

```bash
git add site
git commit -m "feat(site): checkout and order page for bookings"
```

### Task 18: Admin — Mark paid, payment state and booking settings

**Files:**
- Modify: `admin/src/pages/admin/OrdersPage.tsx`, `admin/src/pages/admin/OrderDetailPage.tsx`, `admin/src/components/admin/shopShared.tsx`, `admin/src/pages/admin/ShopSettingsPage.tsx`, `admin/src/api/types.ts`, `admin/src/api/client.ts`
- Test: `admin/tests/shopShared.test.ts`

**Interfaces:**
- Consumes: `POST /orders/:id/paid`, Task 14 `Order` fields, Task 3 booking settings routes.
- Produces: `adminApi.markOrderPaid(id: number): Promise<Order>`; `paymentLabel("bank_transfer")` → "Bank transfer"; `paymentState(order)` → `"paid" | "unpaid" | "review"` (pure, in a `.ts` file the test can import, e.g. `admin/src/components/admin/orderPayment.ts`).

- [ ] **Step 1: Write the failing test** — `paymentState` for paid, unpaid and `payment_review` orders; `paymentLabel("bank_transfer")`.

- [ ] **Step 2: Run and see it fail** — `cd admin && npm test` → FAIL.

- [ ] **Step 3: Implement** — Orders list: a Payment column (Paid / Unpaid / Needs review). Order detail: "Mark paid" button (confirm dialog) while unpaid, payment-review banner, appointment rows on lines (person, local date/time, zone, appointment status) linking to the appointment (Task 20 route), "Complete" offered for booking-only orders without "Ship". Shop settings: "Bank transfer" toggle and a "Booking" section editing the Task 3 settings (zone select, time inputs, numbers).

- [ ] **Step 4: Tests and type check** — `cd admin && npm test && npm run build` → PASS.

- [ ] **Step 5: Local check** — mark the Task 17 order paid → appointment `confirmed`, `[email skipped] … Booking #… confirmed` in the log; set `booking_unpaid_limit_hours` low on a second order (or move the commerce clock via a test helper) and confirm it is cancelled with the unpaid email.

- [ ] **Step 6: Commit**

```bash
git add admin
git commit -m "feat(admin): mark orders paid and edit booking settings"
```

# Stage 5 — Appointments admin

### Task 19: Appointments store and admin API

**Files:**
- Create: `commerce/internal/store/appointments_admin.go`, `commerce/internal/api/admin_appointments.go`
- Modify: `commerce/internal/api/admin.go` (register)
- Test: `commerce/internal/store/appointments_admin_test.go`, `commerce/internal/api/admin_appointments_test.go`

**Interfaces:**
- Consumes: `availabilityTx`, `busyIntervals`, `booking.Fits`.
- Produces:
  ```go
  type AppointmentFilter struct {
      From, To string // local dates "2006-01-02" in the display zone, inclusive; empty = open
      ProductID, CalendarID int64; Status string; Review bool
      Sort string // "start_asc" (default) | "start_desc"
      Page, Limit int
  }
  type AppointmentRow struct {
      ID int64 `json:"id"`; Status string `json:"status"`; NeedsReview string `json:"needs_review"`
      Source string `json:"source"`; CustomerName string `json:"customer_name"` // order buyer or admin-entered
      Guest bool `json:"guest"` // always true until accounts exist
      OrderID *int64 `json:"order_id"`; OrderNumber *int64 `json:"order_number"`; OrderStatus *string `json:"order_status"`
      PaymentState string `json:"payment_state"` // "paid" | "unpaid" | "review" | "none"
      Start, End string `json:"start_utc" / "end_utc"`; CalendarTZ string `json:"calendar_tz"`
      DurationMin int `json:"duration_min"`; ProductID int64 `json:"product_id"`; ProductTitle string `json:"product_title"`
      CalendarID int64 `json:"calendar_id"`; Qty int `json:"qty"` // 1
  }
  type AppointmentDetail struct { AppointmentRow; CustomerEmail, CustomerPhone, Note string; BaseMinor, FeeMinor int64; PayBy *string; CreatedAt string }
  func (s *Store) ListAppointments(ctx context.Context, f AppointmentFilter) ([]AppointmentRow, int, error)
  func (s *Store) GetAppointment(ctx context.Context, id int64) (AppointmentDetail, error)
  // MoveAppointment re-checks the new start on the same calendar (Admin policy,
  // excluding itself) in one transaction; on conflict nothing changes (*SlotTakenError).
  // Allowed for pending and confirmed. Enqueues "appointment.moved" when it has an order.
  func (s *Store) MoveAppointment(ctx context.Context, id int64, start time.Time, at time.Time) (AppointmentDetail, error)
  func (s *Store) CancelAppointment(ctx context.Context, id int64, note string, at time.Time) (AppointmentDetail, error) // order untouched; "appointment.cancelled"
  func (s *Store) CompleteAppointment(ctx context.Context, id int64, at time.Time) (AppointmentDetail, error)            // confirmed or pending → completed
  func (s *Store) SetAppointmentNote(ctx context.Context, id int64, note string, at time.Time) (AppointmentDetail, error)
  func (s *Store) ClearReview(ctx context.Context, id int64, at time.Time) (AppointmentDetail, error)
  type NewAppointment struct {
      ProductID, CalendarID int64; Start time.Time
      CustomerName, CustomerEmail, CustomerPhone, Note string
      OrderID *int64 // optional link to an existing order (no order line)
  }
  // CreateAppointment books a free start (Admin policy) as confirmed, source "admin".
  func (s *Store) CreateAppointment(ctx context.Context, in NewAppointment, at time.Time) (AppointmentDetail, error)
  // *AppointmentTransitionError{From, Action}
  ```
  Admin routes: `GET /booking/appointments?from&to&product_id&calendar_id&status&review&sort&page&limit` → `{"items","total","page","limit"}`; `GET /booking/appointments/:id`; `POST /booking/appointments`; `POST /booking/appointments/:id/move {start_utc}` (409 `slot_taken`); `POST …/cancel {note}`; `POST …/complete`; `PUT …/note {note}`; `POST …/review/clear`; `GET /booking/availability?product&calendar&date&tz&exclude` (admin policy) → `booking.Day`.
  Folio: `appointment.moved` and `appointment.cancelled` events send the buyer an email with the new time / the cancellation (add to Task 16's handler here: strings `email_appointment_moved_subject` "Your appointment has moved", `email_appointment_cancelled_subject` "Your appointment was cancelled"; files `backend/internal/commerce/events.go`, `commerce_events.go`, tests `TestCommerceEvents_AppointmentMoved`, `TestCommerceEvents_AppointmentCancelled`).

- [ ] **Step 1: Write the failing tests**

- `TestListAppointments_FiltersAndSort` (A7): appointments across two products, two calendars and three dates → filtering by each, date range in Europe/Skopje local dates, `start_desc`, pagination totals; an order-linked row has the order number, status and payment state.
- `TestMoveAppointment_IntoOccupiedFails` (A9): move into a time overlapping another confirmed appointment → `*SlotTakenError`, original start unchanged and still blocking.
- `TestMoveAppointment_KeepsOwnTime`: moving 30 min later where the new interval overlaps only itself succeeds.
- `TestCancelAppointment_FreesTimeOnlyIfScheduleAllows` (A9): cancel the original → its time is offered again; when the schedule has meanwhile closed that day, it is not offered.
- `TestCancelAppointment_OrderUntouched`: the order keeps status and totals.
- `TestCreateAppointment_AdminConfirmed`: free start → `confirmed`, `source` "admin", blocks the time; taken start → `*SlotTakenError`; within min notice allowed (admin policy).
- `TestCompleteAppointment_IndependentOfOrder`: a completed appointment on an `awaiting_fulfillment` unpaid order is valid.
- API: `TestAdminAppointments_ListAndMove409`, `TestAdminAppointments_Create`, `TestAdminAvailability_Exclude`.

- [ ] **Step 2: Run and see them fail** — `cd commerce && go test ./... -run 'Appointment|AdminAvailability'` → FAIL.

- [ ] **Step 3: Implement**

- [ ] **Step 4: Run and see them pass** — `cd commerce && go vet ./... && go test -race ./...` and `cd backend && go test ./...` → PASS.

- [ ] **Step 5: Commit**

```bash
git add commerce backend
git commit -m "feat(commerce): appointments admin — list, move, cancel, complete, create"
```

### Task 20: Admin — Appointments pages and "New appointment"

**Files:**
- Create: `admin/src/pages/admin/AppointmentsPage.tsx`, `admin/src/pages/admin/AppointmentDetailPage.tsx`, `admin/src/components/admin/booking/SlotPicker.tsx`, `admin/src/components/admin/booking/NewAppointmentDialog.tsx`, `admin/src/components/admin/booking/appointments.ts`
- Modify: `admin/src/api/types.ts`, `admin/src/api/client.ts`, `admin/src/App.tsx` (routes `appointments`, `appointments/:id`), `admin/src/layouts/AdminLayout.tsx`
- Test: `admin/tests/appointments.test.ts`

**Interfaces:**
- Consumes: Task 19 routes; `listStaff` (names by calendar), products list.
- Produces: `appointmentActions(row)` in `appointments.ts` → allowed actions (`"move" | "cancel" | "complete"`) by status; `formatSlot(startUtc, endUtc, tz)` → `"15.12.2026 13:30–14:00"`.

- [ ] **Step 1: Write the failing test** — `appointmentActions` gives move/cancel/complete for `confirmed`, move/cancel/complete for `pending`, nothing for `cancelled`/`expired`/`completed`; `formatSlot` value above for 2026-12-15T12:30Z–13:00Z in Europe/Skopje.

- [ ] **Step 2: Run and see it fail** — `cd admin && npm test` → FAIL.

- [ ] **Step 3: Implement** — list page with the Task 19 columns (customer or "Guest", appointment ID and status, order number + status, payment state, date, start, zone, duration, product, person, qty), filters (date range, product, person, status, "needs review"), date sort, pagination, links to the order and the appointment; detail page with Move (opens `SlotPicker`: calendar month + times from the admin availability with `exclude`, keeps the original on 409 and shows the message), Cancel (confirm, note), Complete, note editing, "Clear review"; "New appointment" dialog (product → person → `SlotPicker` → customer name, email, phone, optional order number, note). Nav: "Appointments" under Shop, shown while selling.

- [ ] **Step 4: Tests and type check** — `cd admin && npm test && npm run build` → PASS.

- [ ] **Step 5: Local check** (A9 and A7 in the UI) — filter by person and date to find the Task 17 booking; try moving it onto an occupied time → error, original kept; move to a free time → buyer email logged; create a phone booking via New appointment → the time disappears from the product page; cancel it → the time comes back.

- [ ] **Step 6: Commit**

```bash
git add admin
git commit -m "feat(admin): appointments list, detail actions and new appointment"
```

### Task 21: Documentation and the end-to-end pass

**Files:**
- Modify: `CLAUDE.md` (a "Booking (opt-in)" paragraph after "Commerce": calendars and rules in commerce, staff and product booking in Folio, the `booking` block and `booking.js`, holds and statuses, bank transfer and no-COD rule, sweeper, the shared catalog vector, the new admin pages), `.env.example` only if a new env var was added (none is planned)

- [ ] **Step 1: Write the CLAUDE.md paragraph** — facts only, in the existing style; name the files a future change touches (`commerce/internal/booking`, `store/holds.go`, `store/payments.go`, `booking.njk`, `booking.js`, the three-place `booking` block).

- [ ] **Step 2: Full test run**

Run: `cd backend && go vet ./... && go test ./...`; `cd commerce && go vet ./... && go test -race ./...`; `cd admin && npm test && npm run build`; `cd site && npm test`; site build against the local instance.
Expected: all pass.

- [ ] **Step 3: End-to-end on the local instance** — reset the instance; set up two calendars, staff A (+300) and B, the 30- and 50-min products; walk A1–A9 in the browser and admin as written in the spec's acceptance table, and confirm a blog-only start (`FOLIO_LOCAL_COMMERCE=0`) shows no booking UI and an ordinary product still buys with COD.

- [ ] **Step 4: Commit**

```bash
git add CLAUDE.md
git commit -m "docs: describe appointment booking"
```
