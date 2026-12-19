package services

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"folio/internal/blocks"
)

// storedShapes is a tree in the shape of real stored content (C1): value
// shapes the renderer handles (a numeric-string lineHeight, a null image
// aspectRatio, a free CSS backgroundPosition, a negative padding) plus
// values still outside the schemas (a "18px" fontSize, an unknown align)
// and a block of a type that no longer exists.
const storedShapes = `[
 {"id":"box","type":"container","visible":true,"order":0,"config":{
   "backgroundImage":"/uploads/a.webp","backgroundPosition":"center 60%","paddingTop":"[-5px]"},
  "children":[
   {"id":"t1","type":"text","visible":true,"order":0,"config":{"content":"Hi","lineHeight":"1.35"}},
   {"id":"img","type":"image","visible":true,"order":1,"config":{"src":"/uploads/a.webp","aspectRatio":null}}
  ]},
 {"id":"legacy","type":"text","visible":true,"order":1,"config":{"content":"Old","fontSize":"18px","textAlign":"middle"}},
 {"id":"gone","type":"retired-block","visible":true,"order":2,"config":{}}
]`

func newText(content string) blocks.Block {
	return blocks.Block{Type: "text", Visible: true, Config: map[string]any{"tag": "p", "content": content}}
}

func TestStoredShapesDoNotBlockWrites(t *testing.T) {
	c, repo := newTestCore(t)
	ctx := context.Background()
	if err := repo.SetSetting(ctx, "home_sections", storedShapes); err != nil {
		t.Fatal(err)
	}
	id, err := repo.CreatePage(ctx, pageWith("about", storedShapes))
	if err != nil {
		t.Fatal(err)
	}

	// The admin saves the page and the home builder as loaded.
	p, _ := c.GetPage(ctx, id)
	if _, _, err := c.UpdatePage(adminCtx(), *p, knownAt(p)); err != nil {
		t.Fatalf("admin page save: %v", err)
	}
	if _, err := c.PutSettings(adminCtx(), map[string]json.RawMessage{"home_sections": json.RawMessage(storedShapes)}, ""); err != nil {
		t.Fatalf("admin home save: %v", err)
	}
	// The admin edits the legacy block itself: its old issues stay tolerated.
	edited := strings.Replace(storedShapes, `"content":"Old"`, `"content":"Older"`, 1)
	if _, err := c.PutSettings(adminCtx(), map[string]json.RawMessage{"home_sections": json.RawMessage(edited)}, ""); err != nil {
		t.Fatalf("admin edit of the legacy block: %v", err)
	}
	// A new bad value is still rejected for the admin.
	bad := strings.Replace(storedShapes, `"lineHeight":"1.35"`, `"lineHeight":"tall"`, 1)
	_, err = c.PutSettings(adminCtx(), map[string]json.RawMessage{"home_sections": json.RawMessage(bad)}, "")
	if se := wantStatus(t, err, 422); !strings.Contains(se.Error(), "home_sections[0].children[0].config.lineHeight") {
		t.Fatalf("error %q", se.Error())
	}

	// An agent inserts into both trees and patches the legacy block.
	home, page := TreeRef{Section: "home_sections"}, TreeRef{PageID: id, Lang: "en"}
	for _, ref := range []TreeRef{home, page} {
		if _, _, err := c.EditTree(agentCtx(""), ref, insertOp(newText("New"))); err != nil {
			t.Fatalf("agent insert into %+v: %v", ref, err)
		}
		if _, _, err := c.EditTree(agentCtx(""), ref, updateOp("legacy", map[string]any{"content": "Patched"})); err != nil {
			t.Fatalf("agent patch of the legacy block in %+v: %v", ref, err)
		}
	}
	// An agent setting a new bad value is rejected.
	_, _, err = c.EditTree(agentCtx(""), home, updateOp("t1", map[string]any{"lineHeight": "x"}))
	if se := wantStatus(t, err, 422); !strings.Contains(se.Error(), "lineHeight") {
		t.Fatalf("error %q", se.Error())
	}
	_, _, err = c.EditTree(agentCtx(""), home, updateOp("legacy", map[string]any{"tag": "h9"}))
	if se := wantStatus(t, err, 422); !strings.Contains(se.Error(), "config.tag") || strings.Contains(se.Error(), "fontSize") {
		t.Fatalf("error %q", se.Error())
	}
	// Nor can it swap the legacy bad value for another bad value.
	_, _, err = c.EditTree(agentCtx(""), home, updateOp("legacy", map[string]any{"fontSize": "19px"}))
	if se := wantStatus(t, err, 422); !strings.Contains(se.Error(), "fontSize") {
		t.Fatalf("error %q", se.Error())
	}
	// A new block of an unknown type is rejected.
	_, _, err = c.EditTree(agentCtx(""), home, insertOp(blocks.Block{Type: "retired-block", Visible: true}))
	wantStatus(t, err, 422)
}

func TestStoredPatternIssuesDoNotBlockSaves(t *testing.T) {
	c, repo := newTestCore(t)
	ctx := context.Background()
	patterns := `[{"id":"pat-1","name":"Old","mode":"home","block":{"id":"p1","type":"text","visible":true,"order":0,"config":{"fontSize":"18px"}}}]`
	if err := repo.SetSetting(ctx, "block_patterns", patterns); err != nil {
		t.Fatal(err)
	}
	if _, err := c.PutSettings(adminCtx(), map[string]json.RawMessage{"block_patterns": json.RawMessage(patterns)}, ""); err != nil {
		t.Fatalf("admin save of stored patterns: %v", err)
	}
	bad := strings.Replace(patterns, `"fontSize":"18px"`, `"fontSize":"18px","tag":"h9"`, 1)
	_, err := c.PutSettings(adminCtx(), map[string]json.RawMessage{"block_patterns": json.RawMessage(bad)}, "")
	wantStatus(t, err, 422)
}

// I2 round 4: a tolerated hard issue must not switch off the unknown-key
// check, or an agent can add keys a template prints raw. imgWidth/imgHeight
// are known now (positive integers), so a string there fails its type.
func TestToleratedHardIssueKeepsUnknownKeyCheck(t *testing.T) {
	c, repo := newTestCore(t)
	ctx := context.Background()
	stored := `[{"id":"img","type":"image","visible":true,"order":0,"config":{"src":"/uploads/a.webp","aspectRatio":4,"legacyKey":1}}]`
	if err := repo.SetSetting(ctx, "home_sections", stored); err != nil {
		t.Fatal(err)
	}
	home := TreeRef{Section: "home_sections"}
	// The block's own issues stay tolerated.
	if _, _, err := c.EditTree(agentCtx(""), home, updateOp("img", map[string]any{"alt": "A photo"})); err != nil {
		t.Fatalf("patch beside the tolerated issues: %v", err)
	}
	_, _, err := c.EditTree(agentCtx(""), home, updateOp("img", map[string]any{
		"imgWidth": `1" onerror="alert(1)`, "imgHeight": "2", "bogus": 1}))
	se := wantStatus(t, err, 422)
	for _, want := range []string{"home_sections[0].config.bogus: unknown key",
		"home_sections[0].config.imgWidth: must be integer", "home_sections[0].config.imgHeight: must be integer"} {
		if !strings.Contains(se.Error(), want) {
			t.Errorf("error %q lacks %q", se.Error(), want)
		}
	}
	if strings.Contains(se.Error(), "legacyKey") || strings.Contains(se.Error(), "aspectRatio") {
		t.Errorf("stored issues reported: %q", se.Error())
	}
}
