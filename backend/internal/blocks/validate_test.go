package blocks

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

func parseBlocks(t *testing.T, s string) []Block {
	t.Helper()
	var bs []Block
	if err := json.Unmarshal([]byte(s), &bs); err != nil {
		t.Fatalf("parse: %v", err)
	}
	return bs
}

func issuesOf(t *testing.T, err error) []Issue {
	t.Helper()
	var ve *ValidationError
	if !errors.As(err, &ve) {
		t.Fatalf("want *ValidationError, got %v", err)
	}
	return ve.Issues
}

func TestValidateStrictRejectsUnknownKey(t *testing.T) {
	r := testRegistry(t)
	bs := parseBlocks(t, `[{"id":"t1","type":"demo-text","visible":true,"order":0,"config":{"tag":"h1","bogus":1}}]`)
	_, err := r.ValidateTree(bs, ValidateOptions{Mode: ModeHome, Strict: true})
	if err == nil || !strings.Contains(err.Error(), "sections[0].config.bogus") {
		t.Fatalf("err = %v", err)
	}
}

func TestValidateTolerantReturnsUnknownKey(t *testing.T) {
	r := testRegistry(t)
	bs := parseBlocks(t, `[{"id":"t1","type":"demo-text","visible":true,"order":0,"config":{"tag":"h1","bogus":1}}]`)
	tol, err := r.ValidateTree(bs, ValidateOptions{Mode: ModeHome})
	if err != nil {
		t.Fatalf("err = %v", err)
	}
	if len(tol) != 1 || tol[0].Path != "sections[0].config.bogus" {
		t.Fatalf("tolerated = %+v", tol)
	}
}

func TestValidateNestedAndEnvelopeUnknownKeys(t *testing.T) {
	r := testRegistry(t)
	bs := parseBlocks(t, `[{"id":"t1","type":"demo-text","visible":true,"order":0,"legacy":true,"config":{"link":{"href":"/","bad":1}}}]`)
	tol, err := r.ValidateTree(bs, ValidateOptions{Mode: ModeHome})
	if err != nil {
		t.Fatalf("err = %v", err)
	}
	paths := map[string]bool{}
	for _, is := range tol {
		paths[is.Path] = true
	}
	if !paths["sections[0].legacy"] || !paths["sections[0].config.link.bad"] || len(tol) != 2 {
		t.Fatalf("tolerated = %+v", tol)
	}
}

func TestValidateCommonDefsAccepted(t *testing.T) {
	r := testRegistry(t)
	bs := parseBlocks(t, `[{"id":"t1","type":"demo-text","visible":true,"order":0,"config":{
		"elementId":"intro","customClass":"x","customStyle":null,"animation":"fade-in","animEasing":"linear",
		"color":"var(--color-accent)","fontSize":null}}]`)
	if _, err := r.ValidateTree(bs, ValidateOptions{Mode: ModeHome, Strict: true}); err != nil {
		t.Fatalf("err = %v", err)
	}
}

func TestValidateRejectsUnknownTypeBothModes(t *testing.T) {
	r := testRegistry(t)
	bs := parseBlocks(t, `[{"id":"x1","type":"nope","visible":true,"order":0,"config":{}}]`)
	for _, strict := range []bool{true, false} {
		_, err := r.ValidateTree(bs, ValidateOptions{Mode: ModeHome, Strict: strict})
		if err == nil || !strings.Contains(err.Error(), "sections[0].type") || !strings.Contains(err.Error(), "unknown block type") {
			t.Fatalf("strict=%v: err = %v", strict, err)
		}
	}
}

func TestValidateEnumMessage(t *testing.T) {
	r := testRegistry(t)
	bs := parseBlocks(t, `[{"id":"b","type":"demo-box","visible":true,"order":0,"config":{},"children":[
		{"id":"t1","type":"demo-text","visible":true,"order":0,"config":{"align":"middle"}}]}]`)
	for _, strict := range []bool{true, false} {
		_, err := r.ValidateTree(bs, ValidateOptions{Mode: ModeHome, Strict: strict})
		if err == nil {
			t.Fatalf("strict=%v: want error", strict)
		}
		want := "sections[0].children[0].config.align: must be one of left|center|right"
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("strict=%v: err = %v, want %q", strict, err, want)
		}
	}
}

