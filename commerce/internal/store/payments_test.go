package store_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"folio-commerce/internal/store"
)

// outboxEvents returns the outbox payloads of one type, oldest first.
func outboxEvents(t *testing.T, st *store.Store, typ string) []store.Event {
	t.Helper()
	rows, err := st.DB.Query(`SELECT payload FROM outbox WHERE type = ? ORDER BY created_at, rowid`, typ)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []store.Event
	for rows.Next() {
		var p string
		if err := rows.Scan(&p); err != nil {
			t.Fatal(err)
		}
		var ev store.Event
		if err := json.Unmarshal([]byte(p), &ev); err != nil {
			t.Fatal(err)
		}
		out = append(out, ev)
	}
	return out
}

func needsReviewOf(t *testing.T, st *store.Store, id int64) string {
	t.Helper()
	var r string
	if err := st.DB.QueryRow(`SELECT needs_review FROM appointments WHERE id = ?`, id).Scan(&r); err != nil {
		t.Fatal(err)
	}
	return r
}

// placeBooking holds start (Skopje wall clock on 2026-12-16) in a new cart at
// now and checks it out by bank transfer at now.
func placeBooking(t *testing.T, st *store.Store, calID int64, hhmm, key string, now time.Time) (store.Order, store.Hold) {
	t.Helper()
	in := holdIn(0, 1, calID, skopje(t, "2026-12-16", hhmm), key)
	in.Now = now
	h := mustHold(t, st, in)
	o, err := st.PlaceOrder(context.Background(), h.CartID, bookingInput(150000, now))
	if err != nil {
		t.Fatal(err)
	}
	return o, h
}

// A7: marking an order paid twice confirms once.
func TestMarkPaid_ConfirmsOnce(t *testing.T) {
	st, c := bookingShop(t)
	ctx := context.Background()
	o, h := placeBooking(t, st, c.ID, "17:30", "key-paid-0001", bookingClock)
	paidAt := bookingClock.Add(time.Hour)

	got, err := st.MarkPaid(ctx, o.ID, paidAt)
	if err != nil {
		t.Fatal(err)
	}
	if got.PaidAt == nil || *got.PaidAt != "2026-12-01T10:00:00Z" || got.PaymentReview ||
		got.Status != store.StatusAwaitingFulfillment || got.Lines[0].Appointment.Status != "confirmed" {
		t.Fatalf("order = %+v", got)
	}
	if a := apptOf(t, st, h.AppointmentID); a.Status != "confirmed" {
		t.Fatalf("appointment = %+v", a)
	}

	again, err := st.MarkPaid(ctx, o.ID, paidAt.Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if again.PaidAt == nil || *again.PaidAt != "2026-12-01T10:00:00Z" {
		t.Fatalf("second call moved paid_at: %v", again.PaidAt)
	}
	evs := outboxEvents(t, st, "order.paid")
	if len(evs) != 1 || evs[0].Order.ID != o.ID || evs[0].Order.Lines[0].Appointment.Status != "confirmed" {
		t.Fatalf("order.paid events = %+v", evs)
	}
	if _, err := st.MarkPaid(ctx, 999, paidAt); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("missing order: %v", err)
	}
}

// An order without appointments is marked paid and still emits order.paid.
func TestMarkPaid_OrderWithoutBooking(t *testing.T) {
	st := newStore(t)
	seedShop(t, st, nil)
	o, err := st.PlaceOrder(context.Background(), newCart(t, st, map[int64]int{40: 1}), input(135000))
	if err != nil {
		t.Fatal(err)
	}
	got, err := st.MarkPaid(context.Background(), o.ID, clock)
	if err != nil || got.PaidAt == nil || got.PaymentReview {
		t.Fatalf("order = %+v, %v", got, err)
	}
	if n := len(outboxEvents(t, st, "order.paid")); n != 1 {
		t.Fatalf("order.paid events = %d", n)
	}
}

// A8: a payment that arrives after the order expired and its time was booked
// again is only flagged for review.
func TestMarkPaid_LateAfterRebook(t *testing.T) {
	st, c := bookingShop(t)
	ctx := context.Background()
	o1, h1 := placeBooking(t, st, c.ID, "17:30", "key-late-0001", bookingClock)
	payBy := bookingClock.Add(48 * time.Hour)
	if _, orders, err := st.ExpireBooking(ctx, payBy); err != nil || orders != 1 {
		t.Fatalf("expire: %d, %v", orders, err)
	}
	o2, h2 := placeBooking(t, st, c.ID, "17:30", "key-late-0002", payBy.Add(time.Hour))
	assertLatePayment(t, st, o1, h1, o2, h2, payBy.Add(2*time.Hour))
}

