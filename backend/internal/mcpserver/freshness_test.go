package mcpserver

import (
	"context"
	"strings"
	"testing"

	"folio/internal/actor"
	"folio/internal/blocks"
	"folio/internal/models"
	"folio/internal/services"
)

// adminCtx is the context of a save made by the owner in the admin.
func adminCtx() context.Context {
	return actor.With(context.Background(), actor.Actor{Kind: actor.Admin})
}

const staleText = "changed since you read it"

// requireStale fails unless the tool result is the stale-write error.
func requireStale(t *testing.T, tool, text string, isError bool) {
	t.Helper()
	if !isError || !strings.Contains(text, staleText) {
		t.Fatalf("%s after an admin edit = %q, want the stale-write error", tool, text)
	}
}

func requireBaseMissing(t *testing.T, tool, text string, isError bool) {
	t.Helper()
	// The input schema marks base_version required; an empty one is
	// refused by the tool.
	if !isError || !strings.Contains(text, "base_version") {
		t.Fatalf("%s without base_version = %q, want it refused", tool, text)
	}
}

// An agent reads a product, the owner changes its price in the admin, and
// the agent sends its stale product back: the write must be refused, not
// revert the owner's price.
func TestUpdateProductRefusedAfterAdminEdit(t *testing.T) {
	e := newEnv(t, 0, 0, nil)
	tok, _ := e.pat("catalog")
	cs := e.client(tok)
	created := decode[productRes](t, call(t, cs, "create_product", map[string]any{"product": map[string]any{
		"translations": []any{map[string]any{"lang_code": "en", "slug": "mug", "title": "Mug"}},
		"variants":     []any{map[string]any{"sku": "MUG", "price_minor": 1200, "enabled": true}},
	}}))
	id := int64(created.Product.ID)

	read := decode[map[string]any](t, call(t, cs, "get_product", map[string]any{"product_id": id}))
	base, _ := read["version"].(string)
	if base == "" {
		t.Fatalf("get_product has no version: %v", read)
	}

	// The owner changes the price in the admin (same second as the read).
	p, err := e.deps.Core.GetProduct(adminCtx(), id)
	if err != nil {
		t.Fatal(err)
	}
	p.Variants[0].PriceMinor = 999
	if _, _, err := e.deps.Core.UpdateProduct(adminCtx(), *p, p.UpdatedAt.UTC().Format("2006-01-02 15:04:05")); err != nil {
		t.Fatal(err)
	}

	stale := read["product"].(map[string]any)
	stale["translations"].([]any)[0].(map[string]any)["title"] = "Big mug"
	res := call(t, cs, "update_product", map[string]any{"product_id": id, "base_version": base, "product": stale})
	requireStale(t, "update_product", resultText(res), res.IsError)
	if now, _ := e.deps.Core.GetProduct(context.Background(), id); now.Variants[0].PriceMinor != 999 || now.Translations[0].Title != "Mug" {
		t.Fatalf("stored product = %+v, want the owner's edit only", now)
	}

	res = call(t, cs, "update_product", map[string]any{"product_id": id, "product": stale})
	requireBaseMissing(t, "update_product", resultText(res), res.IsError)

	// Re-reading gives the current state and version; the retry lands.
	read = decode[map[string]any](t, call(t, cs, "get_product", map[string]any{"product_id": id}))
	fresh := read["product"].(map[string]any)
	fresh["translations"].([]any)[0].(map[string]any)["title"] = "Big mug"
	upd := decode[productRes](t, call(t, cs, "update_product", map[string]any{"product_id": id, "base_version": read["version"], "product": fresh}))
	if upd.Product.Variants[0].PriceMinor != 999 || upd.Product.Translations[0].Title != "Big mug" {
		t.Fatalf("retry = %+v", upd)
	}
}

func TestUpdateArticleRefusedAfterAdminEdit(t *testing.T) {
	e := newEnv(t, 0, 0, nil)
	tok, _ := e.pat("content")
	cs := e.client(tok)
	type articleRes struct {
		Article struct {
			ID float64 `json:"id"`
		} `json:"article"`
		Version string `json:"version"`
	}
	created := decode[articleRes](t, call(t, cs, "create_article", map[string]any{
		"translations": []any{map[string]any{"lang": "en", "slug": "hello", "title": "Hello", "body": "<p>Hi</p>"}}}))
	id := int64(created.Article.ID)
	base := decode[articleRes](t, call(t, cs, "get_article", map[string]any{"article_id": id})).Version
	if base == "" || base != created.Version {
		t.Fatalf("get_article version %q, create_article version %q", base, created.Version)
	}

	a, err := e.deps.Core.GetArticle(adminCtx(), id)
	if err != nil {
		t.Fatal(err)
	}
	a.Translations[0].Body = "<p>Owner's text</p>"
	if _, _, err := e.deps.Core.UpdateArticle(adminCtx(), *a, a.UpdatedAt.UTC().Format("2006-01-02 15:04:05")); err != nil {
		t.Fatal(err)
	}

	res := call(t, cs, "update_article", map[string]any{"article_id": id, "base_version": base,
		"translations": []any{map[string]any{"lang": "en", "body": "<p>Agent's rewrite of the old text</p>"}}})
	requireStale(t, "update_article", resultText(res), res.IsError)
	if now, _ := e.deps.Core.GetArticle(context.Background(), id); now.Translations[0].Body != "<p>Owner's text</p>" {
		t.Fatalf("body = %q, want the owner's", now.Translations[0].Body)
	}
	res = call(t, cs, "update_article", map[string]any{"article_id": id, "is_featured": true})
	requireBaseMissing(t, "update_article", resultText(res), res.IsError)
}

