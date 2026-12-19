package mcpserver

import (
	"bytes"
	"context"
	"encoding/base64"
	"image"
	"image/color"
	"image/png"
	"strings"
	"testing"

	"folio/internal/models"
)

func TestMCPListPagesScope(t *testing.T) {
	e := newEnv(t, 0, 0, nil)
	content, _ := e.pat("content")
	design, _ := e.pat("design")
	if !toolNames(t, e.client(content))["list_pages"] {
		t.Error("content token lacks list_pages")
	}
	names := toolNames(t, e.client(design))
	for _, tool := range []string{"list_pages", "create_page", "upload_media", "copy_page_tree"} {
		if names[tool] {
			t.Errorf("design-only token lists %s", tool)
		}
	}
}

func TestUpdatePageMetaOnLegacyPage(t *testing.T) {
	e := newEnv(t, 0, 0, nil)
	ctx := context.Background()
	const legacy = `[{"id":"t1","type":"text","visible":true,"order":0,"config":{"tag":"p","content":"Hi","legacyKey":1}}]`
	id, err := e.repo.CreatePage(ctx, models.Page{Translations: []models.PageTranslation{
		{LangCode: "en", Slug: "about", Title: "About", Sections: []byte(legacy)}}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.db.ExecContext(ctx, `UPDATE pages SET updated_at = datetime('now', '-1 hour') WHERE id = ?`, id); err != nil {
		t.Fatal(err)
	}
	before, _ := e.repo.GetPageByID(ctx, id)

	tok, _ := e.pat("content")
	out := decode[struct {
		ChangeSetID string `json:"change_set_id"`
		Page        struct {
			IsPublished  bool `json:"is_published"`
			Translations []struct {
				Title     string `json:"title"`
				MetaTitle string `json:"meta_title"`
				Slug      string `json:"slug"`
				Blocks    int    `json:"blocks"`
			} `json:"translations"`
		} `json:"page"`
	}](t, call(t, e.client(tok), "update_page_meta", map[string]any{"page_id": id, "is_published": true,
		"translations": []any{map[string]any{"lang": "en", "title": "About us", "meta_title": "About | Site"}}}))
	tr := out.Page.Translations[0]
	if !out.Page.IsPublished || tr.Title != "About us" || tr.MetaTitle != "About | Site" || tr.Slug != "about" || tr.Blocks != 1 {
		t.Fatalf("update_page_meta = %+v", out)
	}
	after, _ := e.repo.GetPageByID(ctx, id)
	if string(after.Translations[0].Sections) != string(before.Translations[0].Sections) {
		t.Fatalf("sections changed: %s", after.Translations[0].Sections)
	}
	// updated_at moved on, so an admin editor opened before gets a 409.
	if !after.UpdatedAt.After(before.UpdatedAt) {
		t.Fatalf("updated_at %v not after %v", after.UpdatedAt, before.UpdatedAt)
	}
}

func TestReservedSlugRejected(t *testing.T) {
	e := newEnv(t, 0, 0, nil)
	tok, _ := e.pat("content")
	cs := e.client(tok)
	res := call(t, cs, "create_page", map[string]any{
		"translations": []any{map[string]any{"lang": "en", "slug": "articles", "title": "Articles"}}})
	if !res.IsError || !strings.Contains(resultText(res), "articles") {
		t.Fatalf("create_page with a reserved slug: %s", resultText(res))
	}
	created := decode[struct {
		Page struct {
			ID float64 `json:"id"`
		} `json:"page"`
	}](t, call(t, cs, "create_page", map[string]any{
		"translations": []any{map[string]any{"lang": "en", "slug": "about", "title": "About"}}}))
	res = call(t, cs, "update_page_meta", map[string]any{"page_id": created.Page.ID,
		"translations": []any{map[string]any{"lang": "en", "slug": "contact"}}})
	if !res.IsError {
		t.Fatal("update_page_meta took a reserved slug")
	}
}

func pngBase64(t *testing.T) string {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 4, 3))
	img.Set(1, 1, color.RGBA{R: 200, A: 255})
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return base64.StdEncoding.EncodeToString(buf.Bytes())
}

type uploadResult struct {
	ChangeSetID string `json:"change_set_id"`
	Existed     bool   `json:"existed"`
	Alt         string `json:"alt"`
	Media       struct {
		ID  float64 `json:"id"`
		URL string  `json:"url"`
	} `json:"media"`
}

