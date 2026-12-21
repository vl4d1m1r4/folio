package mcpserver

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"folio/internal/actor"
	"folio/internal/services"
	"folio/internal/themes"
)

func addDesignTools(s *mcp.Server, d Deps, scopes actor.ScopeSet) {
	addTool(s, scopes, actor.Design, &mcp.Tool{
		Name:        "get_theme",
		Description: "Read the theme: colors, fonts and radius, which become the CSS variables --color-*, --font-* and --radius-* every block uses, and its version. get_guide(\"theme\") explains what each one styles.",
		Annotations: readOnly,
	}, func(ctx context.Context, in struct{}) (themeOut, error) { return getTheme(ctx, d) })

	addTool(s, scopes, actor.Design, &mcp.Tool{
		Name: "set_theme",
		Description: "Change the theme with a JSON merge patch, e.g. {\"colors\": {\"accent\": \"#0f766e\"}, \"fonts\": {\"heading\": \"Playfair Display\"}} (a null value deletes a key). " +
			"Values go into CSS, so ; { } < > backslashes and line breaks are refused. Start from a preset with apply_theme_preset when the design is far from the current theme. " +
			"Optional base_version (from get_theme) refuses the change when the theme changed since. Pass change_set_id from begin_change.",
	}, func(ctx context.Context, in setThemeIn) (themeOut, error) { return setTheme(ctx, d, in) })

	addTool(s, scopes, actor.Design, &mcp.Tool{
		Name:        "list_theme_presets",
		Description: "List the bundled theme presets with their main colours and fonts, to pick a starting point for apply_theme_preset.",
		Annotations: readOnly,
	}, func(ctx context.Context, in struct{}) (listPresetsOut, error) { return listThemePresets() })

	addTool(s, scopes, actor.Design, &mcp.Tool{
		Name: "apply_theme_preset",
		Description: "Replace the whole theme with a bundled preset (list_theme_presets), then adjust it with set_theme. Any colours, fonts or radii set before are lost. " +
			"Pass change_set_id from begin_change.",
	}, func(ctx context.Context, in applyPresetIn) (themeOut, error) { return applyThemePreset(ctx, d, in) })

	addTool(s, scopes, actor.Design, &mcp.Tool{
		Name: "get_links",
		Description: "Read a link list: nav (header menu, nav_links), footer (footer_links) or social (social_links). " +
			"The nav-links, subnav-links and social-links blocks render these lists.",
		Annotations: readOnly,
	}, func(ctx context.Context, in getLinksIn) (linksOut, error) { return getLinks(ctx, d, in) })

	addTool(s, scopes, actor.Design, &mcp.Tool{
		Name: "set_links",
		Description: "Replace a whole link list. nav and footer items are {type: builtin|page|external|divider|group, label, labels?: {lang: text}, url?, page_id?, children?}; an external item's url may be a reference (folio:page/<id>, folio:article/<id>, folio:product/<id>) that links each language to its own translation. " +
			"social items are {platform, url}. base_version is required: the version get_links (or your last set_links of this list) returned; when the list changed since (e.g. the owner edited the menu in the admin), the write is refused: get_links again, redo your change on the current list and retry. Pass change_set_id from begin_change.",
	}, func(ctx context.Context, in setLinksIn) (linksOut, error) { return setLinks(ctx, d, in) })

	addTool(s, scopes, actor.Design, &mcp.Tool{
		Name:        "list_block_patterns",
		Description: "List the saved block patterns (reusable blocks the admin offers in its block palette), optionally only those of one builder mode: home, page, article or product.",
		Annotations: readOnly,
	}, func(ctx context.Context, in listPatternsIn) (listPatternsOut, error) {
		return listBlockPatterns(ctx, d, in)
	})

	addTool(s, scopes, actor.Design, &mcp.Tool{
		Name: "save_block_pattern",
		Description: "Save a block (with its children) as a block pattern the developer can insert from the admin's palette, for every repeated or reusable section of a design. " +
			"mode is the builder it belongs to: home (home, header and footer sections), page, article or product. Its block ids are replaced with fresh ones. " +
			"With id, that pattern is replaced; otherwise a new one is added. The block is validated strictly. Patterns don't change the site, so no build runs. Pass change_set_id from begin_change.",
	}, func(ctx context.Context, in savePatternIn) (savePatternOut, error) {
		return saveBlockPattern(ctx, d, in)
	})
}

