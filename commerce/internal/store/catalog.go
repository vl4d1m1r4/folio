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
	// PublishedAt is the product's publish time (RFC3339 UTC), nil for drafts.
	PublishedAt *string `json:"published_at"`
}

// Sellable reports whether the variant can be bought at now: it is enabled and
// its product's publish time is set and not in the future. Publish times are
// compared at read time, so a scheduled product goes on sale on its own.
func Sellable(v CatalogVariant, now time.Time) bool {
	if !v.Enabled || v.PublishedAt == nil {
		return false
	}
	t, err := time.Parse(time.RFC3339, *v.PublishedAt)
	return err == nil && !t.After(now)
}

// normalizePublishedAt returns the time as RFC3339 UTC, or an error when it
// does not parse.
func normalizePublishedAt(s *string) (*string, error) {
	if s == nil {
		return nil, nil
	}
	t, err := time.Parse(time.RFC3339, *s)
	if err != nil {
		return nil, err
	}
	out := t.UTC().Format(time.RFC3339)
	return &out, nil
}

// ValidPublishedAt reports whether s is nil or an RFC3339 time.
func ValidPublishedAt(s *string) bool {
	_, err := normalizePublishedAt(s)
	return err == nil
}

// CatalogProduct is a product's full variant list.
type CatalogProduct struct {
	ProductID int64            `json:"product_id"`
	Variants  []CatalogVariant `json:"variants"`
	// Booking is set for bookable (appointment) products.
	Booking *CatalogBooking `json:"booking,omitempty"`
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
		pub, err := normalizePublishedAt(v.PublishedAt)
		if err != nil {
			return err
		}
		// INSERT OR REPLACE: a variant id is global, so if it was listed under
		// another product before, it moves here.
		if _, err := tx.ExecContext(ctx, `INSERT OR REPLACE INTO catalog_variants
			(variant_id, product_id, sku, titles, price_minor, sale_price_minor, vat_rate_bp, enabled, published_at, updated_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			v.VariantID, p.ProductID, v.SKU, string(titles), v.PriceMinor, v.SalePriceMinor,
			v.VATRateBP, v.Enabled, pub, at); err != nil {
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
	if err := replaceBooking(ctx, tx, p); err != nil {
		return err
	}
	return tx.Commit()
}

// DeleteProduct removes the product's variants and booking settings from the
// catalog.
func (s *Store) DeleteProduct(ctx context.Context, productID int64) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `DELETE FROM catalog_variants WHERE product_id = ?`, productID); err != nil {
		return err
	}
	if err := deleteBooking(ctx, tx, productID); err != nil {
		return err
	}
	return tx.Commit()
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
	if _, err := tx.ExecContext(ctx, `DELETE FROM catalog_booking_calendars`); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM catalog_booking`); err != nil {
		return err
	}
	at := now()
	for _, p := range products {
		if err := insertVariants(ctx, tx, p, at); err != nil {
			return err
		}
		if err := replaceBooking(ctx, tx, p); err != nil {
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

// CatalogVariantByID returns a catalog variant, or ErrNotFound.
func (s *Store) CatalogVariantByID(ctx context.Context, id int64) (*CatalogVariant, error) {
	var v CatalogVariant
	var titles string
	err := s.DB.QueryRowContext(ctx, `SELECT variant_id, sku, titles, price_minor, sale_price_minor,
		vat_rate_bp, enabled, published_at FROM catalog_variants WHERE variant_id = ?`, id).
		Scan(&v.VariantID, &v.SKU, &titles, &v.PriceMinor, &v.SalePriceMinor, &v.VATRateBP, &v.Enabled, &v.PublishedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal([]byte(titles), &v.Titles); err != nil {
		return nil, err
	}
	return &v, nil
}
