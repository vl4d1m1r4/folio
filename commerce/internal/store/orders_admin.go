package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
)

// transitions lists the statuses each status may move to. An order that
// ships goes awaiting_fulfillment → shipped → completed; one with nothing to
// ship (booking lines only) goes awaiting_fulfillment → completed (see
// allowed).
var transitions = map[string][]string{
	StatusAwaitingFulfillment: {StatusShipped, StatusCompleted, StatusCancelled},
	StatusShipped:             {StatusCompleted},
	StatusCompleted:           {StatusRefunded},
}

// KnownStatus reports whether s is an order status.
func KnownStatus(s string) bool {
	switch s {
	case StatusAwaitingFulfillment, StatusShipped, StatusCompleted, StatusCancelled, StatusRefunded:
		return true
	}
	return false
}

// TransitionError is a status change the order's current status doesn't allow.
type TransitionError struct{ From, To string }

func (e *TransitionError) Error() string {
	return fmt.Sprintf("cannot change status from %s to %s", e.From, e.To)
}

// ErrPaymentRequired: an unpaid order with a pending appointment cannot be
// shipped or completed; it must be marked paid first (otherwise it escapes
// the unpaid limit and its appointments block their time for good).
var ErrPaymentRequired = errors.New("mark the order paid before shipping or completing it")

// unpaidBooking reports whether o is unpaid and has a pending appointment.
func unpaidBooking(o Order) bool {
	if o.PaidAt != nil {
		return false
	}
	for _, l := range o.Lines {
		if l.Appointment != nil && l.Appointment.Status == "pending" {
			return true
		}
	}
	return false
}

// allowed reports whether the order may move to status to: an order that
// ships is shipped before it completes, and one with nothing to ship is
// never shipped.
func allowed(o Order, to string) bool {
	if o.Status == StatusAwaitingFulfillment {
		switch to {
		case StatusShipped:
			return o.NeedsShipping
		case StatusCompleted:
			return !o.NeedsShipping
		}
	}
	return slices.Contains(transitions[o.Status], to)
}

// OrderEvent is one row of an order's status history.
type OrderEvent struct {
	FromStatus *string `json:"from_status"`
	ToStatus   string  `json:"to_status"`
	Note       string  `json:"note"`
	CreatedAt  string  `json:"created_at"`
}

