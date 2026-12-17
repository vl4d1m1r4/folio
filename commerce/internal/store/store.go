// Package store holds commerce's database access.
package store

import (
	"database/sql"

	"folio-commerce/internal/payments"
)

type Store struct {
	DB *sql.DB
	// Cipher encrypts the stored payment credentials.
	Cipher payments.Cipher
	// MockAllowed lets the card provider run in mock mode
	// (COMMERCE_PAYMENT_MOCK=true).
	MockAllowed bool
	// PublicURL is the shop's public base URL (COMMERCE_PUBLIC_URL), where
	// the bank sends buyers and pushes back. Live card payments need an
	// https address the bank can reach.
	PublicURL string
}

func New(db *sql.DB) *Store { return &Store{DB: db} }
