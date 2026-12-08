package store

import (
	"context"
	"database/sql"
	"errors"
)

// Stock is a variant's stock row. A variant without a row has the defaults
// (untracked, zero on hand, nothing reserved).
type Stock struct {
	VariantID  int64 `json:"variant_id"`
	TrackStock bool  `json:"track_stock"`
	OnHand     int64 `json:"on_hand"`
	Reserved   int64 `json:"reserved"`
}

// StockForProduct returns one row per catalog variant of the product, in
// variant id order.
func (s *Store) StockForProduct(ctx context.Context, productID int64) ([]Stock, error) {
	rows, err := s.DB.QueryContext(ctx, `
		SELECT cv.variant_id, COALESCE(st.track_stock, 0), COALESCE(st.on_hand, 0), COALESCE(st.reserved, 0)
		FROM catalog_variants cv LEFT JOIN stock st ON st.variant_id = cv.variant_id
		WHERE cv.product_id = ? ORDER BY cv.variant_id`, productID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Stock{}
	for rows.Next() {
		var r Stock
		if err := rows.Scan(&r.VariantID, &r.TrackStock, &r.OnHand, &r.Reserved); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// SetStock sets tracking and on-hand for a catalog variant, keeping reserved.
// It returns ErrNotFound when the variant is not in the catalog.
func (s *Store) SetStock(ctx context.Context, variantID int64, track bool, onHand int64) (*Stock, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	var one int
	err = tx.QueryRowContext(ctx, `SELECT 1 FROM catalog_variants WHERE variant_id = ?`, variantID).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO stock (variant_id, track_stock, on_hand) VALUES (?, ?, ?)
		ON CONFLICT(variant_id) DO UPDATE SET track_stock = excluded.track_stock, on_hand = excluded.on_hand`,
		variantID, track, onHand); err != nil {
		return nil, err
	}
	r := Stock{VariantID: variantID}
	if err := tx.QueryRowContext(ctx, `SELECT track_stock, on_hand, reserved FROM stock WHERE variant_id = ?`,
		variantID).Scan(&r.TrackStock, &r.OnHand, &r.Reserved); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return &r, nil
}
