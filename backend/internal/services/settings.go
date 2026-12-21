package services

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"reflect"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"folio/internal/actor"
	"folio/internal/blocks"
	"folio/internal/changes"
	"folio/internal/config"
	"folio/internal/models"
)

// SettingsKeys are the settings keys the admin reads and writes, in the
// order GET /admin/settings lists them.
var SettingsKeys = []string{
	"site",
	"theme",
	"nav_links",
	"footer_links",
	"social_links",
	"home_sections",
	"header_sections",
	"footer_sections",
	"article_sections",
	"languages",
	"ui_strings",
	"custom_code",
	"block_patterns",
	"shop",
	"product_sections",
	"product_card",
	"robots_txt",
}

// SectionModes maps each section-tree setting to the mode its blocks are
// validated in.
var SectionModes = map[string]blocks.Mode{
	"home_sections":    blocks.ModeHome,
	"header_sections":  blocks.ModeHome,
	"footer_sections":  blocks.ModeHome,
	"article_sections": blocks.ModeArticle,
	"product_sections": blocks.ModeProduct,
	"product_card":     blocks.ModeProduct,
}

// sectionExcludeTypes lists the block types a section tree does not take
// although its mode does.
var sectionExcludeTypes = map[string][]string{
	"product_card": {"booking"},
}

// SettingScope maps every setting an agent may write to the scope it needs
// (spec §1).
var SettingScope = map[string]actor.Scope{
	"ui_strings": actor.Content,

	"theme":            actor.Design,
	"header_sections":  actor.Design,
	"footer_sections":  actor.Design,
	"home_sections":    actor.Design,
	"article_sections": actor.Design,
	"product_sections": actor.Design,
	"product_card":     actor.Design,
	"nav_links":        actor.Design,
	"footer_links":     actor.Design,
	"social_links":     actor.Design,
	"block_patterns":   actor.Design,

	"site":       actor.Settings,
	"languages":  actor.Settings,
	"shop":       actor.Settings,
	"robots_txt": actor.Settings,

	"custom_code": actor.Code,
}

const blockPatternsKey = "block_patterns"

const contactConfirmationForbidden = "site.contactConfirmation is the owner's choice: they turn the visitor confirmation email on or off in the admin under Settings → Email"

const siteURLForbidden = "site.url can only be changed by the developer: the Url field in the admin under Settings → General (the sitemap and og tags need it); the SITE_URL environment variable optionally pins the agent connection URL"

// catalogKeys are the settings the commerce catalog depends on: the shop
// currency and the languages (variant titles).
var catalogKeys = map[string]bool{"shop": true, "languages": true}

// patternModes are the builder modes a block pattern can belong to.
var patternModes = map[string]blocks.Mode{
	"home": blocks.ModeHome, "page": blocks.ModePage,
	"article": blocks.ModeArticle, "product": blocks.ModeProduct,
}

// currencyRe matches an ISO 4217 code as stored (uppercase).
var currencyRe = regexp.MustCompile(`^[A-Z]{3}$`)

// ValidCurrency reports whether code is a currency code as the shop stores it.
func ValidCurrency(code string) bool { return currencyRe.MatchString(code) }

// emailAddressRe is commerce's checkout email check (commerce/internal/api/checkout.go).
var emailAddressRe = regexp.MustCompile(`^[^@\s]+@[^@\s]+\.[^@\s]+$`)

// ValidEmailAddress validates an address like commerce's checkout does.
func ValidEmailAddress(s string) bool {
	return emailAddressRe.MatchString(s) && utf8.RuneCountInString(s) <= 200
}

// SyncFailedMessage is the text for a Folio write whose commerce push failed.
func SyncFailedMessage(err error) string {
	return "Saved, but the shop could not be updated: " + err.Error() + ". Run Resync catalog in Shop settings."
}

// SetAfterShopSave sets the hook run after a write that changed the shop
// currency or the languages (see CoreConfig.AfterShopSave). Call it during
// wiring only.
func (c *Core) SetAfterShopSave(fn func(ctx context.Context) error) { c.afterShopSave = fn }

// ── Setting entity ────────────────────────────────────────────────────────────

func settingRef(key string) changes.Ref {
	return changes.Ref{Type: changes.Setting, Key: key}
}

// canonicalJSON re-encodes raw with sorted keys and no whitespace; raw that
// is not JSON is returned as is.
func canonicalJSON(raw []byte) []byte {
	var v any
	if decodeJSON(raw, &v) != nil {
		return raw
	}
	b, err := marshalJSON(v)
	if err != nil {
		return raw
	}
	return b
}

