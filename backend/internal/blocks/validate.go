package blocks

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/santhosh-tekuri/jsonschema/v6"
	"github.com/santhosh-tekuri/jsonschema/v6/kind"
	"golang.org/x/text/language"
	"golang.org/x/text/message"
)

var printer = message.NewPrinter(language.English)

// Issue is one problem in a block tree. Path looks like
// sections[2].children[0].config.align.
type Issue struct {
	Path, Message string
}

// ValidationError lists the issues that reject a tree.
type ValidationError struct {
	Issues []Issue
}

func (e *ValidationError) Error() string {
	parts := make([]string, len(e.Issues))
	for i, is := range e.Issues {
		parts[i] = is.Path + ": " + is.Message
	}
	return strings.Join(parts, "; ")
}

// ValidateOptions controls ValidateTree.
type ValidateOptions struct {
	Mode         Mode
	Langs        []string // known language codes; empty skips the check
	ExcludeTypes []string
	RootPath     string // path prefix of the tree; default "sections"
	Strict       bool
	// StrictIDs limits Strict to these block ids. nil with Strict checks
	// every block strictly; an empty non-nil map checks none strictly.
	StrictIDs map[string]bool
	// Baseline holds, per block (BlockKey: id and type), the issues, hard and
	// soft, the block already had before this write (from KnownIssues). An
	// issue in a block's baseline is tolerated; the block is rejected only for
	// issues it did not already have (hard ones always, soft ones when it is
	// strict). A block without an entry (a new one) gets no such tolerance.
	Baseline map[string]map[string]bool
	// NoScript rejects script-capable markup (see ScriptHits) in strict
	// blocks, except values the block already had in its baseline. Set it
	// for agents without the code scope.
	NoScript bool
	// RefExists, when set, rejects in strict blocks a link reference
	// (folio:page/<id>, …) whose target it reports missing, and a folio:
	// value in a URL field the site does not resolve (see BlockRefKeys),
	// except values the block already had in its baseline. Set it for agents.
	RefExists func(LinkRef) bool
}

// BlockKey identifies a block in a Baseline: its id and its type, so a
// block whose id is reused with another type does not inherit the old
// block's issues.
func BlockKey(b *Block) string { return b.ID + "\x00" + b.Type }

// ValidateTree checks a tree against the schemas.
//
// Hard issues, rejected unless in the block's baseline: unknown block types,
// schema errors (wrong value types, bad enums, missing envelope keys) and
// translation values of the wrong type. Soft issues, rejected for strict
// blocks unless in the block's baseline and returned as tolerated otherwise:
// unknown config or envelope keys, translation keys that are not
// x-translatable, unknown languages, translations in a page tree, a type
// outside its x-modes or in ExcludeTypes, children the parent's x-children
// does not allow, and duplicate ids.
func (r *Registry) ValidateTree(blocks []Block, o ValidateOptions) (tolerated []Issue, err error) {
	v := &treeValidator{r: r, o: o, ids: map[string]int{}, seen: map[string]bool{}}
	return v.run(blocks)
}

// KnownIssues returns, per block (BlockKey), every issue, hard or soft, each
// block of the tree has, checked with o without strictness. Pass it as
// ValidateOptions.Baseline when validating an edited version of the tree,
// so issues the stored tree already had do not fail the write.
func (r *Registry) KnownIssues(blocks []Block, o ValidateOptions) map[string]map[string]bool {
	o.Strict, o.StrictIDs, o.Baseline = false, nil, nil
	v := &treeValidator{r: r, o: o, ids: map[string]int{}, seen: map[string]bool{}, record: map[string]map[string]bool{}}
	_, _ = v.run(blocks)
	return v.record
}

func (v *treeValidator) run(blocks []Block) (tolerated []Issue, err error) {
	o := v.o
	countIDs(blocks, v.ids)
	root := o.RootPath
	if root == "" {
		root = "sections"
	}
	v.walk(blocks, root, nil)
	if len(v.rejected) > 0 {
		return v.tolerated, &ValidationError{Issues: v.rejected}
	}
	return v.tolerated, nil
}

type treeValidator struct {
	r         *Registry
	o         ValidateOptions
	ids       map[string]int
	seen      map[string]bool
	rejected  []Issue
	tolerated []Issue
	// record, when set, collects every issue per block (BlockKey).
	record map[string]map[string]bool
}

func (v *treeValidator) isStrict(b *Block) bool {
	return v.o.Strict && (v.o.StrictIDs == nil || v.o.StrictIDs[b.ID])
}

// hard records issues of block b (at path p): tolerated when in b's
// baseline, rejected otherwise.
func (v *treeValidator) hard(b *Block, p string, is ...Issue) {
	v.hardValued(b, p, is, nil)
}

