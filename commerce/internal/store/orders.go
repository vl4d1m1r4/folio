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
	// Appointment is the appointment a booking line bought, else nil. A
	// booking line is never shipped.
	Appointment *OrderAppointment `json:"appointment,omitempty"`
}

// OrderAppointment is a booking line's appointment as it is now. Times are
// RFC3339 UTC; BaseMinor + FeeMinor is the line's unit price.
type OrderAppointment struct {
	ID          int64   `json:"id"`
	CalendarID  int64   `json:"calendar_id"`
	Start       string  `json:"start_utc"`
	End         string  `json:"end_utc"`
	CalendarTZ  string  `json:"calendar_tz"`
	BuyerTZ     string  `json:"buyer_tz"`
	DurationMin int     `json:"duration_min"`
	BaseMinor   int64   `json:"base_minor"`
	FeeMinor    int64   `json:"fee_minor"`
	Status      string  `json:"status"`
	PayBy       *string `json:"pay_by"`
	NeedsReview string  `json:"needs_review"`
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
	// PayBy: the end of the payment window of a card order (RFC3339 UTC);
	// nil otherwise. Public only; the admin shape omits it.
	PayBy *string `json:"-"`
	// PaymentReview: a payment came in after the order was cancelled.
	PaymentReview bool `json:"payment_review"`
	// NeedsShipping: the order has a line that is not a booking line.
	NeedsShipping bool   `json:"needs_shipping"`
	UpdatedAt     string `json:"-"`
}

// Totals are an order's money figures.
type Totals struct {
	Subtotal, Shipping, ShippingVAT, VATTotal, Total int64
}

