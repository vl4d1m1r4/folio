// Package agentguide is the guide an agent reads through the MCP server
// (spec §7): embedded markdown topics plus a "blocks" topic generated from
// the block schemas.
package agentguide

import (
	"embed"
	"fmt"
	"io/fs"
	"path"
	"slices"
	"strings"

	"folio/internal/blocks"
)

//go:embed topics/*.md
var topicsFS embed.FS

// Topic names one guide topic.
type Topic struct {
	Name  string `json:"name"`
	Title string `json:"title"`
}

// Guide holds every topic's markdown.
type Guide struct {
	topics  []Topic
	content map[string]string
}

const (
	startTopic  = "start"
	blocksTopic = "blocks"
)

// New loads the embedded topics and generates "blocks" from reg. It panics
// if an embedded topic can't be read, which the package tests catch.
func New(reg *blocks.Registry) *Guide {
	g := &Guide{content: map[string]string{}}
	files, err := fs.Glob(topicsFS, "topics/*.md")
	if err != nil {
		panic("agentguide: " + err.Error())
	}
	slices.Sort(files)
	for _, f := range files {
		b, err := topicsFS.ReadFile(f)
		if err != nil {
			panic("agentguide: " + err.Error())
		}
		name := strings.TrimSuffix(path.Base(f), ".md")
		g.content[name] = string(b)
	}
	g.content[blocksTopic] = blocksMarkdown(reg)

	names := make([]string, 0, len(g.content))
	for n := range g.content {
		names = append(names, n)
	}
	// start first, then blocks, then the rest by name.
	rank := func(n string) int {
		switch n {
		case startTopic:
			return 0
		case blocksTopic:
			return 1
		}
		return 2
	}
	slices.SortFunc(names, func(a, b string) int {
		if ra, rb := rank(a), rank(b); ra != rb {
			return ra - rb
		}
		return strings.Compare(a, b)
	})
	for _, n := range names {
		g.topics = append(g.topics, Topic{Name: n, Title: titleOf(g.content[n])})
	}
	return g
}

// Topics lists the topics, "start" first.
func (g *Guide) Topics() []Topic { return slices.Clone(g.topics) }

// Get returns a topic's markdown.
func (g *Guide) Get(name string) (string, bool) {
	s, ok := g.content[name]
	return s, ok
}

// titleOf returns the text of a "# Title" first line.
func titleOf(md string) string {
	first, _, _ := strings.Cut(md, "\n")
	return strings.TrimSpace(strings.TrimPrefix(first, "#"))
}

// blocksMarkdown describes every block type from its schema annotations.
func blocksMarkdown(reg *blocks.Registry) string {
	var b strings.Builder
	b.WriteString("# Block types\n\n")
	b.WriteString("Every block type Folio renders, generated from the block schemas. ")
	b.WriteString("Call `get_block_schema(type)` for a type's full config schema and an example.\n")
	for _, t := range reg.Types() {
		fmt.Fprintf(&b, "\n### %s\n\n", t.Type)
		if t.Label != "" {
			fmt.Fprintf(&b, "**%s.** ", t.Label)
		}
		b.WriteString(t.Purpose + "\n\n")
		if len(t.UseWhen) > 0 {
			b.WriteString("Use when:\n")
			for _, s := range t.UseWhen {
				b.WriteString("- " + s + "\n")
			}
			b.WriteString("\n")
		}
		if len(t.AvoidWhen) > 0 {
			b.WriteString("Avoid when:\n")
			for _, s := range t.AvoidWhen {
				b.WriteString("- " + s + "\n")
			}
			b.WriteString("\n")
		}
		modes := make([]string, len(t.Modes))
		for i, m := range t.Modes {
			modes[i] = string(m)
		}
		fmt.Fprintf(&b, "Modes: %s.", strings.Join(modes, ", "))
		if len(t.Sections) > 0 {
			fmt.Fprintf(&b, " Sections: %s.", strings.Join(t.Sections, ", "))
		}
		b.WriteString(" Children: " + childrenText(t.Children) + ".\n")
	}
	return b.String()
}

func childrenText(c blocks.ChildrenRule) string {
	switch {
	case !c.Allowed:
		return "none"
	case len(c.Types) == 0 || slices.Contains(c.Types, "*"):
		return "any type"
	default:
		return strings.Join(c.Types, ", ")
	}
}
