package store_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"folio-commerce/internal/store"
)

func cartCount(t *testing.T, st *store.Store) (carts, items int) {
	t.Helper()
	if err := st.DB.QueryRow(`SELECT COUNT(*) FROM carts`).Scan(&carts); err != nil {
		t.Fatal(err)
	}
	if err := st.DB.QueryRow(`SELECT COUNT(*) FROM cart_items`).Scan(&items); err != nil {
		t.Fatal(err)
	}
	return carts, items
}

func setCartUpdated(t *testing.T, st *store.Store, id int64, at time.Time) {
	t.Helper()
	if _, err := st.DB.Exec(`UPDATE carts SET updated_at = ? WHERE id = ?`, at.UTC().Format(time.RFC3339), id); err != nil {
		t.Fatal(err)
	}
}

// Carts not updated for more than CartMaxAge go, with their items; newer
// ones stay.
func TestDeleteStaleCarts(t *testing.T) {
	st := newStore(t)
	seedShop(t, st, nil)
	ctx := context.Background()

	stale := newCart(t, st, map[int64]int{40: 1, 41: 2})
	edge := newCart(t, st, map[int64]int{40: 1})
	fresh := newCart(t, st, map[int64]int{41: 1})
	setCartUpdated(t, st, stale, clock.Add(-store.CartMaxAge-time.Second))
	setCartUpdated(t, st, edge, clock.Add(-store.CartMaxAge))
	setCartUpdated(t, st, fresh, clock.Add(-time.Hour))

	n, err := st.DeleteStaleCarts(ctx, clock)
	if err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatalf("deleted %d carts, want 1", n)
	}
	if carts, items := cartCount(t, st); carts != 2 || items != 2 {
		t.Fatalf("left %d carts / %d items, want 2 / 2", carts, items)
	}
	var left int
	st.DB.QueryRow(`SELECT COUNT(*) FROM cart_items WHERE cart_id = ?`, stale).Scan(&left)
	if left != 0 {
		t.Fatalf("stale cart's items left: %d", left)
	}
}

// An order placed from a cart keeps everything when that cart is swept.
func TestDeleteStaleCarts_KeepsOrders(t *testing.T) {
	st := newStore(t)
	seedShop(t, st, nil)
	ctx := context.Background()
	cart := newCart(t, st, map[int64]int{40: 1})
	if _, err := st.PlaceOrder(ctx, cart, input(120000+15000)); err != nil {
		t.Fatal(err)
	}
	setCartUpdated(t, st, cart, clock.Add(-store.CartMaxAge-time.Hour))
	if _, err := st.DeleteStaleCarts(ctx, clock); err != nil {
		t.Fatal(err)
	}
	var orders, lines int
	st.DB.QueryRow(`SELECT COUNT(*) FROM orders`).Scan(&orders)
	st.DB.QueryRow(`SELECT COUNT(*) FROM order_lines`).Scan(&lines)
	if orders != 1 || lines != 1 {
		t.Fatalf("orders %d, lines %d after sweep, want 1, 1", orders, lines)
	}
}

// Reading a cart renews its age (as the cookie is renewed), at most once
// per CartTouchEvery.
func TestTouchCart(t *testing.T) {
	st := newStore(t)
	seedShop(t, st, nil)
	ctx := context.Background()
	cart := newCart(t, st, map[int64]int{40: 1})
	old := clock.Add(-10 * 24 * time.Hour)
	setCartUpdated(t, st, cart, old)

	if err := st.TouchCart(ctx, cart, clock); err != nil {
		t.Fatal(err)
	}
	var at string
	st.DB.QueryRow(`SELECT updated_at FROM carts WHERE id = ?`, cart).Scan(&at)
	if at != clock.Format(time.RFC3339) {
		t.Fatalf("updated_at = %s, want %s", at, clock.Format(time.RFC3339))
	}
	// Within CartTouchEvery: unchanged.
	if err := st.TouchCart(ctx, cart, clock.Add(store.CartTouchEvery/2)); err != nil {
		t.Fatal(err)
	}
	st.DB.QueryRow(`SELECT updated_at FROM carts WHERE id = ?`, cart).Scan(&at)
	if at != clock.Format(time.RFC3339) {
		t.Fatalf("updated_at moved to %s within the touch interval", at)
	}
}

