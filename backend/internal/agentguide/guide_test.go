package agentguide

import (
	"encoding/json"
	"regexp"
	"slices"
	"strings"
	"testing"

	"folio/internal/blocks"
)

func TestGuideTopicsAndBlocks(t *testing.T) {
	reg := blocks.Default()
	g := New(reg)

	topics := g.Topics()
	if len(topics) < 2 || topics[0].Name != "start" {
		t.Fatalf("topics = %+v, want start first", topics)
	}
	names := map[string]bool{}
	for _, tp := range topics {
		if tp.Title == "" {
			t.Errorf("topic %q has no title", tp.Name)
		}
		if _, ok := g.Get(tp.Name); !ok {
			t.Errorf("listed topic %q has no content", tp.Name)
		}
		names[tp.Name] = true
	}
	if !names["blocks"] {
		t.Fatal("no blocks topic")
	}

	start, ok := g.Get("start")
	if !ok || !strings.HasPrefix(start, "# ") {
		t.Fatalf("start = %q, %v", start, ok)
	}

	b, ok := g.Get("blocks")
	if !ok {
		t.Fatal("blocks topic missing")
	}
	for _, ti := range reg.Types() {
		if !strings.Contains(b, "### "+ti.Type+"\n") {
			t.Errorf("blocks topic does not cover %q", ti.Type)
		}
		if ti.Purpose != "" && !strings.Contains(b, ti.Purpose) {
			t.Errorf("blocks topic lacks the purpose of %q", ti.Type)
		}
	}

	if _, ok := g.Get("no-such-topic"); ok {
		t.Error("unknown topic found")
	}
}

func TestTitleFromFirstLine(t *testing.T) {
	if got := titleOf("# Getting started\n\nbody"); got != "Getting started" {
		t.Fatalf("titleOf = %q", got)
	}
}

// allTopics is every topic spec §7 requires.
var allTopics = []string{
	"start", "blocks", "composition", "styling", "custom-code", "raw-html",
	"translations", "media", "patterns", "theme", "content-integrity",
	"editing-live-sites", "verification", "behaviour-decisions", "limitations",
	"secrets", "shop", "booking",
}

func TestGuideHasAllTopics(t *testing.T) {
	g := New(blocks.Default())
	for _, name := range allTopics {
		t.Run(name, func(t *testing.T) {
			md, ok := g.Get(name)
			if !ok {
				t.Fatalf("topic %q is missing", name)
			}
			if !strings.HasPrefix(md, "# ") || titleOf(md) == "" {
				t.Errorf("topic %q does not start with a # title", name)
			}
			if len(md) < 400 {
				t.Errorf("topic %q is only %d bytes", name, len(md))
			}
		})
	}
}

// exampleLangs are the languages the guide's examples may use.
var exampleLangs = []string{"en", "mk"}

// jsonFence matches a fenced ```json code block.
var jsonFence = regexp.MustCompile("(?s)```json\\n(.*?)```")

// exampleTree returns the block tree a guide JSON example holds: a block
// ({"type", "config", …}), a list of blocks, or tool arguments with "block"
// or "blocks". ok is false for JSON that holds no blocks (theme patches,
// link lists, …).
func exampleTree(v any) (raw any, ok bool) {
	isBlock := func(x any) bool {
		m, ok := x.(map[string]any)
		if !ok {
			return false
		}
		_, hasType := m["type"]
		_, hasConfig := m["config"]
		return hasType && hasConfig
	}
	switch x := v.(type) {
	case map[string]any:
		if isBlock(x) {
			return []any{x}, true
		}
		if b, ok := x["block"]; ok && isBlock(b) {
			return []any{b}, true
		}
		if bs, ok := x["blocks"]; ok {
			return exampleTree(bs)
		}
	case []any:
		if len(x) == 0 {
			return nil, false
		}
		for _, e := range x {
			if !isBlock(e) {
				return nil, false
			}
		}
		return x, true
	}
	return nil, false
}

// exampleMode is the tree mode an example is checked in: its "mode" key
// (save_block_pattern arguments) when it has one, else home when any block
// carries translations (section trees), else page, unless the root type is
// not available in page trees.
func exampleMode(reg *blocks.Registry, v any, tree []blocks.Block) blocks.Mode {
	if m, ok := v.(map[string]any); ok {
		if s, ok := m["mode"].(string); ok && s != "" {
			return blocks.Mode(s)
		}
	}
	var hasTr func(bs []blocks.Block) bool
	hasTr = func(bs []blocks.Block) bool {
		for _, b := range bs {
			if len(b.Translations) > 0 || hasTr(b.Children) {
				return true
			}
		}
		return false
	}
	if hasTr(tree) {
		return blocks.ModeHome
	}
	if info, ok := reg.Info(tree[0].Type); ok && !slices.Contains(info.Modes, blocks.ModePage) && len(info.Modes) > 0 {
		return info.Modes[0]
	}
	return blocks.ModePage
}

func TestGuideJSONExamplesValidate(t *testing.T) {
	reg := blocks.Default()
	g := New(reg)
	checked := 0
	for _, tp := range g.Topics() {
		md, _ := g.Get(tp.Name)
		for i, m := range jsonFence.FindAllStringSubmatch(md, -1) {
			var v any
			if err := json.Unmarshal([]byte(m[1]), &v); err != nil {
				t.Errorf("%s: json example %d is not valid JSON: %v\n%s", tp.Name, i, err, m[1])
				continue
			}
			raw, ok := exampleTree(v)
			if !ok {
				continue
			}
			enc, _ := json.Marshal(raw)
			var tree []blocks.Block
			if err := json.Unmarshal(enc, &tree); err != nil {
				t.Errorf("%s: json example %d: %v", tp.Name, i, err)
				continue
			}
			blocks.AssignIDs(tree)
			mode := exampleMode(reg, v, tree)
			// NoScript: the examples must work for an agent without the code scope.
			opts := blocks.ValidateOptions{Mode: mode, Strict: true, Langs: exampleLangs, NoScript: true}
			if _, err := reg.ValidateTree(tree, opts); err != nil {
				t.Errorf("%s: json example %d (%s mode) is invalid: %v\n%s", tp.Name, i, mode, err, m[1])
			}
			checked++
		}
	}
	if checked < 5 {
		t.Errorf("only %d block examples checked; the guide should show more", checked)
	}
}

// guideLink matches a cross-reference to a topic: `get_guide("theme")`.
var guideLink = regexp.MustCompile("get_guide\\(\"([a-z-]+)\"\\)")

func TestGuideLinksNameRealTopics(t *testing.T) {
	g := New(blocks.Default())
	links := 0
	for _, tp := range g.Topics() {
		md, _ := g.Get(tp.Name)
		for _, m := range guideLink.FindAllStringSubmatch(md, -1) {
			links++
			if _, ok := g.Get(m[1]); !ok {
				t.Errorf("topic %q links to unknown topic %q", tp.Name, m[1])
			}
		}
	}
	if links < 20 {
		t.Errorf("only %d topic links found; the pattern may be wrong", links)
	}
}
