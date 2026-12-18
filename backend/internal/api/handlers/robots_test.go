package handlers

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"folio/internal/db"
	"folio/internal/models"
)

func newRobotsRepo(t *testing.T) *models.Repository {
	t.Helper()
	database, err := db.Open(":memory:")
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { database.Close() })
	return models.NewRepository(database)
}

func getRobots(t *testing.T, repo *models.Repository) (content string, isDefault bool) {
	t.Helper()
	rec := call(t, RobotsConfig(repo), http.MethodGet, "/api/v1/config/robots", nil, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d (body %s)", rec.Code, rec.Body.String())
	}
	var out struct {
		Content   string `json:"content"`
		IsDefault bool   `json:"is_default"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("decode: %v", err)
	}
	return out.Content, out.IsDefault
}

func setRobots(t *testing.T, repo *models.Repository, text string) {
	t.Helper()
	raw, _ := json.Marshal(text)
	if err := repo.SetSetting(t.Context(), "robots_txt", string(raw)); err != nil {
		t.Fatalf("set setting: %v", err)
	}
}

func TestRobotsConfigDefault(t *testing.T) {
	content, isDefault := getRobots(t, newRobotsRepo(t))
	if !isDefault || content != DefaultRobotsTxt {
		t.Errorf("got is_default=%v content=%q, want default", isDefault, content)
	}
}

func TestRobotsConfigOverride(t *testing.T) {
	repo := newRobotsRepo(t)
	want := "User-agent: *\nDisallow:\n"
	setRobots(t, repo, want)
	content, isDefault := getRobots(t, repo)
	if isDefault || content != want {
		t.Errorf("got is_default=%v content=%q", isDefault, content)
	}
	rec := call(t, RobotsConfig(repo), http.MethodGet, "/api/v1/config/robots", nil, nil)
	var out struct {
		Default string `json:"default"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if out.Default != DefaultRobotsTxt {
		t.Errorf("default = %q, want DefaultRobotsTxt", out.Default)
	}
}

func TestRobotsConfigBlankOverrideUsesDefault(t *testing.T) {
	repo := newRobotsRepo(t)
	setRobots(t, repo, "   \n")
	content, isDefault := getRobots(t, repo)
	if !isDefault || content != DefaultRobotsTxt {
		t.Errorf("got is_default=%v content=%q, want default", isDefault, content)
	}
}

func TestDefaultRobotsTxtContents(t *testing.T) {
	for _, want := range []string{
		"User-agent: GPTBot\nDisallow: /", "User-agent: CCBot", "User-agent: AhrefsBot",
		"Disallow: /admin/", "Disallow: /api/", "Disallow: /shop/",
		"Disallow: /*/cart.html", "Disallow: /*/checkout.html", "Disallow: /*/order.html", "Disallow: /*/search/",
	} {
		if !strings.Contains(DefaultRobotsTxt, want) {
			t.Errorf("default missing %q", want)
		}
	}
	for _, bad := range []string{"Googlebot", "Bingbot", "DuckDuckBot", "YandexBot", "Sitemap:"} {
		if strings.Contains(DefaultRobotsTxt, bad) {
			t.Errorf("default must not contain %q", bad)
		}
	}
	for _, line := range strings.Split(DefaultRobotsTxt, "\n") {
		if strings.TrimSpace(line) == "User-agent: Applebot" {
			t.Error("default must not block Applebot")
		}
	}
}

func TestSettingsKeysIncludeRobots(t *testing.T) {
	h, _ := newSettingsTestHandler(t)
	want := "User-agent: *\nDisallow: /private/\n"
	rec := call(t, h.PutSettings, http.MethodPut, "/admin/settings", map[string]any{"robots_txt": want}, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("put status = %d (body %s)", rec.Code, rec.Body.String())
	}
	rec = call(t, h.GetSettings, http.MethodGet, "/admin/settings", nil, nil)
	var got map[string]json.RawMessage
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	var s string
	if err := json.Unmarshal(got["robots_txt"], &s); err != nil || s != want {
		t.Errorf("robots_txt = %s, want %q", got["robots_txt"], want)
	}
}