// The sweeper runs once at start and then on every tick, using its clock.
func TestCartSweeper_RunsAtStartAndPeriodically(t *testing.T) {
	st := newStore(t)
	seedShop(t, st, nil)
	a := newCart(t, st, map[int64]int{40: 1})
	b := newCart(t, st, map[int64]int{41: 1})
	setCartUpdated(t, st, a, clock.Add(-store.CartMaxAge-time.Hour))
	setCartUpdated(t, st, b, clock.Add(-time.Hour))

	var mu sync.Mutex
	now := clock
	swept := make(chan struct{}, 10)
	sw := &store.CartSweeper{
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
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { sw.Run(ctx); close(done) }()
	t.Cleanup(func() { cancel(); <-done })

	<-swept
	if carts, _ := cartCount(t, st); carts != 1 {
		t.Fatalf("after the startup sweep: %d carts, want 1", carts)
	}
	mu.Lock()
	now = clock.Add(store.CartMaxAge)
	mu.Unlock()
	deadline := time.After(2 * time.Second)
	for {
		select {
		case <-swept:
		case <-deadline:
			t.Fatal("periodic sweep never removed the second cart")
		}
		if carts, _ := cartCount(t, st); carts == 0 {
			return
		}
	}
}

func emptyCart(t *testing.T, st *store.Store, token string, updated time.Time) int64 {
	t.Helper()
	ts := updated.UTC().Format(time.RFC3339)
	res, err := st.DB.Exec(`INSERT INTO carts (token_hash, created_at, updated_at) VALUES (?, ?, ?)`, token, ts, ts)
	if err != nil {
		t.Fatal(err)
	}
	id, _ := res.LastInsertId()
	return id
}

func cartExists(t *testing.T, st *store.Store, id int64) bool {
	t.Helper()
	var n int
	if err := st.DB.QueryRow(`SELECT COUNT(*) FROM carts WHERE id = ?`, id).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n == 1
}

// A cart with no lines goes after EmptyCartMaxAge idle; one with lines is
// kept until CartMaxAge, and an empty cart still paying an order stays.
func TestDeleteStaleCarts_EmptyCarts(t *testing.T) {
	st := newStore(t)
	seedShop(t, st, nil)
	ctx := context.Background()

	emptyOld := emptyCart(t, st, "h-empty-old", clock.Add(-25*time.Hour))
	emptyNew := emptyCart(t, st, "h-empty-new", clock.Add(-23*time.Hour))
	paying := emptyCart(t, st, "h-paying", clock.Add(-25*time.Hour))
	if _, err := st.DB.Exec(`UPDATE carts SET pending_order_id = 1 WHERE id = ?`, paying); err != nil {
		t.Fatal(err)
	}
	full := newCart(t, st, map[int64]int{40: 1})
	setCartUpdated(t, st, full, clock.Add(-25*time.Hour))

	n, err := st.DeleteStaleCarts(ctx, clock)
	if err != nil || n != 1 {
		t.Fatalf("deleted %d, %v; want 1", n, err)
	}
	if cartExists(t, st, emptyOld) {
		t.Error("empty cart idle 25 h was kept")
	}
	for name, id := range map[string]int64{"empty 23 h": emptyNew, "paying": paying, "with lines 25 h": full} {
		if !cartExists(t, st, id) {
			t.Errorf("%s cart was deleted", name)
		}
	}
}

// A cart the sweeper deleted between the cookie lookup and the write is
// "no cart": an add reports ErrNotFound (the handler starts a new cart) and
// a hold starts a new cart itself, instead of failing the foreign key.
func TestSweptCart_AddAndHold(t *testing.T) {
	st, c := bookingShop(t)
	seedShop(t, st, nil)
	ctx := context.Background()
	gone := emptyCart(t, st, "h-gone", clock)
	if _, err := st.DB.Exec(`DELETE FROM carts WHERE id = ?`, gone); err != nil {
		t.Fatal(err)
	}
	if err := st.AddToCart(ctx, gone, 40, 1, clock); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("add to a deleted cart: %v, want ErrNotFound", err)
	}
	h, err := st.HoldSlot(ctx, holdIn(gone, 1, c.ID, skopje(t, "2026-12-16", "17:30"), "key-swept-cart-1"))
	if err != nil {
		t.Fatalf("hold on a deleted cart: %v", err)
	}
	// (SQLite may reuse the deleted id; the token marks a new cart.)
	if h.CartToken == "" || !cartExists(t, st, h.CartID) {
		t.Fatalf("hold = %+v, want a new cart with a token", h)
	}
}
