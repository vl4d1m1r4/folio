package store_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"folio-commerce/internal/store"
)

// placeTracked places an order for 2 × variant 40 (tracked, 5 on hand) and
// 1 × variant 41 (untracked): 240000 + 50000 + 15000 shipping.
func placeTracked(t *testing.T, st *store.Store) store.Order {
	t.Helper()
	ctx := context.Background()
	seedShop(t, st, nil)
	if _, err := st.SetStock(ctx, 40, true, 5); err != nil {
		t.Fatal(err)
	}
	cart := newCart(t, st, map[int64]int{40: 2, 41: 1})
	o, err := st.PlaceOrder(ctx, cart, input(305000))
	if err != nil {
		t.Fatal(err)
	}
	return o
}

func stockOf(t *testing.T, st *store.Store, variantID int64) (onHand, reserved int64) {
	t.Helper()
	if err := st.DB.QueryRow(`SELECT on_hand, reserved FROM stock WHERE variant_id = ?`, variantID).
		Scan(&onHand, &reserved); err != nil {
		t.Fatal(err)
	}
	return
}

func TestShip_CommitsStock(t *testing.T) {
	st := newStore(t)
	o := placeTracked(t, st)
	if on, res := stockOf(t, st, 40); on != 5 || res != 2 {
		t.Fatalf("before: on_hand %d reserved %d", on, res)
	}
	got, err := st.ChangeStatus(context.Background(), o.ID, store.StatusShipped, "DHL 123", clock.Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != store.StatusShipped {
		t.Fatalf("status %s", got.Status)
	}
	if on, res := stockOf(t, st, 40); on != 3 || res != 0 {
		t.Fatalf("after: on_hand %d reserved %d", on, res)
	}
	var n int
	st.DB.QueryRow(`SELECT COUNT(*) FROM stock WHERE variant_id = 41`).Scan(&n)
	if n != 0 {
		t.Fatalf("untracked line wrote a stock row")
	}
	evs, err := st.OrderEvents(context.Background(), o.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(evs) != 2 || evs[1].FromStatus == nil || *evs[1].FromStatus != store.StatusAwaitingFulfillment ||
		evs[1].ToStatus != store.StatusShipped || evs[1].Note != "DHL 123" || evs[1].CreatedAt != "2026-12-08T13:00:00Z" ||
		evs[0].FromStatus != nil || evs[0].ToStatus != store.StatusAwaitingFulfillment {
		t.Fatalf("events %+v", evs)
	}
}

func TestCancel_ReleasesStock(t *testing.T) {
	st := newStore(t)
	o := placeTracked(t, st)
	if on, res := stockOf(t, st, 40); on != 5 || res != 2 {
		t.Fatalf("before: on_hand %d reserved %d", on, res)
	}
	if _, err := st.ChangeStatus(context.Background(), o.ID, store.StatusCancelled, "", clock); err != nil {
		t.Fatal(err)
	}
	if on, res := stockOf(t, st, 40); on != 5 || res != 0 {
		t.Fatalf("after: on_hand %d reserved %d", on, res)
	}
}

// Stock effects follow what checkout reserved, not the variant's tracking
// flag at the time of the status change.
func TestStatusChange_TrackingToggledAfterCheckout(t *testing.T) {
	st := newStore(t)
	ctx := context.Background()
	o := placeTracked(t, st)
	// 41 was untracked at checkout; tracking it now must not make shipping
	// take from its stock (or fail the reserved >= 0 check).
	if _, err := st.SetStock(ctx, 41, true, 3); err != nil {
		t.Fatal(err)
	}
	// 40 was reserved at checkout; untracking it must not leak the reservation.
	if _, err := st.SetStock(ctx, 40, false, 5); err != nil {
		t.Fatal(err)
	}
	if _, err := st.ChangeStatus(ctx, o.ID, store.StatusShipped, "", clock); err != nil {
		t.Fatal(err)
	}
	if on, res := stockOf(t, st, 41); on != 3 || res != 0 {
		t.Fatalf("41: on_hand %d reserved %d", on, res)
	}
	if on, res := stockOf(t, st, 40); on != 3 || res != 0 {
		t.Fatalf("40: on_hand %d reserved %d", on, res)
	}
}

// An admin may lower on_hand below what is reserved; shipping still works
// and stock never goes negative.
func TestShip_OnHandLoweredBelowReserved(t *testing.T) {
	st := newStore(t)
	ctx := context.Background()
	o := placeTracked(t, st)
	if _, err := st.SetStock(ctx, 40, true, 1); err != nil {
		t.Fatal(err)
	}
	if _, err := st.ChangeStatus(ctx, o.ID, store.StatusShipped, "", clock); err != nil {
		t.Fatal(err)
	}
	if on, res := stockOf(t, st, 40); on != 0 || res != 0 {
		t.Fatalf("on_hand %d reserved %d", on, res)
	}
}

func TestComplete_COD_SetsPaidAt(t *testing.T) {
	st := newStore(t)
	ctx := context.Background()
	o := placeTracked(t, st)
	shipped, err := st.ChangeStatus(ctx, o.ID, store.StatusShipped, "", clock.Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if shipped.PaidAt != nil {
		t.Fatalf("paid_at set on ship: %v", *shipped.PaidAt)
	}
	done, err := st.ChangeStatus(ctx, o.ID, store.StatusCompleted, "", clock.Add(48*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if done.PaidAt == nil || *done.PaidAt != "2026-12-10T12:00:00Z" {
		t.Fatalf("paid_at %v", done.PaidAt)
	}
	var updated string
	st.DB.QueryRow(`SELECT updated_at FROM orders WHERE id = ?`, o.ID).Scan(&updated)
	if updated != "2026-12-10T12:00:00Z" {
		t.Fatalf("updated_at %s", updated)
	}
	// Refunding keeps paid_at.
	ref, err := st.ChangeStatus(ctx, o.ID, store.StatusRefunded, "", clock.Add(72*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if ref.PaidAt == nil || *ref.PaidAt != "2026-12-10T12:00:00Z" {
		t.Fatalf("paid_at after refund %v", ref.PaidAt)
	}
}

func TestChangeStatus_InvalidLeavesNothing(t *testing.T) {
	st := newStore(t)
	ctx := context.Background()
	o := placeTracked(t, st)
	_, err := st.ChangeStatus(ctx, o.ID, store.StatusCompleted, "", clock)
	var te *store.TransitionError
	if !errors.As(err, &te) || err.Error() != "cannot change status from awaiting_fulfillment to completed" {
		t.Fatalf("err %v", err)
	}
	var evs, out int
	st.DB.QueryRow(`SELECT COUNT(*) FROM order_events`).Scan(&evs)
	st.DB.QueryRow(`SELECT COUNT(*) FROM outbox`).Scan(&out)
	if evs != 1 || out != 1 {
		t.Fatalf("events %d outbox %d", evs, out)
	}
	if _, err := st.ChangeStatus(ctx, 999, store.StatusShipped, "", clock); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("missing order: %v", err)
	}
}

func TestStatusChange_EnqueuesEvents(t *testing.T) {
	st := newStore(t)
	ctx := context.Background()
	o := placeTracked(t, st)
	if _, err := st.ChangeStatus(ctx, o.ID, store.StatusCancelled, "buyer asked", clock.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	rows, err := st.DB.Query(`SELECT type, payload, next_attempt_at FROM outbox ORDER BY rowid`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	type payload struct {
		ID             string          `json:"id"`
		Type           string          `json:"type"`
		CreatedAt      string          `json:"created_at"`
		PreviousStatus json.RawMessage `json:"previous_status"`
		Order          store.Order     `json:"order"`
	}
	var types []string
	var ps []payload
	for rows.Next() {
		var typ, raw, next string
		if err := rows.Scan(&typ, &raw, &next); err != nil {
			t.Fatal(err)
		}
		var p payload
		if err := json.Unmarshal([]byte(raw), &p); err != nil {
			t.Fatal(err)
		}
		if p.Type != typ || p.CreatedAt != next {
			t.Fatalf("row %s: %+v next %s", typ, p, next)
		}
		types = append(types, typ)
		ps = append(ps, p)
	}
	if len(types) != 3 || types[0] != "order.created" || types[1] != "order.status_changed" || types[2] != "order.cancelled" {
		t.Fatalf("types %v", types)
	}
	// order.created sends previous_status as null.
	if string(ps[0].PreviousStatus) != "null" {
		t.Fatalf("created previous_status %s", ps[0].PreviousStatus)
	}
	for _, p := range ps[1:] {
		if string(p.PreviousStatus) != `"awaiting_fulfillment"` || p.Order.Status != store.StatusCancelled ||
			p.CreatedAt != "2026-12-08T12:01:00Z" || p.Order.Number != o.Number {
			t.Fatalf("payload %+v", p)
		}
	}
	if ps[1].ID == ps[2].ID {
		t.Fatal("event ids repeat")
	}
}

func TestSetInternalNote(t *testing.T) {
	st := newStore(t)
	ctx := context.Background()
	o := placeTracked(t, st)
	got, err := st.SetInternalNote(ctx, o.ID, "call first", clock.Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if got.InternalNote != "call first" || got.UpdatedAt != "2026-12-08T13:00:00Z" {
		t.Fatalf("order %+v", got)
	}
	if _, err := st.SetInternalNote(ctx, 999, "x", clock); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("missing: %v", err)
	}
}

func TestCart_AddedAtUsesClock(t *testing.T) {
	st := newStore(t)
	seedShop(t, st, nil)
	cart := newCart(t, st, map[int64]int{40: 1})
	if err := st.AddToCart(context.Background(), cart, 41, 1, clock.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	var a, b, created string
	st.DB.QueryRow(`SELECT added_at FROM cart_items WHERE cart_id = ? AND variant_id = 40`, cart).Scan(&a)
	st.DB.QueryRow(`SELECT added_at FROM cart_items WHERE cart_id = ? AND variant_id = 41`, cart).Scan(&b)
	st.DB.QueryRow(`SELECT created_at FROM carts WHERE id = ?`, cart).Scan(&created)
	if a != "2026-12-08T12:00:00Z" || b != "2026-12-08T13:00:00Z" || created != "2026-12-08T12:00:00Z" {
		t.Fatalf("added_at %s / %s, created_at %s", a, b, created)
	}
}

// Unpaid card orders awaiting the gateway stay out of the admin list unless
// asked for; they are flagged when shown.
func TestListOrders_HidesAwaitingCardPayment(t *testing.T) {
	st := newStore(t)
	seedShop(t, st, nil)
	ctx := context.Background()
	cod, err := st.PlaceOrder(ctx, newCart(t, st, map[int64]int{40: 1}), input(135000))
	if err != nil {
		t.Fatal(err)
	}
	card, err := st.PlaceOrder(ctx, newCart(t, st, map[int64]int{40: 1}), input(135000))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.DB.Exec(`UPDATE orders SET payment_method = 'card', paid_at = NULL,
		status = 'awaiting_fulfillment' WHERE id = ?`, card.ID); err != nil {
		t.Fatal(err)
	}
	rows, total, err := st.ListOrders(ctx, store.OrderFilter{Page: 1, Limit: 20})
	if err != nil {
		t.Fatal(err)
	}
	if total != 1 || len(rows) != 1 || rows[0].ID != cod.ID {
		t.Fatalf("hidden: total %d rows %+v", total, rows)
	}
	rows, total, err = st.ListOrders(ctx, store.OrderFilter{Page: 1, Limit: 20, IncludeAwaitingPayment: true})
	if err != nil {
		t.Fatal(err)
	}
	if total != 2 || len(rows) != 2 {
		t.Fatalf("shown: total %d rows %+v", total, rows)
	}
	for _, r := range rows {
		if r.AwaitingPayment != (r.ID == card.ID) {
			t.Fatalf("awaiting flag wrong: %+v", r)
		}
	}
	// A search must hide them too.
	rows, _, err = st.ListOrders(ctx, store.OrderFilter{Page: 1, Limit: 20, Q: "@"})
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range rows {
		if r.ID == card.ID {
			t.Fatalf("search leaked awaiting order")
		}
	}
}
