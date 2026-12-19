package store

import (
	"context"
	"database/sql"
	"errors"
	"strings"
)

// Stock is a variant's stock row. A variant without a row has the defaults
// (untracked, zero on hand, nothing reserved).
type Stock struct {
	// ProductID is set by the read queries; SetStock leaves it zero.
	ProductID  int64 `json:"product_id,omitempty"`
	VariantID  int64 `json:"variant_id"`
	TrackStock bool  `json:"track_stock"`
	OnHand     int64 `json:"on_hand"`
	Reserved   int64 `json:"reserved"`
}

// StockForProduct returns one row per catalog variant of the product, in
// variant id order.
func (s *Store) StockForProduct(ctx context.Context, productID int64) ([]Stock, error) {
	return s.StockForProducts(ctx, []int64{productID})
}

// StockForProducts returns one row per catalog variant of the given
// products, in product and then variant id order. Unknown ids give no rows.
func (s *Store) StockForProducts(ctx context.Context, productIDs []int64) ([]Stock, error) {
	out := []Stock{}
	if len(productIDs) == 0 {
		return out, nil
	}
	args := make([]any, len(productIDs))
	for i, id := range productIDs {
		args[i] = id
	}
	rows, err := s.DB.QueryContext(ctx, `
		SELECT cv.product_id, cv.variant_id, COALESCE(st.track_stock, 0), COALESCE(st.on_hand, 0), COALESCE(st.reserved, 0)
		FROM catalog_variants cv LEFT JOIN stock st ON st.variant_id = cv.variant_id
		WHERE cv.product_id IN (?`+strings.Repeat(",?", len(productIDs)-1)+`)
		ORDER BY cv.product_id, cv.variant_id`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var r Stock
		if err := rows.Scan(&r.ProductID, &r.VariantID, &r.TrackStock, &r.OnHand, &r.Reserved); err != nil {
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
