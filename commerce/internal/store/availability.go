package store

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"folio-commerce/internal/booking"
)

// ErrNotBookable means the product has no booking settings, the calendar is
// not an active link of it, or the product has no sellable variant.
var ErrNotBookable = errors.New("not bookable")

// AvailabilityQuery asks for the free starts of a product on one calendar.
type AvailabilityQuery struct {
	ProductID, CalendarID int64
	From, To              time.Time      // UTC range; a start is returned when From <= start < To
	Display               *time.Location // zone the days are grouped in; nil = booking_display_time_zone
	Now                   time.Time
	Admin                 bool  // admin: no min notice, no max advance; inactive links allowed
	ExcludeAppointmentID  int64 // a move ignores the appointment being moved (0 = none)

	ignoreBusy bool // holds: tell a taken start from one that is off the grid
}

// bookingTarget is a resolved bookable product on one of its calendars.
type bookingTarget struct {
	booking  *ProductBooking
	link     CatalogBookingCalendar
	calLoc   *time.Location
	quote    BookingQuote
	settings BookingSettings
}

// BookingQuote is the price of one appointment: the bookable variant's unit
// price (sale price if set) plus the calendar's fee for the product.
type BookingQuote struct {
	VariantID  int64 `json:"-"`
	BaseMinor  int64 `json:"base_minor"`
	FeeMinor   int64 `json:"fee_minor"`
	TotalMinor int64 `json:"total_minor"`
}

// resolveBooking loads everything availability needs, or ErrNotBookable.
func resolveBooking(ctx context.Context, q rowsQueryer, productID, calendarID int64, now time.Time) (bookingTarget, error) {
	return resolveBookingFor(ctx, q, productID, calendarID, now, false)
}

// resolveBookingFor is resolveBooking; admin also accepts an inactive link
// (the admin books for a person buyers can no longer choose).
func resolveBookingFor(ctx context.Context, q rowsQueryer, productID, calendarID int64, now time.Time, admin bool) (bookingTarget, error) {
	var t bookingTarget
	b, err := productBookingTx(ctx, q, productID)
	if err != nil {
		return t, err
	}
	if b == nil {
		return t, ErrNotBookable
	}
	link, ok := b.CalendarLink(calendarID)
	if !ok && admin {
		link, ok = b.anyLink(calendarID)
	}
	if !ok {
		return t, ErrNotBookable
	}
	var tz string
	err = q.QueryRowContext(ctx, `SELECT time_zone FROM calendars WHERE id = ?`, calendarID).Scan(&tz)
	if errors.Is(err, sql.ErrNoRows) {
		return t, ErrNotBookable
	}
	if err != nil {
		return t, err
	}
	loc, err := loadZone(tz)
	if err != nil {
		return t, ErrNotBookable
	}
	v, err := bookableVariant(ctx, q, productID, now)
	if err != nil {
		return t, err
	}
	settings, err := readBookingSettings(ctx, q)
	if err != nil {
		return t, err
	}
	base := v.PriceMinor
	if v.SalePriceMinor != nil {
		base = *v.SalePriceMinor
	}
	return bookingTarget{
		booking: b, link: link, calLoc: loc, settings: settings,
		quote: BookingQuote{VariantID: v.VariantID, BaseMinor: base, FeeMinor: link.FeeMinor, TotalMinor: base + link.FeeMinor},
	}, nil
}

// bookableVariant returns the product's first sellable variant by id, or
// ErrNotBookable when it has none.
func bookableVariant(ctx context.Context, q rowsQueryer, productID int64, now time.Time) (CatalogVariant, error) {
	rows, err := q.QueryContext(ctx, `SELECT variant_id, price_minor, sale_price_minor, enabled, published_at
		FROM catalog_variants WHERE product_id = ? ORDER BY variant_id`, productID)
	if err != nil {
		return CatalogVariant{}, err
	}
	defer rows.Close()
	for rows.Next() {
		var v CatalogVariant
		if err := rows.Scan(&v.VariantID, &v.PriceMinor, &v.SalePriceMinor, &v.Enabled, &v.PublishedAt); err != nil {
			return CatalogVariant{}, err
		}
		if Sellable(v, now) {
			return v, nil
		}
	}
	if err := rows.Err(); err != nil {
		return CatalogVariant{}, err
	}
	return CatalogVariant{}, ErrNotBookable
}

// BookingQuote prices one appointment of the product on the calendar, or
// returns ErrNotBookable.
func (s *Store) BookingQuote(ctx context.Context, productID, calendarID int64, now time.Time) (BookingQuote, error) {
	t, err := resolveBooking(ctx, s.DB, productID, calendarID, now)
	if err != nil {
		return BookingQuote{}, err
	}
	return t.quote, nil
}

