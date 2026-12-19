package mcpserver

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"folio/internal/actor"
	"folio/internal/agentguide"
	"folio/internal/blocks"
	"folio/internal/config"
	"folio/internal/services"
	"folio/internal/siteurl"
)

var readOnly = &mcp.ToolAnnotations{ReadOnlyHint: true}

func addDiscoveryTools(s *mcp.Server, d Deps, scopes actor.ScopeSet) {
	addTool(s, scopes, "", &mcp.Tool{
		Name:        "get_guide",
		Description: `The Folio agent guide, by topic. Without a topic it returns the "start" topic and the list of topics. Read "start" before your first change.`,
		Annotations: readOnly,
	}, func(ctx context.Context, in guideIn) (guideOut, error) { return getGuide(d, in) })

	addTool(s, scopes, "", &mcp.Tool{
		Name:        "list_block_types",
		Description: "Every block type: label, purpose, the modes (home, page, article, product) and sections it fits, and which children it takes. Pass mode to list only the types a tree of that mode accepts.",
		Annotations: readOnly,
	}, func(ctx context.Context, in blockTypesIn) (blockTypesOut, error) { return listBlockTypes(d, in) })

	addTool(s, scopes, "", &mcp.Tool{
		Name:        "get_block_schema",
		Description: "A block type's full JSON schema (config keys, enums, translatable keys) with an example block. Writes are validated strictly against it.",
		Annotations: readOnly,
	}, func(ctx context.Context, in blockSchemaIn) (blockSchemaOut, error) { return getBlockSchema(d, in) })

	addTool(s, scopes, "", &mcp.Tool{
		Name:        "get_site_overview",
		Description: "A summary of the site: languages (default first), theme colours, pages with their slugs per language, the section trees present, whether the catalog, shop and booking are on, the scopes this connection holds, and the site and MCP URLs.",
		Annotations: readOnly,
	}, func(ctx context.Context, _ struct{}) (overviewOut, error) { return siteOverview(ctx, d) })
}

// ── get_guide ─────────────────────────────────────────────────────────────────

type guideIn struct {
	Topic string `json:"topic,omitempty" jsonschema:"Topic name, e.g. start, blocks, limitations; omit for start plus the topic list"`
}

type guideOut struct {
	Topic   string             `json:"topic"`
	Title   string             `json:"title"`
	Content string             `json:"content"`
	Topics  []agentguide.Topic `json:"topics,omitempty"`
}

func getGuide(d Deps, in guideIn) (guideOut, error) {
	name := strings.TrimSpace(in.Topic)
	listAll := name == ""
	if listAll {
		name = "start"
	}
	content, ok := d.Guide.Get(name)
	if !ok {
		names := []string{}
		for _, t := range d.Guide.Topics() {
			names = append(names, t.Name)
		}
		return guideOut{}, services.NotFound(fmt.Sprintf("no guide topic %q; the topics are: %s", name, strings.Join(names, ", ")))
	}
	out := guideOut{Topic: name, Content: content}
	for _, t := range d.Guide.Topics() {
		if t.Name == name {
			out.Title = t.Title
		}
	}
	if listAll {
		out.Topics = d.Guide.Topics()
	}
	return out, nil
}

// ── list_block_types / get_block_schema ───────────────────────────────────────

type blockTypesIn struct {
	Mode string `json:"mode,omitempty" jsonschema:"Only types allowed in this tree mode: home (home, header and footer sections), page, article or product"`
}

type childrenOut struct {
	Allowed bool     `json:"allowed"`
	Types   []string `json:"types,omitempty"`
}

type blockTypeOut struct {
	Type     string      `json:"type"`
	Label    string      `json:"label"`
	Purpose  string      `json:"purpose"`
	Modes    []string    `json:"modes"`
	Sections []string    `json:"sections,omitempty"`
	Children childrenOut `json:"children"`
}

type blockTypesOut struct {
	Types []blockTypeOut `json:"types"`
}

