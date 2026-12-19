package handlers

import (
	"context"
	"net/http"
	"strconv"
	"testing"

	"folio/internal/config"
	"folio/internal/db"
	"folio/internal/models"
)

func newReservedSlugRepo(t *testing.T) *models.Repository {
	t.Helper()
	database, err := db.Open(":memory:")
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { database.Close() })
	return models.NewRepository(database)
}

func pageWithSlug(slug string) models.Page {
	return models.Page{Translations: []models.PageTranslation{
		{LangCode: "en", Slug: slug, Title: "Page"},
	}}
}

// A custom page must not take the address of a built-in page: both would
// write /<lang>/<slug>/index.html and the site build would fail.
func TestCreatePage_RejectsBuiltInSlugs(t *testing.T) {
	h := NewPagesHandler(newReservedSlugRepo(t), &config.Config{})
	for _, slug := range []string{"articles", "contact", "unsubscribe", "products", "Products", "/products/", "search"} {
		rec := call(t, h.CreatePage, http.MethodPost, "/", pageWithSlug(slug), nil)
		if rec.Code != http.StatusUnprocessableEntity {
			t.Fatalf("slug %q: got %d, want 422", slug, rec.Code)
		}
		if got := errMsg(t, rec); got != `slug "`+slug+`" is reserved for a built-in page` {
			t.Fatalf("slug %q: message %q", slug, got)
		}
	}
}

func TestUpdatePage_RejectsBuiltInSlug(t *testing.T) {
	repo := newReservedSlugRepo(t)
	h := NewPagesHandler(repo, &config.Config{})
	id, err := repo.CreatePage(context.Background(), pageWithSlug("shop"))
	if err != nil {
		t.Fatal(err)
	}
	p, err := repo.GetPageByID(context.Background(), id)
	if err != nil || p == nil {
		t.Fatalf("load page: %v", err)
	}
	p.Translations[0].Slug = "products"
	rec := call(t, h.UpdatePage, http.MethodPut, "/", p, map[string]string{"id": strconv.FormatInt(id, 10)})
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("got %d, want 422", rec.Code)
	}
}

// "index" would overwrite the article listing at /<lang>/articles/index.html.
func TestCreateArticle_RejectsIndexSlug(t *testing.T) {
	h := NewAdminHandler(newReservedSlugRepo(t), &config.Config{}, t.TempDir())
	a := models.Article{Translations: []models.ArticleTranslation{{LangCode: "en", Slug: "index", Title: "A"}}}
	rec := call(t, h.CreateArticle, http.MethodPost, "/", a, nil)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("got %d, want 422", rec.Code)
	}
	if got := errMsg(t, rec); got != `slug "index" is reserved for the listing page` {
		t.Fatalf("message %q", got)
	}
}

// "index" would overwrite the product listing at /<lang>/products/index.html.
func TestCreateProduct_RejectsIndexSlug(t *testing.T) {
	h, _ := newProductsTestHandler(t)
	p := validProduct()
	p.Translations[0].Slug = "index"
	rec := call(t, h.CreateProduct, http.MethodPost, "/", p, nil)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("got %d, want 422", rec.Code)
	}
	if got := errMsg(t, rec); got != `slug "index" is reserved for the listing page` {
		t.Fatalf("message %q", got)
	}
}
