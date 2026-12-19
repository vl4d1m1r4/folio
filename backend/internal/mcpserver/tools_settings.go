package mcpserver

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"sort"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"folio/internal/actor"
	"folio/internal/services"
)

// generalSettings are the keys get_settings and update_settings cover.
var generalSettings = []string{"site", "languages", "shop", "robots_txt"}

func addSettingsTools(s *mcp.Server, d Deps, scopes actor.ScopeSet) {
	addTool(s, scopes, actor.Settings, &mcp.Tool{
		Name: "get_settings",
		Description: "Read general settings: site (title, description, url, …), languages (code, label, dir, default), shop (currency, owner email, …) and robots_txt. " +
			"keys picks some of them; omit it for all four. versions holds each one's version (update_settings' base_version).",
		Annotations: readOnly,
	}, func(ctx context.Context, in getSettingsIn) (getSettingsOut, error) { return getSettings(ctx, d, in) })

	addTool(s, scopes, actor.Settings, &mcp.Tool{
		Name: "update_settings",
		Description: "Change one general setting (site, languages, shop or robots_txt) with a JSON merge patch: an object merges into the stored one (a null value deletes a key); an array (languages) or a string (robots_txt) replaces it. " +
			"A patch that replaces the whole value (an array, string or null) requires base_version, the key's version from get_settings (or your last write of it); with an object patch it is optional. When the setting changed since, the write is refused: get_settings again and retry. " +
			"site.url can't be changed here. Other settings have their own tools (set_theme, set_links, set_ui_strings, set_custom_code, the tree tools). Pass change_set_id from begin_change.",
	}, func(ctx context.Context, in updateSettingsIn) (settingOut, error) { return updateSettings(ctx, d, in) })

	addTool(s, scopes, actor.Code, &mcp.Tool{
		Name:        "get_custom_code",
		Description: "Read the site-wide custom code: css (after the theme), js and site_html (both before </body>, on every public page), and its version (set_custom_code's base_version).",
		Annotations: readOnly,
	}, func(ctx context.Context, in struct{}) (customCodeOut, error) { return getCustomCode(ctx, d) })

	addTool(s, scopes, actor.Code, &mcp.Tool{
		Name: "set_custom_code",
		Description: "Change the site-wide custom code; fields you leave out keep their value. css is added after the theme on every page and in the editor preview; js runs on every page and in the preview; site_html is added to every page (not the preview). " +
			"Scripts must initialise on the folio:render event, which fires again after each preview update. Prefer blocks and the theme; use this only for what they can't do. " +
			"Each field you send replaces that whole field, so base_version is required: the version get_custom_code (or your last set_custom_code) returned; when the code changed since, the write is refused: get_custom_code again, redo your change and retry. Pass change_set_id from begin_change.",
	}, func(ctx context.Context, in setCustomCodeIn) (customCodeOut, error) { return setCustomCode(ctx, d, in) })

	addTool(s, scopes, actor.Content, &mcp.Tool{
		Name:        "get_ui_strings",
		Description: "Read the built-in interface text (Read more, Search, form labels, …) per language: language code → key → text. The en map lists every key; a key missing in another language falls back to English.",
		Annotations: readOnly,
	}, func(ctx context.Context, in getUIStringsIn) (uiStringsOut, error) { return getUIStrings(ctx, d, in) })

	addTool(s, scopes, actor.Content, &mcp.Tool{
		Name: "set_ui_strings",
		Description: "Set interface texts per language: {\"mk\": {\"read_more\": \"Прочитај повеќе\"}}. Only keys of the en map exist (get_ui_strings); other keys are refused with the closest match. " +
			"Fill every site language. Pass change_set_id from begin_change.",
	}, func(ctx context.Context, in setUIStringsIn) (uiStringsOut, error) { return setUIStrings(ctx, d, in) })
}

// ── General settings ──────────────────────────────────────────────────────────

// settingToolHint says which tool writes key and the scope it needs, for a
// key update_settings or get_settings does not cover.
func settingToolHint(key string, write bool) string {
	sc, ok := services.SettingScope[key]
	if !ok {
		return fmt.Sprintf("%q is not a setting agents can use; general settings are %s", key, strings.Join(generalSettings, ", "))
	}
	var tools string
	switch {
	case key == "theme":
		tools = "get_theme / set_theme / apply_theme_preset"
	case strings.HasSuffix(key, "_links"):
		tools = "get_links / set_links"
	case key == blockPatternsKey:
		tools = "list_block_patterns / save_block_pattern"
	case key == "ui_strings":
		tools = "get_ui_strings / set_ui_strings"
	case key == "custom_code":
		tools = "get_custom_code / set_custom_code"
	default: // section trees
		tools = fmt.Sprintf(`get_tree / insert_block / update_block / replace_tree with {"section": %q}`, key)
	}
	verb := "read"
	if write {
		verb = "change"
	}
	return fmt.Sprintf("%s is not a general setting: %s it with %s (%s scope)", key, verb, tools, sc)
}

