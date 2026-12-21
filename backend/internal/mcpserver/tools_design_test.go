package mcpserver

import (
	"context"
	"encoding/json"
	"net/http"
	"regexp"
	"strings"
	"testing"
	"time"
)

// versionRead picks the version out of a read tool's result (get_links,
// get_custom_code, get_tree, …).
type versionRead struct {
	Version string `json:"version"`
}

type themeRead struct {
	Theme map[string]any `json:"theme"`
}

func (e *testEnv) setSetting(key, value string) {
	e.t.Helper()
	if err := e.repo.SetSetting(context.Background(), key, value); err != nil {
		e.t.Fatal(err)
	}
}

func (e *testEnv) stored(key string) string {
	e.t.Helper()
	v, err := e.repo.GetSetting(context.Background(), key)
	if err != nil {
		e.t.Fatal(err)
	}
	return v
}

func TestApplyPresetThenPatch(t *testing.T) {
	e := newEnv(t, 0, 0, nil)
	tok, _ := e.pat("design")
	cs := e.client(tok)

	presets := decode[struct {
		Presets []struct {
			Name   string            `json:"name"`
			Colors map[string]string `json:"colors"`
		} `json:"presets"`
	}](t, call(t, cs, "list_theme_presets", map[string]any{}))
	if len(presets.Presets) != 4 || presets.Presets[1].Name != "default" || presets.Presets[0].Colors["accent"] == "" {
		t.Fatalf("list_theme_presets = %+v", presets)
	}

	applied := decode[struct {
		ChangeSetID string         `json:"change_set_id"`
		BuildID     int64          `json:"build_id"`
		Theme       map[string]any `json:"theme"`
	}](t, call(t, cs, "apply_theme_preset", map[string]any{"name": "dark"}))
	if applied.ChangeSetID == "" || applied.BuildID == 0 || applied.Theme["preset"] != "dark" {
		t.Fatalf("apply_theme_preset = %+v", applied)
	}
	decode[themeRead](t, call(t, cs, "set_theme", map[string]any{"patch": map[string]any{"colors": map[string]any{"accent": "#ff0000"}}}))

	got := decode[themeRead](t, call(t, cs, "get_theme", map[string]any{}))
	colors, _ := got.Theme["colors"].(map[string]any)
	if got.Theme["preset"] != "dark" || colors["accent"] != "#ff0000" || colors["bg"] != "#0f0f1a" {
		t.Fatalf("get_theme = %+v", got.Theme)
	}

	res := call(t, cs, "apply_theme_preset", map[string]any{"name": "neon"})
	if !res.IsError || !strings.Contains(resultText(res), "dark") {
		t.Fatalf("unknown preset: %s", resultText(res))
	}
	res = call(t, cs, "set_theme", map[string]any{"patch": map[string]any{"fonts": map[string]any{"body": "Inter;}</style>"}}})
	if !res.IsError {
		t.Fatal("set_theme accepted a font name that breaks out of CSS")
	}
}

func TestSetLinksValidated(t *testing.T) {
	e := newEnv(t, 0, 0, nil)
	tok, _ := e.pat("design")
	cs := e.client(tok)

	navBase := decode[versionRead](t, call(t, cs, "get_links", map[string]any{"kind": "nav"})).Version
	res := call(t, cs, "set_links", map[string]any{"kind": "nav", "base_version": navBase, "links": []any{map[string]any{"type": "rocket", "label": "x"}}})
	if !res.IsError || !strings.Contains(resultText(res), "nav_links[0].type") {
		t.Fatalf("bad link type: %s", resultText(res))
	}
	if e.stored("nav_links") != "" {
		t.Fatal("rejected links were stored")
	}

	links := []any{map[string]any{"type": "builtin", "label": "Home", "url": "/"}}
	out := decode[struct {
		Kind    string `json:"kind"`
		Links   []any  `json:"links"`
		BuildID int64  `json:"build_id"`
	}](t, call(t, cs, "set_links", map[string]any{"kind": "footer", "base_version": decode[versionRead](t, call(t, cs, "get_links", map[string]any{"kind": "footer"})).Version, "links": links}))
	if out.Kind != "footer" || len(out.Links) != 1 || out.BuildID == 0 {
		t.Fatalf("set_links = %+v", out)
	}
	got := decode[struct {
		Links []map[string]any `json:"links"`
	}](t, call(t, cs, "get_links", map[string]any{"kind": "footer"}))
	if len(got.Links) != 1 || got.Links[0]["url"] != "/" {
		t.Fatalf("get_links = %+v", got)
	}

	res = call(t, cs, "get_links", map[string]any{"kind": "header"})
	if !res.IsError || !strings.Contains(resultText(res), "nav|footer|social") {
		t.Fatalf("bad kind: %s", resultText(res))
	}
}