// hardValued is hard with, per issue, the offending value (JSON; "" for an
// object or array, or when unknown) in the baseline key, so a tolerated bad
// value can't be swapped for a different bad value.
func (v *treeValidator) hardValued(b *Block, p string, is []Issue, vals []string) {
	for n, i := range is {
		key := baselineKey(p, i)
		if n < len(vals) && vals[n] != "" {
			key += "\x00" + vals[n]
		}
		if v.knownKey(b, key) {
			v.tolerated = append(v.tolerated, i)
		} else {
			v.rejected = append(v.rejected, i)
		}
	}
}

// soft records issues of block b (at path p): rejected when b is strict and
// the issue is not in b's baseline, tolerated otherwise.
func (v *treeValidator) soft(b *Block, p string, strict bool, is ...Issue) {
	for _, i := range is {
		if known := v.known(b, p, i); strict && !known {
			v.rejected = append(v.rejected, i)
		} else {
			v.tolerated = append(v.tolerated, i)
		}
	}
}

// known records issue i of block b (at path p) when recording, and reports
// whether it is in b's baseline.
func (v *treeValidator) known(b *Block, p string, i Issue) bool {
	return v.knownKey(b, baselineKey(p, i))
}

// knownKey is known for an issue key.
func (v *treeValidator) knownKey(b *Block, key string) bool {
	if b.ID == "" {
		return false
	}
	bk := BlockKey(b)
	if v.record != nil {
		if v.record[bk] == nil {
			v.record[bk] = map[string]bool{}
		}
		v.record[bk][key] = true
	}
	return v.o.Baseline[bk][key]
}

// baselineKey identifies an issue of the block at p independently of where
// the block sits in the tree.
func baselineKey(p string, i Issue) string {
	return strings.TrimPrefix(i.Path, p) + "\x00" + i.Message
}

func (v *treeValidator) walk(list []Block, path string, parent *typeEntry) {
	for i := range list {
		b := &list[i]
		p := fmt.Sprintf("%s[%d]", path, i)
		strict := v.isStrict(b)

		if b.ID != "" && v.ids[b.ID] > 1 {
			if v.seen[b.ID] {
				v.soft(b, p, strict, Issue{p + ".id", fmt.Sprintf("duplicate id %q", b.ID)})
			}
			v.seen[b.ID] = true
		}

		e, known := v.r.types[b.Type]
		if !known {
			v.hard(b, p, Issue{p + ".type", fmt.Sprintf("unknown block type %q", b.Type)})
		} else {
			v.checkPlacement(b, e, p, parent, strict)
			v.checkSchema(b, e, p, strict)
			v.checkTranslations(b, e, p, strict)
		}
		if v.o.NoScript && (strict || v.record != nil) {
			for _, h := range blockScriptHits(b, p) {
				if known := v.knownKey(b, h.key()); strict && !known {
					v.rejected = append(v.rejected, h.Issue)
				}
			}
		}
		if v.o.RefExists != nil && (strict || v.record != nil) {
			for _, h := range blockMisplacedRefs(b, p) {
				if known := v.knownKey(b, "misref\x00"+h.Value); strict && !known {
					v.rejected = append(v.rejected, Issue{h.Path, MisplacedRefMessage})
				}
			}
			for _, h := range blockRefHits(b, p) {
				if v.o.RefExists(h.Ref) {
					continue
				}
				if known := v.knownKey(b, h.key()); strict && !known {
					v.rejected = append(v.rejected, h.Issue())
				}
			}
		}
		if len(b.Children) > 0 {
			v.walk(b.Children, p+".children", e)
		}
	}
}

func (v *treeValidator) checkPlacement(b *Block, e *typeEntry, p string, parent *typeEntry, strict bool) {
	if v.o.Mode != "" && !slices.Contains(e.info.Modes, v.o.Mode) {
		v.soft(b, p, strict, Issue{p + ".type", fmt.Sprintf("%q is not available in %s trees", b.Type, v.o.Mode)})
	}
	if slices.Contains(v.o.ExcludeTypes, b.Type) {
		v.soft(b, p, strict, Issue{p + ".type", fmt.Sprintf("%q is not allowed here", b.Type)})
	}
	if parent != nil && parent.info.Children.Allowed && !parent.info.Children.accepts(b.Type) {
		v.soft(b, p, strict, Issue{p + ".type", fmt.Sprintf("%q is not allowed inside %q (allowed: %s)",
			b.Type, parent.info.Type, strings.Join(parent.info.Children.Types, ", "))})
	}
	if len(b.Children) > 0 && !e.info.Children.Allowed {
		v.soft(b, p, strict, Issue{p + ".children", fmt.Sprintf("%q does not take children", b.Type)})
	}
}

