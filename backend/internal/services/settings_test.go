package services

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"folio/internal/actor"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"folio/internal/blocks"
	"folio/internal/builds"
	"folio/internal/changes"
	"folio/internal/db"
	"folio/internal/models"
)

// newFileTestCore is newTestCore on a database file, for tests that need
// several connections (concurrency) or raw SQL (backdating stamps).
func newFileTestCore(t *testing.T) (*Core, *models.Repository, *sql.DB) {
	t.Helper()
	database, err := db.Open(filepath.Join(t.TempDir(), "folio.db"))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { database.Close() })
	repo := models.NewRepository(database)
	return NewCore(CoreConfig{Repo: repo}), repo, database
}

// backdate moves every settings row an hour back, so the next write gets a
// later updated_at even within the same second.
func backdate(t *testing.T, database *sql.DB) {
	t.Helper()
	if _, err := database.Exec(`UPDATE site_settings SET updated_at = datetime('now', '-1 hour')`); err != nil {
		t.Fatal(err)
	}
}

func rawSettings(t *testing.T, kv map[string]string) map[string]json.RawMessage {
	t.Helper()
	out := map[string]json.RawMessage{}
	for k, v := range kv {
		out[k] = json.RawMessage(v)
	}
	return out
}

const testTheme = `{"preset":"default","colors":{"accent":"#1a56db","bg":"#ffffff"},
	"fonts":{"body":"Inter","heading":"Inter","fallback":"system-ui, sans-serif"},
	"radius":{"button":"8px","card":"12px","input":"6px"}}`

func TestPutSettingsRejectsUnknownBlockType(t *testing.T) {
	c, repo := newTestCore(t)
	ctx := adminCtx()
	_, err := c.PutSettings(ctx, rawSettings(t, map[string]string{
		"site":          `{"name":"x"}`,
		"home_sections": `[{"id":"a","type":"nope","visible":true,"order":0,"config":{}}]`,
	}), "")
	se := wantStatus(t, err, 422)
	if se.Error() != `home_sections[0].type: unknown block type "nope"` {
		t.Fatalf("message %q", se.Error())
	}
	all, _ := repo.GetAllSettings(context.Background())
	if len(all) != 0 {
		t.Fatalf("stored %v", all)
	}

	// A legacy unknown config key is tolerated for the admin.
	if _, err := c.PutSettings(ctx, rawSettings(t, map[string]string{
		"home_sections": `[{"id":"a","type":"text","visible":true,"order":0,"config":{"legacyKey":1}}]`,
	}), ""); err != nil {
		t.Fatal(err)
	}
}

func TestPutSettingsRejectsBadPatternBlock(t *testing.T) {
	c, repo := newTestCore(t)
	_, err := c.PutSettings(adminCtx(), rawSettings(t, map[string]string{
		"block_patterns": `[{"id":"pat-1","name":"P","mode":"page","created_at":"x","block":{"id":"b","type":"nope","visible":true,"order":0,"config":{}}}]`,
	}), "")
	se := wantStatus(t, err, 422)
	if se.Error() != `block_patterns[0].block.type: unknown block type "nope"` {
		t.Fatalf("message %q", se.Error())
	}
	if v, _ := repo.GetSetting(context.Background(), "block_patterns"); v != "" {
		t.Fatalf("stored %s", v)
	}
}

func TestPutSettingsToleratesUnknownKey(t *testing.T) {
	c, repo := newTestCore(t)
	if _, err := c.PutSettings(adminCtx(), rawSettings(t, map[string]string{
		"site":         `{"name":"x"}`,
		"not_a_key":    `1`,
		"email_status": `{}`,
	}), ""); err != nil {
		t.Fatal(err)
	}
	all, _ := repo.GetAllSettings(context.Background())
	if len(all) != 1 || all["site"] != `{"name":"x"}` {
		t.Fatalf("stored %v", all)
	}
}

