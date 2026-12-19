package blocks

import (
	"encoding/json"
	"os"
	"reflect"
	"testing"
)

func testRegistry(t *testing.T) *Registry {
	t.Helper()
	r, err := LoadFS(os.DirFS("testdata"))
	if err != nil {
		t.Fatalf("LoadFS: %v", err)
	}
	return r
}

func TestLoadFSTopLevelOnly(t *testing.T) {
	r := testRegistry(t)
	var got []string
	for _, ti := range r.Types() {
		got = append(got, ti.Type)
	}
	want := []string{"demo-box", "demo-text"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("Types() = %v, want %v", got, want)
	}
	if _, ok := r.Info("demo-setting"); ok {
		t.Fatal("schemas/settings/demo-setting.json must not be a block type")
	}
}

func TestRegistryInfo(t *testing.T) {
	r := testRegistry(t)
	ti, ok := r.Info("demo-box")
	if !ok {
		t.Fatal("demo-box missing")
	}
	if ti.Label != "Demo Box" || !ti.Children.Allowed || !reflect.DeepEqual(ti.Children.Types, []string{"*"}) {
		t.Fatalf("unexpected info: %+v", ti)
	}
	if !reflect.DeepEqual(ti.Modes, []Mode{ModeHome, ModePage}) || !reflect.DeepEqual(ti.Sections, []string{"home_sections"}) {
		t.Fatalf("modes/sections: %+v", ti)
	}
	if !reflect.DeepEqual(ti.Translatable, []string{"title"}) {
		t.Fatalf("translatable = %v", ti.Translatable)
	}
	text, _ := r.Info("demo-text")
	if text.Children.Allowed || !reflect.DeepEqual(text.Translatable, []string{"content"}) {
		t.Fatalf("demo-text info: %+v", text)
	}
	raw, ok := r.Schema("demo-text")
	if !ok || !json.Valid(raw) {
		t.Fatal("Schema(demo-text) should return the raw file")
	}
	if _, ok := r.Schema("nope"); ok {
		t.Fatal("Schema(nope) should be missing")
	}
}

func TestBlockRoundTripKeepsExtra(t *testing.T) {
	in := `{"id":"a","type":"demo-text","visible":true,"order":2,"config":{"tag":"h1"},"legacy":{"x":1}}`
	var b Block
	if err := json.Unmarshal([]byte(in), &b); err != nil {
		t.Fatal(err)
	}
	if b.ID != "a" || b.Order != 2 || !b.Visible || b.Config["tag"] != "h1" {
		t.Fatalf("decoded %+v", b)
	}
	if string(b.Extra["legacy"]) != `{"x":1}` {
		t.Fatalf("extra = %v", b.Extra)
	}
	out, err := json.Marshal(b)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(out, &m); err != nil {
		t.Fatal(err)
	}
	if _, ok := m["legacy"]; !ok {
		t.Fatalf("legacy key lost: %s", out)
	}
	for _, k := range []string{"name", "translations", "children"} {
		if _, ok := m[k]; ok {
			t.Fatalf("empty %q should be omitted: %s", k, out)
		}
	}
	b.Name = "Hero"
	b.Translations = map[string]map[string]any{"en": {"content": "Hi"}}
	b.Children = []Block{{ID: "c", Type: "demo-text", Config: map[string]any{}}}
	out, _ = json.Marshal(b)
	var back Block
	if err := json.Unmarshal(out, &back); err != nil {
		t.Fatal(err)
	}
	if back.Name != "Hero" || back.Translations["en"]["content"] != "Hi" || len(back.Children) != 1 || back.Children[0].ID != "c" {
		t.Fatalf("round trip lost fields: %s", out)
	}
}

