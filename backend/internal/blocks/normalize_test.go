package blocks

import (
	"strings"
	"testing"

	"golang.org/x/net/html"
)

// splitPayloads are the re-review's two-field attacks: the first field
// leaves the parser in a comment or an iframe, the second hides the closer
// and the handler inside an attribute value.
var splitPayloads = [][2]string{
	{`<iframe src="https://x.example">`, `<a title="</iframe><img src=x onerror=alert(1)>">x</a>`},
	{`<p>intro</p><!-- x>`, `<a title="--><img src=x onerror=alert(1)>">x</a>`},
}

// pageWith renders two field values the way the site puts two blocks
// next to each other.
func pageWith(a, b string) string {
	return `<!doctype html><html><body><main><div class="prose"><p>` + a +
		`</p></div><section class="max-w-5xl"><div class="prose">` + b + `</div></section></main></body></html>`
}

// scriptIn reports an element with an on* attribute or a script element in
// the page as a browser parses it.
func scriptIn(t *testing.T, page string) string {
	t.Helper()
	doc, err := html.Parse(strings.NewReader(page))
	if err != nil {
		t.Fatal(err)
	}
	var found string
	var walk func(n *html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.ElementNode {
			if n.Data == "script" {
				found = "<script>"
			}
			for _, a := range n.Attr {
				if strings.HasPrefix(strings.ToLower(a.Key), "on") {
					found = a.Key + " on <" + n.Data + ">"
				}
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(doc)
	return found
}

func TestNormalizeNeutralizesSplitPayloads(t *testing.T) {
	for _, p := range splitPayloads {
		// Control: as written, each field passes the per-field check, and
		// together they run script.
		for _, f := range p {
			if r := scriptReason("content", f); r != "" {
				t.Fatalf("control: %q already refused (%s); the test no longer covers normalization", f, r)
			}
		}
		if scriptIn(t, pageWith(p[0], p[1])) == "" {
			t.Fatalf("control: %q + %q runs no script", p[0], p[1])
		}
		a, err := NormalizeHTML(p[0])
		if err != nil {
			t.Fatal(err)
		}
		b, err := NormalizeHTML(p[1])
		if err != nil {
			t.Fatal(err)
		}
		if got := scriptIn(t, pageWith(a, b)); got != "" {
			t.Errorf("normalized %q + %q still has %s:\n%s\n%s", p[0], p[1], got, a, b)
		}
	}
}

func TestNormalizeIdempotentAndFaithful(t *testing.T) {
	for in, want := range map[string]string{
		`<p>Hello <strong>world</strong> &amp; <em>friends</em></p>`:                                              `<p>Hello <strong>world</strong> &amp; <em>friends</em></p>`,
		`<p>Call <a href="tel:+38970123456">us</a> or <a href=mailto:a@b.mk>mail</a></p>`:                         `<p>Call <a href="tel:+38970123456">us</a> or <a href="mailto:a@b.mk">mail</a></p>`,
		`<h2>Title</h2><ul><li>One<li>Two</ul>`:                                                                   `<h2>Title</h2><ul><li>One</li><li>Two</li></ul>`,
		`<iframe src="https://www.google.com/maps?q=1&amp;output=embed" loading="lazy" allowfullscreen></iframe>`: `<iframe src="https://www.google.com/maps?q=1&amp;output=embed" loading="lazy" allowfullscreen=""></iframe>`,
		`<iframe src="http://maps.example/embed">`:                                                                `<iframe src="http://maps.example/embed"></iframe>`,
		`<a href="/en/"><svg viewBox="0 0 120 32" width="120" aria-hidden="true"><path d="M0 0h24v24H0z" fill="currentColor"/><use xlink:href="#i"/></svg></a>`: `<a href="/en/"><svg viewBox="0 0 120 32" width="120" aria-hidden="true"><path d="M0 0h24v24H0z" fill="currentColor"></path><use xlink:href="#i"></use></svg></a>`,
		`<p>intro</p><!-- note -->`: `<p>intro</p>`,
		`a < b and "c" > d`:         `a &lt; b and &#34;c&#34; &gt; d`,
		`plain text & more`:         `plain text & more`,
	} {
		got, err := NormalizeHTML(in)
		if err != nil {
			t.Fatal(err)
		}
		if got != want {
			t.Errorf("NormalizeHTML(%q)\n got %q\nwant %q", in, got, want)
		}
		again, _ := NormalizeHTML(got)
		if again != got {
			t.Errorf("not idempotent: %q -> %q -> %q", in, got, again)
		}
	}
}

func TestNormalizeBlocksSkipsStoredAndPrechecks(t *testing.T) {
	stored := []Block{{ID: "a", Type: "text", Config: map[string]any{"content": "<p>admin<!-- keep -->"}}}
	prev := HTMLValues(stored)
	bs := []Block{
		{ID: "a", Type: "text", Config: map[string]any{"content": "<p>admin<!-- keep -->"}},
		{ID: "b", Type: "rich-text", Config: map[string]any{"content": "<p>new<!-- x -->"}},
		{ID: "c", Type: "text", Config: map[string]any{"content": "x"}, Translations: map[string]map[string]any{"mk": {"content": "<b>мк"}}},
		{ID: "d", Type: "button", Config: map[string]any{"label": "<b>not html"}},
	}
	if err := NormalizeBlocks(bs, nil, "sections", prev); err != nil {
		t.Fatal(err)
	}
	if bs[0].Config["content"] != "<p>admin<!-- keep -->" {
		t.Errorf("stored field rewritten: %q", bs[0].Config["content"])
	}
	if bs[1].Config["content"] != "<p>new</p>" || bs[2].Translations["mk"]["content"] != "<b>мк</b>" {
		t.Errorf("not normalized: %q %q", bs[1].Config["content"], bs[2].Translations["mk"]["content"])
	}
	if bs[3].Config["label"] != "<b>not html" {
		t.Errorf("escaped field rewritten: %q", bs[3].Config["label"])
	}
	// The raw value is checked before it is normalized: a tag left open
	// would vanish in normalization, but is refused.
	bad := []Block{{ID: "e", Type: "text", Config: map[string]any{"content": `<img src=x onerror="alert(1)"`}}}
	err := NormalizeBlocks(bad, nil, "sections", nil)
	if err == nil || !strings.Contains(err.Error(), "sections[0].config.content") || !strings.Contains(err.Error(), ScriptScopeHint) {
		t.Fatalf("err = %v", err)
	}
}

func TestPingRefused(t *testing.T) {
	if r := scriptReason("content", `<a href="/x" PING="/api/v1/admin/logout">x</a>`); !strings.Contains(r, "ping") {
		t.Fatalf("reason %q", r)
	}
}
