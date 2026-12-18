-- The choice made on the mock gateway page ('approved' or 'declined'), so a
-- mock status query can find a payment whose return never arrived.
ALTER TABLE payment_attempts ADD COLUMN mock_outcome TEXT NOT NULL DEFAULT '';
