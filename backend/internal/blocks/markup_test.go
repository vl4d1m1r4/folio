package blocks

import (
	"strings"
	"testing"
)

func TestScriptHitsRejects(t *testing.T) {
	for _, tc := range []struct{ key, val, want string }{
		{"content", `<p>Hi<script>alert(1)</script></p>`, "<script> element"},
		{"content", `<img src=x onerror="fetch('/api')">`, "onerror attribute"},
		{"content", `<svg><a xlink:href="javascript:alert(1)"><text>x</text></a></svg>`, "javascript URL"},
		{"content", `<a href=" JaVa&#x09;ScRiPt&colon;alert(1)">x</a>`, "javascript URL"},
		{"content", `<a href="vbscript:x">x</a>`, "vbscript URL"},
		{"content", `<form action="data:text/html,<script>x</script>"><button>Go</button></form>`, "<form> element"},
		{"content", `<a href="data:text/html,x">x</a>`, "data:text/html URL"},
		{"content", `<button formaction="javascript:x">x</button>`, "formaction attribute"},
		{"content", `<BUTTON FormAction="/api/v1/admin/agents/tokens">x</BUTTON>`, "formaction attribute"},
		{"content", `<FORM method=post action="/api/v1/admin/agents/tokens"><input name=n></FORM>`, "<form> element"},
		{"content", `<iframe srcdoc="&lt;script&gt;x&lt;/script&gt;"></iframe>`, "srcdoc"},
		{"content", `<iframe src="/uploads/x.html"></iframe>`, "not an http(s) URL"},
		{"content", `<object data="x.swf"></object>`, "<object> element"},
		{"content", `<embed src="x">`, "<embed> element"},
		{"content", `<base href="https://evil.example/">`, "<base> element"},
		{"content", `<meta http-equiv="refresh" content="0;url=https://evil.example">`, "http-equiv"},
		{"content", `<svg><title><script>alert(1)</script></title></svg>`, "<title> element"},
		{"content", `<svg><g><script>alert(1)</script></g></svg>`, "<script> element"},
		// Re-review bypasses: raw-text elements hide markup from a tokenizer.
		{"content", `<style><a title="</style><img src=x onerror=alert(1)>"></a>`, "<style> element"},
		{"content", `<StYlE>x</sTyLe>`, "<style> element"},
		{"content", `<noscript><p title="</noscript><img src=x onerror=alert(1)>"></noscript>`, "<noscript> element"},
		{"content", `<textarea><a title="</textarea><img src=x onerror=alert(1)>"></textarea>`, "<textarea> element"},
		{"content", `<title><a title="</title><img src=x onerror=alert(1)>"></title>`, "<title> element"},
		{"content", `<xmp><a title="</xmp><img src=x onerror=alert(1)>"></xmp>`, "<xmp> element"},
		{"content", `<noembed>x</noembed>`, "<noembed> element"},
		{"content", `<noframes>x</noframes>`, "<noframes> element"},
		{"content", `<plaintext>x`, "<plaintext> element"},
		{"content", `<template><img src=x onerror=alert(1)></template>`, "<template> element"},
		{"content", `<iframe src="https://x.example"><a title="</iframe><img src=x onerror=alert(1)>"></a></iframe>`, "inside an <iframe>"},
		{"content", `<iframe src="https://x.example">text</iframe>`, "inside an <iframe>"},
		// Re-review bypass: a tag left open is completed by the page's next tag.
		{"content", `<img src=x onerror="alert(1)"`, "left open"},
		{"content", `<p>Hi</p><img src=x onerror="a>b"`, "left open"},
		{"content", `<p>Hi</p><img src=x title="y"`, "left open"},
		{"content", `<p>Hi</p><!-- x`, "left open"},
		{"content", `<p>Hi</p></p`, "left open"},
		{"content", `<IMG SRC=x OnErRoR=alert(1)>`, "onerror attribute"},
		{"content", `<svg><a><animate attributeName="href" values="javascript:alert(1)"/></a></svg>`, "script URL"},
		{"linkUrl", `javascript:alert(1)`, "javascript URL"},
		{"href", "\tjavascript:alert(1)", "javascript URL"},
		{"elementId", `x" onmouseover="alert(1)`, `elementId must not contain`},
		{"customClass", `a<b`, `customClass must not contain`},
		{"customStyle", `width:expression(alert(1))`, "expression("},
		{"customStyle", `background:url(javascript:alert(1))`, "javascript:"},
		// DOM clobbering: content must not reuse the ids the site's scripts read.
		{"elementId", `folio-search`, "reserved"},
		{"elementId", ` Folio-Shop`, "reserved"},
		{"elementId", `gallery-img`, "reserved"},
		{"elementId", `article-cover`, "reserved"},
		{"content", `<div id="folio-shop" hidden>{"urls":{"checkout":"javascript:x"}}</div>`, "reserved"},
		{"content", `<span ID=unsubscribe-form>x</span>`, "reserved"},
		// Overlays and foreign stylesheets.
		{"content", `<link rel="stylesheet" href="https://evil.example/x.css">`, "<link> element"},
		{"content", `<iframe src="https://evil.example" style="position: FIXED;inset:0"></iframe>`, "fixed-position"},
		{"content", `<div style="position:/**/fixed">x</div>`, "fixed-position"},
		{"content", `<div class="md:!fixed inset-0">x</div>`, "fixed-position"},
		{"customClass", `fixed inset-0 z-50`, "fixed-position"},
		{"customStyle", `position :fixed; top:0`, "fixed-position"},
	} {
		hits := ScriptHits("config", map[string]any{tc.key: tc.val})
		if len(hits) != 1 || !strings.Contains(hits[0].Message, tc.want) || !strings.Contains(hits[0].Message, ScriptScopeHint) ||
			hits[0].Path != "config."+tc.key {
			t.Errorf("%s=%q: hits %+v, want %q", tc.key, tc.val, hits, tc.want)
		}
	}
}

