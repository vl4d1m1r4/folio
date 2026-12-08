package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"
)

// ErrNotFound is returned when a referenced row does not exist.
var ErrNotFound = errors.New("not found")

// CatalogVariant is one sellable variant as pushed by Folio. The JSON shape is
// duplicated in Folio's backend/internal/commerce package; keep them in sync.
type CatalogVariant struct {
	VariantID      int64             `json:"variant_id"`
	SKU            string            `json:"sku"`
	Titles         map[string]string `json:"titles"`
	PriceMinor     int64             `json:"price_minor"`
	SalePriceMinor *int64            `json:"sale_price_minor"`
	VATRateBP      int               `json:"vat_rate_bp"`
	Enabled        bool              `json:"enabled"`
	Published      bool              `json:"published"`
}

// CatalogProduct is a product's full variant list.
type CatalogProduct struct {
	ProductID int64            `json:"product_id"`
	Variants  []CatalogVariant `json:"variants"`
}

func now() string { return time.Now().UTC().Format(time.RFC3339) }

func insertVariants(ctx context.Context, tx *sql.Tx, p CatalogProduct, at string) error {
	for _, v := range p.Variants {
		titles, err := json.Marshal(v.Titles)
		if err != nil {
			return err
		}
		if v.Titles == nil {
			titles = []byte("{}")
		}
		// INSERT OR REPLACE: a variant id is global, so if it was listed under
		// another product before, it moves here.
		if _, err := tx.ExecContext(ctx, `INSERT OR REPLACE INTO catalog_variants
			(variant_id, product_id, sku, titles, price_minor, sale_price_minor, vat_rate_bp, enabled, published, updated_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			v.VariantID, p.ProductID, v.SKU, string(titles), v.PriceMinor, v.SalePriceMinor,
			v.VATRateBP, v.Enabled, v.Published, at); err != nil {
			return err
		}
	}
	return nil
}

// PutProduct replaces the product's variants. Variants absent from p are
// removed from the catalog; their stock rows are kept.
func (s *Store) PutProduct(ctx context.Context, p CatalogProduct) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `DELETE FROM catalog_variants WHERE product_id = ?`, p.ProductID); err != nil {
		return err
	}
	if err := insertVariants(ctx, tx, p, now()); err != nil {
		return err
	}
	return tx.Commit()
}

// DeleteProduct removes the product's variants from the catalog.
func (s *Store) DeleteProduct(ctx context.Context, productID int64) error {
	_, err := s.DB.ExecContext(ctx, `DELETE FROM catalog_variants WHERE product_id = ?`, productID)
	return err
}

// PutCatalog replaces the whole catalog and stores the currency.
func (s *Store) PutCatalog(ctx context.Context, currency string, products []CatalogProduct) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `DELETE FROM catalog_variants`); err != nil {
		return err
	}
	at := now()
	for _, p := range products {
		if err := insertVariants(ctx, tx, p, at); err != nil {
			return err
		}
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO settings (key, value) VALUES ('currency', ?)
		 ON CONFLICT(key) DO UPDATE SET value = excluded.value`, currency); err != nil {
		return err
	}
	return tx.Commit()
}
