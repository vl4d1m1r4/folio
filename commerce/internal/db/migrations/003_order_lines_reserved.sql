-- How many units checkout reserved for the line (its qty when the variant
-- was tracked, else 0). Shipping commits and cancelling releases exactly this,
-- so toggling a variant's tracking later can't leak or over-release stock.
ALTER TABLE order_lines ADD COLUMN reserved_qty INTEGER NOT NULL DEFAULT 0;

-- Orders placed before this column reserved stock for every line that was
-- tracked; the current flag is the best record of that.
UPDATE order_lines SET reserved_qty = qty
WHERE order_id IN (SELECT id FROM orders WHERE status = 'awaiting_fulfillment')
  AND variant_id IN (SELECT variant_id FROM stock WHERE track_stock = 1);
