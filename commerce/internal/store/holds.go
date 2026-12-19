package store

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"folio-commerce/internal/booking"
)

// Bounds of a hold's client key, a per-attempt random string from the browser.
const (
	minClientKey = 8
	maxClientKey = 64
)

// SlotTakenError means the start is on the grid and inside open hours, but
// another live appointment blocks it. LineID is the cart line concerned (0 on
// a hold).
type SlotTakenError struct{ LineID int64 }

func (e *SlotTakenError) Error() string { return "slot taken" }

// HoldInput asks to hold one start of a product on a calendar.
type HoldInput struct {
	CartID                int64 // 0 = create a cart
	ProductID, CalendarID int64
	Start                 time.Time
	BuyerTZ               string // zone the buyer picked the start in; "" = booking_display_time_zone
	ClientKey             string // 8..64 chars, from the browser, per attempt
	Now                   time.Time
}

// Hold is a held slot and the cart line holding it.
type Hold struct {
	CartID                int64
	CartToken             string // only when a cart was created
	LineID, AppointmentID int64
	Start, End, ExpiresAt time.Time
	BaseMinor, FeeMinor   int64
}

// HoldSlot holds a slot as its own cart line, in one write transaction (BEGIN
// IMMEDIATE, so concurrent holds are serialised and two can never overlap on
// one calendar). The start must be one the public times query offers for its
// local date in BuyerTZ: otherwise ErrNotBookable, or *SlotTakenError when
// only a live appointment is in the way. A repeat with the same cart and
// ClientKey returns the first hold and writes nothing; the same key for
// another slot is a *FieldError for client_key. An invalid client key or
// buyer zone is a *FieldError too.
func (s *Store) HoldSlot(ctx context.Context, in HoldInput) (Hold, error) {
	if n := len(in.ClientKey); n < minClientKey || n > maxClientKey {
		return Hold{}, &FieldError{Field: "client_key"}
	}
	now := in.Now
	if now.IsZero() {
		now = time.Now()
	}
	start := in.Start.UTC()

	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return Hold{}, err
	}
	defer tx.Rollback()

	if in.CartID != 0 {
		h, found, err := existingHold(ctx, tx, in.CartID, in.ClientKey)
		if err != nil {
			return Hold{}, err
		}
		if found {
			if h.productID != in.ProductID || h.calendarID != in.CalendarID || !h.Start.Equal(start) {
				return Hold{}, &FieldError{Field: "client_key"}
			}
			return h.Hold, nil
		}
	}

	t, err := resolveBooking(ctx, tx, in.ProductID, in.CalendarID, now)
	if err != nil {
		return Hold{}, err
	}
	tz := in.BuyerTZ
	if tz == "" {
		tz = t.settings.DisplayTimeZone
	}
	loc, err := loadZone(tz)
	if err != nil {
		return Hold{}, &FieldError{Field: "tz"}
	}
	if err := checkStart(ctx, tx, t, in.ProductID, in.CalendarID, start, loc, now, 0, false); err != nil {
		return Hold{}, err
	}

	cartID, token := in.CartID, ""
	// A cart swept since its cookie was read is "no cart": start a new one.
	if cartID != 0 {
		if ok, err := cartExists(ctx, tx, cartID); err != nil {
			return Hold{}, err
		} else if !ok {
			cartID = 0
		}
	}
	if cartID == 0 {
		if cartID, token, err = createCart(ctx, tx, now); err != nil {
			return Hold{}, err
		}
	}
	h := Hold{
		CartID: cartID, CartToken: token, Start: start,
		End:       start.Add(time.Duration(t.booking.DurationMin) * time.Minute),
		ExpiresAt: now.Add(time.Duration(t.settings.HoldMinutes) * time.Minute).UTC(),
		BaseMinor: t.quote.BaseMinor, FeeMinor: t.quote.FeeMinor,
	}
	blockEnd := h.End.Add(time.Duration(t.booking.BufferAfterMin) * time.Minute)
	ts := utcString(now)
	res, err := tx.ExecContext(ctx, `INSERT INTO appointments (calendar_id, product_id, variant_id,
		start_utc, end_utc, block_end_utc, calendar_tz, buyer_tz, duration_min, base_price_minor, fee_minor,
		status, source, client_key, cart_id, hold_expires_at, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 'held', 'site', ?, ?, ?, ?, ?)`,
		in.CalendarID, in.ProductID, t.quote.VariantID, utcString(h.Start), utcString(h.End), utcString(blockEnd),
		t.calLoc.String(), tz, t.booking.DurationMin, h.BaseMinor, h.FeeMinor,
		in.ClientKey, cartID, utcString(h.ExpiresAt), ts, ts)
	if err != nil {
		return Hold{}, err
	}
	if h.AppointmentID, err = res.LastInsertId(); err != nil {
		return Hold{}, err
	}
	res, err = tx.ExecContext(ctx, `INSERT INTO cart_items (cart_id, variant_id, qty, seen_price_minor,
		seen_available, added_at, appointment_id) VALUES (?, ?, 1, ?, 1, ?, ?)`,
		cartID, t.quote.VariantID, t.quote.TotalMinor, ts, h.AppointmentID)
	if err != nil {
		return Hold{}, err
	}
	if h.LineID, err = res.LastInsertId(); err != nil {
		return Hold{}, err
	}
	if err := touchCart(ctx, tx, cartID, now); err != nil {
		return Hold{}, err
	}
	if err := tx.Commit(); err != nil {
		return Hold{}, err
	}
	return h, nil
}

