package blocks

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// Script-capable markup. Several fields reach the public site unescaped
// (rich text, Text block content, article bodies and product descriptions
// are rendered with | safe), and the site shares an origin with /api, so a
// script there runs with the owner's admin session. Only agents holding the
// code scope may store such markup; these helpers find it.

// ScriptScopeHint ends every script issue message.
const ScriptScopeHint = "script-capable markup needs the code scope"

// ScriptHit is one string value that can run script on the public site.
type ScriptHit struct {
	Issue
	// Value is the offending string, to tell an issue already stored from a
	// new one.
	Value string
}

// key identifies the hit independently of where its value sits.
func (h ScriptHit) key() string {
	sum := sha256.Sum256([]byte(h.Message + "\x00" + h.Value))
	return "script\x00" + hex.EncodeToString(sum[:])
}

// ScriptHits walks v (decoded JSON; path names it) and returns a hit for
// every string in it that can run script: HTML with a <script>, <object>,
// <embed>, <base> or <meta http-equiv> element, an on* event attribute, a
// srcdoc attribute, an <iframe> whose src is not http(s), or a
// javascript:/vbscript:/data:text/html URL in an attribute; a URL field
// (a key naming a url, href, link, src or image) holding such a URL; and an
// elementId, customClass or customStyle that could leave its attribute
// (", < or >) or, for customStyle, holds expression( or javascript:.
func ScriptHits(path string, v any) []ScriptHit {
	var out []ScriptHit
	walkStrings(path, "", v, func(p, key, s string) {
		if reason := scriptReason(key, s); reason != "" {
			out = append(out, ScriptHit{Issue{p, reason + " (" + ScriptScopeHint + ")"}, s})
		}
	})
	return out
}

// TreeScriptHits returns the script hits in the config and translations of
// every block of the tree (root names it, e.g. "sections").
func TreeScriptHits(bs []Block, root string) []ScriptHit {
	var out []ScriptHit
	var walk func(list []Block, path string)
	walk = func(list []Block, path string) {
		for i := range list {
			p := fmt.Sprintf("%s[%d]", path, i)
			out = append(out, blockScriptHits(&list[i], p)...)
			walk(list[i].Children, p+".children")
		}
	}
	walk(bs, root)
	return out
}

// NewScriptHits returns the hits of next that prev does not have (the same
// offending value with the same reason anywhere in prev counts as stored).
func NewScriptHits(path string, next, prev any) []ScriptHit {
	old := map[string]bool{}
	for _, h := range ScriptHits(path, prev) {
		old[h.key()] = true
	}
	var out []ScriptHit
	for _, h := range ScriptHits(path, next) {
		if !old[h.key()] {
			out = append(out, h)
		}
	}
	return out
}

func blockScriptHits(b *Block, p string) []ScriptHit {
	out := ScriptHits(p+".config", map[string]any(b.Config))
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
		out = append(out, ScriptHits(p+".translations."+lang, fields)...)
	}
	return out
}

// walkStrings calls fn for every string in v with its path and the nearest
// object key above it.
func walkStrings(path, key string, v any, fn func(path, key, s string)) {
	switch x := v.(type) {
	case string:
		fn(path, key, x)
	case map[string]any:
		keys := make([]string, 0, len(x))
		for k := range x {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			walkStrings(path+"."+k, k, x[k], fn)
		}
	case []any:
		for i, e := range x {
			walkStrings(path+"["+strconv.Itoa(i)+"]", key, e, fn)
		}
	}
}

// attrFields are rendered inside an HTML attribute.
var attrFields = map[string]bool{"elementId": true, "customClass": true, "customStyle": true}

