package blocks

import (
	"strings"
	"testing"
)

// productCardTree is buildDefaultProductCard() (blockUtils.ts) with the keys
// the apply*Defaults functions add to every block: a bordered card, the image
// on top and a padded container with title, excerpt and price.
const productCardTree = `[
 {"id":"product-card-1","type":"product-card","visible":true,"order":0,
  "config":{"direction":"col","wrap":"nowrap","justify":"start","align":"stretch","width":"w-full","height":"h-full",
    "gapX":0,"gapY":0,"paddingTop":0,"paddingBottom":0,"paddingLeft":0,"paddingRight":0,
    "marginTop":0,"marginBottom":0,"marginLeft":0,"marginRight":0,
    "backgroundColor":"var(--color-bg-surface)","borderRadius":8,"textColor":null,
    "customStyle":"border:1px solid var(--color-border);overflow:hidden;","elementId":null,"productId":null},
  "translations":{},
  "children":[
   {"id":"product-image-1","type":"product-image","visible":true,"order":0,
    "config":{"aspectRatio":"4/3","objectFit":"cover","borderRadius":0,"paddingTop":0,"paddingBottom":0,"paddingLeft":0,"paddingRight":0,"marginTop":0,"marginBottom":0,"marginLeft":0,"marginRight":0},"translations":{}},
   {"id":"container-1","type":"container","visible":true,"order":1,
    "config":{"direction":"col","wrap":"nowrap","justify":"start","align":"stretch","width":"w-full","height":"h-auto",
      "gapX":0,"gapY":2,"paddingTop":5,"paddingBottom":5,"paddingLeft":5,"paddingRight":5,
      "marginTop":0,"marginBottom":0,"marginLeft":0,"marginRight":0,
      "backgroundColor":null,"backgroundImage":null,"backgroundSize":"cover","backgroundPosition":"center","backgroundOverlay":null,
      "borderRadius":0,"textColor":null,"customStyle":null,"elementId":null,
      "animation":null,"animTrigger":"scroll","animDuration":600,"animEasing":"ease-out","animDelay":0,"animOnce":true},
    "translations":{},
    "children":[
     {"id":"product-title-1","type":"product-title","visible":true,"order":0,
      "config":{"tag":"h3","fontSize":18,"fontWeight":"bold","textAlign":"left","color":null,"italic":false,"letterSpacing":0,"lineHeight":null,
        "textTransform":"none","textDecoration":"none","bgColor":null,"paddingTop":0,"paddingBottom":0,"paddingLeft":0,"paddingRight":0,
        "marginTop":0,"marginBottom":0,"marginLeft":0,"marginRight":0,"maxWidth":"","minHeight":0,"elementId":"","customStyle":"",
        "animation":null,"animTrigger":"scroll","animDuration":600,"animEasing":"ease-out","animDelay":0,"animOnce":true},"translations":{}},
     {"id":"product-excerpt-1","type":"product-excerpt","visible":true,"order":1,
      "config":{"tag":"p","fontSize":14,"fontWeight":"normal","color":"var(--color-muted)","lineClamp":3,"maxWidth":"","minHeight":0,"elementId":"","customStyle":""},"translations":{}},
     {"id":"product-price-1","type":"product-price","visible":true,"order":2,
      "config":{"tag":"p","fontSize":14,"fontWeight":"semibold","marginTop":2,"color":null},"translations":{}},
     {"id":"product-category-1","type":"product-category","visible":true,"order":3,"config":{"tag":"p","color":"var(--color-muted)"},"translations":{}},
     {"id":"product-sku-1","type":"product-sku","visible":true,"order":4,"config":{"tag":"p","color":"var(--color-muted)"},"translations":{}},
     {"id":"product-duration-1","type":"product-duration","visible":true,"order":5,"config":{"tag":"p","color":"var(--color-muted)"},"translations":{}}
    ]}
  ]}
]`

