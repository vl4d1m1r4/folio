# Booking: appointments sold as products

A bookable service is a product whose buyer picks a time. **Booking needs
the shop service**: while it is off, every booking tool fails with
`commerce_disabled` (`get_guide("secrets")`). You set booking up; the
appointments themselves (moving, cancelling, confirming payment) belong to
the owner, and no tool reads or changes them.

The calendar tools need the `booking` scope; staff and products need
`catalog`.

## The parts

- **Calendar**: one person's (or room's) schedule, with an IANA time zone:
  `create_calendar({"name": "Dr. Ana Petrova", "time_zone": "Europe/Skopje"})`.
  Calendars can't be deleted with tools; `undo_change()` removes one your set
  created while nothing uses it. That undo can't itself be undone: a deleted
  calendar can't be re-created, so create it again instead.
- **Rules** say when a calendar is open. `set_rules()` replaces the whole list.
  Everything starts closed; at each moment the covering rule with the lowest
  `priority` number (default 10) wins, and its `available` opens or closes the
  time. Wall times are in the calendar's zone. Types: `weekday_time`
  (`weekday` 1 = Monday … 7 = Sunday, `from_time`, `to_time`),
  `time_all_week`, `time_date_range`, `date_range`, `datetime_range`,
  `weekdays`, `weeks`, `months`; the `set_rules()` description lists their
  fields.
- **Staff profile**: the public face of a calendar (name and bio per
  language, photo, `active`), one per calendar: `create_staff()`. Products
  that let the buyer choose a person show these.
- **Bookable product**: a product with a `booking` object. It has **exactly
  one variant and no options**; the variant's price is the price of one
  appointment. `booking` holds `duration_min`, `interval_min` (the gap
  between possible start times), `buffer_after_min`, `choose_person` and
  `calendars`, each with an optional `fee_minor` added to the price.
  With two or more calendars the buyer always chooses the person, and every
  calendar then needs a staff profile.
- **Booking settings** (shop-wide): `get_booking_settings()` and
  `set_booking_settings()`: `hold_minutes`, `unpaid_limit_hours`,
  `min_notice_minutes`, `max_advance_days`, `afternoon_from`, `evening_from`
  (how the day is split into parts) and `display_time_zone`.

## Order of work

1. `create_calendar()` for each person.
2. `set_rules()` for each calendar, e.g. Monday to Friday 9:00–17:00 and
   closed on New Year's Day:

```json
{"calendar_id": 1, "rules": [
  {"type": "weekday_time", "weekday": 1, "from_time": "09:00", "to_time": "17:00", "available": true},
  {"type": "weekday_time", "weekday": 2, "from_time": "09:00", "to_time": "17:00", "available": true},
  {"type": "weekday_time", "weekday": 3, "from_time": "09:00", "to_time": "17:00", "available": true},
  {"type": "weekday_time", "weekday": 4, "from_time": "09:00", "to_time": "17:00", "available": true},
  {"type": "weekday_time", "weekday": 5, "from_time": "09:00", "to_time": "17:00", "available": true},
  {"type": "date_range", "title": "New Year", "from_date": "2027-01-01", "to_date": "2027-01-01", "available": false, "priority": 1}
]}
```

3. `upload_media()` the photos, then `create_staff()` for each calendar:
   `{"calendar_id": 1, "active": true, "image": "/uploads/….webp",
   "translations": [{"lang_code": "en", "name": "Dr. Ana Petrova",
   "description": "Family therapist."}]}`. The default language needs a name.
4. `set_booking_settings()` only for what the developer asked for.
5. `create_product()` for each service (the rest of the product is as in
   `get_guide("shop")`):

```json
{"product": {
  "translations": [
    {"lang_code": "mk", "slug": "konsultacija", "title": "Консултација (50 мин)", "excerpt": "Прв разговор."},
    {"lang_code": "en", "slug": "consultation", "title": "Consultation (50 min)", "excerpt": "A first talk."}
  ],
  "variants": [{"sku": "CONSULT-50", "price_minor": 3000, "vat_rate_bp": 1800, "enabled": true}],
  "booking": {"duration_min": 50, "interval_min": 60, "buffer_after_min": 10, "choose_person": true,
    "calendars": [{"calendar_id": 1}, {"calendar_id": 2, "fee_minor": 500}]},
  "published_at": "now"
}}
```

6. Fill the booking texts in every language with `set_ui_strings()` (keys
   starting with `booking_`, and `checkout_bank_transfer_instructions`).

Rule and zone changes can leave booked appointments outside open time; the
tools then return `flagged_appointments`. Tell the developer, since the owner
must deal with them.

## On the site

- The **Booking** block (person, time zone, day, time, then the cart) shows
  on the bookable product's own page, and only while the shop is selling.
  Put it in the product layout (`product_sections`); a layout without one
  shows the booking form in the Buy box instead. It can't go in the product
  card.
- Each booked time is one line in the cart. **Bookings can't be paid cash on
  delivery**, so the owner must turn on bank transfer or card payments in the
  admin's Shop settings (`get_guide("secrets")`).
- Staff profiles appear in the booking form's person step; there are no
  staff pages. To present the team elsewhere, build it from blocks.
