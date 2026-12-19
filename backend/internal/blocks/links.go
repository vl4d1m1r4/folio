package blocks

import (
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// Link references. A link field (a button's href, an image's linkUrl, a
// hero or CTA band's cta_url, a nav link's url) may hold folio:page/<id>,
// folio:article/<id> or folio:product/<id> instead of a URL, optionally
// followed by #fragment. The site build resolves it per language
// (site/lib/links.js), so one shared value links each language to its own
// translation. A reference to something deleted renders as no link.

// LinkRefPattern is the JSON Schema pattern of a link field: any value that
// does not start with "folio:", or a well-formed reference. RE2 has no
// lookahead, hence the spelled-out prefixes.
const LinkRefPattern = `(?s)^(?:.{0,5}|(?:[^f]|f[^o]|fo[^l]|fol[^i]|foli[^o]|folio[^:]).*|folio:(?:page|article|product)/[1-9][0-9]*(?:#.*)?)$`

// LinkRefMessage is the issue message for a value that fails LinkRefPattern.
const LinkRefMessage = "a folio: link must be folio:page/<id>, folio:article/<id> or folio:product/<id>, optionally followed by #fragment"

var linkRefRE = regexp.MustCompile(`(?s)^folio:(page|article|product)/([1-9][0-9]{0,17})(?:#.*)?$`)

// LinkRef is a parsed link reference.
type LinkRef struct {
	Kind string // page, article or product
	ID   int64
}

// ParseLinkRef parses a link reference; ok is false for anything else.
func ParseLinkRef(s string) (LinkRef, bool) {
	m := linkRefRE.FindStringSubmatch(s)
	if m == nil {
		return LinkRef{}, false
	}
	id, err := strconv.ParseInt(m[2], 10, 64)
	if err != nil {
		return LinkRef{}, false
	}
	return LinkRef{Kind: m[1], ID: id}, true
}

// listTool names the agent tool that lists the ids of each kind.
var listTool = map[string]string{"page": "list_pages", "article": "list_articles", "product": "list_products"}

// RefHit is one link reference found in a value.
type RefHit struct {
	Path  string
	Value string
	Ref   LinkRef
}

// Issue is the error for a reference whose target does not exist.
func (h RefHit) Issue() Issue {
	return Issue{h.Path, fmt.Sprintf("%s links to %s %d, which does not exist (%s shows the ids)",
		h.Value, h.Ref.Kind, h.Ref.ID, listTool[h.Ref.Kind])}
}

func (h RefHit) key() string { return "ref\x00" + h.Value }

// BlockRefKeys are the block config keys the site resolves references in.
var BlockRefKeys = map[string]bool{"href": true, "cta_url": true, "linkUrl": true}

// NavRefKeys are the nav and footer link keys the site resolves references in.
var NavRefKeys = map[string]bool{"url": true}

// MisplacedRefMessage is the issue for a reference in a field the site
// doesn't resolve, where it would be output as a broken link.
const MisplacedRefMessage = "a folio: reference only works in a Button's href, an Image's linkUrl, a Hero or CTA band cta_url and a nav or footer link's url; put a URL here"

// LinkRefs returns the well-formed link references held by keys (key
// names) anywhere in v (decoded JSON; path names it).
func LinkRefs(path string, v any, keys map[string]bool) []RefHit {
	var out []RefHit
	walkStrings(path, "", v, func(p, key, s string) {
		if !keys[key] {
			return
		}
		if ref, ok := ParseLinkRef(s); ok {
			out = append(out, RefHit{p, s, ref})
		}
	})
	return out
}

// NewLinkRefs returns the references of next (in keys) whose value prev
// does not hold.
func NewLinkRefs(path string, next, prev any, keys map[string]bool) []RefHit {
	old := map[string]bool{}
	for _, h := range LinkRefs(path, prev, keys) {
		old[h.Value] = true
	}
	var out []RefHit
	for _, h := range LinkRefs(path, next, keys) {
		if !old[h.Value] {
			out = append(out, h)
		}
	}
	return out
}

// MisplacedRefs returns the values starting with "folio:" in URL fields
// (keys naming a url, href, link, src or image) other than allowed.
func MisplacedRefs(path string, v any, allowed map[string]bool) []RefHit {
	var out []RefHit
	walkStrings(path, "", v, func(p, key, s string) {
		if allowed[key] || !isURLKey(key) || !strings.HasPrefix(s, "folio:") {
			return
		}
		ref, _ := ParseLinkRef(s)
		out = append(out, RefHit{p, s, ref})
	})
	return out
}

// NewMisplacedRefs is MisplacedRefs for the values prev does not hold.
func NewMisplacedRefs(path string, next, prev any, allowed map[string]bool) []Issue {
	old := map[string]bool{}
	for _, h := range MisplacedRefs(path, prev, allowed) {
		old[h.Value] = true
	}
	var out []Issue
	for _, h := range MisplacedRefs(path, next, allowed) {
		if !old[h.Value] {
			out = append(out, Issue{h.Path, MisplacedRefMessage})
		}
	}
	return out
}

// blockStrings calls collect on the block's config and on each language's
// translations (sorted), with their paths.
func blockStrings[T any](b *Block, p string, collect func(path string, v any) []T) []T {
	out := collect(p+".config", map[string]any(b.Config))
	langs := make([]string, 0, len(b.Translations))
	for lang := range b.Translations {
		langs = append(langs, lang)
	}
	sort.Strings(langs)
	for _, lang := range langs {
		fields := map[string]any{}
		for k, v := range b.Translations[lang] {
			fields[k] = v
		}
		out = append(out, collect(p+".translations."+lang, fields)...)
	}
	return out
}

func blockRefHits(b *Block, p string) []RefHit {
	return blockStrings(b, p, func(path string, v any) []RefHit { return LinkRefs(path, v, BlockRefKeys) })
}

func blockMisplacedRefs(b *Block, p string) []RefHit {
	return blockStrings(b, p, func(path string, v any) []RefHit { return MisplacedRefs(path, v, BlockRefKeys) })
}
