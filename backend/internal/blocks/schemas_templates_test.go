package blocks

import (
	"strings"
	"testing"
)

// templatesHomeTree is the home layout main.go seeds (hero, featured, latest,
// newsletter, cta), plus an image-text and a testimonials block and a contact
// form as the admin writes them: text per language in translations, ids and
// styles as null or "", image_position and max_count set by the block factory.
const templatesHomeTree = `[
 {"id":"hero","type":"hero","visible":true,"order":0,"config":{"bg_image":"/uploads/a.webp","elementId":null,"customStyle":null},
  "translations":{"en":{"headline":"My Blog","subheadline":"","cta_label":"Book a free call","cta_url":""},"mk":{"headline":"Мој блог"}}},
 {"id":"featured","type":"featured-articles","visible":true,"order":1,"config":{"max_count":4},"translations":{"en":{"title":"Featured"}}},
 {"id":"latest","type":"latest-articles","visible":true,"order":2,"config":{"max_count":6,"customClass":"latest","elementId":"","customStyle":""},"translations":{"en":{"title":"Latest Articles"}}},
 {"id":"image-text-1","type":"image-text","visible":true,"order":3,"config":{"image_url":"/uploads/b.webp","image_position":"right","elementId":null,"customStyle":null},
  "translations":{"en":{"headline":"About","body":"<p>Hello <strong>there</strong></p>"}}},
 {"id":"testimonials-1","type":"testimonials","visible":true,"order":4,"config":{"items":[{"quote":"Great","author":"Ana","role":""}],"elementId":null,"customStyle":null},
  "translations":{"en":{"title":"Kind words"}}},
 {"id":"newsletter","type":"newsletter","visible":true,"order":5,"config":{},
  "translations":{"en":{"headline":"Stay in the loop","body":"Get the latest articles delivered to your inbox.","placeholder":"Your email address","button_label":"Subscribe","success_message":"You're subscribed — thank you!"}}},
 {"id":"cta","type":"cta-band","visible":true,"order":6,"config":{},"translations":{"en":{"headline":"Ready to get started?","body":"","cta_label":"Book a call","cta_url":""}}},
 {"id":"contact-form-1","type":"contact-form","visible":true,"order":7,"config":{"columns":2,"showLastName":true,"showCompany":false,"showPhone":true,"messageRows":5,"elementId":null,"customStyle":null},
  "translations":{"en":{"title":"Contact","intro":"Write to us","submitLabel":"Send","successMessage":"Thanks"}}}
]`

// templatesPageTree is the same kind of blocks in a custom page, where the
// text lives in config.
const templatesPageTree = `[
 {"id":"cta-1","type":"cta-band","visible":true,"order":0,"config":{"headline":"Call us","body":"Any time","cta_label":"Call","cta_url":"/contact","elementId":null,"customStyle":null}},
 {"id":"contact-1","type":"contact-form","visible":true,"order":1,"config":{"title":"Contact","columns":1,"showLastName":true,"showCompany":true,"showPhone":true,"messageRows":5,"elementId":null,"customStyle":null}}
]`

func TestTemplateBlocksStrictAcceptsAdminData(t *testing.T) {
	for name, tc := range map[string]struct {
		tree string
		mode Mode
	}{"home": {templatesHomeTree, ModeHome}, "page": {templatesPageTree, ModePage}} {
		tol, err := Default().ValidateTree(parseBlocks(t, tc.tree), ValidateOptions{Mode: tc.mode, Langs: []string{"en", "mk"}, Strict: true})
		if err != nil {
			t.Fatalf("%s: strict rejected admin data: %v", name, err)
		}
		if len(tol) != 0 {
			t.Fatalf("%s: tolerated = %+v", name, tol)
		}
	}
}

