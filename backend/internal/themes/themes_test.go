package themes

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// TestPresetsMatchRepoThemes keeps the embedded copies equal to the repo-root
// themes/*.json and the preset names equal to the admin's PRESETS.
func TestPresetsMatchRepoThemes(t *testing.T) {
	files, err := filepath.Glob("../../../themes/*.json")
	if err != nil || len(files) == 0 {
		t.Fatalf("repo themes: %v (%d files)", err, len(files))
	}
	var repoNames []string
	for _, f := range files {
		name := strings.TrimSuffix(filepath.Base(f), ".json")
		repoNames = append(repoNames, name)
		raw, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		got, ok := Get(name)
		if !ok {
			t.Errorf("preset %q is not embedded", name)
			continue
		}
		var want, have any
		if err := json.Unmarshal(raw, &want); err != nil {
			t.Fatalf("%s: %v", f, err)
		}
		if err := json.Unmarshal(got, &have); err != nil {
			t.Fatalf("embedded %s: %v", name, err)
		}
		if !reflect.DeepEqual(want, have) {
			t.Errorf("embedded preset %q differs from %s: copy it into internal/themes/presets/", name, f)
		}
	}
	slices.Sort(repoNames)
	if !slices.Equal(Presets(), repoNames) {
		t.Errorf("Presets() = %v, repo themes = %v", Presets(), repoNames)
	}

	src, err := os.ReadFile("../../../admin/src/pages/admin/SettingsPage.tsx")
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`const PRESETS = \[([^\]]*)\]`).FindSubmatch(src)
	if m == nil {
		t.Fatal("PRESETS not found in SettingsPage.tsx")
	}
	var adminNames []string
	for _, q := range regexp.MustCompile(`"([^"]+)"`).FindAllSubmatch(m[1], -1) {
		adminNames = append(adminNames, string(q[1]))
	}
	slices.Sort(adminNames)
	if !slices.Equal(Presets(), adminNames) {
		t.Errorf("Presets() = %v, admin PRESETS = %v", Presets(), adminNames)
	}
}

func TestGetUnknown(t *testing.T) {
	if _, ok := Get("neon"); ok {
		t.Error("Get(neon) found a preset")
	}
}
