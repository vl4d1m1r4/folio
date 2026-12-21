package services

import (
	"context"
	"encoding/json"
	"strconv"
	"testing"

	"folio/internal/actor"
	"folio/internal/changes"
	"folio/internal/models"
)

// legacySections holds a text block with a config key no schema knows, as
// older admin versions stored.
const legacySections = `[{"id":"text-1","type":"text","visible":true,"order":0,
	"config":{"tag":"p","content":"Hello","legacyKey":1}}]`

func pageWith(slug, sections string) models.Page {
	return models.Page{Translations: []models.PageTranslation{
		{LangCode: "en", Slug: slug, Title: "Page", Sections: json.RawMessage(sections)},
	}}
}

func adminCtx() context.Context {
	return actor.With(context.Background(), actor.Actor{Kind: actor.Admin})
}

func wantStatus(t *testing.T, err error, status int) *Error {
	t.Helper()
	se, ok := AsError(err)
	if !ok || se.Status != status {
		t.Fatalf("err = %v, want a service error with status %d", err, status)
	}
	return se
}

func knownAt(p *models.Page) string { return p.UpdatedAt.UTC().Format("2006-01-02 15:04:05") }

func TestAgentCreatePageStrict(t *testing.T) {
	c, _ := newTestCore(t)
	_, _, err := c.CreatePage(agentCtx(""), pageWith("about", legacySections))
	wantStatus(t, err, 422)

	// The same tree is tolerated for an admin.
	p, _, err := c.CreatePage(adminCtx(), pageWith("about", legacySections))
	if err != nil || p.ID == 0 {
		t.Fatalf("admin create: %+v, %v", p, err)
	}
}

func TestCreatePageRejectsUnknownBlockTypeForAdmin(t *testing.T) {
	c, _ := newTestCore(t)
	_, _, err := c.CreatePage(adminCtx(), pageWith("about", `[{"id":"x-1","type":"nope","visible":true,"order":0,"config":{}}]`))
	se := wantStatus(t, err, 422)
	if se.Error() != `translations[en].sections[0].type: unknown block type "nope"` {
		t.Fatalf("message %q", se.Error())
	}
}

func TestAgentCreatePageAssignsBlockIDs(t *testing.T) {
	c, repo := newTestCore(t)
	p, _, err := c.CreatePage(agentCtx(""), pageWith("about",
		`[{"type":"text","visible":true,"order":0,"config":{"tag":"p","content":"Hi"}}]`))
	if err != nil {
		t.Fatal(err)
	}
	stored, _ := repo.GetPageByID(context.Background(), p.ID)
	var bs []map[string]any
	if err := json.Unmarshal(stored.Translations[0].Sections, &bs); err != nil || len(bs) != 1 {
		t.Fatalf("sections %s: %v", stored.Translations[0].Sections, err)
	}
	if id, _ := bs[0]["id"].(string); id == "" {
		t.Fatalf("no id assigned: %s", stored.Translations[0].Sections)
	}
}

func TestPageSlugReservedForAgentsToo(t *testing.T) {
	if ReservedPageSlugError("/Products/") == "" || ReservedPageSlugError("shop") != "" {
		t.Fatal("ReservedPageSlugError")
	}
	c, _ := newTestCore(t)
	_, _, err := c.CreatePage(agentCtx(""), pageWith("products", `[]`))
	se := wantStatus(t, err, 422)
	if se.Message != `slug "products" is reserved for a built-in page` {
		t.Fatalf("message %q", se.Message)
	}
}

func TestAgentUpdatePageMetaToleratesLegacyBlocks(t *testing.T) {
	c, repo := newTestCore(t)
	ctx := context.Background()
	id, err := repo.CreatePage(ctx, pageWith("about", legacySections))
	if err != nil {
		t.Fatal(err)
	}
	p, _ := repo.GetPageByID(ctx, id)

	// Title only.
	p.Translations[0].Title = "About us"
	p2, _, err := c.UpdatePage(agentCtx(""), *p, knownAt(p))
	if err != nil {
		t.Fatalf("title change: %v", err)
	}
	// Publish only.
	p2.IsPublished = true
	p3, _, err := c.UpdatePage(agentCtx(""), *p2, knownAt(p2))
	if err != nil {
		t.Fatalf("publish: %v", err)
	}
	// Only the order changes (renumbering): still untouched.
	p3.Translations[0].Sections = json.RawMessage(`[{"id":"text-1","type":"text","visible":true,"order":3,
		"config":{"tag":"p","content":"Hello","legacyKey":1}}]`)
	p4, _, err := c.UpdatePage(agentCtx(""), *p3, knownAt(p3))
	if err != nil {
		t.Fatalf("order only: %v", err)
	}

	// Changing the block makes it strict, so its unknown keys now fail.
	p4.Translations[0].Sections = json.RawMessage(`[{"id":"text-1","type":"text","visible":true,"order":0,
		"config":{"tag":"p","content":"Changed","legacyKey":1,"otherKey":2}}]`)
	_, _, err = c.UpdatePage(agentCtx(""), *p4, knownAt(p4))
	se := wantStatus(t, err, 422)
	if se.Message == "" {
		t.Fatal("empty message")
	}
	// A new block next to the legacy one is strict as well.
	p4.Translations[0].Sections = json.RawMessage(`[{"id":"text-1","type":"text","visible":true,"order":0,
		"config":{"tag":"p","content":"Hello","legacyKey":1}},
		{"id":"text-2","type":"text","visible":true,"order":1,"config":{"tag":"p","bogus":true}}]`)
	_, _, err = c.UpdatePage(agentCtx(""), *p4, knownAt(p4))
	wantStatus(t, err, 422)
}