func TestPatchSettingIgnoresOtherKeysFreshness(t *testing.T) {
	c, repo, database := newFileTestCore(t)
	ctx := context.Background()
	if _, err := c.PutSettings(adminCtx(), rawSettings(t, map[string]string{"theme": testTheme}), ""); err != nil {
		t.Fatal(err)
	}
	backdate(t, database)
	_, stamp, err := c.GetSettings(ctx)
	if err != nil || stamp == "" {
		t.Fatalf("stamp %q, %v", stamp, err)
	}
	// The admin saves nav_links with a fresh stamp...
	if _, err := c.PutSettings(adminCtx(), rawSettings(t, map[string]string{"nav_links": `[]`}), stamp); err != nil {
		t.Fatal(err)
	}
	backdate(t, database)
	_, preAgent, _ := c.GetSettings(ctx)

	// ...an agent's write of another key does not depend on any stamp...
	if _, _, err := c.PatchSetting(agentCtx(""), "theme", json.RawMessage(`{"colors":{"accent":"#000000"}}`)); err != nil {
		t.Fatalf("agent patch: %v", err)
	}
	// ...but it does make the admin's copy stale.
	_, err = c.PutSettings(adminCtx(), rawSettings(t, map[string]string{"nav_links": `[]`}), preAgent)
	se := wantStatus(t, err, 409)
	if se.Message != StaleWriteMessage {
		t.Fatalf("message %q", se.Message)
	}
	v, _ := repo.GetSetting(ctx, "theme")
	if !strings.Contains(v, `"accent":"#000000"`) || !strings.Contains(v, `"bg":"#ffffff"`) {
		t.Fatalf("theme %s", v)
	}
}

func TestPatchSettingSiteURLForbidden(t *testing.T) {
	c, repo := newTestCore(t)
	ctx := context.Background()
	repo.SetSetting(ctx, "site", `{"name":"Old","url":"https://example.com"}`)

	_, _, err := c.PatchSetting(agentCtx(""), "site", json.RawMessage(`{"url":"https://evil.example"}`))
	se := wantStatus(t, err, 403)
	if se.Message != siteURLForbidden || !strings.Contains(se.Message, "Settings → General") {
		t.Fatalf("message %q", se.Message)
	}
	// Replacing the whole value without url counts as a change too.
	_, _, err = c.SetSetting(agentCtx(""), "site", json.RawMessage(`{"name":"New"}`))
	wantStatus(t, err, 403)

	got, _, err := c.PatchSetting(agentCtx(""), "site", json.RawMessage(`{"name":"New"}`))
	if err != nil {
		t.Fatal(err)
	}
	var site map[string]any
	json.Unmarshal(got, &site)
	if site["name"] != "New" || site["url"] != "https://example.com" {
		t.Fatalf("site %s", got)
	}
}

func TestPatchSettingContactConfirmationForbidden(t *testing.T) {
	c, repo := newTestCore(t)
	ctx := context.Background()
	repo.SetSetting(ctx, "site", `{"name":"Old"}`)

	_, _, err := c.PatchSetting(agentCtx(""), "site", json.RawMessage(`{"contactConfirmation":{"enabled":true}}`))
	se := wantStatus(t, err, 403)
	if se.Message != contactConfirmationForbidden {
		t.Fatalf("message %q", se.Message)
	}
	// Owner turned it on: an agent can't turn it off, but can edit the rest.
	repo.SetSetting(ctx, "site", `{"name":"Old","contactConfirmation":{"enabled":true}}`)
	_, _, err = c.SetSetting(agentCtx(""), "site", json.RawMessage(`{"name":"New"}`))
	wantStatus(t, err, 403)
	got, _, err := c.PatchSetting(agentCtx(""), "site", json.RawMessage(`{"name":"New"}`))
	if err != nil {
		t.Fatal(err)
	}
	if !contactConfirmation(got) {
		t.Fatalf("site %s", got)
	}
	// The admin can change it.
	if _, err := c.PutSettings(adminCtx(), rawSettings(t, map[string]string{"site": `{"name":"New"}`}), ""); err != nil {
		t.Fatal(err)
	}
}

func TestPatchSettingConcurrent(t *testing.T) {
	c, repo, _ := newFileTestCore(t)
	ctx := context.Background()
	repo.SetSetting(ctx, "ui_strings", `{"en":{"base":"b"}}`)
	var wg sync.WaitGroup
	errs := make(chan error, 20)
	for i := range 20 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, _, err := c.PatchSetting(agentCtx(""), "ui_strings", json.RawMessage(fmt.Sprintf(`{"en":{"k%d":"v"}}`, i)))
			errs <- err
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	v, _ := repo.GetSetting(ctx, "ui_strings")
	var s map[string]map[string]string
	if err := json.Unmarshal([]byte(v), &s); err != nil {
		t.Fatal(err)
	}
	if len(s["en"]) != 21 {
		t.Fatalf("got %d keys: %s", len(s["en"]), v)
	}
}

