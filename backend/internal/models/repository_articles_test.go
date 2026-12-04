package models_test

import (
	"context"
	"testing"
	"time"

	"folio/internal/models"
)

// The public list is ordered by publish date, not by when the row was created,
// so backdated or bulk-imported articles appear in reading order.
func TestListPublishedArticles_OrdersByPublishedAt(t *testing.T) {
	repo := models.NewRepository(openTestDB(t))
	ctx := context.Background()

	create := func(slug string, publishedAt time.Time) {
		t.Helper()
		_, err := repo.CreateArticle(ctx, models.Article{
			PublishedAt: &publishedAt,
			Translations: []models.ArticleTranslation{
				{LangCode: "en", Slug: slug, Title: slug},
			},
		})
		if err != nil {
			t.Fatalf("create %s: %v", slug, err)
		}
	}

	now := time.Now().UTC()
	create("newer", now.Add(-24*time.Hour))
	// Sleep so created_at differs and the older post is the most recently created.
	time.Sleep(1100 * time.Millisecond)
	create("older", now.Add(-72*time.Hour))

	items, _, err := repo.ListPublishedArticles(ctx, "en", "", 100, 0)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	// The initial migration seeds sample articles; only compare ours.
	var got []string
	for _, it := range items {
		if it.Slug == "newer" || it.Slug == "older" {
			got = append(got, it.Slug)
		}
	}
	if len(got) != 2 || got[0] != "newer" || got[1] != "older" {
		t.Errorf("want [newer older], got %v", got)
	}
}
