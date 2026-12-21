package blocks

import (
	"fmt"
	"sort"
	"strings"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// HTML normalization. The public site renders some fields unescaped and
// side by side, so a field that leaves the browser's parser mid-comment or
// inside an <iframe> can make the next field's attribute text into markup.
// Checking each field alone can't see that; normalizing can: a field parsed
// as a fragment and serialized again leaves the parser where it found it
// (every element it opens is closed, no comment or raw-text element is left
// open, attribute values are quoted and escaped). The output is not free of
// comment-closer text: a tag name such as <x--> survives, and could end a
// comment already open before the field, but what follows it is the field's
// own well-formed, checked markup.

// htmlFields lists, per block type, the config (and translation) keys the
// site renders as HTML.
var htmlFields = map[string][]string{
	"text":       {"content"},
	"rich-text":  {"content"},
	"image-text": {"body"},
}

// NormalizeHTML parses s as an HTML fragment in a <body>, drops comments
// and serializes the result. A string without "<" can't open anything and
// is returned as is. NormalizeHTML(NormalizeHTML(s)) == NormalizeHTML(s).
func NormalizeHTML(s string) (string, error) {
	if !strings.Contains(s, "<") {
		return s, nil
	}
	nodes, err := html.ParseFragment(strings.NewReader(s), &html.Node{Type: html.ElementNode, Data: "body", DataAtom: atom.Body})
	if err != nil {
		return "", err
	}
	var b strings.Builder
	for _, n := range nodes {
		if n.Type == html.CommentNode {
			continue
		}
		dropComments(n)
		if err := html.Render(&b, n); err != nil {
			return "", err
		}
	}
	return b.String(), nil
}

func dropComments(n *html.Node) {
	for c := n.FirstChild; c != nil; {
		next := c.NextSibling
		if c.Type == html.CommentNode {
			n.RemoveChild(c)
		} else {
			dropComments(c)
		}
		c = next
	}
}

// HTMLValues returns the HTML field values of every block of bs, keyed by
// block (BlockKey) and field, for NormalizeBlocks' prev.
func HTMLValues(bs []Block) map[string]string {
	out := map[string]string{}
	var walk func(list []Block)
	walk = func(list []Block) {
		for i := range list {
			b := &list[i]
			for _, k := range htmlFields[b.Type] {
				if s, ok := b.Config[k].(string); ok {
					out[fieldKey(b, "config."+k)] = s
				}
				for lang, fields := range b.Translations {
					if s, ok := fields[k].(string); ok {
						out[fieldKey(b, "translations."+lang+"."+k)] = s
					}
				}
			}
			walk(b.Children)
		}
	}
	walk(bs)
	return out
}

func fieldKey(b *Block, field string) string { return BlockKey(b) + "\x00" + field }

// NormalizeBlocks normalizes the HTML fields (see htmlFields) of the blocks
// in bs whose id is in ids (every block when ids is nil), in config and in
// translations, in place. A field whose value equals the same block's field
// in prev (HTMLValues of the stored tree) is stored content and left alone.
// Every other field is first checked as written (ScriptHits rules) and is
// rejected on a hit, then normalized.
func NormalizeBlocks(bs []Block, ids map[string]bool, root string, prev map[string]string) error {
	var issues []Issue
	var walk func(list []Block, path string)
	walk = func(list []Block, path string) {
		for i := range list {
			b := &list[i]
			p := fmt.Sprintf("%s[%d]", path, i)
			if ids == nil || ids[b.ID] {
				for _, k := range htmlFields[b.Type] {
					issues = append(issues, normalizeField(b, b.Config, "config."+k, k, p, prev)...)
					for lang, fields := range b.Translations {
						issues = append(issues, normalizeField(b, fields, "translations."+lang+"."+k, k, p, prev)...)
					}
				}
			}
			walk(b.Children, p+".children")
		}
	}
	walk(bs, root)
	if len(issues) > 0 {
		sort.SliceStable(issues, func(i, j int) bool { return issues[i].Path < issues[j].Path })
		return &ValidationError{Issues: issues}
	}
	return nil
}

func normalizeField(b *Block, m map[string]any, field, key, p string, prev map[string]string) []Issue {
	s, ok := m[key].(string)
	if !ok {
		return nil
	}
	if old, ok := prev[fieldKey(b, field)]; ok && old == s {
		return nil
	}
	path := p + "." + field
	if reason := scriptReason(key, s); reason != "" {
		return []Issue{{path, reason + " (" + ScriptScopeHint + ")"}}
	}
	n, err := NormalizeHTML(s)
	if err != nil {
		return []Issue{{path, "markup that can't be parsed"}}
	}
	m[key] = n
	return nil
}
