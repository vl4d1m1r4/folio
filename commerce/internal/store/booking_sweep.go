package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"time"
)

// defaultBookingSweepInterval is how often BookingSweeper runs.
const defaultBookingSweepInterval = time.Minute

// HoldRetention is how long after it ran out a hold that was never ordered
// is kept before DeleteOldHolds removes it (and its cart line).
const HoldRetention = 24 * time.Hour

// unpaidReason is the order_events note and the event Reason of an order
// cancelled because its payment did not arrive by pay_by.
const unpaidReason = "unpaid"

// ExpireBooking marks the held appointments whose hold ran out by now
// expired (their cart lines stay; checkout may take a still-free time again),
// then cancels each unpaid order awaiting fulfillment that has a pending
// appointment whose pay_by is at or before now: the order is cancelled with
// the note "unpaid", its appointments expire, its reserved stock is released
// and an "order.cancelled" event with Reason "unpaid" is enqueued. The holds
// and each order are their own write transaction. It returns how many holds
// and orders it expired. A failing order is logged by id and skipped; the
// failures come back joined, with the counts of what succeeded.
//
// Only orders awaiting fulfillment are cancelled: one already shipped or
// completed cannot move to cancelled, so it is left to the admin.
func (s *Store) ExpireBooking(ctx context.Context, now time.Time) (holds, orders int, err error) {
	ts := utcString(now)
	res, err := s.DB.ExecContext(ctx, `UPDATE appointments SET status = 'expired', updated_at = ?
		WHERE status = 'held' AND hold_expires_at <= ?`, ts, ts)
	if err != nil {
		return 0, 0, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return 0, 0, err
	}
	holds = int(n)

	ids, err := dueUnpaidOrders(ctx, s.DB, ts)
	if err != nil {
		return holds, 0, err
	}
	// One order that keeps failing must not stop the others from expiring:
	// log it (id only), go on, and report every failure at the end.
	var errs []error
	for _, id := range ids {
		if ctx.Err() != nil {
			errs = append(errs, ctx.Err())
			break
		}
		// A card payment the buyer never came back from is asked of the
		// bank first (outside the write transaction).
		if ok, err := s.reconcileBeforeExpiry(ctx, id, now); err != nil || !ok {
			if err != nil {
				log.Printf("booking: reconcile order %d: %v", id, err)
				errs = append(errs, fmt.Errorf("order %d: %w", id, err))
			}
			continue
		}
		done, err := s.expireUnpaidOrder(ctx, id, now)
		if err != nil {
			log.Printf("booking: expire order %d: %v", id, err)
			errs = append(errs, fmt.Errorf("order %d: %w", id, err))
			continue
		}
		if done {
			orders++
		}
	}
	return holds, orders, errors.Join(errs...)
}

// oldHolds selects the appointments DeleteOldHolds removes: holds (held,
// or expired by the sweeper) that ran out at or before the cutoff and were
// never part of an order. Taking a hold at checkout clears hold_expires_at
// and sets order_id, and an order line's appointment_id is checked too, so
// nothing an order refers to is matched.
const oldHolds = `SELECT a.id FROM appointments a
	WHERE a.status IN ('held', 'expired') AND a.order_id IS NULL AND a.order_line_id IS NULL
		AND a.hold_expires_at IS NOT NULL AND a.hold_expires_at <= ?
		AND NOT EXISTS (SELECT 1 FROM order_lines ol WHERE ol.appointment_id = a.id)`

// DeleteOldHolds deletes the holds that ran out more than HoldRetention
// before now and were never ordered, with the cart lines that point at them
// (the line goes first: it references the appointment). The cart itself
// stays; an emptied cart is left to DeleteStaleCarts. It returns how many
// holds went.
func (s *Store) DeleteOldHolds(ctx context.Context, now time.Time) (int64, error) {
	cutoff := utcString(now.Add(-HoldRetention))
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `DELETE FROM cart_items WHERE appointment_id IN (`+oldHolds+`)`, cutoff); err != nil {
		return 0, err
	}
	res, err := tx.ExecContext(ctx, `DELETE FROM appointments WHERE id IN (`+oldHolds+`)`, cutoff)
	if err != nil {
		return 0, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return 0, err
	}
	return n, tx.Commit()
}

