package blocks

import (
	"strings"
	"testing"
)

// layoutTree is the shape of the admin's header preset (presets.ts
// buildNavPreset, minus its nav-links block): a Container row holding a brand
// Text and a Button, plus a card Container with a background image, an overlay
// and the layout and content blocks around it. Values are what the admin
// writes, including "" for unset ids and "[Npx]" spacing.
const layoutTree = `[
 {"id":"container-1","type":"container","visible":true,"order":0,"config":{
   "direction":"row","wrap":"nowrap","justify":"between","align":"center","width":"w-full","height":"h-auto",
   "gapX":4,"gapY":0,"paddingTop":4,"paddingBottom":4,"paddingLeft":6,"paddingRight":6,
   "marginTop":0,"marginBottom":0,"marginLeft":0,"marginRight":0,
   "backgroundColor":null,"backgroundImage":null,"backgroundSize":"cover","backgroundPosition":"center",
   "backgroundOverlay":null,"borderRadius":0,"textColor":null,"customStyle":null,"elementId":null,
   "animation":null,"animTrigger":"scroll","animDuration":600,"animEasing":"ease-out","animDelay":0,"animOnce":true},
  "translations":{},
  "children":[
   {"id":"text-1","type":"text","visible":true,"order":0,"config":{
     "tag":"p","content":"","fontSize":18,"fontWeight":"bold","textAlign":"left","color":null,"italic":false,
     "letterSpacing":0,"lineHeight":null,"textTransform":"none","textDecoration":"none","bgColor":null,
     "paddingTop":0,"paddingBottom":0,"paddingLeft":0,"paddingRight":0,
     "marginTop":"[-10px]","marginBottom":"[10px]","marginLeft":0,"marginRight":0,
     "maxWidth":"","minHeight":0,"elementId":"","customStyle":"",
     "animation":null,"animTrigger":"scroll","animDuration":600,"animEasing":"ease-out","animDelay":0,"animOnce":true},
    "translations":{"en":{"content":"Site Name"},"mk":{"content":"Име"}}},
   {"id":"button-1","type":"button","visible":true,"order":1,"config":{
     "label":"Click Me","href":"/contact","target":"_self","variant":"filled","size":"sm","align":"left",
     "bgColor":null,"textColor":null,"borderColor":null,"borderRadius":6,"fontWeight":"semibold","linkToProduct":false,
     "paddingTop":0,"paddingBottom":0,"paddingLeft":0,"paddingRight":0,
     "marginTop":0,"marginBottom":0,"marginLeft":0,"marginRight":0,"elementId":"","customStyle":"",
     "animation":null,"animTrigger":"scroll","animDuration":600,"animEasing":"ease-out","animDelay":0,"animOnce":true},
    "translations":{"en":{"label":"Contact"}}}
  ]},
 {"id":"container-2","type":"container","visible":true,"order":1,"config":{
   "direction":"col","width":"400px","height":"h-screen","backgroundImage":"/uploads/a.webp",
   "backgroundSize":"100% 100%","backgroundPosition":"top left","backgroundOverlay":"#00000080","customClass":"hero-card"},
  "children":[
   {"id":"image-1","type":"image","visible":true,"order":0,"config":{
     "src":"/uploads/a.webp","alt":"","width":"w-full","height":"h-auto","objectFit":"cover","aspectRatio":"auto",
     "borderRadius":0,"paddingTop":0,"marginTop":-2,"elementId":"","customStyle":""}},
   {"id":"slideshow-1","type":"slideshow","visible":true,"order":1,"config":{
     "width":"w-full","height":"h-96","direction":"horizontal","transition":"slide","duration":500,
     "easing":"ease-in-out","autoAdvance":0,"loop":true,"showArrows":true,"showDots":true,"swipe":true},
    "children":[{"id":"container-3","type":"container","visible":true,"order":0,"config":{}}]},
   {"id":"video-1","type":"video","visible":true,"order":2,"config":{
     "url":"","title":"","caption":"","aspectRatio":"16 / 9","autoplay":false,"controls":true,"elementId":"","customStyle":""}},
   {"id":"gallery-1","type":"gallery","visible":true,"order":3,"config":{
     "items":[{"src":"/uploads/a.webp","alt":"","caption":""}],"columns":3,"imageHeight":280,"lightbox":true,
     "elementId":null,"customStyle":null}},
   {"id":"rich-text-1","type":"rich-text","visible":true,"order":4,"config":{"content":"<p>Hi</p>","elementId":null,"customStyle":null}}
  ]}
]`

func TestLayoutBlocksStrictAcceptsAdminData(t *testing.T) {
	bs := parseBlocks(t, layoutTree)
	tol, err := Default().ValidateTree(bs, ValidateOptions{Mode: ModeHome, Langs: []string{"en", "mk"}, Strict: true})
	if err != nil {
		t.Fatalf("strict rejected admin data: %v", err)
	}
	if len(tol) != 0 {
		t.Fatalf("tolerated = %+v", tol)
	}
}

