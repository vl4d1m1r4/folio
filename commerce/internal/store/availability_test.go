package store_test

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"folio-commerce/internal/booking"
	"folio-commerce/internal/store"
)

// bookableProduct stores a bookable product with one published variant
// (base price 120000) linked to the given calendars (fee 30000 on the first,
// 0 on the others).
func bookableProduct(t *testing.T, st *store.Store, productID int64, durationMin int, calIDs ...int64) {
	t.Helper()
	pub := "2026-11-01T00:00:00Z"
	b := &store.CatalogBooking{DurationMin: durationMin, IntervalMin: 30, ChoosePerson: true}
	for i, id := range calIDs {
		fee := int64(0)
		if i == 0 {
			fee = 30000
		}
		b.Calendars = append(b.Calendars, store.CatalogBookingCalendar{CalendarID: id, FeeMinor: fee, Active: true})
	}
	p := store.CatalogProduct{ProductID: productID, Booking: b, Variants: []store.CatalogVariant{{
		VariantID: productID * 10, SKU: "S", Titles: map[string]string{"en": "Session"},
		PriceMinor: 120000, VATRateBP: 1800, Enabled: true, PublishedAt: &pub,
	}}}
	if err := st.PutProduct(context.Background(), p); err != nil {
		t.Fatal(err)
	}
}

// shiftCalendar creates a Skopje calendar with the Wednesday shift.
func shiftCalendar(t *testing.T, st *store.Store) store.Calendar {
	t.Helper()
	c := newCalendar(t, st)
	if _, err := st.ReplaceRules(context.Background(), c.ID, []booking.Rule{wednesdayShift()}, bookingClock); err != nil {
		t.Fatal(err)
	}
	return c
}

func skopjeLoc(t *testing.T) *time.Location {
	t.Helper()
	loc, err := time.LoadLocation("Europe/Skopje")
	if err != nil {
		t.Fatal(err)
	}
	return loc
}

// dayQuery asks for one Skopje date.
func dayQuery(t *testing.T, productID, calID int64, date string) store.AvailabilityQuery {
	t.Helper()
	loc := skopjeLoc(t)
	d, err := time.ParseInLocation("2006-01-02", date, loc)
	if err != nil {
		t.Fatal(err)
	}
	return store.AvailabilityQuery{ProductID: productID, CalendarID: calID,
		From: d.UTC(), To: d.AddDate(0, 0, 1).UTC(), Display: loc, Now: bookingClock}
}

func startsOf(days []booking.Day) map[string][]string {
	out := map[string][]string{}
	for _, d := range days {
		for _, s := range d.Slots {
			out[d.Date] = append(out[d.Date], s.LocalStart)
		}
	}
	return out
}

func wantDay(t *testing.T, days []booking.Day, date string, want ...string) {
	t.Helper()
	got := startsOf(days)
	if len(days) > 1 {
		t.Fatalf("got %d days: %v", len(days), got)
	}
	if !reflect.DeepEqual(got[date], want) {
		t.Fatalf("%s: got %v, want %v", date, got[date], want)
	}
}

func TestAvailability_WednesdayExample(t *testing.T) {
	st := newStore(t)
	ctx := context.Background()
	c := shiftCalendar(t, st)
	bookableProduct(t, st, 1, 30, c.ID)
	bookableProduct(t, st, 2, 50, c.ID)

	days, err := st.Availability(ctx, dayQuery(t, 1, c.ID, "2026-12-16"))
	if err != nil {
		t.Fatal(err)
	}
	wantDay(t, days, "2026-12-16", "17:00", "17:30", "18:00", "18:30", "19:00", "19:30")
	s := days[0].Slots[0]
	if s.LocalEnd != "17:30" || s.Offset != "+01:00" || s.Daypart != "evening" ||
		!s.Start.Equal(time.Date(2026, 12, 16, 16, 0, 0, 0, time.UTC)) {
		t.Fatalf("slot %+v", s)
	}

	days, err = st.Availability(ctx, dayQuery(t, 2, c.ID, "2026-12-16"))
	if err != nil {
		t.Fatal(err)
	}
	wantDay(t, days, "2026-12-16", "17:00", "17:30", "18:00", "18:30", "19:00")

	// Thursday has no open time.
	days, err = st.Availability(ctx, dayQuery(t, 1, c.ID, "2026-12-17"))
	if err != nil || len(days) != 0 {
		t.Fatalf("thursday: %v %v", days, err)
	}
}

