package store_test

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"folio-commerce/internal/store"
)

func TestExpireBooking_CancelsUnpaidOrder(t *testing.T) {
	st, c := bookingShop(t)
	ctx := context.Background()
	seedShop(t, st, nil)
	if _, err := st.SetStock(ctx, 40, true, 5); err != nil {
		t.Fatal(err)
	}
	unpaid, hu := placeBooking(t, st, c.ID, "17:30", "key-unpaid-01", bookingClock)
	paid, hp := placeBooking(t, st, c.ID, "18:30", "key-unpaid-02", bookingClock)
	if _, err := st.MarkPaid(ctx, paid.ID, bookingClock.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	cod, err := st.PlaceOrder(ctx, newCart(t, st, map[int64]int{40: 1}), input(135000))
	if err != nil {
		t.Fatal(err)
	}
	// A mixed order: one slot and one tracked tee.
	hm := mustHold(t, st, holdIn(0, 1, c.ID, skopje(t, "2026-12-16", "19:00"), "key-unpaid-03"))
	if err := st.AddToCart(ctx, hm.CartID, 40, 1, bookingClock); err != nil {
		t.Fatal(err)
	}
	in := input(285000)
	in.PaymentMethod = store.PaymentMethodBankTransfer
	in.Now = bookingClock
	mixed, err := st.PlaceOrder(ctx, hm.CartID, in)
	if err != nil {
		t.Fatal(err)
	}
	if _, res := stockOf(t, st, 40); res != 2 {
		t.Fatalf("reserved before = %d", res)
	}

	// Not yet due: nothing happens.
	if holds, orders, err := st.ExpireBooking(ctx, bookingClock.Add(47*time.Hour)); err != nil || holds != 0 || orders != 0 {
		t.Fatalf("early: %d %d %v", holds, orders, err)
	}
	now := bookingClock.Add(48 * time.Hour)
	holds, orders, err := st.ExpireBooking(ctx, now)
	if err != nil || holds != 0 || orders != 2 {
		t.Fatalf("expire: holds %d orders %d, %v", holds, orders, err)
	}

	for _, id := range []int64{unpaid.ID, mixed.ID} {
		o, _ := st.OrderByID(ctx, id)
		if o.Status != store.StatusCancelled || o.PaidAt != nil {
			t.Fatalf("order %d = %+v", id, o)
		}
		evs, _ := st.OrderEvents(ctx, id)
		if last := evs[len(evs)-1]; last.ToStatus != store.StatusCancelled || last.Note != "unpaid" {
			t.Fatalf("events = %+v", evs)
		}
	}
	if a := apptOf(t, st, hu.AppointmentID); a.Status != "expired" {
		t.Fatalf("unpaid appointment = %+v", a)
	}
	if a := apptOf(t, st, hm.AppointmentID); a.Status != "expired" {
		t.Fatalf("mixed appointment = %+v", a)
	}
	if a := apptOf(t, st, hp.AppointmentID); a.Status != "confirmed" {
		t.Fatalf("paid appointment = %+v", a)
	}
	for _, id := range []int64{paid.ID, cod.ID} {
		if o, _ := st.OrderByID(ctx, id); o.Status != store.StatusAwaitingFulfillment {
			t.Fatalf("order %d = %+v", id, o)
		}
	}
	if _, res := stockOf(t, st, 40); res != 1 {
		t.Fatalf("reserved after = %d, want the COD order's 1", res)
	}
	evs := outboxEvents(t, st, "order.cancelled")
	if len(evs) != 2 {
		t.Fatalf("order.cancelled = %d", len(evs))
	}
	for _, ev := range evs {
		if ev.Reason != "unpaid" || ev.Order.Status != store.StatusCancelled {
			t.Fatalf("event = %+v", ev)
		}
	}
	// Its time is offered again.
	q := dayQuery(t, 1, c.ID, "2026-12-16")
	q.Now = now
	days, err := st.Availability(ctx, q)
	if err != nil {
		t.Fatal(err)
	}
	wantDay(t, days, "2026-12-16", "17:00", "17:30", "18:00", "19:00", "19:30")

	// A second sweep finds nothing.
	if holds, orders, err := st.ExpireBooking(ctx, now.Add(time.Hour)); err != nil || holds != 0 || orders != 0 {
		t.Fatalf("again: %d %d %v", holds, orders, err)
	}
}

func TestExpireBooking_HoldsOnly(t *testing.T) {
	st, c := bookingShop(t)
	ctx := context.Background()
	h := mustHold(t, st, holdIn(0, 1, c.ID, skopje(t, "2026-12-16", "17:30"), "key-hold-0001"))
	// Still live: untouched.
	if holds, _, err := st.ExpireBooking(ctx, bookingClock.Add(5*time.Minute)); err != nil || holds != 0 {
		t.Fatalf("live: %d, %v", holds, err)
	}
	now := bookingClock.Add(10 * time.Minute)
	holds, orders, err := st.ExpireBooking(ctx, now)
	if err != nil || holds != 1 || orders != 0 {
		t.Fatalf("expire: %d %d %v", holds, orders, err)
	}
	if a := apptOf(t, st, h.AppointmentID); a.Status != "expired" {
		t.Fatalf("appointment = %+v", a)
	}
	lines, err := st.CartLines(ctx, h.CartID, now)
	if err != nil || len(lines) != 1 || lines[0].Booking == nil || lines[0].Booking.Live ||
		lines[0].Booking.Status != "expired" {
		t.Fatalf("cart = %+v, %v", lines, err)
	}
	if n := len(outboxEvents(t, st, "order.cancelled")); n != 0 {
		t.Fatalf("events = %d", n)
	}
}

// The sweeper runs once at start and then on every tick, using its clock.
func TestBookingSweeper_RunOnce(t *testing.T) {
	st, c := bookingShop(t)
	h1 := mustHold(t, st, holdIn(0, 1, c.ID, skopje(t, "2026-12-16", "17:30"), "key-sweep-001"))
	in := holdIn(0, 1, c.ID, skopje(t, "2026-12-16", "18:30"), "key-sweep-002")
	in.Now = bookingClock.Add(30 * time.Minute)
	h2 := mustHold(t, st, in)

	var mu sync.Mutex
	now := bookingClock.Add(20 * time.Minute)
	swept := make(chan struct{}, 10)
	sw := &store.BookingSweeper{
		Store:    st,
		Now:      func() time.Time { mu.Lock(); defer mu.Unlock(); return now },
		Interval: 10 * time.Millisecond,
		After: func() {
			select {
			case swept <- struct{}{}:
			default:
			}
		},
	}
	sw.RunOnce(context.Background())
	if a := apptOf(t, st, h1.AppointmentID); a.Status != "expired" {
		t.Fatalf("RunOnce: %+v", a)
	}
	if a := apptOf(t, st, h2.AppointmentID); a.Status != "held" {
		t.Fatalf("RunOnce touched a live hold: %+v", a)
	}
	<-swept

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { sw.Run(ctx); close(done) }()
	t.Cleanup(func() { cancel(); <-done })
	<-swept
	mu.Lock()
	now = bookingClock.Add(time.Hour)
	mu.Unlock()
	deadline := time.After(2 * time.Second)
	for {
		select {
		case <-swept:
		case <-deadline:
			t.Fatal("periodic sweep never expired the second hold")
		}
		if a := apptOf(t, st, h2.AppointmentID); a.Status == "expired" {
			return
		}
	}
}

// One order that keeps failing is skipped: the orders after it still expire,
// and the failure is returned.
func TestExpireBooking_FailingOrderDoesNotStopSweep(t *testing.T) {
	st, c := bookingShop(t)
	ctx := context.Background()
	bad, hb := placeBooking(t, st, c.ID, "17:30", "key-broken-01", bookingClock)
	good, hg := placeBooking(t, st, c.ID, "18:30", "key-broken-02", bookingClock)
	if _, err := st.DB.Exec(fmt.Sprintf(`CREATE TRIGGER fail_order BEFORE UPDATE OF status ON orders
		WHEN OLD.id = %d BEGIN SELECT RAISE(ABORT, 'broken order'); END`, bad.ID)); err != nil {
		t.Fatal(err)
	}
	_, orders, err := st.ExpireBooking(ctx, bookingClock.Add(48*time.Hour))
	if err == nil || !strings.Contains(err.Error(), "broken order") || orders != 1 {
		t.Fatalf("orders %d, err %v", orders, err)
	}
	if o, _ := st.OrderByID(ctx, good.ID); o.Status != store.StatusCancelled {
		t.Fatalf("later order = %s", o.Status)
	}
	if a := apptOf(t, st, hg.AppointmentID); a.Status != "expired" {
		t.Fatalf("later appointment = %+v", a)
	}
	// The failing order is rolled back whole.
	if o, _ := st.OrderByID(ctx, bad.ID); o.Status != store.StatusAwaitingFulfillment {
		t.Fatalf("failing order = %s", o.Status)
	}
	if a := apptOf(t, st, hb.AppointmentID); a.Status != "pending" {
		t.Fatalf("failing appointment = %+v", a)
	}
}

func apptExists(t *testing.T, st *store.Store, id int64) bool {
	t.Helper()
	var n int
	if err := st.DB.QueryRow(`SELECT COUNT(*) FROM appointments WHERE id = ?`, id).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n == 1
}

// Holds that ran out more than HoldRetention ago and were never ordered are
// deleted with their cart lines; younger ones, and any appointment tied to
// an order (even one expired with its unpaid order), stay.
func TestDeleteOldHolds(t *testing.T) {
	st, c := bookingShop(t)
	ctx := context.Background()
	seedShop(t, st, nil)
	held := mustHold(t, st, holdIn(0, 1, c.ID, skopje(t, "2026-12-16", "17:00"), "key-old-hold-1"))
	// Marked expired by the sweeper first, in a cart with a product line.
	swept := mustHold(t, st, holdIn(0, 1, c.ID, skopje(t, "2026-12-16", "17:30"), "key-old-hold-2"))
	if err := st.AddToCart(ctx, swept.CartID, 40, 1, bookingClock); err != nil {
		t.Fatal(err)
	}
	if _, _, err := st.ExpireBooking(ctx, bookingClock.Add(10*time.Minute)); err != nil {
		t.Fatal(err)
	}
	// Ordered, then expired with its unpaid order.
	_, ordered := placeBooking(t, st, c.ID, "18:30", "key-old-hold-3", bookingClock)
	if _, _, err := st.ExpireBooking(ctx, bookingClock.Add(48*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if a := apptOf(t, st, ordered.AppointmentID); a.Status != "expired" || a.OrderID == 0 {
		t.Fatalf("ordered appointment = %+v", a)
	}
	expires := held.ExpiresAt

	if n, err := st.DeleteOldHolds(ctx, expires.Add(store.HoldRetention-time.Minute)); err != nil || n != 0 {
		t.Fatalf("within retention: deleted %d, %v; want 0", n, err)
	}
	if n, err := st.DeleteOldHolds(ctx, expires.Add(store.HoldRetention+time.Hour)); err != nil || n != 2 {
		t.Fatalf("after retention: deleted %d, %v; want 2", n, err)
	}
	for _, h := range []store.Hold{held, swept} {
		if apptExists(t, st, h.AppointmentID) {
			t.Errorf("hold %d still there", h.AppointmentID)
		}
		var lines int
		st.DB.QueryRow(`SELECT COUNT(*) FROM cart_items WHERE appointment_id = ?`, h.AppointmentID).Scan(&lines)
		if lines != 0 {
			t.Errorf("hold %d: %d cart lines left", h.AppointmentID, lines)
		}
	}
	if !apptExists(t, st, ordered.AppointmentID) {
		t.Fatal("an ordered appointment was deleted")
	}
	// The other line of the swept hold's cart stays.
	lines, err := st.CartLines(ctx, swept.CartID, bookingClock)
	if err != nil || len(lines) != 1 || lines[0].VariantID != 40 || lines[0].Booking != nil {
		t.Fatalf("cart = %+v, %v", lines, err)
	}
}