func TestValidateTypeErrorFromRef(t *testing.T) {
	r := testRegistry(t)
	bs := parseBlocks(t, `[{"id":"t1","type":"demo-text","visible":true,"order":0,"config":{"elementId":5}}]`)
	_, err := r.ValidateTree(bs, ValidateOptions{Mode: ModeHome})
	is := issuesOf(t, err)
	if len(is) != 1 || is[0].Path != "sections[0].config.elementId" || !strings.Contains(is[0].Message, "string") {
		t.Fatalf("issues = %+v", is)
	}
}

func TestValidateOtherKeywordMessage(t *testing.T) {
	r := testRegistry(t)
	bs := parseBlocks(t, `[{"id":"b","type":"demo-box","visible":true,"order":0,"config":{"gapX":-1}}]`)
	_, err := r.ValidateTree(bs, ValidateOptions{Mode: ModeHome})
	is := issuesOf(t, err)
	if len(is) != 1 || is[0].Path != "sections[0].config.gapX" || !strings.Contains(is[0].Message, "minimum") {
		t.Fatalf("issues = %+v", is)
	}
}

func TestValidateAllErrorsAtOnce(t *testing.T) {
	r := testRegistry(t)
	bs := parseBlocks(t, `[{"id":"t1","type":"demo-text","visible":true,"order":0,"config":{"tag":"h9","fontSize":"big"}}]`)
	_, err := r.ValidateTree(bs, ValidateOptions{Mode: ModeHome, Strict: true})
	is := issuesOf(t, err)
	if len(is) != 2 {
		t.Fatalf("want 2 issues, got %+v", is)
	}
	if is[0].Path != "sections[0].config.fontSize" || is[1].Path != "sections[0].config.tag" {
		t.Fatalf("issues = %+v", is)
	}
}

func TestValidateTranslations(t *testing.T) {
	r := testRegistry(t)
	bad := parseBlocks(t, `[{"id":"t1","type":"demo-text","visible":true,"order":0,"config":{},
		"translations":{"en":{"content":"Hi","tag":"h1"}}}]`)
	_, err := r.ValidateTree(bad, ValidateOptions{Mode: ModeHome, Strict: true})
	if err == nil || !strings.Contains(err.Error(), "sections[0].translations.en.tag") {
		t.Fatalf("strict err = %v", err)
	}
	tol, err := r.ValidateTree(bad, ValidateOptions{Mode: ModeHome})
	if err != nil || len(tol) != 1 || tol[0].Path != "sections[0].translations.en.tag" {
		t.Fatalf("tolerant: tol=%+v err=%v", tol, err)
	}

	wrongType := parseBlocks(t, `[{"id":"t1","type":"demo-text","visible":true,"order":0,"config":{},
		"translations":{"en":{"content":7}}}]`)
	if _, err := r.ValidateTree(wrongType, ValidateOptions{Mode: ModeHome}); err == nil ||
		!strings.Contains(err.Error(), "sections[0].translations.en.content") {
		t.Fatalf("wrong value type: err = %v", err)
	}

	unknownLang := parseBlocks(t, `[{"id":"t1","type":"demo-text","visible":true,"order":0,"config":{},
		"translations":{"xx":{"content":"Hi"}}}]`)
	if _, err := r.ValidateTree(unknownLang, ValidateOptions{Mode: ModeHome, Langs: []string{"en", "mk"}, Strict: true}); err == nil ||
		!strings.Contains(err.Error(), "sections[0].translations.xx") {
		t.Fatalf("unknown lang: err = %v", err)
	}
	if _, err := r.ValidateTree(unknownLang, ValidateOptions{Mode: ModeHome, Strict: true}); err != nil {
		t.Fatalf("no Langs set: err = %v", err)
	}
	good := parseBlocks(t, `[{"id":"t1","type":"demo-text","visible":true,"order":0,"config":{},
		"translations":{"en":{"content":"Hi"},"mk":{"content":"Здраво"}}}]`)
	if _, err := r.ValidateTree(good, ValidateOptions{Mode: ModeHome, Langs: []string{"en", "mk"}, Strict: true}); err != nil {
		t.Fatalf("good: err = %v", err)
	}
}

