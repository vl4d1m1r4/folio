package media_test

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/gif"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"testing"

	"folio/internal/db"
	"folio/internal/media"
	"folio/internal/models"
)

func newRepo(t *testing.T) *models.Repository {
	t.Helper()
	database, err := db.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { database.Close() })
	return models.NewRepository(database)
}

func addMedia(t *testing.T, repo *models.Repository, dir, name, mime string, data []byte) int64 {
	t.Helper()
	if data != nil {
		if err := os.WriteFile(filepath.Join(dir, name), data, 0644); err != nil {
			t.Fatal(err)
		}
	}
	id, err := repo.CreateMediaFile(context.Background(), models.MediaFile{
		Filename: name, OriginalName: name, MimeType: mime, SizeBytes: int64(len(data)),
	})
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func pngBytes(t *testing.T, w, h int) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewNRGBA(image.Rect(0, 0, w, h))); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func gifBytes(t *testing.T, w, h int) []byte {
	t.Helper()
	var buf bytes.Buffer
	img := image.NewPaletted(image.Rect(0, 0, w, h), color.Palette{color.Black, color.White})
	if err := gif.Encode(&buf, img, nil); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func noWebP(image.Image, string, int) error { return media.ErrWebPUnavailable }

func TestBackfill_ProcessesAndIsIdempotent(t *testing.T) {
	ctx := context.Background()
	repo := newRepo(t)
	dir := t.TempDir()
	pngID := addMedia(t, repo, dir, "a.png", "image/png", pngBytes(t, 1000, 500))
	gifID := addMedia(t, repo, dir, "b.gif", "image/gif", gifBytes(t, 40, 30))
	addMedia(t, repo, dir, "c.txt", "text/plain; charset=utf-8", []byte("notes"))

	processed, failed, err := media.Backfill(ctx, repo, dir, noWebP, io.Discard)
	if err != nil || processed != 2 || failed != 0 {
		t.Fatalf("first run = (%d, %d, %v), want (2, 0, nil)", processed, failed, err)
	}
	p, _ := repo.GetMediaFile(ctx, pngID)
	if p.Width != 1000 || p.ThumbFilename != "a-thumb.jpg" || p.OGFilename != "a-og.jpg" {
		t.Fatalf("png row = %+v", p)
	}
	g, _ := repo.GetMediaFile(ctx, gifID)
	if g.Width != 40 || g.Height != 30 {
		t.Fatalf("gif row = %+v", g)
	}

	processed, failed, err = media.Backfill(ctx, repo, dir, noWebP, io.Discard)
	if err != nil || processed != 0 || failed != 0 {
		t.Fatalf("second run = (%d, %d, %v), want (0, 0, nil)", processed, failed, err)
	}
}

func TestBackfill_MissingMainFileCountsAsFailed(t *testing.T) {
	repo := newRepo(t)
	dir := t.TempDir()
	addMedia(t, repo, dir, "gone.png", "image/png", nil)

	processed, failed, err := media.Backfill(context.Background(), repo, dir, noWebP, io.Discard)
	if err != nil || processed != 0 || failed != 1 {
		t.Fatalf("run = (%d, %d, %v), want (0, 1, nil)", processed, failed, err)
	}
}

func TestBackfill_SniffsRowsWithGenericMimeType(t *testing.T) {
	ctx := context.Background()
	repo := newRepo(t)
	dir := t.TempDir()
	// Pre-PR-5 uploads stored the client's Content-Type, e.g. octet-stream.
	id := addMedia(t, repo, dir, "legacy.png", "application/octet-stream", pngBytes(t, 800, 400))

	processed, failed, err := media.Backfill(ctx, repo, dir, noWebP, io.Discard)
	if err != nil || processed != 1 || failed != 0 {
		t.Fatalf("run = (%d, %d, %v), want (1, 0, nil)", processed, failed, err)
	}
	mf, _ := repo.GetMediaFile(ctx, id)
	if mf.Width != 800 || mf.ThumbFilename == "" || mf.OGFilename == "" {
		t.Fatalf("row = %+v, want variants", mf)
	}
}

// SVG and PDF rows (agent or admin uploads) are skipped quietly: no
// variants, no failure.
func TestBackfill_SkipsSVGAndPDF(t *testing.T) {
	ctx := context.Background()
	repo := newRepo(t)
	dir := t.TempDir()
	svg := addMedia(t, repo, dir, "logo.svg", "image/svg+xml", []byte(`<svg xmlns="http://www.w3.org/2000/svg"/>`))
	legacy := addMedia(t, repo, dir, "old.svg", "text/xml; charset=utf-8", []byte(`<?xml version="1.0"?><svg xmlns="http://www.w3.org/2000/svg"/>`))
	pdf := addMedia(t, repo, dir, "menu.pdf", "application/pdf", []byte("%PDF-1.4\n%%EOF\n"))

	processed, failed, err := media.Backfill(ctx, repo, dir, noWebP, io.Discard)
	if err != nil || processed != 0 || failed != 0 {
		t.Fatalf("run = (%d, %d, %v), want (0, 0, nil)", processed, failed, err)
	}
	for _, id := range []int64{svg, legacy, pdf} {
		mf, _ := repo.GetMediaFile(ctx, id)
		if mf.Width != 0 || mf.ThumbFilename != "" || mf.OGFilename != "" {
			t.Fatalf("row = %+v, want untouched", mf)
		}
		res, err := media.Process(dir, mf.Filename, noWebP)
		if err != nil || res != (media.Result{}) {
			t.Fatalf("Process(%s) = %+v, %v", mf.Filename, res, err)
		}
	}
}