// productGridTree is a grid as buildDefaultProductGridChildren() makes it,
// bound to a category, with a legacy slug left by an older layout.
const productGridTree = `[
 {"id":"product-grid-1","type":"product-grid","visible":true,"order":0,
  "config":{"source":"category","category_id":3,"category_slug":"","max_count":6,"grid_cols":3,"gap":6,"show_view_all":true,"padding_top":10,"padding_bottom":10,"elementId":"","customClass":""},
  "translations":{},
  "children":[
   {"id":"product-card-2","type":"product-card","visible":true,"order":0,"config":{"direction":"col","gapY":2,"productSlug":null},"translations":{},
    "children":[
     {"id":"pi","type":"product-image","visible":true,"order":0,"config":{"aspectRatio":"1/1"}},
     {"id":"pt","type":"product-title","visible":true,"order":1,"config":{}},
     {"id":"pp","type":"product-price","visible":true,"order":2,"config":{}}
    ]}
  ]}
]`

// productLayoutTree is a product layout: gallery, headline, price, buy box,
// booking and description, with the keys their inspectors write.
const productLayoutTree = `[
 {"id":"g","type":"product-gallery","visible":true,"order":0,"config":{"height":480,"thumbs":true,"rounded":"xl","elementId":null,"customStyle":null,"customClass":"gal"}},
 {"id":"t","type":"product-title","visible":true,"order":1,"config":{"tag":"h1","fontSize":36,"letterSpacing":-2,"marginBottom":4}},
 {"id":"p","type":"product-price","visible":true,"order":2,"config":{"tag":"p","fontSize":24}},
 {"id":"b","type":"product-buy","visible":true,"order":3,"config":{"buttonStyle":"outline","showQuantity":false,"elementId":"","customClass":""}},
 {"id":"k","type":"booking","visible":true,"order":4,"config":{"elementId":"book","customClass":""}},
 {"id":"d","type":"product-description","visible":true,"order":5,
  "config":{"direction":"col","wrap":"nowrap","justify":"start","align":"start","width":"w-prose","height":"h-auto","gapX":0,"gapY":0,
    "paddingTop":6,"paddingBottom":6,"paddingLeft":0,"paddingRight":0,"marginTop":0,"marginBottom":0,"marginLeft":0,"marginRight":0,
    "backgroundColor":null,"borderRadius":0,"textColor":null,"customStyle":null,"elementId":null,"prose":true,
    "animation":"fade-in","animTrigger":"scroll","animDuration":600,"animEasing":"ease-out","animDelay":0,"animOnce":true}}
]`