func TestValidatePageTreeTranslations(t *testing.T) {
	r := testRegistry(t)
	bs := parseBlocks(t, `[{"id":"t1","type":"demo-text","visible":true,"order":0,"config":{"content":"Hi"},
		"translations":{"en":{"content":"Hi"}}}]`)
	o := ValidateOptions{Mode: ModePage, RootPath: "translations[en].sections", Strict: true}
	_, err := r.ValidateTree(bs, o)
	if err == nil || !strings.Contains(err.Error(), "translations[en].sections[0].translations: page blocks keep their text in config") {
		t.Fatalf("err = %v", err)
	}
	o.Strict = false
	tol, err := r.ValidateTree(bs, o)
	if err != nil || len(tol) != 1 {
		t.Fatalf("tolerant: tol=%+v err=%v", tol, err)
	}
	if _, err := r.ValidateTree(bs, ValidateOptions{Mode: ModeHome, Strict: true}); err != nil {
		t.Fatalf("home tree: err = %v", err)
	}
}

func TestValidateStrictIDsOnly(t *testing.T) {
	r := testRegistry(t)
	bs := parseBlocks(t, `[
		{"id":"old","type":"demo-text","visible":true,"order":0,"config":{"legacyKey":1}},
		{"id":"new","type":"demo-text","visible":true,"order":1,"config":{"tag":"h1"}}]`)
	tol, err := r.ValidateTree(bs, ValidateOptions{Mode: ModeHome, Strict: true, StrictIDs: map[string]bool{"new": true}})
	if err != nil || len(tol) != 1 || tol[0].Path != "sections[0].config.legacyKey" {
		t.Fatalf("touched only new: tol=%+v err=%v", tol, err)
	}
	tol, err = r.ValidateTree(bs, ValidateOptions{Mode: ModeHome, Strict: true, StrictIDs: map[string]bool{}})
	if err != nil || len(tol) != 1 {
		t.Fatalf("nothing touched: tol=%+v err=%v", tol, err)
	}
	if _, err := r.ValidateTree(bs, ValidateOptions{Mode: ModeHome, Strict: true}); err == nil {
		t.Fatal("nil StrictIDs + Strict must check every block strictly")
	}
	if _, err := r.ValidateTree(bs, ValidateOptions{Mode: ModeHome, Strict: true, StrictIDs: map[string]bool{"old": true}}); err == nil {
		t.Fatal("touching old must reject its unknown key")
	}
	// Hard errors stay hard on untouched blocks.
	hard := parseBlocks(t, `[{"id":"old","type":"demo-text","visible":true,"order":0,"config":{"tag":"h9"}}]`)
	if _, err := r.ValidateTree(hard, ValidateOptions{Mode: ModeHome, Strict: true, StrictIDs: map[string]bool{}}); err == nil {
		t.Fatal("a bad enum is rejected even on an untouched block")
	}
}

func TestValidateChildrenRule(t *testing.T) {
	r := testRegistry(t)
	bs := parseBlocks(t, `[{"id":"t1","type":"demo-text","visible":true,"order":0,"config":{},"children":[
		{"id":"t2","type":"demo-text","visible":true,"order":0,"config":{}}]}]`)
	_, err := r.ValidateTree(bs, ValidateOptions{Mode: ModeHome, Strict: true})
	if err == nil || !strings.Contains(err.Error(), "sections[0].children") {
		t.Fatalf("strict err = %v", err)
	}
	tol, err := r.ValidateTree(bs, ValidateOptions{Mode: ModeHome})
	if err != nil || len(tol) != 1 || tol[0].Path != "sections[0].children" {
		t.Fatalf("tolerant: tol=%+v err=%v", tol, err)
	}
	ok := parseBlocks(t, `[{"id":"b","type":"demo-box","visible":true,"order":0,"config":{},"children":[
		{"id":"t2","type":"demo-text","visible":true,"order":0,"config":{}},
		{"id":"b2","type":"demo-box","visible":true,"order":1,"config":{}}]}]`)
	if _, err := r.ValidateTree(ok, ValidateOptions{Mode: ModeHome, Strict: true}); err != nil {
		t.Fatalf("box with any children: err = %v", err)
	}
}