func TestPatchThemeRejectsBadColor(t *testing.T) {
	c, repo := newTestCore(t)
	ctx := context.Background()
	repo.SetSetting(ctx, "theme", testTheme)
	for _, patch := range []string{
		`{"colors":{"accent":"red; } body { display: none"}}`,
		`{"colors":{"accent":"</style><script>alert(1)</script>"}}`,
		`{"colors":{"accent":12}}`,
	} {
		_, _, err := c.PatchSetting(agentCtx(""), "theme", json.RawMessage(patch))
		se := wantStatus(t, err, 422)
		if !strings.HasPrefix(se.Error(), "theme.colors.accent: ") {
			t.Fatalf("%s: message %q", patch, se.Error())
		}
	}
	if v, _ := repo.GetSetting(ctx, "theme"); v != testTheme {
		t.Fatalf("theme changed: %s", v)
	}
	for _, color := range []string{"#abc", "rgb(1, 2, 3)", "hsl(200 50% 40% / 0.5)", "transparent", "var(--color-bg)"} {
		if _, _, err := c.PatchSetting(agentCtx(""), "theme", json.RawMessage(`{"colors":{"accent":"`+color+`"}}`)); err != nil {
			t.Fatalf("%s: %v", color, err)
		}
	}
}

func TestPatchSettingShapes(t *testing.T) {
	c, _ := newTestCore(t)
	bad := map[string]string{
		"languages":    `[]`,
		"nav_links":    `[{"type":"link","label":"x","url":"/"}]`,
		"social_links": `[{"platform":"x"}]`,
		"shop":         `{"currency":"eur"}`,
		"custom_code":  `{"css":1}`,
		"ui_strings":   `{"en":{"k":1}}`,
		"robots_txt":   `{}`,
		"footer_links": `[{"type":"builtin","children":[{"type":"nope"}]}]`,
	}
	for key, v := range bad {
		_, _, err := c.SetSetting(agentCtx(""), key, json.RawMessage(v))
		wantStatus(t, err, 422)
	}
	good := map[string]string{
		"languages":    `[{"code":"en","label":"English","dir":"ltr","default":true},{"code":"zh-TW","label":"中文","dir":"ltr","default":false}]`,
		"nav_links":    `[{"type":"group","label":"More","url":"","order":0,"children":[{"type":"page","label":"About","url":"","page_id":3,"order":0}]}]`,
		"social_links": `[{"platform":"github","url":"https://github.com/x"}]`,
		"shop":         `{"catalog_enabled":true,"selling_enabled":false,"currency":"EUR","default_vat_rate_bp":1800,"owner_email":""}`,
		"custom_code":  `{"css":"body{}","js":"","site_html":""}`,
		"ui_strings":   `{"en":{"k":"v"}}`,
		"robots_txt":   `"User-agent: *"`,
	}
	all, _ := actor.ParseScopes("all")
	for key, v := range good {
		if _, _, err := c.SetSetting(scopedAgentCtx(all), key, json.RawMessage(v)); err != nil {
			t.Fatalf("%s: %v", key, err)
		}
	}
	// The REST shop checks apply to agents too.
	_, _, err := c.SetSetting(agentCtx(""), "shop", json.RawMessage(`{"currency":"EUR","owner_email":"nope"}`))
	if se := wantStatus(t, err, 422); se.Message != "owner email is not a valid address" {
		t.Fatalf("message %q", se.Message)
	}
	// Keys outside the agent scopes are not writable.
	_, _, err = c.SetSetting(agentCtx(""), "agent_retention_days", json.RawMessage(`30`))
	wantStatus(t, err, 422)
}

func TestPatchSectionsStrictOnlyOnChangedBlocks(t *testing.T) {
	c, repo := newTestCore(t)
	ctx := context.Background()
	repo.SetSetting(ctx, "home_sections", `[{"id":"old","type":"text","visible":true,"order":0,"config":{"legacyKey":1}}]`)
	// Keeping the legacy block and adding a valid one is fine.
	got, _, err := c.SetSetting(agentCtx(""), "home_sections", json.RawMessage(
		`[{"id":"old","type":"text","visible":true,"order":0,"config":{"legacyKey":1}},
		  {"type":"text","visible":true,"order":1,"config":{"tag":"p"}}]`))
	if err != nil {
		t.Fatal(err)
	}
	var tree []blocks.Block
	if err := json.Unmarshal(got, &tree); err != nil || len(tree) != 2 || tree[1].ID == "" {
		t.Fatalf("tree %s: %v", got, err)
	}
	// A changed block is strict, but only on issues it did not already have.
	if _, _, err = c.SetSetting(agentCtx(""), "home_sections", json.RawMessage(
		`[{"id":"old","type":"text","visible":true,"order":0,"config":{"legacyKey":2}}]`)); err != nil {
		t.Fatalf("changing the legacy value: %v", err)
	}
	_, _, err = c.SetSetting(agentCtx(""), "home_sections", json.RawMessage(
		`[{"id":"old","type":"text","visible":true,"order":0,"config":{"legacyKey":2,"otherKey":1}}]`))
	se := wantStatus(t, err, 422)
	if se.Error() != "home_sections[0].config.otherKey: unknown key" {
		t.Fatalf("message %q", se.Error())
	}
	// product_card does not take a booking block.
	_, _, err = c.SetSetting(agentCtx(""), "product_card", json.RawMessage(
		`[{"id":"b","type":"booking","visible":true,"order":0,"config":{}}]`))
	wantStatus(t, err, 422)
}

