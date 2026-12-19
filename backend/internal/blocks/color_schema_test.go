package blocks

import "testing"

// Re-review: a color reached subnav-links' onmouseout as JS; colors can no
// longer hold quotes or script words.
func TestColorSchemaRejectsScript(t *testing.T) {
	r := Default()
	tree := func(color string) []Block {
		return []Block{{ID: "s", Type: "subnav-links", Visible: true, Config: map[string]any{"link_color": color}}}
	}
	for _, ok := range []string{"#1a1a1a", "rgb(0, 0, 0)", "rgba(0,0,0,.5)", "hsl(210 40% 50%)", "var(--color-accent)", "transparent", "color-mix(in srgb, red 50%, blue)"} {
		if _, err := r.ValidateTree(tree(ok), ValidateOptions{Mode: ModeHome, Strict: true}); err != nil {
			t.Errorf("%q rejected: %v", ok, err)
		}
	}
	for _, bad := range []string{
		`red';fetch('/api/v1/admin/agents/tokens',{method:'POST'});'`,
		`red"`, `red\27`, `red;color:blue`, "red`", `red<`, `red>`,
		`url(javascript:x)`, `JavaScript`, `expression(alert(1))`, `EXPRESSION(x)`,
	} {
		if _, err := r.ValidateTree(tree(bad), ValidateOptions{Mode: ModeHome}); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}
