-- Folio — appointment booking: public staff profiles linked to commerce
-- calendars, and per-product booking settings.

CREATE TABLE IF NOT EXISTS staff (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    calendar_id INTEGER NOT NULL UNIQUE,
    active      INTEGER NOT NULL DEFAULT 1,
    image       TEXT NOT NULL DEFAULT '',
    sort        INTEGER NOT NULL DEFAULT 0,
    created_at  DATETIME DEFAULT CURRENT_TIMESTAMP,
    updated_at  DATETIME DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS staff_translations (
    staff_id    INTEGER NOT NULL REFERENCES staff(id) ON DELETE CASCADE,
    lang_code   TEXT NOT NULL,
    name        TEXT NOT NULL DEFAULT '',
    description TEXT NOT NULL DEFAULT '',
    PRIMARY KEY (staff_id, lang_code)
);

CREATE TABLE IF NOT EXISTS product_booking (
    product_id       INTEGER PRIMARY KEY REFERENCES products(id) ON DELETE CASCADE,
    duration_min     INTEGER NOT NULL,
    interval_min     INTEGER NOT NULL,
    buffer_after_min INTEGER NOT NULL,
    choose_person    INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE IF NOT EXISTS product_calendars (
    product_id  INTEGER NOT NULL REFERENCES products(id) ON DELETE CASCADE,
    calendar_id INTEGER NOT NULL,
    fee_minor   INTEGER NOT NULL DEFAULT 0,
    sort        INTEGER NOT NULL DEFAULT 0,
    PRIMARY KEY (product_id, calendar_id)
);

CREATE INDEX IF NOT EXISTS idx_product_calendars_calendar ON product_calendars(calendar_id);
