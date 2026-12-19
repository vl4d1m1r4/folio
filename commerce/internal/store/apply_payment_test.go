package store_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"folio-commerce/internal/payments"
	"folio-commerce/internal/store"
)

// cardOrder places a card order for one variant 40 and opens an attempt.
func cardOrder(t *testing.T, st *store.Store) (store.Order, store.Attempt, int64) {
	t.Helper()
	ctx := context.Background()
	cart := newCart(t, st, map[int64]int{40: 1})
	o, err := st.PlaceOrder(ctx, cart, cardInput(135000, clock))
	if err != nil {
		t.Fatal(err)
	}
	a, _, err := st.NewAttempt(ctx, o.ID, "https://shop.example", clock)
	if err != nil {
		t.Fatal(err)
	}
	return o, a, cart
}

func success(a store.Attempt) payments.Result {
	return payments.Result{Reference: a.Reference, Status: payments.StatusSuccess,
		AmountMinor: a.AmountMinor, Currency: a.Currency, BankRef: "B1"}
}

func attemptStatus(t *testing.T, st *store.Store, id int64) string {
	t.Helper()
	var s string
	if err := st.DB.QueryRow(`SELECT status FROM payment_attempts WHERE id = ?`, id).Scan(&s); err != nil {
		t.Fatal(err)
	}
	return s
}

func TestApplyPayment_SuccessOnceOnly(t *testing.T) {
	ctx := context.Background()
	st := newStore(t)
	seedShop(t, st, nil)
	enableCard(t, st, 30)
	o, a, _ := cardOrder(t, st)
	for i := 0; i < 2; i++ {
		got, err := st.ApplyPaymentResult(ctx, success(a), clock.Add(time.Minute))
		if err != nil || got.PaidAt == nil || got.ID != o.ID {
			t.Fatalf("apply %d: %+v %v", i, got, err)
		}
	}
	if n, m := len(outboxEvents(t, st, "order.paid")), len(outboxEvents(t, st, "order.created")); n != 1 || m != 1 {
		t.Fatalf("paid = %d, created = %d", n, m)
	}
	var created, paid int64
	st.DB.QueryRow(`SELECT rowid FROM outbox WHERE type = 'order.created'`).Scan(&created)
	st.DB.QueryRow(`SELECT rowid FROM outbox WHERE type = 'order.paid'`).Scan(&paid)
	if created >= paid {
		t.Fatalf("order.created (%d) not before order.paid (%d)", created, paid)
	}
	var bank string
	st.DB.QueryRow(`SELECT bank_ref FROM payment_attempts WHERE id = ?`, a.ID).Scan(&bank)
	if attemptStatus(t, st, a.ID) != "success" || bank != "B1" {
		t.Fatalf("attempt = %s %s", attemptStatus(t, st, a.ID), bank)
	}
}

func TestApplyPayment_AmountMismatch(t *testing.T) {
	ctx := context.Background()
	st := newStore(t)
	seedShop(t, st, nil)
	enableCard(t, st, 30)
	o, a, _ := cardOrder(t, st)
	r := success(a)
	r.AmountMinor--
	if _, err := st.ApplyPaymentResult(ctx, r, clock); !errors.Is(err, store.ErrAmountMismatch) {
		t.Fatalf("err = %v", err)
	}
	r = success(a)
	r.Currency = "EUR"
	if _, err := st.ApplyPaymentResult(ctx, r, clock); !errors.Is(err, store.ErrAmountMismatch) {
		t.Fatalf("err = %v", err)
	}
	r = success(a)
	r.Reference = "999A9"
	if _, err := st.ApplyPaymentResult(ctx, r, clock); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("err = %v", err)
	}
	got, _ := st.OrderByID(ctx, o.ID)
	if got.PaidAt != nil || attemptStatus(t, st, a.ID) != "pending" {
		t.Fatalf("order = %+v", got)
	}
}

func TestApplyPayment_FailedThenSuccess(t *testing.T) {
	ctx := context.Background()
	st := newStore(t)
	seedShop(t, st, nil)
	enableCard(t, st, 30)
	o, a, cart := cardOrder(t, st)
	r := success(a)
	r.Status, r.BankRef = payments.StatusFailed, ""
	if _, err := st.ApplyPaymentResult(ctx, r, clock); err != nil {
		t.Fatal(err)
	}
	r.Status = payments.StatusUnresolved
	st.ApplyPaymentResult(ctx, r, clock)
	got, _ := st.OrderByID(ctx, o.ID)
	if attemptStatus(t, st, a.ID) != "failed" || got.PaidAt != nil || cartItemCount(t, st, cart) != 1 {
		t.Fatalf("after failure: %s %+v", attemptStatus(t, st, a.ID), got)
	}
}

func TestApplyPayment_SuccessEmptiesCart(t *testing.T) {
	ctx := context.Background()
	st := newStore(t)
	seedShop(t, st, nil)
	enableCard(t, st, 30)
	_, a, cart := cardOrder(t, st)
	if _, err := st.ApplyPaymentResult(ctx, success(a), clock); err != nil {
		t.Fatal(err)
	}
	var pending *int64
	st.DB.QueryRow(`SELECT pending_order_id FROM carts WHERE id = ?`, cart).Scan(&pending)
	if n := cartItemCount(t, st, cart); n != 0 || pending != nil {
		t.Fatalf("cart items = %d, pending = %v", n, pending)
	}
}

