-- Card payments: encrypted gateway credentials, one row per payment attempt,
-- the card payment deadline of an order, and the order a cart is paying.
CREATE TABLE payment_secrets (
	provider TEXT NOT NULL, mode TEXT NOT NULL, ciphertext BLOB NOT NULL,
	updated_at TEXT NOT NULL, PRIMARY KEY (provider, mode));
CREATE TABLE payment_attempts (
	id INTEGER PRIMARY KEY,
	order_id INTEGER NOT NULL REFERENCES orders(id),
	provider TEXT NOT NULL, mode TEXT NOT NULL,
	reference TEXT NOT NULL UNIQUE,
	amount_minor INTEGER NOT NULL, currency TEXT NOT NULL,
	status TEXT NOT NULL DEFAULT 'pending', -- pending|success|failed|unresolved|superseded
	bank_ref TEXT NOT NULL DEFAULT '', raw_result TEXT NOT NULL DEFAULT '{}',
	created_at TEXT NOT NULL, updated_at TEXT NOT NULL);
CREATE INDEX payment_attempts_order ON payment_attempts(order_id);
ALTER TABLE orders ADD COLUMN pay_by TEXT; -- card orders only
ALTER TABLE carts ADD COLUMN pending_order_id INTEGER;
