package db_test

import (
	"path/filepath"
	"testing"

	"folio-commerce/internal/db"
)

func TestOpen_AppliesMigrationsAndSeeds(t *testing.T) {
	path := filepath.Join(t.TempDir(), "c.db")
	d, err := db.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	d.Close()
	d, err = db.Open(path)
	if err != nil {
		t.Fatalf("second open: %v", err)
	}
	defer d.Close()

	var v string
	if err := d.QueryRow(`SELECT value FROM settings WHERE key='next_order_number'`).Scan(&v); err != nil || v != "1001" {
		t.Fatalf("next_order_number = %q, err %v", v, err)
	}
	var n int
	var c string
	if err := d.QueryRow(`SELECT COUNT(*), MIN(countries) FROM shipping_zones`).Scan(&n, &c); err != nil || n != 1 || c != "MK" {
		t.Fatalf("zones = %d %q, err %v", n, c, err)
	}
	var m int
	d.QueryRow(`SELECT COUNT(*) FROM schema_migrations`).Scan(&m)
	if m != 3 {
		t.Fatalf("schema_migrations rows = %d", m)
	}
}
