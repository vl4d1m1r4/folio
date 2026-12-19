package blocks

import (
	"strings"
	"testing"
)

// Links and alt text can differ per language: translations[lang] may carry
// a button's href and an image's alt and linkUrl in home/article/product trees.
func TestTranslatedLinksAndAltAcceptedStrict(t *testing.T) {
	bs := parseBlocks(t, `[
	 {"id":"b1","type":"button","visible":true,"order":0,"config":{"label":"Kontakt","href":"/mk/kontakt/"},
	  "translations":{"en":{"label":"Contact","href":"/en/contact/"}}},
	 {"id":"i1","type":"image","visible":true,"order":1,"config":{"src":"/uploads/a.webp","alt":"Влез","linkUrl":"/mk/"},
	  "translations":{"en":{"alt":"Entrance","linkUrl":"/en/"}}}
	]`)
	tol, err := Default().ValidateTree(bs, ValidateOptions{Mode: ModeHome, Langs: []string{"en", "mk"}, Strict: true})
	if err != nil {
		t.Fatalf("strict rejected translated links: %v", err)
	}
	if len(tol) != 0 {
		t.Fatalf("tolerated = %+v", tol)
	}
}

func TestTranslatedNonLinkFieldStillRejected(t *testing.T) {
	bs := parseBlocks(t, `[
	 {"id":"b1","type":"button","visible":true,"order":0,"config":{"label":"Go"},
	  "translations":{"en":{"variant":"outline"}}},
	 {"id":"i1","type":"image","visible":true,"order":1,"config":{"src":"/uploads/a.webp"},
	  "translations":{"en":{"src":"/uploads/b.webp"}}}
	]`)
	_, err := Default().ValidateTree(bs, ValidateOptions{Mode: ModeHome, Langs: []string{"en"}, Strict: true})
	if err == nil {
		t.Fatal("want an error")
	}
	for _, want := range []string{
		`sections[0].translations.en.variant: not a translatable field of "button"`,
		`sections[1].translations.en.src: not a translatable field of "image"`,
	} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("missing %q in: %v", want, err)
		}
	}
}

func TestImageIntrinsicSize(t *testing.T) {
	img := func(w, h string) []Block {
		return parseBlocks(t, `[{"id":"i1","type":"image","visible":true,"order":0,"config":{"src":"/uploads/a.webp","imgWidth":`+w+`,"imgHeight":`+h+`}}]`)
	}
	if _, err := Default().ValidateTree(img("1200", "800"), ValidateOptions{Mode: ModeHome, Strict: true}); err != nil {
		t.Fatalf("positive integers rejected: %v", err)
	}
	for _, bad := range [][2]string{{"0", "800"}, {"1200", "-1"}, {`"1200"`, "800"}, {`"1\" onerror=\"x"`, "2"}, {"12.5", "800"}} {
		_, err := Default().ValidateTree(img(bad[0], bad[1]), ValidateOptions{Mode: ModeHome, Strict: true})
		if err == nil || !strings.Contains(err.Error(), "sections[0].config.img") {
			t.Errorf("imgWidth=%s imgHeight=%s: err = %v", bad[0], bad[1], err)
		}
	}
}

// A translated link is checked like config: an agent without the code scope
// can't put a script URL in it.
func TestTranslatedLinksNoScript(t *testing.T) {
	bs := parseBlocks(t, `[
	 {"id":"b1","type":"button","visible":true,"order":0,"config":{"label":"Go","href":"/"},
	  "translations":{"en":{"href":"javascript:alert(1)"}}},
	 {"id":"i1","type":"image","visible":true,"order":1,"config":{"src":"/uploads/a.webp","alt":"A"},
	  "translations":{"en":{"linkUrl":"data:text/html,<script>alert(1)</script>"}}}
	]`)
	_, err := Default().ValidateTree(bs, ValidateOptions{Mode: ModeHome, Langs: []string{"en"}, Strict: true, NoScript: true})
	if err == nil {
		t.Fatal("want an error")
	}
	for _, want := range []string{"sections[0].translations.en.href", "sections[1].translations.en.linkUrl"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("missing %q in: %v", want, err)
		}
	}
	if !strings.Contains(err.Error(), ScriptScopeHint) {
		t.Errorf("no scope hint in: %v", err)
	}
}
