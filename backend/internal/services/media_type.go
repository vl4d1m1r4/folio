package services

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"strings"
)

const (
	mimePDF = "application/pdf"
	mimeSVG = "image/svg+xml"
	svgNS   = "http://www.w3.org/2000/svg"
)

// detectMediaType is detectContentType plus the two types it never gives
// (or gives too loosely): a PDF is "%PDF-" at byte 0 exactly, and an SVG is
// XML whose root element is svg (see isSVG). Admin and agent uploads both
// use it, so the same bytes get the same type either way.
func detectMediaType(data []byte) string {
	if bytes.HasPrefix(data, []byte("%PDF-")) {
		return mimePDF
	}
	ct := detectContentType(data)
	if strings.HasPrefix(ct, "text/") && isSVG(data) {
		return mimeSVG
	}
	return ct
}

// isSVG reports whether data is an XML document whose root element is svg,
// in the SVG namespace or in none. Before the root only a UTF-8 BOM, the XML
// declaration (and other processing instructions), comments, a doctype and
// whitespace may appear (a doctype must name svg as the root); anything else (an <html> root, text) is not SVG.
// Only the prolog and the root's start tag are checked; the content is not
// sanitised: /uploads is served with a CSP sandbox, and an SVG in an <img>
// never runs script.
func isSVG(data []byte) bool {
	data = bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))
	d := xml.NewDecoder(bytes.NewReader(data))
	for {
		tok, err := d.Token()
		if err != nil {
			// Includes a declared encoding other than UTF-8 (no
			// CharsetReader is set): such files are refused.
			return false
		}
		switch t := tok.(type) {
		case xml.ProcInst, xml.Comment:
		case xml.Directive:
			if !svgDoctype(t) {
				return false
			}
		case xml.CharData:
			if len(bytes.TrimSpace(t)) != 0 {
				return false
			}
		case xml.StartElement:
			return t.Name.Local == "svg" && (t.Name.Space == "" || t.Name.Space == svgNS)
		default:
			return false
		}
	}
}

// svgDoctype reports whether a <!...> directive is a doctype naming svg (or
// a prefixed svg) as the root element.
func svgDoctype(d xml.Directive) bool {
	f := strings.Fields(string(d))
	if len(f) < 2 || f[0] != "DOCTYPE" {
		return false
	}
	name, _, _ := strings.Cut(f[1], "[")
	_, local, ok := strings.Cut(name, ":")
	if !ok {
		local = name
	}
	return local == "svg"
}

// errUnsafeSVG is an SVG upload that could run script when opened.
var errUnsafeSVG = errors.New("the SVG can run script")

// svgScriptReason names the first thing in an SVG that can run script or
// load a document when the file is opened on its own, or returns "". The
// /uploads CSP sandbox already stops such scripts, but only where the
// backend serves /uploads itself: a proxy or CDN that serves the upload
// directory (older deploy/Caddyfile.server setups did) drops that header,
// and the script would then run on the site's origin, with the owner's
// admin session. So these are refused at upload. Drawings never need any of
// them. A file that isn't well-formed XML is refused too: browsers run the
// part before the error.
func svgScriptReason(data []byte) string {
	data = bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))
	d := xml.NewDecoder(bytes.NewReader(data))
	for {
		tok, err := d.Token()
		if err == io.EOF {
			return ""
		}
		if err != nil {
			return "it is not well-formed XML"
		}
		switch t := tok.(type) {
		case xml.ProcInst:
			if strings.EqualFold(t.Target, "xml-stylesheet") {
				return "an xml-stylesheet processing instruction"
			}
		case xml.Directive:
			if strings.Contains(strings.ToUpper(string(t)), "ENTITY") {
				return "an entity declaration"
			}
		case xml.StartElement:
			if r := svgElementReason(t); r != "" {
				return r
			}
		}
	}
}

// svgBlockedElements run script or embed another document.
var svgBlockedElements = map[string]bool{
	"script": true, "foreignobject": true, "handler": true, "listener": true,
	"iframe": true, "embed": true, "object": true,
}

func svgElementReason(t xml.StartElement) string {
	name := strings.ToLower(t.Name.Local)
	if svgBlockedElements[name] {
		return fmt.Sprintf("a <%s> element", t.Name.Local)
	}
	if t.Name.Space == "http://www.w3.org/1999/xhtml" {
		return fmt.Sprintf("an HTML <%s> element", t.Name.Local)
	}
	animates := name == "set" || strings.HasPrefix(name, "animate")
	for _, a := range t.Attr {
		k := strings.ToLower(a.Name.Local)
		v := svgNormalizeURL(a.Value)
		switch {
		case a.Name.Space == "xmlns" || (a.Name.Space == "" && k == "xmlns"):
			// Namespace declarations: their values are namespace names.
			continue
		case strings.HasPrefix(k, "on"):
			return fmt.Sprintf("an %s attribute", a.Name.Local)
		case animates && k == "attributename" && (strings.HasPrefix(v, "on") || strings.HasSuffix(v, "href")):
			return "an animation of " + a.Value
		case strings.Contains(v, "javascript:") || strings.Contains(v, "vbscript:"):
			return fmt.Sprintf("a script URL in the %s attribute", a.Name.Local)
		case k == "href" && strings.HasPrefix(v, "data:") && !strings.HasPrefix(v, "data:image/"):
			return "a data: link that isn't an image"
		}
	}
	return ""
}

// svgNormalizeURL drops what browsers ignore inside a URL scheme (ASCII
// whitespace and control characters) and lowercases the rest.
func svgNormalizeURL(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r <= 0x20 || r == 0x7f {
			continue
		}
		b.WriteRune(r)
	}
	return strings.ToLower(b.String())
}
