// Package blocks describes Folio's block types with JSON Schemas and checks
// block trees against them. One schema file per type lives in schemas/; the
// drift test keeps them in step with the admin and the site.
package blocks

import (
	"bytes"
	"embed"
	"encoding/json"
	"fmt"
	"io/fs"
	"path"
	"slices"
	"sort"
	"strings"
	"sync"

	"github.com/santhosh-tekuri/jsonschema/v6"
)

// Mode is the kind of tree a block sits in, matching the admin builders.
type Mode string

const (
	ModeHome    Mode = "home"
	ModePage    Mode = "page"
	ModeArticle Mode = "article"
	ModeProduct Mode = "product"
)

func (m Mode) valid() bool {
	return m == ModeHome || m == ModePage || m == ModeArticle || m == ModeProduct
}

// ChildrenRule says whether a type takes children and which types. Types
// holds "*" when any type is allowed.
type ChildrenRule struct {
	Allowed bool
	Types   []string
}

func (c ChildrenRule) accepts(typ string) bool {
	return slices.Contains(c.Types, "*") || slices.Contains(c.Types, typ)
}

// TypeInfo is the agent-facing description of a block type.
type TypeInfo struct {
	Type, Label, Purpose string
	UseWhen, AvoidWhen   []string
	Modes                []Mode
	// Sections lists the section keys the block suits; empty means every key
	// of a matching mode.
	Sections     []string
	Children     ChildrenRule
	Translatable []string
}

const (
	commonID      = "folio:common"
	envelopeID    = "folio:envelope"
	typeIDBase    = "folio:block/"
	settingIDBase = "folio:setting/"
)

//go:embed schemas/*.json schemas/settings/*.json
var schemaFS embed.FS

// settingAliases maps settings keys that share another key's schema.
var settingAliases = map[string]string{"footer_links": "nav_links"}

// typeEntry is one loaded block type.
type typeEntry struct {
	info     TypeInfo
	raw      json.RawMessage
	example  json.RawMessage
	strict   *jsonschema.Schema // unevaluatedProperties:false on every object with properties
	tolerant *jsonschema.Schema
	// configKeys holds every config property, own or from $ref'd common defs.
	configKeys map[string]bool
	// translatable maps each x-translatable key to its value schema.
	translatable map[string]*jsonschema.Schema
	// translatableAt holds each x-translatable key's schema location, compiled
	// into translatable once every resource is added.
	translatableAt []translatableLoc
}

type translatableLoc struct{ key, loc string }

// Registry holds the compiled block schemas and the settings schemas.
type Registry struct {
	types    map[string]*typeEntry
	settings map[string]*jsonschema.Schema
}

var defaultRegistry = sync.OnceValue(func() *Registry {
	r, err := LoadFS(schemaFS)
	if err != nil {
		panic("blocks: embedded schemas: " + err.Error())
	}
	return r
})

// Default returns the registry of the embedded schemas. It panics if they do
// not load, which the package tests catch.
func Default() *Registry { return defaultRegistry() }

// schemaMeta is the part of a schema file the loader reads directly.
type schemaMeta struct {
	ID        string   `json:"$id"`
	Label     string   `json:"x-label"`
	Purpose   string   `json:"x-purpose"`
	UseWhen   []string `json:"x-use-when"`
	AvoidWhen []string `json:"x-avoid-when"`
	Modes     []Mode   `json:"x-modes"`
	Sections  []string `json:"x-sections"`
	Children  *struct {
		Allowed *bool    `json:"allowed"`
		Types   []string `json:"types"`
	} `json:"x-children"`
	Example json.RawMessage `json:"x-example"`
}