func TestUpdateSettingsSiteURLRejected(t *testing.T) {
	e := newEnv(t, 0, 0, nil)
	e.setSetting("site", `{"title":"Blog","url":"https://ex.test"}`)
	tok, _ := e.pat("settings")
	cs := e.client(tok)

	res := call(t, cs, "update_settings", map[string]any{"key": "site", "patch": map[string]any{"url": "https://evil.test"}})
	if !res.IsError || !strings.Contains(resultText(res), "site.url") {
		t.Fatalf("site.url change: %s", resultText(res))
	}
	if !strings.Contains(e.stored("site"), "https://ex.test") {
		t.Fatalf("site = %s", e.stored("site"))
	}

	out := decode[struct {
		Key   string         `json:"key"`
		Value map[string]any `json:"value"`
	}](t, call(t, cs, "update_settings", map[string]any{"key": "site", "patch": map[string]any{"title": "New"}}))
	if out.Key != "site" || out.Value["title"] != "New" || out.Value["url"] != "https://ex.test" {
		t.Fatalf("update_settings = %+v", out)
	}
	got := decode[struct {
		Settings map[string]any `json:"settings"`
	}](t, call(t, cs, "get_settings", map[string]any{"keys": []string{"site"}}))
	if site, _ := got.Settings["site"].(map[string]any); site["title"] != "New" || len(got.Settings) != 1 {
		t.Fatalf("get_settings = %+v", got)
	}
}

func TestUpdateSettingsWrongKeyHint(t *testing.T) {
	e := newEnv(t, 0, 0, nil)
	tok, _ := e.pat("settings design")
	cs := e.client(tok)
	for key, want := range map[string][]string{
		"theme":         {"set_theme", "design"},
		"nav_links":     {"set_links", "design"},
		"home_sections": {"insert_block", "design"},
		"ui_strings":    {"set_ui_strings", "content"},
		"custom_code":   {"set_custom_code", "code"},
		"smtp":          {"site", "robots_txt"},
	} {
		res := call(t, cs, "update_settings", map[string]any{"key": key, "patch": map[string]any{}})
		for _, w := range want {
			if !res.IsError || !strings.Contains(resultText(res), w) {
				t.Errorf("update_settings(%s) = %q, want it to mention %q", key, resultText(res), w)
			}
		}
	}
	res := call(t, cs, "get_settings", map[string]any{"keys": []string{"theme"}})
	if !res.IsError || !strings.Contains(resultText(res), "get_theme") {
		t.Errorf("get_settings(theme) = %q", resultText(res))
	}
}

