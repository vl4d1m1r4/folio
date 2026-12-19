package blocks

import (
	"strings"
	"testing"
)

// navigationTree is a header and footer as the admin writes them: the seeded
// nav-links block from main.go, the footer preset's subnav-links and
// social-links (presets.ts), and a header row with a nav item, a social link,
// the search box and the cart icon, all with the defaults the palette applies
// (including "" for unset ids and classes).
const navigationTree = `[
 {"id":"header-nav-links","type":"nav-links","visible":true,"order":0,"config":{"dropdown_style":"simple","show_language_switcher":true,"link_color":null,"bg_color":null,"sticky":true},"translations":{}},
 {"id":"container-1","type":"container","visible":true,"order":1,"config":{"direction":"row","align":"center","gapX":4},"children":[
  {"id":"subnav-1","type":"subnav-links","visible":true,"order":0,"config":{
    "source":"footer","parent_key":"","layout":"vertical","link_color":null,"children":"dropdown","open_current":true,
    "font_size":14,"text_transform":"uppercase","letter_spacing":0.05,"font_weight":600,"gap":4,"elementId":"","customClass":""}},
  {"id":"subnav-2","type":"subnav-links","visible":true,"order":1,"config":{
    "source":"nav","parent_key":"Services","layout":"horizontal","link_color":"var(--color-accent)","children":"hide","open_current":true,
    "font_size":null,"text_transform":"none","letter_spacing":null,"font_weight":null,"gap":null,"elementId":"","customClass":""}},
  {"id":"single-nav-1","type":"single-nav-item","visible":true,"order":2,"config":{"source":"nav","link_key":"Contact","render_as":"button","link_color":null,"elementId":"","customClass":"cta"}},
  {"id":"social-1","type":"social-links","visible":true,"order":3,"config":{"show_icons":true,"icon_style":"outline","layout":"vertical","link_color":null,"hover_color":null}},
  {"id":"social-2","type":"single-social-link","visible":true,"order":4,"config":{"platform":"twitter","show_icon":true,"link_color":null,"hover_color":"var(--color-text)","elementId":"tw"}},
  {"id":"search-1","type":"search","visible":true,"order":5,"config":{"size":"lg","elementId":"","customClass":""}},
  {"id":"cart-1","type":"cart-icon","visible":true,"order":6,"config":{"size":"sm","color":null,"elementId":"","customClass":""}}
 ]}
]`

func TestNavigationBlocksStrictAcceptsAdminData(t *testing.T) {
	tol, err := Default().ValidateTree(parseBlocks(t, navigationTree), ValidateOptions{Mode: ModeHome, Strict: true})
	if err != nil {
		t.Fatalf("strict rejected admin data: %v", err)
	}
	if len(tol) != 0 {
		t.Fatalf("tolerated = %+v", tol)
	}
}

func TestNavigationBlocksStrictRejectsBadAgentInput(t *testing.T) {
	bad := strings.NewReplacer(
		`"dropdown_style":"simple"`, `"dropdown_style":"huge"`,
		`"children":"dropdown"`, `"children":"accordion"`,
		`"font_weight":600`, `"font_weight":650`,
		`"render_as":"button"`, `"render_as":"button","bogus":1`,
		`"size":"lg"`, `"size":"xl"`,
		`"show_icon":true`, `"show_icon":"yes"`,
	).Replace(navigationTree)
	_, err := Default().ValidateTree(parseBlocks(t, bad), ValidateOptions{Mode: ModeHome, Strict: true})
	if err == nil {
		t.Fatal("want an error")
	}
	for _, want := range []string{
		"sections[0].config.dropdown_style: must be one of simple|mega",
		"sections[1].children[0].config.children: must be one of hide|show|expand|dropdown",
		"sections[1].children[0].config.font_weight",
		"sections[1].children[2].config.bogus: unknown key",
		"sections[1].children[5].config.size: must be one of sm|md|lg",
		"sections[1].children[4].config.show_icon: must be boolean, got string",
	} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("missing %q in: %v", want, err)
		}
	}
}

func TestNavigationBlocksTolerantKeepsUnknownKeys(t *testing.T) {
	bad := strings.NewReplacer(
		`"sticky":true`, `"sticky":true,"legacy":1`,
		`"color":null`, `"color":null,"customStyle":"x"`,
	).Replace(navigationTree)
	tol, err := Default().ValidateTree(parseBlocks(t, bad), ValidateOptions{Mode: ModeHome})
	if err != nil {
		t.Fatalf("tolerant rejected unknown keys: %v", err)
	}
	paths := map[string]bool{}
	for _, is := range tol {
		paths[is.Path] = true
	}
	for _, p := range []string{
		"sections[0].config.legacy",
		"sections[1].children[6].config.customStyle", // cart-icon does not render customStyle
	} {
		if !paths[p] {
			t.Errorf("missing tolerated %s in %+v", p, tol)
		}
	}
	wrong := strings.Replace(navigationTree, `"gap":4`, `"gap":"4"`, 1)
	if _, err := Default().ValidateTree(parseBlocks(t, wrong), ValidateOptions{Mode: ModeHome}); err == nil {
		t.Error("tolerant accepted a wrong value type")
	}
}
