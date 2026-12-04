package models_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"folio/internal/models"
)

const stampLayout = "2006-01-02 15:04:05"

func stampOf(a *models.Article) string { return a.UpdatedAt.UTC().Format(stampLayout) }

func timePtr(t time.Time) *time.Time { return &t }

// createArticle inserts an article with one "en" translation and returns it reloaded.
func createArticle(t *testing.T, repo *models.Repository, publishedAt *time.Time) *models.Article {
	t.Helper()
	ctx := context.Background()
	id, err := repo.CreateArticle(ctx, models.Article{
		CoverImagePath: "cover.webp",
		PublishedAt:    publishedAt,
		Translations: []models.ArticleTranslation{
			{LangCode: "en", Slug: "post", Title: "Title", Excerpt: "Excerpt", Body: "<p>Body</p>", Tag: "news"},
		},
	})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	return reload(t, repo, id)
}

func reload(t *testing.T, repo *models.Repository, id int64) *models.Article {
	t.Helper()
	a, err := repo.GetArticleByID(context.Background(), id)
	if err != nil || a == nil {
		t.Fatalf("load: %v", err)
	}
	return a
}

// save applies mutate to a copy of a and writes it with a's concurrency stamp.
func save(t *testing.T, repo *models.Repository, a *models.Article, mutate func(*models.Article)) *models.Article {
	t.Helper()
	next := *a
	next.Translations = append([]models.ArticleTranslation(nil), a.Translations...)
	mutate(&next)
	if err := repo.UpdateArticle(context.Background(), next, stampOf(a)); err != nil {
		t.Fatalf("update: %v", err)
	}
	// Let CURRENT_TIMESTAMP advance so the next stamp differs.
	time.Sleep(1100 * time.Millisecond)
	return reload(t, repo, a.ID)
}

var past = time.Date(2019, 3, 14, 9, 30, 0, 0, time.UTC)

func TestContentUpdated_LiveBodyEdit(t *testing.T) {
	repo := models.NewRepository(openTestDB(t))
	a := createArticle(t, repo, timePtr(past))
	got := save(t, repo, a, func(n *models.Article) { n.Translations[0].Body = "<p>Fixed</p>" })
	if got.ContentUpdatedAt == nil {
		t.Fatal("want content_updated_at set after live body edit")
	}
}

func TestContentUpdated_LiveFeaturedOnly(t *testing.T) {
	repo := models.NewRepository(openTestDB(t))
	a := createArticle(t, repo, timePtr(past))
	got := save(t, repo, a, func(n *models.Article) {
		n.IsFeatured = true
		n.Translations[0].Tag = "other"
		n.Translations[0].Slug = "post-2"
		n.Translations[0].MetaTitle = "Meta"
		n.Translations[0].MetaDescription = "Desc"
	})
	if got.ContentUpdatedAt != nil {
		t.Fatalf("want nil, got %v", got.ContentUpdatedAt)
	}
}

func TestContentUpdated_DraftEdit(t *testing.T) {
	repo := models.NewRepository(openTestDB(t))
	a := createArticle(t, repo, nil)
	got := save(t, repo, a, func(n *models.Article) { n.Translations[0].Body = "<p>Draft edit</p>" })
	if got.ContentUpdatedAt != nil {
		t.Fatalf("want nil, got %v", got.ContentUpdatedAt)
	}
}

func TestContentUpdated_PublishSave(t *testing.T) {
	repo := models.NewRepository(openTestDB(t))
	a := createArticle(t, repo, nil)
	got := save(t, repo, a, func(n *models.Article) {
		n.PublishedAt = timePtr(past)
		n.Translations[0].Body = "<p>Edited while publishing</p>"
	})
	if got.ContentUpdatedAt != nil {
		t.Fatalf("want nil, got %v", got.ContentUpdatedAt)
	}
}

func TestContentUpdated_BackdatedCreate(t *testing.T) {
	repo := models.NewRepository(openTestDB(t))
	a := createArticle(t, repo, timePtr(past))
	if a.ContentUpdatedAt != nil {
		t.Fatalf("want nil, got %v", a.ContentUpdatedAt)
	}
}

func TestContentUpdated_ScheduledEdit(t *testing.T) {
	repo := models.NewRepository(openTestDB(t))
	a := createArticle(t, repo, timePtr(time.Now().Add(48*time.Hour)))
	got := save(t, repo, a, func(n *models.Article) { n.Translations[0].Body = "<p>Scheduled edit</p>" })
	if got.ContentUpdatedAt != nil {
		t.Fatalf("want nil, got %v", got.ContentUpdatedAt)
	}
}

