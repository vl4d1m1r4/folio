package handlers

import (
	"bytes"
	"context"
	"encoding/json"
	"log"
	"net/http"
	"os"
	"strconv"
	"strings"
	"testing"

	"folio/internal/config"
	"folio/internal/models"
)

func pageWithSections(slug, sections string) models.Page {
	return models.Page{Translations: []models.PageTranslation{
		{LangCode: "en", Slug: slug, Title: "Page", Sections: json.RawMessage(sections)},
	}}
}

func TestCreatePageRejectsUnknownBlockType(t *testing.T) {
	h := NewPagesHandler(newReservedSlugRepo(t), &config.Config{})
	rec := call(t, h.CreatePage, http.MethodPost, "/",
		pageWithSections("about", `[{"id":"x-1","type":"nope","visible":true,"order":0,"config":{}}]`), nil)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("got %d, want 422: %s", rec.Code, rec.Body)
	}
	if !strings.Contains(errMsg(t, rec), "sections[0].type") {
		t.Fatalf("message %q", errMsg(t, rec))
	}
}

func TestUpdatePageToleratesUnknownConfigKey(t *testing.T) {
	t.Setenv("SITE_BUILD_SCRIPT", "/nonexistent/build.sh")
	repo := newReservedSlugRepo(t)
	h := NewPagesHandler(repo, &config.Config{})
	id, err := repo.CreatePage(context.Background(), pageWithSections("about", `[]`))
	if err != nil {
		t.Fatal(err)
	}
	p, _ := repo.GetPageByID(context.Background(), id)
	p.Translations[0].Sections = json.RawMessage(`[{"id":"text-1","type":"text","visible":true,"order":0,
		"config":{"tag":"p","content":"Hi","legacyKey":1}}]`)

	var buf bytes.Buffer
	log.SetOutput(&buf)
	defer log.SetOutput(os.Stderr)
	rec := call(t, h.UpdatePage, http.MethodPut, "/", p, map[string]string{"id": strconv.FormatInt(id, 10)})
	if rec.Code != http.StatusOK {
		t.Fatalf("got %d, want 200: %s", rec.Code, rec.Body)
	}
	if !strings.Contains(buf.String(), "[blocks] kept 1 existing issue(s) in page "+strconv.FormatInt(id, 10)+" translations[en].sections; first: translations[en].sections[0].config.legacyKey") {
		t.Fatalf("log %q", buf.String())
	}
	stored, _ := repo.GetPageByID(context.Background(), id)
	if !strings.Contains(string(stored.Translations[0].Sections), "legacyKey") {
		t.Fatalf("unknown key dropped: %s", stored.Translations[0].Sections)
	}
}
