package handlers

import (
	"context"
	"image"
	"os"
	"path/filepath"
	"testing"

	"folio/internal/db"
	"folio/internal/media"
	"folio/internal/models"
)

func noWebPEncoder(image.Image, string, int) error { return media.ErrWebPUnavailable }

func newBackfillRepo(t *testing.T) *models.Repository {
	t.Helper()
	database, err := db.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { database.Close() })
	return models.NewRepository(database)
}

func countingRebuild(calls *int) func() <-chan error {
	return func() <-chan error {
		*calls++
		ch := make(chan error, 1)
		ch <- nil
		return ch
	}
}

func TestBackfillAndRebuild_RebuildsWhenImagesProcessed(t *testing.T) {
	ctx := context.Background()
	repo := newBackfillRepo(t)
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "old.png"), pngData(t, 800, 400), 0644); err != nil {
		t.Fatal(err)
	}
	id, err := repo.CreateMediaFile(ctx, models.MediaFile{Filename: "old.png", OriginalName: "old.png", MimeType: "image/png", SizeBytes: 1})
	if err != nil {
		t.Fatal(err)
	}

	rebuilds := 0
	processed := backfillAndRebuild(ctx, repo, dir, noWebPEncoder, countingRebuild(&rebuilds))

	if processed != 1 || rebuilds != 1 {
		t.Fatalf("processed=%d rebuilds=%d, want 1 and 1", processed, rebuilds)
	}
	mf, _ := repo.GetMediaFile(ctx, id)
	if mf.ThumbFilename == "" || mf.OGFilename == "" {
		t.Fatalf("row not backfilled: %+v", mf)
	}
}

func TestBackfillAndRebuild_NoRebuildWhenNothingToDo(t *testing.T) {
	repo := newBackfillRepo(t)
	rebuilds := 0
	processed := backfillAndRebuild(context.Background(), repo, t.TempDir(), noWebPEncoder, countingRebuild(&rebuilds))
	if processed != 0 || rebuilds != 0 {
		t.Fatalf("processed=%d rebuilds=%d, want 0 and 0", processed, rebuilds)
	}
}
