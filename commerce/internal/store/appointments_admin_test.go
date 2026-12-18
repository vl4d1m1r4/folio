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

// adminNew is a "New appointment" for a Skopje wall-clock start.
func adminNew(t *testing.T, productID, calID int64, date, hhmm string) store.NewAppointment {
	t.Helper()
	return store.NewAppointment{ProductID: productID, CalendarID: calID, Start: skopje(t, date, hhmm),
		CustomerName: "Phone Customer", CustomerPhone: "070 000 000", Note: "called in"}
}

func mustCreate(t *testing.T, st *store.Store, in store.NewAppointment) store.AppointmentDetail {
	t.Helper()
	a, err := st.CreateAppointment(context.Background(), in, bookingClock)
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func rowIDs(rows []store.AppointmentRow) []int64 {
	out := []int64{}
	for _, r := range rows {
		out = append(out, r.ID)
	}
	return out
}

func wantList(t *testing.T, st *store.Store, f store.AppointmentFilter, total int, ids ...int64) []store.AppointmentRow {
	t.Helper()
	rows, n, err := st.ListAppointments(context.Background(), f)
	if err != nil {
		t.Fatal(err)
	}
	if ids == nil {
		ids = []int64{}
	}
	if got := rowIDs(rows); n != total || !reflect.DeepEqual(got, ids) {
		t.Fatalf("filter %+v: got %v (total %d), want %v (total %d)", f, got, n, ids, total)
	}
	return rows
}

// A7: appointments are findable by date, product and person.
func TestListAppointments_FiltersAndSort(t *testing.T) {
	st, c1 := bookingShop(t)
	ctx := context.Background()
	c2 := shiftCalendar(t, st)
	bookableProduct(t, st, 1, 30, c1.ID, c2.ID)
	bookableProduct(t, st, 2, 50, c1.ID, c2.ID)

	o, h := placeBooking(t, st, c1.ID, "17:00", "list-key-1", bookingClock)
	a1 := h.AppointmentID
	a2 := mustCreate(t, st, adminNew(t, 2, c1.ID, "2026-12-16", "18:00")).ID
	// 00:30 on 17 December in Skopje is still 16 December in UTC.
	a5 := insertAppointment(t, st, c1.ID, "2026-12-16T23:30:00Z", "2026-12-17T00:20:00Z", "confirmed")
	a3 := mustCreate(t, st, adminNew(t, 1, c2.ID, "2026-12-23", "17:00")).ID
	a4 := mustCreate(t, st, adminNew(t, 2, c2.ID, "2026-12-30", "17:30")).ID
	held := mustHold(t, st, holdIn(0, 1, c2.ID, skopje(t, "2026-12-30", "19:00"), "list-key-2")).AppointmentID
	if _, err := st.DB.Exec(`UPDATE appointments SET needs_review = 'schedule_changed' WHERE id = ?`, a3); err != nil {
		t.Fatal(err)
	}

	rows := wantList(t, st, store.AppointmentFilter{}, 5, a1, a2, a5, a3, a4)
	wantList(t, st, store.AppointmentFilter{ProductID: 2}, 2, a2, a4)
	wantList(t, st, store.AppointmentFilter{ProductID: 1}, 2+1, a1, a5, a3)
	wantList(t, st, store.AppointmentFilter{CalendarID: c2.ID}, 2, a3, a4)
	wantList(t, st, store.AppointmentFilter{From: "2026-12-16", To: "2026-12-16"}, 2, a1, a2)
	wantList(t, st, store.AppointmentFilter{From: "2026-12-17", To: "2026-12-17"}, 1, a5)
	wantList(t, st, store.AppointmentFilter{From: "2026-12-17"}, 3, a5, a3, a4)
	wantList(t, st, store.AppointmentFilter{To: "2026-12-23"}, 4, a1, a2, a5, a3)
	wantList(t, st, store.AppointmentFilter{Sort: "start_desc"}, 5, a4, a3, a5, a2, a1)
	wantList(t, st, store.AppointmentFilter{Page: 2, Limit: 2}, 5, a5, a3)
	wantList(t, st, store.AppointmentFilter{Status: "pending"}, 1, a1)
	wantList(t, st, store.AppointmentFilter{Status: "held"}, 1, held)
	wantList(t, st, store.AppointmentFilter{Review: true}, 1, a3)
	wantList(t, st, store.AppointmentFilter{ProductID: 2, CalendarID: c2.ID, From: "2026-12-30", To: "2026-12-30"}, 1, a4)

	r := rows[0]
	if r.OrderID == nil || *r.OrderID != o.ID || r.OrderNumber == nil || *r.OrderNumber != o.Number ||
		r.OrderStatus == nil || *r.OrderStatus != store.StatusAwaitingFulfillment || r.PaymentState != "unpaid" ||
		r.Status != "pending" || r.Source != "site" || r.CustomerName != o.Buyer.Name || !r.Guest || r.Qty != 1 ||
		r.Start != "2026-12-16T16:00:00Z" || r.End != "2026-12-16T16:30:00Z" || r.CalendarTZ != "Europe/Skopje" ||
		r.DurationMin != 30 || r.ProductID != 1 || r.CalendarID != c1.ID || r.ProductTitle == "" {
		t.Fatalf("order row = %+v", r)
	}
	r = rows[1]
	if r.OrderID != nil || r.OrderNumber != nil || r.OrderStatus != nil || r.PaymentState != "none" ||
		r.Status != "confirmed" || r.Source != "admin" || r.CustomerName != "Phone Customer" ||
		r.ProductID != 2 || r.DurationMin != 50 || r.ProductTitle != "Session" {
		t.Fatalf("admin row = %+v", r)
	}

	if _, err := st.MarkPaid(ctx, o.ID, bookingClock.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if rows := wantList(t, st, store.AppointmentFilter{Status: "confirmed", CalendarID: c1.ID, To: "2026-12-16"}, 2, a1, a2); rows[0].PaymentState != "paid" {
		t.Fatalf("paid row = %+v", rows[0])
	}
}

func TestGetAppointment_Detail(t *testing.T) {
	st, c := bookingShop(t)
	ctx := context.Background()
	o, h := placeBooking(t, st, c.ID, "17:00", "detail-key", bookingClock)
	d, err := st.GetAppointment(ctx, h.AppointmentID)
	if err != nil {
		t.Fatal(err)
	}
	if d.CustomerName != o.Buyer.Name || d.CustomerEmail != o.Buyer.Email || d.CustomerPhone != o.Buyer.Phone ||
		d.BaseMinor != 120000 || d.FeeMinor != 30000 || d.PayBy == nil || d.CreatedAt == "" {
		t.Fatalf("detail = %+v", d)
	}
	a := mustCreate(t, st, adminNew(t, 1, c.ID, "2026-12-16", "18:00"))
	if a.CustomerName != "Phone Customer" || a.CustomerPhone != "070 000 000" || a.Note != "called in" || a.PayBy != nil {
		t.Fatalf("admin detail = %+v", a)
	}
	if _, err := st.GetAppointment(ctx, 999); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("missing: %v", err)
	}
}

// A9: a move onto occupied time fails and keeps the original.
func TestMoveAppointment_IntoOccupiedFails(t *testing.T) {
	st, c := bookingShop(t)
	ctx := context.Background()
	a1 := mustCreate(t, st, adminNew(t, 1, c.ID, "2026-12-16", "17:00"))
	mustCreate(t, st, adminNew(t, 1, c.ID, "2026-12-16", "18:00"))

	_, err := st.MoveAppointment(ctx, a1.ID, skopje(t, "2026-12-16", "18:00"), bookingClock)
	var taken *store.SlotTakenError
	if !errors.As(err, &taken) {
		t.Fatalf("move into occupied: %v", err)
	}
	// Off the grid is not a free start either.
	if _, err := st.MoveAppointment(ctx, a1.ID, skopje(t, "2026-12-16", "17:10"), bookingClock); !errors.Is(err, store.ErrNotBookable) {
		t.Fatalf("off grid: %v", err)
	}
	// Admin policy still refuses the past.
	if _, err := st.MoveAppointment(ctx, a1.ID, skopje(t, "2026-12-16", "17:30"), skopje(t, "2026-12-16", "17:40")); !errors.Is(err, store.ErrNotBookable) {
		t.Fatalf("past: %v", err)
	}
	got, err := st.GetAppointment(ctx, a1.ID)
	if err != nil || got.Start != a1.Start || got.End != a1.End || got.Status != "confirmed" {
		t.Fatalf("after failed move: %+v, %v", got, err)
	}
	days, err := st.Availability(ctx, dayQuery(t, 1, c.ID, "2026-12-16"))
	if err != nil {
		t.Fatal(err)
	}
	wantDay(t, days, "2026-12-16", "17:30", "18:30", "19:00", "19:30")
	if n := len(outboxEvents(t, st, "appointment.moved")); n != 0 {
		t.Fatalf("moved events = %d", n)
	}
}

func TestMoveAppointment_KeepsOwnTime(t *testing.T) {
	st, c := bookingShop(t)
	ctx := context.Background()
	bookableProduct(t, st, 2, 50, c.ID)
	a := mustCreate(t, st, adminNew(t, 2, c.ID, "2026-12-16", "17:00"))
	mustCreate(t, st, adminNew(t, 1, c.ID, "2026-12-16", "18:30"))

	// [17:30, 18:20) overlaps only the appointment itself.
	moved, err := st.MoveAppointment(ctx, a.ID, skopje(t, "2026-12-16", "17:30"), bookingClock.Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if moved.Start != "2026-12-16T16:30:00Z" || moved.End != "2026-12-16T17:20:00Z" || moved.Status != "confirmed" ||
		moved.ProductID != 2 || moved.CalendarID != c.ID {
		t.Fatalf("moved = %+v", moved)
	}
	var blockEnd string
	if err := st.DB.QueryRow(`SELECT block_end_utc FROM appointments WHERE id = ?`, a.ID).Scan(&blockEnd); err != nil || blockEnd != "2026-12-16T17:20:00Z" {
		t.Fatalf("block end %q, %v", blockEnd, err)
	}
	days, err := st.Availability(ctx, dayQuery(t, 1, c.ID, "2026-12-16"))
	if err != nil {
		t.Fatal(err)
	}
	wantDay(t, days, "2026-12-16", "17:00", "19:00", "19:30")
	// No order: no event.
	if n := len(outboxEvents(t, st, "appointment.moved")); n != 0 {
		t.Fatalf("moved events = %d", n)
	}
}

func TestMoveAppointment_OrderEvent(t *testing.T) {
	st, c := bookingShop(t)
	ctx := context.Background()
	o, h := placeBooking(t, st, c.ID, "17:00", "move-key-1", bookingClock)
	before := apptOf(t, st, h.AppointmentID)

	moved, err := st.MoveAppointment(ctx, h.AppointmentID, skopje(t, "2026-12-16", "19:00"), bookingClock)
	if err != nil {
		t.Fatal(err)
	}
	if moved.Start != "2026-12-16T18:00:00Z" || moved.Status != "pending" || moved.PayBy == nil || *moved.PayBy != before.PayBy {
		t.Fatalf("moved = %+v (pay_by before %s)", moved, before.PayBy)
	}
	evs := outboxEvents(t, st, "appointment.moved")
	if len(evs) != 1 {
		t.Fatalf("events = %+v", evs)
	}
	ev := evs[0]
	if ev.Order.ID != o.ID || ev.Appointment == nil || ev.Appointment.ID != h.AppointmentID ||
		ev.Appointment.Start != "2026-12-16T18:00:00Z" || ev.Appointment.End != "2026-12-16T18:30:00Z" ||
		ev.Order.Lines[0].Appointment.Start != "2026-12-16T18:00:00Z" {
		t.Fatalf("event = %+v", ev)
	}

	if _, err := st.CancelAppointment(ctx, h.AppointmentID, "", bookingClock); err != nil {
		t.Fatal(err)
	}
	_, err = st.MoveAppointment(ctx, h.AppointmentID, skopje(t, "2026-12-16", "17:00"), bookingClock)
	var te *store.AppointmentTransitionError
	if !errors.As(err, &te) || te.From != "cancelled" || te.Action != "move" {
		t.Fatalf("move cancelled: %v", err)
	}
	if _, err := st.MoveAppointment(ctx, 999, skopje(t, "2026-12-16", "17:00"), bookingClock); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("missing: %v", err)
	}
}

// A9: cancelling frees the time only where the schedule still allows it.
func TestCancelAppointment_FreesTimeOnlyIfScheduleAllows(t *testing.T) {
	st, c := bookingShop(t)
	ctx := context.Background()
	a1 := mustCreate(t, st, adminNew(t, 1, c.ID, "2026-12-16", "17:00"))
	a2 := mustCreate(t, st, adminNew(t, 1, c.ID, "2026-12-23", "17:00"))

	got, err := st.CancelAppointment(ctx, a1.ID, "client called", bookingClock)
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != "cancelled" || got.Note != "called in\nclient called" {
		t.Fatalf("cancelled = %+v", got)
	}
	days, err := st.Availability(ctx, dayQuery(t, 1, c.ID, "2026-12-16"))
	if err != nil {
		t.Fatal(err)
	}
	wantDay(t, days, "2026-12-16", "17:00", "17:30", "18:00", "18:30", "19:00", "19:30")

	// The schedule closes 23 December; cancelling there frees nothing.
	closed := booking.Rule{Type: booking.DateRange, FromDate: "2026-12-23", ToDate: "2026-12-23", Priority: 1}
	if _, err := st.ReplaceRules(ctx, c.ID, []booking.Rule{wednesdayShift(), closed}, bookingClock); err != nil {
		t.Fatal(err)
	}
	if _, err := st.CancelAppointment(ctx, a2.ID, "", bookingClock); err != nil {
		t.Fatal(err)
	}
	if days, err = st.Availability(ctx, dayQuery(t, 1, c.ID, "2026-12-23")); err != nil {
		t.Fatal(err)
	}
	if len(startsOf(days)["2026-12-23"]) != 0 {
		t.Fatalf("closed day offers %v", startsOf(days))
	}

	_, err = st.CancelAppointment(ctx, a1.ID, "", bookingClock)
	var te *store.AppointmentTransitionError
	if !errors.As(err, &te) || te.From != "cancelled" || te.Action != "cancel" {
		t.Fatalf("cancel twice: %v", err)
	}
}

func TestCancelAppointment_OrderUntouched(t *testing.T) {
	st, c := bookingShop(t)
	ctx := context.Background()
	o, h := placeBooking(t, st, c.ID, "17:00", "cancel-key-1", bookingClock)
	if _, err := st.CancelAppointment(ctx, h.AppointmentID, "", bookingClock); err != nil {
		t.Fatal(err)
	}
	after, err := st.OrderByID(ctx, o.ID)
	if err != nil {
		t.Fatal(err)
	}
	if after.Status != o.Status || after.Total != o.Total || after.Subtotal != o.Subtotal || after.VATTotal != o.VATTotal ||
		after.PaidAt != nil || len(after.Lines) != 1 || after.Lines[0].LineTotalMinor != o.Lines[0].LineTotalMinor {
		t.Fatalf("order changed: %+v", after)
	}
	if after.Lines[0].Appointment.Status != "cancelled" {
		t.Fatalf("line appointment = %+v", after.Lines[0].Appointment)
	}
	evs := outboxEvents(t, st, "appointment.cancelled")
	if len(evs) != 1 || evs[0].Order.ID != o.ID || evs[0].Appointment == nil || evs[0].Appointment.Status != "cancelled" {
		t.Fatalf("events = %+v", evs)
	}
	if n := len(outboxEvents(t, st, "order.cancelled")) + len(outboxEvents(t, st, "order.status_changed")); n != 0 {
		t.Fatalf("order events = %d", n)
	}
}

func TestCreateAppointment_AdminConfirmed(t *testing.T) {
	st, c := bookingShop(t)
	ctx := context.Background()
	bs, err := st.BookingSettings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	bs.MinNoticeMinutes = 60 * 24 * 30 // the public would see nothing in December
	if _, err := st.UpdateBookingSettings(ctx, bs); err != nil {
		t.Fatal(err)
	}

	a, err := st.CreateAppointment(ctx, adminNew(t, 1, c.ID, "2026-12-16", "17:30"), bookingClock)
	if err != nil {
		t.Fatal(err)
	}
	if a.Status != "confirmed" || a.Source != "admin" || a.Start != "2026-12-16T16:30:00Z" || a.End != "2026-12-16T17:00:00Z" ||
		a.BaseMinor != 120000 || a.FeeMinor != 30000 || a.PaymentState != "none" || a.OrderID != nil {
		t.Fatalf("created = %+v", a)
	}
	q := dayQuery(t, 1, c.ID, "2026-12-16")
	q.Admin = true
	days, err := st.Availability(ctx, q)
	if err != nil {
		t.Fatal(err)
	}
	wantDay(t, days, "2026-12-16", "17:00", "18:00", "18:30", "19:00", "19:30")

	var taken *store.SlotTakenError
	if _, err := st.CreateAppointment(ctx, adminNew(t, 1, c.ID, "2026-12-16", "17:30"), bookingClock); !errors.As(err, &taken) {
		t.Fatalf("taken: %v", err)
	}
	noName := adminNew(t, 1, c.ID, "2026-12-16", "18:00")
	noName.CustomerName = "  "
	var fe *store.FieldError
	if _, err := st.CreateAppointment(ctx, noName, bookingClock); !errors.As(err, &fe) || fe.Field != "customer_name" {
		t.Fatalf("no name: %v", err)
	}
	badOrder := adminNew(t, 1, c.ID, "2026-12-16", "18:00")
	missing := int64(4242)
	badOrder.OrderID = &missing
	if _, err := st.CreateAppointment(ctx, badOrder, bookingClock); !errors.As(err, &fe) || fe.Field != "order_id" {
		t.Fatalf("missing order: %v", err)
	}
	other := newCalendar(t, st)
	if _, err := st.CreateAppointment(ctx, adminNew(t, 1, other.ID, "2026-12-16", "18:00"), bookingClock); !errors.Is(err, store.ErrNotBookable) {
		t.Fatalf("unlinked: %v", err)
	}

	// An inactive link still takes admin bookings.
	pub := "2026-11-01T00:00:00Z"
	if err := st.PutProduct(ctx, store.CatalogProduct{ProductID: 3,
		Booking: &store.CatalogBooking{DurationMin: 30, IntervalMin: 30, Calendars: []store.CatalogBookingCalendar{
			{CalendarID: c.ID, FeeMinor: 500, Active: false}}},
		Variants: []store.CatalogVariant{{VariantID: 30, SKU: "S3", Titles: map[string]string{"en": "Other"},
			PriceMinor: 1000, VATRateBP: 1800, Enabled: true, PublishedAt: &pub}}}); err != nil {
		t.Fatal(err)
	}
	b, err := st.CreateAppointment(ctx, adminNew(t, 3, c.ID, "2026-12-16", "19:00"), bookingClock)
	if err != nil || b.BaseMinor != 1000 || b.FeeMinor != 500 {
		t.Fatalf("inactive link: %+v, %v", b, err)
	}

	// Linked to an existing order: no order line, no event.
	bs.MinNoticeMinutes = 0
	if _, err := st.UpdateBookingSettings(ctx, bs); err != nil {
		t.Fatal(err)
	}
	o, _ := placeBooking(t, st, c.ID, "18:00", "create-key-1", bookingClock)
	linked := adminNew(t, 1, c.ID, "2026-12-23", "17:00")
	linked.OrderID = &o.ID
	l, err := st.CreateAppointment(ctx, linked, bookingClock)
	if err != nil || l.OrderID == nil || *l.OrderID != o.ID || l.CustomerName != o.Buyer.Name {
		t.Fatalf("linked: %+v, %v", l, err)
	}
	if after, _ := st.OrderByID(ctx, o.ID); len(after.Lines) != 1 {
		t.Fatalf("order lines = %d", len(after.Lines))
	}
	var n int
	if err := st.DB.QueryRow(`SELECT COUNT(*) FROM outbox WHERE type LIKE 'appointment.%'`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("appointment events = %d, %v", n, err)
	}
}

func TestCompleteAppointment_IndependentOfOrder(t *testing.T) {
	st, c := bookingShop(t)
	ctx := context.Background()
	o, h := placeBooking(t, st, c.ID, "17:00", "complete-key", bookingClock)
	d, err := st.CompleteAppointment(ctx, h.AppointmentID, bookingClock)
	if err != nil {
		t.Fatal(err)
	}
	if d.Status != "completed" || d.PaymentState != "unpaid" || d.OrderStatus == nil || *d.OrderStatus != store.StatusAwaitingFulfillment {
		t.Fatalf("completed = %+v", d)
	}
	after, err := st.OrderByID(ctx, o.ID)
	if err != nil || after.Status != store.StatusAwaitingFulfillment || after.PaidAt != nil {
		t.Fatalf("order = %+v, %v", after, err)
	}
	var te *store.AppointmentTransitionError
	if _, err := st.CompleteAppointment(ctx, h.AppointmentID, bookingClock); !errors.As(err, &te) || te.Action != "complete" {
		t.Fatalf("complete twice: %v", err)
	}
	if _, err := st.CancelAppointment(ctx, h.AppointmentID, "", bookingClock); !errors.As(err, &te) {
		t.Fatalf("cancel completed: %v", err)
	}
}

func TestAppointmentNoteAndReview(t *testing.T) {
	st, c := bookingShop(t)
	ctx := context.Background()
	a := mustCreate(t, st, adminNew(t, 1, c.ID, "2026-12-16", "17:00"))
	if _, err := st.CancelAppointment(ctx, a.ID, "", bookingClock); err != nil {
		t.Fatal(err)
	}
	if _, err := st.DB.Exec(`UPDATE appointments SET needs_review = 'late_payment' WHERE id = ?`, a.ID); err != nil {
		t.Fatal(err)
	}
	d, err := st.SetAppointmentNote(ctx, a.ID, "new note", bookingClock)
	if err != nil || d.Note != "new note" {
		t.Fatalf("note: %+v, %v", d, err)
	}
	d, err = st.ClearReview(ctx, a.ID, bookingClock)
	if err != nil || d.NeedsReview != "" || d.Status != "cancelled" {
		t.Fatalf("review: %+v, %v", d, err)
	}
	if _, err := st.ClearReview(ctx, 999, bookingClock); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("missing: %v", err)
	}
}
