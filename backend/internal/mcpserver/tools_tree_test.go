package mcpserver

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"folio/internal/models"
)

type treeWrite struct {
	ChangeSetID string         `json:"change_set_id"`
	BuildID     int64          `json:"build_id"`
	Version     string         `json:"version"`
	BlockCount  int            `json:"block_count"`
	Block       map[string]any `json:"block"`
}

type treeRead struct {
	Mode    string           `json:"mode"`
	Version string           `json:"version"`
	Blocks  []map[string]any `json:"blocks"`
}

func pageTree(id float64, lang string) map[string]any {
	return map[string]any{"page_id": id, "lang": lang}
}

var homeTree = map[string]any{"section": "home_sections"}

func textBlock(content string) map[string]any {
	return map[string]any{"type": "text", "config": map[string]any{"tag": "p", "content": content}}
}

func TestCreatePageThenTreeEdits(t *testing.T) {
	e := newEnv(t, 0, 0, nil)
	tok, _ := e.pat("content")
	cs := e.client(tok)

	created := decode[struct {
		ChangeSetID string `json:"change_set_id"`
		Page        struct {
			ID float64 `json:"id"`
		} `json:"page"`
	}](t, call(t, cs, "create_page", map[string]any{
		"translations": []any{map[string]any{"lang": "en", "slug": "about", "title": "About"}},
	}))
	if created.Page.ID == 0 || created.ChangeSetID == "" {
		t.Fatalf("create_page = %+v", created)
	}
	tree := pageTree(created.Page.ID, "en")

	box := decode[treeWrite](t, call(t, cs, "insert_block", map[string]any{
		"tree": tree, "block": map[string]any{"type": "container", "config": map[string]any{}},
	}))
	boxID, _ := box.Block["id"].(string)
	if !strings.HasPrefix(boxID, "container-") || box.Version == "" || box.BuildID == 0 {
		t.Fatalf("insert container = %+v", box)
	}
	first := decode[treeWrite](t, call(t, cs, "insert_block", map[string]any{
		"tree": tree, "parent_id": boxID, "block": textBlock("one"),
	}))
	firstID, _ := first.Block["id"].(string)
	decode[treeWrite](t, call(t, cs, "insert_block", map[string]any{
		"tree": tree, "parent_id": nil, "index": 0, "block": textBlock("top"),
	}))
	// Move the child out to the end of the top level, then change it.
	decode[treeWrite](t, call(t, cs, "move_block", map[string]any{"tree": tree, "block_id": firstID}))
	upd := decode[treeWrite](t, call(t, cs, "update_block", map[string]any{
		"tree": tree, "block_id": firstID, "config_patch": map[string]any{"content": "moved", "tag": "h2"},
	}))
	if cfg, _ := upd.Block["config"].(map[string]any); cfg["content"] != "moved" {
		t.Fatalf("update_block block = %+v", upd.Block)
	}

	got := decode[treeRead](t, call(t, cs, "get_tree", map[string]any{"tree": tree}))
	if got.Mode != "page" || got.Version != upd.Version || len(got.Blocks) != 3 {
		t.Fatalf("get_tree = %+v", got)
	}
	var order []string
	for _, b := range got.Blocks {
		cfg, _ := b["config"].(map[string]any)
		content, _ := cfg["content"].(string)
		order = append(order, b["type"].(string)+":"+content)
		// The emptied container keeps "children": [] (the site's container
		// template needs the key).
		if kids, ok := b["children"].([]any); b["type"] == "container" && (!ok || len(kids) != 0) {
			t.Errorf("container children = %#v, want []", b["children"])
		}
	}
	if strings.Join(order, ",") != "text:top,container:,text:moved" {
		t.Fatalf("order = %v", order)
	}
}

