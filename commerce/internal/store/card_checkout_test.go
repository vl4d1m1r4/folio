package store_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"folio-commerce/internal/payments"
	"folio-commerce/internal/store"
)

var mockCPay = payments.Settings{Provider: "cpay", Mode: payments.ModeMock, MerchantID: "m1", MerchantName: "Shop"}

// enableCard switches card payment on with the mock cPay gateway and a
// payment window of windowMin minutes.
func enableCard(t *testing.T, st *store.Store, windowMin int) {
	t.Helper()
	st.Cipher = payments.NewCipher("0123456789abcdef0123456789abcdef")
	st.MockAllowed = true
	if err := st.SaveCardConfig(context.Background(), true, mockCPay, windowMin, payments.Secret{"checksum_key": "k"}); err != nil {
		t.Fatal(err)
	}
}

func cardInput(total int64, now time.Time) store.CheckoutInput {
	in := input(total)
	in.PaymentMethod = store.PaymentMethodCard
	in.Now = now
	return in
}

func cartItemCount(t *testing.T, st *store.Store, cartID int64) int {
	t.Helper()
	var n int
	if err := st.DB.QueryRow(`SELECT COUNT(*) FROM cart_items WHERE cart_id = ?`, cartID).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestPlaceOrder_CardKeepsCartAndSkipsCreatedEvent(t *testing.T) {
	st := newStore(t)
	seedShop(t, st, nil)
	enableCard(t, st, 30)
	cart := newCart(t, st, map[int64]int{40: 1})
	o, err := st.PlaceOrder(context.Background(), cart, cardInput(135000, clock))
	if err != nil {
		t.Fatal(err)
	}
	if o.PaymentMethod != "card" || o.PaidAt != nil || o.Status != store.StatusAwaitingFulfillment {
		t.Fatalf("order = %+v", o)
	}
	if evs := outboxEvents(t, st, "order.created"); len(evs) != 0 {
		t.Fatalf("order.created enqueued: %+v", evs)
	}
	if n := cartItemCount(t, st, cart); n != 1 {
		t.Fatalf("cart items = %d", n)
	}
	var pending int64
	var payBy string
	st.DB.QueryRow(`SELECT pending_order_id FROM carts WHERE id = ?`, cart).Scan(&pending)
	st.DB.QueryRow(`SELECT pay_by FROM orders WHERE id = ?`, o.ID).Scan(&payBy)
	if pending != o.ID || payBy != "2026-12-08T12:30:00Z" {
		t.Fatalf("pending_order_id = %d, pay_by = %q", pending, payBy)
	}
}

func TestPlaceOrder_CardUnavailableWhenNotReady(t *testing.T) {
	st := newStore(t)
	seedShop(t, st, nil)
	enableCard(t, st, 30)
	st.MockAllowed = false
	_, err := st.PlaceOrder(context.Background(), newCart(t, st, map[int64]int{40: 1}), cardInput(135000, clock))
	if !errors.Is(err, store.ErrMethodUnavailable) {
		t.Fatalf("err = %v", err)
	}
}

func TestPlaceOrder_CardReplacesPendingOrder(t *testing.T) {
	ctx := context.Background()
	st := newStore(t)
	seedShop(t, st, nil)
	enableCard(t, st, 30)
	if _, err := st.SetStock(ctx, 40, true, 5); err != nil {
		t.Fatal(err)
	}
	cart := newCart(t, st, map[int64]int{40: 2})
	first, err := st.PlaceOrder(ctx, cart, cardInput(255000, clock))
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := st.NewAttempt(ctx, first.ID, "https://shop.example", clock); err != nil {
		t.Fatal(err)
	}
	if _, res := stockOf(t, st, 40); res != 2 {
		t.Fatalf("reserved after first = %d", res)
	}
	second, err := st.PlaceOrder(ctx, cart, cardInput(255000, clock.Add(time.Minute)))
	if err != nil {
		t.Fatal(err)
	}
	old, _ := st.OrderByID(ctx, first.ID)
	if old.Status != store.StatusCancelled || second.ID == first.ID {
		t.Fatalf("first = %+v", old)
	}
	if _, res := stockOf(t, st, 40); res != 2 {
		t.Fatalf("reserved after replace = %d, want 2", res)
	}
	evs := outboxEvents(t, st, "order.cancelled")
	if len(evs) != 1 || evs[0].Reason != "replaced" || evs[0].Order.ID != first.ID {
		t.Fatalf("order.cancelled = %+v", evs)
	}
	var note string
	st.DB.QueryRow(`SELECT note FROM order_events WHERE order_id = ? AND to_status = 'cancelled'`, first.ID).Scan(&note)
	if note != "replaced" {
		t.Fatalf("event note = %q", note)
	}
	atts, err := st.Attempts(ctx, first.ID)
	if err != nil || len(atts) != 1 || atts[0].Status != "superseded" {
		t.Fatalf("attempts = %+v, %v", atts, err)
	}
	var pending int64
	st.DB.QueryRow(`SELECT pending_order_id FROM carts WHERE id = ?`, cart).Scan(&pending)
	if pending != second.ID {
		t.Fatalf("pending_order_id = %d", pending)
	}
}

func TestPlaceOrder_CardReplacesPendingBooking(t *testing.T) {
	ctx := context.Background()
	st, c := bookingShop(t)
	enableCard(t, st, 30)
	h := mustHold(t, st, holdIn(0, 1, c.ID, skopje(t, "2026-12-16", "17:30"), "key-card-0001"))
	in := bookingInput(150000, bookingClock)
	in.PaymentMethod = store.PaymentMethodCard
	first, err := st.PlaceOrder(ctx, h.CartID, in)
	if err != nil {
		t.Fatal(err)
	}
	in.Now = bookingClock.Add(time.Minute)
	second, err := st.PlaceOrder(ctx, h.CartID, in)
	if err != nil {
		t.Fatal(err)
	}
	evs := outboxEvents(t, st, "order.cancelled")
	if len(evs) != 1 || evs[0].Reason != "replaced" || evs[0].Order.Lines[0].Appointment.Status != "cancelled" {
		t.Fatalf("order.cancelled = %+v", evs)
	}
	if a := apptOf(t, st, h.AppointmentID); a.Status != "pending" || a.OrderID != second.ID {
		t.Fatalf("appointment = %+v (first order %d)", a, first.ID)
	}
}

func TestPlaceOrder_CardPayByCappedAtAppointmentStart(t *testing.T) {
	ctx := context.Background()
	st, c := bookingShop(t)
	enableCard(t, st, 60*24*30) // a month: the start comes first
	start := skopje(t, "2026-12-16", "17:30")
	h := mustHold(t, st, holdIn(0, 1, c.ID, start, "key-card-0002"))
	in := bookingInput(150000, bookingClock)
	in.PaymentMethod = store.PaymentMethodCard
	o, err := st.PlaceOrder(ctx, h.CartID, in)
	if err != nil {
		t.Fatal(err)
	}
	want := start.UTC().Format(time.RFC3339)
	var payBy string
	st.DB.QueryRow(`SELECT pay_by FROM orders WHERE id = ?`, o.ID).Scan(&payBy)
	if payBy != want {
		t.Fatalf("order pay_by = %q, want %q", payBy, want)
	}
	if a := apptOf(t, st, h.AppointmentID); a.PayBy != want {
		t.Fatalf("appointment pay_by = %q", a.PayBy)
	}
}

func TestNewAttempt_PaidOrExpired(t *testing.T) {
	ctx := context.Background()
	st := newStore(t)
	seedShop(t, st, nil)
	enableCard(t, st, 30)
	o, err := st.PlaceOrder(ctx, newCart(t, st, map[int64]int{40: 1}), cardInput(135000, clock))
	if err != nil {
		t.Fatal(err)
	}
	a, form, err := st.NewAttempt(ctx, o.ID, "https://shop.example", clock.Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	wantRef := fmt.Sprintf("%dA%d", o.Number, a.ID)
	if a.Reference != wantRef || a.Status != "pending" || a.AmountMinor != 135000 || a.Currency != "MKD" ||
		a.Provider != "cpay" || a.Mode != "mock" {
		t.Fatalf("attempt = %+v", a)
	}
	if form.URL != payments.MockURL || len(form.Fields) == 0 {
		t.Fatalf("form = %+v", form)
	}
	joined := ""
	for _, v := range form.Fields {
		joined += v + " "
	}
	if !strings.Contains(joined, "https://shop.example/shop/pay/cpay/ok") || !strings.Contains(joined, "https://shop.example/shop/pay/cpay/fail") {
		t.Fatalf("callback URLs missing: %v", form.Fields)
	}
	if _, _, err := st.NewAttempt(ctx, o.ID, "https://shop.example", clock.Add(31*time.Minute)); !errors.Is(err, store.ErrPayExpired) {
		t.Fatalf("expired: %v", err)
	}
	if _, err := st.MarkPaid(ctx, o.ID, clock.Add(2*time.Minute)); err != nil {
		t.Fatal(err)
	}
	if _, _, err := st.NewAttempt(ctx, o.ID, "https://shop.example", clock.Add(3*time.Minute)); !errors.Is(err, store.ErrAlreadyPaid) {
		t.Fatalf("paid: %v", err)
	}
}