func TestProductBlocksStrictAcceptsAdminData(t *testing.T) {
	for name, tc := range map[string]struct {
		tree string
		mode Mode
	}{
		"card in the product card builder": {productCardTree, ModeProduct},
		"standalone card in a home tree":   {productCardTree, ModeHome},
		"standalone card in a page tree":   {productCardTree, ModePage},
		"standalone card in an article":    {productCardTree, ModeArticle},
		"grid in a home tree":              {productGridTree, ModeHome},
		"grid in a page tree":              {productGridTree, ModePage},
		"grid in a product layout":         {productGridTree, ModeProduct},
		"product layout":                   {productLayoutTree, ModeProduct},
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

// The grid inspector's num() writes 0 for an emptied field (parseInt gives
// NaN); the gallery height input falls back to 480; the field blocks' px
// spacing inputs do not clamp; the card's container editor clamps at 0.
func TestProductBlocksStrictAcceptsUnclampedAdminNumbers(t *testing.T) {
	tree := `[
 {"id":"g","type":"product-grid","visible":true,"order":0,"config":{"max_count":0,"gap":0,"padding_top":0,"padding_bottom":0,"grid_cols":4,"category_id":null},"children":[]},
 {"id":"i","type":"product-image","visible":true,"order":1,"config":{"borderRadius":null,"paddingTop":-2,"marginLeft":"[-5px]"}},
 {"id":"t","type":"product-title","visible":true,"order":2,"config":{"paddingLeft":"[-3px]","marginTop":-1,"minHeight":-5,"fontSize":500}},
 {"id":"e","type":"product-excerpt","visible":true,"order":3,"config":{"lineClamp":0,"fontSize":null}},
 {"id":"c","type":"product-card","visible":true,"order":4,"config":{"borderRadius":-4,"paddingTop":"[10.5px]","width":"400px","height":"320px","productId":12}}]`
	if _, err := Default().ValidateTree(parseBlocks(t, tree), ValidateOptions{Mode: ModeHome, Strict: true}); err != nil {
		t.Fatalf("strict rejected unclamped admin numbers: %v", err)
	}
}

func TestProductBlocksStrictRejectsBadAgentInput(t *testing.T) {
	bad := strings.NewReplacer(
		`"source":"category"`, `"source":"tag"`,
		`"grid_cols":3`, `"grid_cols":5`,
		`"category_id":3`, `"category_id":"3"`,
		`"aspectRatio":"1/1"`, `"aspectRatio":"21/9"`,
		`"productSlug":null`, `"productSlug":null,"content":"x"`,
	).Replace(productGridTree)
	_, err := Default().ValidateTree(parseBlocks(t, bad), ValidateOptions{Mode: ModeHome, Strict: true})
	if err == nil {
		t.Fatal("want an error")
	}
	for _, want := range []string{
		"sections[0].config.source: must be one of latest|featured|category",
		"sections[0].config.grid_cols: must be one of 1|2|3|4",
		"sections[0].config.category_id: must be null or integer, got string",
		"sections[0].children[0].children[0].config.aspectRatio: must be one of 16/9|4/3|3/2|1/1",
		"sections[0].children[0].config.content: unknown key",
	} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("missing %q in: %v", want, err)
		}
	}

	bad = strings.NewReplacer(
		`"rounded":"xl"`, `"rounded":"3xl"`,
		`"height":480`, `"height":0`,
		`"buttonStyle":"outline"`, `"buttonStyle":"ghost"`,
		`"showQuantity":false`, `"showQuantity":"no"`,
		`"elementId":"book"`, `"elementId":"book","label":"x"`,
	).Replace(productLayoutTree)
	_, err = Default().ValidateTree(parseBlocks(t, bad), ValidateOptions{Mode: ModeProduct, Strict: true})
	if err == nil {
		t.Fatal("want an error")
	}
	for _, want := range []string{
		"sections[0].config.rounded: must be one of none|sm|md|lg|xl|2xl|full",
		"sections[0].config.height",
		"sections[3].config.buttonStyle: must be one of primary|outline",
		"sections[3].config.showQuantity: must be boolean, got string",
		"sections[4].config.label: unknown key",
	} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("missing %q in: %v", want, err)
		}
	}

	// The product-only blocks are not available in other layouts, a grid takes
	// cards only, and a field block has no content to set.
	misplaced := `[{"id":"g","type":"product-grid","visible":true,"order":0,"config":{},"children":[{"id":"t","type":"product-title","visible":true,"order":0,"config":{}}]},
 {"id":"b","type":"booking","visible":true,"order":1,"config":{}},
 {"id":"y","type":"product-buy","visible":true,"order":2,"config":{}},
 {"id":"s","type":"product-title","visible":true,"order":3,"config":{"content":"Hi"}}]`
	_, err = Default().ValidateTree(parseBlocks(t, misplaced), ValidateOptions{Mode: ModeHome, Strict: true})
	if err == nil {
		t.Fatal("want placement errors")
	}
	for _, want := range []string{
		`sections[0].children[0].type: "product-title" is not allowed inside "product-grid"`,
		`sections[1].type: "booking" is not available in home trees`,
		`sections[2].type: "product-buy" is not available in home trees`,
		`sections[3].config.content: unknown key`,
	} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("missing %q in: %v", want, err)
		}
	}
}

func TestProductBlocksTolerantKeepsUnknownKeys(t *testing.T) {
	bad := strings.NewReplacer(
		`"source":"category"`, `"source":"category","legacyKey":1`,
		`"aspectRatio":"1/1"`, `"aspectRatio":"1/1","linkUrl":"/x"`,
	).Replace(productGridTree)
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

	wrong := strings.Replace(productGridTree, `"max_count":6`, `"max_count":"6"`, 1)
	if _, err := Default().ValidateTree(parseBlocks(t, wrong), ValidateOptions{Mode: ModeHome}); err == nil {
		t.Fatal("want a type error for max_count")
	}
}
