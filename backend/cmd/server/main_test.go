package main

import (
	"encoding/json"
	"testing"

	"folio/internal/emails"
)

func TestBackfillUIStrings_AddsOnlyMissingEnglishKeys(t *testing.T) {
	defaults := `{"en":{"a":"A","b":"B","c":"C"}}`
	stored := `{"en":{"a":"Mine","b":""},"mk":{"a":"Мое"}}`

	out, changed := backfillUIStrings(stored, defaults)
	if !changed {
		t.Fatal("changed = false, want true")
	}
	var got map[string]map[string]string
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatal(err)
	}
	want := map[string]map[string]string{
		"en": {"a": "Mine", "b": "", "c": "C"},
		"mk": {"a": "Мое"},
	}
	for lang, kv := range want {
		if len(got[lang]) != len(kv) {
			t.Fatalf("%s = %v, want %v", lang, got[lang], kv)
		}
		for k, v := range kv {
			if got[lang][k] != v {
				t.Errorf("%s.%s = %q, want %q", lang, k, got[lang][k], v)
			}
		}
	}

	if again, changed := backfillUIStrings(out, defaults); changed || again != out {
		t.Errorf("second backfill changed = %v, want no change", changed)
	}
	if out, changed := backfillUIStrings("not json", defaults); changed || out != "not json" {
		t.Errorf("broken setting: got %q, %v; want it unchanged", out, changed)
	}
}

func TestDefaultUIStringsIsValidJSON(t *testing.T) {
	var m map[string]map[string]string
	if err := json.Unmarshal([]byte(defaultUIStrings), &m); err != nil || len(m["en"]) == 0 {
		t.Fatalf("defaultUIStrings: %v (%d keys)", err, len(m["en"]))
	}
}

// The emails' English strings are seeded with the same values.
func TestDefaultUIStringsHaveEmailDefaults(t *testing.T) {
	var m map[string]map[string]string
	if err := json.Unmarshal([]byte(defaultUIStrings), &m); err != nil {
		t.Fatal(err)
	}
	for k, v := range emails.Defaults {
		if m["en"][k] != v {
			t.Errorf("defaultUIStrings[%q] = %q, emails.Defaults has %q", k, m["en"][k], v)
		}
	}
}