func TestValidateModesExcludeAndDuplicates(t *testing.T) {
	r := testRegistry(t)
	box := parseBlocks(t, `[{"id":"b","type":"demo-box","visible":true,"order":0,"config":{}}]`)
	if _, err := r.ValidateTree(box, ValidateOptions{Mode: ModeArticle, Strict: true}); err == nil ||
		!strings.Contains(err.Error(), "sections[0].type") {
		t.Fatalf("mode: err = %v", err)
	}
	if tol, err := r.ValidateTree(box, ValidateOptions{Mode: ModeArticle}); err != nil || len(tol) != 1 {
		t.Fatalf("mode tolerant: tol=%+v err=%v", tol, err)
	}
	if _, err := r.ValidateTree(box, ValidateOptions{Mode: ModeHome, ExcludeTypes: []string{"demo-box"}, Strict: true}); err == nil {
		t.Fatal("excluded type must be rejected in strict mode")
	}
	if tol, err := r.ValidateTree(box, ValidateOptions{Mode: ModeHome, ExcludeTypes: []string{"demo-box"}}); err != nil || len(tol) != 1 {
		t.Fatalf("exclude tolerant: tol=%+v err=%v", tol, err)
	}
	dup := parseBlocks(t, `[{"id":"b","type":"demo-box","visible":true,"order":0,"config":{},"children":[
		{"id":"b","type":"demo-text","visible":true,"order":0,"config":{}}]}]`)
	if _, err := r.ValidateTree(dup, ValidateOptions{Mode: ModeHome, Strict: true}); err == nil ||
		!strings.Contains(err.Error(), "sections[0].children[0].id: duplicate id") {
		t.Fatalf("dup strict: err = %v", err)
	}
	if tol, err := r.ValidateTree(dup, ValidateOptions{Mode: ModeHome}); err != nil || len(tol) != 1 {
		t.Fatalf("dup tolerant: tol=%+v err=%v", tol, err)
	}
}

func TestValidationErrorText(t *testing.T) {
	e := &ValidationError{Issues: []Issue{{"a", "x"}, {"b", "y"}}}
	if e.Error() != "a: x; b: y" {
		t.Fatalf("Error() = %q", e.Error())
	}
}

func TestValidateBaselineToleratesOnlyOldSoftIssues(t *testing.T) {
	r := Default()
	prev := []Block{{ID: "a", Type: "text", Visible: true, Config: map[string]any{"tag": "p", "legacyKey": 1}}}
	opts := ValidateOptions{Mode: ModeHome, Strict: true, StrictIDs: map[string]bool{"a": true}}
	base := r.KnownIssues(prev, opts)
	if !base["a\x00text"][".config.legacyKey\x00unknown key"] {
		t.Fatalf("baseline = %v", base)
	}
	opts.Baseline = base

	// Moved (new path) with the same old issue: tolerated.
	moved := []Block{{ID: "b", Type: "text", Visible: true, Config: map[string]any{"tag": "p"}}, prev[0]}
	if _, err := r.ValidateTree(moved, opts); err != nil {
		t.Fatalf("old issue rejected: %v", err)
	}
	// A new unknown key is rejected, the old one is not reported.
	next := []Block{{ID: "a", Type: "text", Visible: true, Config: map[string]any{"tag": "p", "legacyKey": 1, "newKey": 2}}}
	_, err := r.ValidateTree(next, opts)
	if err == nil || !strings.Contains(err.Error(), "sections[0].config.newKey: unknown key") || strings.Contains(err.Error(), "legacyKey") {
		t.Fatalf("err = %v", err)
	}
	// Without a baseline entry (a new block) the old key is strict too.
	opts.Baseline = nil
	if _, err := r.ValidateTree(prev, opts); err == nil {
		t.Fatal("new block with an unknown key accepted")
	}
}

