package blocks

import (
	"encoding/json"
	"os"
	"regexp"
	"strings"
	"testing"
)

func TestParseLinkRef(t *testing.T) {
	for s, want := range map[string]LinkRef{
		"folio:page/12":            {"page", 12},
		"folio:article/3#comments": {"article", 3},
		"folio:product/7#":         {"product", 7},
	} {
		got, ok := ParseLinkRef(s)
		if !ok || got != want {
			t.Errorf("ParseLinkRef(%q) = %v, %v; want %v", s, got, ok, want)
		}
	}
	for _, s := range []string{"", "/en/", "folio:", "folio:page/", "folio:page/0", "folio:page/x", "folio:pages/1", "folio:page/1x", " folio:page/1", "https://x/folio:page/1"} {
		if _, ok := ParseLinkRef(s); ok {
			t.Errorf("ParseLinkRef(%q) ok, want not a ref", s)
		}
	}
}

func TestLinkRefPattern(t *testing.T) {
	re := regexp.MustCompile(LinkRefPattern)
	for _, s := range []string{"", "#", "/en/contact/", "https://example.com", "folio", "fol", "mailto:a@b.c", "/uploads/a.pdf",
		"folio:page/1", "folio:article/22#top", "folio:product/3", "javascript:alert(1)", "f\nolio:x", "folios", "foliox:1"} {
		if !re.MatchString(s) {
			t.Errorf("pattern rejects %q", s)
		}
	}
	for _, s := range []string{"folio:", "folio:page", "folio:page/0", "folio:pages/1", "folio:page/abc", "folio:page/1 #x", "folio:user/1"} {
		if re.MatchString(s) {
			t.Errorf("pattern accepts %q", s)
		}
	}
}

// Every link field the site resolves carries the pattern.
func TestLinkFieldsCarryRefPattern(t *testing.T) {
	for file, key := range map[string]string{
		"schemas/button.json": "href", "schemas/image.json": "linkUrl",
		"schemas/hero.json": "cta_url", "schemas/cta-band.json": "cta_url",
	} {
		raw, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		var doc struct {
			Properties struct {
				Config struct {
					Properties map[string]struct {
						Pattern string `json:"pattern"`
					} `json:"properties"`
				} `json:"config"`
			} `json:"properties"`
		}
		if err := json.Unmarshal(raw, &doc); err != nil {
			t.Fatal(err)
		}
		if got := doc.Properties.Config.Properties[key].Pattern; got != LinkRefPattern {
			t.Errorf("%s %s pattern = %q", file, key, got)
		}
	}
	raw, _ := os.ReadFile("schemas/settings/nav_links.json")
	if !strings.Contains(string(raw), mustJSON(LinkRefPattern)) {
		t.Error("nav_links url has no ref pattern")
	}
}

func mustJSON(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

func TestLinkRefsAccepted(t *testing.T) {
	bs := parseBlocks(t, `[
	 {"id":"b1","type":"button","visible":true,"order":0,"config":{"label":"Go","href":"folio:page/1"},
	  "translations":{"mk":{"href":"folio:article/2#top"}}},
	 {"id":"i1","type":"image","visible":true,"order":1,"config":{"src":"/uploads/a.webp","alt":"A","linkUrl":"/uploads/menu.pdf"}},
	 {"id":"h1","type":"hero","visible":true,"order":2,"config":{"cta_url":"folio:product/3"}},
	 {"id":"c1","type":"cta-band","visible":true,"order":3,"config":{"cta_url":"folio:page/1"}}
	]`)
	exists := func(r LinkRef) bool { return true }
	if _, err := Default().ValidateTree(bs, ValidateOptions{Mode: ModeHome, Langs: []string{"en", "mk"}, Strict: true, NoScript: true, RefExists: exists}); err != nil {
		t.Fatalf("refs rejected: %v", err)
	}
	if hits := TreeScriptHits(bs, "sections"); len(hits) != 0 {
		t.Fatalf("refs counted as script: %+v", hits)
	}
}

func TestLinkRefBadFormat(t *testing.T) {
	bs := parseBlocks(t, `[
	 {"id":"b1","type":"button","visible":true,"order":0,"config":{"label":"Go","href":"folio:pages/1"}},
	 {"id":"i1","type":"image","visible":true,"order":1,"config":{"src":"/uploads/a.webp","alt":"A"},"translations":{"en":{"linkUrl":"folio:page/x"}}}
	]`)
	_, err := Default().ValidateTree(bs, ValidateOptions{Mode: ModeHome, Langs: []string{"en"}, Strict: true})
	if err == nil {
		t.Fatal("want an error")
	}
	for _, want := range []string{"sections[0].config.href: " + LinkRefMessage, "sections[1].translations.en.linkUrl: " + LinkRefMessage} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("missing %q in: %v", want, err)
		}
	}
	if err := Default().ValidateSetting("nav_links", []byte(`[{"type":"external","label":"X","url":"folio:page"}]`)); err == nil ||
		!strings.Contains(err.Error(), LinkRefMessage) {
		t.Errorf("nav_links bad ref: %v", err)
	}
	if err := Default().ValidateSetting("nav_links", []byte(`[{"type":"external","label":"X","url":"folio:article/4"}]`)); err != nil {
		t.Errorf("nav_links ref rejected: %v", err)
	}
}

