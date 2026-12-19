package handlers

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/labstack/echo/v4"
)

func TestResolveSiteURL(t *testing.T) {
	cases := []struct {
		name, stored, env, want string
	}{
		{"placeholder uses SITE_URL", "https://yourblog.com", "https://shop.example.com", "https://shop.example.com"},
		{"placeholder with slash and caps", "HTTPS://YourBlog.com/", "https://shop.example.com", "https://shop.example.com"},
		{"empty uses SITE_URL", "", "https://shop.example.com", "https://shop.example.com"},
		{"blank uses SITE_URL", "   ", "https://shop.example.com", "https://shop.example.com"},
		{"custom stored URL wins", "https://mine.example.org", "https://shop.example.com", "https://mine.example.org"},
		{"placeholder path is custom", "https://yourblog.com/blog", "https://shop.example.com", "https://yourblog.com/blog"},
		{"SITE_URL trimmed", "https://yourblog.com", "  https://shop.example.com/  ", "https://shop.example.com"},
		{"http SITE_URL ok", "", "http://localhost:8080", "http://localhost:8080"},
		{"SITE_URL without scheme ignored", "https://yourblog.com", "shop.example.com", "https://yourblog.com"},
		{"SITE_URL bad scheme ignored", "https://yourblog.com", "ftp://shop.example.com", "https://yourblog.com"},
		{"SITE_URL without host ignored", "", "https://", ""},
		{"unset keeps stored placeholder", "https://yourblog.com", "", "https://yourblog.com"},
		{"unset keeps stored custom", "https://mine.example.org", "", "https://mine.example.org"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := resolveSiteURL(tc.stored, tc.env); got != tc.want {
				t.Errorf("resolveSiteURL(%q, %q) = %q, want %q", tc.stored, tc.env, got, tc.want)
			}
		})
	}
}

func getSiteConfig(t *testing.T, h *PublicHandler) map[string]any {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/config/site", nil)
	rec := httptest.NewRecorder()
	if err := h.GetSiteConfig(echo.New().NewContext(req, rec)); err != nil {
		t.Fatalf("handler error: %v", err)
	}
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d (body %s)", rec.Code, rec.Body.String())
	}
	var out map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("decode: %v (body %s)", err, rec.Body.String())
	}
	return out
}

func TestGetSiteConfigEffectiveURL(t *testing.T) {
	h, repo := newCustomCodeTestHandler(t)
	ctx := context.Background()
	set := func(v string) {
		t.Helper()
		if err := repo.SetSetting(ctx, "site", v); err != nil {
			t.Fatal(err)
		}
	}

	set(`{"name":"Shop","url":"https://yourblog.com","tags":["a"]}`)
	t.Setenv("SITE_URL", "https://shop.example.com/")
	out := getSiteConfig(t, h)
	if out["url"] != "https://shop.example.com" {
		t.Errorf("url = %v, want SITE_URL", out["url"])
	}
	if out["name"] != "Shop" {
		t.Errorf("name = %v, other fields must be kept", out["name"])
	}
	// Applied when read, never written: the stored value stays the placeholder.
	if raw, _ := repo.GetSetting(ctx, "site"); raw != `{"name":"Shop","url":"https://yourblog.com","tags":["a"]}` {
		t.Errorf("stored site changed: %s", raw)
	}

	// A domain change follows on the next read.
	t.Setenv("SITE_URL", "https://new.example.com")
	if out := getSiteConfig(t, h); out["url"] != "https://new.example.com" {
		t.Errorf("url = %v after SITE_URL change", out["url"])
	}

	set(`{"name":"Shop","url":"https://mine.example.org"}`)
	if out := getSiteConfig(t, h); out["url"] != "https://mine.example.org" {
		t.Errorf("url = %v, the owner's URL must win", out["url"])
	}

	set(`{"name":"Shop","url":"https://yourblog.com"}`)
	t.Setenv("SITE_URL", "")
	if out := getSiteConfig(t, h); out["url"] != "https://yourblog.com" {
		t.Errorf("url = %v without SITE_URL, want the stored value", out["url"])
	}
}

func TestGetSiteConfigEffectiveURLFallback(t *testing.T) {
	h, _ := newCustomCodeTestHandler(t) // no "site" setting: config.yaml values
	h.cfg.Site.Name = "Cfg"
	h.cfg.Site.URL = "https://yourblog.com"
	t.Setenv("SITE_URL", "https://shop.example.com")
	out := getSiteConfig(t, h)
	if out["url"] != "https://shop.example.com" || out["name"] != "Cfg" {
		t.Errorf("fallback = %v", out)
	}
	if h.cfg.Site.URL != "https://yourblog.com" {
		t.Errorf("cfg mutated: %q", h.cfg.Site.URL)
	}
}

func TestSiteRebuildStamp(t *testing.T) {
	base := siteRebuildStamp("fp", "key", "")
	if base != "fp|key" {
		t.Errorf("stamp without SITE_URL = %q, want the pre-SITE_URL format fp|key", base)
	}
	a := siteRebuildStamp("fp", "key", "https://a.example.com")
	b := siteRebuildStamp("fp", "key", "https://b.example.com")
	if a == base || b == base || a == b {
		t.Errorf("stamps must differ per SITE_URL: %q %q %q", base, a, b)
	}
	if again := siteRebuildStamp("fp", "key", "https://a.example.com"); again != a {
		t.Errorf("same inputs gave %q then %q", a, again)
	}
}

func TestHostSiteURL(t *testing.T) {
	t.Setenv("SITE_URL", " https://shop.example.com/ ")
	if got := hostSiteURL(); got != "https://shop.example.com" {
		t.Errorf("hostSiteURL = %q", got)
	}
	t.Setenv("SITE_URL", "not a url")
	if got := hostSiteURL(); got != "" {
		t.Errorf("hostSiteURL = %q for an invalid SITE_URL, want empty", got)
	}
	t.Setenv("SITE_URL", "")
	if got := hostSiteURL(); got != "" {
		t.Errorf("hostSiteURL = %q when unset", got)
	}
}