func blockTypeSummary(t blocks.TypeInfo) blockTypeOut {
	modes := make([]string, len(t.Modes))
	for i, m := range t.Modes {
		modes[i] = string(m)
	}
	return blockTypeOut{Type: t.Type, Label: t.Label, Purpose: t.Purpose, Modes: modes, Sections: t.Sections,
		Children: childrenOut{Allowed: t.Children.Allowed, Types: t.Children.Types}}
}

var blockModes = []blocks.Mode{blocks.ModeHome, blocks.ModePage, blocks.ModeArticle, blocks.ModeProduct}

func listBlockTypes(d Deps, in blockTypesIn) (blockTypesOut, error) {
	mode := blocks.Mode(strings.TrimSpace(in.Mode))
	if mode != "" && !slices.Contains(blockModes, mode) {
		return blockTypesOut{}, services.Invalid(fmt.Sprintf("unknown mode %q: use home, page, article or product", in.Mode))
	}
	out := blockTypesOut{Types: []blockTypeOut{}}
	for _, t := range d.Blocks.Types() {
		if mode != "" && !slices.Contains(t.Modes, mode) {
			continue
		}
		out.Types = append(out.Types, blockTypeSummary(t))
	}
	return out, nil
}

type blockSchemaIn struct {
	Type string `json:"type" jsonschema:"Block type, as list_block_types names it"`
}

type blockSchemaOut struct {
	blockTypeOut
	UseWhen      []string `json:"use_when,omitempty"`
	AvoidWhen    []string `json:"avoid_when,omitempty"`
	Translatable []string `json:"translatable,omitempty"`
	// Schema is the JSON schema as written, including x-example.
	Schema any `json:"schema"`
}

func getBlockSchema(d Deps, in blockSchemaIn) (blockSchemaOut, error) {
	info, ok := d.Blocks.Info(in.Type)
	raw, _ := d.Blocks.Schema(in.Type)
	if !ok || raw == nil {
		return blockSchemaOut{}, services.NotFound(fmt.Sprintf("unknown block type %q; call list_block_types for the valid types", in.Type))
	}
	var schema any
	if err := json.Unmarshal(raw, &schema); err != nil {
		return blockSchemaOut{}, fmt.Errorf("block schema %s: %w", in.Type, err)
	}
	return blockSchemaOut{blockTypeOut: blockTypeSummary(info), UseWhen: info.UseWhen, AvoidWhen: info.AvoidWhen,
		Translatable: info.Translatable, Schema: schema}, nil
}

// ── get_site_overview ─────────────────────────────────────────────────────────

type overviewLang struct {
	Code    string `json:"code"`
	Label   string `json:"label,omitempty"`
	Dir     string `json:"dir,omitempty"`
	Default bool   `json:"default"`
}

type themeSummary struct {
	Preset string            `json:"preset,omitempty"`
	Colors map[string]string `json:"colors,omitempty"`
	Fonts  map[string]string `json:"fonts,omitempty"`
}

type overviewPage struct {
	ID        int64             `json:"id"`
	Title     string            `json:"title"`
	Slugs     map[string]string `json:"slugs"`
	Published bool              `json:"published"`
}

type overviewOut struct {
	Languages        []overviewLang `json:"languages"`
	Theme            themeSummary   `json:"theme"`
	Pages            []overviewPage `json:"pages"`
	Sections         []string       `json:"sections"`
	CatalogEnabled   bool           `json:"catalog_enabled"`
	CommerceEnabled  bool           `json:"commerce_enabled"`
	BookingAvailable bool           `json:"booking_available"`
	Scopes           []string       `json:"scopes"`
	SiteURL          string         `json:"site_url"`
	MCPURL           string         `json:"mcp_url"`
	Notes            []string       `json:"notes,omitempty"`
}

// overviewPageLimit bounds the pages listed; sites have far fewer.
const overviewPageLimit = 500