func TestLinkRefMissingTarget(t *testing.T) {
	bs := parseBlocks(t, `[
	 {"id":"b1","type":"button","visible":true,"order":0,"config":{"label":"Go","href":"folio:page/1"},
	  "translations":{"mk":{"href":"folio:article/9"}}},
	 {"id":"b2","type":"button","visible":true,"order":1,"config":{"label":"Old","href":"folio:product/8"}}
	]`)
	exists := func(r LinkRef) bool { return r == LinkRef{"page", 1} }
	_, err := Default().ValidateTree(bs, ValidateOptions{Mode: ModeHome, Langs: []string{"en", "mk"}, Strict: true, RefExists: exists})
	if err == nil {
		t.Fatal("want an error")
	}
	for _, want := range []string{
		"sections[0].translations.mk.href: folio:article/9 links to article 9, which does not exist (list_articles shows the ids)",
		"sections[1].config.href: folio:product/8 links to product 8, which does not exist (list_products shows the ids)",
	} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("missing %q in: %v", want, err)
		}
	}

	// Not checked without RefExists (the admin) or for blocks that aren't strict.
	if _, err := Default().ValidateTree(bs, ValidateOptions{Mode: ModeHome, Langs: []string{"en", "mk"}, Strict: true}); err != nil {
		t.Errorf("without RefExists: %v", err)
	}
	if _, err := Default().ValidateTree(bs, ValidateOptions{Mode: ModeHome, Langs: []string{"en", "mk"}, RefExists: exists}); err != nil {
		t.Errorf("tolerant: %v", err)
	}

	// A dangling ref the block already had (its target deleted later) does
	// not block an edit of that block.
	o := ValidateOptions{Mode: ModeHome, Langs: []string{"en", "mk"}, RefExists: exists}
	o.Baseline = Default().KnownIssues(bs, o)
	o.Strict = true
	bs[1].Config["label"] = "Renamed"
	bs[0].Translations["mk"]["href"] = "folio:page/1"
	if _, err := Default().ValidateTree(bs, o); err != nil {
		t.Errorf("stored dangling ref rejected: %v", err)
	}
}

func TestMisplacedLinkRef(t *testing.T) {
	bs := parseBlocks(t, `[
	 {"id":"v1","type":"video","visible":true,"order":0,"config":{"url":"folio:page/1"}},
	 {"id":"i1","type":"image","visible":true,"order":1,"config":{"src":"folio:page/1","alt":"A","linkUrl":"folio:page/1"}}
	]`)
	exists := func(LinkRef) bool { return true }
	_, err := Default().ValidateTree(bs, ValidateOptions{Mode: ModeHome, Strict: true, RefExists: exists})
	if err == nil {
		t.Fatal("want an error")
	}
	for _, want := range []string{"sections[0].config.url: " + MisplacedRefMessage, "sections[1].config.src: " + MisplacedRefMessage} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("missing %q in: %v", want, err)
		}
	}
	if strings.Contains(err.Error(), "config.linkUrl") {
		t.Errorf("linkUrl flagged: %v", err)
	}
	// The admin (no RefExists) is not checked.
	if _, err := Default().ValidateTree(bs, ValidateOptions{Mode: ModeHome}); err != nil {
		t.Errorf("admin: %v", err)
	}
}
