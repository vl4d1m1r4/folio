package store

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"time"

	"folio-commerce/internal/money"
)

// Order statuses.
const (
	StatusAwaitingFulfillment = "awaiting_fulfillment"
	StatusShipped             = "shipped"
	StatusCompleted           = "completed"
	StatusCancelled           = "cancelled"
	StatusRefunded            = "refunded"
)

// Checkout errors. ErrUnavailable (cart.go) and *InsufficientStockError are
// also returned by PlaceOrder.
var (
	ErrCartEmpty         = errors.New("cart is empty")
	ErrNoShipping        = errors.New("no shipping zone for the country")
	ErrShopClosed        = errors.New("no payment method is enabled")
	ErrMethodUnavailable = errors.New("payment method is not enabled")
	ErrCartChanged       = errors.New("cart total changed")
)

type Buyer struct {
	Name  string `json:"name"`
	Email string `json:"email"`
	Phone string `json:"phone"`
}

type Address struct {
	Line1      string `json:"line1"`
	Line2      string `json:"line2"`
	City       string `json:"city"`
	PostalCode string `json:"postal_code"`
	Country    string `json:"country"`
}

// CheckoutInput is a validated checkout request. Now is the clock time used
// for sellability and timestamps (zero means time.Now).
type CheckoutInput struct {
	Lang               string
	Buyer              Buyer
	Address            Address
	Note               string
	PaymentMethod      string
	ExpectedTotalMinor int64
	Now                time.Time
}

// OrderLine is a snapshot of a bought variant. Its JSON is the admin line.
type OrderLine struct {
	Title          string `json:"title"`
	SKU            string `json:"sku"`
	Qty            int    `json:"qty"`
	UnitPriceMinor int64  `json:"unit_price_minor"`
	LineTotalMinor int64  `json:"line_total_minor"`
	VATRateBP      int    `json:"vat_rate_bp"`
	VATMinor       int64  `json:"vat_minor"`
	VariantID      int64  `json:"variant_id"`
	ProductID      int64  `json:"product_id"`
	// ReservedQty is what checkout reserved (Qty when tracked, else 0);
	// shipping commits it and cancelling releases it.
	ReservedQty int `json:"-"`
}

// Order is a stored order. Its JSON is the admin order (also the outbox
// payload's "order"); the public shape is built in the api package.
type Order struct {
	ID            int64       `json:"id"`
	Number        int64       `json:"number"`
	Token         string      `json:"token"`
	Status        string      `json:"status"`
	Lang          string      `json:"lang"`
	Currency      string      `json:"currency"`
	PaymentMethod string      `json:"payment_method"`
	CreatedAt     string      `json:"created_at"`
	Buyer         Buyer       `json:"buyer"`
	Address       Address     `json:"address"`
	Note          string      `json:"note"`
	ShippingZone  string      `json:"shipping_zone"`
	Lines         []OrderLine `json:"lines"`
	Subtotal      int64       `json:"subtotal_minor"`
	Shipping      int64       `json:"shipping_minor"`
	ShippingVAT   int64       `json:"shipping_vat_minor"`
	VATTotal      int64       `json:"vat_total_minor"`
	Total         int64       `json:"total_minor"`
	InternalNote  string      `json:"internal_note"`
	PaidAt        *string     `json:"paid_at"`
	UpdatedAt     string      `json:"-"`
}

// Totals are an order's money figures.
type Totals struct {
	Subtotal, Shipping, ShippingVAT, VATTotal, Total int64
}

// ComputeTotals sums the lines (whose VATMinor is already set), adds the
// zone's shipping for the subtotal and its VAT at shippingVATRateBP.
func ComputeTotals(lines []OrderLine, zone Zone, shippingVATRateBP int) Totals {
	var t Totals
	for _, l := range lines {
		t.Subtotal += l.LineTotalMinor
		t.VATTotal += l.VATMinor
	}
	t.Shipping = zone.ShippingMinor(t.Subtotal)
	t.ShippingVAT = money.VATFromGross(t.Shipping, shippingVATRateBP)
	t.VATTotal += t.ShippingVAT
	t.Total = t.Subtotal + t.Shipping
	return t
}