// Availability returns the grouped free slots; ErrNotBookable when the product
// has no booking or the calendar is not an active link of it.
func (s *Store) Availability(ctx context.Context, q AvailabilityQuery) ([]booking.Day, error) {
	return availabilityTx(ctx, s.DB, q)
}

// availabilityTx computes the free starts in [aq.From, aq.To) grouped by date
// in aq.Display. Open windows are resolved over the calendar-local days of
// the range widened by a day each side, so a range that starts mid-window
// never shifts the start grid. Shared with holds and admin moves.
func availabilityTx(ctx context.Context, q rowsQueryer, aq AvailabilityQuery) ([]booking.Day, error) {
	t, err := resolveBookingFor(ctx, q, aq.ProductID, aq.CalendarID, aq.Now, aq.Admin)
	if err != nil {
		return nil, err
	}
	return availabilityFor(ctx, q, t, aq)
}

// availabilityFor is availabilityTx for an already resolved target.
func availabilityFor(ctx context.Context, q rowsQueryer, t bookingTarget, aq AvailabilityQuery) ([]booking.Day, error) {
	var err error
	display := aq.Display
	if display == nil {
		if display, err = loadZone(t.settings.DisplayTimeZone); err != nil {
			display = time.UTC
		}
	}
	if !aq.To.After(aq.From) {
		return []booking.Day{}, nil
	}
	rules, err := readRules(ctx, q, aq.CalendarID)
	if err != nil {
		return nil, err
	}

	lf, lt := aq.From.In(t.calLoc), aq.To.In(t.calLoc)
	winFrom := time.Date(lf.Year(), lf.Month(), lf.Day()-1, 0, 0, 0, 0, t.calLoc)
	winTo := time.Date(lt.Year(), lt.Month(), lt.Day()+2, 0, 0, 0, 0, t.calLoc)
	windows := booking.OpenWindows(rules, t.calLoc, winFrom, winTo)
	var busy []booking.Interval
	if !aq.ignoreBusy {
		if busy, err = busyIntervals(ctx, q, aq.CalendarID, winFrom, winTo, aq.Now, aq.ExcludeAppointmentID); err != nil {
			return nil, err
		}
	}

	svc := booking.Service{
		Duration:    time.Duration(t.booking.DurationMin) * time.Minute,
		Interval:    time.Duration(t.booking.IntervalMin) * time.Minute,
		BufferAfter: time.Duration(t.booking.BufferAfterMin) * time.Minute,
	}
	p := booking.Policy{Now: aq.Now}
	if !aq.Admin {
		p.MinNotice = time.Duration(t.settings.MinNoticeMinutes) * time.Minute
		p.MaxAdvance = time.Duration(t.settings.MaxAdvanceDays) * 24 * time.Hour
	}
	var starts []time.Time
	for _, s := range booking.Starts(windows, svc, busy, p) {
		if !s.Before(aq.From) && s.Before(aq.To) {
			starts = append(starts, s)
		}
	}
	return booking.Group(starts, svc, display, t.settings.Dayparts()), nil
}

// busyIntervals returns [start_utc, block_end_utc) of the calendar's blocking
// appointments that overlap [from, to): pending, confirmed, or held with a
// hold that has not expired at now. excludeID (0 = none) is left out.
func busyIntervals(ctx context.Context, q rowsQueryer, calendarID int64, from, to, now time.Time, excludeID int64) ([]booking.Interval, error) {
	rows, err := q.QueryContext(ctx, `SELECT start_utc, block_end_utc FROM appointments
		WHERE calendar_id = ? AND id != ? AND start_utc < ? AND block_end_utc > ?
		AND (status IN ('pending', 'confirmed') OR (status = 'held' AND hold_expires_at > ?))
		ORDER BY start_utc`,
		calendarID, excludeID, utcString(to), utcString(from), utcString(now))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []booking.Interval
	for rows.Next() {
		var s, e string
		if err := rows.Scan(&s, &e); err != nil {
			return nil, err
		}
		st, err1 := time.Parse(time.RFC3339, s)
		en, err2 := time.Parse(time.RFC3339, e)
		if err1 != nil || err2 != nil {
			return nil, errors.Join(err1, err2)
		}
		out = append(out, booking.Interval{Start: st.UTC(), End: en.UTC()})
	}
	return out, rows.Err()
}

func utcString(t time.Time) string { return t.UTC().Format(time.RFC3339) }