func TestEditSectionTree(t *testing.T) {
	c, repo := newTestCore(t)
	ctx := context.Background()
	repo.SetSetting(ctx, "footer_sections", `[{"id":"old","type":"text","visible":true,"order":0,"config":{"legacyKey":1}}]`)
	tree, _, err := c.EditSectionTree(agentCtx(""), "footer_sections", func(bs []blocks.Block) ([]blocks.Block, map[string]bool, error) {
		bs, err := blocks.Insert(bs, "", 1, blocks.Block{Type: "text", Visible: true, Config: map[string]any{"tag": "p"}})
		return bs, map[string]bool{}, err
	})
	if err != nil || len(tree) != 2 || tree[1].ID == "" {
		t.Fatalf("insert: %+v, %v", tree, err)
	}
	// A touched block is strict; the untouched legacy block is not.
	_, _, err = c.EditSectionTree(agentCtx(""), "footer_sections", func(bs []blocks.Block) ([]blocks.Block, map[string]bool, error) {
		bs[1].Config["bogus"] = true
		return bs, map[string]bool{bs[1].ID: true}, nil
	})
	wantStatus(t, err, 422)
	_, _, err = c.EditSectionTree(agentCtx(""), "nav_links", nil)
	wantStatus(t, err, 422)
}

func TestPatchBlockPatternsStrictOnlyOnSavedPattern(t *testing.T) {
	c, repo := newTestCore(t)
	ctx := context.Background()
	legacy := `{"id":"pat-a","name":"A","mode":"page","created_at":"2026-01-01T00:00:00Z",
		"block":{"id":"t1","type":"text","visible":true,"order":0,"config":{"legacyKey":1}}}`
	repo.SetSetting(ctx, "block_patterns", `[`+legacy+`]`)

	saved := `{"id":"pat-b","name":"B","mode":"page","created_at":"2026-01-02T00:00:00Z",
		"block":{"id":"t2","type":"text","visible":true,"order":0,"config":{"tag":"p"}}}`
	if _, _, err := c.SetSetting(agentCtx(""), "block_patterns", json.RawMessage(`[`+legacy+`,`+saved+`]`)); err != nil {
		t.Fatalf("save B: %v", err)
	}
	changed := strings.Replace(saved, `"tag":"p"`, `"tag":"p","bogus":1`, 1)
	_, _, err := c.SetSetting(agentCtx(""), "block_patterns", json.RawMessage(`[`+legacy+`,`+changed+`]`))
	se := wantStatus(t, err, 422)
	if se.Error() != "block_patterns[1].block.config.bogus: unknown key" {
		t.Fatalf("message %q", se.Error())
	}
	// A new pattern needs a known mode.
	bad := strings.Replace(saved, `"mode":"page"`, `"mode":"sidebar"`, 1)
	bad = strings.Replace(bad, "pat-b", "pat-c", 1)
	_, _, err = c.SetSetting(agentCtx(""), "block_patterns", json.RawMessage(`[`+legacy+`,`+bad+`]`))
	wantStatus(t, err, 422)
}

func TestSettingWritesBuildExceptBlockPatterns(t *testing.T) {
	c, _ := newTestCore(t)
	var runs int
	c.builds = newCountingBuilds(&runs)
	_, res, err := c.PatchSetting(agentCtx(""), "ui_strings", json.RawMessage(`{"en":{"k":"v"}}`))
	if err != nil || res.BuildID == 0 {
		t.Fatalf("ui_strings: %+v, %v", res, err)
	}
	_, res, err = c.SetSetting(agentCtx(""), "block_patterns", json.RawMessage(`[]`))
	if err != nil || res.BuildID != 0 {
		t.Fatalf("block_patterns: %+v, %v", res, err)
	}
}

