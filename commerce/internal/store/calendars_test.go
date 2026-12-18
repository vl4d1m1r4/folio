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

var bookingClock = time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)

func wednesdayShift() booking.Rule {
	return booking.Rule{Type: booking.WeekdayTime, Weekday: 3, FromTime: "17:00", ToTime: "20:00", Priority: 10, Available: true}
}

func newCalendar(t *testing.T, st *store.Store) store.Calendar {
	t.Helper()
	c, err := st.CreateCalendar(context.Background(), "Therapist A", "Europe/Skopje")
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// insertAppointment writes an appointment row directly and returns its id.
func insertAppointment(t *testing.T, st *store.Store, calID int64, start, end, status string) int64 {
	t.Helper()
	res, err := st.DB.Exec(`INSERT INTO appointments (calendar_id, product_id, variant_id, start_utc, end_utc,
		block_end_utc, calendar_tz, duration_min, status, created_at, updated_at)
		VALUES (?, 1, 10, ?, ?, ?, 'Europe/Skopje', 50, ?, ?, ?)`,
		calID, start, end, end, status, "2026-12-01T09:00:00Z", "2026-12-01T09:00:00Z")
	if err != nil {
		t.Fatal(err)
	}
	id, _ := res.LastInsertId()
	return id
}

func TestCreateCalendar_RejectsUnknownZone(t *testing.T) {
	st := newStore(t)
	ctx := context.Background()
	for _, tz := range []string{"Mars/Base", "", "Local"} {
		if _, err := st.CreateCalendar(ctx, "A", tz); !errors.Is(err, store.ErrInvalidTimeZone) {
			t.Fatalf("%q: got %v, want ErrInvalidTimeZone", tz, err)
		}
	}
	c, err := st.CreateCalendar(ctx, "A", "Europe/Skopje")
	if err != nil || c.ID == 0 || c.Name != "A" || c.TimeZone != "Europe/Skopje" {
		t.Fatalf("create: %+v %v", c, err)
	}
	if _, _, err := st.UpdateCalendar(ctx, c.ID, "B", "Mars/Base", bookingClock); !errors.Is(err, store.ErrInvalidTimeZone) {
		t.Fatalf("update: %v", err)
	}
	if _, _, err := st.UpdateCalendar(ctx, c.ID+99, "B", "UTC", bookingClock); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("update missing: %v", err)
	}
}

func TestReplaceRules_OrderAndRoundTrip(t *testing.T) {
	st := newStore(t)
	ctx := context.Background()
	c := newCalendar(t, st)
	in := []booking.Rule{
		wednesdayShift(),
		{Type: booking.DateRange, Title: "Holiday", Priority: 0, Available: false, FromDate: "2026-12-24", ToDate: "2027-01-02"},
		{Type: booking.Months, Title: "Summer", Priority: 5, Available: true, FromMonth: 11, ToMonth: 2},
	}
	if _, err := st.ReplaceRules(ctx, c.ID, in, bookingClock); err != nil {
		t.Fatal(err)
	}
	got, err := st.CalendarRules(ctx, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 {
		t.Fatalf("got %d rules", len(got))
	}
	for i := range got {
		if got[i].ID == 0 || got[i].Position != i {
			t.Fatalf("rule %d: id %d position %d", i, got[i].ID, got[i].Position)
		}
		want := in[i]
		want.ID, want.Position = got[i].ID, i
		if !reflect.DeepEqual(got[i], want) {
			t.Fatalf("rule %d:\n got %+v\nwant %+v", i, got[i], want)
		}
	}
	// A second save replaces the list.
	if _, err := st.ReplaceRules(ctx, c.ID, in[2:], bookingClock); err != nil {
		t.Fatal(err)
	}
	if got, _ := st.CalendarRules(ctx, c.ID); len(got) != 1 || got[0].Type != booking.Months || got[0].Position != 0 {
		t.Fatalf("after replace: %+v", got)
	}
	if _, err := st.CalendarRules(ctx, c.ID+99); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("missing calendar: %v", err)
	}
}