// dueUnpaidOrders lists the orders ExpireBooking cancels at ts.
func dueUnpaidOrders(ctx context.Context, q rowsQueryer, ts string) ([]int64, error) {
	rows, err := q.QueryContext(ctx, `SELECT o.id FROM orders o
		WHERE o.paid_at IS NULL AND o.status = ? AND (
			(o.payment_method = ? AND o.pay_by IS NOT NULL AND o.pay_by <= ?)
			OR EXISTS (SELECT 1 FROM appointments a WHERE a.order_id = o.id AND a.order_line_id IS NOT NULL
				AND a.status = 'pending' AND a.pay_by <= ?))
		ORDER BY o.id`, StatusAwaitingFulfillment, PaymentMethodCard, ts, ts)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// expireUnpaidOrder cancels one order for non-payment in its own write
// transaction, re-checking inside it that the order is still due (a payment
// may have come in since it was listed).
func (s *Store) expireUnpaidOrder(ctx context.Context, id int64, now time.Time) (bool, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	o, err := loadOrder(ctx, tx, `id = ?`, id)
	if err != nil {
		return false, err
	}
	done, err := cancelIfUnpaid(ctx, tx, &o, now)
	if err != nil || !done {
		return false, err
	}
	return true, tx.Commit()
}

// unpaidDue reports whether order o is cancelled for non-payment at now: it
// is unpaid, awaiting fulfillment and either is a card order whose pay_by is
// at or before now or has a pending appointment whose pay_by is.
func unpaidDue(ctx context.Context, q rowsQueryer, o Order, now time.Time) (bool, error) {
	if o.PaidAt != nil || o.Status != StatusAwaitingFulfillment {
		return false, nil
	}
	ts := utcString(now)
	if o.PaymentMethod == PaymentMethodCard {
		var payBy sql.NullString
		if err := q.QueryRowContext(ctx, `SELECT pay_by FROM orders WHERE id = ?`, o.ID).Scan(&payBy); err != nil {
			return false, err
		}
		if payBy.Valid && payBy.String <= ts {
			return true, nil
		}
	}
	for _, l := range o.Lines {
		if a := l.Appointment; a != nil && a.Status == "pending" && a.PayBy != nil && *a.PayBy <= ts {
			return true, nil
		}
	}
	return false, nil
}

// cancelIfUnpaid cancels *o for non-payment inside tx when unpaidDue says so,
// and reloads *o. It releases the reserved stock, expires the appointments,
// writes the order_events row (note "unpaid") and enqueues
// order.status_changed and order.cancelled, both with Reason "unpaid". The
// order's pending card attempts are superseded.
func cancelIfUnpaid(ctx context.Context, tx *sql.Tx, o *Order, now time.Time) (bool, error) {
	due, err := unpaidDue(ctx, tx, *o, now)
	if err != nil || !due {
		return false, err
	}
	if err := cancelOrder(ctx, tx, o, "expired", unpaidReason, now); err != nil {
		return false, err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE payment_attempts SET status = 'superseded', updated_at = ?
		WHERE order_id = ? AND status = 'pending'`, utcString(now), o.ID); err != nil {
		return false, err
	}
	return true, nil
}

// cancelOrder cancels *o inside tx for a system reason and reloads *o: it
// releases the reserved stock, moves the appointments bought on it to
// apptStatus, writes the order_events row (note reason) and enqueues
// order.status_changed and order.cancelled, both with Reason reason.
func cancelOrder(ctx context.Context, tx *sql.Tx, o *Order, apptStatus, reason string, now time.Time) error {
	ts := utcString(now)
	from := o.Status
	if err := moveStock(ctx, tx, *o, StatusCancelled); err != nil {
		return err
	}
	if err := endAppointments(ctx, tx, o.ID, apptStatus, ts); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE orders SET status = ?, updated_at = ? WHERE id = ?`,
		StatusCancelled, ts, o.ID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO order_events (order_id, from_status, to_status, note, created_at)
		VALUES (?, ?, ?, ?, ?)`, o.ID, from, StatusCancelled, reason, ts); err != nil {
		return err
	}
	reloaded, err := loadOrder(ctx, tx, `id = ?`, o.ID)
	if err != nil {
		return err
	}
	*o = reloaded
	for _, typ := range []string{"order.status_changed", "order.cancelled"} {
		if err := enqueueEventReason(ctx, tx, typ, *o, from, reason, now); err != nil {
			return err
		}
	}
	return nil
}

// BookingSweeper expires run-out holds and unpaid orders, and deletes holds
// past HoldRetention, once at start and then every Interval.
type BookingSweeper struct {
	Store *Store
	// Now is the clock (nil: time.Now); Interval is the period (0: 1 min).
	Now      func() time.Time
	Interval time.Duration
	// After, if set, is called after each sweep (tests).
	After func()

	lastReconcile time.Time
}

// reconcileInterval is how often the sweeper asks the bank about the
// unresolved card payments.
const reconcileInterval = 10 * time.Minute

// Run sweeps until ctx is cancelled.
func (w *BookingSweeper) Run(ctx context.Context) {
	interval := w.Interval
	if interval <= 0 {
		interval = defaultBookingSweepInterval
	}
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		w.RunOnce(ctx)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// RunOnce expires what is due now. It logs counts only, never customer data.
func (w *BookingSweeper) RunOnce(ctx context.Context) {
	now := time.Now()
	if w.Now != nil {
		now = w.Now()
	}
	holds, orders, err := w.Store.ExpireBooking(ctx, now)
	if err != nil && ctx.Err() == nil {
		log.Printf("booking: expire: %v", err)
	}
	if holds > 0 || orders > 0 {
		log.Printf("booking: expired %d holds, cancelled %d unpaid orders", holds, orders)
	}
	if n, err := w.Store.DeleteOldHolds(ctx, now); err != nil && ctx.Err() == nil {
		log.Printf("booking: delete old holds: %v", err)
	} else if n > 0 {
		log.Printf("booking: deleted %d old holds", n)
	}
	if w.lastReconcile.IsZero() || now.Sub(w.lastReconcile) >= reconcileInterval {
		w.lastReconcile = now
		if n, err := w.Store.ReconcileUnresolved(ctx, now); err != nil && ctx.Err() == nil {
			log.Printf("payments: reconcile: %v", err)
		} else if n > 0 {
			log.Printf("payments: resolved %d card payments with the bank", n)
		}
	}
	if w.After != nil {
		w.After()
	}
}
