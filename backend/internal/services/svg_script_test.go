package services

import (
	"bytes"
	"errors"
	"strings"
	"testing"
)

func TestSVGScriptReasonRejects(t *testing.T) {
	const open = `<svg xmlns="http://www.w3.org/2000/svg" xmlns:xlink="http://www.w3.org/1999/xlink">`
	for _, tc := range []struct{ svg, want string }{
		{open + `<script>alert(1)</script></svg>`, "<script>"},
		{open + `<SCRIPT>alert(1)</SCRIPT></svg>`, "<SCRIPT>"},
		{open + `<rect onload="alert(1)"/></svg>`, "onload"},
		{open + `<rect OnClick="alert(1)"/></svg>`, "OnClick"},
		{open + `<foreignObject><div xmlns="http://www.w3.org/1999/xhtml">x</div></foreignObject></svg>`, "foreignObject"},
		{open + `<x:img xmlns:x="http://www.w3.org/1999/xhtml" src="x"/></svg>`, "HTML <img>"},
		{open + `<a xlink:href="javascript:alert(1)"><text>x</text></a></svg>`, "script URL"},
		{open + `<a href=" java&#x09;script:alert(1)"><text>x</text></a></svg>`, "script URL"},
		{open + `<a href="data:text/html,&lt;script&gt;x&lt;/script&gt;"><text>x</text></a></svg>`, "data: link"},
		{open + `<a><set attributeName="href" to="https://x"/></a></svg>`, "animation of href"},
		{open + `<rect><set attributeName="onmouseover" to="alert(1)"/></rect></svg>`, "animation of onmouseover"},
		{open + `<a><animate attributeName="xlink:href" values="javascript:alert(1)"/></a></svg>`, "animation"},
		{`<?xml-stylesheet href="x.xsl" type="text/xsl"?>` + open + `</svg>`, "xml-stylesheet"},
		{`<!DOCTYPE svg [<!ENTITY x "y">]>` + open + `</svg>`, "entity"},
		{open + `<rect width="1">`, "not well-formed"},
		{open + `<iframe src="https://x"/></svg>`, "<iframe>"},
	} {
		if got := svgScriptReason([]byte(tc.svg)); !strings.Contains(got, tc.want) {
			t.Errorf("%s: reason %q, want %q", tc.svg, got, tc.want)
		}
	}
}

func TestSVGScriptReasonAllows(t *testing.T) {
	for _, svg := range []string{
		`<?xml version="1.0" encoding="UTF-8"?><!-- logo --><!DOCTYPE svg PUBLIC "-//W3C//DTD SVG 1.1//EN" "http://www.w3.org/Graphics/SVG/1.1/DTD/svg11.dtd"><svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24"><path d="M0 0h24v24H0z" fill="#000"/></svg>`,
		`<svg xmlns="http://www.w3.org/2000/svg" xmlns:xlink="http://www.w3.org/1999/xlink"><defs><linearGradient id="g"/></defs><use xlink:href="#g"/><image href="data:image/png;base64,AAAA"/><a href="https://example.com"><text>Link</text></a><style>.a{fill:red}</style><animate attributeName="opacity" from="0" to="1"/></svg>`,
	} {
		if got := svgScriptReason([]byte(svg)); got != "" {
			t.Errorf("%s rejected: %s", svg, got)
		}
	}
}

func TestStoreMediaUploadRefusesScriptedSVG(t *testing.T) {
	dir := t.TempDir()
	_, err := storeMediaUpload(bytes.NewReader([]byte(`<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`)), "logo.svg", dir, nil)
	if !errors.Is(err, errUnsafeSVG) {
		t.Fatalf("err %v, want errUnsafeSVG", err)
	}
	if _, err := storeMediaUpload(bytes.NewReader([]byte(`<svg xmlns="http://www.w3.org/2000/svg"><circle r="4"/></svg>`)), "logo.svg", dir, nil); err != nil {
		t.Fatal(err)
	}
}
