package store

import (
	"context"
	"time"
)

// MarkPaid records that the order's payment arrived at at, in one write
// transaction. An order that is already paid is returned unchanged and
// nothing is enqueued, so a repeat is harmless.
//
// If a pending appointment's pay_by has passed (the sweeper has not run yet),
// the order is first cancelled for non-payment exactly as the sweeper would.
// A cancelled order is never revived: its paid_at is set, payment_review is
// set, the appointments bought on it are flagged needs_review "late_payment" with their
// status left as it is, and "order.payment_review" is enqueued. Otherwise
// paid_at is set, the pending appointments become confirmed and "order.paid"
// is enqueued (Folio decides which emails that sends). An unknown order is
// ErrNotFound.
func (s *Store) MarkPaid(ctx context.Context, orderID int64, at time.Time) (Order, error) {
	ts := utcString(at)
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return Order{}, err
	}
	defer tx.Rollback()

	o, err := loadOrder(ctx, tx, `id = ?`, orderID)
	if err != nil {
		return Order{}, err
	}
	if o.PaidAt != nil {
		return o, nil
	}
	if _, err := cancelIfUnpaid(ctx, tx, &o, at); err != nil {
		return Order{}, err
	}

	event := "order.paid"
	if o.Status == StatusCancelled {
		event = "order.payment_review"
		if _, err := tx.ExecContext(ctx, `UPDATE orders SET paid_at = ?, payment_review = 1, updated_at = ?
			WHERE id = ?`, ts, ts, o.ID); err != nil {
			return Order{}, err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE appointments SET needs_review = 'late_payment', updated_at = ?
			WHERE order_id = ? AND order_line_id IS NOT NULL`, ts, o.ID); err != nil {
			return Order{}, err
		}
	} else {
		if _, err := tx.ExecContext(ctx, `UPDATE orders SET paid_at = ?, updated_at = ? WHERE id = ?`,
			ts, ts, o.ID); err != nil {
			return Order{}, err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE appointments SET status = 'confirmed', updated_at = ?
			WHERE order_id = ? AND order_line_id IS NOT NULL AND status = 'pending'`, ts, o.ID); err != nil {
			return Order{}, err
		}
	}
	if o, err = loadOrder(ctx, tx, `id = ?`, o.ID); err != nil {
		return Order{}, err
	}
	if err := EnqueueEvent(ctx, tx, event, o, "", at); err != nil {
		return Order{}, err
	}
	if err := tx.Commit(); err != nil {
		return Order{}, err
	}
	return o, nil
}
