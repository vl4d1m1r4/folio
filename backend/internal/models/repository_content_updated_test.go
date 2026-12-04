package models_test

import (
	"context"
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