func TestTemplateBlocksStrictRejectsBadAgentInput(t *testing.T) {
	bad := strings.NewReplacer(
		`"bg_image":"/uploads/a.webp"`, `"bg_image":"/uploads/a.webp","bogus":1`,
		`"image_position":"right"`, `"image_position":"middle"`,
		`"author":"Ana"`, `"author":"Ana","stars":5`,
		`"columns":2`, `"columns":3`,
		`"messageRows":5,"elementId":null,"customStyle":null},
  "translations"`, `"messageRows":"5","elementId":null,"customStyle":null},
  "translations"`,
		`"en":{"headline":"Stay in the loop"`, `"en":{"title":"x","headline":"Stay in the loop"`,
	).Replace(templatesHomeTree)
	_, err := Default().ValidateTree(parseBlocks(t, bad), ValidateOptions{Mode: ModeHome, Strict: true})
	if err == nil {
		t.Fatal("want an error")
	}
	for _, want := range []string{
		"sections[0].config.bogus: unknown key",
		"sections[3].config.image_position: must be one of left|right",
		"sections[4].config.items[0].stars: unknown key",
		"sections[7].config.columns: must be one of 1|2",
		"sections[7].config.messageRows: must be number, got string",
		"sections[5].translations.en.title: not a translatable field of \"newsletter\"",
	} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("missing %q in: %v", want, err)
		}
	}
}

func TestTemplateBlocksTolerantKeepsUnknownKeys(t *testing.T) {
	bad := strings.NewReplacer(
		`"bg_image":"/uploads/a.webp"`, `"bg_image":"/uploads/a.webp","legacyKey":1`,
		`"max_count":4`, `"max_count":4,"animation":"fade-in"`,
	).Replace(templatesHomeTree)
	tol, err := Default().ValidateTree(parseBlocks(t, bad), ValidateOptions{Mode: ModeHome})
	if err != nil {
		t.Fatalf("tolerant rejected unknown keys: %v", err)
	}
	paths := map[string]bool{}
	for _, is := range tol {
		paths[is.Path] = true
	}
	for _, p := range []string{"sections[0].config.legacyKey", "sections[1].config.animation"} {
		if !paths[p] {
			t.Errorf("missing tolerated %s in %+v", p, tol)
		}
	}

	wrong := strings.Replace(templatesHomeTree, `"max_count":4`, `"max_count":"4"`, 1)
	if _, err := Default().ValidateTree(parseBlocks(t, wrong), ValidateOptions{Mode: ModeHome}); err == nil {
		t.Fatal("want a type error for max_count")
	}
}

// The admin's number inputs write whatever was typed (max_count has min/max
// HTML attributes only), so out-of-range values must pass strict validation.
func TestTemplateBlocksStrictAcceptsUnclampedAdminNumbers(t *testing.T) {
	tree := `[{"id":"l","type":"latest-articles","visible":true,"order":0,"config":{"max_count":0},"translations":{}},
 {"id":"f","type":"featured-articles","visible":true,"order":1,"config":{"max_count":50},"translations":{}},
 {"id":"b","type":"button","visible":true,"order":2,"config":{"borderRadius":-4,"label":"x"}},
 {"id":"s","type":"slideshow","visible":true,"order":3,"config":{"duration":-1,"autoAdvance":-1},"children":[]}]`
	if _, err := Default().ValidateTree(parseBlocks(t, tree), ValidateOptions{Mode: ModeHome, Strict: true}); err != nil {
		t.Fatalf("strict rejected unclamped admin numbers: %v", err)
	}
}

// The admin's padding inputs do not clamp: -8px is stored as -2 and -5px as
// "[-5px]", so strict validation must accept negative padding.
func TestStrictAcceptsNegativePaddingFromAdmin(t *testing.T) {
	tree := `[{"id":"t","type":"text","visible":true,"order":0,"config":{"content":"x","paddingTop":-2,"paddingLeft":"[-5px]"}},
 {"id":"i","type":"image","visible":true,"order":1,"config":{"src":"/uploads/a.webp","paddingBottom":-2}},
 {"id":"b","type":"button","visible":true,"order":2,"config":{"label":"x","paddingRight":"[-5px]"}},
 {"id":"r","type":"rich-text","visible":true,"order":3,"config":{"content":"<p>x</p>","paddingTop":-1}}]`
	if _, err := Default().ValidateTree(parseBlocks(t, tree), ValidateOptions{Mode: ModeHome, Strict: true}); err != nil {
		t.Fatalf("strict rejected negative padding: %v", err)
	}
}
