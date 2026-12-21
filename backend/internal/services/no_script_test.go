package services

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"golang.org/x/net/html"

	"folio/internal/actor"
	"folio/internal/blocks"
)

// codeAgentCtx is an agent holding every scope, code included.
func codeAgentCtx() context.Context {
	return actor.With(context.Background(), actor.Actor{Kind: actor.Agent, Owner: "pat:2", Scopes: 1<<len(actor.AllScopes) - 1})
}

// wantScriptError checks err is a 422 naming field and the code scope.
func wantScriptError(t *testing.T, err error, field string) {
	t.Helper()
	se := wantStatus(t, err, 422)
	if !strings.Contains(se.Error(), field) || !strings.Contains(se.Error(), blocks.ScriptScopeHint) {
		t.Fatalf("error %q, want %s and the code scope", se.Error(), field)
	}
}

// I2: an agent without the code scope can't put script on the public site
// through any block path; an agent with code and the admin can.
func TestAgentWithoutCodeCannotStoreScript(t *testing.T) {
	c, repo := newTestCore(t)
	ctx := context.Background()
	admin := `[{"id":"adm","type":"text","visible":true,"order":0,"config":{"tag":"p","content":"<p onclick=\"track()\">Admin</p>"}}]`
	if err := repo.SetSetting(ctx, "home_sections", admin); err != nil {
		t.Fatal(err)
	}
	id, err := repo.CreatePage(ctx, pageWith("about", `[]`))
	if err != nil {
		t.Fatal(err)
	}
	home, page := TreeRef{Section: "home_sections"}, TreeRef{PageID: id, Lang: "en"}
	evil := newText(`<img src=x onerror="fetch('/api/v1/admin/agents/tokens',{method:'POST'})">`)

	for _, ref := range []TreeRef{home, page} {
		_, _, err := c.EditTree(agentCtx(""), ref, insertOp(evil))
		wantScriptError(t, err, "config.content")
	}
	styled := newText("Hi")
	styled.Config["customStyle"] = `color:red" onmouseover="x()`
	_, _, err = c.EditTree(agentCtx(""), home, insertOp(styled))
	wantScriptError(t, err, "config.customStyle")
	_, _, err = c.EditTree(agentCtx(""), home, updateOp("adm", map[string]any{"content": "<script>x()</script>"}))
	wantScriptError(t, err, "home_sections[0].config.content")
	_, err = c.PutSettings(agentCtx(""), map[string]json.RawMessage{"footer_sections": json.RawMessage(
		`[{"id":"f","type":"rich-text","visible":true,"order":0,"config":{"content":"<script>x()</script>"}}]`)}, "")
	wantScriptError(t, err, "footer_sections[0].config.content")
	_, _, err = c.SaveBlockPattern(agentCtx(""), "", "Evil", "home", evil)
	wantScriptError(t, err, "config.content")
	_, _, err = c.SetSetting(agentCtx(""), "nav_links", json.RawMessage(`[{"type":"external","label":"Home","url":"javascript:x()"}]`))
	wantScriptError(t, err, "nav_links[0].url")

	// The admin's own markup does not block an agent edit next to it or of
	// another field of that block.
	if _, _, err := c.EditTree(agentCtx(""), home, insertOp(newText("Safe <b>bold</b>"))); err != nil {
		t.Fatalf("insert next to admin markup: %v", err)
	}
	if _, _, err := c.EditTree(agentCtx(""), home, updateOp("adm", map[string]any{"fontSize": 20})); err != nil {
		t.Fatalf("patch beside admin markup: %v", err)
	}

	// Maps and icons stay allowed.
	ok := newText(`<iframe src="https://www.google.com/maps/embed?pb=1" loading="lazy"></iframe><svg viewBox="0 0 24 24"><path d="M0 0h24v24H0z"/></svg>`)
	if _, _, err := c.EditTree(agentCtx(""), page, insertOp(ok)); err != nil {
		t.Fatalf("iframe and svg: %v", err)
	}

	// An agent with the code scope, and the admin, may store script.
	if _, _, err := c.EditTree(codeAgentCtx(), page, insertOp(evil)); err != nil {
		t.Fatalf("code agent: %v", err)
	}
	if _, err := c.PutSettings(adminCtx(), map[string]json.RawMessage{"footer_sections": json.RawMessage(
		`[{"id":"f","type":"rich-text","visible":true,"order":0,"config":{"content":"<script>x()</script>"}}]`)}, ""); err != nil {
		t.Fatalf("admin: %v", err)
	}
}