// ── Shared ────────────────────────────────────────────────────────────────────

// jsonValue decodes a stored JSON value for a tool output (nil for null).
func jsonValue(raw json.RawMessage) any {
	var v any
	if len(raw) > 0 {
		_ = json.Unmarshal(raw, &v)
	}
	return v
}

// jsonObject decodes a stored JSON object (an empty map for anything else).
func jsonObject(raw json.RawMessage) map[string]any {
	m, ok := jsonValue(raw).(map[string]any)
	if !ok {
		return map[string]any{}
	}
	return m
}

// jsonList decodes a stored JSON array (an empty list for anything else).
func jsonList(raw json.RawMessage) []any {
	l, ok := jsonValue(raw).([]any)
	if !ok {
		return []any{}
	}
	return l
}

func encodeInput(v any, name string) (json.RawMessage, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return nil, services.Invalid(fmt.Sprintf("%s: %v", name, err))
	}
	return b, nil
}

// getSetting reads key after checking its scope.
func getSetting(ctx context.Context, d Deps, key string) (json.RawMessage, error) {
	if err := requireSettingScope(ctx, key); err != nil {
		return nil, err
	}
	return d.Core.GetSetting(ctx, key)
}

// writeSetting checks key's scope, opens the change set and runs write
// (PatchSetting or SetSetting) on key.
func writeSetting(ctx context.Context, d Deps, arg ChangeArg, tool, key string, value json.RawMessage,
	write func(*services.Core, context.Context, string, json.RawMessage) (json.RawMessage, services.WriteResult, error)) (json.RawMessage, WriteMeta, error) {
	if err := requireSettingScope(ctx, key); err != nil {
		return nil, WriteMeta{}, err
	}
	ctx, done, err := withChangeSet(ctx, d, arg, tool)
	if err != nil {
		return nil, WriteMeta{}, err
	}
	defer done()
	out, res, err := write(d.Core, ctx, key, value)
	if err != nil {
		return nil, WriteMeta{}, err
	}
	return out, writeMeta(res), nil
}

// patchFrom and setFrom are PatchSetting and SetSetting for writeSetting,
// refused unless the stored value's version is still base ("" skips the
// check).
func patchFrom(base string) func(*services.Core, context.Context, string, json.RawMessage) (json.RawMessage, services.WriteResult, error) {
	if base == "" {
		return (*services.Core).PatchSetting
	}
	return func(c *services.Core, ctx context.Context, key string, v json.RawMessage) (json.RawMessage, services.WriteResult, error) {
		return c.PatchSettingFrom(ctx, key, v, base)
	}
}

func setFrom(base string) func(*services.Core, context.Context, string, json.RawMessage) (json.RawMessage, services.WriteResult, error) {
	if base == "" {
		return (*services.Core).SetSetting
	}
	return func(c *services.Core, ctx context.Context, key string, v json.RawMessage) (json.RawMessage, services.WriteResult, error) {
		return c.SetSettingFrom(ctx, key, v, base)
	}
}

// ── Theme ─────────────────────────────────────────────────────────────────────

type themeOut struct {
	WriteMeta
	Theme   map[string]any `json:"theme"`
	Version string         `json:"version" jsonschema:"The theme's version: set_theme's optional base_version"`
}

func getTheme(ctx context.Context, d Deps) (themeOut, error) {
	raw, err := getSetting(ctx, d, "theme")
	if err != nil {
		return themeOut{}, err
	}
	return themeOut{Theme: jsonObject(raw), Version: services.SettingVersion(raw)}, nil
}