func TestValidateBaselineToleratesOnlyOldHardIssues(t *testing.T) {
	r := testRegistry(t)
	prev := parseBlocks(t, `[{"id":"a","type":"demo-text","visible":true,"order":0,"config":{"tag":"h9","fontSize":"big"}},
		{"id":"u","type":"gone-type","visible":true,"order":1,"config":{}}]`)
	base := r.KnownIssues(prev, ValidateOptions{Mode: ModeHome})
	for _, strict := range []bool{false, true} {
		opts := ValidateOptions{Mode: ModeHome, Strict: strict, Baseline: base}
		// Unchanged, or edited elsewhere in the block: the old issues are tolerated.
		edited := parseBlocks(t, `[{"id":"a","type":"demo-text","visible":true,"order":0,"config":{"tag":"h9","fontSize":"big","content":"x"}},
			{"id":"u","type":"gone-type","visible":true,"order":1,"config":{}}]`)
		if _, err := r.ValidateTree(edited, opts); err != nil {
			t.Fatalf("strict=%v: old hard issues rejected: %v", strict, err)
		}
		// A new bad value in the same block is rejected, the old ones are not reported.
		bad := parseBlocks(t, `[{"id":"a","type":"demo-text","visible":true,"order":0,"config":{"tag":"h9","fontSize":"big","align":"middle"}}]`)
		_, err := r.ValidateTree(bad, opts)
		if err == nil || !strings.Contains(err.Error(), "sections[0].config.align") || strings.Contains(err.Error(), "tag") {
			t.Fatalf("strict=%v: err = %v", strict, err)
		}
		// Swapping a tolerated bad value for another bad value is rejected.
		swapped := parseBlocks(t, `[{"id":"a","type":"demo-text","visible":true,"order":0,"config":{"tag":"h9","fontSize":"bigger"}}]`)
		if _, err := r.ValidateTree(swapped, opts); err == nil || !strings.Contains(err.Error(), "fontSize") || strings.Contains(err.Error(), "tag") {
			t.Fatalf("strict=%v: swapped value: err = %v", strict, err)
		}
		// A new block, or an id reused with another type, gets no tolerance.
		for _, tree := range []string{
			`[{"id":"n","type":"demo-text","visible":true,"order":0,"config":{"tag":"h9"}}]`,
			`[{"id":"a","type":"demo-box","visible":true,"order":0,"config":{"gapX":-1}}]`,
			`[{"id":"n","type":"gone-type","visible":true,"order":0,"config":{}}]`,
		} {
			if _, err := r.ValidateTree(parseBlocks(t, tree), opts); err == nil {
				t.Errorf("strict=%v: %s accepted", strict, tree)
			}
		}
	}
}

// M1: a reused id with another type does not inherit the soft baseline.
func TestValidateBaselineKeyedByType(t *testing.T) {
	r := testRegistry(t)
	prev := parseBlocks(t, `[{"id":"a","type":"demo-text","visible":true,"order":0,"config":{"legacyKey":1}}]`)
	opts := ValidateOptions{Mode: ModeHome, Strict: true, Baseline: r.KnownIssues(prev, ValidateOptions{Mode: ModeHome})}
	if _, err := r.ValidateTree(prev, opts); err != nil {
		t.Fatalf("same block rejected: %v", err)
	}
	other := parseBlocks(t, `[{"id":"a","type":"demo-box","visible":true,"order":0,"config":{"legacyKey":1}}]`)
	if _, err := r.ValidateTree(other, opts); err == nil || !strings.Contains(err.Error(), "legacyKey: unknown key") {
		t.Fatalf("err = %v", err)
	}
}
