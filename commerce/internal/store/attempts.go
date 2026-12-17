package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"folio-commerce/internal/payments"
)

// Card payment errors.
var (
	ErrAlreadyPaid = errors.New("the order is already paid")
	ErrPayExpired  = errors.New("the order can no longer be paid")
)

// replacedReason is the order_events note and event Reason of an unpaid
// order cancelled because a new order was placed from the same cart.
const replacedReason = "replaced"

// Attempt is one try at paying an order by card.
type Attempt struct {
	ID          int64  `json:"id"`
	OrderID     int64  `json:"order_id"`
	Provider    string `json:"provider"`
	Mode        string `json:"mode"`
	Reference   string `json:"reference"`
	Status      string `json:"status"`
	BankRef     string `json:"bank_ref"`
	AmountMinor int64  `json:"amount_minor"`
	Currency    string `json:"currency"`
	CreatedAt   string `json:"created_at"`
}

// NewAttempt opens a payment attempt for an unpaid card order and builds the
// gateway form, whose return URLs are publicBase + /shop/pay/<provider>/ok
// and /fail. The reference is attemptReference's; provider, mode,
// amount and currency come from the current card configuration and the
// order. It fails with ErrNotFound (no such card order), ErrAlreadyPaid,
// ErrPayExpired (cancelled, past pay_by) or ErrMethodUnavailable (card is no
// longer ready).
func (s *Store) NewAttempt(ctx context.Context, orderID int64, publicBase string, at time.Time) (Attempt, payments.Form, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return Attempt{}, payments.Form{}, err
	}
	defer tx.Rollback()
	o, err := loadOrder(ctx, tx, `id = ?`, orderID)
	if err != nil {
		return Attempt{}, payments.Form{}, err
	}
	if o.PaymentMethod != PaymentMethodCard {
		return Attempt{}, payments.Form{}, ErrNotFound
	}
	if o.PaidAt != nil {
		return Attempt{}, payments.Form{}, ErrAlreadyPaid
	}
	var payBy sql.NullString
	if err := tx.QueryRowContext(ctx, `SELECT pay_by FROM orders WHERE id = ?`, orderID).Scan(&payBy); err != nil {
		return Attempt{}, payments.Form{}, err
	}
	if o.Status != StatusAwaitingFulfillment || !payBy.Valid || payBy.String <= utcString(at) {
		return Attempt{}, payments.Form{}, ErrPayExpired
	}
	cfg, err := s.cardConfig(ctx, tx, o.Currency)
	if err != nil {
		return Attempt{}, payments.Form{}, err
	}
	prov, ok := payments.Get(cfg.Settings.Provider)
	if !cfg.Ready || !ok {
		return Attempt{}, payments.Form{}, ErrMethodUnavailable
	}
	var blob []byte
	if err := tx.QueryRowContext(ctx, `SELECT ciphertext FROM payment_secrets WHERE provider = ? AND mode = ?`,
		cfg.Settings.Provider, string(cfg.Settings.Mode)).Scan(&blob); err != nil {
		return Attempt{}, payments.Form{}, err
	}
	secret, err := s.openSecret(cfg.Settings.Provider, cfg.Settings.Mode, blob)
	if err != nil {
		return Attempt{}, payments.Form{}, err
	}

	ts := utcString(at)
	// The transaction is BEGIN IMMEDIATE, so the next id is ours.
	var id int64
	if err := tx.QueryRowContext(ctx, `SELECT COALESCE(MAX(id), 0) + 1 FROM payment_attempts`).Scan(&id); err != nil {
		return Attempt{}, payments.Form{}, err
	}
	a := Attempt{
		ID: id, OrderID: o.ID, Provider: cfg.Settings.Provider, Mode: string(cfg.Settings.Mode),
		Reference: attemptReference(o.Number, id), Status: "pending",
		AmountMinor: o.Total, Currency: o.Currency, CreatedAt: ts,
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO payment_attempts (id, order_id, provider, mode, reference,
		amount_minor, currency, status, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		a.ID, a.OrderID, a.Provider, a.Mode, a.Reference, a.AmountMinor, a.Currency, a.Status, ts, ts); err != nil {
		return Attempt{}, payments.Form{}, err
	}

	base := strings.TrimRight(publicBase, "/") + "/shop/pay/" + a.Provider
	co := payments.Checkout{
		Reference: a.Reference, AmountMinor: a.AmountMinor, Currency: a.Currency, Lang: o.Lang,
		OKURL: base + "/ok", FailURL: base + "/fail",
	}
	first, last, _ := strings.Cut(strings.TrimSpace(o.Buyer.Name), " ")
	co.Buyer.FirstName, co.Buyer.LastName = first, strings.TrimSpace(last)
	co.Buyer.Email, co.Buyer.Phone = o.Buyer.Email, o.Buyer.Phone
	form, err := prov.BuildCheckout(cfg.Settings, secret, co)
	if err != nil {
		return Attempt{}, payments.Form{}, err
	}
	if err := tx.Commit(); err != nil {
		return Attempt{}, payments.Form{}, err
	}
	return a, form, nil
}

// attemptReference is "<order number>A<attempt id>": the gateways take a
// reference of at most 10 letters and digits (no "-"), so past that length it
// is "A<attempt id>" alone. Either form is unique because the id is.
func attemptReference(number, id int64) string {
	if ref := fmt.Sprintf("%dA%d", number, id); len(ref) <= 10 {
		return ref
	}
	return fmt.Sprintf("A%d", id)
}

// Attempts lists an order's payment attempts, oldest first.
func (s *Store) Attempts(ctx context.Context, orderID int64) ([]Attempt, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT id, order_id, provider, mode, reference, status, bank_ref,
		amount_minor, currency, created_at FROM payment_attempts WHERE order_id = ? ORDER BY id`, orderID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Attempt{}
	for rows.Next() {
		var a Attempt
		if err := rows.Scan(&a.ID, &a.OrderID, &a.Provider, &a.Mode, &a.Reference, &a.Status, &a.BankRef,
			&a.AmountMinor, &a.Currency, &a.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// replacePendingOrder cancels the unpaid order the cart is still paying, if
// it is awaiting fulfillment: its stock is released, its appointments are
// cancelled, its open attempts are superseded, the order_events note and the
// order.status_changed / order.cancelled Reason are "replaced". It returns
// the ids of the appointments it cancelled (the cart may take them again).
func replacePendingOrder(ctx context.Context, tx *sql.Tx, cartID int64, at time.Time) (map[int64]bool, error) {
	var pending sql.NullInt64
	err := tx.QueryRowContext(ctx, `SELECT pending_order_id FROM carts WHERE id = ?`, cartID).Scan(&pending)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && !pending.Valid) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	o, err := loadOrder(ctx, tx, `id = ?`, pending.Int64)
	if errors.Is(err, ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if o.PaidAt != nil || o.Status != StatusAwaitingFulfillment {
		return nil, nil
	}
	retake := map[int64]bool{}
	for _, l := range o.Lines {
		if a := l.Appointment; a != nil && (a.Status == "held" || a.Status == "pending" || a.Status == "confirmed") {
			retake[a.ID] = true
		}
	}
	if err := cancelOrder(ctx, tx, &o, "cancelled", replacedReason, at); err != nil {
		return nil, err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE payment_attempts SET status = 'superseded', updated_at = ?
		WHERE order_id = ? AND status = 'pending'`, utcString(at), o.ID); err != nil {
		return nil, err
	}
	return retake, nil
}
