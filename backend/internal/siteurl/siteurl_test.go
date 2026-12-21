package siteurl

import (
	"context"
	"testing"

	"folio/internal/db"
	"folio/internal/models"
)

func TestCanonical(t *testing.T) {
	for _, tc := range []struct {
		name, env, stored string
		url, source       string
		ok                bool
	}{
		{"env wins", "https://env.example.com", "https://stored.example.com", "https://env.example.com", "env", true},
		{"env trailing slash trimmed", "  https://env.example.com/ ", "", "https://env.example.com", "env", true},
		{"invalid env ignored", "env.example.com", "https://stored.example.com", "https://stored.example.com", "setting", true},
		{"ftp env ignored", "ftp://env.example.com", "https://stored.example.com", "https://stored.example.com", "setting", true},
		{"placeholder not configured", "", "https://yourblog.com", "https://yourblog.com", "setting", false},
		{"placeholder caps and slash", "", "HTTPS://YourBlog.com/", "HTTPS://YourBlog.com", "setting", false},
		{"placeholder env not configured", "https://yourblog.com", "", "https://yourblog.com", "env", false},
		{"empty not configured", "", "", "", "setting", false},
		{"custom stored", "", "https://blog.example.org/", "https://blog.example.org", "setting", true},
		{"stored with path", "", "https://example.org/blog", "https://example.org/blog", "setting", true},
		{"env with query ignored", "https://env.example.com/?a=1", "https://stored.example.com", "https://stored.example.com", "setting", true},
		{"env with fragment ignored", "https://env.example.com/#x", "https://stored.example.com", "https://stored.example.com", "setting", true},
		{"env with empty query ignored", "https://env.example.com?", "https://stored.example.com", "https://stored.example.com", "setting", true},
		{"env with userinfo ignored", "https://u:p@env.example.com", "https://stored.example.com", "https://stored.example.com", "setting", true},
		{"stored with query not configured", "", "https://blog.example.org/?x", "", "setting", false},
	} {
		url, source, ok := Canonical(tc.env, tc.stored)
		if url != tc.url || source != tc.source || ok != tc.ok {
			t.Errorf("%s: Canonical(%q, %q) = (%q, %q, %v), want (%q, %q, %v)",
				tc.name, tc.env, tc.stored, url, source, ok, tc.url, tc.source, tc.ok)
		}
	}
}

func TestIsPlaceholder(t *testing.T) {
	for in, want := range map[string]bool{
		"":                          true,
		"https://yourblog.com":      true,
		"https://YOURBLOG.com/":     true,
		"https://yourblog.com/blog": false,
		"https://example.com":       false,
	} {
		if got := IsPlaceholder(in); got != want {
			t.Errorf("IsPlaceholder(%q) = %v", in, got)
		}
	}
}

func TestResolveCanonical(t *testing.T) {
	conn, err := db.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	repo := models.NewRepository(conn)
	ctx := context.Background()
	t.Setenv("SITE_URL", "")

	if _, _, ok := Resolve(ctx, repo); ok {
		t.Fatal("no site setting: want not configured")
	}
	if err := repo.SetSetting(ctx, "site", `{"name":"x","url":"https://stored.example.com/"}`); err != nil {
		t.Fatal(err)
	}
	if u, src, ok := Resolve(ctx, repo); u != "https://stored.example.com" || src != "setting" || !ok {
		t.Fatalf("stored: got %q %q %v", u, src, ok)
	}
	t.Setenv("SITE_URL", "https://env.example.com")
	if u, src, ok := Resolve(ctx, repo); u != "https://env.example.com" || src != "env" || !ok {
		t.Fatalf("env: got %q %q %v", u, src, ok)
	}
}
