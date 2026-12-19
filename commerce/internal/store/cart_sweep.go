package store

import (
	"context"
	"log"
	"time"
)

const (
	// CartMaxAge matches the cart cookie's Max-Age: a cart nobody has
	// touched for longer is unreachable, so it is deleted.
	CartMaxAge = 30 * 24 * time.Hour
	// EmptyCartMaxAge: a cart with no lines (one a visitor never filled, or
	// emptied by DeleteOldHolds) is deleted after this long idle.
	EmptyCartMaxAge = 24 * time.Hour
	// CartTouchEvery bounds how often reading a cart renews its age.
	CartTouchEvery = time.Hour
	// defaultSweepInterval is how often CartSweeper runs.
	defaultSweepInterval = time.Hour
)

// TouchCart renews a cart's updated_at when its cookie is renewed, so a cart
// that is only viewed lives as long as its cookie. It writes at most once per
// CartTouchEvery.
func (s *Store) TouchCart(ctx context.Context, cartID int64, at time.Time) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE carts SET updated_at = ?
		WHERE id = ? AND COALESCE(updated_at, '') < ?`,
		at.UTC().Format(time.RFC3339), cartID, at.Add(-CartTouchEvery).UTC().Format(time.RFC3339))
	return err
}

// DeleteStaleCarts deletes the carts (and their items) not updated for more
// than CartMaxAge before now, and the carts with no lines not updated for
// more than EmptyCartMaxAge, and returns how many carts went. An empty cart
// that is paying an order (pending_order_id) is left to the CartMaxAge rule.
// Nothing else references a cart: orders copy their lines, and appointments
// keep only a plain cart_id.
func (s *Store) DeleteStaleCarts(ctx context.Context, now time.Time) (int64, error) {
	cutoff := now.Add(-CartMaxAge).UTC().Format(time.RFC3339)
	emptyCutoff := now.Add(-EmptyCartMaxAge).UTC().Format(time.RFC3339)
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	const stale = `SELECT id FROM carts WHERE COALESCE(updated_at, created_at, '') < ?`
	if _, err := tx.ExecContext(ctx, `DELETE FROM cart_items WHERE cart_id IN (`+stale+`)`, cutoff); err != nil {
		return 0, err
	}
	res, err := tx.ExecContext(ctx, `DELETE FROM carts WHERE id IN (`+stale+`)
		OR (COALESCE(updated_at, created_at, '') < ? AND pending_order_id IS NULL
			AND NOT EXISTS (SELECT 1 FROM cart_items ci WHERE ci.cart_id = carts.id))`, cutoff, emptyCutoff)
	if err != nil {
		return 0, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return 0, err
	}
	return n, tx.Commit()
}

// CartSweeper deletes stale carts once at start and then every Interval.
type CartSweeper struct {
	Store *Store
	// Now is the clock (nil: time.Now); Interval is the period (0: 1 h).
	Now      func() time.Time
	Interval time.Duration
	// After, if set, is called after each sweep (tests).
	After func()
}

// Run sweeps until ctx is cancelled.
func (w *CartSweeper) Run(ctx context.Context) {
	interval := w.Interval
	if interval <= 0 {
		interval = defaultSweepInterval
	}
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		w.RunOnce(ctx)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// RunOnce deletes the carts that are stale now.
func (w *CartSweeper) RunOnce(ctx context.Context) {
	now := time.Now()
	if w.Now != nil {
		now = w.Now()
	}
	n, err := w.Store.DeleteStaleCarts(ctx, now)
	switch {
	case err != nil && ctx.Err() == nil:
		log.Printf("carts: delete stale carts: %v", err)
	case n > 0:
		log.Printf("carts: deleted %d stale carts", n)
	}
	if w.After != nil {
		w.After()
	}
}
