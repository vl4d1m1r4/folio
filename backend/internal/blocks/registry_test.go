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
