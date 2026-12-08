package handlers

import (
	"fmt"
	"strings"
)

// Slugs a custom page may not use: each is the address of a built-in site
// page (/<lang>/<slug>/index.html), and two templates writing the same file
// make the whole site build fail. Keep in sync with site/lib/reservedSlugs.js.
var builtInPageSlugs = map[string]bool{
	"articles":    true,
	"contact":     true,
	"unsubscribe": true,
	"products":    true,
	"search":      true,
}

func normalizeSlug(slug string) string {
	return strings.ToLower(strings.Trim(strings.TrimSpace(slug), "/"))
}

// reservedPageSlugError returns the 422 message when slug belongs to a built-in page.
func reservedPageSlugError(slug string) string {
	if builtInPageSlugs[normalizeSlug(slug)] {
		return fmt.Sprintf("slug %q is reserved for a built-in page", slug)
	}
	return ""
}

// reservedItemSlugError returns the 422 message when an article or product
// slug would overwrite its listing page (/<lang>/articles/index.html).
func reservedItemSlugError(slug string) string {
	if normalizeSlug(slug) == "index" {
		return fmt.Sprintf("slug %q is reserved for the listing page", slug)
	}
	return ""
}