func TestTreeToolScopeBySection(t *testing.T) {
	e := newEnv(t, 0, 0, nil)
	ctx := context.Background()
	id, err := e.repo.CreatePage(ctx, models.Page{Translations: []models.PageTranslation{{LangCode: "en", Slug: "about", Title: "About"}}})
	if err != nil {
		t.Fatal(err)
	}
	contentTok, _ := e.pat("content")
	designTok, _ := e.pat("design")
	content, design := e.client(contentTok), e.client(designTok)

	for _, names := range []map[string]bool{toolNames(t, content), toolNames(t, design)} {
		for _, tool := range []string{"get_tree", "insert_block", "update_block", "move_block", "delete_block", "replace_tree"} {
			if !names[tool] {
				t.Errorf("%s not listed", tool)
			}
		}
	}

	res := call(t, content, "insert_block", map[string]any{"tree": homeTree, "block": textBlock("x")})
	if !res.IsError || !strings.Contains(resultText(res), "design scope") {
		t.Fatalf("content token on home_sections: %s", resultText(res))
	}
	decode[treeWrite](t, call(t, design, "insert_block", map[string]any{"tree": homeTree, "block": textBlock("x")}))

	res = call(t, design, "insert_block", map[string]any{"tree": pageTree(float64(id), "en"), "block": textBlock("x")})
	if !res.IsError || !strings.Contains(resultText(res), "content scope") {
		t.Fatalf("design token on a page tree: %s", resultText(res))
	}
	res = call(t, design, "get_tree", map[string]any{"tree": pageTree(float64(id), "en")})
	if !res.IsError {
		t.Fatal("design token read a page tree")
	}
	decode[treeWrite](t, call(t, content, "insert_block", map[string]any{"tree": pageTree(float64(id), "en"), "block": textBlock("x")}))
}

func TestUpdateBlockPageTreeTranslationsRejected(t *testing.T) {
	e := newEnv(t, 0, 0, nil)
	id, err := e.repo.CreatePage(context.Background(), models.Page{Translations: []models.PageTranslation{{LangCode: "en", Slug: "about", Title: "About",
		Sections: []byte(`[{"id":"t1","type":"text","visible":true,"order":0,"config":{"tag":"p","content":"Hi"}}]`)}}})
	if err != nil {
		t.Fatal(err)
	}
	tok, _ := e.pat("content")
	res := call(t, e.client(tok), "update_block", map[string]any{
		"tree": pageTree(float64(id), "en"), "block_id": "t1", "translations_patch": map[string]any{"en": map[string]any{"content": "x"}},
	})
	if !res.IsError || !strings.Contains(resultText(res), "page trees keep text in config; use config_patch") {
		t.Fatalf("result: %s", resultText(res))
	}
}

func TestStrictErrorPathReturned(t *testing.T) {
	e := newEnv(t, 0, 0, nil)
	tok, patID := e.pat("design")
	cs := e.client(tok)
	res := call(t, cs, "insert_block", map[string]any{"tree": homeTree,
		"block": map[string]any{"type": "text", "config": map[string]any{"tag": "h9"}}})
	text := resultText(res)
	if !res.IsError || !strings.Contains(text, "config.tag") || !strings.Contains(text, "must be one of") {
		t.Fatalf("result: %s", text)
	}
	// An unknown key in a new block is refused with its path too.
	res = call(t, cs, "insert_block", map[string]any{"tree": homeTree,
		"block": map[string]any{"type": "text", "config": map[string]any{"tag": "p", "bogus": 1}}})
	if text := resultText(res); !res.IsError || !strings.Contains(text, "home_sections[0].config.bogus: unknown key") {
		t.Fatalf("result: %s", text)
	}
	// Nothing was stored, and the failed writes left no change set behind.
	got := decode[treeRead](t, call(t, cs, "get_tree", map[string]any{"tree": homeTree}))
	if len(got.Blocks) != 0 {
		t.Fatalf("blocks = %+v", got.Blocks)
	}
	sets, _, err := e.repo.ListChangeSets(context.Background(), fmt.Sprintf("pat:%d", patID), 10, 0)
	if err != nil || len(sets) != 0 {
		t.Fatalf("change sets = %+v, %v", sets, err)
	}
}

