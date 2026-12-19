package blocks

// The drift guard: a block type lives in four places (the admin's BlockType
// union and defaults, the site's .njk partial, and the schema here), and
// these tests keep them in step. See CLAUDE.md, "Block system".

import (
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
)

// pendingSchemas lists the block types whose schema file has not been written
// yet. Tasks 4–8 remove a family from here as they add its schemas; the set
// must end up empty.
var pendingSchemas = map[string]bool{
	"hero": true, "gallery": true, "featured-articles": true, "latest-articles": true,
	"cta-band": true, "rich-text": true, "image-text": true, "testimonials": true,
	"newsletter": true, "contact-form": true, "container": true, "slideshow": true,
	"text": true, "image": true, "video": true, "button": true,
	"nav-links": true, "subnav-links": true, "single-nav-item": true, "social-links": true,
	"single-social-link": true, "article-grid": true, "article-card": true, "article-image": true,
	"article-title": true, "article-excerpt": true, "article-date": true, "article-tag": true,
	"article-body": true, "product-grid": true, "product-card": true, "product-image": true,
	"product-title": true, "product-price": true, "product-excerpt": true, "product-category": true,
	"product-sku": true, "product-duration": true, "product-gallery": true, "product-description": true,
	"product-buy": true, "booking": true, "cart-icon": true, "search": true,
}

// paletteOnlyTypes are BlockType members that expand into trees when dropped
// and are never stored, so they have no partial and no schema.
var paletteOnlyTypes = map[string]bool{"preset-nav": true, "preset-footer": true}

// defaultsFuncType maps each apply<Name>Defaults in blockShared.tsx to its
// block type. A new defaults function must be added here (or to
// defaultsHelpers), or TestDriftDefaultsCovered fails.
var defaultsFuncType = map[string]string{
	"applyGalleryDefaults":            "gallery",
	"applyTextDefaults":               "text",
	"applyButtonDefaults":             "button",
	"applyImageDefaults":              "image",
	"applyVideoDefaults":              "video",
	"applyContactFormDefaults":        "contact-form",
	"applyContainerDefaults":          "container",
	"applySlideshowDefaults":          "slideshow",
	"applyNavLinksDefaults":           "nav-links",
	"applySubnavLinksDefaults":        "subnav-links",
	"applySingleNavItemDefaults":      "single-nav-item",
	"applySocialLinksDefaults":        "social-links",
	"applySingleSocialLinkDefaults":   "single-social-link",
	"applyArticleGridDefaults":        "article-grid",
	"applyArticleCardDefaults":        "article-card",
	"applyArticleImageDefaults":       "article-image",
	"applyArticleTitleDefaults":       "article-title",
	"applyArticleExcerptDefaults":     "article-excerpt",
	"applyArticleDateDefaults":        "article-date",
	"applyArticleBodyDefaults":        "article-body",
	"applyArticleTagDefaults":         "article-tag",
	"applyProductGridDefaults":        "product-grid",
	"applyProductCardDefaults":        "product-card",
	"applyProductImageDefaults":       "product-image",
	"applyProductTitleDefaults":       "product-title",
	"applyProductPriceDefaults":       "product-price",
	"applyProductExcerptDefaults":     "product-excerpt",
	"applyProductCategoryDefaults":    "product-category",
	"applyProductSkuDefaults":         "product-sku",
	"applyProductDurationDefaults":    "product-duration",
	"applyProductBuyDefaults":         "product-buy",
	"applyBookingDefaults":            "booking",
	"applyCartIconDefaults":           "cart-icon",
	"applySearchDefaults":             "search",
	"applyProductGalleryDefaults":     "product-gallery",
	"applyProductDescriptionDefaults": "product-description",
}

// defaultsHelpers are defaults functions that belong to no single type; their
// keys count for every type whose defaults call them.
var defaultsHelpers = map[string]bool{"applyAnimationDefaults": true, "applyProductTextDefaults": true}

const (
	adminTypesFile   = "../../../admin/src/api/types.ts"
	blockSharedFile  = "../../../admin/src/components/admin/blockShared.tsx"
	sitePartialsGlob = "../../../site/src/_includes/partials/blocks/*.njk"
)

func setOf(xs []string) map[string]bool {
	m := make(map[string]bool, len(xs))
	for _, x := range xs {
		m[x] = true
	}
	return m
}

// missingFrom returns the members of a that b lacks, sorted.
func missingFrom(a, b map[string]bool) []string {
	var out []string
	for k := range a {
		if !b[k] {
			out = append(out, k)
		}
	}
	sort.Strings(out)
	return out
}

func adminBlockTypes(t *testing.T) map[string]bool {
	t.Helper()
	src, err := os.ReadFile(adminTypesFile)
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`(?s)export type BlockType =(.*?);`).FindSubmatch(src)
	if m == nil {
		t.Fatalf("BlockType union not found in %s", adminTypesFile)
	}
	out := map[string]bool{}
	for _, s := range regexp.MustCompile(`"([a-z0-9-]+)"`).FindAllSubmatch(m[1], -1) {
		if !paletteOnlyTypes[string(s[1])] {
			out[string(s[1])] = true
		}
	}
	return out
}

func sitePartialTypes(t *testing.T) map[string]bool {
	t.Helper()
	files, err := filepath.Glob(sitePartialsGlob)
	if err != nil || len(files) == 0 {
		t.Fatalf("no partials found at %s (%v)", sitePartialsGlob, err)
	}
	out := map[string]bool{}
	for _, f := range files {
		out[strings.TrimSuffix(filepath.Base(f), ".njk")] = true
	}
	return out
}