func TestAgentWithoutCodeCannotCopyScript(t *testing.T) {
	c, repo := newTestCore(t)
	ctx := context.Background()
	p := pageWith("about", `[{"id":"s","type":"text","visible":true,"order":0,"config":{"content":"<script>x()</script>"}}]`)
	p.Translations = append(p.Translations, pageWith("za-nas", `[]`).Translations[0])
	p.Translations[1].LangCode = "mk"
	id, err := repo.CreatePage(ctx, p)
	if err != nil {
		t.Fatal(err)
	}
	_, _, err = c.CopyPageTree(agentCtx(""), id, "en", "mk", false)
	wantScriptError(t, err, "sections[0].config.content")
	if _, _, err := c.CopyPageTree(codeAgentCtx(), id, "en", "mk", false); err != nil {
		t.Fatalf("code agent copy: %v", err)
	}
}

func TestAgentWithoutCodeCannotStoreScriptInArticlesOrProducts(t *testing.T) {
	c, _ := newTestCore(t)
	a := articleWith("hello")
	a.Translations[0].Body = `<p>Hi</p><script>x()</script>`
	_, _, err := c.CreateArticle(agentCtx(""), a)
	wantScriptError(t, err, "article.translations[0].body")
	a.Translations[0].Excerpt = `<img src=x onerror=x()>`
	a.Translations[0].Body = `<p>Hi</p>`
	_, _, err = c.CreateArticle(agentCtx(""), a)
	wantScriptError(t, err, "article.translations[0].excerpt")

	// The admin's script in the body does not block an agent retitle.
	a.Translations[0].Excerpt = ""
	a.Translations[0].Body = `<p>Hi</p><script>embed()</script>`
	created, _, err := c.CreateArticle(adminCtx(), a)
	if err != nil {
		t.Fatal(err)
	}
	stored, _ := c.GetArticle(context.Background(), created.ID)
	stored.Translations[0].Title = "New title"
	updated, _, err := c.UpdateArticle(agentCtx(""), *stored, stored.UpdatedAt.UTC().Format("2006-01-02 15:04:05"))
	if err != nil {
		t.Fatalf("retitle: %v", err)
	}
	updated.Translations[0].Body = `<p>Hi</p><script>other()</script>`
	_, _, err = c.UpdateArticle(agentCtx(""), *updated, updated.UpdatedAt.UTC().Format("2006-01-02 15:04:05"))
	wantScriptError(t, err, "body")

	pc, _, _ := newCatalogTestCore(t)
	prod := catalogProduct("tee")
	prod.Translations[0].Description = `<p onmouseover="x()">Soft</p>`
	_, _, err = pc.CreateProduct(agentCtx(""), prod)
	wantScriptError(t, err, "product.translations[0].description")
	if _, _, err := pc.CreateProduct(codeAgentCtx(), prod); err != nil {
		t.Fatalf("code agent product: %v", err)
	}
}