type setThemeIn struct {
	ChangeArg
	BaseVersion string         `json:"base_version,omitempty" jsonschema:"Optional: the version get_theme returned; the change is refused when the theme changed since"`
	Patch       map[string]any `json:"patch" jsonschema:"JSON merge patch for the theme, e.g. {\"colors\": {\"accent\": \"#0f766e\"}}"`
}

func setTheme(ctx context.Context, d Deps, in setThemeIn) (themeOut, error) {
	if in.Patch == nil {
		return themeOut{}, services.Invalid("patch is required")
	}
	patch, err := encodeInput(in.Patch, "patch")
	if err != nil {
		return themeOut{}, err
	}
	raw, meta, err := writeSetting(ctx, d, in.ChangeArg, "set_theme", "theme", patch, patchFrom(strings.TrimSpace(in.BaseVersion)))
	if err != nil {
		return themeOut{}, err
	}
	return themeOut{WriteMeta: meta, Theme: jsonObject(raw), Version: services.SettingVersion(raw)}, nil
}

type presetOut struct {
	Name   string            `json:"name"`
	Colors map[string]string `json:"colors" jsonschema:"The main colours: accent, cta, bg, bg-surface, text, muted"`
	Fonts  map[string]string `json:"fonts"`
}

type listPresetsOut struct {
	Presets []presetOut `json:"presets"`
}

var presetSummaryColors = []string{"accent", "cta", "bg", "bg-surface", "text", "muted"}

func listThemePresets() (listPresetsOut, error) {
	out := listPresetsOut{Presets: []presetOut{}}
	for _, name := range themes.Presets() {
		raw, _ := themes.Get(name)
		var t struct {
			Colors map[string]string `json:"colors"`
			Fonts  map[string]string `json:"fonts"`
		}
		if err := json.Unmarshal(raw, &t); err != nil {
			return listPresetsOut{}, fmt.Errorf("preset %s: %w", name, err)
		}
		p := presetOut{Name: name, Colors: map[string]string{}, Fonts: t.Fonts}
		for _, k := range presetSummaryColors {
			if v, ok := t.Colors[k]; ok {
				p.Colors[k] = v
			}
		}
		out.Presets = append(out.Presets, p)
	}
	return out, nil
}

type applyPresetIn struct {
	ChangeArg
	Name string `json:"name" jsonschema:"The preset name (list_theme_presets)"`
}

func applyThemePreset(ctx context.Context, d Deps, in applyPresetIn) (themeOut, error) {
	preset, ok := themes.Get(strings.TrimSpace(in.Name))
	if !ok {
		return themeOut{}, services.Invalid(fmt.Sprintf("unknown preset %q (presets: %s)", in.Name, strings.Join(themes.Presets(), ", ")))
	}
	raw, meta, err := writeSetting(ctx, d, in.ChangeArg, "apply_theme_preset", "theme", preset, (*services.Core).SetSetting)
	if err != nil {
		return themeOut{}, err
	}
	return themeOut{WriteMeta: meta, Theme: jsonObject(raw), Version: services.SettingVersion(raw)}, nil
}

// ── Links ─────────────────────────────────────────────────────────────────────

var linkKeys = map[string]string{"nav": "nav_links", "footer": "footer_links", "social": "social_links"}

func linkKey(kind string) (string, error) {
	key, ok := linkKeys[strings.TrimSpace(kind)]
	if !ok {
		return "", services.Invalid(fmt.Sprintf("kind %q: must be one of nav|footer|social", kind))
	}
	return key, nil
}

type getLinksIn struct {
	Kind string `json:"kind" jsonschema:"nav, footer or social"`
}

type linksOut struct {
	WriteMeta
	Kind    string `json:"kind"`
	Links   []any  `json:"links"`
	Version string `json:"version" jsonschema:"The list's version: pass it as set_links' base_version"`
}