func TestSaveBlockPatternShape(t *testing.T) {
	e := newEnv(t, 0, 0, nil)
	tok, _ := e.pat("design")
	cs := e.client(tok)

	block := map[string]any{"id": "taken", "type": "container", "config": map[string]any{},
		"children": []any{map[string]any{"id": "taken", "type": "text", "config": map[string]any{"tag": "p", "content": "Hi"}}}}
	out := decode[struct {
		ChangeSetID string         `json:"change_set_id"`
		BuildID     int64          `json:"build_id"`
		Pattern     map[string]any `json:"pattern"`
	}](t, call(t, cs, "save_block_pattern", map[string]any{"name": "Card", "mode": "page", "block": block}))
	if out.BuildID != 0 || out.ChangeSetID == "" {
		t.Fatalf("save_block_pattern meta = %+v (want no build)", out)
	}

	var stored []map[string]any
	if err := json.Unmarshal([]byte(e.stored("block_patterns")), &stored); err != nil || len(stored) != 1 {
		t.Fatalf("stored = %s (%v)", e.stored("block_patterns"), err)
	}
	p := stored[0]
	if len(p) != 5 {
		t.Errorf("pattern keys = %v, want id, name, mode, created_at, block", p)
	}
	id, _ := p["id"].(string)
	if !regexp.MustCompile(`^pat-[0-9a-z]{12}$`).MatchString(id) || p["name"] != "Card" || p["mode"] != "page" {
		t.Errorf("pattern = %+v", p)
	}
	if _, err := time.Parse(time.RFC3339, p["created_at"].(string)); err != nil {
		t.Errorf("created_at: %v", err)
	}
	b := p["block"].(map[string]any)
	child := b["children"].([]any)[0].(map[string]any)
	if b["id"] == "taken" || child["id"] == "taken" || b["id"] == child["id"] || b["id"] == "" {
		t.Errorf("block ids not fresh and unique: %v, %v", b["id"], child["id"])
	}

	// With id, the pattern is replaced in place.
	decode[map[string]any](t, call(t, cs, "save_block_pattern", map[string]any{"id": id, "name": "Card 2", "mode": "page", "block": textBlock("x")}))
	list := decode[struct {
		Patterns []map[string]any `json:"patterns"`
	}](t, call(t, cs, "list_block_patterns", map[string]any{"mode": "page"}))
	if len(list.Patterns) != 1 || list.Patterns[0]["id"] != id || list.Patterns[0]["name"] != "Card 2" || list.Patterns[0]["created_at"] != p["created_at"] {
		t.Fatalf("after replace = %+v", list.Patterns)
	}
	list = decode[struct {
		Patterns []map[string]any `json:"patterns"`
	}](t, call(t, cs, "list_block_patterns", map[string]any{"mode": "home"}))
	if len(list.Patterns) != 0 {
		t.Fatalf("home patterns = %+v", list.Patterns)
	}

	res := call(t, cs, "save_block_pattern", map[string]any{"id": "pat-missing", "name": "X", "mode": "page", "block": textBlock("x")})
	if !res.IsError {
		t.Fatal("replacing a missing pattern succeeded")
	}
	res = call(t, cs, "save_block_pattern", map[string]any{"name": "X", "mode": "page",
		"block": map[string]any{"type": "text", "config": map[string]any{"tag": "p", "content": "x", "bogus": 1}}})
	if !res.IsError || !strings.Contains(resultText(res), "bogus") {
		t.Fatalf("strict pattern validation: %s", resultText(res))
	}
}

func TestSaveBlockPatternLegacyPatternsTolerated(t *testing.T) {
	e := newEnv(t, 0, 0, nil)
	e.setSetting("block_patterns", `[{"id":"pat-old","name":"Old","mode":"page","created_at":"2025-01-01T00:00:00.000Z","block":{"id":"t1","type":"text","visible":true,"order":0,"config":{"tag":"p","content":"Hi","legacyKey":true}}}]`)
	tok, _ := e.pat("design")
	decode[map[string]any](t, call(t, e.client(tok), "save_block_pattern", map[string]any{"name": "New", "mode": "page", "block": textBlock("x")}))
	var stored []map[string]any
	_ = json.Unmarshal([]byte(e.stored("block_patterns")), &stored)
	if len(stored) != 2 || stored[0]["id"] != "pat-old" || stored[1]["name"] != "New" {
		t.Fatalf("stored = %s", e.stored("block_patterns"))
	}
	if cfg := stored[0]["block"].(map[string]any)["config"].(map[string]any); cfg["legacyKey"] != true {
		t.Fatalf("legacy pattern changed: %v", cfg)
	}
}