func TestUpdatePageStaleAndMissing(t *testing.T) {
	c, repo := newTestCore(t)
	ctx := context.Background()
	id, _ := repo.CreatePage(ctx, pageWith("about", `[]`))
	p, _ := repo.GetPageByID(ctx, id)
	_, _, err := c.UpdatePage(adminCtx(), *p, "2000-01-01 00:00:00")
	if se := wantStatus(t, err, 409); se.Message != StaleWriteMessage {
		t.Fatalf("message %q", se.Message)
	}
	p.ID = id + 100
	_, _, err = c.UpdatePage(adminCtx(), *p, knownAt(p))
	wantStatus(t, err, 404)
}

func TestPageStateRestore(t *testing.T) {
	c, repo := newTestCore(t)
	ctx := context.Background()
	id, err := repo.CreatePage(ctx, pageWith("about", legacySections))
	if err != nil {
		t.Fatal(err)
	}
	key := strconv.FormatInt(id, 10)
	kind := c.entities[changes.Page]
	snap, exists, err := kind.state(ctx, repo, key)
	if err != nil || !exists {
		t.Fatalf("state: %v %v", exists, err)
	}
	var probe map[string]any
	json.Unmarshal(snap, &probe)
	if _, ok := probe["updated_at"]; ok {
		t.Fatalf("state carries updated_at: %s", snap)
	}

	if err := repo.CreateChangeSet(ctx, models.ChangeSet{ID: "cs_p", Label: "l", Owner: "pat:1"}); err != nil {
		t.Fatal(err)
	}
	p, _ := repo.GetPageByID(ctx, id)
	p.Translations[0].Title = "Changed"
	p.Translations = append(p.Translations, models.PageTranslation{LangCode: "mk", Slug: "za-nas", Title: "За нас"})
	if _, _, err := c.UpdatePage(agentCtx("cs_p"), *p, knownAt(p)); err != nil {
		t.Fatal(err)
	}
	ents, _ := repo.ListChangeEntities(ctx, "cs_p")
	if len(ents) != 1 || ents[0].Key != key || ents[0].Type != "page" {
		t.Fatalf("entities: %+v", ents)
	}
	if changes.Hash(ents[0].Before, true) != changes.Hash(snap, true) {
		t.Fatalf("before %s, want %s", ents[0].Before, snap)
	}

	if _, err := kind.restore(ctx, repo, key, ents[0].Before, true); err != nil {
		t.Fatalf("restore: %v", err)
	}
	after, _, _ := kind.state(ctx, repo, key)
	if changes.Hash(after, true) != changes.Hash(snap, true) {
		t.Fatalf("restored %s, want %s", after, snap)
	}

	// Restoring "absent" deletes the page.
	if _, err := kind.restore(ctx, repo, key, nil, false); err != nil {
		t.Fatal(err)
	}
	if _, exists, _ := kind.state(ctx, repo, key); exists {
		t.Fatal("page still exists")
	}
}

func TestPageCreateAndDeleteTracked(t *testing.T) {
	c, repo := newTestCore(t)
	ctx := context.Background()
	repo.CreateChangeSet(ctx, models.ChangeSet{ID: "cs_c", Label: "l", Owner: "pat:1"})
	p, res, err := c.CreatePage(agentCtx("cs_c"), pageWith("about", `[]`))
	if err != nil || res.ChangeSetID != "cs_c" {
		t.Fatalf("create: %v %+v", err, res)
	}
	if _, err := c.DeletePage(agentCtx("cs_c"), p.ID); err != nil {
		t.Fatal(err)
	}
	ents, _ := repo.ListChangeEntities(ctx, "cs_c")
	if len(ents) != 1 || ents[0].BeforeExists || ents[0].AfterHash != "absent" {
		t.Fatalf("entities: %+v", ents)
	}
}