// ComputeTotals sums the lines (whose VATMinor is already set), adds the
// zone's shipping and its VAT at shippingVATRateBP. Booking lines are not
// shipped: shipping (and its free-over threshold) uses the other lines'
// subtotal, and is 0 when there are none.
func ComputeTotals(lines []OrderLine, zone Zone, shippingVATRateBP int) Totals {
	var t Totals
	var shipped int64
	ships := false
	for _, l := range lines {
		t.Subtotal += l.LineTotalMinor
		t.VATTotal += l.VATMinor
		if l.Appointment == nil {
			shipped += l.LineTotalMinor
			ships = true
		}
	}
	if ships {
		t.Shipping = zone.ShippingMinor(shipped)
	}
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
// IMMEDIATE, so concurrent checkouts and holds are serialised): it checks the
// payment method (never cash on delivery with a booking line) and, when a
// line ships, the shipping zone (otherwise the address is dropped, the zone
// is "" and shipping 0), re-reads every price, checks stock, re-checks each
// booking line's slot (a live hold of the cart passes; an expired one is
// taken again if still free, else *SlotTakenError), recomputes the totals and
// compares them with in.ExpectedTotalMinor, reserves stock, takes the next
// order number, writes the order, its lines, the first event and an
// order.created outbox row, makes the appointments pending with their order,
// line and pay-by time, and empties the cart. A card order instead gets a
// pay_by (end of the payment window, capped at its earliest appointment,
// shared by its appointments), enqueues no order.created and keeps the cart,
// which remembers it as pending_order_id. An unpaid order the cart was still
// paying is cancelled first (reason "replaced"). Any error leaves nothing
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

	set, err := s.readSettings(ctx, tx)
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

	// An unpaid order the cart is still paying is replaced by this one: its
	// stock and appointments come back before the cart is read again.
	retake, err := replacePendingOrder(ctx, tx, cartID, at)
	if err != nil {
		return Order{}, err
	}
	cart, err := cartLines(ctx, tx, cartID, at)
	if err != nil {
		return Order{}, err
	}
	hasBooking, needsShipping := false, false
	for _, l := range cart {
		if l.Booking != nil {
			hasBooking = true
		} else {
			needsShipping = true
		}
	}
	if !slices.Contains(set.MethodsFor(hasBooking), in.PaymentMethod) {
		return Order{}, ErrMethodUnavailable
	}
	var zone Zone
	addr := in.Address
	if needsShipping {
		zones, err := readZones(ctx, tx)
		if err != nil {
			return Order{}, err
		}
		var ok bool
		if zone, ok = ZoneFor(zones, addr.Country); !ok {
			return Order{}, ErrNoShipping
		}
	} else {
		addr = Address{}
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

	var bset BookingSettings
	if hasBooking {
		if bset, err = readBookingSettings(ctx, tx); err != nil {
			return Order{}, err
		}
	}
	// A card order must be paid by the end of the payment window, and never
	// after its earliest appointment starts; its appointments share pay_by.
	isCard := in.PaymentMethod == PaymentMethodCard
	var orderPayBy any
	var cardPayBy time.Time
	if isCard {
		cfg, err := s.cardConfig(ctx, tx, set.Currency)
		if err != nil {
			return Order{}, err
		}
		cardPayBy = at.Add(time.Duration(cfg.WindowMinutes) * time.Minute)
		for _, l := range cart {
			if l.Booking != nil && l.Booking.Start.Before(cardPayBy) {
				cardPayBy = l.Booking.Start
			}
		}
		orderPayBy = utcString(cardPayBy)
	}
	lines := make([]OrderLine, 0, len(cart))
	for _, l := range cart {
		total := l.UnitPriceMinor * int64(l.Qty)
		reserved := 0
		if l.Tracked {
			reserved = l.Qty
		}
		line := OrderLine{
			Title: PickTitle(l.Titles, in.Lang), SKU: l.SKU, Qty: l.Qty,
			UnitPriceMinor: l.UnitPriceMinor, LineTotalMinor: total,
			VATRateBP: l.VATRateBP, VATMinor: money.VATFromGross(total, l.VATRateBP),
			VariantID: l.VariantID, ProductID: l.ProductID, ReservedQty: reserved,
		}
		if b := l.Booking; b != nil {
			payBy := at.Add(time.Duration(bset.UnpaidLimitHours) * time.Hour)
			if b.Start.Before(payBy) {
				payBy = b.Start
			}
			if isCard {
				payBy = cardPayBy
			}
			p := utcString(payBy)
			line.Appointment = &OrderAppointment{
				ID: b.AppointmentID, CalendarID: b.CalendarID, Start: utcString(b.Start), End: utcString(b.End),
				CalendarTZ: b.CalendarTZ, BuyerTZ: b.BuyerTZ, DurationMin: b.DurationMin,
				BaseMinor: l.UnitPriceMinor - b.FeeMinor, FeeMinor: b.FeeMinor, Status: "pending", PayBy: &p,
			}
		}
		lines = append(lines, line)
	}
	// Stock before the total: the cart response leaves a sold-out line out of
	// its subtotal, so checking the total first would answer cart_changed to
	// every retry and never say which line ran out.
	for _, l := range cart {
		if l.Tracked && int64(l.Qty) > l.Stock {
			return Order{}, &InsufficientStockError{VariantID: l.VariantID, Available: l.Stock}
		}
	}
	// The slots before the total: a taken slot needs the buyer to choose
	// another time, whatever the price.
	for _, l := range cart {
		if l.Booking != nil {
			if err := takeBookedSlot(ctx, tx, l, at, retake[l.Booking.AppointmentID]); err != nil {
				return Order{}, err
			}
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
		subtotal_minor, shipping_minor, shipping_vat_minor, vat_total_minor, total_minor, pay_by, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		number, token, StatusAwaitingFulfillment, in.Lang, set.Currency, in.PaymentMethod,
		in.Buyer.Name, in.Buyer.Email, in.Buyer.Phone, addr.Line1, addr.Line2, addr.City,
		addr.PostalCode, addr.Country, in.Note, zone.Name,
		totals.Subtotal, totals.Shipping, totals.ShippingVAT, totals.VATTotal, totals.Total, orderPayBy, ts, ts)
	if err != nil {
		return Order{}, err
	}
	orderID, err := res.LastInsertId()
	if err != nil {
		return Order{}, err
	}
	for _, l := range lines {
		var apptID any
		if l.Appointment != nil {
			apptID = l.Appointment.ID
		}
		res, err := tx.ExecContext(ctx, `INSERT INTO order_lines (order_id, variant_id, product_id, sku, title,
			qty, unit_price_minor, line_total_minor, vat_rate_bp, vat_minor, reserved_qty, appointment_id)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			orderID, l.VariantID, l.ProductID, l.SKU, l.Title, l.Qty, l.UnitPriceMinor, l.LineTotalMinor,
			l.VATRateBP, l.VATMinor, l.ReservedQty, apptID)
		if err != nil {
			return Order{}, err
		}
		a := l.Appointment
		if a == nil {
			continue
		}
		lineID, err := res.LastInsertId()
		if err != nil {
			return Order{}, err
		}
		// The appointment's price snapshot becomes what was charged.
		if _, err := tx.ExecContext(ctx, `UPDATE appointments SET order_id = ?, order_line_id = ?, pay_by = ?,
			base_price_minor = ?, fee_minor = ?, updated_at = ? WHERE id = ?`,
			orderID, lineID, *a.PayBy, a.BaseMinor, a.FeeMinor, ts, a.ID); err != nil {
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
	if isCard {
		// A card order is announced once paid; the cart stays until then and
		// remembers the order it is paying.
		if _, err := tx.ExecContext(ctx, `UPDATE carts SET pending_order_id = ? WHERE id = ?`, orderID, cartID); err != nil {
			return Order{}, err
		}
	} else {
		if err := EnqueueEvent(ctx, tx, "order.created", order, "", at); err != nil {
			return Order{}, err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM cart_items WHERE cart_id = ?`, cartID); err != nil {
			return Order{}, err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE carts SET pending_order_id = NULL WHERE id = ?`, cartID); err != nil {
			return Order{}, err
		}
	}
	if err := touchCart(ctx, tx, cartID, at); err != nil {
		return Order{}, err
	}
	if err := tx.Commit(); err != nil {
		return Order{}, err
	}
	return order, nil
}

// takeBookedSlot makes a booking line's appointment pending (no longer a
// hold), so it blocks its time from now on. A live hold of the cart is kept
// as it is. An expired one (still held, or already marked expired) is taken
// again only if its start is still one the public times query would offer,
// leaving the appointment itself out of the busy time, and then takes the
// product's current duration and buffer; otherwise, or for any
// other status, the line's slot is taken (*SlotTakenError). A start that is
// not after at is refused the same way, live hold or not (checkout answers
// 409 slot_taken, so the buyer picks another time). A product that is no
// longer bookable on the calendar is ErrUnavailable.
func takeBookedSlot(ctx context.Context, tx *sql.Tx, l CartLine, at time.Time, retake bool) error {
	b := l.Booking
	// A start that has come can no longer be bought, even under a live hold.
	if !b.Start.After(at) {
		return &SlotTakenError{LineID: l.LineID}
	}
	if !b.Live {
		// retake: the appointment was cancelled just now with the order this
		// one replaces, so it is checked again like an expired hold.
		if b.Status != "held" && b.Status != "expired" && !(retake && b.Status == "cancelled") {
			return &SlotTakenError{LineID: l.LineID}
		}
		t, err := resolveBooking(ctx, tx, b.ProductID, b.CalendarID, at)
		if errors.Is(err, ErrNotBookable) {
			return ErrUnavailable
		}
		if err != nil {
			return err
		}
		loc, err := loadZone(b.BuyerTZ)
		if err != nil {
			loc = t.calLoc
		}
		err = checkStart(ctx, tx, t, b.ProductID, b.CalendarID, b.Start, loc, at, b.AppointmentID, false)
		var taken *SlotTakenError
		if errors.As(err, &taken) || errors.Is(err, ErrNotBookable) {
			return &SlotTakenError{LineID: l.LineID}
		}
		if err != nil {
			return err
		}
		// The start was checked with the product's current length and
		// buffer, so the appointment takes them too.
		end := b.Start.Add(time.Duration(t.booking.DurationMin) * time.Minute)
		blockEnd := end.Add(time.Duration(t.booking.BufferAfterMin) * time.Minute)
		if _, err := tx.ExecContext(ctx, `UPDATE appointments SET end_utc = ?, block_end_utc = ?, duration_min = ?
			WHERE id = ?`, utcString(end), utcString(blockEnd), t.booking.DurationMin, b.AppointmentID); err != nil {
			return err
		}
	}
	_, err := tx.ExecContext(ctx, `UPDATE appointments SET status = 'pending', hold_expires_at = NULL,
		updated_at = ? WHERE id = ?`, utcString(at), b.AppointmentID)
	return err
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
		subtotal_minor, shipping_minor, shipping_vat_minor, vat_total_minor, total_minor, internal_note, paid_at, pay_by,
		payment_review, created_at, updated_at FROM orders WHERE `+where, arg).Scan(
		&o.ID, &o.Number, &o.Token, &o.Status, &o.Lang, &o.Currency, &o.PaymentMethod,
		&o.Buyer.Name, &o.Buyer.Email, &o.Buyer.Phone, &o.Address.Line1, &o.Address.Line2, &o.Address.City,
		&o.Address.PostalCode, &o.Address.Country, &o.Note, &o.ShippingZone,
		&o.Subtotal, &o.Shipping, &o.ShippingVAT, &o.VATTotal, &o.Total, &o.InternalNote, &o.PaidAt, &o.PayBy,
		&o.PaymentReview, &o.CreatedAt, &o.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return Order{}, ErrNotFound
	}
	if err != nil {
		return Order{}, err
	}
	rows, err := q.QueryContext(ctx, `SELECT ol.title, ol.sku, ol.qty, ol.unit_price_minor, ol.line_total_minor,
		ol.vat_rate_bp, ol.vat_minor, COALESCE(ol.variant_id, 0), COALESCE(ol.product_id, 0), ol.reserved_qty,
		a.id, a.calendar_id, a.start_utc, a.end_utc, a.calendar_tz, a.buyer_tz, a.duration_min,
		a.base_price_minor, a.fee_minor, a.status, a.pay_by, a.needs_review
		FROM order_lines ol LEFT JOIN appointments a ON a.id = ol.appointment_id
		WHERE ol.order_id = ? ORDER BY ol.id`, o.ID)
	if err != nil {
		return Order{}, err
	}
	defer rows.Close()
	o.Lines = []OrderLine{}
	for rows.Next() {
		var l OrderLine
		var a struct {
			id, calendarID, durationMin, base, fee sql.NullInt64
			start, end, calTZ, buyerTZ, status     sql.NullString
			payBy, needsReview                     sql.NullString
		}
		if err := rows.Scan(&l.Title, &l.SKU, &l.Qty, &l.UnitPriceMinor, &l.LineTotalMinor, &l.VATRateBP,
			&l.VATMinor, &l.VariantID, &l.ProductID, &l.ReservedQty,
			&a.id, &a.calendarID, &a.start, &a.end, &a.calTZ, &a.buyerTZ, &a.durationMin,
			&a.base, &a.fee, &a.status, &a.payBy, &a.needsReview); err != nil {
			return Order{}, err
		}
		if a.id.Valid {
			l.Appointment = &OrderAppointment{
				ID: a.id.Int64, CalendarID: a.calendarID.Int64, Start: a.start.String, End: a.end.String,
				CalendarTZ: a.calTZ.String, BuyerTZ: a.buyerTZ.String, DurationMin: int(a.durationMin.Int64),
				BaseMinor: a.base.Int64, FeeMinor: a.fee.Int64, Status: a.status.String,
				NeedsReview: a.needsReview.String,
			}
			if a.payBy.Valid {
				p := a.payBy.String
				l.Appointment.PayBy = &p
			}
		} else {
			o.NeedsShipping = true
		}
		o.Lines = append(o.Lines, l)
	}
	return o, rows.Err()
}
