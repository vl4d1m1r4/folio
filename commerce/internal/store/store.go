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
}

func New(db *sql.DB) *Store { return &Store{DB: db} }