func TestLayoutBlocksStrictRejectsBadAgentInput(t *testing.T) {
	bad := strings.NewReplacer(
		`"backgroundOverlay":"#00000080"`, `"backgroundOverlay":"#00000080","bogus":1`,
		`"direction":"row"`, `"direction":"diagonal"`,
		`"swipe":true`, `"swipe":"yes"`,
		`"translations":{"en":{"label":"Contact"}}`, `"translations":{"en":{"variant":"outline"}}`,
	).Replace(layoutTree)
	_, err := Default().ValidateTree(parseBlocks(t, bad), ValidateOptions{Mode: ModeHome, Strict: true})
	if err == nil {
		t.Fatal("want an error")
	}
	for _, want := range []string{
		"sections[1].config.bogus: unknown key",
		"sections[0].config.direction: must be one of row|col",
		"sections[1].children[1].config.swipe: must be boolean, got string",
		"sections[0].children[1].translations.en.variant: not a translatable field of \"button\"",
	} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("missing %q in: %v", want, err)
		}
	}
}

func TestLayoutBlocksTolerantKeepsUnknownKeys(t *testing.T) {
	bad := strings.NewReplacer(
		`"backgroundOverlay":"#00000080"`, `"backgroundOverlay":"#00000080","legacyKey":1`,
		`"loop":true`, `"loop":true,"customStyle":"x"`,
		`"animOnce":true},
    "translations":{"en":{"label":"Contact"}}`, `"animOnce":true,"legacy":1},
    "translations":{"en":{"label":"Contact"}}`,
	).Replace(layoutTree)
	tol, err := Default().ValidateTree(parseBlocks(t, bad), ValidateOptions{Mode: ModeHome})
	if err != nil {
		t.Fatalf("tolerant rejected unknown keys: %v", err)
	}
	paths := map[string]bool{}
	for _, is := range tol {
		paths[is.Path] = true
	}
	for _, p := range []string{
		"sections[1].config.legacyKey",
		"sections[1].children[1].config.customStyle", // slideshow has no customStyle
		"sections[0].children[1].config.legacy",
	} {
		if !paths[p] {
			t.Errorf("missing tolerated %s in %+v", p, tol)
		}
	}

	// A wrong value type is still an error when tolerant.
	wrong := strings.Replace(layoutTree, `"columns":3`, `"columns":"3"`, 1)
	if _, err := Default().ValidateTree(parseBlocks(t, wrong), ValidateOptions{Mode: ModeHome}); err == nil {
		t.Fatal("want a type error for gallery columns")
	}
}

// storedShapesTree holds value shapes found in real stored trees (written by
// imports and older tools) and shapes the admin can store (a typed negative
// padding), all of which the renderer and the admin canvas handle.
const storedShapesTree = `[
 {"id":"c","type":"container","visible":true,"order":0,"config":{
   "backgroundImage":"/uploads/a.webp","backgroundPosition":"center 60%",
   "paddingTop":-1,"paddingBottom":"[-5px]","gapX":-2},
  "children":[
   {"id":"t","type":"text","visible":true,"order":0,"config":{"content":"Hi","lineHeight":"1.35"}},
   {"id":"i","type":"image","visible":true,"order":1,"config":{"src":"/uploads/a.webp","aspectRatio":null}}
  ]},
 {"id":"at","type":"article-title","visible":true,"order":1,"config":{"lineHeight":"1.3"}}
]`

func TestStoredValueShapesValidate(t *testing.T) {
	r := Default()
	opts := ValidateOptions{Mode: ModeHome, Strict: true}
	if _, err := r.ValidateTree(parseBlocks(t, storedShapesTree), ValidateOptions{Mode: ModeArticle, Strict: true}); err != nil {
		t.Fatalf("stored shapes rejected: %v", err)
	}
	for from, to := range map[string]string{
		`"lineHeight":"1.35"`:               `"lineHeight":"tall"`,
		`"backgroundPosition":"center 60%"`: `"backgroundPosition":"center;color:red"`,
		`"paddingBottom":"[-5px]"`:          `"paddingBottom":"[5em]"`,
		`"aspectRatio":null`:                `"aspectRatio":4`,
	} {
		tree := strings.Replace(storedShapesTree, from, to, 1)
		tree = strings.Replace(tree, `{"id":"at","type":"article-title","visible":true,"order":1,"config":{"lineHeight":"1.3"}}`, `{"id":"x","type":"text","visible":true,"order":1,"config":{}}`, 1)
		if _, err := r.ValidateTree(parseBlocks(t, tree), opts); err == nil {
			t.Errorf("%s accepted", to)
		}
	}
}

func TestTextBlockAcceptsSpanAndDiv(t *testing.T) {
	for _, tag := range []string{"span", "div"} {
		bs := parseBlocks(t, `[{"id":"t1","type":"text","visible":true,"order":0,"config":{"tag":"`+tag+`","content":"x"}}]`)
		if _, err := Default().ValidateTree(bs, ValidateOptions{Mode: ModeHome, Strict: true}); err != nil {
			t.Errorf("tag %s rejected: %v", tag, err)
		}
	}
	bs := parseBlocks(t, `[{"id":"t1","type":"text","visible":true,"order":0,"config":{"tag":"section","content":"x"}}]`)
	if _, err := Default().ValidateTree(bs, ValidateOptions{Mode: ModeHome, Strict: true}); err == nil {
		t.Error("tag section accepted")
	}
}
