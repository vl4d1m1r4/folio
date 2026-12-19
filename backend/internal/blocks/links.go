package blocks

import (
	"fmt"
	"regexp"
	"sort"
	"strconv"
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

// LinkRefs returns the well-formed link references held by URL fields (keys
// naming a url, href or link, as ScriptHits sees them) anywhere in v
// (decoded JSON; path names it).
func LinkRefs(path string, v any) []RefHit {
	var out []RefHit
	walkStrings(path, "", v, func(p, key, s string) {
		if !isURLKey(key) {
			return
		}
		if ref, ok := ParseLinkRef(s); ok {
			out = append(out, RefHit{p, s, ref})
		}
	})
	return out
}

// NewLinkRefs returns the references of next whose value prev does not hold.
func NewLinkRefs(path string, next, prev any) []RefHit {
	old := map[string]bool{}
	for _, h := range LinkRefs(path, prev) {
		old[h.Value] = true
	}
	var out []RefHit
	for _, h := range LinkRefs(path, next) {
		if !old[h.Value] {
			out = append(out, h)
		}
	}
	return out
}

func blockRefHits(b *Block, p string) []RefHit {
	out := LinkRefs(p+".config", map[string]any(b.Config))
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
		out = append(out, LinkRefs(p+".translations."+lang, fields)...)
	}
	return out
}
