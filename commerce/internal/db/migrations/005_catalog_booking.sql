-- Booking settings pushed with a product: how long a visit is, the start
-- grid, the buffer after it, and the calendars (with a fee each) it can book.

CREATE TABLE catalog_booking (
    product_id       INTEGER PRIMARY KEY,
    duration_min     INTEGER NOT NULL,
    interval_min     INTEGER NOT NULL,
    buffer_after_min INTEGER NOT NULL,
    choose_person    INTEGER NOT NULL
);

CREATE TABLE catalog_booking_calendars (
    product_id  INTEGER NOT NULL,
    calendar_id INTEGER NOT NULL,
    fee_minor   INTEGER NOT NULL,
    active      INTEGER NOT NULL,
    sort        INTEGER NOT NULL,
    PRIMARY KEY (product_id, calendar_id)
);