// newPublicToken returns 24 random bytes, base64url without padding.
func newPublicToken() (string, error) {
	b := make([]byte, 24)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// PlaceOrder turns the cart into an order in one write transaction (BEGIN
// IMMEDIATE, so concurrent checkouts are serialised): it checks the payment
// method and shipping zone, re-reads every price, recomputes the totals and
// compares them with in.ExpectedTotalMinor, checks and reserves stock, takes
// the next order number, writes the order, its lines, the first event and an
// order.created outbox row, and empties the cart. Any error leaves nothing
// behind. A cartID of 0 is an empty cart.
func (s *Store) PlaceOrder(ctx context.Context, cartID int64, in CheckoutInput) (Order, error) {
	at := in.Now
	if at.IsZero() {
		at = time.Now()
	}
	ts := at.UTC().Format(time.RFC3339)

	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return Order{}, err
	}
	defer tx.Rollback()

	set, err := readSettings(ctx, tx)
	if err != nil {
		return Order{}, err
	}
	methods := set.PaymentMethods()
	if len(methods) == 0 {
		return Order{}, ErrShopClosed
	}
	if !slices.Contains(methods, in.PaymentMethod) {
		return Order{}, ErrMethodUnavailable
	}
	zones, err := readZones(ctx, tx)
	if err != nil {
		return Order{}, err
	}
	zone, ok := ZoneFor(zones, in.Address.Country)
	if !ok {
		return Order{}, ErrNoShipping
	}

	cart, err := cartLines(ctx, tx, cartID, at)
	if err != nil {
		return Order{}, err
	}
	// Stock is checked separately below, so "sellable" here ignores it.
	sellable := 0
	for _, l := range cart {
		if l.InCatalog && l.Sellable {
			sellable++
		}
	}
	if sellable == 0 {
		return Order{}, ErrCartEmpty
	}
	if sellable != len(cart) {
		return Order{}, ErrUnavailable
	}

	lines := make([]OrderLine, 0, len(cart))
	for _, l := range cart {
		total := l.UnitPriceMinor * int64(l.Qty)
		reserved := 0
		if l.Tracked {
			reserved = l.Qty
		}
		lines = append(lines, OrderLine{
			Title: PickTitle(l.Titles, in.Lang), SKU: l.SKU, Qty: l.Qty,
			UnitPriceMinor: l.UnitPriceMinor, LineTotalMinor: total,
			VATRateBP: l.VATRateBP, VATMinor: money.VATFromGross(total, l.VATRateBP),
			VariantID: l.VariantID, ProductID: l.ProductID, ReservedQty: reserved,
		})
	}
	// Stock before the total: the cart response leaves a sold-out line out of
	// its subtotal, so checking the total first would answer cart_changed to
	// every retry and never say which line ran out.
	for _, l := range cart {
		if l.Tracked && int64(l.Qty) > l.Stock {
			return Order{}, &InsufficientStockError{VariantID: l.VariantID, Available: l.Stock}
		}
	}
	totals := ComputeTotals(lines, zone, set.ShippingVATRateBP)
	if totals.Total != in.ExpectedTotalMinor {
		return Order{}, ErrCartChanged
	}

	for _, l := range cart {
		if !l.Tracked {
			continue
		}
		// Guarded so the reservation can never exceed what is on hand.
		res, err := tx.ExecContext(ctx, `UPDATE stock SET reserved = reserved + ?
			WHERE variant_id = ? AND track_stock = 1 AND on_hand - reserved >= ?`, l.Qty, l.VariantID, l.Qty)
		if err != nil {
			return Order{}, err
		}
		if n, err := res.RowsAffected(); err != nil {
			return Order{}, err
		} else if n != 1 {
			return Order{}, &InsufficientStockError{VariantID: l.VariantID, Available: l.Stock}
		}
	}

	number, err := takeOrderNumber(ctx, tx)
	if err != nil {
		return Order{}, err
	}
	token, err := newPublicToken()
	if err != nil {
		return Order{}, err
	}
	res, err := tx.ExecContext(ctx, `INSERT INTO orders (number, public_token, status, lang, currency, payment_method,
		buyer_name, email, phone, address_line1, address_line2, city, postal_code, country, note, shipping_zone,
		subtotal_minor, shipping_minor, shipping_vat_minor, vat_total_minor, total_minor, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		number, token, StatusAwaitingFulfillment, in.Lang, set.Currency, in.PaymentMethod,
		in.Buyer.Name, in.Buyer.Email, in.Buyer.Phone, in.Address.Line1, in.Address.Line2, in.Address.City,
		in.Address.PostalCode, in.Address.Country, in.Note, zone.Name,
		totals.Subtotal, totals.Shipping, totals.ShippingVAT, totals.VATTotal, totals.Total, ts, ts)
	if err != nil {
		return Order{}, err
	}
	orderID, err := res.LastInsertId()
	if err != nil {
		return Order{}, err
	}
	for _, l := range lines {
		if _, err := tx.ExecContext(ctx, `INSERT INTO order_lines (order_id, variant_id, product_id, sku, title,
			qty, unit_price_minor, line_total_minor, vat_rate_bp, vat_minor, reserved_qty)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			orderID, l.VariantID, l.ProductID, l.SKU, l.Title, l.Qty, l.UnitPriceMinor, l.LineTotalMinor,
			l.VATRateBP, l.VATMinor, l.ReservedQty); err != nil {
			return Order{}, err
		}
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO order_events (order_id, from_status, to_status, created_at)
		VALUES (?, NULL, ?, ?)`, orderID, StatusAwaitingFulfillment, ts); err != nil {
		return Order{}, err
	}
	order, err := loadOrder(ctx, tx, `id = ?`, orderID)
	if err != nil {
		return Order{}, err
	}
	if err := EnqueueEvent(ctx, tx, "order.created", order, "", at); err != nil {
		return Order{}, err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM cart_items WHERE cart_id = ?`, cartID); err != nil {
		return Order{}, err
	}
	if err := touchCart(ctx, tx, cartID, at); err != nil {
		return Order{}, err
	}
	if err := tx.Commit(); err != nil {
		return Order{}, err
	}
	return order, nil
}

