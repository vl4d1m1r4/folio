-- Cart lines get their own id so one cart can hold several booking lines of
-- the same variant (one per held appointment). Ordinary lines stay unique per
-- variant. Existing rows keep their data; their ids follow insertion order.

CREATE TABLE cart_items_new (
    id               INTEGER PRIMARY KEY,
    cart_id          INTEGER NOT NULL REFERENCES carts(id) ON DELETE CASCADE,
    variant_id       INTEGER NOT NULL,
    qty              INTEGER NOT NULL,
    seen_price_minor INTEGER NOT NULL,
    seen_available   INTEGER NOT NULL,
    added_at         TEXT,
    appointment_id   INTEGER REFERENCES appointments(id)
);

INSERT INTO cart_items_new (id, cart_id, variant_id, qty, seen_price_minor, seen_available, added_at)
SELECT rowid, cart_id, variant_id, qty, seen_price_minor, seen_available, added_at
FROM cart_items WHERE cart_id IS NOT NULL ORDER BY rowid;

DROP TABLE cart_items;
ALTER TABLE cart_items_new RENAME TO cart_items;

CREATE UNIQUE INDEX cart_items_variant ON cart_items (cart_id, variant_id) WHERE appointment_id IS NULL;
CREATE UNIQUE INDEX cart_items_appointment ON cart_items (appointment_id) WHERE appointment_id IS NOT NULL;
CREATE INDEX cart_items_cart ON cart_items (cart_id, added_at, id);

ALTER TABLE order_lines ADD COLUMN appointment_id INTEGER;