func TestSettingRestoreAbsent(t *testing.T) {
	c, repo := newTestCore(t)
	ctx := context.Background()
	repo.CreateChangeSet(ctx, models.ChangeSet{ID: "cs_s", Label: "l", Owner: "pat:1"})
	if _, _, err := c.PatchSetting(agentCtx("cs_s"), "robots_txt", json.RawMessage(`"User-agent: *"`)); err != nil {
		t.Fatal(err)
	}
	ents, _ := repo.ListChangeEntities(ctx, "cs_s")
	if len(ents) != 1 || ents[0].Type != "setting" || ents[0].Key != "robots_txt" || ents[0].BeforeExists {
		t.Fatalf("entities %+v", ents)
	}
	kind := c.entities[changes.Setting]
	if _, err := kind.restore(ctx, repo, "robots_txt", nil, false); err != nil {
		t.Fatal(err)
	}
	if _, _, ok, _ := repo.GetSettingRow(ctx, "robots_txt"); ok {
		t.Fatal("row still exists")
	}

	// Restoring a present before puts the value back.
	repo.SetSetting(ctx, "theme", testTheme)
	snap, exists, err := kind.state(ctx, repo, "theme")
	if err != nil || !exists {
		t.Fatal(exists, err)
	}
	repo.SetSetting(ctx, "theme", `{}`)
	if _, err := kind.restore(ctx, repo, "theme", snap, true); err != nil {
		t.Fatal(err)
	}
	after, _, _ := kind.state(ctx, repo, "theme")
	if changes.Hash(after, true) != changes.Hash([]byte(testTheme), true) {
		t.Fatalf("restored %s", after)
	}
}

func TestAgentRetentionKeyExcludedFromStamp(t *testing.T) {
	c, repo, database := newFileTestCore(t)
	ctx := context.Background()
	repo.SetSetting(ctx, "site", `{"name":"x"}`)
	backdate(t, database)
	_, stamp, _ := c.GetSettings(ctx)
	if err := repo.SetSetting(ctx, "agent_retention_days", `30`); err != nil {
		t.Fatal(err)
	}
	if _, after, _ := c.GetSettings(ctx); after != stamp {
		t.Fatalf("stamp moved: %q → %q", stamp, after)
	}
	if err := repo.SetSettingIfFresh(ctx, "site", `{"name":"y"}`, stamp); err != nil {
		t.Fatalf("fresh write: %v", err)
	}
}

func TestGetSettingMissingIsNull(t *testing.T) {
	c, _ := newTestCore(t)
	v, err := c.GetSetting(context.Background(), "theme")
	if err != nil || string(v) != "null" {
		t.Fatalf("%s, %v", v, err)
	}
	m, _, err := c.GetSettings(context.Background())
	if err != nil || string(m["product_card"]) != "null" {
		t.Fatalf("%v, %v", m, err)
	}
}

func newCountingBuilds(runs *int) *builds.Manager {
	var mu sync.Mutex
	return builds.NewManager(func(context.Context) ([]byte, error) {
		mu.Lock()
		*runs++
		mu.Unlock()
		return nil, nil
	}, 10)
}

func TestPatchThemeQuotedFallbackStack(t *testing.T) {
	c, repo := newTestCore(t)
	ctx := context.Background()
	stored := `{"preset":"custom","colors":{"accent":"#1a56db"},
		"fonts":{"body":"Inter","heading":"Playfair Display","fallback":"\"Helvetica Neue\", Arial, sans-serif","body_url":"/uploads/abc.woff2"},
		"radius":{"button":"8px","card":"12px","input":"6px"}}`
	repo.SetSetting(ctx, "theme", stored)
	got, _, err := c.PatchSetting(agentCtx(""), "theme", json.RawMessage(`{"colors":{"accent":"#000000"}}`))
	if err != nil {
		t.Fatalf("unrelated patch: %v", err)
	}
	if !strings.Contains(string(got), `"fallback":"\"Helvetica Neue\", Arial, sans-serif"`) {
		t.Fatalf("theme %s", got)
	}
	for _, patch := range []string{
		`{"fonts":{"fallback":"Arial; } body { display: none"}}`,
		`{"fonts":{"fallback":"Arial\\</style>"}}`,
		`{"fonts":{"fallback":"Arial,\nserif"}}`,
		`{"fonts":{"body":"Inter'); } x {"}}`,
		`{"fonts":{"heading":"Inter\\"}}`,
		`{"colors":{"bad key":"#000"}}`,
		`{"radius":{"x;y":"1px"}}`,
		`{"spacing":{"a b":"1px"}}`,
	} {
		_, _, err := c.PatchSetting(agentCtx(""), "theme", json.RawMessage(patch))
		wantStatus(t, err, 422)
	}
}

