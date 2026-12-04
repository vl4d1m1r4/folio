package db_test

import (
	"context"
	"path/filepath"
	"testing"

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