// checkStart requires start among the starts the public times query returns
// for its local date in loc, leaving appointment excludeID (0 = none) out of
// the busy time. When it is missing, the same query with busy time ignored
// tells a taken start (*SlotTakenError) from an invalid one. admin uses the
// admin policy (no min notice, no max advance; the past is still refused).
func checkStart(ctx context.Context, tx *sql.Tx, t bookingTarget, productID, calendarID int64, start time.Time,
	loc *time.Location, now time.Time, excludeID int64, admin bool) error {
	l := start.In(loc)
	day := time.Date(l.Year(), l.Month(), l.Day(), 0, 0, 0, 0, loc)
	aq := AvailabilityQuery{
		ProductID: productID, CalendarID: calendarID,
		From: day.UTC(), To: day.AddDate(0, 0, 1).UTC(), Display: loc, Now: now,
		ExcludeAppointmentID: excludeID, Admin: admin,
	}
	days, err := availabilityFor(ctx, tx, t, aq)
	if err != nil {
		return err
	}
	if hasStart(days, start) {
		return nil
	}
	aq.ignoreBusy = true
	if days, err = availabilityFor(ctx, tx, t, aq); err != nil {
		return err
	}
	if hasStart(days, start) {
		return &SlotTakenError{}
	}
	return ErrNotBookable
}

func hasStart(days []booking.Day, start time.Time) bool {
	for _, d := range days {
		for _, s := range d.Slots {
			if s.Start.Equal(start) {
				return true
			}
		}
	}
	return false
}

type keyedHold struct {
	Hold
	productID, calendarID int64
}

// existingHold finds the hold a cart already made with a client key. A key
// whose appointment has no line in the cart (checked out, or removed) is
// spent: *FieldError for client_key.
func existingHold(ctx context.Context, tx *sql.Tx, cartID int64, key string) (keyedHold, bool, error) {
	var h keyedHold
	var start, end string
	var expires sql.NullString
	var line sql.NullInt64
	err := tx.QueryRowContext(ctx, `SELECT a.id, a.product_id, a.calendar_id, a.start_utc, a.end_utc,
		a.hold_expires_at, a.base_price_minor, a.fee_minor, ci.id
		FROM appointments a LEFT JOIN cart_items ci ON ci.appointment_id = a.id AND ci.cart_id = a.cart_id
		WHERE a.cart_id = ? AND a.client_key = ?`, cartID, key).
		Scan(&h.AppointmentID, &h.productID, &h.calendarID, &start, &end, &expires, &h.BaseMinor, &h.FeeMinor, &line)
	if errors.Is(err, sql.ErrNoRows) {
		return keyedHold{}, false, nil
	}
	if err != nil {
		return keyedHold{}, false, err
	}
	if !line.Valid {
		return keyedHold{}, false, &FieldError{Field: "client_key"}
	}
	var err1, err2, err3 error
	h.Start, err1 = time.Parse(time.RFC3339, start)
	h.End, err2 = time.Parse(time.RFC3339, end)
	if expires.Valid {
		h.ExpiresAt, err3 = time.Parse(time.RFC3339, expires.String)
	}
	if err := errors.Join(err1, err2, err3); err != nil {
		return keyedHold{}, false, err
	}
	h.CartID, h.LineID = cartID, line.Int64
	h.Start, h.End, h.ExpiresAt = h.Start.UTC(), h.End.UTC(), h.ExpiresAt.UTC()
	return h, true, nil
}

// RemoveCartLine removes a cart line by id and, for a booking line, deletes
// its appointment while it is a hold that was never ordered (held, or
// expired by the sweeper; anything else is left alone),
// in one transaction. A line that is not in the cart is ErrNotInCart.
func (s *Store) RemoveCartLine(ctx context.Context, cartID, lineID int64, at time.Time) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var appt sql.NullInt64
	err = tx.QueryRowContext(ctx, `SELECT appointment_id FROM cart_items WHERE id = ? AND cart_id = ?`,
		lineID, cartID).Scan(&appt)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotInCart
	}
	if err != nil {
		return err
	}
	// The line first: it references the appointment.
	if _, err := tx.ExecContext(ctx, `DELETE FROM cart_items WHERE id = ?`, lineID); err != nil {
		return err
	}
	if appt.Valid {
		// Only a hold that was never ordered (held, or expired by the
		// sweeper) goes; an appointment with an order is never deleted.
		if _, err := tx.ExecContext(ctx, `DELETE FROM appointments WHERE id = ? AND order_id IS NULL
			AND status IN ('held', 'expired')`, appt.Int64); err != nil {
			return err
		}
	}
	if err := touchCart(ctx, tx, cartID, at); err != nil {
		return err
	}
	return tx.Commit()
}