// decodeJSON decodes one JSON value, keeping number literals exact.
func decodeJSON(raw []byte, v any) error {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if err := dec.Decode(v); err != nil {
		return err
	}
	if dec.More() {
		return errors.New("trailing data after the JSON value")
	}
	return nil
}

// marshalJSON encodes v without escaping <, > and & (custom code keeps its
// markup readable when stored).
func marshalJSON(v any) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return bytes.TrimRight(buf.Bytes(), "\n"), nil
}

func (c *Core) registerSettings() {
	c.register(changes.Setting, entityKind{
		state: func(ctx context.Context, r *models.Repository, key string) ([]byte, bool, error) {
			v, _, ok, err := r.GetSettingRow(ctx, key)
			if err != nil || !ok {
				return nil, false, err
			}
			return canonicalJSON([]byte(v)), true, nil
		},
		restore: func(ctx context.Context, r *models.Repository, key string, before []byte, exists bool) (string, error) {
			if !exists {
				return "", r.DeleteSetting(ctx, key)
			}
			return "", r.SetSetting(ctx, key, string(before))
		},
		afterRestore: func(ctx context.Context, key string) error {
			if catalogKeys[key] && c.afterShopSave != nil {
				return c.afterShopSave(ctx)
			}
			return nil
		},
	})
}

// ── Reads ─────────────────────────────────────────────────────────────────────

// GetSettings returns every SettingsKeys key (null when not stored) and the
// global settings stamp ("" when no setting is stored).
func (c *Core) GetSettings(ctx context.Context) (map[string]json.RawMessage, string, error) {
	all, err := c.repo.GetAllSettings(ctx)
	if err != nil {
		return nil, "", internalError("failed to load settings", err)
	}
	result := make(map[string]json.RawMessage, len(SettingsKeys)+2)
	for _, k := range SettingsKeys {
		if v, ok := all[k]; ok && v != "" {
			result[k] = json.RawMessage(v)
		} else {
			result[k] = json.RawMessage("null")
		}
	}
	stamp, err := c.repo.GetSettingsMaxUpdatedAt(ctx)
	if err != nil {
		return nil, "", internalError("failed to load settings version", err)
	}
	return result, stamp, nil
}

// GetSetting returns one setting's stored value, or null when it is not
// stored.
func (c *Core) GetSetting(ctx context.Context, key string) (json.RawMessage, error) {
	if !slices.Contains(SettingsKeys, key) {
		return nil, NotFound(fmt.Sprintf("unknown setting %q", key))
	}
	v, _, ok, err := c.repo.GetSettingRow(ctx, key)
	if err != nil {
		return nil, internalError("failed to load setting", err)
	}
	if !ok || v == "" {
		return json.RawMessage("null"), nil
	}
	return json.RawMessage(v), nil
}

// ── Admin save ────────────────────────────────────────────────────────────────