func TestBlockMissingVisibleStaysVisible(t *testing.T) {
	var b Block
	if err := json.Unmarshal([]byte(`{"id":"a","type":"demo-text","config":{}}`), &b); err != nil {
		t.Fatal(err)
	}
	if !b.Visible {
		t.Fatal("a block without visible must decode as visible")
	}
	out, _ := json.Marshal(b)
	var m map[string]any
	_ = json.Unmarshal(out, &m)
	if m["visible"] != true {
		t.Fatalf("round trip wrote %s", out)
	}
	if err := json.Unmarshal([]byte(`{"id":"a","type":"demo-text","visible":false,"config":{}}`), &b); err != nil || b.Visible {
		t.Fatalf("explicit false must stay false: %+v %v", b, err)
	}
}

func TestBlockFloatOrderRejected(t *testing.T) {
	var b Block
	if err := json.Unmarshal([]byte(`{"id":"a","type":"demo-text","order":1.5,"config":{}}`), &b); err == nil {
		t.Fatal("a fractional order must be rejected")
	}
	if err := json.Unmarshal([]byte(`{"id":"a","type":"demo-text","order":2.0,"config":{}}`), &b); err != nil || b.Order != 2 {
		t.Fatalf("order 2.0: %+v %v", b, err)
	}
}

func TestValidateSetting(t *testing.T) {
	r := testRegistry(t)
	if err := r.ValidateSetting("demo-setting", []byte(`{"title":"x"}`)); err != nil {
		t.Fatal(err)
	}
	err := r.ValidateSetting("demo-setting", []byte(`{"title":1}`))
	if err == nil || err.Error() != "demo-setting.title: must be string, got number" {
		t.Fatalf("err = %v", err)
	}
	if err := r.ValidateSetting("demo-box", []byte(`{}`)); err == nil {
		t.Fatal("a block type is not a setting")
	}
}

func TestEmbeddedSettingSchemas(t *testing.T) {
	r := Default()
	for _, key := range []string{"site", "theme", "languages", "nav_links", "footer_links", "social_links", "shop", "custom_code", "ui_strings", "robots_txt"} {
		if _, ok := r.settings[settingName(key)]; !ok {
			t.Errorf("no schema for %s", key)
		}
	}
	// The seeded and bundled values must pass.
	for _, f := range []string{"../../../theme.json", "../../../themes/default.json", "../../../themes/dark.json", "../../../themes/minimal.json", "../../../themes/warm.json"} {
		raw, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if err := r.ValidateSetting("theme", raw); err != nil {
			t.Errorf("%s: %v", f, err)
		}
	}
	// What the admin's Theme tab can store: an uploaded font, a typed and
	// quoted fallback stack, extra colour keys.
	admin := `{"preset":"custom","colors":{"accent":"#1a56db","accent-hover":"#1747c4","nav-from":"#000000"},
		"fonts":{"body":"Open Sans","heading":"Playfair Display","fallback":"'Segoe UI', \"Helvetica Neue\", Arial, sans-serif","body_url":"/uploads/0b9c.woff2","heading_url":"/uploads/0b9d.woff2"},
		"radius":{"button":"0.5rem","card":"12px","input":"6px"},"_comment":"x"}`
	if err := r.ValidateSetting("theme", []byte(admin)); err != nil {
		t.Errorf("admin theme: %v", err)
	}
	seeded := map[string]string{
		"site":         `{"name":"My Blog","tagline":"Thoughts, ideas, and more.","url":"https://yourblog.com","bookingUrl":"","contactEmail":"","tags":null,"social":{}}`,
		"nav_links":    `[{"type":"builtin","label":"Home","url":"/","order":0},{"type":"builtin","label":"Articles","url":"/articles/","order":1}]`,
		"footer_links": `[{"type":"builtin","label":"Home","url":"/","order":0}]`,
		"social_links": `null`,
		"languages":    `[{"code":"en","label":"English","dir":"","default":true}]`,
	}
	for key, v := range seeded {
		if err := r.ValidateSetting(key, []byte(v)); err != nil {
			t.Errorf("seeded %s: %v", key, err)
		}
	}
}
