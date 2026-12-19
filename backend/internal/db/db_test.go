package db_test

import (
	"context"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"folio/internal/db"
)

// Foreign keys must be enforced on every pooled connection, not only on the
// one that happened to run the PRAGMA when the database was opened.
func TestOpen_ForeignKeysOnEveryConnection(t *testing.T) {
	database, err := db.Open(filepath.Join(t.TempDir(), "fk.db"))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { database.Close() })
	ctx := context.Background()

	// Hold the connection Open() used, so the statements below must run on
	// fresh connections from the pool.
	held, err := database.Conn(ctx)
	if err != nil {
		t.Fatalf("conn: %v", err)
	}
	defer held.Close()

	res, err := database.ExecContext(ctx, `INSERT INTO articles (is_featured, cover_image_path) VALUES (0, '')`)
	if err != nil {
		t.Fatalf("insert article: %v", err)
	}
	id, _ := res.LastInsertId()
	if _, err := database.ExecContext(ctx,
		`INSERT INTO article_translations (article_id, lang_code, slug, title) VALUES (?, 'en', 'fk', 'FK')`, id); err != nil {
		t.Fatalf("insert translation: %v", err)
	}

	if _, err := database.ExecContext(ctx, `DELETE FROM articles WHERE id = ?`, id); err != nil {
		t.Fatalf("delete: %v", err)
	}

	var orphans int
	if err := database.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM article_translations WHERE article_id = ?`, id).Scan(&orphans); err != nil {
		t.Fatalf("count: %v", err)
	}
	if orphans != 0 {
		t.Errorf("ON DELETE CASCADE did not run: %d orphaned translation(s) left", orphans)
	}
}

// Concurrent writers must wait for the write lock instead of failing with
// SQLITE_BUSY: plain writes rely on busy_timeout, and read-then-write
// transactions also need BEGIN IMMEDIATE, because SQLite answers a deferred
// transaction's lock upgrade with SQLITE_BUSY at once, without waiting.
func TestOpen_ConcurrentWritersWaitForTheLock(t *testing.T) {
	database, err := db.Open(filepath.Join(t.TempDir(), "busy.db"))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { database.Close() })
	ctx := context.Background()
	if _, err := database.ExecContext(ctx, `CREATE TABLE busy_probe (n INTEGER)`); err != nil {
		t.Fatalf("create: %v", err)
	}

	const workers = 30
	errs := make(chan error, 2*workers)
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(2)
		go func(i int) { // read, then write, in one transaction
			defer wg.Done()
			tx, err := database.BeginTx(ctx, nil)
			if err != nil {
				errs <- err
				return
			}
			defer tx.Rollback()
			var n int
			if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM busy_probe`).Scan(&n); err != nil {
				errs <- err
				return
			}
			time.Sleep(2 * time.Millisecond)
			if _, err := tx.ExecContext(ctx, `INSERT INTO busy_probe (n) VALUES (?)`, n); err != nil {
				errs <- err
				return
			}
			errs <- tx.Commit()
		}(i)
		go func(i int) { // a plain write
			defer wg.Done()
			_, err := database.ExecContext(ctx, `INSERT INTO busy_probe (n) VALUES (?)`, -i)
			errs <- err
		}(i)
	}
	wg.Wait()
	close(errs)
	failed := 0
	for err := range errs {
		if err != nil {
			failed++
			if failed == 1 {
				t.Errorf("concurrent write failed: %v", err)
			}
		}
	}
	if failed > 0 {
		t.Errorf("%d of %d concurrent writes failed", failed, 2*workers)
	}
}
