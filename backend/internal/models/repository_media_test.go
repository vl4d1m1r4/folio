package models_test

import (
	"context"
	"testing"
	"time"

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

func createPublishedArticle(t *testing.T, repo *models.Repository, slug, cover string) {
	t.Helper()
	published := time.Now().Add(-time.Hour).UTC()
	_, err := repo.CreateArticle(context.Background(), models.Article{
		CoverImagePath: cover,
		PublishedAt:    &published,
		Translations: []models.ArticleTranslation{
			{LangCode: "en", Slug: slug, Title: "T", Excerpt: "x", Body: "y"},
		},
	})
	if err != nil {
		t.Fatalf("create article: %v", err)
	}
}

func TestPublishedArticle_CoverImageJoined(t *testing.T) {
	ctx := context.Background()
	repo := models.NewRepository(openTestDB(t))
	if _, err := repo.CreateMediaFile(ctx, models.MediaFile{
		Filename: "x.webp", OriginalName: "x.png", MimeType: "image/webp", SizeBytes: 1,
		Width: 1920, Height: 1080, ThumbFilename: "x-thumb.webp", OGFilename: "x-og.jpg",
	}); err != nil {
		t.Fatal(err)
	}
	createPublishedArticle(t, repo, "with-cover", "x.webp")
	want := models.CoverImage{Src: "x.webp", Thumb: "x-thumb.webp", OG: "x-og.jpg", Width: 1920, Height: 1080}

	a, err := repo.GetPublishedArticleBySlug(ctx, "with-cover", "en")
	if err != nil || a == nil {
		t.Fatalf("get: %v %v", a, err)
	}
	if a.CoverImage != want {
		t.Fatalf("by slug cover = %+v, want %+v", a.CoverImage, want)
	}
	// Migrations seed example articles, so look ours up by slug.
	list, _, err := repo.ListPublishedArticles(ctx, "en", "", 50, 0)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	found := false
	for _, item := range list {
		if item.Slug == "with-cover" {
			found = true
			if item.CoverImage != want {
				t.Fatalf("list cover = %+v, want %+v", item.CoverImage, want)
			}
		}
	}
	if !found {
		t.Fatal("article missing from list")
	}
}

func TestPublishedArticle_CoverImageNoMediaRow(t *testing.T) {
	ctx := context.Background()
	repo := models.NewRepository(openTestDB(t))
	createPublishedArticle(t, repo, "orphan-cover", "gone.png")

	a, err := repo.GetPublishedArticleBySlug(ctx, "orphan-cover", "en")
	if err != nil || a == nil {
		t.Fatalf("get: %v %v", a, err)
	}
	if a.CoverImage != (models.CoverImage{Src: "gone.png"}) {
		t.Fatalf("cover = %+v, want src only", a.CoverImage)
	}
	if a.CoverImagePath != "gone.png" {
		t.Fatalf("cover_image_path = %q", a.CoverImagePath)
	}
}
