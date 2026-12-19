// Package siteurl resolves the instance's canonical URL: the OAuth issuer,
// the base of the MCP resource (<canonical>/mcp) and the URL the admin shows
// under "Connect an agent". It is never derived from Host or X-Forwarded-*.
package siteurl

import (
	"context"
	"encoding/json"
	"log"
	"net/url"
	"os"
	"strings"
	"sync"

	"folio/internal/models"
)

// Placeholder is the site URL config.yaml seeds on first boot. A URL that is
// still this one (or empty) was never set by the owner.
const Placeholder = "https://yourblog.com"

// Normalize trims whitespace and trailing slashes and returns the result if
// it is an absolute http(s) URL with a host and no userinfo, query or
// fragment, else "".
func Normalize(raw string) string {
	v := strings.TrimRight(strings.TrimSpace(raw), "/")
	if v == "" {
		return ""
	}
	u, err := url.Parse(v)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" ||
		u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || strings.Contains(v, "#") {
		return ""
	}
	return v
}

// IsPlaceholder reports whether s is empty or the seeded placeholder,
// ignoring surrounding space, a trailing slash and case.
func IsPlaceholder(s string) bool {
	v := strings.TrimRight(strings.TrimSpace(s), "/")
	return v == "" || strings.EqualFold(v, Placeholder)
}

// Canonical picks the canonical URL: env (normalized) when it is a valid
// URL, otherwise stored (normalized). source is "env" or "setting". ok is
// false when the result is empty or the placeholder ("not configured").
func Canonical(env, stored string) (u, source string, ok bool) {
	if v := Normalize(env); v != "" {
		return v, "env", !IsPlaceholder(v)
	}
	v := Normalize(stored)
	return v, "setting", !IsPlaceholder(v)
}

// badEnvLogged remembers the invalid SITE_URL values already logged, so
// each is reported once rather than on every request.
var badEnvLogged sync.Map

// Resolve reads $SITE_URL and the stored site.url and returns Canonical of
// them. A stored setting that can't be read counts as empty.
func Resolve(ctx context.Context, repo *models.Repository) (u, source string, ok bool) {
	env := os.Getenv("SITE_URL")
	if strings.TrimSpace(env) != "" && Normalize(env) == "" {
		if _, seen := badEnvLogged.LoadOrStore(env, true); !seen {
			log.Printf("[site url] ignoring SITE_URL %q: not an absolute http(s) URL", env)
		}
	}
	var site struct {
		URL string `json:"url"`
	}
	if raw, err := repo.GetSetting(ctx, "site"); err == nil && raw != "" {
		_ = json.Unmarshal([]byte(raw), &site)
	}
	return Canonical(env, site.URL)
}
