package store

import (
	"context"
	"database/sql"
	"errors"
)

// CatalogBookingCalendar links a product to a calendar. The JSON shape is
// duplicated in Folio's backend/internal/commerce package; keep them in sync.
type CatalogBookingCalendar struct {
	CalendarID int64 `json:"calendar_id"`
	FeeMinor   int64 `json:"fee_minor"`
	Active     bool  `json:"active"`
}

// CatalogBooking is a product's booking settings; Calendars keep payload order.
type CatalogBooking struct {
	DurationMin    int                      `json:"duration_min"`
	IntervalMin    int                      `json:"interval_min"`
	BufferAfterMin int                      `json:"buffer_after_min"`
	ChoosePerson   bool                     `json:"choose_person"`
	Calendars      []CatalogBookingCalendar `json:"calendars"`
}

// ProductBooking is the stored booking settings of one product.
type ProductBooking struct {
	ProductID int64
	CatalogBooking
}

// CalendarLink finds the link for a calendar; ok is false when the calendar
// is not linked to the product or the link is inactive.
func (p *ProductBooking) CalendarLink(calendarID int64) (CatalogBookingCalendar, bool) {
	for _, c := range p.Calendars {
		if c.CalendarID == calendarID && c.Active {
			return c, true
		}
	}
	return CatalogBookingCalendar{}, false
}

// anyLink finds the link for a calendar, active or not.
func (p *ProductBooking) anyLink(calendarID int64) (CatalogBookingCalendar, bool) {
	for _, c := range p.Calendars {
		if c.CalendarID == calendarID {
			return c, true
		}
	}
	return CatalogBookingCalendar{}, false
}

// ProductBooking returns the product's booking settings, or nil, nil when it
// is not bookable.
func (s *Store) ProductBooking(ctx context.Context, productID int64) (*ProductBooking, error) {
	return productBookingTx(ctx, s.DB, productID)
}

func productBookingTx(ctx context.Context, q rowsQueryer, productID int64) (*ProductBooking, error) {
	b := ProductBooking{ProductID: productID}
	err := q.QueryRowContext(ctx, `SELECT duration_min, interval_min, buffer_after_min, choose_person
		FROM catalog_booking WHERE product_id = ?`, productID).
		Scan(&b.DurationMin, &b.IntervalMin, &b.BufferAfterMin, &b.ChoosePerson)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	rows, err := q.QueryContext(ctx, `SELECT calendar_id, fee_minor, active
		FROM catalog_booking_calendars WHERE product_id = ? ORDER BY sort`, productID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	b.Calendars = []CatalogBookingCalendar{}
	for rows.Next() {
		var c CatalogBookingCalendar
		if err := rows.Scan(&c.CalendarID, &c.FeeMinor, &c.Active); err != nil {
			return nil, err
		}
		b.Calendars = append(b.Calendars, c)
	}
	return &b, rows.Err()
}

// replaceBooking drops the product's booking rows and writes p.Booking, if any.
func replaceBooking(ctx context.Context, tx *sql.Tx, p CatalogProduct) error {
	if err := deleteBooking(ctx, tx, p.ProductID); err != nil {
		return err
	}
	b := p.Booking
	if b == nil {
		return nil
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO catalog_booking
		(product_id, duration_min, interval_min, buffer_after_min, choose_person)
		VALUES (?, ?, ?, ?, ?)`,
		p.ProductID, b.DurationMin, b.IntervalMin, b.BufferAfterMin, b.ChoosePerson); err != nil {
		return err
	}
	for i, c := range b.Calendars {
		if _, err := tx.ExecContext(ctx, `INSERT INTO catalog_booking_calendars
			(product_id, calendar_id, fee_minor, active, sort) VALUES (?, ?, ?, ?, ?)`,
			p.ProductID, c.CalendarID, c.FeeMinor, c.Active, i); err != nil {
			return err
		}
	}
	return nil
}

func deleteBooking(ctx context.Context, tx *sql.Tx, productID int64) error {
	if _, err := tx.ExecContext(ctx, `DELETE FROM catalog_booking_calendars WHERE product_id = ?`, productID); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, `DELETE FROM catalog_booking WHERE product_id = ?`, productID)
	return err
}

// ValidBooking returns a user-facing message when the booking settings are
// invalid, or "".
func ValidBooking(b *CatalogBooking) string {
	if b == nil {
		return ""
	}
	if b.DurationMin <= 0 {
		return "duration_min must be positive"
	}
	if b.IntervalMin <= 0 {
		return "interval_min must be positive"
	}
	if b.BufferAfterMin < 0 {
		return "buffer_after_min cannot be negative"
	}
	if len(b.Calendars) == 0 {
		return "at least one calendar is required"
	}
	seen := map[int64]bool{}
	for _, c := range b.Calendars {
		if c.CalendarID <= 0 {
			return "calendar_id is required"
		}
		if seen[c.CalendarID] {
			return "duplicate calendar"
		}
		seen[c.CalendarID] = true
		if c.FeeMinor < 0 {
			return "fee_minor cannot be negative"
		}
	}
	return ""
}