// LoadFS loads schemas/_common.json, schemas/_envelope.json and every other
// top-level schemas/*.json as a block type named after the file, and every
// schemas/settings/*.json, separately, as the shape of the settings key named
// after the file (see ValidateSetting).
func LoadFS(fsys fs.FS) (*Registry, error) {
	common, err := readDoc(fsys, "schemas/_common.json", commonID)
	if err != nil {
		return nil, err
	}
	envelope, err := readDoc(fsys, "schemas/_envelope.json", envelopeID)
	if err != nil {
		return nil, err
	}
	files, err := fs.Glob(fsys, "schemas/*.json")
	if err != nil {
		return nil, err
	}

	strictC, tolerantC := newCompiler(), newCompiler()
	for _, c := range []*jsonschema.Compiler{strictC, tolerantC} {
		for id, raw := range map[string][]byte{commonID: common, envelopeID: envelope} {
			doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
			if err != nil {
				return nil, err
			}
			if err := c.AddResource(id, doc); err != nil {
				return nil, fmt.Errorf("%s: %w", id, err)
			}
		}
	}
	var commonDoc map[string]any
	if err := json.Unmarshal(common, &commonDoc); err != nil {
		return nil, err
	}

	r := &Registry{types: map[string]*typeEntry{}}
	if r.settings, err = loadSettings(fsys); err != nil {
		return nil, err
	}
	for _, f := range files {
		base := strings.TrimSuffix(path.Base(f), ".json")
		if strings.HasPrefix(base, "_") {
			continue
		}
		e, err := loadType(fsys, f, base, commonDoc, strictC, tolerantC)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", f, err)
		}
		r.types[base] = e
	}
	for typ, e := range r.types {
		id := typeIDBase + typ
		if e.strict, err = strictC.Compile(id); err != nil {
			return nil, fmt.Errorf("%s: %w", typ, err)
		}
		if e.tolerant, err = tolerantC.Compile(id); err != nil {
			return nil, fmt.Errorf("%s: %w", typ, err)
		}
	}
	for typ, e := range r.types {
		for _, tl := range e.translatableAt {
			s, err := tolerantC.Compile(tl.loc)
			if err != nil {
				return nil, fmt.Errorf("%s: translatable %s: %w", typ, tl.key, err)
			}
			e.translatable[tl.key] = s
		}
	}
	return r, nil
}

// loadSettings compiles every schemas/settings/*.json with its own compiler,
// so settings schemas can't reach the block schemas or the reverse.
func loadSettings(fsys fs.FS) (map[string]*jsonschema.Schema, error) {
	files, err := fs.Glob(fsys, "schemas/settings/*.json")
	if err != nil {
		return nil, err
	}
	c := newCompiler()
	keys := make([]string, 0, len(files))
	for _, f := range files {
		key := strings.TrimSuffix(path.Base(f), ".json")
		raw, err := readDoc(fsys, f, settingIDBase+key)
		if err != nil {
			return nil, err
		}
		doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
		if err != nil {
			return nil, fmt.Errorf("%s: %w", f, err)
		}
		if err := c.AddResource(settingIDBase+key, doc); err != nil {
			return nil, fmt.Errorf("%s: %w", f, err)
		}
		keys = append(keys, key)
	}
	out := make(map[string]*jsonschema.Schema, len(keys))
	for _, key := range keys {
		s, err := c.Compile(settingIDBase + key)
		if err != nil {
			return nil, fmt.Errorf("setting %s: %w", key, err)
		}
		out[key] = s
	}
	return out, nil
}

// settingName returns the schema name of a settings key.
func settingName(key string) string {
	if alias, ok := settingAliases[key]; ok {
		return alias
	}
	return key
}

// ValidateSetting checks a settings value against the schema of its key, as
// agents must write it. Issues come back as a *ValidationError with paths
// such as theme.colors.accent. A key without a schema is an error.
func (r *Registry) ValidateSetting(key string, value []byte) error {
	s, ok := r.settings[settingName(key)]
	if !ok {
		return fmt.Errorf("no schema for setting %q", key)
	}
	inst, err := jsonschema.UnmarshalJSON(bytes.NewReader(value))
	if err != nil {
		return &ValidationError{Issues: []Issue{{key, "invalid JSON: " + err.Error()}}}
	}
	if issues := schemaIssues(s.Validate(inst), inst, key); len(issues) > 0 {
		return &ValidationError{Issues: issues}
	}
	return nil
}

func newCompiler() *jsonschema.Compiler {
	c := jsonschema.NewCompiler()
	c.DefaultDraft(jsonschema.Draft2020)
	return c
}