func TestScriptHitsAllows(t *testing.T) {
	for _, tc := range []struct{ key, val string }{
		{"content", `<p>Call <a href="tel:+38970123456">us</a> or <a href="mailto:a@b.mk">mail</a>; 1 < 2</p>`},
		{"content", `<iframe src="https://www.google.com/maps/embed?pb=1" width="600" height="450" loading="lazy" allowfullscreen></iframe>`},
		{"content", `<svg viewBox="0 0 24 24" width="24"><path d="M12 2L2 22h20z" fill="currentColor"/><a href="https://example.com"><text>x</text></a></svg>`},
		{"content", `JavaScript: the good parts`},
		{"content", `<iframe src="https://www.youtube.com/embed/x" title="Video"></iframe>`},
		{"content", `<iframe src="http://maps.example/embed"></iframe>`},
		{"content", `<img src=x &#111;nerror=alert(1)>`}, // an attribute named "&#111;nerror", not a handler
		{"content", `a < b and c > d`},
		{"customStyle", `box-shadow: 0 2px 8px rgba(0,0,0,.1); font-family: 'Inter'`},
		{"elementId", `contact`},
		{"customClass", `md:grid-cols-[1fr_2fr] site-intro`},
		{"customClass", `sticky top-0 fixed-width`},
		{"customStyle", `position: sticky; top: 0`},
		{"elementId", `folio`},
		{"content", `<p id="pricing" class="relative">Fixed price</p>`},
		{"linkUrl", `/about#team`},
		{"backgroundImage", `/uploads/a.webp`},
	} {
		if hits := ScriptHits("config", map[string]any{tc.key: tc.val}); len(hits) != 0 {
			t.Errorf("%s=%q rejected: %+v", tc.key, tc.val, hits)
		}
	}
}

func TestScriptHitsNestedAndNew(t *testing.T) {
	prev := map[string]any{"items": []any{map[string]any{"url": "javascript:old()"}}}
	next := map[string]any{"items": []any{
		map[string]any{"label": "x", "url": "javascript:old()"},
		map[string]any{"url": "javascript:new()"},
	}}
	if hits := ScriptHits("nav", next); len(hits) != 2 || hits[1].Path != "nav.items[1].url" {
		t.Fatalf("hits %+v", hits)
	}
	if hits := NewScriptHits("nav", next, prev); len(hits) != 1 || hits[0].Path != "nav.items[1].url" {
		t.Fatalf("new hits %+v", hits)
	}
}

func TestValidateNoScriptOnlyNewInStrictBlocks(t *testing.T) {
	r := Default()
	prev := parseBlocks(t, `[{"id":"a","type":"text","visible":true,"order":0,"config":{"content":"<p onclick=\"x()\">admin</p>"}}]`)
	opts := ValidateOptions{Mode: ModeHome, Strict: true, NoScript: true}
	opts.Baseline = r.KnownIssues(prev, opts)
	// The admin's markup stays when the block is patched elsewhere.
	patched := parseBlocks(t, `[{"id":"a","type":"text","visible":true,"order":0,"config":{"content":"<p onclick=\"x()\">admin</p>","fontSize":20}}]`)
	if _, err := r.ValidateTree(patched, opts); err != nil {
		t.Fatalf("stored markup rejected: %v", err)
	}
	// Changing it, or a new block with it, is rejected.
	for _, tree := range []string{
		`[{"id":"a","type":"text","visible":true,"order":0,"config":{"content":"<p onclick=\"y()\">admin</p>"}}]`,
		`[{"id":"n","type":"text","visible":true,"order":0,"config":{"content":"<p onclick=\"x()\">admin</p>"}}]`,
		`[{"id":"n","type":"text","visible":true,"order":0,"config":{"content":"x"},"translations":{"mk":{"content":"<script>x</script>"}}}]`,
	} {
		_, err := r.ValidateTree(parseBlocks(t, tree), opts)
		if err == nil || !strings.Contains(err.Error(), ScriptScopeHint) {
			t.Errorf("%s: err = %v", tree, err)
		}
	}
	// Without NoScript (admin, or an agent with code) it is fine.
	opts.NoScript = false
	if _, err := r.ValidateTree(parseBlocks(t, `[{"id":"n","type":"text","visible":true,"order":0,"config":{"content":"<script>x</script>"}}]`), opts); err != nil {
		t.Fatalf("code scope: %v", err)
	}
}