func TestReplaceTreeRefusedAfterAdminEdit(t *testing.T) {
	e := newEnv(t, 0, 0, nil)
	id, err := e.repo.CreatePage(context.Background(), models.Page{Translations: []models.PageTranslation{{LangCode: "en", Slug: "about", Title: "About"}}})
	if err != nil {
		t.Fatal(err)
	}
	tok, _ := e.pat("content")
	cs := e.client(tok)
	tree := pageTree(float64(id), "en")
	base := decode[treeRead](t, call(t, cs, "get_tree", map[string]any{"tree": tree})).Version

	// The owner adds a block in the admin.
	if _, _, err := e.deps.Core.EditTree(adminCtx(), services.TreeRef{PageID: id, Lang: "en"}, func(bs []blocks.Block) ([]blocks.Block, map[string]bool, error) {
		return append(bs, blocks.Block{ID: "owner", Type: "text", Visible: true, Config: map[string]any{"tag": "p", "content": "Owner"}}), nil, nil
	}); err != nil {
		t.Fatal(err)
	}

	res := call(t, cs, "replace_tree", map[string]any{"tree": tree, "base_version": base, "blocks": []any{textBlock("agent")}})
	requireStale(t, "replace_tree", resultText(res), res.IsError)
	now := decode[treeRead](t, call(t, cs, "get_tree", map[string]any{"tree": tree}))
	if len(now.Blocks) != 1 || now.Blocks[0]["id"] != "owner" {
		t.Fatalf("tree = %+v, want the owner's block", now.Blocks)
	}
	res = call(t, cs, "replace_tree", map[string]any{"tree": tree, "blocks": []any{textBlock("agent")}})
	requireBaseMissing(t, "replace_tree", resultText(res), res.IsError)

	// insert_block needs no version: it applies to the current tree.
	ins := decode[treeWrite](t, call(t, cs, "insert_block", map[string]any{"tree": tree, "block": textBlock("agent")}))
	if ins.BlockCount != 2 {
		t.Fatalf("insert_block = %+v", ins)
	}
	// A write's version chains into the next full replacement.
	rep := decode[treeWrite](t, call(t, cs, "replace_tree", map[string]any{"tree": tree, "base_version": ins.Version, "blocks": []any{textBlock("only")}}))
	if rep.BlockCount != 1 {
		t.Fatalf("replace_tree = %+v", rep)
	}
}

func TestSettingWritesRefusedAfterAdminEdit(t *testing.T) {
	e := newEnv(t, 0, 0, nil)
	e.setSetting("custom_code", `{"css":"body{}","js":"","site_html":""}`)
	tok, _ := e.pat("design code settings")
	cs := e.client(tok)

	// set_links
	navBase := decode[versionRead](t, call(t, cs, "get_links", map[string]any{"kind": "nav"})).Version
	e.setSetting("nav_links", `[{"type":"builtin","label":"Owner","url":"/"}]`)
	res := call(t, cs, "set_links", map[string]any{"kind": "nav", "base_version": navBase,
		"links": []any{map[string]any{"type": "builtin", "label": "Agent", "url": "/"}}})
	requireStale(t, "set_links", resultText(res), res.IsError)
	if got := e.stored("nav_links"); !strings.Contains(got, "Owner") {
		t.Fatalf("nav_links = %s, want the owner's", got)
	}
	res = call(t, cs, "set_links", map[string]any{"kind": "nav", "links": []any{}})
	requireBaseMissing(t, "set_links", resultText(res), res.IsError)

	// set_custom_code
	codeBase := decode[versionRead](t, call(t, cs, "get_custom_code", map[string]any{})).Version
	e.setSetting("custom_code", `{"css":"body{color:red}","js":"","site_html":""}`)
	res = call(t, cs, "set_custom_code", map[string]any{"css": "body{}\nh1{}", "base_version": codeBase})
	requireStale(t, "set_custom_code", resultText(res), res.IsError)
	if got := e.stored("custom_code"); !strings.Contains(got, "color:red") {
		t.Fatalf("custom_code = %s, want the owner's", got)
	}
	res = call(t, cs, "set_custom_code", map[string]any{"css": "h1{}"})
	requireBaseMissing(t, "set_custom_code", resultText(res), res.IsError)

	// update_settings: a replacing patch needs the version; a merge does not.
	read := decode[struct {
		Versions map[string]string `json:"versions"`
	}](t, call(t, cs, "get_settings", map[string]any{"keys": []any{"robots_txt", "site"}}))
	e.setSetting("robots_txt", `"User-agent: *\nDisallow: /owner"`)
	res = call(t, cs, "update_settings", map[string]any{"key": "robots_txt", "patch": "User-agent: *", "base_version": read.Versions["robots_txt"]})
	requireStale(t, "update_settings", resultText(res), res.IsError)
	res = call(t, cs, "update_settings", map[string]any{"key": "robots_txt", "patch": "User-agent: *"})
	requireBaseMissing(t, "update_settings", resultText(res), res.IsError)
	decode[map[string]any](t, call(t, cs, "update_settings", map[string]any{"key": "site", "patch": map[string]any{"title": "New"}}))
}