// Re-review bypasses, through the agent tree path: all refused without the
// code scope, all accepted with it.
func TestAgentScriptBypassesRefused(t *testing.T) {
	c, repo := newTestCore(t)
	id, err := repo.CreatePage(context.Background(), pageWith("about", `[]`))
	if err != nil {
		t.Fatal(err)
	}
	page := TreeRef{PageID: id, Lang: "en"}
	for _, content := range []string{
		`<style><a title="</style><img src=x onerror=alert(1)>"></a>`,
		`<NoScript><p title="</noscript><img src=x onerror=alert(1)>"></NoScript>`,
		`<iframe src="https://x.example"><a title="</iframe><img src=x onerror=alert(1)>"></a></iframe>`,
		`<img src=x onerror="alert(1)"`,
		`<form method="post" action="/api/v1/admin/agents/tokens"><button>Go</button></form>`,
		`<button formaction="/api/v1/admin/agents/tokens">Go</button>`,
	} {
		_, _, err := c.EditTree(agentCtx(""), page, insertOp(newText(content)))
		wantScriptError(t, err, "config.content")
		if _, _, err := c.EditTree(codeAgentCtx(), page, insertOp(newText(content))); err != nil {
			t.Errorf("code agent %q: %v", content, err)
		}
	}
	sub := blocks.Block{Type: "subnav-links", Visible: true, Config: map[string]any{"link_color": `red';alert(1);'`}}
	_, _, err = c.EditTree(agentCtx(""), page, insertOp(sub))
	wantStatus(t, err, 422)
	if _, _, err := c.EditTree(agentCtx(""), page, insertOp(newText(`<iframe src="https://maps.example/embed" loading="lazy"></iframe>`))); err != nil {
		t.Fatalf("empty https iframe: %v", err)
	}
}

// I2 round 3: two fields that run script only together are stored
// normalized, so the page that renders them side by side is clean.
func TestAgentHTMLIsNormalizedBeforeStorage(t *testing.T) {
	c, repo := newTestCore(t)
	ctx := context.Background()
	home := TreeRef{Section: "home_sections"}
	pairs := [][2]string{
		{`<iframe src="https://x.example">`, `<a title="</iframe><img src=x onerror=alert(1)>">x</a>`},
		{`<p>intro</p><!-- x>`, `<a title="--><img src=x onerror=alert(1)>">x</a>`},
	}
	for _, p := range pairs {
		if err := repo.SetSetting(ctx, "home_sections", `[]`); err != nil {
			t.Fatal(err)
		}
		var stored []string
		for _, f := range p {
			tree, _, err := c.EditTree(agentCtx(""), home, insertOp(newText(f)))
			if err != nil {
				t.Fatalf("insert %q: %v", f, err)
			}
			// The write result shows the stored (normalized) value.
			got := tree.Blocks[len(tree.Blocks)-1].Config["content"].(string)
			if want, _ := blocks.NormalizeHTML(f); got != want {
				t.Fatalf("result %q, want normalized %q", got, want)
			}
			stored = append(stored, got)
		}
		saved, err := c.GetTree(ctx, home)
		if err != nil || saved.Blocks[0].Config["content"] != stored[0] || saved.Blocks[1].Config["content"] != stored[1] {
			t.Fatalf("stored %+v, %v", saved.Blocks, err)
		}
		page := `<!doctype html><body><p class="x">` + stored[0] + `</p><section><p>` + stored[1] + `</p></section></body>`
		if !noHandlers(t, page) {
			t.Errorf("%q + %q: page still runs script:\n%s", p[0], p[1], page)
		}
	}

	// Articles too; an agent with code and the admin store what they send.
	a := articleWith("split")
	a.Translations[0].Body = `<p>intro</p><!-- x>`
	created, _, err := c.CreateArticle(agentCtx(""), a)
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := c.GetArticle(ctx, created.ID); got.Translations[0].Body != "<p>intro</p>" {
		t.Fatalf("article body %q", got.Translations[0].Body)
	}
	raw := `<p>intro</p><!-- x>`
	tree, _, err := c.EditTree(codeAgentCtx(), home, insertOp(newText(raw)))
	if err != nil || tree.Blocks[len(tree.Blocks)-1].Config["content"] != raw {
		t.Fatalf("code agent: %v %+v", err, tree.Blocks)
	}
}

// noHandlers parses page as a browser would and reports that no element
// has an on* attribute or is a script.
func noHandlers(t *testing.T, page string) bool {
	t.Helper()
	doc, err := html.Parse(strings.NewReader(page))
	if err != nil {
		t.Fatal(err)
	}
	ok := true
	var walk func(n *html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.ElementNode {
			if n.Data == "script" {
				ok = false
			}
			for _, a := range n.Attr {
				if strings.HasPrefix(strings.ToLower(a.Key), "on") {
					ok = false
				}
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(doc)
	return ok
}