func TestAvailability_GridNotShiftedByRange(t *testing.T) {
	st := newStore(t)
	ctx := context.Background()
	c := shiftCalendar(t, st)
	bookableProduct(t, st, 1, 30, c.ID)
	// A range starting mid-window keeps the window's grid.
	q := dayQuery(t, 1, c.ID, "2026-12-16")
	q.From = time.Date(2026, 12, 16, 16, 10, 0, 0, time.UTC) // 17:10 local
	days, err := st.Availability(ctx, q)
	if err != nil {
		t.Fatal(err)
	}
	wantDay(t, days, "2026-12-16", "17:30", "18:00", "18:30", "19:00", "19:30")
}

func TestAvailability_SharedCalendarAcrossProducts(t *testing.T) {
	st := newStore(t)
	ctx := context.Background()
	a := shiftCalendar(t, st)
	b := shiftCalendar(t, st)
	bookableProduct(t, st, 1, 30, a.ID, b.ID)
	bookableProduct(t, st, 2, 50, a.ID)
	// P2's confirmed 50-min appointment at 17:30 local on calendar a.
	if _, err := st.DB.Exec(`INSERT INTO appointments (calendar_id, product_id, variant_id, start_utc, end_utc,
		block_end_utc, calendar_tz, duration_min, status, created_at, updated_at)
		VALUES (?, 2, 20, '2026-12-16T16:30:00Z', '2026-12-16T17:20:00Z', '2026-12-16T17:20:00Z',
		'Europe/Skopje', 50, 'confirmed', '2026-12-01T09:00:00Z', '2026-12-01T09:00:00Z')`, a.ID); err != nil {
		t.Fatal(err)
	}
	days, err := st.Availability(ctx, dayQuery(t, 1, a.ID, "2026-12-16"))
	if err != nil {
		t.Fatal(err)
	}
	wantDay(t, days, "2026-12-16", "17:00", "18:30", "19:00", "19:30")

	days, err = st.Availability(ctx, dayQuery(t, 1, b.ID, "2026-12-16"))
	if err != nil {
		t.Fatal(err)
	}
	wantDay(t, days, "2026-12-16", "17:00", "17:30", "18:00", "18:30", "19:00", "19:30")
}

func TestAvailability_ExpiredHoldDoesNotBlock(t *testing.T) {
	st := newStore(t)
	ctx := context.Background()
	c := shiftCalendar(t, st)
	bookableProduct(t, st, 1, 30, c.ID)
	for _, exp := range []string{"2026-12-01T08:59:00Z", "2026-12-01T09:00:00Z"} {
		id := insertAppointment(t, st, c.ID, "2026-12-16T16:00:00Z", "2026-12-16T16:30:00Z", store.AptHeld)
		if _, err := st.DB.Exec(`UPDATE appointments SET hold_expires_at = ? WHERE id = ?`, exp, id); err != nil {
			t.Fatal(err)
		}
	}
	insertAppointment(t, st, c.ID, "2026-12-16T16:30:00Z", "2026-12-16T17:00:00Z", store.AptCancelled)
	days, err := st.Availability(ctx, dayQuery(t, 1, c.ID, "2026-12-16"))
	if err != nil {
		t.Fatal(err)
	}
	wantDay(t, days, "2026-12-16", "17:00", "17:30", "18:00", "18:30", "19:00", "19:30")

	// A live hold blocks.
	id := insertAppointment(t, st, c.ID, "2026-12-16T17:00:00Z", "2026-12-16T17:30:00Z", store.AptHeld)
	if _, err := st.DB.Exec(`UPDATE appointments SET hold_expires_at = '2026-12-01T09:10:00Z' WHERE id = ?`, id); err != nil {
		t.Fatal(err)
	}
	days, _ = st.Availability(ctx, dayQuery(t, 1, c.ID, "2026-12-16"))
	wantDay(t, days, "2026-12-16", "17:00", "17:30", "18:30", "19:00", "19:30")

	// ...unless it is the appointment being moved.
	q := dayQuery(t, 1, c.ID, "2026-12-16")
	q.ExcludeAppointmentID = id
	days, _ = st.Availability(ctx, q)
	wantDay(t, days, "2026-12-16", "17:00", "17:30", "18:00", "18:30", "19:00", "19:30")
}