func TestApplyPayment_LateSuccessAfterSweep(t *testing.T) {
	ctx := context.Background()
	st := newStore(t)
	seedShop(t, st, nil)
	enableCard(t, st, 30)
	o, a, cart := cardOrder(t, st)
	if _, n, err := st.ExpireBooking(ctx, clock.Add(31*time.Minute)); err != nil || n != 1 {
		t.Fatalf("sweep: %d %v", n, err)
	}
	if s := attemptStatus(t, st, a.ID); s != "superseded" {
		t.Fatalf("attempt after sweep = %s", s)
	}
	got, err := st.ApplyPaymentResult(ctx, success(a), clock.Add(32*time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != store.StatusCancelled || got.PaidAt == nil || !got.PaymentReview {
		t.Fatalf("order = %+v", got)
	}
	if len(outboxEvents(t, st, "order.payment_review")) != 1 || len(outboxEvents(t, st, "order.paid")) != 0 ||
		len(outboxEvents(t, st, "order.created")) != 0 {
		t.Fatal("wrong events")
	}
	if cartItemCount(t, st, cart) != 1 || o.ID != got.ID {
		t.Fatal("cart emptied for a cancelled order")
	}
}

func TestApplyPayment_LateSuccessAfterReplace(t *testing.T) {
	ctx := context.Background()
	st := newStore(t)
	seedShop(t, st, nil)
	enableCard(t, st, 30)
	first, a, cart := cardOrder(t, st)
	second, err := st.PlaceOrder(ctx, cart, cardInput(135000, clock.Add(time.Minute)))
	if err != nil {
		t.Fatal(err)
	}
	got, err := st.ApplyPaymentResult(ctx, success(a), clock.Add(2*time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if got.ID != first.ID || got.Status != store.StatusCancelled || !got.PaymentReview || got.PaidAt == nil {
		t.Fatalf("order = %+v", got)
	}
	if len(outboxEvents(t, st, "order.payment_review")) != 1 || len(outboxEvents(t, st, "order.paid")) != 0 {
		t.Fatal("wrong events")
	}
	if s, _ := st.OrderByID(ctx, second.ID); s.PaidAt != nil || cartItemCount(t, st, cart) != 1 {
		t.Fatalf("second order or cart touched: %+v", s)
	}
}

func TestMarkPaid_SupersedesPendingAttempts(t *testing.T) {
	ctx := context.Background()
	st := newStore(t)
	seedShop(t, st, nil)
	enableCard(t, st, 30)
	o, a, cart := cardOrder(t, st)
	if _, err := st.MarkPaid(ctx, o.ID, clock); err != nil {
		t.Fatal(err)
	}
	if s := attemptStatus(t, st, a.ID); s != "superseded" {
		t.Fatalf("attempt = %s", s)
	}
	if cartItemCount(t, st, cart) != 0 || len(outboxEvents(t, st, "order.created")) != 1 {
		t.Fatal("card order not announced or cart kept")
	}
	// A later gateway success records the attempt and enqueues nothing more.
	if _, err := st.ApplyPaymentResult(ctx, success(a), clock); err != nil {
		t.Fatal(err)
	}
	if len(outboxEvents(t, st, "order.paid")) != 1 || len(outboxEvents(t, st, "order.payment_review")) != 0 {
		t.Fatal("events after late gateway success")
	}
}

func TestSweeper_ExpiresUnpaidCardOrder(t *testing.T) {
	ctx := context.Background()
	st, c := bookingShop(t)
	enableCard(t, st, 30)
	seedShop(t, st, nil)
	if _, err := st.SetStock(ctx, 40, true, 5); err != nil {
		t.Fatal(err)
	}
	h := mustHold(t, st, holdIn(0, 1, c.ID, skopje(t, "2026-12-16", "17:30"), "key-card-sweep1"))
	in := bookingInput(150000, bookingClock)
	in.PaymentMethod = store.PaymentMethodCard
	o, err := st.PlaceOrder(ctx, h.CartID, in)
	if err != nil {
		t.Fatal(err)
	}
	stock := newCart(t, st, map[int64]int{40: 2})
	so, err := st.PlaceOrder(ctx, stock, cardInput(255000, bookingClock))
	if err != nil {
		t.Fatal(err)
	}
	if _, res := stockOf(t, st, 40); res != 2 {
		t.Fatalf("reserved = %d", res)
	}
	if _, n, err := st.ExpireBooking(ctx, bookingClock.Add(29*time.Minute)); err != nil || n != 0 {
		t.Fatalf("early sweep: %d %v", n, err)
	}
	if _, n, err := st.ExpireBooking(ctx, bookingClock.Add(30*time.Minute)); err != nil || n != 2 {
		t.Fatalf("sweep: %d %v", n, err)
	}
	if _, res := stockOf(t, st, 40); res != 0 {
		t.Fatalf("reserved after sweep = %d", res)
	}
	got, _ := st.OrderByID(ctx, o.ID)
	if got.Status != store.StatusCancelled || got.Lines[0].Appointment.Status != "expired" {
		t.Fatalf("booking order = %+v", got)
	}
	if s, _ := st.OrderByID(ctx, so.ID); s.Status != store.StatusCancelled {
		t.Fatalf("stock order = %+v", s)
	}
	evs := outboxEvents(t, st, "order.cancelled")
	if len(evs) != 2 || evs[0].Reason != "unpaid" {
		t.Fatalf("events = %+v", evs)
	}
}
