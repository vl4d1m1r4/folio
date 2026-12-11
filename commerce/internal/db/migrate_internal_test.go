package db

import (
	"database/sql"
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