func TestUploadMediaToolIdempotent(t *testing.T) {
	e := newEnv(t, 0, 0, nil)
	tok, _ := e.pat("content")
	cs := e.client(tok)
	data := pngBase64(t)

	first := decode[uploadResult](t, call(t, cs, "upload_media", map[string]any{"base64": data, "filename": "dot.png", "alt": "A dot"}))
	if first.Existed || first.Media.ID == 0 || !strings.HasPrefix(first.Media.URL, "/uploads/") || first.ChangeSetID == "" || first.Alt != "A dot" {
		t.Fatalf("first upload = %+v", first)
	}
	again := decode[uploadResult](t, call(t, cs, "upload_media", map[string]any{"base64": data, "filename": "other.png"}))
	if !again.Existed || again.Media.ID != first.Media.ID || again.ChangeSetID != "" {
		t.Fatalf("repeat upload = %+v, want existed with id %v and no change set", again, first.Media.ID)
	}

	for _, args := range []map[string]any{
		{"filename": "x.png"},
		{"base64": data, "url": "https://example.com/x.png", "filename": "x.png"},
	} {
		if res := call(t, cs, "upload_media", args); !res.IsError || !strings.Contains(resultText(res), "exactly one") {
			t.Errorf("%v: %s", args, resultText(res))
		}
	}

	// SVG and PDF are accepted, with the extension of their content; HTML
	// (even around an <svg>) is refused.
	svg := base64.StdEncoding.EncodeToString([]byte(`<svg xmlns="http://www.w3.org/2000/svg"><circle r="1"/></svg>`))
	pdf := base64.StdEncoding.EncodeToString([]byte("%PDF-1.4\n%%EOF\n"))
	for b64, ext := range map[string]string{svg: ".svg", pdf: ".pdf"} {
		up := decode[uploadResult](t, call(t, cs, "upload_media", map[string]any{"base64": b64, "filename": "file.png"}))
		if !strings.HasSuffix(up.Media.URL, ext) {
			t.Fatalf("upload %s = %+v", ext, up)
		}
	}
	html := base64.StdEncoding.EncodeToString([]byte(`<html><svg xmlns="http://www.w3.org/2000/svg"></svg></html>`))
	if res := call(t, cs, "upload_media", map[string]any{"base64": html, "filename": "x.svg"}); !res.IsError || !strings.Contains(resultText(res), "SVG and PDF") {
		t.Fatalf("HTML upload: %s", resultText(res))
	}

	list := decode[struct {
		Total int `json:"total"`
	}](t, call(t, cs, "list_media", map[string]any{"query": "dot"}))
	if list.Total != 1 {
		t.Fatalf("list_media total = %d", list.Total)
	}
}

func TestArticleTools(t *testing.T) {
	e := newEnv(t, 0, 0, nil)
	tok, _ := e.pat("content")
	cs := e.client(tok)
	type articleRes struct {
		Article struct {
			ID           float64 `json:"id"`
			PublishedAt  *string `json:"published_at"`
			IsFeatured   bool    `json:"is_featured"`
			Translations []struct {
				Title string `json:"title"`
				Body  string `json:"body"`
			} `json:"translations"`
		} `json:"article"`
		Version string `json:"version"`
	}
	created := decode[articleRes](t, call(t, cs, "create_article", map[string]any{
		"translations": []any{map[string]any{"lang": "en", "slug": "hello", "title": "Hello", "body": "<p>Hi</p>"}}}))
	if created.Article.ID == 0 || created.Article.PublishedAt != nil {
		t.Fatalf("create_article = %+v", created)
	}
	id := created.Article.ID
	upd := decode[articleRes](t, call(t, cs, "update_article", map[string]any{"article_id": id, "base_version": created.Version, "is_featured": true,
		"translations": []any{map[string]any{"lang": "en", "title": "Hello there"}}}))
	if tr := upd.Article.Translations[0]; !upd.Article.IsFeatured || tr.Title != "Hello there" || tr.Body != "<p>Hi</p>" {
		t.Fatalf("update_article = %+v", upd)
	}
	pub := decode[articleRes](t, call(t, cs, "set_article_published", map[string]any{"article_id": id, "published_at": "now"}))
	if pub.Article.PublishedAt == nil {
		t.Fatal("not published")
	}
	draft := decode[articleRes](t, call(t, cs, "set_article_published", map[string]any{"article_id": id, "published_at": nil}))
	if draft.Article.PublishedAt != nil {
		t.Fatal("still published")
	}
	decode[map[string]any](t, call(t, cs, "delete_article", map[string]any{"article_id": id}))
	if res := call(t, cs, "get_article", map[string]any{"article_id": id}); !res.IsError {
		t.Fatal("article still there")
	}
}
