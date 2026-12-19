package services

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"testing"

	"folio/internal/blocks"
	"folio/internal/changes"
	"folio/internal/models"
)

// legacyHome is a home tree whose first block holds a config key no schema
// knows, as older admin versions stored.
const legacyHome = `[{"id":"legacy","type":"text","visible":true,"order":0,"config":{"tag":"p","legacyKey":1}},
	{"id":"target","type":"text","visible":true,"order":1,"config":{"tag":"p","content":"Hi"}}]`

func updateOp(id string, cfg map[string]any) func([]blocks.Block) ([]blocks.Block, map[string]bool, error) {
	return func(bs []blocks.Block) ([]blocks.Block, map[string]bool, error) {
		out, err := blocks.Update(bs, id, cfg, nil)
		return out, map[string]bool{id: true}, err
	}
}

func insertOp(b blocks.Block) func([]blocks.Block) ([]blocks.Block, map[string]bool, error) {
	return func(bs []blocks.Block) ([]blocks.Block, map[string]bool, error) {
		out, err := blocks.Insert(bs, "", -1, b)
		return out, map[string]bool{}, err
	}
}

// Review Focus 1.
func TestTreeEditStrictOnlyOnTouchedBlocks(t *testing.T) {
	c, repo := newTestCore(t)
	ctx := context.Background()
	if err := repo.SetSetting(ctx, "home_sections", legacyHome); err != nil {
		t.Fatal(err)
	}
	ref := TreeRef{Section: "home_sections"}

	tree, _, err := c.EditTree(agentCtx(""), ref, updateOp("target", map[string]any{"content": "Hello"}))
	if err != nil {
		t.Fatalf("update next to a legacy block: %v", err)
	}
	if b, _, _, _ := blocks.Find(tree.Blocks, "target"); b == nil || b.Config["content"] != "Hello" {
		t.Fatalf("tree = %+v", tree.Blocks)
	}
	if b, _, _, _ := blocks.Find(tree.Blocks, "legacy"); b == nil || b.Config["legacyKey"] == nil {
		t.Fatalf("legacy block lost its key: %+v", tree.Blocks)
	}

	// Patching the legacy block itself only fails on keys it didn't have.
	if _, _, err := c.EditTree(agentCtx(""), ref, updateOp("legacy", map[string]any{"content": "New"})); err != nil {
		t.Fatalf("patch a known field of the legacy block: %v", err)
	}
	_, _, err = c.EditTree(agentCtx(""), ref, updateOp("legacy", map[string]any{"otherKey": 2}))
	if se := wantStatus(t, err, 422); !strings.Contains(se.Error(), "home_sections[0].config.otherKey") || strings.Contains(se.Error(), "legacyKey") {
		t.Fatalf("error %q", se.Error())
	}

	_, _, err = c.EditTree(agentCtx(""), ref, updateOp("target", map[string]any{"bogus": true}))
	se := wantStatus(t, err, 422)
	if !strings.Contains(se.Error(), "home_sections[1].config.bogus") {
		t.Fatalf("error %q lacks the path", se.Error())
	}
}

// Review Focus 2.
func TestInsertBlockConcurrent(t *testing.T) {
	c, repo, _ := newFileTestCore(t)
	ctx := context.Background()
	id, err := repo.CreatePage(ctx, pageWith("about", `[]`))
	if err != nil {
		t.Fatal(err)
	}
	refs := []TreeRef{{Section: "home_sections"}, {PageID: id, Lang: "en"}}
	const n = 20
	var wg sync.WaitGroup
	errs := make(chan error, 2*n)
	for _, ref := range refs {
		for i := range n {
			wg.Add(1)
			go func() {
				defer wg.Done()
				b := blocks.Block{Type: "text", Visible: true, Config: map[string]any{"tag": "p", "content": strconv.Itoa(i)}}
				if _, _, err := c.EditTree(agentCtx(""), ref, insertOp(b)); err != nil {
					errs <- err
				}
			}()
		}
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Errorf("insert: %v", err)
	}
	for _, ref := range refs {
		tree, err := c.GetTree(ctx, ref)
		if err != nil {
			t.Fatal(err)
		}
		ids := map[string]bool{}
		for _, b := range tree.Blocks {
			ids[b.ID] = true
		}
		if len(tree.Blocks) != n || len(ids) != n {
			t.Errorf("%+v: %d blocks, %d unique ids; want %d", ref, len(tree.Blocks), len(ids), n)
		}
	}
}

