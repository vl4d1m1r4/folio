package store

import (
	"context"
	"database/sql"
	"slices"
	"strconv"
)

// ShopSettings are the commerce settings that shape checkout.
type ShopSettings struct {
	Currency          string `json:"currency"`
	ShippingVATRateBP int    `json:"shipping_vat_rate_bp"`
	CODEnabled        bool   `json:"cod_enabled"`
	// BankTransferEnabled: the buyer pays by bank transfer after ordering.
	BankTransferEnabled bool `json:"bank_transfer_enabled"`
	// CardEnabled: the owner switched card payment on. CardReady (computed on
	// read) says it is also fully configured; only then is it offered.
	CardEnabled bool `json:"card_enabled"`
	CardReady   bool `json:"card_ready"`
}

// Payment methods: cash on delivery, and bank transfer (paid after the order
// is placed; an admin marks it paid).
const (
	PaymentMethodCOD          = "cod"
	PaymentMethodBankTransfer = "bank_transfer"
	PaymentMethodCard         = "card"
)

// PaymentMethods lists the enabled payment methods, "cod" first; empty
// (never nil) means the shop is closed.
func (s ShopSettings) PaymentMethods() []string {
	m := []string{}
	if s.CODEnabled {
		m = append(m, PaymentMethodCOD)
	}
	if s.BankTransferEnabled {
		m = append(m, PaymentMethodBankTransfer)
	}
	if s.CardEnabled && s.CardReady {
		m = append(m, PaymentMethodCard)
	}
	return m
}

// MethodsFor lists the enabled payment methods usable for a cart: cash on
// delivery is never offered when the cart has a booking line.
func (s ShopSettings) MethodsFor(hasBooking bool) []string {
	m := s.PaymentMethods()
	if hasBooking {
		m = slices.DeleteFunc(m, func(v string) bool { return v == PaymentMethodCOD })
	}
	return m
}

// Settings reads the shop settings, falling back to the seeded defaults for
// missing keys.
func (s *Store) Settings(ctx context.Context) (ShopSettings, error) {
	return s.readSettings(ctx, s.DB)
}

type rowsQueryer interface {
	queryer
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
}

func (s *Store) readSettings(ctx context.Context, q rowsQueryer) (ShopSettings, error) {
	out := ShopSettings{Currency: "MKD", ShippingVATRateBP: 1800, CODEnabled: true}
	rows, err := q.QueryContext(ctx, `SELECT key, value FROM settings
		WHERE key IN ('currency', 'shipping_vat_rate_bp', 'cod_enabled', 'bank_transfer_enabled', 'card_enabled')`)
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
		case "bank_transfer_enabled":
			out.BankTransferEnabled = v == "true"
		case "card_enabled":
			out.CardEnabled = v == "true"
		}
	}
	if err := rows.Err(); err != nil {
		return out, err
	}
	rows.Close()
	if out.CardEnabled {
		cfg, err := s.cardConfig(ctx, q, out.Currency)
		if err != nil {
			return out, err
		}
		out.CardReady = cfg.Ready
	}
	return out, nil
}

// UpdateSettings writes the shipping VAT rate and the payment method
// switches. The currency is not written here: it follows the catalog.
func (s *Store) UpdateSettings(ctx context.Context, shippingVATRateBP int, codEnabled, bankTransferEnabled bool) (ShopSettings, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return ShopSettings{}, err
	}
	defer tx.Rollback()
	for k, v := range map[string]string{
		"shipping_vat_rate_bp":  strconv.Itoa(shippingVATRateBP),
		"cod_enabled":           strconv.FormatBool(codEnabled),
		"bank_transfer_enabled": strconv.FormatBool(bankTransferEnabled),
	} {
		if _, err := tx.ExecContext(ctx, `INSERT INTO settings (key, value) VALUES (?, ?)
			ON CONFLICT(key) DO UPDATE SET value = excluded.value`, k, v); err != nil {
			return ShopSettings{}, err
		}
	}
	out, err := s.readSettings(ctx, tx)
	if err != nil {
		return ShopSettings{}, err
	}
	return out, tx.Commit()
}