func TestReplaceTreeAndCopyPageTree(t *testing.T) {
	e := newEnv(t, 0, 0, nil)
	ctx := context.Background()
	if err := e.repo.SetSetting(ctx, "languages", `[{"code":"en","default":true},{"code":"mk"}]`); err != nil {
		t.Fatal(err)
	}
	id, err := e.repo.CreatePage(ctx, models.Page{Translations: []models.PageTranslation{{LangCode: "en", Slug: "about", Title: "About"}}})
	if err != nil {
		t.Fatal(err)
	}
	tok, _ := e.pat("content")
	cs := e.client(tok)
	base := decode[treeRead](t, call(t, cs, "get_tree", map[string]any{"tree": pageTree(float64(id), "en")})).Version
	rep := decode[treeWrite](t, call(t, cs, "replace_tree", map[string]any{"tree": pageTree(float64(id), "en"), "base_version": base,
		"blocks": []any{textBlock("a"), textBlock("b")}}))
	if rep.BlockCount != 2 {
		t.Fatalf("replace_tree = %+v", rep)
	}

	res := call(t, cs, "copy_page_tree", map[string]any{"page_id": id, "from_lang": "en", "to_lang": "mk"})
	if !res.IsError || !strings.Contains(resultText(res), "update_page_meta") {
		t.Fatalf("copy without target: %s", resultText(res))
	}
	decode[map[string]any](t, call(t, cs, "update_page_meta", map[string]any{"page_id": id,
		"translations": []any{map[string]any{"lang": "mk", "slug": "za-nas", "title": "За нас"}}}))
	cp := decode[treeWrite](t, call(t, cs, "copy_page_tree", map[string]any{"page_id": id, "from_lang": "en", "to_lang": "mk"}))
	if cp.BlockCount != 2 || cp.Version != rep.Version {
		t.Fatalf("copy = %+v, want the en tree (%s)", cp, rep.Version)
	}
	res = call(t, cs, "copy_page_tree", map[string]any{"page_id": id, "from_lang": "en", "to_lang": "mk"})
	if !res.IsError || !strings.Contains(resultText(res), "overwrite") {
		t.Fatalf("second copy: %s", resultText(res))
	}
}

// legacySections: "legacy" holds an unknown config key, as admin-made trees
// can; "grid" takes only article cards.
const legacyHomeSections = `[{"id":"legacy","type":"text","visible":true,"order":0,"config":{"tag":"p","content":"Old","legacyKey":1}},
	{"id":"target","type":"text","visible":true,"order":1,"config":{"tag":"p","content":"Hi"}},
	{"id":"grid","type":"article-grid","visible":true,"order":2,"config":{}}]`

func TestMoveBlockLegacyAndPlacement(t *testing.T) {
	e := newEnv(t, 0, 0, nil)
	if err := e.repo.SetSetting(context.Background(), "home_sections", legacyHomeSections); err != nil {
		t.Fatal(err)
	}
	tok, _ := e.pat("design")
	cs := e.client(tok)

	// A legacy block can be reordered: its old unknown key is tolerated.
	decode[treeWrite](t, call(t, cs, "move_block", map[string]any{"tree": homeTree, "block_id": "legacy", "index": 1}))

	// A placement the parent does not allow is refused.
	res := call(t, cs, "move_block", map[string]any{"tree": homeTree, "block_id": "target", "parent_id": "grid"})
	if text := resultText(res); !res.IsError || !strings.Contains(text, `not allowed inside "article-grid"`) {
		t.Fatalf("move into article-grid: %s", text)
	}
	// So is a parent that takes no children, legacy or not.
	res = call(t, cs, "move_block", map[string]any{"tree": homeTree, "block_id": "target", "parent_id": "legacy"})
	if text := resultText(res); !res.IsError || !strings.Contains(text, "does not take children") {
		t.Fatalf("move into a text block: %s", text)
	}
	res = call(t, cs, "insert_block", map[string]any{"tree": homeTree, "parent_id": "legacy", "block": textBlock("x")})
	if text := resultText(res); !res.IsError || !strings.Contains(text, "does not take children") {
		t.Fatalf("insert into a text block: %s", text)
	}
}

func TestUpdateLegacyBlock(t *testing.T) {
	e := newEnv(t, 0, 0, nil)
	if err := e.repo.SetSetting(context.Background(), "home_sections", legacyHomeSections); err != nil {
		t.Fatal(err)
	}
	tok, _ := e.pat("design")
	cs := e.client(tok)

	upd := decode[treeWrite](t, call(t, cs, "update_block", map[string]any{"tree": homeTree, "block_id": "legacy",
		"config_patch": map[string]any{"content": "New"}}))
	if cfg, _ := upd.Block["config"].(map[string]any); cfg["content"] != "New" || cfg["legacyKey"] == nil {
		t.Fatalf("update_block = %+v", upd.Block)
	}
	res := call(t, cs, "update_block", map[string]any{"tree": homeTree, "block_id": "legacy",
		"config_patch": map[string]any{"otherKey": 2}})
	if text := resultText(res); !res.IsError || !strings.Contains(text, "config.otherKey: unknown key") || strings.Contains(text, "legacyKey") {
		t.Fatalf("adding an unknown key: %s", text)
	}
	// Hard errors are rejected on a legacy block too.
	res = call(t, cs, "update_block", map[string]any{"tree": homeTree, "block_id": "legacy",
		"config_patch": map[string]any{"tag": "h9"}})
	if !res.IsError || !strings.Contains(resultText(res), "must be one of") {
		t.Fatalf("bad enum: %s", resultText(res))
	}
}
