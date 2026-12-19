package blocks

import (
	"strings"
	"testing"
)

// articleGridTree is what buildDefaultArticleGridChildren() makes in the
// admin (blockUtils.ts): a grid whose card holds an image and a padded
// container with tag, title, excerpt and date, every config key set by the
// apply*Defaults functions. It is used in a home tree.
const articleGridTree = `[
 {"id":"article-grid-1","type":"article-grid","visible":true,"order":0,
  "config":{"source":"latest","tag_filter":"","max_count":6,"grid_cols":3,"gap":6,"show_view_all":true,"padding_top":10,"padding_bottom":10},
  "translations":{},
  "children":[
  {"id":"article-card-1","type":"article-card","visible":true,"order":0,
   "config":{"direction":"col","wrap":"nowrap","justify":"start","align":"start","width":"w-full","height":"h-auto",
     "gapX":0,"gapY":2,"paddingTop":2,"paddingBottom":2,"paddingLeft":2,"paddingRight":2,
     "marginTop":0,"marginBottom":0,"marginLeft":0,"marginRight":0,
     "backgroundColor":null,"borderRadius":8,"textColor":null,"customStyle":null,"elementId":null,"articleId":null},
   "translations":{},
   "children":[
    {"id":"article-image-1","type":"article-image","visible":true,"order":0,
     "config":{"aspectRatio":"16/9","objectFit":"cover","borderRadius":0,"paddingTop":0,"paddingBottom":0,"paddingLeft":0,"paddingRight":0,"marginTop":0,"marginBottom":0,"marginLeft":0,"marginRight":0},"translations":{}},
    {"id":"container-1","type":"container","visible":true,"order":1,
     "config":{"direction":"col","wrap":"nowrap","justify":"start","align":"start","width":"w-full","height":"h-auto",
       "gapX":0,"gapY":2,"paddingTop":4,"paddingBottom":4,"paddingLeft":4,"paddingRight":4,
       "marginTop":0,"marginBottom":0,"marginLeft":0,"marginRight":0,
       "backgroundColor":null,"backgroundImage":null,"backgroundSize":"cover","backgroundPosition":"center","backgroundOverlay":null,
       "borderRadius":0,"textColor":null,"customStyle":null,"elementId":null,
       "animation":null,"animTrigger":"scroll","animDuration":600,"animEasing":"ease-out","animDelay":0,"animOnce":true},
     "translations":{},
     "children":[
      {"id":"article-tag-1","type":"article-tag","visible":true,"order":0,
       "config":{"tag":"p","fontWeight":"semibold","fontSize":null,"textAlign":"left","color":null,"bgColor":null,"paddingTop":0,"paddingBottom":0,"paddingLeft":0,"paddingRight":0,"marginTop":0,"marginBottom":0,"marginLeft":0,"marginRight":0},"translations":{}},
      {"id":"article-title-1","type":"article-title","visible":true,"order":1,
       "config":{"tag":"h3","fontWeight":"bold","fontSize":null,"textAlign":"left","color":null,"paddingTop":0,"paddingBottom":0,"paddingLeft":0,"paddingRight":0,"marginTop":0,"marginBottom":0,"marginLeft":0,"marginRight":0},"translations":{}},
      {"id":"article-excerpt-1","type":"article-excerpt","visible":true,"order":2,
       "config":{"tag":"p","fontWeight":"normal","fontSize":null,"textAlign":"left","color":null,"lineClamp":3,"paddingTop":0,"paddingBottom":0,"paddingLeft":0,"paddingRight":0,"marginTop":0,"marginBottom":0,"marginLeft":0,"marginRight":0},"translations":{}},
      {"id":"article-date-1","type":"article-date","visible":true,"order":3,
       "config":{"tag":"p","fontWeight":"normal","fontSize":12,"textAlign":"left","color":null,"showUpdated":false,"paddingTop":0,"paddingBottom":0,"paddingLeft":0,"paddingRight":0,"marginTop":0,"marginBottom":0,"marginLeft":0,"marginRight":0},"translations":{}}
     ]}
   ]}
  ]}
]`