func siteOverview(ctx context.Context, d Deps) (overviewOut, error) {
	a := actor.From(ctx)
	out := overviewOut{
		Languages: []overviewLang{}, Pages: []overviewPage{}, Sections: []string{}, Scopes: []string{},
		CommerceEnabled: d.CommerceEnabled, BookingAvailable: d.CommerceEnabled,
	}
	for _, sc := range a.Scopes.List() {
		out.Scopes = append(out.Scopes, string(sc))
	}

	settings, _, err := d.Core.GetSettings(ctx)
	if err != nil {
		return overviewOut{}, err
	}

	var langs []config.Language
	_ = json.Unmarshal(settings["languages"], &langs)
	def := d.Core.DefaultLang(ctx)
	for _, l := range langs {
		out.Languages = append(out.Languages, overviewLang{Code: l.Code, Label: l.Label, Dir: l.Dir, Default: l.Code == def})
	}
	if len(out.Languages) == 0 {
		out.Languages = append(out.Languages, overviewLang{Code: def, Default: true})
	}
	slices.SortStableFunc(out.Languages, func(x, y overviewLang) int {
		switch {
		case x.Default == y.Default:
			return 0
		case x.Default:
			return -1
		}
		return 1
	})

	var theme struct {
		Preset string            `json:"preset"`
		Colors map[string]string `json:"colors"`
		Fonts  map[string]any    `json:"fonts"`
	}
	_ = json.Unmarshal(settings["theme"], &theme)
	out.Theme = themeSummary{Preset: theme.Preset, Colors: theme.Colors}
	for k, v := range theme.Fonts {
		if s, ok := v.(string); ok {
			if out.Theme.Fonts == nil {
				out.Theme.Fonts = map[string]string{}
			}
			out.Theme.Fonts[k] = s
		}
	}

	pages, total, err := d.Core.ListPages(ctx, overviewPageLimit, 0)
	if err != nil {
		return overviewOut{}, fmt.Errorf("list pages: %w", err)
	}
	for _, p := range pages {
		op := overviewPage{ID: p.ID, Published: p.IsPublished, Slugs: map[string]string{}}
		for _, t := range p.Translations {
			op.Slugs[t.LangCode] = t.Slug
			if t.LangCode == def || op.Title == "" {
				op.Title = t.Title
			}
		}
		out.Pages = append(out.Pages, op)
	}
	if total > len(pages) {
		out.Notes = append(out.Notes, fmt.Sprintf("only the first %d of %d pages are listed; use list_pages for the rest", len(pages), total))
	}

	for key := range services.SectionModes {
		var tree []json.RawMessage
		if json.Unmarshal(settings[key], &tree) == nil && len(tree) > 0 {
			out.Sections = append(out.Sections, key)
		}
	}
	slices.Sort(out.Sections)

	var shop struct {
		CatalogEnabled bool `json:"catalog_enabled"`
	}
	_ = json.Unmarshal(settings["shop"], &shop)
	out.CatalogEnabled = shop.CatalogEnabled
	if !d.CommerceEnabled {
		out.Notes = append(out.Notes, "the shop service is off, so selling and booking are unavailable (the developer enables it with COMMERCE_ENABLED)")
	}

	if u, _, ok := siteurl.Resolve(ctx, d.Repo); ok {
		out.SiteURL = u
		out.MCPURL = u + "/mcp"
	}
	// The site build reads only the stored site.url; SITE_URL pins the agent
	// connection URL alone, so the note depends on the stored value.
	if _, _, stored := siteurl.Canonical("", storedSiteURL(ctx, d)); !stored {
		out.Notes = append(out.Notes, siteURLNote)
	}
	return out, nil
}

// siteURLNote is the overview note when the admin's site URL is not set
// (SITE_URL alone does not reach the site build).
const siteURLNote = "the site URL is not set in the admin: ask the developer to enter it in the Url field under Settings → General and Save & Rebuild (the sitemap and og tags need it); the SITE_URL environment variable only pins the agent connection URL"

// storedSiteURL is the site setting's url ("" when unset or unreadable).
func storedSiteURL(ctx context.Context, d Deps) string {
	raw, err := d.Repo.GetSetting(ctx, "site")
	if err != nil || raw == "" {
		return ""
	}
	var site struct {
		URL string `json:"url"`
	}
	_ = json.Unmarshal([]byte(raw), &site)
	return site.URL
}
