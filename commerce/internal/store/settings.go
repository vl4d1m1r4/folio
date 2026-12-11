package store

import (
	"context"
	"database/sql"
	"strconv"
)

// ShopSettings are the commerce settings that shape checkout.
type ShopSettings struct {
	Currency          string `json:"currency"`
	ShippingVATRateBP int    `json:"shipping_vat_rate_bp"`
	CODEnabled        bool   `json:"cod_enabled"`
}

// PaymentMethodCOD is cash on delivery, the only method in this stage.
const PaymentMethodCOD = "cod"

// PaymentMethods lists the enabled payment methods; empty (never nil) means
// the shop is closed.
func (s ShopSettings) PaymentMethods() []string {
	m := []string{}
	if s.CODEnabled {
		m = append(m, PaymentMethodCOD)
	}
	return m
}

// Settings reads the shop settings, falling back to the seeded defaults for
// missing keys.
func (s *Store) Settings(ctx context.Context) (ShopSettings, error) {
	return readSettings(ctx, s.DB)
}

type rowsQueryer interface {
	queryer
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
}

func readSettings(ctx context.Context, q rowsQueryer) (ShopSettings, error) {
	out := ShopSettings{Currency: "MKD", ShippingVATRateBP: 1800, CODEnabled: true}
	rows, err := q.QueryContext(ctx, `SELECT key, value FROM settings
		WHERE key IN ('currency', 'shipping_vat_rate_bp', 'cod_enabled')`)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err != nil {
			return out, err
		}
		switch k {
		case "currency":
			if v != "" {
				out.Currency = v
			}
		case "shipping_vat_rate_bp":
			if n, err := strconv.Atoi(v); err == nil && n >= 0 {
				out.ShippingVATRateBP = n
			}
		case "cod_enabled":
			out.CODEnabled = v == "true"
		}
	}
	return out, rows.Err()
}

// UpdateSettings writes the shipping VAT rate and the COD switch. The
// currency is not written here: it follows the catalog.
func (s *Store) UpdateSettings(ctx context.Context, shippingVATRateBP int, codEnabled bool) (ShopSettings, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return ShopSettings{}, err
	}
	defer tx.Rollback()
	for k, v := range map[string]string{
		"shipping_vat_rate_bp": strconv.Itoa(shippingVATRateBP),
		"cod_enabled":          strconv.FormatBool(codEnabled),
	} {
		if _, err := tx.ExecContext(ctx, `INSERT INTO settings (key, value) VALUES (?, ?)
			ON CONFLICT(key) DO UPDATE SET value = excluded.value`, k, v); err != nil {
			return ShopSettings{}, err
		}
	}
	out, err := readSettings(ctx, tx)
	if err != nil {
		return ShopSettings{}, err
	}
	return out, tx.Commit()
}
