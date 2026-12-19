package handlers

import (
	"log"
	"net/url"
	"os"
	"strings"
	"sync"
)

// placeholderSiteURL is the site URL config.yaml seeds on first boot. A
// stored URL that is still this one (or empty) was never set by the owner.
const placeholderSiteURL = "https://yourblog.com"

// isPlaceholderSiteURL reports whether stored is empty or the seeded
// placeholder, ignoring a trailing slash and the case of scheme and host.
func isPlaceholderSiteURL(stored string) bool {
	s := strings.TrimRight(strings.TrimSpace(stored), "/")
	return s == "" || strings.EqualFold(s, placeholderSiteURL)
}

// badSiteURLLogged remembers the invalid SITE_URL values already logged, so
// each one is reported once rather than on every read.
var badSiteURLLogged sync.Map

// normalizeSiteURL trims whitespace and trailing slashes from a SITE_URL
// value and returns it if it is an absolute http(s) URL with a host, or ""
// (logging once per value) otherwise.
func normalizeSiteURL(env string) string {
	v := strings.TrimRight(strings.TrimSpace(env), "/")
	if v == "" {
		return ""
	}
	u, err := url.Parse(v)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		if _, seen := badSiteURLLogged.LoadOrStore(env, true); !seen {
			log.Printf("[site url] ignoring SITE_URL %q: not an absolute http(s) URL", env)
		}
		return ""
	}
	return v
}

// hostSiteURL is the site URL the host passes in $SITE_URL, normalized, or
// "" when it is unset or invalid.
func hostSiteURL() string {
	return normalizeSiteURL(os.Getenv("SITE_URL"))
}

// resolveSiteURL returns the effective site URL: the stored one, unless it
// is empty or still the placeholder and env holds a valid URL. A URL the
// owner typed always wins.
func resolveSiteURL(stored, env string) string {
	if !isPlaceholderSiteURL(stored) {
		return stored
	}
	if v := normalizeSiteURL(env); v != "" {
		return v
	}
	return stored
}

// effectiveSiteURL resolves stored against $SITE_URL.
func effectiveSiteURL(stored string) string {
	return resolveSiteURL(stored, os.Getenv("SITE_URL"))
}

// siteRebuildStamp is what the startup rebuild check compares: the site
// source fingerprint, the Turnstile site key and, when set, the host's
// SITE_URL. Without SITE_URL it keeps the older "fp|key" format, so an
// upgrade alone doesn't force a rebuild.
func siteRebuildStamp(fp, turnstileKey, siteURL string) string {
	s := fp + "|" + turnstileKey
	if siteURL != "" {
		s += "|" + siteURL
	}
	return s
}
