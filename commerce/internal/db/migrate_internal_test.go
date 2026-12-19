package db

import (
	"database/sql"
	"fmt"
	"io/fs"
	"path/filepath"
	"testing"
	"testing/fstest"

	_ "modernc.org/sqlite"
)

// A migration that fails part-way leaves neither its earlier statements nor
// its version record; the migrations before it stay applied.
func TestRunMigrations_FailingMigrationIsAtomic(t *testing.T) {
	d, err := sql.Open("sqlite", "file:"+filepath.Join(t.TempDir(), "m.db")+"?_txlock=immediate")
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	fsys := fstest.MapFS{
		"migrations/001_ok.sql":  {Data: []byte(`CREATE TABLE a (x INTEGER);`)},
		"migrations/002_bad.sql": {Data: []byte(`CREATE TABLE b (x INTEGER); INSERT INTO a VALUES (1); INSERT INTO nope VALUES (1);`)},
	}
	if err := runMigrations(d, fsys); err == nil {
		t.Fatal("want an error from the failing migration")
	}
	var n int
	d.QueryRow(`SELECT COUNT(*) FROM schema_migrations`).Scan(&n)
	if n != 1 {
		t.Fatalf("schema_migrations rows = %d, want 1 (only 001)", n)
	}
	if err := d.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE name = 'b'`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("table b exists after the failed migration (%d, %v)", n, err)
	}
	if err := d.QueryRow(`SELECT COUNT(*) FROM a`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("rows in a = %d (%v), want 0", n, err)
	}

	// Fixed, it applies on the next run.
	fsys["migrations/002_bad.sql"] = &fstest.MapFile{Data: []byte(`CREATE TABLE b (x INTEGER); INSERT INTO a VALUES (1);`)}
	if err := runMigrations(d, fsys); err != nil {
		t.Fatalf("rerun: %v", err)
	}
	d.QueryRow(`SELECT COUNT(*) FROM schema_migrations`).Scan(&n)
	if n != 2 {
		t.Fatalf("schema_migrations rows after rerun = %d, want 2", n)
	}
}

// migrationsUpTo returns the embedded migrations numbered up to last.
func migrationsUpTo(t *testing.T, last string) fstest.MapFS {
	t.Helper()
	entries, err := fs.ReadDir(migrationsFS, "migrations")
	if err != nil {
		t.Fatal(err)
	}
	out := fstest.MapFS{}
	for _, e := range entries {
		if e.Name()[:3] > last {
			continue
		}
		data, err := fs.ReadFile(migrationsFS, "migrations/"+e.Name())
		if err != nil {
			t.Fatal(err)
		}
		out["migrations/"+e.Name()] = &fstest.MapFile{Data: data}
	}
	return out
}

// 006 rebuilds cart_items with a line id; rows written under 005 keep their
// data and get ids in insertion order.
func TestMigration006_KeepsExistingCartItems(t *testing.T) {
	d, err := sql.Open("sqlite", "file:"+filepath.Join(t.TempDir(), "m.db")+"?_pragma=foreign_keys(1)&_txlock=immediate")
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	if err := runMigrations(d, migrationsUpTo(t, "005")); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Exec(`INSERT INTO carts (id, token_hash, created_at, updated_at) VALUES (5, 'h', 'a', 'b');
		INSERT INTO cart_items (cart_id, variant_id, qty, seen_price_minor, seen_available, added_at) VALUES
			(5, 40, 2, 120000, 1, '2026-12-01T09:00:00Z'),
			(5, 41, 1, 50000, 0, '2026-12-01T09:01:00Z')`); err != nil {
		t.Fatal(err)
	}
	if err := runMigrations(d, migrationsFS); err != nil {
		t.Fatal(err)
	}
	rows, err := d.Query(`SELECT id, cart_id, variant_id, qty, seen_price_minor, seen_available, added_at, appointment_id
		FROM cart_items ORDER BY id`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var got []string
	for rows.Next() {
		var id, cart, variant, qty, price, avail int64
		var added string
		var appt sql.NullInt64
		if err := rows.Scan(&id, &cart, &variant, &qty, &price, &avail, &added, &appt); err != nil {
			t.Fatal(err)
		}
		got = append(got, fmt.Sprintf("%d %d %d %d %d %d %s %v", id, cart, variant, qty, price, avail, added, appt.Valid))
	}
	want := []string{
		"1 5 40 2 120000 1 2026-12-01T09:00:00Z false",
		"2 5 41 1 50000 0 2026-12-01T09:01:00Z false",
	}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("rows = %q, want %q", got, want)
	}
	// Ordinary lines stay unique per variant; the cart cascade still works.
	if _, err := d.Exec(`INSERT INTO cart_items (cart_id, variant_id, qty, seen_price_minor, seen_available)
		VALUES (5, 40, 1, 1, 1)`); err == nil {
		t.Fatal("duplicate ordinary line accepted")
	}
	if _, err := d.Exec(`DELETE FROM carts WHERE id = 5`); err != nil {
		t.Fatal(err)
	}
	var n int
	d.QueryRow(`SELECT COUNT(*) FROM cart_items`).Scan(&n)
	if n != 0 {
		t.Fatalf("cascade left %d items", n)
	}
	if _, err := d.Exec(`SELECT appointment_id FROM order_lines`); err != nil {
		t.Fatalf("order_lines.appointment_id: %v", err)
	}
}