func schemaFileTypes(t *testing.T) map[string]bool {
	t.Helper()
	files, err := fs.Glob(schemaFS, "schemas/*.json")
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]bool{}
	for _, f := range files {
		base := strings.TrimSuffix(filepath.Base(f), ".json")
		if !strings.HasPrefix(base, "_") {
			out[base] = true
		}
	}
	return out
}

func TestDriftTypesMatch(t *testing.T) {
	admin := adminBlockTypes(t)
	site := sitePartialTypes(t)
	files := schemaFileTypes(t)

	for typ := range files {
		if pendingSchemas[typ] {
			t.Errorf("%s has a schema file; remove it from pendingSchemas", typ)
		}
	}
	schemas := map[string]bool{}
	for typ := range files {
		schemas[typ] = true
	}
	for typ := range pendingSchemas {
		schemas[typ] = true
	}

	check := func(aName string, a map[string]bool, bName string, b map[string]bool) {
		if miss := missingFrom(a, b); len(miss) > 0 {
			t.Errorf("in %s but not in %s: %v", aName, bName, miss)
		}
	}
	check("admin BlockType", admin, "site partials", site)
	check("site partials", site, "admin BlockType", admin)
	check("admin BlockType", admin, "schemas (+pendingSchemas)", schemas)
	check("schemas (+pendingSchemas)", schemas, "admin BlockType", admin)

	// The embedded registry must load exactly the schema files.
	got := map[string]bool{}
	for _, ti := range Default().Types() {
		got[ti.Type] = true
	}
	check("schema files", files, "Default() registry", got)
	check("Default() registry", got, "schema files", files)
}

func TestDriftExamplesValidate(t *testing.T) {
	r := Default()
	for _, ti := range r.Types() {
		e := r.types[ti.Type]
		var b Block
		if err := json.Unmarshal(e.example, &b); err != nil {
			t.Errorf("%s: x-example does not parse as a block: %v", ti.Type, err)
			continue
		}
		if b.Type != ti.Type {
			t.Errorf("%s: x-example has type %q", ti.Type, b.Type)
		}
		if _, err := r.ValidateTree([]Block{b}, ValidateOptions{Mode: ti.Modes[0], Strict: true}); err != nil {
			t.Errorf("%s: x-example is invalid in mode %s: %v", ti.Type, ti.Modes[0], err)
		}
	}
}

var (
	defaultsFuncRe = regexp.MustCompile(`(?m)^(?:export )?function (apply\w+Defaults)\(`)
	configAssignRe = regexp.MustCompile(`config\.(\w+)\s*=[^=]`)
	configDeleteRe = regexp.MustCompile(`delete config\.(\w+)`)
	defaultsCallRe = regexp.MustCompile(`(apply\w+Defaults)\(config\b`)
	statementRe    = regexp.MustCompile(`delete config\.\w+|config\.\w+\s*=[^=]|apply\w+Defaults\(config\b`)
)

// parseDefaultsBodies returns each apply*Defaults function's body.
func parseDefaultsBodies(t *testing.T) map[string]string {
	t.Helper()
	src, err := os.ReadFile(blockSharedFile)
	if err != nil {
		t.Fatal(err)
	}
	text := string(src)
	bodies := map[string]string{}
	for _, loc := range defaultsFuncRe.FindAllStringSubmatchIndex(text, -1) {
		name := text[loc[2]:loc[3]]
		rest := text[loc[1]:]
		open := strings.Index(rest, "{\n")
		end := strings.Index(rest, "\n}")
		if open < 0 || end < open {
			t.Fatalf("cannot find the body of %s", name)
		}
		bodies[name] = rest[open+2 : end]
	}
	return bodies
}

// defaultsKeys evaluates a defaults function's assignments, deletions and
// calls to other defaults functions, in order, and returns the keys it sets.
func defaultsKeys(t *testing.T, bodies map[string]string, name string, depth int) map[string]bool {
	t.Helper()
	if depth > 5 {
		t.Fatalf("defaults call chain too deep at %s", name)
	}
	body, ok := bodies[name]
	if !ok {
		t.Fatalf("%s is called but not defined in blockShared.tsx", name)
	}
	keys := map[string]bool{}
	for _, stmt := range statementRe.FindAllString(body, -1) {
		switch {
		case configDeleteRe.MatchString(stmt):
			delete(keys, configDeleteRe.FindStringSubmatch(stmt)[1])
		case defaultsCallRe.MatchString(stmt):
			for k := range defaultsKeys(t, bodies, defaultsCallRe.FindStringSubmatch(stmt)[1], depth+1) {
				keys[k] = true
			}
		default:
			keys[configAssignRe.FindStringSubmatch(stmt)[1]] = true
		}
	}
	return keys
}

func TestDriftDefaultsCovered(t *testing.T) {
	bodies := parseDefaultsBodies(t)
	for name := range bodies {
		if _, ok := defaultsFuncType[name]; !ok && !defaultsHelpers[name] {
			t.Errorf("%s is not in defaultsFuncType or defaultsHelpers", name)
		}
	}
	r := Default()
	for name, typ := range defaultsFuncType {
		if _, ok := bodies[name]; !ok {
			t.Errorf("%s (for %s) no longer exists in blockShared.tsx", name, typ)
			continue
		}
		if pendingSchemas[typ] {
			continue
		}
		e, ok := r.types[typ]
		if !ok {
			t.Errorf("%s: no schema", typ)
			continue
		}
		var missing []string
		for k := range defaultsKeys(t, bodies, name, 0) {
			if !e.configKeys[k] {
				missing = append(missing, k)
			}
		}
		sort.Strings(missing)
		if len(missing) > 0 {
			t.Errorf("%s: %s sets config keys the schema lacks: %v", typ, name, missing)
		}
	}
}