// checkSchema validates the block (without its children) against its schema.
// Hard errors come from the tolerant variant; unknown keys come from the
// strict one (see unknownKeys). Both run on every block, so a block with a
// tolerated hard issue still gets its unknown keys checked.
func (v *treeValidator) checkSchema(b *Block, e *typeEntry, p string, strict bool) {
	inst, err := instanceOf(b)
	if err != nil {
		v.hard(b, p, Issue{p, err.Error()})
		return
	}
	tolErr := e.tolerant.Validate(inst)
	if hard, vals := valuedSchemaIssues(tolErr, inst, p); len(hard) > 0 {
		v.hardValued(b, p, hard, vals)
	}
	v.soft(b, p, strict, unknownKeys(e, inst, p, tolErr)...)
}

// unknownKeys returns the unknown-key issues of inst. A failed branch drops
// the annotations unevaluatedProperties relies on, so when the tolerant
// check failed (tolErr), the offending values are removed from a copy and
// the strict pass runs on the copy once it passes. If it still fails (a
// missing required key, say), the strict pass runs on inst as is: it may
// then name a known key too, but it does so for the stored block alike, so
// the baseline absorbs it and only keys a write adds are rejected.
func unknownKeys(e *typeEntry, inst any, p string, tolErr error) []Issue {
	target := inst
	if tolErr != nil {
		clean := copyInstance(inst)
		for _, loc := range leafLocations(tolErr) {
			removeAt(clean, loc)
		}
		if e.tolerant.Validate(clean) == nil {
			target = clean
		}
	}
	var out []Issue
	for _, is := range schemaIssues(e.strict.Validate(target), target, p) {
		if is.Message == unknownKeyMessage {
			out = append(out, is)
		}
	}
	return out
}

// leafLocations returns the instance location of every leaf error.
func leafLocations(err error) [][]string {
	var ve *jsonschema.ValidationError
	if !errors.As(err, &ve) {
		return nil
	}
	var out [][]string
	var walk func(e *jsonschema.ValidationError)
	walk = func(e *jsonschema.ValidationError) {
		if len(e.Causes) == 0 {
			out = append(out, e.InstanceLocation)
		}
		for _, c := range e.Causes {
			walk(c)
		}
	}
	walk(ve)
	return out
}

func copyInstance(v any) any {
	switch x := v.(type) {
	case map[string]any:
		m := make(map[string]any, len(x))
		for k, e := range x {
			m[k] = copyInstance(e)
		}
		return m
	case []any:
		a := make([]any, len(x))
		for i, e := range x {
			a[i] = copyInstance(e)
		}
		return a
	}
	return v
}

// removeAt deletes the object key at loc (a JSON pointer's tokens); other
// locations are left alone.
func removeAt(inst any, loc []string) {
	if len(loc) == 0 {
		return
	}
	cur := inst
	for _, tok := range loc[:len(loc)-1] {
		switch x := cur.(type) {
		case map[string]any:
			cur = x[tok]
		case []any:
			i, err := strconv.Atoi(tok)
			if err != nil || i < 0 || i >= len(x) {
				return
			}
			cur = x[i]
		default:
			return
		}
	}
	if m, ok := cur.(map[string]any); ok {
		delete(m, loc[len(loc)-1])
	}
}

func (v *treeValidator) checkTranslations(b *Block, e *typeEntry, p string, strict bool) {
	if len(b.Translations) == 0 {
		return
	}
	if v.o.Mode == ModePage {
		v.soft(b, p, strict, Issue{p + ".translations", "page blocks keep their text in config"})
	}
	langs := make([]string, 0, len(b.Translations))
	for lang := range b.Translations {
		langs = append(langs, lang)
	}
	sort.Strings(langs)
	for _, lang := range langs {
		lp := p + ".translations." + lang
		if len(v.o.Langs) > 0 && !slices.Contains(v.o.Langs, lang) {
			v.soft(b, p, strict, Issue{lp, fmt.Sprintf("unknown language %q (site languages: %s)", lang, strings.Join(v.o.Langs, ", "))})
		}
		fields := b.Translations[lang]
		keys := make([]string, 0, len(fields))
		for k := range fields {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			fp := lp + "." + k
			s, ok := e.translatable[k]
			if !ok {
				msg := fmt.Sprintf("not a translatable field of %q", b.Type)
				if len(e.info.Translatable) > 0 {
					msg += " (translatable: " + strings.Join(e.info.Translatable, ", ") + ")"
				}
				v.soft(b, p, strict, Issue{fp, msg})
				continue
			}
			inst, err := toInstance(fields[k])
			if err != nil {
				v.hard(b, p, Issue{fp, err.Error()})
				continue
			}
			is, vals := valuedSchemaIssues(s.Validate(inst), inst, fp)
			v.hardValued(b, p, is, vals)
		}
	}
}