func checkGeneralKey(key string, write bool) error {
	if slices.Contains(generalSettings, key) {
		return nil
	}
	return services.Invalid(settingToolHint(key, write))
}

type getSettingsIn struct {
	Keys []string `json:"keys,omitempty" jsonschema:"Some of site, languages, shop, robots_txt; omit for all"`
}

type getSettingsOut struct {
	Settings map[string]any    `json:"settings" jsonschema:"Key → stored value (null when not set)"`
	Versions map[string]string `json:"versions" jsonschema:"Key → version: update_settings' base_version"`
}

func getSettings(ctx context.Context, d Deps, in getSettingsIn) (getSettingsOut, error) {
	keys := in.Keys
	if len(keys) == 0 {
		keys = generalSettings
	}
	out := getSettingsOut{Settings: map[string]any{}, Versions: map[string]string{}}
	for _, k := range keys {
		k = strings.TrimSpace(k)
		if err := checkGeneralKey(k, false); err != nil {
			return getSettingsOut{}, err
		}
		raw, err := getSetting(ctx, d, k)
		if err != nil {
			return getSettingsOut{}, err
		}
		out.Settings[k] = jsonValue(raw)
		out.Versions[k] = services.SettingVersion(raw)
	}
	return out, nil
}

type updateSettingsIn struct {
	ChangeArg
	Key         string `json:"key" jsonschema:"site, languages, shop or robots_txt"`
	BaseVersion string `json:"base_version,omitempty" jsonschema:"The key's version from get_settings (or your last write of it); required when patch is an array, string or null (it replaces the value), optional for an object patch. The write is refused when the setting changed since"`
	Patch       any    `json:"patch" jsonschema:"JSON merge patch: an object merges, an array or string replaces"`
}

type settingOut struct {
	WriteMeta
	Key     string `json:"key"`
	Value   any    `json:"value" jsonschema:"The stored value after the change"`
	Version string `json:"version" jsonschema:"The setting's version after the change"`
}

func updateSettings(ctx context.Context, d Deps, in updateSettingsIn) (settingOut, error) {
	key := strings.TrimSpace(in.Key)
	if err := checkGeneralKey(key, true); err != nil {
		return settingOut{}, err
	}
	patch, err := encodeInput(in.Patch, "patch")
	if err != nil {
		return settingOut{}, err
	}
	base := strings.TrimSpace(in.BaseVersion)
	if _, merges := in.Patch.(map[string]any); !merges {
		// An array, string or null replaces the stored value outright.
		if base, err = requireBaseVersion(base, "get_settings"); err != nil {
			return settingOut{}, err
		}
	}
	raw, meta, err := writeSetting(ctx, d, in.ChangeArg, "update_settings", key, patch, patchFrom(base))
	if err != nil {
		return settingOut{}, err
	}
	return settingOut{WriteMeta: meta, Key: key, Value: jsonValue(raw), Version: services.SettingVersion(raw)}, nil
}

// ── Custom code ───────────────────────────────────────────────────────────────

type customCodeOut struct {
	WriteMeta
	CustomCode map[string]any `json:"custom_code" jsonschema:"{css, js, site_html}"`
	Version    string         `json:"version" jsonschema:"The custom code's version: pass it as set_custom_code's base_version"`
}

func getCustomCode(ctx context.Context, d Deps) (customCodeOut, error) {
	raw, err := getSetting(ctx, d, "custom_code")
	if err != nil {
		return customCodeOut{}, err
	}
	return customCodeOut{CustomCode: jsonObject(raw), Version: services.SettingVersion(raw)}, nil
}

type setCustomCodeIn struct {
	ChangeArg
	BaseVersion string  `json:"base_version" jsonschema:"Required: the version get_custom_code (or your last set_custom_code) returned; the write is refused when the custom code changed since"`
	CSS         *string `json:"css,omitempty" jsonschema:"CSS for every page and the editor preview"`
	JS          *string `json:"js,omitempty" jsonschema:"JavaScript for every page and the editor preview"`
	SiteHTML    *string `json:"site_html,omitempty" jsonschema:"HTML added before </body> on every page"`
}

func setCustomCode(ctx context.Context, d Deps, in setCustomCodeIn) (customCodeOut, error) {
	patch := map[string]any{}
	for name, v := range map[string]*string{"css": in.CSS, "js": in.JS, "site_html": in.SiteHTML} {
		if v != nil {
			patch[name] = *v
		}
	}
	if len(patch) == 0 {
		return customCodeOut{}, services.Invalid("give at least one of css, js, site_html")
	}
	base, err := requireBaseVersion(in.BaseVersion, "get_custom_code")
	if err != nil {
		return customCodeOut{}, err
	}
	enc, err := encodeInput(patch, "custom_code")
	if err != nil {
		return customCodeOut{}, err
	}
	raw, meta, err := writeSetting(ctx, d, in.ChangeArg, "set_custom_code", "custom_code", enc, patchFrom(base))
	if err != nil {
		return customCodeOut{}, err
	}
	return customCodeOut{WriteMeta: meta, CustomCode: jsonObject(raw), Version: services.SettingVersion(raw)}, nil
}