func TestEditTreeTracksBeforeWrite(t *testing.T) {
	for _, tc := range []struct {
		name string
		ref  func(id int64) TreeRef
		eref func(id int64) changes.Ref
	}{
		{"section", func(int64) TreeRef { return TreeRef{Section: "footer_sections"} },
			func(int64) changes.Ref { return settingRef("footer_sections") }},
		{"page", func(id int64) TreeRef { return TreeRef{PageID: id, Lang: "en"} },
			func(id int64) changes.Ref { return pageRef(id) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, repo := newTestCore(t)
			ctx := context.Background()
			const orig = `[{"id":"a","type":"text","visible":true,"order":0,"config":{"tag":"p","content":"A"}}]`
			if err := repo.SetSetting(ctx, "footer_sections", orig); err != nil {
				t.Fatal(err)
			}
			id, err := repo.CreatePage(ctx, pageWith("about", orig))
			if err != nil {
				t.Fatal(err)
			}
			ref := tc.ref(id)
			before, err := c.GetTree(ctx, ref)
			if err != nil {
				t.Fatal(err)
			}

			actx := agentSet(t, repo, "cs_tree")
			after, _, err := c.EditTree(actx, ref, updateOp("a", map[string]any{"content": "B"}))
			if err != nil {
				t.Fatal(err)
			}
			if after.Hash == before.Hash {
				t.Fatal("hash unchanged after an edit")
			}

			e := entityOf(t, repo, "cs_tree", tc.eref(id))
			if !e.BeforeExists {
				t.Fatal("before recorded as absent")
			}
			if !strings.Contains(string(e.Before), `"A"`) || strings.Contains(string(e.Before), `"B"`) {
				t.Fatalf("before = %s, want the pre-edit tree", e.Before)
			}

			if err := repo.CloseChangeSet(ctx, "cs_tree"); err != nil {
				t.Fatal(err)
			}
			if _, err := c.Undo(undoAgent("pat:1"), "cs_tree"); err != nil {
				t.Fatalf("undo: %v", err)
			}
			restored, err := c.GetTree(ctx, ref)
			if err != nil {
				t.Fatal(err)
			}
			if restored.Hash != before.Hash {
				t.Fatalf("after undo: %+v, want %+v", restored.Blocks, before.Blocks)
			}
		})
	}
}

func TestCopyPageTreeNeedsTargetTranslation(t *testing.T) {
	c, repo := newTestCore(t)
	id, err := repo.CreatePage(context.Background(), pageWith("about", legacySections))
	if err != nil {
		t.Fatal(err)
	}
	_, _, err = c.CopyPageTree(agentCtx(""), id, "en", "mk", false)
	se := wantStatus(t, err, 422)
	want := fmt.Sprintf("page %d has no mk translation yet; create it with update_page_meta (slug and title)", id)
	if se.Message != want {
		t.Fatalf("message %q, want %q", se.Message, want)
	}
	_, _, err = c.CopyPageTree(agentCtx(""), id, "de", "en", false)
	wantStatus(t, err, 404)
	_, _, err = c.CopyPageTree(agentCtx(""), id+100, "en", "mk", false)
	wantStatus(t, err, 404)
}

func TestCopyPageTreeOverwriteGuard(t *testing.T) {
	c, repo := newTestCore(t)
	ctx := context.Background()
	p := pageWith("about", legacySections)
	p.Translations = append(p.Translations, models.PageTranslation{LangCode: "mk", Slug: "za-nas", Title: "За нас", Sections: json.RawMessage(`[]`)})
	id, err := repo.CreatePage(ctx, p)
	if err != nil {
		t.Fatal(err)
	}

	// An empty target takes the copy, ids kept (the legacy block is copied
	// as stored, not checked strictly).
	tree, _, err := c.CopyPageTree(agentCtx(""), id, "en", "mk", false)
	if err != nil {
		t.Fatalf("copy: %v", err)
	}
	if len(tree.Blocks) != 1 || tree.Blocks[0].ID != "text-1" || tree.Ref.Lang != "mk" {
		t.Fatalf("copied tree = %+v", tree)
	}

	// Now the target has blocks: a copy needs overwrite.
	_, _, err = c.CopyPageTree(agentCtx(""), id, "en", "mk", false)
	wantStatus(t, err, 409)
	if _, _, err := c.CopyPageTree(agentCtx(""), id, "en", "mk", true); err != nil {
		t.Fatalf("overwrite: %v", err)
	}
	// The source keeps its slug and title.
	got, _ := repo.GetPageByID(ctx, id)
	for _, tr := range got.Translations {
		if tr.LangCode == "mk" && tr.Slug != "za-nas" {
			t.Fatalf("mk slug = %q", tr.Slug)
		}
	}
}

func TestTreeRefValidation(t *testing.T) {
	c, repo := newTestCore(t)
	id, err := repo.CreatePage(context.Background(), pageWith("about", `[]`))
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	for _, tc := range []struct {
		ref    TreeRef
		status int
	}{
		{TreeRef{}, 422},
		{TreeRef{PageID: id}, 422},
		{TreeRef{Lang: "en"}, 422},
		{TreeRef{PageID: id, Lang: "en", Section: "home_sections"}, 422},
		{TreeRef{Section: "nav_links"}, 422},
		{TreeRef{PageID: id, Lang: "mk"}, 404},
		{TreeRef{PageID: id + 100, Lang: "en"}, 404},
	} {
		_, err := c.GetTree(ctx, tc.ref)
		se, ok := AsError(err)
		if !ok || se.Status != tc.status {
			t.Errorf("%+v: err = %v, want status %d", tc.ref, err, tc.status)
		}
	}
	for _, ref := range []TreeRef{{Section: "home_sections"}, {PageID: id, Lang: "en"}} {
		tree, err := c.GetTree(ctx, ref)
		if err != nil || tree.Blocks == nil || tree.Hash == "" {
			t.Errorf("%+v: %+v, %v", ref, tree, err)
		}
	}
	if tree, _ := c.GetTree(ctx, TreeRef{PageID: id, Lang: "en"}); tree.Mode != blocks.ModePage {
		t.Errorf("page mode = %q", tree.Mode)
	}
}