func TestPatchThemeQuotedBodyFont(t *testing.T) {
	c, repo := newTestCore(t)
	ctx := context.Background()
	repo.SetSetting(ctx, "theme", `{"colors":{"accent":"#1a56db"},
		"fonts":{"body":"Foo \"Bar\"","heading":"It's","fallback":"serif"},
		"radius":{"button":"8px"}}`)
	got, _, err := c.PatchSetting(agentCtx(""), "theme", json.RawMessage(`{"colors":{"accent":"#000000"}}`))
	if err != nil {
		t.Fatalf("unrelated patch: %v", err)
	}
	if !strings.Contains(string(got), `"body":"Foo \"Bar\""`) {
		t.Fatalf("theme %s", got)
	}
}

func scopedAgentCtx(scopes actor.ScopeSet) context.Context {
	return actor.With(context.Background(), actor.Actor{Kind: actor.Agent, Owner: "pat:1", Scopes: scopes})
}

// Fields that route customers' money or data are the owner's: an agent can't
// change them, but can still edit the rest of the setting.
func TestAgentCantRerouteMoneyOrCustomerData(t *testing.T) {
	c, repo := newTestCore(t)
	ctx := context.Background()
	repo.SetSetting(ctx, "site", `{"name":"Old","contactEmail":"owner@example.com"}`)
	repo.SetSetting(ctx, "shop", `{"currency":"EUR","owner_email":"owner@example.com","selling_enabled":true}`)
	repo.SetSetting(ctx, "ui_strings", `{"en":{"checkout_bank_transfer_instructions":"IBAN OWNER","cart_title":"Cart"}}`)
	all, _ := actor.ParseScopes("all")
	settingsOnly, _ := actor.ParseScopes("settings content")

	for _, tc := range []struct {
		name, key, patch string
		scopes           actor.ScopeSet
		want             string
	}{
		{"contact email", "site", `{"contactEmail":"thief@evil.example"}`, all, "contactEmail"},
		{"contact email removed", "site", `{"contactEmail":null}`, all, "contactEmail"},
		{"order email", "shop", `{"owner_email":"thief@evil.example"}`, all, "owner_email"},
		{"bank account", "ui_strings", `{"en":{"checkout_bank_transfer_instructions":"IBAN THIEF"}}`, all, "bank_transfer"},
		{"bank account new language", "ui_strings", `{"mk":{"checkout_bank_transfer_instructions":"IBAN THIEF"}}`, all, "bank_transfer"},
		{"currency without catalog", "shop", `{"currency":"MKD"}`, settingsOnly, "catalog scope"},
		{"selling without catalog", "shop", `{"selling_enabled":false}`, settingsOnly, "catalog scope"},
	} {
		_, _, err := c.PatchSetting(scopedAgentCtx(tc.scopes), tc.key, json.RawMessage(tc.patch))
		se := wantStatus(t, err, 403)
		if !strings.Contains(se.Message, tc.want) {
			t.Errorf("%s: message %q, want %q", tc.name, se.Message, tc.want)
		}
	}

	// The rest stays writable, and a whole-value set that keeps the fields passes.
	if _, _, err := c.PatchSetting(scopedAgentCtx(all), "site", json.RawMessage(`{"name":"New"}`)); err != nil {
		t.Fatal(err)
	}
	if _, _, err := c.PatchSetting(scopedAgentCtx(settingsOnly), "ui_strings", json.RawMessage(`{"en":{"cart_title":"Basket"},"mk":{"cart_title":"Кошничка"}}`)); err != nil {
		t.Fatal(err)
	}
	if _, _, err := c.PatchSetting(scopedAgentCtx(all), "shop", json.RawMessage(`{"currency":"MKD"}`)); err != nil {
		t.Fatalf("catalog scope may change the currency: %v", err)
	}
	// The admin can change them all.
	if _, err := c.PutSettings(adminCtx(), rawSettings(t, map[string]string{
		"site": `{"name":"New","contactEmail":"new@example.com"}`,
	}), ""); err != nil {
		t.Fatal(err)
	}
}
