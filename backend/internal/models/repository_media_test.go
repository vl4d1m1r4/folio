package models_test

import (
	"context"
	"testing"

	"folio/internal/models"
)

func TestMediaFile_VariantColumnsRoundTrip(t *testing.T) {
	ctx := context.Background()
	repo := models.NewRepository(openTestDB(t))

	id, err := repo.CreateMediaFile(ctx, models.MediaFile{
		Filename: "a.webp", OriginalName: "a.png", MimeType: "image/webp", SizeBytes: 10,
		Width: 1920, Height: 1080, ThumbFilename: "a-thumb.webp", OGFilename: "a-og.jpg",
	})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	got, err := repo.GetMediaFile(ctx, id)
	if err != nil || got == nil {
		t.Fatalf("get: %v %v", got, err)
	}
	if got.Width != 1920 || got.Height != 1080 || got.ThumbFilename != "a-thumb.webp" || got.OGFilename != "a-og.jpg" {
		t.Fatalf("got %+v", got)
	}
	list, _, err := repo.ListMediaFiles(ctx, 10, 0)
	if err != nil || len(list) != 1 || list[0].ThumbFilename != "a-thumb.webp" || list[0].Width != 1920 {
		t.Fatalf("list: %+v %v", list, err)
	}
}

func TestUpdateMediaVariants(t *testing.T) {
	ctx := context.Background()
	repo := models.NewRepository(openTestDB(t))

	id, err := repo.CreateMediaFile(ctx, models.MediaFile{
		Filename: "b.png", OriginalName: "b.png", MimeType: "image/png", SizeBytes: 10,
	})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if err := repo.UpdateMediaVariants(ctx, id, 800, 600, "b-thumb.jpg", "b-og.jpg"); err != nil {
		t.Fatalf("update: %v", err)
	}
	got, err := repo.GetMediaFile(ctx, id)
	if err != nil || got == nil {
		t.Fatalf("get: %v %v", got, err)
	}
	if got.Width != 800 || got.Height != 600 || got.ThumbFilename != "b-thumb.jpg" || got.OGFilename != "b-og.jpg" {
		t.Fatalf("got %+v", got)
	}
	all, err := repo.ListAllMediaFiles(ctx)
	if err != nil || len(all) != 1 || all[0].OGFilename != "b-og.jpg" || all[0].Height != 600 {
		t.Fatalf("list all: %+v %v", all, err)
	}
}