func scriptReason(key, s string) string {
	if attrFields[key] {
		if strings.ContainsAny(s, `"<>`) {
			return fmt.Sprintf(`%s must not contain ", < or >`, key)
		}
		switch key {
		case "elementId":
			if reservedID(s) {
				return reservedIDReason(s)
			}
		case "customClass":
			if hasFixedClass(s) {
				return fixedReason
			}
		case "customStyle":
			n := normalizeURL(s)
			if strings.Contains(n, "expression(") || strings.Contains(n, "javascript:") {
				return "customStyle must not contain expression( or javascript:"
			}
			if hasFixedPosition(s) {
				return fixedReason
			}
		}
		return ""
	}
	if isURLKey(key) {
		if scheme := scriptScheme(s); scheme != "" {
			return "a " + scheme + " URL"
		}
	}
	if strings.Contains(s, "<") {
		return markupReason(s)
	}
	return ""
}

func isURLKey(key string) bool {
	k := strings.ToLower(key)
	for _, w := range []string{"url", "href", "link", "src", "image"} {
		if strings.Contains(k, w) {
			return true
		}
	}
	return false
}

// normalizeURL drops what browsers ignore inside a URL scheme (ASCII
// whitespace and control characters) and lowercases the rest.
func normalizeURL(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r <= 0x20 || r == 0x7f {
			continue
		}
		b.WriteRune(r)
	}
	return strings.ToLower(b.String())
}

// scriptScheme returns the script-running scheme s starts with, or "".
func scriptScheme(s string) string {
	n := normalizeURL(s)
	for _, scheme := range []string{"javascript:", "vbscript:", "data:text/html"} {
		if strings.HasPrefix(n, scheme) {
			return strings.TrimSuffix(scheme, ":")
		}
	}
	return ""
}

// blockedElements can run script, change where the page's URLs point, or
// post to the admin API (a same-origin <form> passes the SameOrigin check).
// The raw-text and template elements are refused too: browsers and parsers
// disagree on where their text ends, which hides markup from any checker.
// <link> loads a stylesheet into the page (and the unsandboxed admin
// preview), which can restyle or overlay it and read input values through
// attribute selectors.
var blockedElements = map[string]bool{
	"script": true, "object": true, "embed": true, "base": true, "form": true, "link": true,
	"style": true, "xmp": true, "plaintext": true, "noembed": true, "noframes": true,
	"noscript": true, "template": true, "title": true, "textarea": true,
}

// unclosedTag matches a "<" that starts a tag, comment or declaration.
var unclosedTag = regexp.MustCompile(`<[A-Za-z/!?]`)

// markupReason names the first construct in s that can run script, or
// returns "". s is checked three ways, and each must be clean: as a token
// stream in which every element's text is markup (inside inline SVG,
// <title> and <style> hold real tags), as the tree a browser builds from it
// in a <body>, and for a tag left open at the end (the page's next tag would
// complete it).
func markupReason(s string) string {
	if r := tokenReason(s); r != "" {
		return r
	}
	if r := treeReason(s); r != "" {
		return r
	}
	if locs := unclosedTag.FindAllStringIndex(s, -1); len(locs) > 0 {
		if !strings.Contains(s[locs[len(locs)-1][0]:], ">") {
			return "a tag left open at the end"
		}
	}
	return ""
}

func tokenReason(s string) string {
	z := html.NewTokenizer(strings.NewReader(s))
	inIframe := false
	for {
		tt := z.Next()
		switch tt {
		case html.ErrorToken:
			if len(bytes.TrimSpace(z.Raw())) > 0 {
				return "a tag left open at the end"
			}
			return ""
		case html.StartTagToken, html.SelfClosingTagToken:
			t := z.Token()
			z.NextIsNotRawText()
			if inIframe {
				return "content inside an <iframe>"
			}
			if r := elementReason(t.Data, t.Attr); r != "" {
				return r
			}
			inIframe = tt == html.StartTagToken && strings.EqualFold(t.Data, "iframe")
		case html.EndTagToken:
			inIframe = false
		case html.TextToken, html.CommentToken:
			if inIframe && strings.TrimSpace(string(z.Raw())) != "" {
				return "content inside an <iframe>"
			}
		}
	}
}

