package services

import (
	"bytes"
	"encoding/xml"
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