func readDoc(fsys fs.FS, name, wantID string) ([]byte, error) {
	raw, err := fs.ReadFile(fsys, name)
	if err != nil {
		return nil, err
	}
	var head struct {
		ID string `json:"$id"`
	}
	if err := json.Unmarshal(raw, &head); err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	if head.ID != wantID {
		return nil, fmt.Errorf("%s: $id is %q, want %q", name, head.ID, wantID)
	}
	return raw, nil
}

func loadType(fsys fs.FS, file, typ string, commonDoc map[string]any, strictC, tolerantC *jsonschema.Compiler) (*typeEntry, error) {
	raw, err := fs.ReadFile(fsys, file)
	if err != nil {
		return nil, err
	}
	var meta schemaMeta
	if err := json.Unmarshal(raw, &meta); err != nil {
		return nil, err
	}
	id := typeIDBase + typ
	if meta.ID != id {
		return nil, fmt.Errorf("$id is %q, want %q", meta.ID, id)
	}
	if meta.Label == "" || meta.Purpose == "" {
		return nil, fmt.Errorf("x-label and x-purpose are required")
	}
	if len(meta.Modes) == 0 {
		return nil, fmt.Errorf("x-modes is required")
	}
	for _, m := range meta.Modes {
		if !m.valid() {
			return nil, fmt.Errorf("x-modes: unknown mode %q", m)
		}
	}
	if meta.Children == nil || meta.Children.Allowed == nil {
		return nil, fmt.Errorf("x-children.allowed is required")
	}
	rule := ChildrenRule{Allowed: *meta.Children.Allowed, Types: meta.Children.Types}
	if rule.Allowed && len(rule.Types) == 0 {
		return nil, fmt.Errorf("x-children.types is required when children are allowed")
	}
	if !rule.Allowed && len(rule.Types) > 0 {
		return nil, fmt.Errorf("x-children.types given but children are not allowed")
	}
	if len(meta.Example) == 0 {
		return nil, fmt.Errorf("x-example is required")
	}

	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, err
	}
	if hasClosedObject(doc) {
		return nil, fmt.Errorf("schema files must not set additionalProperties/unevaluatedProperties to false; the loader adds unevaluatedProperties:false")
	}
	props, _ := doc["properties"].(map[string]any)
	config, _ := props["config"].(map[string]any)
	if config == nil {
		return nil, fmt.Errorf("properties.config is required")
	}

	e := &typeEntry{
		raw:          raw,
		example:      meta.Example,
		configKeys:   map[string]bool{},
		translatable: map[string]*jsonschema.Schema{},
	}
	docs := map[string]map[string]any{commonID: commonDoc, id: doc}
	if err := collectProps(docs, id, config, id+"#/properties/config", e, 0); err != nil {
		return nil, err
	}
	var translatable []string
	for _, tl := range e.translatableAt {
		translatable = append(translatable, tl.key)
	}
	sort.Strings(translatable)
	e.info = TypeInfo{
		Type: typ, Label: meta.Label, Purpose: meta.Purpose,
		UseWhen: meta.UseWhen, AvoidWhen: meta.AvoidWhen,
		Modes: meta.Modes, Sections: meta.Sections,
		Children: rule, Translatable: translatable,
	}

	// Both variants check the envelope too: it joins the root's allOf, so
	// the strict root's unevaluatedProperties sees the envelope keys.
	for _, v := range []struct {
		c      *jsonschema.Compiler
		strict bool
	}{{tolerantC, false}, {strictC, true}} {
		d, err := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
		if err != nil {
			return nil, err
		}
		root := d.(map[string]any)
		allOf, _ := root["allOf"].([]any)
		root["allOf"] = append(allOf, map[string]any{"$ref": envelopeID})
		if v.strict {
			closeObjects(root)
		}
		if err := v.c.AddResource(id, root); err != nil {
			return nil, err
		}
	}
	return e, nil
}