// PutSettings stores the SettingsKeys keys in raw (others are ignored) in one
// transaction, when knownUpdatedAt matches the global settings stamp or is
// empty. Section trees and block patterns are validated (tolerantly for the
// admin); an invalid value stores nothing. It does not rebuild the site. When
// the shop currency or the languages changed it runs the AfterShopSave hook;
// a hook failure is returned as commerceWarning, not as an error.
func (c *Core) PutSettings(ctx context.Context, raw map[string]json.RawMessage, knownUpdatedAt string) (commerceWarning string, err error) {
	var keys []string
	for _, k := range SettingsKeys {
		if _, ok := raw[k]; ok {
			keys = append(keys, k)
		}
	}
	if v, ok := raw["shop"]; ok {
		if err := checkShop(v); err != nil {
			return "", err
		}
	}
	var before, after string
	_, err = c.write(ctx, func(w *Writer) error {
		if c.afterShopSave != nil {
			before = catalogInputs(ctx, w.Repo)
		}
		langs := languageCodes(ctx, w.Repo)
		values := make(map[string]json.RawMessage, len(keys))
		for _, k := range keys {
			stored, err := storedSetting(ctx, w.Repo, k)
			if err != nil {
				return err
			}
			if values[k], err = c.checkBlockSetting(ctx, w.Repo, k, raw[k], stored, langs); err != nil {
				return err
			}
		}
		for i, k := range keys {
			// The stamp guards the save as a whole: only the first write checks it.
			stamp := ""
			if i == 0 {
				stamp = knownUpdatedAt
			}
			if err := w.Track(settingRef(k)); err != nil {
				return err
			}
			if err := w.Repo.SetSettingIfFresh(ctx, k, string(values[k]), stamp); err != nil {
				if errors.Is(err, models.ErrStaleWrite) {
					return Conflict(StaleWriteMessage)
				}
				return internalError("failed to save setting: "+k, err)
			}
		}
		if c.afterShopSave != nil {
			after = catalogInputs(ctx, w.Repo)
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	// The settings are saved either way, so a failed resync is a warning.
	if c.afterShopSave != nil && after != before {
		if err := c.afterShopSave(context.WithoutCancel(ctx)); err != nil {
			return SyncFailedMessage(err), nil
		}
	}
	return "", nil
}

// storedSetting returns a setting's stored value, or nil when absent.
func storedSetting(ctx context.Context, r *models.Repository, key string) (json.RawMessage, error) {
	v, _, ok, err := r.GetSettingRow(ctx, key)
	if err != nil {
		return nil, internalError("failed to load setting", err)
	}
	if !ok || v == "" {
		return nil, nil
	}
	return json.RawMessage(v), nil
}

// checkShop applies the shop rules the admin save has always had.
func checkShop(v json.RawMessage) error {
	if string(v) == "null" {
		return nil
	}
	var shop struct {
		Currency   string `json:"currency"`
		OwnerEmail string `json:"owner_email"`
	}
	if err := json.Unmarshal(v, &shop); err != nil {
		return Invalid("invalid shop settings")
	}
	if !ValidCurrency(shop.Currency) {
		return Invalid("currency must be a 3-letter ISO code")
	}
	if shop.OwnerEmail != "" && !ValidEmailAddress(shop.OwnerEmail) {
		return Invalid("owner email is not a valid address")
	}
	return nil
}

// catalogInputs returns the stored settings the commerce catalog depends on
// (shop currency and languages) in a canonical form for comparison.
func catalogInputs(ctx context.Context, r *models.Repository) string {
	currency := ""
	if raw, err := r.GetSetting(ctx, "shop"); err == nil && raw != "" {
		var shop struct {
			Currency string `json:"currency"`
		}
		if json.Unmarshal([]byte(raw), &shop) == nil {
			currency = shop.Currency
		}
	}
	langs := ""
	if raw, err := r.GetSetting(ctx, "languages"); err == nil && raw != "" {
		var v any
		if json.Unmarshal([]byte(raw), &v) == nil {
			b, _ := json.Marshal(v) // re-encoded so formatting changes don't count
			langs = string(b)
		} else {
			langs = raw
		}
	}
	return currency + "\x00" + langs
}

// languageCodes returns the codes of the stored languages, or nil.
func languageCodes(ctx context.Context, r *models.Repository) []string {
	v, err := r.GetSetting(ctx, "languages")
	if err != nil || v == "" {
		return nil
	}
	var langs []config.Language
	if json.Unmarshal([]byte(v), &langs) != nil {
		return nil
	}
	var codes []string
	for _, l := range langs {
		codes = append(codes, l.Code)
	}
	return codes
}

// ── Block validation ──────────────────────────────────────────────────────────

// checkBlockSetting validates a section tree or the block patterns and gives
// blocks without an id a new one; other keys pass unchanged. Agents are
// strict on what they add or change compared with stored; everyone else is
// tolerant.
func (c *Core) checkBlockSetting(ctx context.Context, r *models.Repository, key string, val, stored json.RawMessage, langs []string) (json.RawMessage, error) {
	if _, ok := SectionModes[key]; ok {
		return c.checkSections(ctx, r, key, val, stored, langs)
	}
	if key == blockPatternsKey {
		return c.checkBlockPatterns(ctx, val, stored, langs)
	}
	return val, nil
}

func (c *Core) checkSections(ctx context.Context, r *models.Repository, key string, val, stored json.RawMessage, langs []string) (json.RawMessage, error) {
	if isEmptyJSON(val) {
		return val, nil
	}
	var tree []blocks.Block
	if err := json.Unmarshal(val, &tree); err != nil {
		return nil, Invalid(fmt.Sprintf("%s: %v", key, err))
	}
	fresh := blocks.AssignIDs(tree)
	strict := actor.From(ctx).Strict()
	var prev []blocks.Block
	if !isEmptyJSON(stored) {
		_ = json.Unmarshal(stored, &prev) // an unreadable stored tree counts as empty
	}
	opts := sectionOptions(key, langs, strict, nil, nil)
	opts.NoScript = noScript(ctx)
	opts.RefExists = refExists(ctx, r)
	if strict {
		opts.StrictIDs = changedBlocks(tree, prev)
	}
	opts.Baseline = c.registry().KnownIssues(prev, opts)
	normalized, err := normalizeHTML(opts, tree, blocks.HTMLValues(prev))
	if err != nil {
		return nil, err
	}
	tolerated, err := c.registry().ValidateTree(tree, opts)
	logTolerated(key, tolerated)
	if err != nil {
		return nil, Invalid(err.Error())
	}
	if len(fresh) == 0 && !normalized {
		return val, nil
	}
	return encodeValue(tree)
}

func sectionOptions(key string, langs []string, strict bool, strictIDs map[string]bool, baseline map[string]map[string]bool) blocks.ValidateOptions {
	return blocks.ValidateOptions{
		Mode:         SectionModes[key],
		ExcludeTypes: sectionExcludeTypes[key],
		RootPath:     key,
		Langs:        langs,
		Strict:       strict,
		StrictIDs:    strictIDs,
		Baseline:     baseline,
	}
}

// normalizeHTML normalizes the HTML fields of the strict blocks of bs (see
// blocks.NormalizeBlocks; prev holds the stored values, left alone) when
// opts is strict and NoScript: an agent without the code scope stores only
// self-contained markup. It reports whether it
// ran, so the caller stores the rewritten tree.
func normalizeHTML(opts blocks.ValidateOptions, bs []blocks.Block, prev map[string]string) (bool, error) {
	if !opts.Strict || !opts.NoScript {
		return false, nil
	}
	root := opts.RootPath
	if root == "" {
		root = "sections"
	}
	if err := blocks.NormalizeBlocks(bs, opts.StrictIDs, root, prev); err != nil {
		return false, Invalid(err.Error())
	}
	return true, nil
}

// noScript reports whether the actor in ctx may not store script-capable
// markup (an agent without the code scope).
func noScript(ctx context.Context) bool { return !actor.From(ctx).MayStoreScript() }

// scriptError turns script hits into a 422 naming each field, or nil.
func scriptError(hits []blocks.ScriptHit) error {
	if len(hits) == 0 {
		return nil
	}
	issues := make([]blocks.Issue, len(hits))
	for i, h := range hits {
		issues[i] = h.Issue
	}
	return Invalid((&blocks.ValidationError{Issues: issues}).Error())
}

// checkNoScript rejects, for an agent without the code scope, script-capable
// markup in next (a value encoded as JSON; what names it) that prev (nil
// when next is new) did not already have.
func checkNoScript(ctx context.Context, what string, next, prev any) error {
	if !noScript(ctx) {
		return nil
	}
	return scriptError(blocks.NewScriptHits(what, jsonValue(next), jsonValue(prev)))
}

// normalizeFields normalizes (blocks.NormalizeHTML), for an agent without
// the code scope, each field whose value differs from its stored value
// (prev; "" when new), then re-checks the result with checkNoScript.
func normalizeFields(ctx context.Context, fields []*string, prev []string) error {
	if !noScript(ctx) {
		return nil
	}
	for i, f := range fields {
		if *f == prev[i] {
			continue
		}
		n, err := blocks.NormalizeHTML(*f)
		if err != nil {
			return Invalid("markup that can't be parsed")
		}
		*f = n
	}
	return nil
}

// jsonValue returns v as decoded JSON (nil for nil or on an error).
func jsonValue(v any) any {
	if v == nil {
		return nil
	}
	b, err := json.Marshal(v)
	if err != nil {
		return nil
	}
	var out any
	_ = json.Unmarshal(b, &out)
	return out
}

// toleratedLine summarizes the issues a write kept in the tree or setting
// where (see blocks.ValidateTree): their count and the first one. "" when
// there are none.
func toleratedLine(where string, issues []blocks.Issue) string {
	if len(issues) == 0 {
		return ""
	}
	return fmt.Sprintf("[blocks] kept %d existing issue(s) in %s; first: %s: %s",
		len(issues), where, issues[0].Path, issues[0].Message)
}

// logTolerated logs one line per validated write for the issues it kept,
// instead of one per issue.
func logTolerated(where string, issues []blocks.Issue) {
	if line := toleratedLine(where, issues); line != "" {
		log.Print(line)
	}
}

func encodeValue(v any) (json.RawMessage, error) {
	b, err := marshalJSON(v)
	if err != nil {
		return nil, internalError("failed to encode setting", err)
	}
	return b, nil
}

// checkBlockPatterns validates each pattern's block in the pattern's mode.
// Agents are strict on the patterns that are new or changed compared with
// stored (by id); the other patterns, and every pattern for the admin, are
// checked tolerantly. Issues a pattern's blocks already had in stored are
// tolerated for everyone.
func (c *Core) checkBlockPatterns(ctx context.Context, val, stored json.RawMessage, langs []string) (json.RawMessage, error) {
	if isEmptyJSON(val) {
		return val, nil
	}
	var list []map[string]json.RawMessage
	if err := json.Unmarshal(val, &list); err != nil {
		return nil, Invalid("block_patterns: must be an array of pattern objects")
	}
	strict := actor.From(ctx).Strict()
	prev := map[string]string{}
	prevHTML := map[string]string{}
	baseline := map[string]map[string]bool{}
	if !isEmptyJSON(stored) {
		var old []map[string]json.RawMessage
		if json.Unmarshal(stored, &old) == nil {
			for _, p := range old {
				var id, mode string
				_ = json.Unmarshal(p["id"], &id)
				_ = json.Unmarshal(p["mode"], &mode)
				prev[id] = patternSignature(p)
				var b blocks.Block
				if raw, ok := p["block"]; ok && json.Unmarshal(raw, &b) == nil {
					for k, v := range blocks.HTMLValues([]blocks.Block{b}) {
						prevHTML[k] = v
					}
					for k, issues := range c.registry().KnownIssues([]blocks.Block{b}, blocks.ValidateOptions{Mode: patternModes[mode], Langs: langs, NoScript: noScript(ctx)}) {
						if baseline[k] == nil {
							baseline[k] = map[string]bool{}
						}
						for is := range issues {
							baseline[k][is] = true
						}
					}
				}
			}
		}
	}
	rewrite := false
	var kept []blocks.Issue
	defer func() { logTolerated(blockPatternsKey, kept) }()
	for i, p := range list {
		path := fmt.Sprintf("%s[%d]", blockPatternsKey, i)
		var id, name, mode string
		for _, f := range []struct {
			name string
			dst  *string
		}{{"id", &id}, {"name", &name}, {"mode", &mode}} {
			if v, ok := p[f.name]; ok && json.Unmarshal(v, f.dst) != nil {
				return nil, Invalid(fmt.Sprintf("%s.%s: must be a string", path, f.name))
			}
		}
		pStrict := strict
		if sig, ok := prev[id]; strict && id != "" && ok && sig == patternSignature(p) {
			pStrict = false
		}
		if pStrict {
			if id == "" {
				p["id"], _ = json.Marshal("pat-" + randomHex(12))
				rewrite = true
			}
			if strings.TrimSpace(name) == "" {
				return nil, Invalid(path + ".name: required")
			}
		}
		m, ok := patternModes[mode]
		if !ok {
			msg := "must be one of home|page|article|product"
			if pStrict {
				return nil, Invalid(path + ".mode: " + msg)
			}
			kept = append(kept, blocks.Issue{Path: path + ".mode", Message: msg})
		}
		rawBlock, ok := p["block"]
		if !ok || isEmptyJSON(rawBlock) {
			if pStrict {
				return nil, Invalid(path + ".block: required")
			}
			continue
		}
		var b blocks.Block
		if err := json.Unmarshal(rawBlock, &b); err != nil {
			return nil, Invalid(fmt.Sprintf("%s.block: %v", path, err))
		}
		tree := []blocks.Block{b}
		fresh := blocks.AssignIDs(tree)
		popts := blocks.ValidateOptions{
			Mode: m, RootPath: path + ".block", Langs: langs, Strict: pStrict, Baseline: baseline, NoScript: noScript(ctx),
		}
		normalized, err := normalizeHTML(popts, tree, prevHTML)
		if err != nil {
			return nil, err
		}
		// ValidateTree names the lone block block[0]; report it as block.
		tolerated, err := c.registry().ValidateTree(tree, popts)
		kept = append(kept, renameRoot(tolerated, path+".block[0]", path+".block")...)
		if err != nil {
			var ve *blocks.ValidationError
			if errors.As(err, &ve) {
				return nil, Invalid((&blocks.ValidationError{Issues: renameRoot(ve.Issues, path+".block[0]", path+".block")}).Error())
			}
			return nil, Invalid(err.Error())
		}
		if len(fresh) > 0 || normalized {
			enc, err := encodeValue(tree[0])
			if err != nil {
				return nil, err
			}
			p["block"] = enc
			rewrite = true
		}
	}
	if !rewrite {
		return val, nil
	}
	return encodeValue(list)
}

func patternSignature(p map[string]json.RawMessage) string {
	b, err := json.Marshal(p)
	if err != nil {
		return ""
	}
	return string(canonicalJSON(b))
}

// renameRoot replaces the path prefix from with to in every issue.
func renameRoot(issues []blocks.Issue, from, to string) []blocks.Issue {
	out := make([]blocks.Issue, len(issues))
	for i, is := range issues {
		if rest, ok := strings.CutPrefix(is.Path, from); ok {
			is.Path = to + rest
		}
		out[i] = is
	}
	return out
}

func randomHex(n int) string {
	b := make([]byte, (n+1)/2)
	if _, err := rand.Read(b); err != nil {
		panic("services: crypto/rand: " + err.Error())
	}
	return hex.EncodeToString(b)[:n]
}

// ── Agent writes ──────────────────────────────────────────────────────────────

// PatchSetting applies patch to one setting as an RFC 7386 merge patch (an
// object merges; an array, string or null replaces), validates the result and
// stores it, in one transaction. It returns the stored value.
func (c *Core) PatchSetting(ctx context.Context, key string, patch json.RawMessage) (json.RawMessage, WriteResult, error) {
	var p any
	if err := decodeJSON(patch, &p); err != nil {
		return nil, WriteResult{}, Invalid("patch: invalid JSON: " + err.Error())
	}
	return c.putSetting(ctx, key, func(stored json.RawMessage) (json.RawMessage, error) {
		var target any
		if stored != nil && decodeJSON(stored, &target) != nil {
			target = nil // an unreadable stored value is replaced
		}
		return encodeValue(blocks.MergePatch(target, p))
	})
}

// SetSetting replaces one setting with value, with the checks of PatchSetting.
func (c *Core) SetSetting(ctx context.Context, key string, value json.RawMessage) (json.RawMessage, WriteResult, error) {
	var v any
	if err := decodeJSON(value, &v); err != nil {
		return nil, WriteResult{}, Invalid(key + ": invalid JSON: " + err.Error())
	}
	return c.putSetting(ctx, key, func(json.RawMessage) (json.RawMessage, error) {
		return encodeValue(v)
	})
}

// putSetting stores next(stored) for key after the agent checks: the key's
// shape, the block rules, the shop rules and the fixed site.url. Every key but
// block_patterns triggers a build; a changed shop currency or languages
// resyncs the commerce catalog (a failure is a warning).
func (c *Core) putSetting(ctx context.Context, key string, next func(stored json.RawMessage) (json.RawMessage, error)) (json.RawMessage, WriteResult, error) {
	if _, ok := SettingScope[key]; !ok {
		writable := make([]string, 0, len(SettingScope))
		for k := range SettingScope {
			writable = append(writable, k)
		}
		sort.Strings(writable)
		return nil, WriteResult{}, Invalid(fmt.Sprintf("%q is not a setting agents can write (writable: %s)", key, strings.Join(writable, ", ")))
	}
	resync := catalogKeys[key] && c.afterShopSave != nil
	var out json.RawMessage
	var before, after string
	res, err := c.write(ctx, func(w *Writer) error {
		stored, err := storedSetting(ctx, w.Repo, key)
		if err != nil {
			return err
		}
		val, err := next(stored)
		if err != nil {
			return err
		}
		if val, err = c.checkSetting(ctx, w.Repo, key, val, stored); err != nil {
			return err
		}
		if resync {
			before = catalogInputs(ctx, w.Repo)
		}
		if err := w.Track(settingRef(key)); err != nil {
			return err
		}
		if err := w.Repo.SetSetting(ctx, key, string(val)); err != nil {
			return internalError("failed to save setting: "+key, err)
		}
		if resync {
			after = catalogInputs(ctx, w.Repo)
		}
		out = val
		return nil
	})
	if err != nil {
		return nil, WriteResult{}, err
	}
	if key != blockPatternsKey {
		c.startBuild(ctx, &res, true)
	}
	if resync && after != before {
		if err := c.afterShopSave(context.WithoutCancel(ctx)); err != nil {
			res.Warnings = append(res.Warnings, SyncFailedMessage(err))
		}
	}
	return out, res, nil
}

// checkSetting runs the agent checks on a new value of key and returns the
// value to store (blocks may have been given ids).
func (c *Core) checkSetting(ctx context.Context, r *models.Repository, key string, val, stored json.RawMessage) (json.RawMessage, error) {
	if _, ok := SectionModes[key]; ok || key == blockPatternsKey {
		return c.checkBlockSetting(ctx, r, key, val, stored, languageCodes(ctx, r))
	}
	if err := c.registry().ValidateSetting(key, val); err != nil {
		var ve *blocks.ValidationError
		if errors.As(err, &ve) {
			return nil, Invalid(ve.Error())
		}
		return nil, internalError("failed to validate setting", err)
	}
	if noScript(ctx) {
		var next, prev any
		_ = decodeJSON(val, &next)
		if stored != nil {
			_ = decodeJSON(stored, &prev)
		}
		if err := scriptError(blocks.NewScriptHits(key, next, prev)); err != nil {
			return nil, err
		}
	}
	{
		// References resolve only in nav and footer link urls.
		var refKeys map[string]bool
		if key == "nav_links" || key == "footer_links" {
			refKeys = blocks.NavRefKeys
		}
		var next, prev any
		_ = decodeJSON(val, &next)
		if stored != nil {
			_ = decodeJSON(stored, &prev)
		}
		if err := checkLinkRefs(ctx, r, key, next, prev, refKeys); err != nil {
			return nil, err
		}
	}
	switch key {
	case "shop":
		if err := checkShop(val); err != nil {
			return nil, err
		}
	case "site":
		if siteURL(val) != siteURL(stored) {
			return nil, Forbidden(siteURLForbidden)
		}
		if contactConfirmation(val) != contactConfirmation(stored) {
			return nil, Forbidden(contactConfirmationForbidden)
		}
	}
	if err := checkOwnerOnlyFields(ctx, key, val, stored); err != nil {
		return nil, err
	}
	return val, nil
}

// contactConfirmation reports whether a site value turns the contact form's
// visitor confirmation on (false when absent or unreadable).
func contactConfirmation(raw json.RawMessage) bool {
	var s struct {
		ContactConfirmation struct {
			Enabled bool `json:"enabled"`
		} `json:"contactConfirmation"`
	}
	if raw != nil {
		_ = json.Unmarshal(raw, &s)
	}
	return s.ContactConfirmation.Enabled
}

// siteURL returns the url of a site value ("" when absent or unreadable).
func siteURL(raw json.RawMessage) string {
	var s struct {
		URL string `json:"url"`
	}
	if raw != nil {
		_ = json.Unmarshal(raw, &s)
	}
	return s.URL
}

// EditSectionTree runs edit on the stored tree of a section setting and
// stores the result: EditTree on {section: key}.
func (c *Core) EditSectionTree(ctx context.Context, key string, edit func([]blocks.Block) ([]blocks.Block, map[string]bool, error)) ([]blocks.Block, WriteResult, error) {
	tree, res, err := c.EditTree(ctx, TreeRef{Section: key}, edit)
	if err != nil {
		return nil, WriteResult{}, err
	}
	return tree.Blocks, res, nil
}

// SaveBlockPattern stores block as a block pattern in the admin's shape
// ({id, name, mode, created_at, block}; admin/src/api/blockPatterns.ts) and
// returns it. Every block in it gets a fresh id. With id, that pattern is
// replaced (keeping its created_at); otherwise a new "pat-…" pattern is
// appended. The saved pattern is validated strictly for agents, the others
// as stored. Patterns do not change the site, so nothing is built.
func (c *Core) SaveBlockPattern(ctx context.Context, id, name, mode string, block blocks.Block) (json.RawMessage, WriteResult, error) {
	tree := []blocks.Block{block}
	freshIDs(tree)
	encBlock, err := encodeValue(tree[0])
	if err != nil {
		return nil, WriteResult{}, err
	}
	id = strings.TrimSpace(id)
	enc := func(v any) json.RawMessage { b, _ := json.Marshal(v); return b }
	savedID := id
	val, res, err := c.putSetting(ctx, blockPatternsKey, func(stored json.RawMessage) (json.RawMessage, error) {
		var list []map[string]json.RawMessage
		if !isEmptyJSON(stored) && json.Unmarshal(stored, &list) != nil {
			return nil, Invalid("the stored block_patterns is not a list of patterns; fix it in the admin first")
		}
		p := map[string]json.RawMessage{"name": enc(name), "mode": enc(mode), "block": encBlock}
		if id == "" {
			savedID = "pat-" + randomHex(12)
			p["id"] = enc(savedID)
			p["created_at"] = enc(time.Now().UTC().Format("2006-01-02T15:04:05.000Z"))
			return encodeValue(append(list, p))
		}
		for i, old := range list {
			var oldID string
			_ = json.Unmarshal(old["id"], &oldID)
			if oldID != id {
				continue
			}
			p["id"] = enc(id)
			if ca, ok := old["created_at"]; ok {
				p["created_at"] = ca
			} else {
				p["created_at"] = enc(time.Now().UTC().Format("2006-01-02T15:04:05.000Z"))
			}
			list[i] = p
			return encodeValue(list)
		}
		return nil, NotFound(fmt.Sprintf("no block pattern with id %q (list_block_patterns lists them)", id))
	})
	if err != nil {
		return nil, WriteResult{}, err
	}
	var list []map[string]json.RawMessage
	if err := json.Unmarshal(val, &list); err != nil {
		return nil, WriteResult{}, internalError("failed to read saved block patterns", err)
	}
	for _, p := range list {
		var pid string
		_ = json.Unmarshal(p["id"], &pid)
		if pid == savedID {
			out, err := encodeValue(p)
			return out, res, err
		}
	}
	return nil, WriteResult{}, internalError("saved block pattern missing", nil)
}

// freshIDs gives every block in bs a new id, unique within bs.
func freshIDs(bs []blocks.Block) {
	var clear func(bs []blocks.Block)
	clear = func(bs []blocks.Block) {
		for i := range bs {
			bs[i].ID = ""
			clear(bs[i].Children)
		}
	}
	for {
		clear(bs)
		blocks.AssignIDs(bs)
		if len(blocks.DuplicateIDs(bs)) == 0 {
			return
		}
	}
}

// ── Fields that route money or customer data ─────────────────────────────────

// ownerOnlyFields are top-level fields of a setting that decide where
// customers' money or personal data goes. An agent can't change them (a
// prompt-injected agent could otherwise send bank transfers to another
// account or contact and order emails, with names, addresses and phone
// numbers, to another inbox); the owner sets them in the admin.
var ownerOnlyFields = map[string]map[string]string{
	"site": {
		"contactEmail": "site.contactEmail receives the contact form's submissions; only the owner can change it, in the admin under Settings → General",
	},
	"shop": {
		"owner_email": "shop.owner_email receives new-order emails with customers' details; only the owner can change it, in the admin under Settings → Shop",
	},
}

// ownerOnlyStrings are ui_strings keys (in any language) an agent can't
// change: the bank transfer instructions are the account customers pay to,
// shown at checkout and in the order emails.
var ownerOnlyStrings = map[string]string{
	"checkout_bank_transfer_instructions": "ui_strings checkout_bank_transfer_instructions holds the account customers pay to; only the owner can set it, in the admin under Settings → Translations (in every language)",
}

// catalogFields are shop fields that change what customers pay or whether
// they can buy: a currency change keeps the stored amounts (100.00 EUR
// becomes 100.00 MKD), so they need the catalog scope as well as settings.
var catalogFields = []string{"currency", "default_vat_rate_bp", "selling_enabled", "catalog_enabled"}

// checkOwnerOnlyFields refuses an agent's change to the fields above.
// Admin writes don't come through here.
func checkOwnerOnlyFields(ctx context.Context, key string, val, stored json.RawMessage) error {
	a := actor.From(ctx)
	if a.Kind != actor.Agent {
		return nil
	}
	next, prev := topLevel(val), topLevel(stored)
	fields := ownerOnlyFields[key]
	names := make([]string, 0, len(fields))
	for f := range fields {
		names = append(names, f)
	}
	sort.Strings(names)
	for _, f := range names {
		if !jsonEqual(next[f], prev[f]) {
			return Forbidden(fields[f])
		}
	}
	if key == "shop" && !a.Scopes.Has(actor.Catalog) {
		for _, f := range catalogFields {
			if !jsonEqual(next[f], prev[f]) {
				return Forbidden(fmt.Sprintf("shop.%s changes what customers pay or whether they can buy, so it needs the catalog scope as well as settings; ask the developer to reconnect with it", f))
			}
		}
	}
	if key == "ui_strings" {
		langs := map[string]bool{}
		for l := range next {
			langs[l] = true
		}
		for l := range prev {
			langs[l] = true
		}
		strKeys := make([]string, 0, len(ownerOnlyStrings))
		for k := range ownerOnlyStrings {
			strKeys = append(strKeys, k)
		}
		sort.Strings(strKeys)
		for l := range langs {
			nl, pl := topLevel(next[l]), topLevel(prev[l])
			for _, k := range strKeys {
				if !jsonEqual(nl[k], pl[k]) {
					return Forbidden(ownerOnlyStrings[k])
				}
			}
		}
	}
	return nil
}

// topLevel returns the fields of a JSON object (nil when raw is absent or
// not an object).
func topLevel(raw json.RawMessage) map[string]json.RawMessage {
	var m map[string]json.RawMessage
	if len(raw) > 0 {
		_ = json.Unmarshal(raw, &m)
	}
	return m
}

// jsonEqual compares two JSON values by meaning; absent, null and "" are
// equal (an empty email falls back to the owner's contact email).
func jsonEqual(a, b json.RawMessage) bool {
	var x, y any
	if len(a) > 0 {
		_ = json.Unmarshal(a, &x)
	}
	if len(b) > 0 {
		_ = json.Unmarshal(b, &y)
	}
	if x == "" {
		x = nil
	}
	if y == "" {
		y = nil
	}
	return reflect.DeepEqual(x, y)
}