// instanceOf turns a block without its children into a schema instance.
func instanceOf(b *Block) (any, error) {
	shallow := *b
	shallow.Children = nil
	return toInstance(shallow)
}

func toInstance(v any) (any, error) {
	raw, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	return jsonschema.UnmarshalJSON(bytes.NewReader(raw))
}

const unknownKeyMessage = "unknown key"

// schemaIssues flattens a jsonschema error into one issue per leaf, sorted
// by path. Group errors ($ref, allOf, properties) are walked down to the
// specific cause.
func schemaIssues(err error, inst any, prefix string) []Issue {
	out, _ := valuedSchemaIssues(err, inst, prefix)
	return out
}

// valuedSchemaIssues is schemaIssues plus, per issue, the offending value
// as JSON when it is a scalar ("" otherwise).
func valuedSchemaIssues(err error, inst any, prefix string) ([]Issue, []string) {
	var ve *jsonschema.ValidationError
	if err == nil || !errors.As(err, &ve) {
		if err != nil {
			return []Issue{{prefix, err.Error()}}, []string{""}
		}
		return nil, nil
	}
	type valued struct {
		is  Issue
		val string
	}
	var out []valued
	seen := map[Issue]bool{}
	var walk func(e *jsonschema.ValidationError)
	walk = func(e *jsonschema.ValidationError) {
		if len(e.Causes) > 0 {
			for _, c := range e.Causes {
				walk(c)
			}
			return
		}
		is := Issue{instancePath(prefix, inst, e.InstanceLocation), leafMessage(e)}
		if !seen[is] {
			seen[is] = true
			out = append(out, valued{is, scalarAt(inst, e.InstanceLocation)})
		}
	}
	walk(ve)
	sort.SliceStable(out, func(i, j int) bool { return out[i].is.Path < out[j].is.Path })
	issues, vals := make([]Issue, len(out)), make([]string, len(out))
	for i, o := range out {
		issues[i], vals[i] = o.is, o.val
	}
	return issues, vals
}

// scalarAt returns the JSON of the scalar at the pointer tokens in inst, or
// "" for an object, an array or a missing value.
func scalarAt(inst any, tokens []string) string {
	cur := inst
	for _, tok := range tokens {
		switch x := cur.(type) {
		case map[string]any:
			cur = x[tok]
		case []any:
			i, err := strconv.Atoi(tok)
			if err != nil || i < 0 || i >= len(x) {
				return ""
			}
			cur = x[i]
		default:
			return ""
		}
	}
	switch cur.(type) {
	case map[string]any, []any:
		return ""
	}
	b, err := json.Marshal(cur)
	if err != nil {
		return ""
	}
	return string(b)
}

func leafMessage(e *jsonschema.ValidationError) string {
	switch k := e.ErrorKind.(type) {
	case *kind.FalseSchema:
		if strings.HasSuffix(e.SchemaURL, "/unevaluatedProperties") {
			return unknownKeyMessage
		}
	case *kind.Enum:
		want := make([]string, len(k.Want))
		for i, w := range k.Want {
			if s, ok := w.(string); ok {
				want[i] = s
			} else {
				b, _ := json.Marshal(w)
				want[i] = string(b)
			}
		}
		if len(want) == 1 {
			return "must be " + want[0]
		}
		return "must be one of " + strings.Join(want, "|")
	case *kind.Type:
		return fmt.Sprintf("must be %s, got %s", strings.Join(k.Want, " or "), k.Got)
	case *kind.Pattern:
		if k.Want == LinkRefPattern {
			return LinkRefMessage
		}
	}
	return e.ErrorKind.LocalizedString(printer)
}

// instancePath renders a JSON pointer's tokens as prefix.key[index]….
func instancePath(prefix string, inst any, tokens []string) string {
	var sb strings.Builder
	sb.WriteString(prefix)
	cur := inst
	for _, tok := range tokens {
		if arr, ok := cur.([]any); ok {
			sb.WriteString("[" + tok + "]")
			if i, err := strconv.Atoi(tok); err == nil && i < len(arr) {
				cur = arr[i]
			} else {
				cur = nil
			}
			continue
		}
		sb.WriteString("." + tok)
		if m, ok := cur.(map[string]any); ok {
			cur = m[tok]
		} else {
			cur = nil
		}
	}
	return sb.String()
}