// Moved from Task 18: set_theme exists only for design tokens.
func TestSetThemeScope(t *testing.T) {
	e := newEnv(t, 0, 0, nil)
	content, _ := e.pat("content")
	design, _ := e.pat("design")

	if toolNames(t, e.client(content))["set_theme"] {
		t.Error("content token lists set_theme")
	}
	status, _, body := e.raw(content, "", "tools/call", map[string]any{"name": "set_theme",
		"arguments": map[string]any{"patch": map[string]any{"colors": map[string]any{"accent": "#000000"}}}})
	if status != http.StatusOK || !strings.Contains(body, `unknown tool \"set_theme\"`) || !strings.Contains(body, `"error"`) {
		t.Fatalf("content token set_theme: %d %s", status, body)
	}
	e.setSetting("theme", `{"colors":{"accent":"#111111"},"fonts":{"body":"Inter"},"radius":{"card":"4px"}}`)
	decode[themeRead](t, call(t, e.client(design), "set_theme", map[string]any{"patch": map[string]any{"colors": map[string]any{"accent": "#000000"}}}))
}

func TestSetUIStringsUnknownKeySuggests(t *testing.T) {
	e := newEnv(t, 0, 0, nil)
	e.setSetting("languages", `[{"code":"en","label":"English","default":true},{"code":"mk","label":"Македонски"}]`)
	e.setSetting("ui_strings", `{"en":{"read_more":"Read more","search":"Search"}}`)
	tok, _ := e.pat("content")
	cs := e.client(tok)

	res := call(t, cs, "set_ui_strings", map[string]any{"patch": map[string]any{"mk": map[string]any{"read_mroe": "Прочитај"}}})
	if !res.IsError || !strings.Contains(resultText(res), "read_mroe") || !strings.Contains(resultText(res), `"read_more"`) {
		t.Fatalf("typo: %s", resultText(res))
	}
	res = call(t, cs, "set_ui_strings", map[string]any{"patch": map[string]any{"mk": map[string]any{"zzzzzzzzzz": "x"}}})
	if !res.IsError || strings.Contains(resultText(res), "did you mean") {
		t.Fatalf("far key: %s", resultText(res))
	}
	res = call(t, cs, "set_ui_strings", map[string]any{"patch": map[string]any{"mk": map[string]any{"search": 3}}})
	if !res.IsError {
		t.Fatal("non-string value accepted")
	}

	out := decode[struct {
		BuildID int64                        `json:"build_id"`
		Strings map[string]map[string]string `json:"strings"`
	}](t, call(t, cs, "set_ui_strings", map[string]any{"patch": map[string]any{"mk": map[string]any{"search": "Барај"}}}))
	if out.BuildID == 0 || out.Strings["mk"]["search"] != "Барај" || out.Strings["en"]["search"] != "Search" {
		t.Fatalf("set_ui_strings = %+v", out)
	}
	got := decode[struct {
		Strings map[string]map[string]string `json:"strings"`
	}](t, call(t, cs, "get_ui_strings", map[string]any{"lang": "mk"}))
	if len(got.Strings) != 1 || got.Strings["mk"]["search"] != "Барај" {
		t.Fatalf("get_ui_strings(mk) = %+v", got)
	}
}

func TestSetCustomCodeNeedsCodeScope(t *testing.T) {
	e := newEnv(t, 0, 0, nil)
	e.setSetting("custom_code", `{"css":"body{}","js":"","site_html":""}`)
	design, _ := e.pat("design")
	names := toolNames(t, e.client(design))
	if names["set_custom_code"] || names["get_custom_code"] {
		t.Error("design token lists the custom code tools")
	}

	tok, _ := e.pat("code")
	cs := e.client(tok)
	out := decode[struct {
		BuildID    int64             `json:"build_id"`
		CustomCode map[string]string `json:"custom_code"`
	}](t, call(t, cs, "set_custom_code", map[string]any{"js": "console.log(1)",
		"base_version": decode[versionRead](t, call(t, cs, "get_custom_code", map[string]any{})).Version}))
	if out.BuildID == 0 || out.CustomCode["css"] != "body{}" || out.CustomCode["js"] != "console.log(1)" {
		t.Fatalf("set_custom_code = %+v", out)
	}
	got := decode[struct {
		CustomCode map[string]string `json:"custom_code"`
	}](t, call(t, cs, "get_custom_code", map[string]any{}))
	if got.CustomCode["js"] != "console.log(1)" {
		t.Fatalf("get_custom_code = %+v", got)
	}
}