func TestAvailability_PolicyAndAdmin(t *testing.T) {
	st := newStore(t)
	ctx := context.Background()
	c := shiftCalendar(t, st)
	bookableProduct(t, st, 1, 30, c.ID)
	q := dayQuery(t, 1, c.ID, "2026-12-16")
	q.Now = time.Date(2026, 12, 16, 16, 45, 0, 0, time.UTC) // 17:45 local
	days, _ := st.Availability(ctx, q)
	wantDay(t, days, "2026-12-16", "18:00", "18:30", "19:00", "19:30")

	bs, _ := st.BookingSettings(ctx)
	bs.MinNoticeMinutes = 60
	if _, err := st.UpdateBookingSettings(ctx, bs); err != nil {
		t.Fatal(err)
	}
	days, _ = st.Availability(ctx, q)
	wantDay(t, days, "2026-12-16", "19:00", "19:30")
	// Admin ignores min notice, never the past.
	q.Admin = true
	days, _ = st.Availability(ctx, q)
	wantDay(t, days, "2026-12-16", "18:00", "18:30", "19:00", "19:30")

	// Beyond the 90-day default max advance.
	q = dayQuery(t, 1, c.ID, "2027-03-10")
	if days, _ := st.Availability(ctx, q); len(days) != 0 {
		t.Fatalf("beyond max advance: %v", startsOf(days))
	}
	q.Admin = true
	if days, _ := st.Availability(ctx, q); len(days) != 1 {
		t.Fatalf("admin beyond max advance: %v", startsOf(days))
	}
}

func TestAvailability_InactiveLink(t *testing.T) {
	st := newStore(t)
	ctx := context.Background()
	a := shiftCalendar(t, st)
	b := shiftCalendar(t, st)
	bookableProduct(t, st, 1, 30, a.ID, b.ID)
	p, _ := st.ProductBooking(ctx, 1)
	cat := store.CatalogProduct{ProductID: 1, Booking: &p.CatalogBooking}
	cat.Booking.Calendars[1].Active = false
	pub := "2026-11-01T00:00:00Z"
	cat.Variants = []store.CatalogVariant{{VariantID: 10, SKU: "S", Titles: map[string]string{"en": "S"},
		PriceMinor: 120000, VATRateBP: 1800, Enabled: true, PublishedAt: &pub}}
	if err := st.PutProduct(ctx, cat); err != nil {
		t.Fatal(err)
	}
	for name, q := range map[string]store.AvailabilityQuery{
		"inactive":   dayQuery(t, 1, b.ID, "2026-12-16"),
		"unlinked":   dayQuery(t, 1, b.ID+5, "2026-12-16"),
		"no product": dayQuery(t, 99, a.ID, "2026-12-16"),
	} {
		if _, err := st.Availability(ctx, q); !errors.Is(err, store.ErrNotBookable) {
			t.Fatalf("%s: got %v, want ErrNotBookable", name, err)
		}
	}

	// A draft product is not bookable either.
	cat.Variants[0].PublishedAt = nil
	if err := st.PutProduct(ctx, cat); err != nil {
		t.Fatal(err)
	}
	if _, err := st.Availability(ctx, dayQuery(t, 1, a.ID, "2026-12-16")); !errors.Is(err, store.ErrNotBookable) {
		t.Fatalf("draft: got %v", err)
	}
}

func TestBookingQuote(t *testing.T) {
	st := newStore(t)
	ctx := context.Background()
	a := shiftCalendar(t, st)
	b := shiftCalendar(t, st)
	bookableProduct(t, st, 1, 30, a.ID, b.ID)
	for cal, want := range map[int64]store.BookingQuote{
		a.ID: {VariantID: 10, BaseMinor: 120000, FeeMinor: 30000, TotalMinor: 150000},
		b.ID: {VariantID: 10, BaseMinor: 120000, FeeMinor: 0, TotalMinor: 120000},
	} {
		got, err := st.BookingQuote(ctx, 1, cal, bookingClock)
		if err != nil || got != want {
			t.Fatalf("cal %d: %+v %v", cal, got, err)
		}
	}
}
