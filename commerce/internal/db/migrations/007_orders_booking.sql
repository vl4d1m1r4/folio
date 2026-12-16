-- payment_review: a payment arrived for an order that was already cancelled
-- (late bank transfer); the admin has to sort it out.
ALTER TABLE orders ADD COLUMN payment_review INTEGER NOT NULL DEFAULT 0;