// collectProps records the config keys of schema s (in document docID), its
// x-translatable ones, and those of the schemas its allOf entries $ref.
func collectProps(docs map[string]map[string]any, docID string, s map[string]any, loc string, e *typeEntry, depth int) error {
	if depth > 8 {
		return fmt.Errorf("%s: $ref chain too deep", loc)
	}
	if props, ok := s["properties"].(map[string]any); ok {
		for k, v := range props {
			e.configKeys[k] = true
			if ps, ok := v.(map[string]any); ok && ps["x-translatable"] == true {
				e.translatableAt = append(e.translatableAt, translatableLoc{k, loc + "/properties/" + escapePointer(k)})
			}
		}
	}
	allOf, _ := s["allOf"].([]any)
	for i, item := range allOf {
		m, _ := item.(map[string]any)
		ref, _ := m["$ref"].(string)
		if ref == "" {
			if m != nil {
				if err := collectProps(docs, docID, m, fmt.Sprintf("%s/allOf/%d", loc, i), e, depth+1); err != nil {
					return err
				}
			}
			continue
		}
		target, frag, _ := strings.Cut(ref, "#")
		if target == "" {
			target = docID
		}
		doc, ok := docs[target]
		if !ok {
			return fmt.Errorf("%s: $ref %q points outside the block schemas", loc, ref)
		}
		sub, ok := resolvePointer(doc, frag).(map[string]any)
		if !ok {
			return fmt.Errorf("%s: $ref %q does not resolve", loc, ref)
		}
		if err := collectProps(docs, target, sub, target+"#"+frag, e, depth+1); err != nil {
			return err
		}
	}
	return nil
}

func resolvePointer(doc any, ptr string) any {
	if ptr == "" {
		return doc
	}
	cur := doc
	for _, tok := range strings.Split(strings.TrimPrefix(ptr, "/"), "/") {
		tok = strings.ReplaceAll(strings.ReplaceAll(tok, "~1", "/"), "~0", "~")
		m, ok := cur.(map[string]any)
		if !ok {
			return nil
		}
		cur = m[tok]
	}
	return cur
}

func escapePointer(s string) string {
	return strings.ReplaceAll(strings.ReplaceAll(s, "~", "~0"), "/", "~1")
}

// schemaMaps are keywords whose value maps names to subschemas.
var schemaMaps = map[string]bool{
	"properties": true, "patternProperties": true, "$defs": true,
	"definitions": true, "dependentSchemas": true,
}

// walkSchemas calls fn on every schema object in v, skipping keywords that
// hold instance data (default, enum, const, examples, x-*).
func walkSchemas(v any, fn func(map[string]any)) {
	switch n := v.(type) {
	case map[string]any:
		fn(n)
		for k, c := range n {
			switch {
			case schemaMaps[k]:
				if m, ok := c.(map[string]any); ok {
					for _, sub := range m {
						walkSchemas(sub, fn)
					}
				}
			case k == "default" || k == "enum" || k == "const" || k == "examples" || strings.HasPrefix(k, "x-"):
			default:
				walkSchemas(c, fn)
			}
		}
	case []any:
		for _, c := range n {
			walkSchemas(c, fn)
		}
	}
}

// hasClosedObject reports whether a schema sets additionalProperties or
// unevaluatedProperties to false.
func hasClosedObject(doc any) bool {
	found := false
	walkSchemas(doc, func(s map[string]any) {
		if s["additionalProperties"] == false || s["unevaluatedProperties"] == false {
			found = true
		}
	})
	return found
}

// closeObjects sets unevaluatedProperties:false on every schema object that
// has properties.
func closeObjects(doc any) {
	walkSchemas(doc, func(s map[string]any) {
		if _, ok := s["properties"].(map[string]any); ok {
			s["unevaluatedProperties"] = false
		}
	})
}

// Types returns every block type, sorted by name.
func (r *Registry) Types() []TypeInfo {
	out := make([]TypeInfo, 0, len(r.types))
	for _, e := range r.types {
		out = append(out, e.info)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Type < out[j].Type })
	return out
}

// Info describes one block type.
func (r *Registry) Info(t string) (TypeInfo, bool) {
	e, ok := r.types[t]
	if !ok {
		return TypeInfo{}, false
	}
	return e.info, true
}

// Schema returns a type's schema file as written.
func (r *Registry) Schema(t string) (json.RawMessage, bool) {
	e, ok := r.types[t]
	if !ok {
		return nil, false
	}
	return e.raw, true
}