func getLinks(ctx context.Context, d Deps, in getLinksIn) (linksOut, error) {
	key, err := linkKey(in.Kind)
	if err != nil {
		return linksOut{}, err
	}
	raw, err := getSetting(ctx, d, key)
	if err != nil {
		return linksOut{}, err
	}
	return linksOut{Kind: strings.TrimSpace(in.Kind), Links: jsonList(raw), Version: services.SettingVersion(raw)}, nil
}

type setLinksIn struct {
	ChangeArg
	Kind        string           `json:"kind" jsonschema:"nav, footer or social"`
	BaseVersion string           `json:"base_version" jsonschema:"Required: the version get_links (or your last set_links of this list) returned; the write is refused when the list changed since"`
	Links       []map[string]any `json:"links" jsonschema:"The whole list, in order"`
}

func setLinks(ctx context.Context, d Deps, in setLinksIn) (linksOut, error) {
	key, err := linkKey(in.Kind)
	if err != nil {
		return linksOut{}, err
	}
	base, err := requireBaseVersion(in.BaseVersion, "get_links")
	if err != nil {
		return linksOut{}, err
	}
	links := in.Links
	if links == nil {
		links = []map[string]any{}
	}
	value, err := encodeInput(links, "links")
	if err != nil {
		return linksOut{}, err
	}
	raw, meta, err := writeSetting(ctx, d, in.ChangeArg, "set_links", key, value, setFrom(base))
	if err != nil {
		return linksOut{}, err
	}
	return linksOut{WriteMeta: meta, Kind: strings.TrimSpace(in.Kind), Links: jsonList(raw), Version: services.SettingVersion(raw)}, nil
}

// ── Block patterns ────────────────────────────────────────────────────────────

const blockPatternsKey = "block_patterns"

type listPatternsIn struct {
	Mode string `json:"mode,omitempty" jsonschema:"Only patterns of this builder mode: home, page, article or product"`
}

type listPatternsOut struct {
	Patterns []map[string]any `json:"patterns" jsonschema:"Each {id, name, mode, created_at, block}"`
}

func listBlockPatterns(ctx context.Context, d Deps, in listPatternsIn) (listPatternsOut, error) {
	raw, err := getSetting(ctx, d, blockPatternsKey)
	if err != nil {
		return listPatternsOut{}, err
	}
	mode := strings.TrimSpace(in.Mode)
	out := listPatternsOut{Patterns: []map[string]any{}}
	for _, item := range jsonList(raw) {
		p, ok := item.(map[string]any)
		if !ok || (mode != "" && p["mode"] != mode) {
			continue
		}
		out.Patterns = append(out.Patterns, p)
	}
	return out, nil
}

type savePatternIn struct {
	ChangeArg
	ID    string         `json:"id,omitempty" jsonschema:"A stored pattern's id, to replace it; omit to add a new pattern"`
	Name  string         `json:"name" jsonschema:"The name shown in the admin's palette"`
	Mode  string         `json:"mode" jsonschema:"home, page, article or product"`
	Block map[string]any `json:"block" jsonschema:"The block: {type, config, translations?, children?, visible?, name?}"`
}

type savePatternOut struct {
	WriteMeta
	Pattern map[string]any `json:"pattern" jsonschema:"The saved {id, name, mode, created_at, block}"`
}

func saveBlockPattern(ctx context.Context, d Deps, in savePatternIn) (savePatternOut, error) {
	if err := requireSettingScope(ctx, blockPatternsKey); err != nil {
		return savePatternOut{}, err
	}
	b, err := parseBlock(in.Block, "block")
	if err != nil {
		return savePatternOut{}, err
	}
	ctx, done, err := withChangeSet(ctx, d, in.ChangeArg, "save_block_pattern")
	if err != nil {
		return savePatternOut{}, err
	}
	defer done()
	raw, res, err := d.Core.SaveBlockPattern(ctx, in.ID, strings.TrimSpace(in.Name), strings.TrimSpace(in.Mode), b)
	if err != nil {
		return savePatternOut{}, err
	}
	return savePatternOut{WriteMeta: writeMeta(res), Pattern: jsonObject(raw)}, nil
}