// ── UI strings ────────────────────────────────────────────────────────────────

type getUIStringsIn struct {
	Lang string `json:"lang,omitempty" jsonschema:"One language code; omit for all languages"`
}

type uiStringsOut struct {
	WriteMeta
	Strings map[string]map[string]string `json:"strings" jsonschema:"Language code → key → text"`
}

// uiStrings decodes the stored ui_strings; non-string values are skipped.
func uiStrings(raw json.RawMessage) map[string]map[string]string {
	out := map[string]map[string]string{}
	for lang, v := range jsonObject(raw) {
		m, ok := v.(map[string]any)
		if !ok {
			continue
		}
		strs := map[string]string{}
		for k, s := range m {
			if str, ok := s.(string); ok {
				strs[k] = str
			}
		}
		out[lang] = strs
	}
	return out
}

func getUIStrings(ctx context.Context, d Deps, in getUIStringsIn) (uiStringsOut, error) {
	raw, err := getSetting(ctx, d, "ui_strings")
	if err != nil {
		return uiStringsOut{}, err
	}
	all := uiStrings(raw)
	lang := strings.TrimSpace(in.Lang)
	if lang == "" {
		return uiStringsOut{Strings: all}, nil
	}
	m := all[lang]
	if m == nil {
		m = map[string]string{}
	}
	return uiStringsOut{Strings: map[string]map[string]string{lang: m}}, nil
}

type setUIStringsIn struct {
	ChangeArg
	Patch map[string]map[string]any `json:"patch" jsonschema:"Language code → key → text, e.g. {\"mk\": {\"read_more\": \"Прочитај повеќе\"}}"`
}

func setUIStrings(ctx context.Context, d Deps, in setUIStringsIn) (uiStringsOut, error) {
	if err := requireSettingScope(ctx, "ui_strings"); err != nil {
		return uiStringsOut{}, err
	}
	if len(in.Patch) == 0 {
		return uiStringsOut{}, services.Invalid("patch is empty: give {lang: {key: text}}")
	}
	langs := make([]string, 0, len(in.Patch))
	for lang := range in.Patch {
		langs = append(langs, lang)
	}
	sort.Strings(langs)
	if err := checkLangs(ctx, d, langs); err != nil {
		return uiStringsOut{}, err
	}
	stored, err := d.Core.GetSetting(ctx, "ui_strings")
	if err != nil {
		return uiStringsOut{}, err
	}
	en := uiStrings(stored)["en"]
	if len(en) == 0 {
		return uiStringsOut{}, services.Invalid("no English (en) ui_strings are stored, so there are no keys to translate; ask the developer to check Settings → Translations")
	}
	known := make([]string, 0, len(en))
	for k := range en {
		known = append(known, k)
	}
	sort.Strings(known)
	for _, lang := range langs {
		keys := make([]string, 0, len(in.Patch[lang]))
		for k := range in.Patch[lang] {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			path := "patch." + lang + "." + k
			if _, ok := en[k]; !ok {
				msg := fmt.Sprintf("unknown ui string key %q", k)
				if s := closest(k, known, 3); s != "" {
					msg += fmt.Sprintf(`; did you mean "%s"?`, s)
				}
				return uiStringsOut{}, invalidAt(path, msg+" (get_ui_strings lists the keys)")
			}
			if _, ok := in.Patch[lang][k].(string); !ok {
				return uiStringsOut{}, invalidAt(path, "must be a string")
			}
		}
	}
	enc, err := encodeInput(in.Patch, "patch")
	if err != nil {
		return uiStringsOut{}, err
	}
	raw, meta, err := writeSetting(ctx, d, in.ChangeArg, "set_ui_strings", "ui_strings", enc, (*services.Core).PatchSetting)
	if err != nil {
		return uiStringsOut{}, err
	}
	return uiStringsOut{WriteMeta: meta, Strings: uiStrings(raw)}, nil
}

// closest returns the candidate nearest to s by Levenshtein distance, when
// that distance is at most max ("" otherwise). Ties go to the first in order.
func closest(s string, candidates []string, max int) string {
	best, bestD := "", max+1
	for _, c := range candidates {
		if d := levenshtein(s, c); d < bestD {
			best, bestD = c, d
		}
	}
	return best
}

func levenshtein(a, b string) int {
	ra, rb := []rune(a), []rune(b)
	prev := make([]int, len(rb)+1)
	cur := make([]int, len(rb)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(ra); i++ {
		cur[0] = i
		for j := 1; j <= len(rb); j++ {
			cost := 1
			if ra[i-1] == rb[j-1] {
				cost = 0
			}
			cur[j] = min(prev[j]+1, cur[j-1]+1, prev[j-1]+cost)
		}
		prev, cur = cur, prev
	}
	return prev[len(rb)]
}

// invalidAt is an invalid-input error at path.
func invalidAt(path, msg string) error {
	e := services.Invalid(msg)
	e.Path = path
	return e
}