func treeReason(s string) string {
	nodes, err := html.ParseFragment(strings.NewReader(s), &html.Node{Type: html.ElementNode, Data: "body", DataAtom: atom.Body})
	if err != nil {
		return "markup that can't be parsed"
	}
	var walk func(n *html.Node) string
	walk = func(n *html.Node) string {
		if n.Type == html.ElementNode {
			if r := elementReason(n.Data, n.Attr); r != "" {
				return r
			}
			if strings.EqualFold(n.Data, "iframe") && n.FirstChild != nil {
				return "content inside an <iframe>"
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			if r := walk(c); r != "" {
				return r
			}
		}
		return ""
	}
	for _, n := range nodes {
		if r := walk(n); r != "" {
			return r
		}
	}
	return ""
}

// elementReason checks one element and its attributes.
func elementReason(tag string, attrs []html.Attribute) string {
	name := strings.ToLower(tag)
	if blockedElements[name] {
		return fmt.Sprintf("a <%s> element", name)
	}
	for _, a := range attrs {
		k := strings.ToLower(a.Key)
		switch {
		case strings.HasPrefix(k, "on"):
			return fmt.Sprintf("an %s attribute on <%s>", k, name)
		case k == "srcdoc" || k == "formaction" || k == "ping":
			return fmt.Sprintf("a %s attribute on <%s>", k, name)
		case name == "meta" && k == "http-equiv":
			return "a <meta http-equiv> element"
		case name == "iframe" && k == "src" && !isHTTPURL(a.Val):
			return "an <iframe> whose src is not an http(s) URL"
		case k == "id" && reservedID(a.Val):
			return reservedIDReason(a.Val)
		case k == "class" && hasFixedClass(a.Val), k == "style" && hasFixedPosition(a.Val):
			return fixedReason
		}
		if scheme := scriptScheme(a.Val); scheme != "" {
			return fmt.Sprintf("a %s URL in the %s attribute of <%s>", scheme, k, name)
		}
		// SVG animation can set href to a script URL (values/to/from).
		if n := normalizeURL(a.Val); strings.Contains(n, "javascript:") || strings.Contains(n, "vbscript:") {
			return fmt.Sprintf("a script URL in the %s attribute of <%s>", k, name)
		}
	}
	return ""
}

func isHTTPURL(s string) bool {
	n := normalizeURL(s)
	return strings.HasPrefix(n, "https://") || strings.HasPrefix(n, "http://")
}

// reservedID reports whether id is one the site's own scripts look up with
// getElementById (folio-shop, folio-search, gallery-img, article-cover, …).
// An element with such an id placed in content comes first in the document
// and would be read in place of the real one ("DOM clobbering"); the shop
// and search configs carry the URLs their buttons open.
func reservedID(id string) bool {
	v := strings.ToLower(strings.TrimSpace(id))
	for _, p := range []string{"folio-", "gallery-", "unsubscribe-"} {
		if strings.HasPrefix(v, p) {
			return true
		}
	}
	return v == "article-cover"
}

func reservedIDReason(id string) string {
	return fmt.Sprintf("the id %q, which the site's own scripts use (ids starting with folio-, gallery- or unsubscribe-, and article-cover, are reserved)", id)
}

// fixedReason: a fixed element can cover the whole page (or the admin's
// article preview) with a lookalike sign-in form or a fake checkout.
const fixedReason = "a fixed-position element (position: fixed or the fixed class), which can cover the page"

// fixedPosition matches position:fixed in a style value, whatever the
// spacing, case or comments.
var fixedPosition = regexp.MustCompile(`(?i)position\s*:\s*fixed`)

func hasFixedPosition(style string) bool {
	return fixedPosition.MatchString(cssCommentRe.ReplaceAllString(style, ""))
}

var cssCommentRe = regexp.MustCompile(`/\*[\s\S]*?\*/`)

// hasFixedClass reports whether a class list holds Tailwind's fixed
// utility, with or without variants (md:fixed) or the important mark
// (!fixed).
func hasFixedClass(classes string) bool {
	for _, c := range strings.Fields(classes) {
		if i := strings.LastIndex(c, ":"); i >= 0 {
			c = c[i+1:]
		}
		if strings.TrimPrefix(c, "!") == "fixed" {
			return true
		}
	}
	return false
}
