package services

import (
	"context"
	"reflect"
	"strconv"
	"testing"
	"time"

	"folio/internal/changes"
	"folio/internal/models"
)

func articleWith(slug string) models.Article {
	return models.Article{CoverImagePath: "/uploads/a.webp", Translations: []models.ArticleTranslation{
		{LangCode: "en", Slug: slug, Title: "Title", Body: "<p>Body</p>"},
		{LangCode: "mk", Slug: slug + "-mk", Title: "Наслов"},
	}}
}

func TestArticleRestoreDeleted(t *testing.T) {
	c, repo := newTestCore(t)
	ctx := context.Background()
	pub := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	a := articleWith("hello")
	a.PublishedAt = &pub
	a.IsFeatured = true
	id, err := repo.CreateArticle(ctx, a)
	if err != nil {
		t.Fatal(err)
	}
	orig, _ := repo.GetArticleByID(ctx, id)

	repo.CreateChangeSet(ctx, models.ChangeSet{ID: "cs_a", Label: "l", Owner: "pat:1"})
	if _, err := c.DeleteArticle(agentCtx("cs_a"), id); err != nil {
		t.Fatal(err)
	}
	if got, _ := repo.GetArticleByID(ctx, id); got != nil {
		t.Fatal("article not deleted")
	}
	ents, _ := repo.ListChangeEntities(ctx, "cs_a")
	if len(ents) != 1 || !ents[0].BeforeExists || ents[0].AfterHash != "absent" {
		t.Fatalf("entities: %+v", ents)
	}

	kind := c.entities[changes.Article]
	if _, err := kind.restore(ctx, repo, ents[0].Key, ents[0].Before, true); err != nil {
		t.Fatalf("restore: %v", err)
	}
	got, _ := repo.GetArticleByID(ctx, id)
	if got == nil || got.ID != id {
		t.Fatalf("restored: %+v", got)
	}
	if !reflect.DeepEqual(got.Translations, orig.Translations) {
		t.Fatalf("translations %+v, want %+v", got.Translations, orig.Translations)
	}
	if !got.IsFeatured || got.CoverImagePath != orig.CoverImagePath || got.PublishedAt == nil || !got.PublishedAt.Equal(pub) {
		t.Fatalf("fields: %+v", got)
	}
	state, _, _ := kind.state(ctx, repo, strconv.FormatInt(id, 10))
	if changes.Hash(state, true) != changes.Hash(ents[0].Before, true) {
		t.Fatalf("state %s, want %s", state, ents[0].Before)
	}
}

func TestArticleWritesKeepRESTRules(t *testing.T) {
	c, repo := newTestCore(t)
	ctx := context.Background()
	if _, _, err := c.CreateArticle(adminCtx(), models.Article{}); err == nil {
		t.Fatal("no translations accepted")
	}
	_, _, err := c.CreateArticle(adminCtx(), articleWith("index"))
	if se := wantStatus(t, err, 422); se.Message != `slug "index" is reserved for the listing page` {
		t.Fatalf("message %q", se.Message)
	}
	a, _, err := c.CreateArticle(adminCtx(), articleWith("hello"))
	if err != nil {
		t.Fatal(err)
	}
	_, _, err = c.CreateArticle(adminCtx(), articleWith("hello"))
	if se := wantStatus(t, err, 409); se.Message != `slug "hello" already used in language "en"` {
		t.Fatalf("message %q", se.Message)
	}

	stored, _ := repo.GetArticleByID(ctx, a.ID)
	known := stored.UpdatedAt.UTC().Format("2006-01-02 15:04:05")
	now := time.Now().UTC().Truncate(time.Second)
	got, _, err := c.SetArticlePublished(adminCtx(), a.ID, &now, known)
	if err != nil || got.PublishedAt == nil {
		t.Fatalf("publish: %+v %v", got, err)
	}
	_, _, err = c.SetArticlePublished(adminCtx(), a.ID, nil, "2000-01-01 00:00:00")
	wantStatus(t, err, 409)
	_, _, err = c.SetArticlePublished(adminCtx(), a.ID+50, nil, known)
	wantStatus(t, err, 404)

	got.Translations[0].Title = "New"
	upd, _, err := c.UpdateArticle(adminCtx(), *got, got.UpdatedAt.UTC().Format("2006-01-02 15:04:05"))
	if err != nil || upd.Translations[0].Title != "New" {
		t.Fatalf("update: %+v %v", upd, err)
	}
}
