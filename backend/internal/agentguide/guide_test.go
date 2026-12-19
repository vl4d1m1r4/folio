package agentguide

import (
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