// The same without the sweeper having run: MarkPaid expires the order first.
func TestMarkPaid_PastPayByBeforeSweep(t *testing.T) {
	st, c := bookingShop(t)
	o1, h1 := placeBooking(t, st, c.ID, "17:30", "key-late-0003", bookingClock)
	// Another time, so order 2 can be placed while order 1 still blocks.
	o2, h2 := placeBooking(t, st, c.ID, "18:30", "key-late-0004", bookingClock)
	if _, err := st.MarkPaid(context.Background(), o2.ID, bookingClock.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	assertLatePayment(t, st, o1, h1, o2, h2, bookingClock.Add(49*time.Hour))
	if evs := outboxEvents(t, st, "order.cancelled"); len(evs) != 1 || evs[0].Reason != "unpaid" {
		t.Fatalf("order.cancelled = %+v", evs)
	}
}

func assertLatePayment(t *testing.T, st *store.Store, o1 store.Order, h1 store.Hold, o2 store.Order, h2 store.Hold, at time.Time) {
	t.Helper()
	ctx := context.Background()
	before2 := apptOf(t, st, h2.AppointmentID)
	paidBefore := len(outboxEvents(t, st, "order.paid"))

	got, err := st.MarkPaid(ctx, o1.ID, at)
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != store.StatusCancelled || !got.PaymentReview || got.PaidAt == nil {
		t.Fatalf("order 1 = %+v", got)
	}
	ap := got.Lines[0].Appointment
	if ap.Status != "expired" || ap.NeedsReview != "late_payment" {
		t.Fatalf("order 1 appointment = %+v", ap)
	}
	if a := apptOf(t, st, h1.AppointmentID); a.Status != "expired" {
		t.Fatalf("appointment 1 = %+v", a)
	}
	if a := apptOf(t, st, h2.AppointmentID); a != before2 || needsReviewOf(t, st, h2.AppointmentID) != "" {
		t.Fatalf("appointment 2 changed: %+v", a)
	}
	if o, _ := st.OrderByID(ctx, o2.ID); o.PaymentReview || o.Status != store.StatusAwaitingFulfillment {
		t.Fatalf("order 2 = %+v", o)
	}
	evs := outboxEvents(t, st, "order.payment_review")
	if len(evs) != 1 || evs[0].Order.ID != o1.ID {
		t.Fatalf("order.payment_review = %+v", evs)
	}
	if n := len(outboxEvents(t, st, "order.paid")); n != paidBefore {
		t.Fatalf("order.paid emitted for a late payment")
	}
	// A repeat changes nothing.
	if _, err := st.MarkPaid(ctx, o1.ID, at.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if n := len(outboxEvents(t, st, "order.payment_review")); n != 1 {
		t.Fatalf("payment_review events = %d", n)
	}
}

func TestChangeStatus_CancelReleasesAppointments(t *testing.T) {
	st, c := bookingShop(t)
	ctx := context.Background()
	h1 := mustHold(t, st, holdIn(0, 1, c.ID, skopje(t, "2026-12-16", "17:30"), "key-cancel-01"))
	h2 := mustHold(t, st, holdIn(h1.CartID, 1, c.ID, skopje(t, "2026-12-16", "18:30"), "key-cancel-02"))
	o, err := st.PlaceOrder(ctx, h1.CartID, bookingInput(300000, bookingClock))
	if err != nil {
		t.Fatal(err)
	}
	// One confirmed by a payment, one made pending again by hand.
	if _, err := st.MarkPaid(ctx, o.ID, bookingClock); err != nil {
		t.Fatal(err)
	}
	st.DB.Exec(`UPDATE appointments SET status = 'pending' WHERE id = ?`, h2.AppointmentID)
	// An appointment of another order stays.
	other, oh := placeBooking(t, st, c.ID, "19:00", "key-cancel-03", bookingClock)

	got, err := st.ChangeStatus(ctx, o.ID, store.StatusCancelled, "client asked", bookingClock.Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	for _, l := range got.Lines {
		if l.Appointment == nil || l.Appointment.Status != "cancelled" {
			t.Fatalf("line = %+v", l)
		}
	}
	if a := apptOf(t, st, oh.AppointmentID); a.Status != "pending" || a.OrderID != other.ID {
		t.Fatalf("other appointment = %+v", a)
	}
	days, err := st.Availability(ctx, dayQuery(t, 1, c.ID, "2026-12-16"))
	if err != nil {
		t.Fatal(err)
	}
	wantDay(t, days, "2026-12-16", "17:00", "17:30", "18:00", "18:30", "19:30")
}

// R12a: a booking line is never stock-checked or reserved.
func TestPlaceOrder_BookingLineIgnoresStock(t *testing.T) {
	st, c := bookingShop(t)
	ctx := context.Background()
	if _, err := st.SetStock(ctx, 10, true, 0); err != nil {
		t.Fatal(err)
	}
	o, h := placeBooking(t, st, c.ID, "17:30", "key-stock-001", bookingClock)
	if o.Lines[0].ReservedQty != 0 || o.Lines[0].Appointment.ID != h.AppointmentID {
		t.Fatalf("line = %+v", o.Lines[0])
	}
	if on, res := stockOf(t, st, 10); on != 0 || res != 0 {
		t.Fatalf("stock on_hand %d reserved %d", on, res)
	}
}

// R12b: a live hold whose start has come is refused like a taken slot.
func TestPlaceOrder_LiveHoldStartPassed(t *testing.T) {
	st, c := bookingShop(t)
	start := skopje(t, "2026-12-16", "17:30")
	in := holdIn(0, 1, c.ID, start, "key-passed-01")
	in.Now = start.Add(-5 * time.Minute)
	h := mustHold(t, st, in)
	_, err := st.PlaceOrder(context.Background(), h.CartID, bookingInput(150000, start))
	var taken *store.SlotTakenError
	if !errors.As(err, &taken) || taken.LineID != h.LineID {
		t.Fatalf("err = %v", err)
	}
	if a := apptOf(t, st, h.AppointmentID); a.Status != "held" || a.OrderID != 0 {
		t.Fatalf("appointment = %+v", a)
	}
}

// R12c: a hold the sweeper expired can still be checked out while its time is
// free, and is refused as taken once someone else holds it.
func TestPlaceOrder_AfterSweepExpiredHold(t *testing.T) {
	later := bookingClock.Add(20 * time.Minute)
	t.Run("free", func(t *testing.T) {
		st, c := bookingShop(t)
		h := mustHold(t, st, holdIn(0, 1, c.ID, skopje(t, "2026-12-16", "17:30"), "key-swept-001"))
		if holds, _, err := st.ExpireBooking(context.Background(), later); err != nil || holds != 1 {
			t.Fatalf("expire: %d, %v", holds, err)
		}
		o, err := st.PlaceOrder(context.Background(), h.CartID, bookingInput(150000, later))
		if err != nil {
			t.Fatal(err)
		}
		if a := apptOf(t, st, h.AppointmentID); a.Status != "pending" || a.OrderID != o.ID {
			t.Fatalf("appointment = %+v", a)
		}
	})
	t.Run("taken", func(t *testing.T) {
		st, c := bookingShop(t)
		start := skopje(t, "2026-12-16", "17:30")
		h := mustHold(t, st, holdIn(0, 1, c.ID, start, "key-swept-002"))
		if _, _, err := st.ExpireBooking(context.Background(), later); err != nil {
			t.Fatal(err)
		}
		other := holdIn(0, 1, c.ID, start, "key-swept-003")
		other.Now = later
		mustHold(t, st, other)
		_, err := st.PlaceOrder(context.Background(), h.CartID, bookingInput(150000, later))
		var taken *store.SlotTakenError
		if !errors.As(err, &taken) || taken.LineID != h.LineID {
			t.Fatalf("err = %v", err)
		}
		if a := apptOf(t, st, h.AppointmentID); a.Status != "expired" || a.OrderID != 0 {
			t.Fatalf("appointment = %+v", a)
		}
	})
}

// R12c: removing the line of a swept hold deletes its never-ordered
// appointment; an ordered appointment is never deleted.
func TestRemoveCartLine_SweptHold(t *testing.T) {
	st, c := bookingShop(t)
	ctx := context.Background()
	h := mustHold(t, st, holdIn(0, 1, c.ID, skopje(t, "2026-12-16", "17:30"), "key-remove-01"))
	if _, _, err := st.ExpireBooking(ctx, bookingClock.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if err := st.RemoveCartLine(ctx, h.CartID, h.LineID, bookingClock.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	var n int
	st.DB.QueryRow(`SELECT COUNT(*) FROM appointments WHERE id = ?`, h.AppointmentID).Scan(&n)
	if n != 0 {
		t.Fatal("swept hold not deleted")
	}

	// An expired appointment with an order stays, even if a line points at it.
	o, h2 := placeBooking(t, st, c.ID, "18:30", "key-remove-02", bookingClock)
	if _, _, err := st.ExpireBooking(ctx, bookingClock.Add(49*time.Hour)); err != nil {
		t.Fatal(err)
	}
	seedShop(t, st, nil)
	cart, _, err := st.AddToNewCart(ctx, 40, 1, bookingClock)
	if err != nil {
		t.Fatal(err)
	}
	res, err := st.DB.Exec(`INSERT INTO cart_items (cart_id, variant_id, qty, seen_price_minor, seen_available,
		added_at, appointment_id) VALUES (?, 10, 1, 0, 1, ?, ?)`, cart, "2026-12-01T09:00:00Z", h2.AppointmentID)
	if err != nil {
		t.Fatal(err)
	}
	line, _ := res.LastInsertId()
	if err := st.RemoveCartLine(ctx, cart, line, bookingClock); err != nil {
		t.Fatal(err)
	}
	if a := apptOf(t, st, h2.AppointmentID); a.Status != "expired" || a.OrderID != o.ID {
		t.Fatalf("ordered appointment = %+v", a)
	}
}

// R13: an unpaid order with a pending appointment is marked paid before it
// can be completed (or shipped); nothing changes on the refusal.
func TestChangeStatus_UnpaidBookingCannotComplete(t *testing.T) {
	st, c := bookingShop(t)
	ctx := context.Background()
	o, h := placeBooking(t, st, c.ID, "17:30", "key-r13-00001", bookingClock)
	if _, err := st.ChangeStatus(ctx, o.ID, store.StatusCompleted, "", bookingClock); !errors.Is(err, store.ErrPaymentRequired) {
		t.Fatalf("complete unpaid: %v", err)
	}
	if got, _ := st.OrderByID(ctx, o.ID); got.Status != store.StatusAwaitingFulfillment {
		t.Fatalf("status = %s", got.Status)
	}
	if n := len(outboxEvents(t, st, "order.status_changed")); n != 0 {
		t.Fatalf("status events = %d", n)
	}
	// A mixed unpaid order cannot be shipped either.
	seedShop(t, st, nil)
	hm := mustHold(t, st, holdIn(0, 1, c.ID, skopje(t, "2026-12-16", "19:00"), "key-r13-00002"))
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
	if _, err := st.ChangeStatus(ctx, mixed.ID, store.StatusShipped, "", bookingClock); !errors.Is(err, store.ErrPaymentRequired) {
		t.Fatalf("ship unpaid: %v", err)
	}
	// Cancelling stays possible.
	if _, err := st.ChangeStatus(ctx, mixed.ID, store.StatusCancelled, "", bookingClock); err != nil {
		t.Fatal(err)
	}

	if _, err := st.MarkPaid(ctx, o.ID, bookingClock); err != nil {
		t.Fatal(err)
	}
	got, err := st.ChangeStatus(ctx, o.ID, store.StatusCompleted, "", bookingClock)
	if err != nil || got.Status != store.StatusCompleted {
		t.Fatalf("complete paid: %+v, %v", got, err)
	}
	if a := apptOf(t, st, h.AppointmentID); a.Status != "confirmed" {
		t.Fatalf("appointment = %+v", a)
	}
}

// The admin list rows carry the payment state: paid_at and payment_review.
func TestListOrders_PaymentFields(t *testing.T) {
	st := newStore(t)
	seedShop(t, st, nil)
	ctx := context.Background()
	paid, err := st.PlaceOrder(ctx, newCart(t, st, map[int64]int{40: 1}), input(135000))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.MarkPaid(ctx, paid.ID, clock); err != nil {
		t.Fatal(err)
	}
	review, err := st.PlaceOrder(ctx, newCart(t, st, map[int64]int{40: 1}), input(135000))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.DB.Exec(`UPDATE orders SET payment_review = 1 WHERE id = ?`, review.ID); err != nil {
		t.Fatal(err)
	}
	rows, _, err := st.ListOrders(ctx, store.OrderFilter{Page: 1, Limit: 20})
	if err != nil {
		t.Fatal(err)
	}
	got := map[int64]store.OrderSummary{}
	for _, r := range rows {
		got[r.ID] = r
	}
	if p := got[paid.ID]; p.PaidAt == nil || p.PaymentReview {
		t.Fatalf("paid row = %+v", p)
	}
	if r := got[review.ID]; r.PaidAt != nil || !r.PaymentReview {
		t.Fatalf("review row = %+v", r)
	}
	b, _ := json.Marshal(got[paid.ID])
	if !strings.Contains(string(b), `"paid_at":"`) || !strings.Contains(string(b), `"payment_review":false`) {
		t.Fatalf("json = %s", b)
	}
}