// articleLayoutTree is an article layout: field blocks plus the body, with
// the extras the inspectors add (customClass, a legacy slug-bound card).
const articleLayoutTree = `[
 {"id":"d","type":"article-date","visible":true,"order":0,"config":{"tag":"p","fontSize":12,"showUpdated":true,"customClass":"byline","elementId":"","customStyle":""}},
 {"id":"t","type":"article-title","visible":true,"order":1,"config":{"tag":"h1","fontSize":40,"letterSpacing":-2,"marginBottom":4}},
 {"id":"i","type":"article-image","visible":true,"order":2,"config":{"aspectRatio":"3/2","objectFit":"contain","borderRadius":12,"elementId":"cover","customClass":"c","customStyle":""}},
 {"id":"b","type":"article-body","visible":true,"order":3,
  "config":{"direction":"col","wrap":"nowrap","justify":"start","align":"start","width":"w-prose","height":"h-auto","gapX":0,"gapY":0,
    "paddingTop":6,"paddingBottom":6,"paddingLeft":0,"paddingRight":0,"marginTop":0,"marginBottom":0,"marginLeft":0,"marginRight":0,
    "backgroundColor":null,"borderRadius":0,"textColor":null,"customStyle":null,"elementId":null,"prose":false,
    "animation":"fade-in","animTrigger":"scroll","animDuration":600,"animEasing":"ease-out","animDelay":0,"animOnce":true}},
 {"id":"c","type":"article-card","visible":true,"order":4,"config":{"articleSlug":"hello","articleId":null,"borderRadius":8}}
]`

func TestArticleBlocksStrictAcceptsAdminData(t *testing.T) {
	for name, tc := range map[string]struct {
		tree string
		mode Mode
	}{
		"grid in a home tree":     {articleGridTree, ModeHome},
		"grid in a page tree":     {articleGridTree, ModePage},
		"grid in an article tree": {articleGridTree, ModeArticle},
		"article layout":          {articleLayoutTree, ModeArticle},
	} {
		tol, err := Default().ValidateTree(parseBlocks(t, tc.tree), ValidateOptions{Mode: tc.mode, Langs: []string{"en"}, Strict: true})
		if err != nil {
			t.Fatalf("%s: strict rejected admin data: %v", name, err)
		}
		if len(tol) != 0 {
			t.Fatalf("%s: tolerated = %+v", name, tol)
		}
	}
}

// The admin's number inputs write whatever was typed. parseInt of an emptied
// field is NaN, which JSON.stringify turns into null; the px spacing inputs
// of the field blocks do not clamp (negative padding); the container editor
// used by card and body clamps at 0 in fromPx.
func TestArticleBlocksStrictAcceptsUnclampedAdminNumbers(t *testing.T) {
	tree := `[
 {"id":"g","type":"article-grid","visible":true,"order":0,"config":{"max_count":null,"gap":null,"padding_top":null,"padding_bottom":0,"grid_cols":4},"children":[]},
 {"id":"i","type":"article-image","visible":true,"order":1,"config":{"borderRadius":null,"paddingTop":-2,"marginLeft":"[-5px]"}},
 {"id":"t","type":"article-title","visible":true,"order":2,"config":{"paddingLeft":"[-3px]","marginTop":-1,"minHeight":-5,"fontSize":500}},
 {"id":"c","type":"article-card","visible":true,"order":3,"config":{"borderRadius":-4,"paddingTop":"[10.5px]","width":"400px","height":"320px","articleId":12}}]`
	if _, err := Default().ValidateTree(parseBlocks(t, tree), ValidateOptions{Mode: ModeHome, Strict: true}); err != nil {
		t.Fatalf("strict rejected unclamped admin numbers: %v", err)
	}
}

