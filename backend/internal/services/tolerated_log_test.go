package services

import (
	"bytes"
	"log"
	"os"
	"strings"
	"testing"

	"folio/internal/blocks"
)

func TestToleratedLine(t *testing.T) {
	if got := toleratedLine("home_sections", nil); got != "" {
		t.Fatalf("no issues: %q", got)
	}
	got := toleratedLine("home_sections", []blocks.Issue{
		{Path: "home_sections[0].config.a", Message: "unknown key"},
		{Path: "home_sections[1].config.b", Message: "unknown key"},
	})
	want := "[blocks] kept 2 existing issue(s) in home_sections; first: home_sections[0].config.a: unknown key"
	if got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

// captureLog returns what fn logs.
func captureLog(t *testing.T, fn func()) string {
	t.Helper()
	var buf bytes.Buffer
	log.SetOutput(&buf)
	defer log.SetOutput(os.Stderr)
	fn()
	return buf.String()
}

// A save that keeps several stored issues logs one summary line, not one
// line per issue.
func TestToleratedIssuesLogOneLinePerWrite(t *testing.T) {
	c, _ := newTestCore(t)
	tree := `[{"id":"a","type":"text","visible":true,"order":0,"config":{"legacyKey":1,"oldKey":2}},
		{"id":"b","type":"text","visible":true,"order":1,"config":{"legacyKey":1}}]`
	out := captureLog(t, func() {
		if _, err := c.PutSettings(adminCtx(), rawSettings(t, map[string]string{"home_sections": tree}), ""); err != nil {
			t.Fatal(err)
		}
	})
	if n := strings.Count(out, "[blocks]"); n != 1 {
		t.Fatalf("want one [blocks] line, got %d: %q", n, out)
	}
	if !strings.Contains(out, "[blocks] kept 3 existing issue(s) in home_sections; first: home_sections[0].config.") {
		t.Fatalf("log %q", out)
	}

	// Tree edits too.
	out = captureLog(t, func() {
		if _, _, err := c.EditTree(adminCtx(), TreeRef{Section: "home_sections"}, updateOp("b", map[string]any{"tag": "h2"})); err != nil {
			t.Fatal(err)
		}
	})
	if n := strings.Count(out, "[blocks]"); n != 1 || !strings.Contains(out, "kept 3 existing issue(s) in home_sections;") {
		t.Fatalf("edit log %q", out)
	}

	// Patterns: one line for the whole list.
	patterns := `[{"id":"p1","name":"One","mode":"home","block":{"id":"x","type":"text","visible":true,"order":0,"config":{"legacyKey":1}}},
		{"id":"p2","name":"Two","mode":"home","block":{"id":"y","type":"text","visible":true,"order":0,"config":{"legacyKey":1}}}]`
	out = captureLog(t, func() {
		if _, err := c.PutSettings(adminCtx(), rawSettings(t, map[string]string{"block_patterns": patterns}), ""); err != nil {
			t.Fatal(err)
		}
	})
	if n := strings.Count(out, "[blocks]"); n != 1 || !strings.Contains(out, "kept 2 existing issue(s) in block_patterns; first: block_patterns[0].block.config.legacyKey: unknown key") {
		t.Fatalf("patterns log %q", out)
	}
}

func TestPageTreeLabel(t *testing.T) {
	if got := pageTreeLabel(7, "translations[en].sections"); got != "page 7 translations[en].sections" {
		t.Fatalf("got %q", got)
	}
	if got := pageTreeLabel(0, "translations[en].sections"); got != "new page translations[en].sections" {
		t.Fatalf("got %q", got)
	}
}