// OrderEvents returns the order's status history, oldest first.
func (s *Store) OrderEvents(ctx context.Context, orderID int64) ([]OrderEvent, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT from_status, to_status, note, created_at FROM order_events
		WHERE order_id = ? ORDER BY id`, orderID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []OrderEvent{}
	for rows.Next() {
		var e OrderEvent
		if err := rows.Scan(&e.FromStatus, &e.ToStatus, &e.Note, &e.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// ChangeStatus moves the order to status `to` in one write transaction:
//   - shipped commits the stock checkout reserved (on_hand and reserved drop);
//   - cancelled releases it (reserved drops) and cancels the order's live
//     (held, pending or confirmed) appointments, which frees their time;
//   - refunded cancels the live appointments that have not started yet;
//   - completed sets paid_at for a cash-on-delivery order.
//
// Only appointments bought on the order (with an order line) are touched; an
// admin appointment merely linked to the order keeps its own lifecycle.
//
// It writes an order_events row and an order.status_changed outbox row (plus
// order.cancelled for a cancellation). It returns ErrNotFound, a
// *TransitionError or ErrPaymentRequired (shipping or completing an unpaid
// order with a pending appointment), in which case nothing changes.
func (s *Store) ChangeStatus(ctx context.Context, id int64, to, note string, at time.Time) (Order, error) {
	ts := at.UTC().Format(time.RFC3339)
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return Order{}, err
	}
	defer tx.Rollback()

	o, err := loadOrder(ctx, tx, `id = ?`, id)
	if err != nil {
		return Order{}, err
	}
	from := o.Status
	if !allowed(o, to) {
		return Order{}, &TransitionError{From: from, To: to}
	}
	if (to == StatusShipped || to == StatusCompleted) && unpaidBooking(o) {
		return Order{}, ErrPaymentRequired
	}

	if err := moveStock(ctx, tx, o, to); err != nil {
		return Order{}, err
	}
	switch to {
	case StatusCancelled:
		if err := endAppointments(ctx, tx, id, "cancelled", ts); err != nil {
			return Order{}, err
		}
	case StatusRefunded:
		// Money returned: the time still to come stops blocking.
		if _, err := tx.ExecContext(ctx, `UPDATE appointments SET status = 'cancelled', updated_at = ?
			WHERE order_id = ? AND order_line_id IS NOT NULL AND status IN ('held', 'pending', 'confirmed')
			AND start_utc > ?`, ts, id, ts); err != nil {
			return Order{}, err
		}
	}

	paidAt := o.PaidAt
	if to == StatusCompleted && o.PaymentMethod == PaymentMethodCOD && paidAt == nil {
		paidAt = &ts
	}
	if _, err := tx.ExecContext(ctx, `UPDATE orders SET status = ?, paid_at = ?, updated_at = ? WHERE id = ?`,
		to, paidAt, ts, id); err != nil {
		return Order{}, err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO order_events (order_id, from_status, to_status, note, created_at)
		VALUES (?, ?, ?, ?, ?)`, id, from, to, note, ts); err != nil {
		return Order{}, err
	}
	o, err = loadOrder(ctx, tx, `id = ?`, id)
	if err != nil {
		return Order{}, err
	}
	if err := EnqueueEvent(ctx, tx, "order.status_changed", o, from, at); err != nil {
		return Order{}, err
	}
	if to == StatusCancelled {
		if err := EnqueueEvent(ctx, tx, "order.cancelled", o, from, at); err != nil {
			return Order{}, err
		}
	}
	if err := tx.Commit(); err != nil {
		return Order{}, err
	}
	return o, nil
}

// moveStock applies a move of order o to status to to the stock checkout
// reserved: shipping commits it (on_hand and reserved drop), cancelling
// releases it (reserved drops); other moves leave it.
func moveStock(ctx context.Context, tx *sql.Tx, o Order, to string) error {
	for _, l := range o.Lines {
		if l.ReservedQty == 0 || l.VariantID == 0 {
			continue
		}
		// Clamped: an admin may have set on_hand below what is reserved.
		var q string
		switch to {
		case StatusShipped:
			q = `UPDATE stock SET on_hand = MAX(on_hand - ?1, 0), reserved = MAX(reserved - ?1, 0) WHERE variant_id = ?2`
		case StatusCancelled:
			q = `UPDATE stock SET reserved = MAX(reserved - ?1, 0) WHERE variant_id = ?2`
		default:
			continue
		}
		if _, err := tx.ExecContext(ctx, q, l.ReservedQty, l.VariantID); err != nil {
			return err
		}
	}
	return nil
}

// endAppointments moves the live (held, pending or confirmed) appointments
// bought on the order (those with an order line) to status (cancelled or
// expired), so they stop blocking.
func endAppointments(ctx context.Context, tx *sql.Tx, orderID int64, status, ts string) error {
	_, err := tx.ExecContext(ctx, `UPDATE appointments SET status = ?, updated_at = ?
		WHERE order_id = ? AND order_line_id IS NOT NULL AND status IN ('held', 'pending', 'confirmed')`, status, ts, orderID)
	return err
}

// SetInternalNote replaces the order's internal note.
func (s *Store) SetInternalNote(ctx context.Context, id int64, note string, at time.Time) (Order, error) {
	res, err := s.DB.ExecContext(ctx, `UPDATE orders SET internal_note = ?, updated_at = ? WHERE id = ?`,
		note, at.UTC().Format(time.RFC3339), id)
	if err != nil {
		return Order{}, err
	}
	if n, err := res.RowsAffected(); err != nil {
		return Order{}, err
	} else if n == 0 {
		return Order{}, ErrNotFound
	}
	return s.OrderByID(ctx, id)
}