// takeOrderNumber returns next_order_number (1001 when unset) and advances
// it. It never returns a number at or below an existing order's, and fails on
// a value that does not parse.
func takeOrderNumber(ctx context.Context, tx *sql.Tx) (int64, error) {
	n := int64(1001)
	var raw string
	err := tx.QueryRowContext(ctx, `SELECT value FROM settings WHERE key = 'next_order_number'`).Scan(&raw)
	switch {
	case errors.Is(err, sql.ErrNoRows):
	case err != nil:
		return 0, err
	default:
		if n, err = strconv.ParseInt(raw, 10, 64); err != nil || n < 1 {
			return 0, fmt.Errorf("invalid next_order_number setting %q", raw)
		}
	}
	var maxNum int64
	if err := tx.QueryRowContext(ctx, `SELECT COALESCE(MAX(number), 0) FROM orders`).Scan(&maxNum); err != nil {
		return 0, err
	}
	n = max(n, maxNum+1)
	if _, err := tx.ExecContext(ctx, `INSERT INTO settings (key, value) VALUES ('next_order_number', ?)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value`, strconv.FormatInt(n+1, 10)); err != nil {
		return 0, err
	}
	return n, nil
}

// OrderByToken returns the order with the public token, or ErrNotFound.
func (s *Store) OrderByToken(ctx context.Context, token string) (Order, error) {
	if token == "" {
		return Order{}, ErrNotFound
	}
	return loadOrder(ctx, s.DB, `public_token = ?`, token)
}

// OrderByID returns the order with the id, or ErrNotFound.
func (s *Store) OrderByID(ctx context.Context, id int64) (Order, error) {
	return loadOrder(ctx, s.DB, `id = ?`, id)
}

// loadOrder reads one order and its lines; where is a fixed condition with
// one placeholder.
func loadOrder(ctx context.Context, q rowsQueryer, where string, arg any) (Order, error) {
	var o Order
	err := q.QueryRowContext(ctx, `SELECT id, number, public_token, status, lang, currency, payment_method,
		buyer_name, email, phone, address_line1, address_line2, city, postal_code, country, note, shipping_zone,
		subtotal_minor, shipping_minor, shipping_vat_minor, vat_total_minor, total_minor, internal_note, paid_at,
		created_at, updated_at FROM orders WHERE `+where, arg).Scan(
		&o.ID, &o.Number, &o.Token, &o.Status, &o.Lang, &o.Currency, &o.PaymentMethod,
		&o.Buyer.Name, &o.Buyer.Email, &o.Buyer.Phone, &o.Address.Line1, &o.Address.Line2, &o.Address.City,
		&o.Address.PostalCode, &o.Address.Country, &o.Note, &o.ShippingZone,
		&o.Subtotal, &o.Shipping, &o.ShippingVAT, &o.VATTotal, &o.Total, &o.InternalNote, &o.PaidAt,
		&o.CreatedAt, &o.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return Order{}, ErrNotFound
	}
	if err != nil {
		return Order{}, err
	}
	rows, err := q.QueryContext(ctx, `SELECT title, sku, qty, unit_price_minor, line_total_minor, vat_rate_bp,
		vat_minor, COALESCE(variant_id, 0), COALESCE(product_id, 0), reserved_qty FROM order_lines WHERE order_id = ? ORDER BY id`, o.ID)
	if err != nil {
		return Order{}, err
	}
	defer rows.Close()
	o.Lines = []OrderLine{}
	for rows.Next() {
		var l OrderLine
		if err := rows.Scan(&l.Title, &l.SKU, &l.Qty, &l.UnitPriceMinor, &l.LineTotalMinor, &l.VATRateBP,
			&l.VATMinor, &l.VariantID, &l.ProductID, &l.ReservedQty); err != nil {
			return Order{}, err
		}
		o.Lines = append(o.Lines, l)
	}
	return o, rows.Err()
}
