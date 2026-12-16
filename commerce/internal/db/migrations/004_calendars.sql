-- Appointment booking: calendars with their availability rules, and the
-- appointments booked on them.

CREATE TABLE calendars (
    id         INTEGER PRIMARY KEY,
    name       TEXT NOT NULL,
    time_zone  TEXT NOT NULL,          -- IANA zone the rules' wall-clock values are in
    created_at TEXT NOT NULL
);

-- One row of a calendar's rule list; position is the row order. Only the
-- fields of the rule's type are set, the others are NULL.
CREATE TABLE calendar_rules (
    id            INTEGER PRIMARY KEY,
    calendar_id   INTEGER NOT NULL REFERENCES calendars(id) ON DELETE CASCADE,
    position      INTEGER NOT NULL,
    type          TEXT NOT NULL,
    title         TEXT NOT NULL DEFAULT '',
    priority      INTEGER NOT NULL DEFAULT 10,
    available     INTEGER NOT NULL,
    from_date     TEXT,
    to_date       TEXT,
    from_datetime TEXT,
    to_datetime   TEXT,
    from_time     TEXT,
    to_time       TEXT,
    from_month    INTEGER,
    to_month      INTEGER,
    from_week     INTEGER,
    to_week       INTEGER,
    from_weekday  INTEGER,
    to_weekday    INTEGER,
    weekday       INTEGER
);
CREATE INDEX calendar_rules_calendar ON calendar_rules (calendar_id, position);

-- Instants are RFC3339 UTC strings. block_end_utc = end_utc + the product's
-- buffer. needs_review is '' or a reason (schedule_changed, late_payment).
CREATE TABLE appointments (
    id               INTEGER PRIMARY KEY,
    calendar_id      INTEGER NOT NULL REFERENCES calendars(id),
    product_id       INTEGER NOT NULL,
    variant_id       INTEGER NOT NULL,
    start_utc        TEXT NOT NULL,
    end_utc          TEXT NOT NULL,
    block_end_utc    TEXT NOT NULL,
    calendar_tz      TEXT NOT NULL,
    buyer_tz         TEXT NOT NULL DEFAULT '',
    duration_min     INTEGER NOT NULL,
    base_price_minor INTEGER NOT NULL DEFAULT 0,
    fee_minor        INTEGER NOT NULL DEFAULT 0,
    status           TEXT NOT NULL
        CHECK (status IN ('held', 'pending', 'confirmed', 'completed', 'cancelled', 'expired')),
    source           TEXT NOT NULL DEFAULT 'site' CHECK (source IN ('site', 'admin')),
    client_key       TEXT,
    cart_id          INTEGER,
    hold_expires_at  TEXT,
    order_id         INTEGER,
    order_line_id    INTEGER,
    pay_by           TEXT,
    needs_review     TEXT NOT NULL DEFAULT '',
    customer_name    TEXT NOT NULL DEFAULT '',
    customer_email   TEXT NOT NULL DEFAULT '',
    customer_phone   TEXT NOT NULL DEFAULT '',
    note             TEXT NOT NULL DEFAULT '',
    created_at       TEXT NOT NULL,
    updated_at       TEXT NOT NULL
);
CREATE INDEX appointments_calendar_start ON appointments (calendar_id, start_utc);
CREATE INDEX appointments_order ON appointments (order_id);
CREATE UNIQUE INDEX appointments_cart_client_key ON appointments (cart_id, client_key);

INSERT OR IGNORE INTO settings (key, value) VALUES
    ('booking_hold_minutes', '10'),
    ('booking_unpaid_limit_hours', '48'),
    ('booking_min_notice_minutes', '0'),
    ('booking_max_advance_days', '90'),
    ('booking_afternoon_from', '12:00'),
    ('booking_evening_from', '17:00'),
    ('booking_display_time_zone', 'Europe/Skopje'),
    ('bank_transfer_enabled', 'false');
