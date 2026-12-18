package store_test

import (
	"context"
	"testing"
	"time"

	"folio-commerce/internal/store"
)

func apptInterval(t *testing.T, st *store.Store, id int64) (start, end, blockEnd string, dur int) {
	t.Helper()
	if err := st.DB.QueryRow(`SELECT start_utc, end_utc, block_end_utc, duration_min FROM appointments WHERE id = ?`, id).
		Scan(&start, &end, &blockEnd, &dur); err != nil {
		t.Fatal(err)
	}
	return
}

// An expired hold taken again at checkout gets the product's current length,
// so the stored interval is the one that was checked.
func TestPlaceOrder_ExpiredHoldTakesCurrentDuration(t *testing.T) {
	st := newStore(t)
	ctx := context.Background()
	c := shiftCalendar(t, st)
	bookableProduct(t, st, 1, 50, c.ID)
	if _, err := st.UpdateSettings(ctx, 1800, true, true); err != nil {
		t.Fatal(err)
	}
	h := mustHold(t, st, holdIn(0, 1, c.ID, skopje(t, "2026-12-16", "17:00"), "key-shrink-01"))
	later := bookingClock.Add(20 * time.Minute)
	if holds, _, err := st.ExpireBooking(ctx, later); err != nil || holds != 1 {
		t.Fatalf("expire: %d, %v", holds, err)
	}
	bookableProduct(t, st, 1, 30, c.ID)
	other := holdIn(0, 1, c.ID, skopje(t, "2026-12-16", "17:30"), "key-shrink-02")
	other.Now = later
	oh := mustHold(t, st, other)

	if _, err := st.PlaceOrder(ctx, h.CartID, bookingInput(150000, later)); err != nil {
		t.Fatal(err)
	}
	start, end, blockEnd, dur := apptInterval(t, st, h.AppointmentID)
	if start != "2026-12-16T16:00:00Z" || end != "2026-12-16T16:30:00Z" || blockEnd != "2026-12-16T16:30:00Z" || dur != 30 {
		t.Fatalf("re-taken = %s %s %s %d", start, end, blockEnd, dur)
	}
	oStart, _, _, _ := apptInterval(t, st, oh.AppointmentID)
	if oStart < blockEnd {
		t.Fatalf("overlap: first blocks until %s, second starts %s", blockEnd, oStart)
	}
}

// A refund cancels the order's future appointments so they stop blocking;
// past ones keep their status.
func TestChangeStatus_RefundCancelsFutureAppointments(t *testing.T) {
	st, c := bookingShop(t)
	ctx := context.Background()
	past := mustHold(t, st, holdIn(0, 1, c.ID, skopje(t, "2026-12-09", "17:30"), "key-refund-01"))
	future := mustHold(t, st, holdIn(past.CartID, 1, c.ID, skopje(t, "2026-12-16", "17:30"), "key-refund-02"))
	o, err := st.PlaceOrder(ctx, past.CartID, bookingInput(300000, bookingClock))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.MarkPaid(ctx, o.ID, bookingClock); err != nil {
		t.Fatal(err)
	}
	if _, err := st.ChangeStatus(ctx, o.ID, store.StatusCompleted, "", bookingClock); err != nil {
		t.Fatal(err)
	}
	if _, err := st.ChangeStatus(ctx, o.ID, store.StatusRefunded, "", skopje(t, "2026-12-10", "09:00")); err != nil {
		t.Fatal(err)
	}
	if a := apptOf(t, st, past.AppointmentID); a.Status != "confirmed" {
		t.Fatalf("past appointment = %+v", a)
	}
	if a := apptOf(t, st, future.AppointmentID); a.Status != "cancelled" {
		t.Fatalf("future appointment = %+v", a)
	}
	days, err := st.Availability(ctx, dayQuery(t, 1, c.ID, "2026-12-16"))
	if err != nil {
		t.Fatal(err)
	}
	wantDay(t, days, "2026-12-16", "17:00", "17:30", "18:00", "18:30", "19:00", "19:30")
}

// An admin appointment linked to an order keeps its own lifecycle: the
// order's expiry, late payment and cancellation leave it alone.
func TestAdminAppointmentLinkedToOrder_OwnLifecycle(t *testing.T) {
	st, c := bookingShop(t)
	ctx := context.Background()
	o, h := placeBooking(t, st, c.ID, "18:00", "key-linked-01", bookingClock)
	in := adminNew(t, 1, c.ID, "2026-12-23", "17:00")
	in.OrderID = &o.ID
	admin := mustCreate(t, st, in)

	payBy := bookingClock.Add(48 * time.Hour)
	if _, orders, err := st.ExpireBooking(ctx, payBy); err != nil || orders != 1 {
		t.Fatalf("expire: %d, %v", orders, err)
	}
	if a := apptOf(t, st, h.AppointmentID); a.Status != "expired" {
		t.Fatalf("order appointment = %+v", a)
	}
	if a := apptOf(t, st, admin.ID); a.Status != "confirmed" {
		t.Fatalf("admin appointment after expiry = %+v", a)
	}
	if _, err := st.MarkPaid(ctx, o.ID, payBy.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if r := needsReviewOf(t, st, h.AppointmentID); r != "late_payment" {
		t.Fatalf("order appointment review = %q", r)
	}
	if r := needsReviewOf(t, st, admin.ID); r != "" {
		t.Fatalf("admin appointment review = %q", r)
	}

	// Cancelling an order by hand leaves a linked admin appointment too.
	o2, h2 := placeBooking(t, st, c.ID, "19:00", "key-linked-02", bookingClock)
	in2 := adminNew(t, 1, c.ID, "2026-12-23", "18:00")
	in2.OrderID = &o2.ID
	admin2 := mustCreate(t, st, in2)
	if _, err := st.ChangeStatus(ctx, o2.ID, store.StatusCancelled, "", bookingClock.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if a := apptOf(t, st, h2.AppointmentID); a.Status != "cancelled" {
		t.Fatalf("order appointment = %+v", a)
	}
	if a := apptOf(t, st, admin2.ID); a.Status != "confirmed" {
		t.Fatalf("admin appointment after cancel = %+v", a)
	}
}
