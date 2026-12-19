package services

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"folio/internal/blocks"
)

func linkButton(href string) blocks.Block {
	return blocks.Block{Type: "button", Visible: true, Config: map[string]any{"label": "Go", "href": href}}
}

// An agent may link to a page, article or product by reference, but only to
// one that exists; the admin is not checked.
func TestAgentLinkRefsMustExist(t *testing.T) {
	c, repo := newTestCore(t)
	ctx := context.Background()
	id, err := repo.CreatePage(ctx, pageWith("about", `[]`))
	if err != nil {
		t.Fatal(err)
	}
	home, page := TreeRef{Section: "home_sections"}, TreeRef{PageID: id, Lang: "en"}
	good := fmt.Sprintf("folio:page/%d#team", id)

	for _, ref := range []TreeRef{home, page} {
		if _, _, err := c.EditTree(agentCtx(""), ref, insertOp(linkButton(good))); err != nil {
			t.Fatalf("existing page ref: %v", err)
		}
		_, _, err := c.EditTree(agentCtx(""), ref, insertOp(linkButton("folio:article/999")))
		se := wantStatus(t, err, 422)
		if !strings.Contains(se.Error(), "folio:article/999 links to article 999, which does not exist") {
			t.Fatalf("error = %q", se.Error())
		}
	}
	_, err = c.PutSettings(agentCtx(""), map[string]json.RawMessage{"footer_sections": json.RawMessage(
		`[{"id":"f","type":"image","visible":true,"order":0,"config":{"src":"/uploads/a.webp","alt":"A","linkUrl":"folio:product/5"}}]`)}, "")
	wantStatus(t, err, 422)

	_, _, err = c.SetSetting(agentCtx(""), "nav_links", json.RawMessage(`[{"type":"external","label":"X","url":"folio:page/999"}]`))
	if se := wantStatus(t, err, 422); !strings.Contains(se.Error(), "nav_links[0].url") {
		t.Fatalf("error = %q", se.Error())
	}
	navOK := fmt.Sprintf(`[{"type":"group","label":"G","children":[{"type":"external","label":"About","url":%q}]}]`, good)
	if _, _, err := c.SetSetting(agentCtx(""), "nav_links", json.RawMessage(navOK)); err != nil {
		t.Fatalf("nav ref: %v", err)
	}
	_, _, err = c.SetSetting(agentCtx(""), "nav_links", json.RawMessage(`[{"type":"external","label":"X","url":"folio:pages/1"}]`))
	if se := wantStatus(t, err, 422); !strings.Contains(se.Error(), blocks.LinkRefMessage) {
		t.Fatalf("error = %q", se.Error())
	}

	// References work only in the fields the site resolves.
	_, _, err = c.SetSetting(agentCtx(""), "social_links", json.RawMessage(`[{"platform":"x","url":"folio:page/1"}]`))
	if se := wantStatus(t, err, 422); !strings.Contains(se.Error(), blocks.MisplacedRefMessage) {
		t.Fatalf("error = %q", se.Error())
	}
	video := blocks.Block{Type: "video", Visible: true, Config: map[string]any{"url": good}}
	_, _, err = c.EditTree(agentCtx(""), home, insertOp(video))
	if se := wantStatus(t, err, 422); !strings.Contains(se.Error(), blocks.MisplacedRefMessage) {
		t.Fatalf("error = %q", se.Error())
	}

	// The admin may store a dangling ref (the site renders no link).
	if _, _, err := c.EditTree(adminCtx(), home, insertOp(linkButton("folio:product/42"))); err != nil {
		t.Fatalf("admin: %v", err)
	}
	// ...and an agent editing that block for something else isn't blocked by it.
	tree, err := c.GetTree(ctx, home)
	if err != nil {
		t.Fatal(err)
	}
	last := tree.Blocks[len(tree.Blocks)-1]
	if _, _, err := c.EditTree(agentCtx(""), home, updateOp(last.ID, map[string]any{"label": "Shop"})); err != nil {
		t.Fatalf("edit next to a dangling ref: %v", err)
	}
}
