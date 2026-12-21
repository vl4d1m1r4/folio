// Package themes holds the bundled theme presets, embedded copies of the
// repo-root themes/*.json (TestPresetsMatchRepoThemes keeps them equal).
package themes

import (
	"embed"
	"encoding/json"
	"path"
	"sort"
	"strings"
)

//go:embed presets/*.json
var presetFS embed.FS

var presets = load()

func load() map[string]json.RawMessage {
	entries, err := presetFS.ReadDir("presets")
	if err != nil {
		panic("themes: " + err.Error())
	}
	out := make(map[string]json.RawMessage, len(entries))
	for _, e := range entries {
		raw, err := presetFS.ReadFile(path.Join("presets", e.Name()))
		if err != nil {
			panic("themes: " + err.Error())
		}
		if !json.Valid(raw) {
			panic("themes: invalid JSON in " + e.Name())
		}
		out[strings.TrimSuffix(e.Name(), ".json")] = raw
	}
	return out
}

// Presets returns the preset names, sorted.
func Presets() []string {
	names := make([]string, 0, len(presets))
	for n := range presets {
		names = append(names, n)
	}
	sort.Strings(names)
	return names
}

// Get returns a preset's theme JSON.
func Get(name string) (json.RawMessage, bool) {
	raw, ok := presets[name]
	return raw, ok
}