// OrderSummary is one row of the admin order list.
type OrderSummary struct {
	ID            int64   `json:"id"`
	Number        int64   `json:"number"`
	Status        string  `json:"status"`
	BuyerName     string  `json:"buyer_name"`
	Email         string  `json:"email"`
	TotalMinor    int64   `json:"total_minor"`
	Currency      string  `json:"currency"`
	PaymentMethod string  `json:"payment_method"`
	CreatedAt     string  `json:"created_at"`
	PaidAt        *string `json:"paid_at"`
	PaymentReview bool    `json:"payment_review"`
	// AwaitingPayment: a card order the gateway has not confirmed yet.
	AwaitingPayment bool `json:"awaiting_payment"`
}

// OrderFilter selects orders: Status exactly (empty: any); Q matches the
// number exactly or a case-insensitive substring of email or buyer name.
type OrderFilter struct {
	Status      string
	Q           string
	Page, Limit int
	// IncludeAwaitingPayment lists unpaid card orders, hidden by default.
	IncludeAwaitingPayment bool
}

const awaitingPaymentSQL = `payment_method = 'card' AND paid_at IS NULL AND status = 'awaiting_fulfillment'`

// ListOrders returns one page of matching orders, newest first, and how many
// match in all.
//
// The search runs in Go: SQLite's lower() and LIKE fold ASCII only, and the
// buyers' names are often Cyrillic.
func (s *Store) ListOrders(ctx context.Context, f OrderFilter) ([]OrderSummary, int, error) {
	q := `SELECT id, number, status, buyer_name, email, total_minor, currency, payment_method, created_at,
		paid_at, payment_review, (` + awaitingPaymentSQL + `) FROM orders`
	var args []any
	var conds []string
	if f.Status != "" {
		conds = append(conds, `status = ?`)
		args = append(args, f.Status)
	}
	if !f.IncludeAwaitingPayment {
		conds = append(conds, `NOT (`+awaitingPaymentSQL+`)`)
	}
	where := ""
	if len(conds) > 0 {
		where = ` WHERE ` + strings.Join(conds, ` AND `)
	}
	q += where
	q += ` ORDER BY id DESC`
	offset := (f.Page - 1) * f.Limit
	search := strings.TrimSpace(f.Q)
	if search == "" {
		var total int
		cq := `SELECT COUNT(*) FROM orders` + where
		if err := s.DB.QueryRowContext(ctx, cq, args...).Scan(&total); err != nil {
			return nil, 0, err
		}
		items, err := s.scanSummaries(ctx, q+` LIMIT ? OFFSET ?`, append(args, f.Limit, offset)...)
		return items, total, err
	}

	all, err := s.scanSummaries(ctx, q, args...)
	if err != nil {
		return nil, 0, err
	}
	needle := strings.ToLower(search)
	number, numErr := strconv.ParseInt(search, 10, 64)
	matched := []OrderSummary{}
	for _, o := range all {
		if (numErr == nil && o.Number == number) || strings.Contains(strings.ToLower(o.Email), needle) ||
			strings.Contains(strings.ToLower(o.BuyerName), needle) {
			matched = append(matched, o)
		}
	}
	total := len(matched)
	if offset >= total {
		return []OrderSummary{}, total, nil
	}
	return matched[offset:min(offset+f.Limit, total)], total, nil
}

func (s *Store) scanSummaries(ctx context.Context, q string, args ...any) ([]OrderSummary, error) {
	rows, err := s.DB.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []OrderSummary{}
	for rows.Next() {
		var o OrderSummary
		if err := rows.Scan(&o.ID, &o.Number, &o.Status, &o.BuyerName, &o.Email, &o.TotalMinor, &o.Currency,
			&o.PaymentMethod, &o.CreatedAt, &o.PaidAt, &o.PaymentReview, &o.AwaitingPayment); err != nil {
			return nil, err
		}
		out = append(out, o)
	}
	return out, rows.Err()
}