func TestArticleBlocksStrictRejectsBadAgentInput(t *testing.T) {
	bad := strings.NewReplacer(
		`"source":"latest"`, `"source":"popular"`,
		`"grid_cols":3`, `"grid_cols":5`,
		`"aspectRatio":"16/9"`, `"aspectRatio":"21/9"`,
		`"lineClamp":3`, `"lineClamp":"3"`,
		`"showUpdated":false`, `"showUpdated":false,"content":"x"`,
		`"articleId":null`, `"articleId":"7"`,
		`"paddingTop":4,"paddingBottom":4`, `"paddingTop":-4,"paddingBottom":4`,
	).Replace(articleGridTree)
	_, err := Default().ValidateTree(parseBlocks(t, bad), ValidateOptions{Mode: ModeHome, Strict: true})
	if err == nil {
		t.Fatal("want an error")
	}
	for _, want := range []string{
		"sections[0].config.source: must be one of latest|featured|tag",
		"sections[0].config.grid_cols: must be one of 1|2|3|4",
		"sections[0].children[0].children[0].config.aspectRatio: must be one of 16/9|4/3|3/2|1/1",
		"sections[0].children[0].children[1].children[2].config.lineClamp: must be one of 0|2|3|4|5",
		"sections[0].children[0].children[1].children[3].config.content: unknown key",
		"sections[0].children[0].config.articleId: must be null or integer, got string",
	} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("missing %q in: %v", want, err)
		}
	}

	// linkUrl is computed at build time by article-image.njk, never stored.
	link := strings.Replace(articleGridTree, `"aspectRatio":"16/9"`, `"aspectRatio":"16/9","linkUrl":"/x"`, 1)
	_, err = Default().ValidateTree(parseBlocks(t, link), ValidateOptions{Mode: ModeHome, Strict: true})
	if err == nil || !strings.Contains(err.Error(), "sections[0].children[0].children[0].config.linkUrl: unknown key") {
		t.Errorf("want linkUrl rejected as an unknown key, got %v", err)
	}

	// A grid takes cards only; the body is article-layout only and has no children.
	misplaced := `[{"id":"g","type":"article-grid","visible":true,"order":0,"config":{},"children":[{"id":"t","type":"article-title","visible":true,"order":0,"config":{}}]},
 {"id":"b","type":"article-body","visible":true,"order":1,"config":{}}]`
	_, err = Default().ValidateTree(parseBlocks(t, misplaced), ValidateOptions{Mode: ModeHome, Strict: true})
	if err == nil {
		t.Fatal("want placement errors")
	}
	for _, want := range []string{
		`sections[0].children[0].type: "article-title" is not allowed inside "article-grid"`,
		`sections[1].type: "article-body" is not available in home trees`,
	} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("missing %q in: %v", want, err)
		}
	}
}

func TestArticleBlocksTolerantKeepsUnknownKeys(t *testing.T) {
	bad := strings.NewReplacer(
		`"source":"latest"`, `"source":"latest","legacyKey":1`,
		`"aspectRatio":"16/9"`, `"aspectRatio":"16/9","linkUrl":"/x"`,
	).Replace(articleGridTree)
	tol, err := Default().ValidateTree(parseBlocks(t, bad), ValidateOptions{Mode: ModeHome})
	if err != nil {
		t.Fatalf("tolerant rejected unknown keys: %v", err)
	}
	paths := map[string]bool{}
	for _, is := range tol {
		paths[is.Path] = true
	}
	for _, p := range []string{"sections[0].config.legacyKey", "sections[0].children[0].children[0].config.linkUrl"} {
		if !paths[p] {
			t.Errorf("missing tolerated %s in %+v", p, tol)
		}
	}

	wrong := strings.Replace(articleGridTree, `"max_count":6`, `"max_count":"6"`, 1)
	if _, err := Default().ValidateTree(parseBlocks(t, wrong), ValidateOptions{Mode: ModeHome}); err == nil {
		t.Fatal("want a type error for max_count")
	}
}