func TestReplaceRules_InvalidRuleChangesNothing(t *testing.T) {
	st := newStore(t)
	ctx := context.Background()
	c := newCalendar(t, st)
	if _, err := st.ReplaceRules(ctx, c.ID, []booking.Rule{wednesdayShift()}, bookingClock); err != nil {
		t.Fatal(err)
	}
	bad := wednesdayShift()
	bad.ToTime = "16:00"
	_, err := st.ReplaceRules(ctx, c.ID, []booking.Rule{wednesdayShift(), bad}, bookingClock)
	var re *store.RuleError
	if !errors.As(err, &re) || re.Index != 1 || re.Field != "to_time" {
		t.Fatalf("got %v, want RuleError{1, to_time}", err)
	}
	got, _ := st.CalendarRules(ctx, c.ID)
	if len(got) != 1 || got[0].FromTime != "17:00" {
		t.Fatalf("rules changed: %+v", got)
	}
}

func TestReplaceRules_FlagsAffectedAppointments(t *testing.T) {
	st := newStore(t)
	ctx := context.Background()
	c := newCalendar(t, st)
	if _, err := st.ReplaceRules(ctx, c.ID, []booking.Rule{wednesdayShift()}, bookingClock); err != nil {
		t.Fatal(err)
	}
	// 17:30–18:20 Skopje on Wednesday 2026-12-16.
	hit := insertAppointment(t, st, c.ID, "2026-12-16T16:30:00Z", "2026-12-16T17:20:00Z", "confirmed")
	// Inside the shift a week later: still fits.
	fits := insertAppointment(t, st, c.ID, "2026-12-23T16:30:00Z", "2026-12-23T17:20:00Z", "pending")
	// Before the clock, and cancelled: never flagged.
	past := insertAppointment(t, st, c.ID, "2026-11-25T16:30:00Z", "2026-11-25T17:20:00Z", "confirmed")
	cancelled := insertAppointment(t, st, c.ID, "2026-12-16T17:30:00Z", "2026-12-16T18:20:00Z", "cancelled")

	closure := booking.Rule{Type: booking.DateRange, Priority: 0, Available: false, FromDate: "2026-12-16", ToDate: "2026-12-16"}
	// A past appointment on a closed day too.
	flagged, err := st.ReplaceRules(ctx, c.ID, []booking.Rule{wednesdayShift(), closure,
		{Type: booking.DateRange, Priority: 0, Available: false, FromDate: "2026-11-25", ToDate: "2026-11-25"}}, bookingClock)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(flagged, []int64{hit}) {
		t.Fatalf("flagged %v, want [%d]", flagged, hit)
	}
	review := func(id int64) (status, nr string) {
		t.Helper()
		if err := st.DB.QueryRow(`SELECT status, needs_review FROM appointments WHERE id = ?`, id).Scan(&status, &nr); err != nil {
			t.Fatal(err)
		}
		return
	}
	if s, nr := review(hit); s != "confirmed" || nr != "schedule_changed" {
		t.Fatalf("hit: %s %q", s, nr)
	}
	for _, id := range []int64{fits, past, cancelled} {
		if _, nr := review(id); nr != "" {
			t.Fatalf("appointment %d flagged %q", id, nr)
		}
	}
}

func TestDeleteCalendar_InUse(t *testing.T) {
	st := newStore(t)
	ctx := context.Background()
	c := newCalendar(t, st)
	apt := insertAppointment(t, st, c.ID, "2026-12-16T16:30:00Z", "2026-12-16T17:20:00Z", "pending")
	if err := st.DeleteCalendar(ctx, c.ID); !errors.Is(err, store.ErrCalendarInUse) {
		t.Fatalf("got %v, want ErrCalendarInUse", err)
	}
	cals, err := st.ListCalendars(ctx)
	if err != nil || len(cals) != 1 || cals[0].LiveAppointments != 1 {
		t.Fatalf("list: %+v %v", cals, err)
	}

	free := newCalendar(t, st)
	if _, err := st.ReplaceRules(ctx, free.ID, []booking.Rule{wednesdayShift()}, bookingClock); err != nil {
		t.Fatal(err)
	}
	if err := st.DeleteCalendar(ctx, free.ID); err != nil {
		t.Fatal(err)
	}
	var n int
	st.DB.QueryRow(`SELECT COUNT(*) FROM calendar_rules WHERE calendar_id = ?`, free.ID).Scan(&n)
	if n != 0 {
		t.Fatalf("%d rules left", n)
	}
	if err := st.DeleteCalendar(ctx, free.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("second delete: %v", err)
	}
	_ = apt
}