func TestContentUpdated_NewTranslation(t *testing.T) {
	repo := models.NewRepository(openTestDB(t))
	a := createArticle(t, repo, timePtr(past))
	got := save(t, repo, a, func(n *models.Article) {
		n.Translations = append(n.Translations, models.ArticleTranslation{
			LangCode: "de", Slug: "post", Title: "Titel", Body: "<p>Text</p>",
		})
	})
	if got.ContentUpdatedAt == nil {
		t.Fatal("want content_updated_at set after adding a translation")
	}
}

func TestContentUpdated_CoverChange(t *testing.T) {
	repo := models.NewRepository(openTestDB(t))
	a := createArticle(t, repo, timePtr(past))
	got := save(t, repo, a, func(n *models.Article) { n.CoverImagePath = "new.webp" })
	if got.ContentUpdatedAt == nil {
		t.Fatal("want content_updated_at set after cover change")
	}
}

func TestContentUpdated_RepublishClears(t *testing.T) {
	repo := models.NewRepository(openTestDB(t))
	a := createArticle(t, repo, timePtr(past))
	a = save(t, repo, a, func(n *models.Article) { n.Translations[0].Body = "<p>Edit</p>" })
	if a.ContentUpdatedAt == nil {
		t.Fatal("setup: want content_updated_at set")
	}
	a = save(t, repo, a, func(n *models.Article) { n.PublishedAt = nil })
	a = save(t, repo, a, func(n *models.Article) { n.PublishedAt = timePtr(time.Now().Add(-time.Minute)) })
	if a.ContentUpdatedAt != nil {
		t.Fatalf("want nil after republish, got %v", a.ContentUpdatedAt)
	}
}

// ── SetArticlePublishedAt (publish-only toggle) ───────────────────────────────

func TestSetArticlePublishedAt_KeepsFields(t *testing.T) {
	repo := models.NewRepository(openTestDB(t))
	a := createArticle(t, repo, nil)
	a = save(t, repo, a, func(n *models.Article) { n.IsFeatured = true })

	if err := repo.SetArticlePublishedAt(context.Background(), a.ID, timePtr(past), stampOf(a)); err != nil {
		t.Fatalf("set published: %v", err)
	}
	got := reload(t, repo, a.ID)
	if got.PublishedAt == nil || !got.PublishedAt.Equal(past) {
		t.Errorf("published_at = %v, want %v", got.PublishedAt, past)
	}
	if !got.IsFeatured || got.CoverImagePath != "cover.webp" {
		t.Errorf("featured/cover changed: %v %q", got.IsFeatured, got.CoverImagePath)
	}
	if len(got.Translations) != 1 || got.Translations[0].Body != "<p>Body</p>" {
		t.Errorf("translations changed: %+v", got.Translations)
	}
}

func TestSetArticlePublishedAt_Stale(t *testing.T) {
	repo := models.NewRepository(openTestDB(t))
	a := createArticle(t, repo, nil)
	err := repo.SetArticlePublishedAt(context.Background(), a.ID, timePtr(past), "2000-01-01 00:00:00")
	if !errors.Is(err, models.ErrStaleWrite) {
		t.Fatalf("want ErrStaleWrite, got %v", err)
	}
}

func TestSetArticlePublishedAt_RepublishClears(t *testing.T) {
	repo := models.NewRepository(openTestDB(t))
	ctx := context.Background()
	a := createArticle(t, repo, timePtr(past))
	a = save(t, repo, a, func(n *models.Article) { n.Translations[0].Body = "<p>Edit</p>" })
	if a.ContentUpdatedAt == nil {
		t.Fatal("setup: want content_updated_at set")
	}
	if err := repo.SetArticlePublishedAt(ctx, a.ID, nil, stampOf(a)); err != nil {
		t.Fatalf("unpublish: %v", err)
	}
	time.Sleep(1100 * time.Millisecond)
	a = reload(t, repo, a.ID)
	if a.ContentUpdatedAt == nil {
		t.Fatal("unpublish should keep content_updated_at until it goes live again")
	}
	if err := repo.SetArticlePublishedAt(ctx, a.ID, timePtr(past), stampOf(a)); err != nil {
		t.Fatalf("republish: %v", err)
	}
	if got := reload(t, repo, a.ID); got.ContentUpdatedAt != nil {
		t.Fatalf("want nil after republish, got %v", got.ContentUpdatedAt)
	}
}
