CREATE TABLE catalog_variants (
    variant_id       INTEGER PRIMARY KEY,
    product_id       INTEGER NOT NULL,
    sku              TEXT NOT NULL,
    titles           TEXT NOT NULL,
    price_minor      INTEGER NOT NULL,
    sale_price_minor INTEGER,
    vat_rate_bp      INTEGER NOT NULL,
    enabled          INTEGER NOT NULL,
    published        INTEGER NOT NULL,
    updated_at       TEXT NOT NULL
);
CREATE INDEX idx_catalog_variants_product ON catalog_variants(product_id);

CREATE TABLE stock (
    variant_id  INTEGER PRIMARY KEY,
    track_stock INTEGER NOT NULL DEFAULT 0,
    on_hand     INTEGER NOT NULL DEFAULT 0 CHECK(on_hand >= 0),
    reserved    INTEGER NOT NULL DEFAULT 0 CHECK(reserved >= 0)
);

CREATE TABLE settings (
    key   TEXT PRIMARY KEY,
    value TEXT NOT NULL
);
INSERT INTO settings (key, value) VALUES
    ('currency', 'MKD'),
    ('shipping_vat_rate_bp', '1800'),
    ('cod_enabled', 'true'),
    ('next_order_number', '1001');

CREATE TABLE shipping_zones (
    id              INTEGER PRIMARY KEY,
    name            TEXT NOT NULL,
    countries       TEXT NOT NULL,
    rate_minor      INTEGER NOT NULL,
    free_over_minor INTEGER,
    sort            INTEGER NOT NULL DEFAULT 0
);
INSERT INTO shipping_zones (name, countries, rate_minor, free_over_minor, sort)
VALUES ('North Macedonia', 'MK', 0, NULL, 0);

CREATE TABLE carts (
    id         INTEGER PRIMARY KEY,
    token_hash TEXT NOT NULL UNIQUE,
    created_at TEXT,
    updated_at TEXT
);

CREATE TABLE cart_items (
    cart_id         INTEGER REFERENCES carts(id) ON DELETE CASCADE,
    variant_id      INTEGER NOT NULL,
    qty             INTEGER NOT NULL,
    seen_price_minor INTEGER NOT NULL,
    seen_available  INTEGER NOT NULL,
    added_at        TEXT,
    PRIMARY KEY (cart_id, variant_id)
);

CREATE TABLE orders (
    id                 INTEGER PRIMARY KEY,
    number             INTEGER NOT NULL UNIQUE,
    public_token       TEXT NOT NULL UNIQUE,
    status             TEXT NOT NULL,
    lang               TEXT NOT NULL,
    currency           TEXT NOT NULL,
    payment_method     TEXT NOT NULL,
    buyer_name         TEXT NOT NULL DEFAULT '',
    email              TEXT NOT NULL DEFAULT '',
    phone              TEXT NOT NULL DEFAULT '',
    address_line1      TEXT NOT NULL DEFAULT '',
    address_line2      TEXT NOT NULL DEFAULT '',
    city               TEXT NOT NULL DEFAULT '',
    postal_code        TEXT NOT NULL DEFAULT '',
    country            TEXT NOT NULL DEFAULT '',
    note               TEXT NOT NULL DEFAULT '',
    shipping_zone      TEXT NOT NULL DEFAULT '',
    subtotal_minor     INTEGER NOT NULL,
    shipping_minor     INTEGER NOT NULL,
    shipping_vat_minor INTEGER NOT NULL,
    vat_total_minor    INTEGER NOT NULL,
    total_minor        INTEGER NOT NULL,
    internal_note      TEXT NOT NULL DEFAULT '',
    paid_at            TEXT,
    created_at         TEXT NOT NULL,
    updated_at         TEXT NOT NULL
);

CREATE TABLE order_lines (
    id               INTEGER PRIMARY KEY,
    order_id         INTEGER NOT NULL REFERENCES orders(id),
    variant_id       INTEGER,
    product_id       INTEGER,
    sku              TEXT NOT NULL DEFAULT '',
    title            TEXT NOT NULL DEFAULT '',
    qty              INTEGER NOT NULL,
    unit_price_minor INTEGER NOT NULL,
    line_total_minor INTEGER NOT NULL,
    vat_rate_bp      INTEGER NOT NULL,
    vat_minor        INTEGER NOT NULL
);

CREATE TABLE order_events (
    id          INTEGER PRIMARY KEY,
    order_id    INTEGER NOT NULL REFERENCES orders(id),
    from_status TEXT,
    to_status   TEXT NOT NULL,
    note        TEXT NOT NULL DEFAULT '',
    created_at  TEXT NOT NULL
);

CREATE TABLE outbox (
    id              TEXT PRIMARY KEY,
    type            TEXT NOT NULL,
    payload         TEXT NOT NULL,
    created_at      TEXT NOT NULL,
    attempts        INTEGER NOT NULL DEFAULT 0,
    next_attempt_at TEXT NOT NULL,
    delivered_at    TEXT,
    last_error      TEXT NOT NULL DEFAULT ''
);