func TestBookingSettings_DefaultsAndValidation(t *testing.T) {
	st := newStore(t)
	ctx := context.Background()
	b, err := st.BookingSettings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	want := store.BookingSettings{HoldMinutes: 10, UnpaidLimitHours: 48, MinNoticeMinutes: 0, MaxAdvanceDays: 90,
		AfternoonFrom: "12:00", EveningFrom: "17:00", DisplayTimeZone: "Europe/Skopje"}
	if b != want {
		t.Fatalf("defaults %+v", b)
	}
	if dp := b.Dayparts(); dp != (booking.Dayparts{AfternoonFrom: 720, EveningFrom: 1020}) {
		t.Fatalf("dayparts %+v", dp)
	}
	var bank string
	if err := st.DB.QueryRow(`SELECT value FROM settings WHERE key = 'bank_transfer_enabled'`).Scan(&bank); err != nil || bank != "false" {
		t.Fatalf("bank_transfer_enabled %q %v", bank, err)
	}

	bad := map[string]func(*store.BookingSettings){
		"evening_from":       func(b *store.BookingSettings) { b.EveningFrom = "11:00" },
		"afternoon_from":     func(b *store.BookingSettings) { b.AfternoonFrom = "9:00" },
		"display_time_zone":  func(b *store.BookingSettings) { b.DisplayTimeZone = "Mars/Base" },
		"hold_minutes":       func(b *store.BookingSettings) { b.HoldMinutes = 0 },
		"unpaid_limit_hours": func(b *store.BookingSettings) { b.UnpaidLimitHours = 0 },
		"min_notice_minutes": func(b *store.BookingSettings) { b.MinNoticeMinutes = -1 },
		"max_advance_days":   func(b *store.BookingSettings) { b.MaxAdvanceDays = 0 },
	}
	for field, mut := range bad {
		in := want
		mut(&in)
		_, err := st.UpdateBookingSettings(ctx, in)
		var fe *store.FieldError
		if !errors.As(err, &fe) || fe.Field != field {
			t.Fatalf("%s: got %v", field, err)
		}
	}
	if b, _ := st.BookingSettings(ctx); b != want {
		t.Fatalf("invalid update changed settings: %+v", b)
	}

	upd := store.BookingSettings{HoldMinutes: 15, UnpaidLimitHours: 24, MinNoticeMinutes: 120, MaxAdvanceDays: 30,
		AfternoonFrom: "13:00", EveningFrom: "18:30", DisplayTimeZone: "America/New_York"}
	got, err := st.UpdateBookingSettings(ctx, upd)
	if err != nil || got != upd {
		t.Fatalf("update: %+v %v", got, err)
	}
	if b, _ := st.BookingSettings(ctx); b != upd {
		t.Fatalf("read back %+v", b)
	}
}

func TestUpdateCalendar_ZoneChangeFlags(t *testing.T) {
	st := newStore(t)
	ctx := context.Background()
	c := newCalendar(t, st)
	if _, err := st.ReplaceRules(ctx, c.ID, []booking.Rule{wednesdayShift()}, bookingClock); err != nil {
		t.Fatal(err)
	}
	// Wednesday 2026-12-16 17:30–18:20 Skopje (16:30Z): outside 17:00–20:00 UTC.
	id := insertAppointment(t, st, c.ID, "2026-12-16T16:30:00Z", "2026-12-16T17:20:00Z", "confirmed")
	// Before the clock: never flagged.
	past := insertAppointment(t, st, c.ID, "2026-11-25T16:30:00Z", "2026-11-25T17:20:00Z", "confirmed")
	review := func(id int64) string {
		t.Helper()
		var nr string
		if err := st.DB.QueryRow(`SELECT needs_review FROM appointments WHERE id = ?`, id).Scan(&nr); err != nil {
			t.Fatal(err)
		}
		return nr
	}
	_, flagged, err := st.UpdateCalendar(ctx, c.ID, "Renamed", "Europe/Skopje", bookingClock)
	if err != nil || flagged == nil || len(flagged) != 0 || review(id) != "" {
		t.Fatalf("rename: flagged %v %v, needs_review %q", flagged, err, review(id))
	}
	u, flagged, err := st.UpdateCalendar(ctx, c.ID, "Renamed", "UTC", bookingClock)
	if err != nil || u.Name != "Renamed" || u.TimeZone != "UTC" || u.LiveAppointments != 2 {
		t.Fatalf("update: %+v %v", u, err)
	}
	if !reflect.DeepEqual(flagged, []int64{id}) {
		t.Fatalf("flagged %v, want [%d]", flagged, id)
	}
	if nr := review(id); nr != store.ReviewScheduleChanged {
		t.Fatalf("zone change: needs_review %q", nr)
	}
	if nr := review(past); nr != "" {
		t.Fatalf("past appointment flagged %q", nr)
	}
}
